package serve

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/suzuki-shunsuke/saki/pkg/claudesession"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// The results of resuming a session whose pane wasn't found. The others are those of a
// launch: outside_herdr, unavailable, blocked, error, and focused_existing.
const (
	resumeResumed         = "resumed"
	resumeResumedFallback = "resumed_fallback"
	resumeFocusedResumed  = "focused_resumed"
	resumeInvalidSession  = "invalid_session"
	resumeNoRecord        = "no_record"
	resumeNoDir           = "no_dir"
	resumeAlreadyStarting = "already_starting"
)

// The kinds of a session to a task, which the messages about resuming it tell.
const (
	kindSession       = "session"
	kindParentSession = "parent session"
)

// resumeTarget is a session to resume and how to tell of it.
type resumeTarget struct {
	session string
	// dir is the directory name of the task the session is opened for, and kind is what the
	// session is to the task, "session" or "parent session", which the messages tell.
	dir  string
	kind string
	// tabLabel and reuseTab are the label of the tab to resume the session in, and whether
	// a tab already labeled so is focused instead (see sessionTab). repo is the repository
	// whose workspace the tab is created in.
	tabLabel string
	reuseTab bool
	repo     string
	// blockedMessage is the message when Claude Code waits for input before the session is
	// resumed. Empty means the usual one.
	blockedMessage string
	// besideOther is true when the session is resumed in its tab even if Claude Code runs
	// another session there, because the session itself is needed.
	besideOther bool
}

// taskResumeTarget returns the target to resume session, session of task.yaml of the task t.
func taskResumeTarget(t *task.Task, session string) *resumeTarget {
	label, reuse, _ := sessionTab(t)
	return &resumeTarget{
		session:  session,
		dir:      t.Dir,
		kind:     kindSession,
		tabLabel: label,
		reuseTab: reuse,
		repo:     taskRepo(t),
	}
}

// subject is what the messages call the session, such as "the session of foo".
func (r *resumeTarget) subject() string {
	return "the " + r.kind + " of " + r.dir
}

// resume starts Claude Code resuming the session in the task's tab, because no pane of the task
// t's sessions was found. Before that, it focuses the pane it resumed the session in before,
// or a pane in the task's tab (see focusTaskTab). session is session of task.yaml, and
// agents are the agents herdr listed.
func (l *Launcher) resume(ctx context.Context, logger *slog.Logger, t *task.Task, session string, agents []herdr.Agent) *focusResponse {
	return l.resumeSession(ctx, logger, taskResumeTarget(t, session), func() *focusResponse {
		return focusTaskTab(ctx, logger, l.Herdr, agents, t)
	})
}

// resumeSession starts Claude Code resuming the session of target in its tab, because no
// pane of the session was found. Before that, it focuses the pane it resumed the session in
// before, or the pane focusTab focuses, unless focusTab is nil or returns nil.
func (l *Launcher) resumeSession(ctx context.Context, logger *slog.Logger, target *resumeTarget, focusTab func() *focusResponse) *focusResponse {
	// Marked before looking for a pane, so that a click while the session is being resumed,
	// when herdr doesn't see Claude Code in its pane yet, doesn't forget the pane.
	if !l.startResuming(target.session) {
		return alreadyResuming(target)
	}
	defer l.endResuming(target.session)
	if res := l.focusResumedPane(ctx, logger, target); res != nil {
		return res
	}
	if focusTab != nil {
		if res := focusTab(); res != nil {
			return res
		}
	}
	if l.PaneID == "" {
		return &focusResponse{Result: launchOutsideHerdr, Message: outsideHerdrMessage}
	}
	if !claudesession.IsValidID(target.session) {
		// The ID is typed into a shell by herdr, so only a UUID is passed.
		return &focusResponse{Result: resumeInvalidSession, Message: "The " + target.kind + " ID of " + target.dir + " is invalid: " + target.session}
	}
	_, res := l.resumeInTab(ctx, logger, target)
	return res
}

func alreadyResuming(target *resumeTarget) *focusResponse {
	return &focusResponse{Result: resumeAlreadyStarting, Message: "The " + target.kind + " of " + target.dir + " is already starting"}
}

