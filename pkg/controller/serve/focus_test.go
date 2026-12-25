package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// fakeHerdr stands in for herdr. Its methods may be called by requests running at once.
type fakeHerdr struct {
	mu sync.Mutex

	agents  []herdr.Agent
	listErr error
	// agentLists counts the calls of ListAgents, which aren't recorded in calls.
	agentLists int
	// agentsListed, if not nil, is sent to when ListAgents is called, and agentsRelease, if
	// not nil, holds ListAgents until it's closed after that.
	agentsListed  chan struct{}
	agentsRelease chan struct{}
	focusErr      error
	focused       []string

	// For launching. calls records the calls in order.
	workspaceErr error
	createErr    error
	// startErrs are returned by the calls of StartAgent in order, then nil.
	startErrs []error
	promptErr error
	calls     []string
	starts    int
	prompted  string
	// prompts are the prompts sent, as "<target>: <text>", and promptErrs the errors Prompt
	// returns by target, before promptErr.
	prompts    []string
	promptErrs map[string]error
	// agent is the name of the last agent started, and args its arguments.
	agent string
	args  []string

	// paneAgents are the agents PaneAgent returns by pane; a pane missing here is closed.
	paneAgents map[string]*herdr.Agent
	// paneAgentErr, if not nil, is returned by PaneAgent for a pane missing in paneAgents.
	paneAgentErr error

	// tabs are the tabs ListTabs returns. CreateTab adds the tab it creates, as tab w1:tN.
	tabs        []herdr.Tab
	tabsErr     error
	focusTabErr error
	// tabListed, if not nil, is sent to when ListTabs is called.
	tabListed chan struct{}
	// createRelease, if not nil, holds CreateTab until it's closed, before the tab is added.
	createRelease chan struct{}
	// startRelease, if not nil, holds StartAgent until it's closed, after the call is recorded.
	startRelease chan struct{}

	// panes are the panes ListPanes returns. CreateTab adds the pane it creates, w1:p9.
	panes    []herdr.Pane
	panesErr error
	// busyPanes are the panes whose shell runs a command, and atPromptErr, if not nil, is
	// returned by AtPrompt.
	busyPanes   []string
	atPromptErr error
	clearErr    error
	runErr      error
	splitErr    error
	// cdFails makes cd in a pane leave its directory as it is.
	cdFails bool

	// workspaces are the workspaces ListWorkspaces returns. CreateWorkspace adds the workspace
	// it creates, as workspace wN with tab wN:t1 and pane wN:p1, N counting from 2.
	workspaces         []herdr.Workspace
	listWorkspacesErr  error
	createWorkspaceErr error
	renameErr          error
	// workspaceListed, if not nil, is sent to when ListWorkspaces is called.
	workspaceListed chan struct{}
	// createWorkspaceRelease, if not nil, holds CreateWorkspace until it's closed, before the
	// workspace is added.
	createWorkspaceRelease chan struct{}
}

