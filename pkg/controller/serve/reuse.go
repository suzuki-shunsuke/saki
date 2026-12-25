package serve

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// defaultDirTimeout is how long to wait for a shell to change its directory.
const defaultDirTimeout = 5 * time.Second

// openExistingTab looks for the tabs already labeled as the job's tab, so that the job doesn't
// make another tab with the same name. When Claude Code runs in one of them, it's focused and
// the response is returned. Otherwise the pane to start Claude Code in is returned: a pane
// whose shell waits at its prompt, or else a new pane splitting the tab, so that what runs in
// its panes is left alone. A job with besideOther gets such a pane even if Claude Code runs
// another session in the tab. It returns "" and nil when there is no such tab.
//
// The panes are listed here, though the caller looked for Claude Code before: it may have
// started since then, while the caller was waiting for l.mu.
func (l *Launcher) openExistingTab(ctx context.Context, logger *slog.Logger, job *launchJob) (string, *focusResponse) {
	panes, err := l.labeledTabPanes(ctx, job.tabLabel)
	if err != nil {
		return "", l.failure(logger, job, err)
	}
	if len(panes) == 0 {
		return "", nil
	}
	p := claudePane(panes, job.session)
	if p != nil && (!job.besideOther || !isOtherSession(p.SessionID, job.session)) {
		if err := l.Herdr.Focus(ctx, p.PaneID); err != nil {
			return "", herdrFailure(logger, err)
		}
		return "", focusedTabPane(job.tabLabel, isOtherSession(p.SessionID, job.session))
	}
	paneID, err := l.takePane(ctx, job, panes)
	if err != nil {
		return "", l.failure(logger, job, err)
	}
	job.existingTab = true
	return paneID, nil
}

// labeledTabPanes returns the panes of the tabs labeled label, in the order of the tabs.
func (l *Launcher) labeledTabPanes(ctx context.Context, label string) ([]herdr.Pane, error) {
	tabs, err := l.Herdr.ListTabs(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck
	}
	tabs = slices.DeleteFunc(tabs, func(t herdr.Tab) bool { return t.Label != label })
	if len(tabs) == 0 {
		return nil, nil
	}
	all, err := l.Herdr.ListPanes(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck
	}
	var panes []herdr.Pane
	for _, t := range tabs {
		for _, p := range all {
			if p.TabID == t.TabID {
				panes = append(panes, p)
			}
		}
	}
	return panes, nil
}

// claudePane returns the pane of Claude Code to focus, or nil. With session, the session to
// open, a pane which may run it, because it does or herdr doesn't know its session, is
// preferred to a pane running another one.
func claudePane(panes []herdr.Pane, session string) *herdr.Pane {
	var found *herdr.Pane
	for i, p := range panes {
		if p.Agent != claudeAgent {
			continue
		}
		if !isOtherSession(p.SessionID, session) {
			return &panes[i]
		}
		if found == nil {
			found = &panes[i]
		}
	}
	return found
}

// isOtherSession reports whether a pane whose session is paneSession, empty when herdr doesn't
// know it, runs another session than session. It's false when there is no session to compare
// with.
func isOtherSession(paneSession, session string) bool {
	return session != "" && paneSession != "" && paneSession != session
}

// takePane returns the pane to start Claude Code in, in the job's directory, and brings its
// tab to the front. panes are those of the tabs of the job. The ones running an agent aren't
// taken.
func (l *Launcher) takePane(ctx context.Context, job *launchJob, panes []herdr.Pane) (string, error) {
	idle, err := l.idlePane(ctx, panes)
	if err != nil {
		return "", err
	}
	target := &panes[0]
	if idle != nil {
		target = idle
	}
	if err := l.Herdr.FocusTab(ctx, target.TabID); err != nil {
		return "", err //nolint:wrapcheck
	}
	dir := l.jobDir(job)
	if idle != nil {
		moved, err := l.changeDir(ctx, idle.PaneID, dir)
		if err != nil {
			return "", err
		}
		if moved {
			return idle.PaneID, nil
		}
	}
	return l.Herdr.SplitPane(ctx, target.PaneID, dir) //nolint:wrapcheck
}

