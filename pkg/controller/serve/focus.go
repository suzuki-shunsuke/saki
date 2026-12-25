package serve

import (
	"context"
	"encoding/json"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// Herdr finds and focuses the panes of coding agents and the tabs, and starts Claude Code in
// a new or existing tab.
// *herdr.Client implements it.
type Herdr interface {
	ListAgents(ctx context.Context) ([]herdr.Agent, error)
	Focus(ctx context.Context, paneID string) error
	PaneWorkspace(ctx context.Context, paneID string) (string, error)
	StartAgent(ctx context.Context, name, paneID string, wait time.Duration, args ...string) error
	PaneAgent(ctx context.Context, paneID string) (*herdr.Agent, error)
	Prompt(ctx context.Context, target, text string) error
	Tabs
	Workspaces
	Panes
}

// Tabs finds, focuses, and creates tabs.
type Tabs interface {
	ListTabs(ctx context.Context) ([]herdr.Tab, error)
	FocusTab(ctx context.Context, tabID string) error
	CreateTab(ctx context.Context, workspaceID, cwd, label string) (string, error)
}

// Panes finds the panes of an existing tab and prepares one of them to start Claude Code in.
type Panes interface {
	ListPanes(ctx context.Context) ([]herdr.Pane, error)
	GetPane(ctx context.Context, paneID string) (*herdr.Pane, error)
	AtPrompt(ctx context.Context, paneID string) (bool, error)
	ClearInput(ctx context.Context, paneID string) error
	RunInPane(ctx context.Context, paneID, command string) error
	SplitPane(ctx context.Context, paneID, cwd string) (string, error)
}

// Workspaces finds and creates the workspace of a repository, where the tabs of the sessions
// about the repository are created.
type Workspaces interface {
	ListWorkspaces(ctx context.Context) ([]herdr.Workspace, error)
	CreateWorkspace(ctx context.Context, cwd, label string) (string, string, error)
	RenameTab(ctx context.Context, tabID, label string) error
}

// The results of an open request, besides those of resuming a session and starting a new one.
const (
	focusFocused     = "focused"
	focusNoSession   = "no_session"
	focusNotFound    = "not_found"
	focusUnavailable = "unavailable"
	focusError       = "error"
	focusUnknownTask = "unknown_task"
)

// claudeAgent is the kind of the agent herdr gives Claude Code.
const claudeAgent = "claude"

// herdrNotRunningMessage is shown when herdr's server isn't running.
const herdrNotRunningMessage = "herdr isn't running"

// resultBadRequest is the result of a request from the page whose body is invalid.
const resultBadRequest = "bad_request"

// maxTaskRequestSize limits the body of a request from the page, which only holds a task name.
const maxTaskRequestSize = 1 << 16

// taskRequest is the body of a request from the page about a task, such as an open request.
type taskRequest struct {
	Task string `json:"task"`
}

type focusResponse struct {
	Result  string `json:"result"`
	Message string `json:"message"`
}

// openTask opens the task's Claude Code session, session of task.yaml, when its open button
// is clicked. dir is the task's directory name. It opens the task as openSession does, and
// when the session can't be resumed at all, the message tells how to empty session.
func openTask(ctx context.Context, logger *slog.Logger, h Herdr, l *Launcher, tasksDir, dir string) *focusResponse {
	t := findTask(tasksDir, dir)
	if t == nil {
		return unknownTask(dir)
	}
	return openSessionWithHint(ctx, logger, h, l, tasksDir, t)
}

// openSessionWithHint opens the task t as openSession does, and when its session can't be
// resumed at all, tells how to empty session.
func openSessionWithHint(ctx context.Context, logger *slog.Logger, h Herdr, l *Launcher, tasksDir string, t *task.Task) *focusResponse {
	res := openSession(ctx, logger, h, l, tasksDir, t)
	if l != nil && cannotResume(res.Result) {
		res.Message += clearSessionHint(l.absPath(tasksDir), t.Dir)
	}
	return res
}

// openSession opens the Claude Code session of the task t, session of task.yaml.
// parent_session isn't opened: the parent button opens it (see openParent). It focuses the
// herdr pane of the session. When the session has no pane, it focuses the pane l resumed the
// session in before, or a pane in the task's tab (see focusTaskTab), and otherwise l resumes
// the session in the task's tab, which is created when there is none; without l, only the task's tab is looked for, and it's reported
// as not found. When the task has no session, l focuses a Claude Code pane in the task's tab
// or starts a new session (see openWithoutSession); without l, it's reported as no session.
func openSession(ctx context.Context, logger *slog.Logger, h Herdr, l *Launcher, tasksDir string, t *task.Task) *focusResponse {
	sessions := taskSessions(t)
	if len(sessions) == 0 {
		if l == nil {
			return &focusResponse{Result: focusNoSession, Message: t.Dir + " has no Claude Code session"}
		}
		return l.openWithoutSession(ctx, logger, tasksDir, t)
	}
	agents, err := h.ListAgents(ctx)
	if err != nil {
		return herdrFailure(logger, err)
	}
	paneID := findPane(agents, sessions)
	if paneID == "" {
		return resumeTask(ctx, logger, h, l, t, sessions[len(sessions)-1], agents)
	}
	if err := h.Focus(ctx, paneID); err != nil {
		return herdrFailure(logger, err)
	}
	return &focusResponse{Result: focusFocused, Message: "Focused the pane of " + t.Dir}
}

func unknownTask(dir string) *focusResponse {
	return &focusResponse{Result: focusUnknownTask, Message: dir + " isn't found"}
}

// resumeTask resumes the session of the task t with l. Without l, it focuses a pane in the
// task's tab, or reports that no pane was found. agents are the agents herdr listed.
func resumeTask(ctx context.Context, logger *slog.Logger, h Herdr, l *Launcher, t *task.Task, session string, agents []herdr.Agent) *focusResponse {
	if l == nil {
		if res := focusTaskTab(ctx, logger, h, agents, t); res != nil {
			return res
		}
		return &focusResponse{Result: focusNotFound, Message: "No herdr pane for the sessions of " + t.Dir}
	}
	// As with a launch, resuming goes on even if the browser goes away, because stopping
	// halfway would leave a tab without Claude Code.
	res := l.resume(context.WithoutCancel(ctx), logger, t, session, agents)
	if res.Result != launchError {
		logger.Info("resume the Claude Code session of the task", "task", t.Dir, "result", res.Result, "message", res.Message)
	}
	return res
}

// findTask returns the task in the directory dir, or nil. dir is only compared with the
// names of the task directories, so a path such as "../x" just isn't found.
func findTask(tasksDir, dir string) *task.Task {
	result, err := task.Read(tasksDir)
	if err != nil {
		return nil
	}
	for _, t := range result.Tasks {
		if t.Dir == dir {
			return t
		}
	}
	return nil
}

// focusTaskTab focuses a Claude Code pane in the tab saki gives the task's sessions, "task
// <task id>" (see focusLabeledTab). A review of pr-review with the URL of a pull request in
// pull_requests isn't looked for: its tab is that of the review of the pull request (see
// sessionTab). It returns nil when no pane is found. agents are the agents herdr listed.
func focusTaskTab(ctx context.Context, logger *slog.Logger, h Herdr, agents []herdr.Agent, t *task.Task) *focusResponse {
	label, reuse, _ := sessionTab(t)
	if reuse {
		return nil
	}
	return focusLabeledTab(ctx, logger, h, agents, label)
}

// focusLabeledTab focuses a Claude Code pane in a tab labeled label, when no pane of the
// session to open was found. A pane whose session herdr doesn't know is preferred, because it
// may run the session: it is a session started by the open button without herdr's Claude Code
// integration, which tells herdr the session of each pane. Otherwise a pane running another
// session is focused, such as that after /clear, because the tab was made for the task. It
// returns nil when no pane is found, without listing the tabs when no Claude Code runs. agents
// are the agents herdr listed.
func focusLabeledTab(ctx context.Context, logger *slog.Logger, h Herdr, agents []herdr.Agent, label string) *focusResponse {
	if !slices.ContainsFunc(agents, isClaude) {
		return nil
	}
	tabs, err := h.ListTabs(ctx)
	if err != nil {
		return herdrFailure(logger, err)
	}
	tabIDs := labeledTabIDs(tabs, func(l string) bool { return l == label })
	paneID := findTabPane(agents, isUnknownClaude, tabIDs)
	other := paneID == ""
	if other {
		paneID = findTabPane(agents, isClaude, tabIDs)
	}
	if paneID == "" {
		return nil
	}
	if err := h.Focus(ctx, paneID); err != nil {
		return herdrFailure(logger, err)
	}
	return focusedTabPane(label, other)
}

// focusedTabPane is the response when a Claude Code pane in the tab labeled label was focused.
// other is true when it runs another session than the one to open.
func focusedTabPane(label string, other bool) *focusResponse {
	msg := "Focused the pane in the tab " + label
	if other {
		msg += ", which runs another session"
	}
	return &focusResponse{Result: focusFocused, Message: msg}
}

// findLabeledTabPane returns the first pane that accept accepts in a tab whose label match
// accepts, or "". The tabs aren't listed when accept accepts no agent. agents are the agents
// herdr listed.
func findLabeledTabPane(ctx context.Context, h Herdr, agents []herdr.Agent, accept func(herdr.Agent) bool, match func(label string) bool) (string, error) {
	if !slices.ContainsFunc(agents, accept) {
		return "", nil
	}
	tabs, err := h.ListTabs(ctx)
	if err != nil {
		return "", err //nolint:wrapcheck
	}
	return findTabPane(agents, accept, labeledTabIDs(tabs, match)), nil
}

// labeledTabIDs returns the IDs of the tabs whose label match accepts.
func labeledTabIDs(tabs []herdr.Tab, match func(label string) bool) map[string]struct{} {
	tabIDs := map[string]struct{}{}
	for _, tab := range tabs {
		if match(tab.Label) {
			tabIDs[tab.TabID] = struct{}{}
		}
	}
	return tabIDs
}

// isClaude reports whether the agent is Claude Code.
func isClaude(a herdr.Agent) bool {
	return a.Kind == claudeAgent
}

// isUnknownClaude reports whether the agent is Claude Code whose session herdr doesn't know.
func isUnknownClaude(a herdr.Agent) bool {
	return a.Kind == claudeAgent && a.SessionID == ""
}

// findTabPane returns the first pane that accept accepts in one of the tabs, or "".
func findTabPane(agents []herdr.Agent, accept func(herdr.Agent) bool, tabIDs map[string]struct{}) string {
	for _, a := range agents {
		if !accept(a) {
			continue
		}
		if _, ok := tabIDs[a.TabID]; ok {
			return a.PaneID
		}
	}
	return ""
}

// findPane returns the pane of the session written last that has a Claude Code pane, or
// "". When panes share a session ID, the first one herdr lists wins.
func findPane(agents []herdr.Agent, sessions []string) string {
	panes := make(map[string]string, len(agents))
	for _, a := range agents {
		if a.Kind != claudeAgent || a.SessionID == "" {
			continue
		}
		if _, ok := panes[a.SessionID]; !ok {
			panes[a.SessionID] = a.PaneID
		}
	}
	for _, session := range slices.Backward(sessions) {
		if paneID, ok := panes[session]; ok {
			return paneID
		}
	}
	return ""
}

func herdrFailure(logger *slog.Logger, err error) *focusResponse {
	if herdr.IsNotRunning(err) {
		return &focusResponse{Result: focusUnavailable, Message: herdrNotRunningMessage}
	}
	logger.Error("focus the herdr pane", "error", err)
	return &focusResponse{Result: focusError, Message: "Failed to focus the pane: " + err.Error()}
}

// serveOpen handles POST /open.
func serveOpen(w http.ResponseWriter, r *http.Request, logger *slog.Logger, h Herdr, l *Launcher, tasksDir string) {
	dir, ok := readTaskRequest(w, r, logger)
	if !ok {
		return
	}
	writeJSON(w, logger, http.StatusOK, openTask(r.Context(), logger, h, l, tasksDir, dir))
}

// readTaskRequest reads the task directory name of a request from the page, such as an open
// request. It rejects a request from another site with 403 and an invalid body with 400,
// and returns false then.
func readTaskRequest(w http.ResponseWriter, r *http.Request, logger *slog.Logger) (string, bool) {
	if !isLocalJSONRequest(r) {
		http.Error(w, "forbidden request", http.StatusForbidden)
		return "", false
	}
	req := &taskRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTaskRequestSize)).Decode(req); err != nil || req.Task == "" {
		writeJSON(w, logger, http.StatusBadRequest, &focusResponse{Result: resultBadRequest, Message: msgInvalidRequest})
		return "", false
	}
	return req.Task, true
}

// isLocalJSONRequest reports whether the request comes from this server's page and has a
// JSON body. Another site's page can't send JSON without a CORS preflight, which this
// server doesn't allow, and the Origin check rejects a cross-site request the browser
// labels.
func isLocalJSONRequest(r *http.Request) bool {
	return isLocalOrigin(r.Header.Get("Origin")) && isJSON(r.Header.Get("Content-Type"))
}

// isLocalOrigin reports whether the Origin header is absent or names the loopback host.
func isLocalOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return isLoopbackHost(u.Host)
}

func isJSON(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && mediaType == "application/json"
}

func writeJSON(w http.ResponseWriter, logger *slog.Logger, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logger.Error("write the response", "error", err)
	}
}

// taskSessions returns the sessions whose panes are looked for to open the task t or to send
// it an event: session of task.yaml, or none when it's empty. parent_session isn't one of
// them, because it's the session of another task.
func taskSessions(t *task.Task) []string {
	if t.Session == "" {
		return nil
	}
	return []string{t.Session}
}