func (f *fakeHerdr) ListWorkspaces(context.Context) ([]herdr.Workspace, error) {
	f.record("workspace list")
	if f.workspaceListed != nil {
		f.workspaceListed <- struct{}{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.workspaces), f.listWorkspacesErr
}

func (f *fakeHerdr) CreateWorkspace(_ context.Context, cwd, label string) (string, string, error) {
	f.record("workspace create " + cwd + " " + label)
	if f.createWorkspaceRelease != nil {
		<-f.createWorkspaceRelease
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createWorkspaceErr != nil {
		return "", "", f.createWorkspaceErr
	}
	id := fmt.Sprintf("w%d", len(f.workspaces)+2)
	f.workspaces = append(f.workspaces, herdr.Workspace{WorkspaceID: id, Label: label})
	f.tabs = append(f.tabs, herdr.Tab{TabID: id + ":t1", WorkspaceID: id})
	return id + ":t1", id + ":p1", nil
}

func (f *fakeHerdr) RenameTab(_ context.Context, tabID, label string) error {
	f.record("tab rename " + tabID + " " + label)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.renameErr != nil {
		return f.renameErr
	}
	for i := range f.tabs {
		if f.tabs[i].TabID == tabID {
			f.tabs[i].Label = label
		}
	}
	return nil
}

func (f *fakeHerdr) PaneWorkspace(_ context.Context, paneID string) (string, error) {
	f.record("pane get " + paneID)
	return "w1", f.workspaceErr
}

func (f *fakeHerdr) CreateTab(_ context.Context, workspaceID, cwd, label string) (string, error) {
	f.record("tab create " + workspaceID + " " + cwd + " " + label)
	if f.createRelease != nil {
		<-f.createRelease
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr == nil {
		f.tabs = append(f.tabs, herdr.Tab{TabID: "w1:tN", Label: label, WorkspaceID: workspaceID})
		f.panes = append(f.panes, herdr.Pane{PaneID: "w1:p9", TabID: "w1:tN", WorkspaceID: workspaceID, Dir: cwd})
	}
	return "w1:p9", f.createErr
}

func (f *fakeHerdr) ListTabs(context.Context) ([]herdr.Tab, error) {
	f.record("tab list")
	if f.tabListed != nil {
		f.tabListed <- struct{}{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.tabs), f.tabsErr
}

func (f *fakeHerdr) FocusTab(_ context.Context, tabID string) error {
	f.record("tab focus " + tabID)
	return f.focusTabErr
}

func (f *fakeHerdr) ListPanes(context.Context) ([]herdr.Pane, error) {
	f.record("pane list")
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.panes), f.panesErr
}

// GetPane isn't recorded, because how many times it's called depends on the time.
func (f *fakeHerdr) GetPane(_ context.Context, paneID string) (*herdr.Pane, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.panes {
		if p.PaneID == paneID {
			return &p, nil
		}
	}
	return nil, &herdr.Error{Code: herdr.CodePaneNotFound, Message: "pane " + paneID + " not found"}
}

func (f *fakeHerdr) AtPrompt(_ context.Context, paneID string) (bool, error) {
	f.record("pane process-info " + paneID)
	return !slices.Contains(f.busyPanes, paneID), f.atPromptErr
}

func (f *fakeHerdr) ClearInput(_ context.Context, paneID string) error {
	f.record("pane clear " + paneID)
	return f.clearErr
}

func (f *fakeHerdr) RunInPane(_ context.Context, paneID, command string) error {
	f.record("pane run " + paneID + " " + command)
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.panes {
		if f.panes[i].PaneID == paneID && !f.cdFails {
			f.panes[i].Dir = strings.Trim(strings.TrimPrefix(command, "cd -- "), "'")
		}
	}
	return f.runErr
}

func (f *fakeHerdr) SplitPane(_ context.Context, paneID, cwd string) (string, error) {
	f.record("pane split " + paneID + " " + cwd)
	return "w1:p20", f.splitErr
}

func (f *fakeHerdr) StartAgent(_ context.Context, name, paneID string, _ time.Duration, args ...string) error {
	f.record("agent start " + paneID)
	if f.startRelease != nil {
		<-f.startRelease
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agent = name
	f.args = args
	if !agentNamePattern.MatchString(name) {
		return errors.New("invalid agent name " + name)
	}
	f.starts++
	if f.starts <= len(f.startErrs) {
		return f.startErrs[f.starts-1]
	}
	return nil
}

func (f *fakeHerdr) Prompt(_ context.Context, target, text string) error {
	f.record("agent prompt")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompted = text
	f.prompts = append(f.prompts, target+": "+text)
	if err, ok := f.promptErrs[target]; ok {
		return err
	}
	return f.promptErr
}

func (f *fakeHerdr) PaneAgent(_ context.Context, paneID string) (*herdr.Agent, error) {
	f.record("pane agent " + paneID)
	f.mu.Lock()
	defer f.mu.Unlock()
	if a, ok := f.paneAgents[paneID]; ok {
		return a, nil
	}
	if f.paneAgentErr != nil {
		return nil, f.paneAgentErr
	}
	return nil, &herdr.Error{Code: herdr.CodePaneNotFound, Message: "pane " + paneID + " not found"}
}

func (f *fakeHerdr) ListAgents(context.Context) ([]herdr.Agent, error) {
	f.mu.Lock()
	f.agentLists++
	f.mu.Unlock()
	if f.agentsListed != nil {
		f.agentsListed <- struct{}{}
	}
	if f.agentsRelease != nil {
		<-f.agentsRelease
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.agents), f.listErr
}

func (f *fakeHerdr) Focus(_ context.Context, paneID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.focused = append(f.focused, paneID)
	return f.focusErr
}

func (f *fakeHerdr) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

type focusResult struct {
	Result  string `json:"result"`
	Message string `json:"message"`
}

func postOpen(t *testing.T, h http.Handler, body, contentType, origin string) *httptest.ResponseRecorder {
	t.Helper()
	return postFocusPath(t, h, "/open", body, contentType, origin)
}

func postFocusPath(t *testing.T, h http.Handler, path, body, contentType, origin string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8080"
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func focusTasksDir(t *testing.T) string {
	t.Helper()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "none", "name: none\n")
	writeTask(t, dir, "one", "name: one\nsession: s1\n")
	writeTask(t, dir, "two", "name: two\nparent_session: s1\nsession: s2\n")
	return dir
}

type focusCase struct {
	name        string
	task        string
	herdr       *fakeHerdr
	want        focusResult
	wantFocused []string
}

// focusAgents are the agents the fake herdr lists in TestFocus.
func focusAgents() []herdr.Agent {
	return []herdr.Agent{
		{PaneID: "w1:p0", Kind: "saki", SessionID: "s2"},
		{PaneID: "w1:p1", Kind: "claude", SessionID: "s1"},
		{PaneID: "w1:p2", Kind: "claude"},
		{PaneID: "w1:p3", Kind: "claude", SessionID: "s2"},
		{PaneID: "w1:p4", Kind: "claude", SessionID: "s2"},
	}
}

func focusCases() []focusCase {
	return append(focusFoundCases(), focusNotFocusedCases()...)
}

// focusFoundCases are the cases which find a pane.
func focusFoundCases() []focusCase {
	agents := focusAgents()
	return []focusCase{
		{
			name:        "one session",
			task:        "one",
			herdr:       &fakeHerdr{agents: agents},
			want:        focusResult{Result: "focused", Message: "Focused the pane of one"},
			wantFocused: []string{"w1:p1"},
		},
		{
			// session wins over parent_session; other agents than claude are ignored, and
			// the first pane herdr lists wins among panes with the same session.
			name:        "session, not parent_session",
			task:        "two",
			herdr:       &fakeHerdr{agents: agents},
			want:        focusResult{Result: "focused", Message: "Focused the pane of two"},
			wantFocused: []string{"w1:p3"},
		},
	}
}

// focusNotFocusedCases are the cases which don't focus a pane, or fail to.
func focusNotFocusedCases() []focusCase {
	agents := focusAgents()
	return []focusCase{
		{
			name:  "no session",
			task:  "none",
			herdr: &fakeHerdr{agents: agents},
			want:  focusResult{Result: "no_session", Message: "none has no Claude Code session"},
		},
		{
			// The pane of parent_session, the session of another task, isn't focused.
			name:  "only parent_session has a pane",
			task:  "two",
			herdr: &fakeHerdr{agents: agents[:2]},
			want:  focusResult{Result: "not_found", Message: "No herdr pane for the sessions of two"},
		},
		{
			name:  "no pane",
			task:  "one",
			herdr: &fakeHerdr{agents: agents[2:]},
			want:  focusResult{Result: "not_found", Message: "No herdr pane for the sessions of one"},
		},
		{
			name:  "unknown task",
			task:  "../one",
			herdr: &fakeHerdr{agents: agents},
			want:  focusResult{Result: "unknown_task", Message: "../one isn't found"},
		},
		{
			name:  "herdr not running",
			task:  "one",
			herdr: &fakeHerdr{listErr: &herdr.Error{Code: herdr.CodeServerNotRunning, Message: "not running"}},
			want:  focusResult{Result: "unavailable", Message: "herdr isn't running"},
		},
		{
			name:  "list fails",
			task:  "one",
			herdr: &fakeHerdr{listErr: errors.New("exec: herdr not found")},
			want:  focusResult{Result: "error", Message: "Failed to focus the pane: exec: herdr not found"},
		},
		{
			name:        "focus fails",
			task:        "one",
			herdr:       &fakeHerdr{agents: agents, focusErr: &herdr.Error{Code: "agent_not_found", Message: "agent w1:p1 not found"}},
			want:        focusResult{Result: "error", Message: "Failed to focus the pane: agent w1:p1 not found"},
			wantFocused: []string{"w1:p1"},
		},
	}
}

func TestOpen(t *testing.T) {
	t.Parallel()
	tests := focusCases()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", focusTasksDir(t), nil, tt.herdr, nil)
			body, err := json.Marshal(map[string]string{"task": tt.task})
			if err != nil {
				t.Fatal(err)
			}
			rec := postOpen(t, h, string(body), "application/json", "http://127.0.0.1:8080")
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			got := focusResult{}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantFocused, tt.herdr.focused); diff != "" {
				t.Errorf("focused panes (-want +got):\n%s", diff)
			}
		})
	}
}