// resumeInTab resumes the session of target in its tab, which is created when there is none.
// The caller has marked the session with startResuming, so that no other request is resuming
// it. It also returns the pane it resumed the session in, or "" when it didn't: resumedPanes
// may lose the pane meanwhile, when an event is notified before herdr sees Claude Code there
// (see liveResumedPane).
func (l *Launcher) resumeInTab(ctx context.Context, logger *slog.Logger, target *resumeTarget) (string, *focusResponse) {
	session := target.session
	record, err := claudesession.Find(l.ConfigDir, session)
	if err != nil {
		if errors.Is(err, claudesession.ErrNotFound) {
			return "", &focusResponse{Result: resumeNoRecord, Message: "No record of the " + target.kind + " " + session + " of " + target.dir}
		}
		return "", l.resumeError(logger, err)
	}
	first, last, err := claudesession.Dirs(record)
	if err != nil {
		return "", l.resumeError(logger, err)
	}
	dir, fallback := l.resumeDir(first, last)
	if dir == "" {
		return "", &focusResponse{Result: resumeNoDir, Message: "The directories of " + target.subject() + " no longer exist"}
	}
	job := &launchJob{
		tabLabel:       target.tabLabel,
		reuseTab:       target.reuseTab,
		useExistingTab: !target.reuseTab,
		session:        session,
		agentPrefix:    "resume",
		cwd:            dir,
		args:           []string{"--resume", session},
		failurePrefix:  "Failed to resume the session: ",
		repo:           target.repo,
		blockedMessage: target.blockedMessage,
		besideOther:    target.besideOther,
	}
	if fallback {
		msg := "Resumed " + target.subject() + " in " + dir + ", because " + last + " no longer exists"
		return l.resumeJob(ctx, logger, job, &focusResponse{Result: resumeResumedFallback, Message: msg})
	}
	job.started = "Resumed " + target.subject() + inNewTab
	job.startedExisting = "Resumed " + target.subject() + inExistingTab
	return l.resumeJob(ctx, logger, job, nil)
}

// resumeJob resumes the session of the job, and returns its pane and success, or a response
// with the job's message when it's nil. The pane is "" when the session wasn't resumed.
func (l *Launcher) resumeJob(ctx context.Context, logger *slog.Logger, job *launchJob, success *focusResponse) (string, *focusResponse) {
	if job.useExistingTab {
		if !l.markStartingTab(job.tabLabel) {
			return "", alreadyStartingTab(job.tabLabel)
		}
		defer l.endStartingTab(job.tabLabel)
	}
	paneID, res := l.openTab(ctx, logger, job)
	if res != nil {
		return "", res
	}
	// Remembered before starting, so that a click while Claude Code waits at a dialog, when
	// herdr hasn't recorded the session yet, focuses this tab rather than starting the
	// session again, whatever the start returns.
	l.rememberPane(job.session, paneID)
	err := l.start(ctx, l.agentName(job.agentPrefix), paneID, job.args)
	l.focusStarted(ctx, logger, job, paneID, err)
	if err != nil {
		return paneID, l.failure(logger, job, err)
	}
	if success != nil {
		return paneID, success
	}
	return paneID, &focusResponse{Result: resumeResumed, Message: job.startedMessage()}
}

func (l *Launcher) resumedPaneFailure(logger *slog.Logger, err error) *focusResponse {
	if herdr.IsNotRunning(err) {
		return &focusResponse{Result: launchUnavailable, Message: herdrNotRunningMessage}
	}
	return l.resumeError(logger, err)
}

func (l *Launcher) resumeError(logger *slog.Logger, err error) *focusResponse {
	logger.Error("resume the Claude Code session", "error", err)
	return &focusResponse{Result: launchError, Message: "Failed to resume the session: " + err.Error()}
}

// resumeDir returns the directory to resume the session in: the last working directory,
// or the first when the last no longer exists, and whether it fell back to the first. It
// returns "" when neither exists.
func (l *Launcher) resumeDir(first, last string) (string, bool) {
	if l.isDir(last) {
		return last, false
	}
	if l.isDir(first) {
		return first, true
	}
	return "", false
}