// idlePane returns the first pane whose shell waits at its prompt, or nil.
func (l *Launcher) idlePane(ctx context.Context, panes []herdr.Pane) (*herdr.Pane, error) {
	for i, p := range panes {
		if p.Agent != "" {
			continue
		}
		ok, err := l.Herdr.AtPrompt(ctx, p.PaneID)
		if err != nil {
			return nil, err //nolint:wrapcheck
		}
		if ok {
			return &panes[i], nil
		}
	}
	return nil, nil //nolint:nilnil
}

// changeDir changes the directory of the shell waiting at its prompt in the pane to dir, and
// reports whether it's there. The input left at the prompt must be cleared before anything is
// typed: otherwise what is typed is appended to it, and they run as one command.
//
// The directory is changed even when the shell is already in dir: when dir was removed and
// created again, such as a worktree, the shell is still in the removed one, whose path is the
// same.
func (l *Launcher) changeDir(ctx context.Context, paneID, dir string) (bool, error) {
	// A control character would be taken as a key by the shell even in quotes.
	if strings.ContainsFunc(dir, unicode.IsControl) {
		return false, nil
	}
	// The pane is no longer that of the session resumed there before, if any.
	l.forgetSessionsOf(paneID)
	if err := l.Herdr.ClearInput(ctx, paneID); err != nil {
		return false, err //nolint:wrapcheck
	}
	if err := l.Herdr.RunInPane(ctx, paneID, "cd -- "+shellQuote(dir)); err != nil {
		return false, err //nolint:wrapcheck
	}
	return l.waitDir(ctx, paneID, dir)
}

// waitDir waits until the directory of the pane is dir, and reports whether it is.
func (l *Launcher) waitDir(ctx context.Context, paneID, dir string) (bool, error) {
	timeout := l.DirTimeout
	if timeout <= 0 {
		timeout = defaultDirTimeout
	}
	deadline := time.Now().Add(timeout)
	for {
		p, err := l.Herdr.GetPane(ctx, paneID)
		if err != nil {
			return false, err //nolint:wrapcheck
		}
		if sameDir(p.Dir, dir) {
			return true, nil
		}
		if !time.Now().Add(l.retryInterval()).Before(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err() //nolint:wrapcheck
		case <-time.After(l.retryInterval()):
		}
	}
}

// sameDir reports whether the paths are the same directory. herdr reports a path whose
// symbolic links are resolved, such as /private/tmp for /tmp.
func sameDir(a, b string) bool {
	return resolvePath(a) == resolvePath(b)
}

func resolvePath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// focusStarted focuses the pane Claude Code was started in when the tab already existed,
// because bringing the tab to the front doesn't choose the pane in it. Claude Code waiting at a
// dialog is focused too. A failure is only logged: Claude Code has started.
func (l *Launcher) focusStarted(ctx context.Context, logger *slog.Logger, job *launchJob, paneID string, err error) {
	if !job.existingTab || (err != nil && !isBlocked(err)) {
		return
	}
	if err := l.Herdr.Focus(ctx, paneID); err != nil {
		logger.Warn("focus the pane Claude Code was started in", "error", err, "tab", job.tabLabel)
	}
}

// markStartingTab marks Claude Code being started in the tab labeled label, and returns false
// if it already is. The sessions and the tasks being started are marked too, but session of
// task.yaml may change while one is starting. Then another request for the task would find the
// shell of the first, before Claude Code is typed into it, and type into it too.
func (l *Launcher) markStartingTab(label string) bool {
	l.startingMu.Lock()
	defer l.startingMu.Unlock()
	if _, ok := l.startingTabs[label]; ok {
		return false
	}
	if l.startingTabs == nil {
		l.startingTabs = map[string]struct{}{}
	}
	l.startingTabs[label] = struct{}{}
	return true
}

func (l *Launcher) endStartingTab(label string) {
	l.startingMu.Lock()
	defer l.startingMu.Unlock()
	delete(l.startingTabs, label)
}

func alreadyStartingTab(label string) *focusResponse {
	return &focusResponse{Result: resumeAlreadyStarting, Message: "Claude Code is already starting in the tab " + label}
}

// forgetSessionsOf forgets the sessions resumed in the pane, which is about to run another
// one. Otherwise opening them, or an event of their pull requests, would go to that one.
func (l *Launcher) forgetSessionsOf(paneID string) {
	l.resumeMu.Lock()
	defer l.resumeMu.Unlock()
	for session, p := range l.resumedPanes {
		if p == paneID {
			delete(l.resumedPanes, session)
		}
	}
}