func TestOpenRejected(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		body        string
		contentType string
		origin      string
		want        int
	}{
		{name: "another origin", body: `{"task":"one"}`, contentType: "application/json", origin: "http://evil.example.com", want: http.StatusForbidden},
		{name: "a sandboxed document", body: `{"task":"one"}`, contentType: "application/json", origin: "null", want: http.StatusForbidden},
		{name: "form", body: "task=one", contentType: "application/x-www-form-urlencoded", want: http.StatusForbidden},
		{name: "text plain", body: `{"task":"one"}`, contentType: "text/plain", want: http.StatusForbidden},
		{name: "no content type", body: `{"task":"one"}`, want: http.StatusForbidden},
		{name: "invalid JSON", body: `{`, contentType: "application/json", want: http.StatusBadRequest},
		{name: "no task", body: `{}`, contentType: "application/json; charset=utf-8", origin: "http://localhost:8080", want: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &fakeHerdr{agents: []herdr.Agent{{PaneID: "w1:p1", Kind: "claude", SessionID: "s1"}}}
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", focusTasksDir(t), nil, f, nil)
			rec := postOpen(t, h, tt.body, tt.contentType, tt.origin)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if len(f.focused) != 0 {
				t.Errorf("focused %v on a rejected request", f.focused)
			}
		})
	}
}
