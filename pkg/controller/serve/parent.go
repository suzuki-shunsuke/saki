package serve

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// focusNoParentSession is the result of the parent button of a task without parent_session.
const focusNoParentSession = "no_parent_session"

// parentTabPrefix starts the label of the tab the parent button resumes a parent_session in,
// when no task has it as its session, followed by the task's directory name. It isn't the
// task's own tab, "task <task id>", because the task's open button would take a pane there
// for the task's own session.
const parentTabPrefix = "parent "

// serveParent handles POST /parent.
func serveParent(w http.ResponseWriter, r *http.Request, logger *slog.Logger, h Herdr, l *Launcher, tasksDir string) {
	dir, ok := readTaskRequest(w, r, logger)
	if !ok {
		return
	}
	writeJSON(w, logger, http.StatusOK, openParent(r.Context(), logger, h, l, tasksDir, dir))
}

// openParent opens parent_session of the task in the directory dir, the session that
// created the task for another task, when its parent button is clicked. It never starts a new
// session nor writes task.yaml.
//
// When another task has the session as its session, which is the task the session created
// this task from, the session is opened as that task's open button does. When only the task
// itself has it as its session, the task is opened as its open button does. Otherwise the
// session is opened on its own (see openParentAlone).
func openParent(ctx context.Context, logger *slog.Logger, h Herdr, l *Launcher, tasksDir, dir string) *focusResponse {
	// The tasks are read once, so that the task and the one with its parent_session come from
	// the same read.
	result, err := task.Read(tasksDir)
	if err != nil {
		return unknownTask(dir)
	}
	var t *task.Task
	for _, tk := range result.Tasks {
		if tk.Dir == dir {
			t = tk
			break
		}
	}
	if t == nil {
		return unknownTask(dir)
	}
	parent := t.ParentSession
	if parent == "" {
		return &focusResponse{Result: focusNoParentSession, Message: dir + " has no parent_session"}
	}
	// The tasks are in the order of the list: the most recently updated first.
	for _, tk := range result.Tasks {
		if tk.Dir != t.Dir && tk.Session == parent {
			// The hint to empty session isn't given: it would empty the other task's session,
			// which the human only wants to look back at.
			return openSession(ctx, logger, h, l, tasksDir, tk)
		}
	}
	if t.Session == parent {
		return openSessionWithHint(ctx, logger, h, l, tasksDir, t)
	}
	return openParentAlone(ctx, logger, h, l, t)
}

// openParentAlone opens parent_session of the task t, which no task has as its session. It
// focuses the Claude Code pane herdr knows runs the session, or the pane l resumed the session
// in before, or a Claude Code pane in the tab labeled "parent <task id>", and otherwise l
// resumes the session in that tab, which is created when there is none; without l, it's reported
// as not found. The task's own tab isn't looked for, because the session isn't the task's.
func openParentAlone(ctx context.Context, logger *slog.Logger, h Herdr, l *Launcher, t *task.Task) *focusResponse {
	parent := t.ParentSession
	agents, err := h.ListAgents(ctx)
	if err != nil {
		return herdrFailure(logger, err)
	}
	if paneID := findPane(agents, []string{parent}); paneID != "" {
		if err := h.Focus(ctx, paneID); err != nil {
			return herdrFailure(logger, err)
		}
		return &focusResponse{Result: focusFocused, Message: "Focused the pane of the parent session of " + t.Dir}
	}
	if l == nil {
		return &focusResponse{Result: focusNotFound, Message: "No herdr pane for the parent session of " + t.Dir}
	}
	target := &resumeTarget{
		session:  parent,
		dir:      t.Dir,
		kind:     kindParentSession,
		tabLabel: parentTabPrefix + t.Dir,
		repo:     taskRepo(t),
	}
	// As with the open button, resuming goes on even if the browser goes away, because
	// stopping halfway would leave a tab without Claude Code.
	res := l.resumeSession(context.WithoutCancel(ctx), logger, target, func() *focusResponse {
		return focusLabeledTab(ctx, logger, h, agents, target.tabLabel)
	})
	if res.Result != launchError {
		logger.Info("resume the parent session of the task", "task", t.Dir, "result", res.Result, "message", res.Message)
	}
	return res
}