// isDir reports whether path is an absolute path of a directory.
func (l *Launcher) isDir(path string) bool {
	if path == "" || !filepath.IsAbs(path) {
		return false
	}
	if l.IsDir != nil {
		return l.IsDir(path)
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// focusResumedPane focuses the pane of the tab created to resume the session before, if
// Claude Code still runs there and it isn't another session, which is the case when Claude
// Code exited and was started again or was cleared. When the pane is closed or isn't the
// session's any more, it forgets the pane and returns nil to resume the session. When herdr
// fails otherwise, the pane is kept and the failure is returned: the session may still be
// starting there, and resuming it again would attach two Claude Code to it.
func (l *Launcher) focusResumedPane(ctx context.Context, logger *slog.Logger, target *resumeTarget) *focusResponse {
	paneID, err := l.liveResumedPane(ctx, target.session)
	if err != nil {
		return l.resumedPaneFailure(logger, err)
	}
	if paneID == "" {
		return nil
	}
	if err := l.Herdr.Focus(ctx, paneID); err != nil {
		return l.resumedPaneFailure(logger, err)
	}
	return &focusResponse{Result: resumeFocusedResumed, Message: "Focused the tab where " + target.subject() + " was resumed"}
}

// liveResumedPane returns the pane l resumed the session in, while Claude Code there still
// runs the session or one herdr doesn't know, or "". When the pane is closed or isn't the
// session's any more, it forgets the pane. When herdr fails otherwise, the pane is kept and
// the error is returned.
func (l *Launcher) liveResumedPane(ctx context.Context, session string) (string, error) {
	paneID := l.resumedPane(session)
	if paneID == "" {
		return "", nil
	}
	agent, err := l.Herdr.PaneAgent(ctx, paneID)
	if herdr.HasCode(err, herdr.CodePaneNotFound) {
		l.forgetPane(session)
		return "", nil
	}
	if err != nil {
		return "", err //nolint:wrapcheck
	}
	if agent.Kind != claudeAgent || (agent.SessionID != "" && agent.SessionID != session) {
		l.forgetPane(session)
		return "", nil
	}
	return paneID, nil
}

// startResuming marks the session being resumed, and returns false if it already is.
func (l *Launcher) startResuming(session string) bool {
	l.resumeMu.Lock()
	defer l.resumeMu.Unlock()
	if _, ok := l.resuming[session]; ok {
		return false
	}
	if l.resuming == nil {
		l.resuming = map[string]struct{}{}
	}
	l.resuming[session] = struct{}{}
	return true
}

func (l *Launcher) endResuming(session string) {
	l.resumeMu.Lock()
	defer l.resumeMu.Unlock()
	delete(l.resuming, session)
}

func (l *Launcher) resumedPane(session string) string {
	l.resumeMu.Lock()
	defer l.resumeMu.Unlock()
	return l.resumedPanes[session]
}

func (l *Launcher) rememberPane(session, paneID string) {
	l.resumeMu.Lock()
	defer l.resumeMu.Unlock()
	if l.resumedPanes == nil {
		l.resumedPanes = map[string]string{}
	}
	l.resumedPanes[session] = paneID
}

func (l *Launcher) forgetPane(session string) {
	l.resumeMu.Lock()
	defer l.resumeMu.Unlock()
	delete(l.resumedPanes, session)
}

// clearSessionHint tells how to start a new session for the task in the directory dir of
// absTasksDir when its session can't be resumed: emptying session lets the open button start
// one. The tasks directory is given, so that the command works wherever it is
// run.
func clearSessionHint(absTasksDir, dir string) string {
	return ". Run 'saki task set-session --tasks-dir " + shellQuote(filepath.ToSlash(absTasksDir)) + " --clear " + shellQuote(dir) +
		"' to start a new session with the open button"
}

// cannotResume reports whether the result tells that the session can't be resumed at all, so
// that emptying session is the way to go on.
func cannotResume(result string) bool {
	return result == resumeInvalidSession || result == resumeNoRecord || result == resumeNoDir
}
