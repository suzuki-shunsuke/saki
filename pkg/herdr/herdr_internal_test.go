package herdr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// fakeTimeout limits each call of a fake herdr. It's longer than the timeout of the real one,
// because starting a process can take seconds when go test ./... runs many tests at once
// (seen on macOS).
const fakeTimeout = time.Minute

// fakeHerdr writes a script standing in for the herdr command.
func fakeHerdr(t *testing.T, script string) *Client {
	t.Helper()
	path := filepath.Join(t.TempDir(), "herdr")
	// Hold ForkLock while the file is open for writing, so that a child forked by a parallel test
	// doesn't inherit the fd and make exec fail with ETXTBSY.
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o700) //nolint:gosec
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return &Client{command: path, timeout: fakeTimeout}
}

func TestClientListAgents(t *testing.T) {
	t.Parallel()
	c := fakeHerdr(t, `[ "$1 $2" = "agent list" ] || exit 9
echo '{"result":{"agents":[{"agent":"claude","pane_id":"w1:p1","agent_session":{"value":"s1"}}]}}'`)
	agents, err := c.ListAgents(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].PaneID != "w1:p1" || agents[0].SessionID != "s1" {
		t.Errorf("ListAgents() = %+v", agents)
	}
}

func TestClientFocusPassesPaneID(t *testing.T) {
	t.Parallel()
	// The pane ID is passed as one argument without a shell.
	c := fakeHerdr(t, `[ "$#" = 3 ] && [ "$1 $2" = "agent focus" ] && [ "$3" = 'w1:p1; echo x' ] || exit 9`)
	if err := c.Focus(t.Context(), "w1:p1; echo x"); err != nil {
		t.Errorf("Focus() = %v", err)
	}
}

func TestClientError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		script     string
		wantMsg    string
		notRunning bool
	}{
		{
			name:    "herdr error",
			script:  `echo '{"error":{"code":"agent_not_found","message":"agent w1:p9 not found"},"id":"x"}' >&2; exit 1`,
			wantMsg: "agent w1:p9 not found",
		},
		{
			name:       "server not running",
			script:     `echo '{"error":{"code":"server_not_running","message":"herdr server is not running"}}' >&2; exit 1`,
			wantMsg:    "herdr server is not running",
			notRunning: true,
		},
		{
			name:    "not JSON",
			script:  `echo 'error: unexpected argument' >&2; exit 2`,
			wantMsg: "error: unexpected argument: exit status 2",
		},
		{
			name:    "no output",
			script:  `exit 3`,
			wantMsg: "run herdr: exit status 3",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := fakeHerdr(t, tt.script).Focus(t.Context(), "w1:p1")
			if err == nil {
				t.Fatal("Focus() returned no error")
			}
			if err.Error() != tt.wantMsg {
				t.Errorf("error = %q, want %q", err.Error(), tt.wantMsg)
			}
			if IsNotRunning(err) != tt.notRunning {
				t.Errorf("IsNotRunning() = %v, want %v", IsNotRunning(err), tt.notRunning)
			}
		})
	}
}

func TestNewTimeout(t *testing.T) {
	t.Parallel()
	if got := New().timeout; got != 30*time.Second {
		t.Errorf("timeout = %s, want 30s", got)
	}
}

func TestClientTimeout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		call func(c *Client) error
		want string
	}{
		{
			name: "the text of a prompt isn't shown",
			call: func(c *Client) error { return c.Prompt(t.Context(), "task-x", "the text") },
			want: "herdr agent prompt timed out after 100ms",
		},
		{
			name: "output",
			call: func(c *Client) error {
				_, err := c.GetPane(t.Context(), "w1:p1")
				return err
			},
			want: "herdr pane get timed out after 100ms",
		},
		{
			// The wait cancels startMargin out, so that the Client's timeout is the limit.
			name: "start",
			call: func(c *Client) error { return c.StartAgent(t.Context(), "task-x", "w1:p1", -startMargin) },
			want: "herdr agent start timed out after 100ms",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := fakeHerdr(t, "exec sleep 60")
			c.timeout = 100 * time.Millisecond
			err := tt.call(c)
			if err == nil {
				t.Fatal("no error")
			}
			if err.Error() != tt.want {
				t.Errorf("error = %q, want %q", err.Error(), tt.want)
			}
		})
	}
}

func TestTimeoutError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  *timeoutError
		want string
	}{
		{
			name: "no stderr",
			err:  &timeoutError{command: "agent prompt", limit: 30 * time.Second},
			want: "herdr agent prompt timed out after 30s",
		},
		{
			name: "stderr",
			err:  &timeoutError{command: "agent prompt", limit: 30 * time.Second, stderr: "a warning"},
			want: "herdr agent prompt timed out after 30s: a warning",
		},
		{
			name: "fraction",
			err:  &timeoutError{command: "agent start", limit: 64871234567 * time.Nanosecond},
			want: "herdr agent start timed out after 1m4.9s",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

// The end of the caller's context isn't reported as the limit of the call.
func TestClientCallerContext(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		cancel bool
	}{
		{name: "cancelled", cancel: true},
		{name: "expired"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			if tt.cancel {
				cancel()
			}
			err := fakeHerdr(t, "exec sleep 60").Focus(ctx, "w1:p1")
			if err == nil {
				t.Fatal("no error")
			}
			if _, ok := errors.AsType[*timeoutError](err); ok {
				t.Errorf("Focus() = %v, want an error other than the timeout", err)
			}
		})
	}
}

func TestClientMissingCommand(t *testing.T) {
	t.Parallel()
	c := &Client{command: filepath.Join(t.TempDir(), "no-herdr"), timeout: fakeTimeout}
	_, err := c.ListAgents(t.Context())
	if err == nil || errors.As(err, new(*Error)) {
		t.Errorf("ListAgents() = %v, want a non-herdr error", err)
	}
}

func TestClientLaunchCommands(t *testing.T) {
	t.Parallel()
	// Each command checks its arguments; the prompt text is one argument, even with a
	// newline and shell syntax.
	c := fakeHerdr(t, `case "$1 $2" in
"pane get") [ "$3" = w1:p1 ] || exit 9; echo '{"result":{"pane":{"pane_id":"w1:p1","workspace_id":"w3"}}}' ;;
"tab create") [ "$*" = "tab create --workspace w3 --cwd /repo/saki --label new task --focus" ] || exit 9
  echo '{"result":{"root_pane":{"pane_id":"w3:p7"},"tab":{"tab_id":"w3:t2"},"type":"tab_created"}}' ;;
"agent start") [ "$*" = "agent start task-x --kind claude --pane w3:p7 --timeout 1500" ] || [ "$*" = "agent start resume-x --kind claude --pane w3:p7 --timeout 1500 -- --resume 0b7c0c8e-1d2f-4a3b-9c4d-5e6f7a8b9c0d" ] || exit 9 ;;
"agent prompt") [ "$#" = 4 ] && [ "$3" = task-x ] && [ "$4" = "$(printf '/dev-flow x\n$(echo y); z')" ] || exit 9 ;;
*) exit 9 ;;
esac`)
	ctx := t.Context()
	ws, err := c.PaneWorkspace(ctx, "w1:p1")
	if err != nil || ws != "w3" {
		t.Fatalf("PaneWorkspace() = %q, %v", ws, err)
	}
	pane, err := c.CreateTab(ctx, "w3", "/repo/saki", "new task")
	if err != nil || pane != "w3:p7" {
		t.Fatalf("CreateTab() = %q, %v", pane, err)
	}
	if err := c.StartAgent(ctx, "task-x", "w3:p7", 1500*time.Millisecond); err != nil {
		t.Errorf("StartAgent() = %v", err)
	}
	// The arguments of Claude Code follow "--".
	if err := c.StartAgent(ctx, "resume-x", "w3:p7", 1500*time.Millisecond, "--resume", "0b7c0c8e-1d2f-4a3b-9c4d-5e6f7a8b9c0d"); err != nil {
		t.Errorf("StartAgent() with arguments = %v", err)
	}
	if err := c.Prompt(ctx, "task-x", "/dev-flow x\n$(echo y); z"); err != nil {
		t.Errorf("Prompt() = %v", err)
	}
}

func TestClientTabCommands(t *testing.T) {
	t.Parallel()
	// "tab list" lists every workspace's tabs, so it has no --workspace. The tab ID is
	// passed as one argument.
	c := fakeHerdr(t, `case "$1 $2" in
"tab list") [ "$#" = 2 ] || exit 9
  echo '{"result":{"tabs":[{"tab_id":"w3:t2","label":"review a/b#1","workspace_id":"w3"}]}}' ;;
"tab focus") [ "$#" = 3 ] && [ "$3" = 'w3:t2; echo x' ] || exit 9 ;;
*) exit 9 ;;
esac`)
	tabs, err := c.ListTabs(t.Context())
	if err != nil || len(tabs) != 1 || tabs[0].TabID != "w3:t2" || tabs[0].Label != "review a/b#1" {
		t.Fatalf("ListTabs() = %+v, %v", tabs, err)
	}
	if err := c.FocusTab(t.Context(), "w3:t2; echo x"); err != nil {
		t.Errorf("FocusTab() = %v", err)
	}
}

func TestClientPaneCommands(t *testing.T) {
	t.Parallel()
	c := fakeHerdr(t, `case "$*" in
"pane list")
  echo '{"result":{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","cwd":"/a","foreground_cwd":"/b","agent":"claude","agent_session":{"value":"s1"}},{"pane_id":"w1:p2","tab_id":"w1:t1","workspace_id":"w1","cwd":"/a","agent_status":"unknown"}]}}' ;;
"pane process-info --pane w1:p1") echo '{"result":{"process_info":{"shell_pid":10,"foreground_process_group_id":11}}}' ;;
"pane process-info --pane w1:p2") echo '{"result":{"process_info":{"shell_pid":10,"foreground_process_group_id":10}}}' ;;
"pane process-info --pane w1:p3") echo '{"result":{"process_info":{}}}' ;;
*) exit 9 ;;
esac`)
	ctx := t.Context()
	panes, err := c.ListPanes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []Pane{
		{PaneID: "w1:p1", TabID: "w1:t1", WorkspaceID: "w1", Dir: "/b", Agent: "claude", SessionID: "s1"},
		{PaneID: "w1:p2", TabID: "w1:t1", WorkspaceID: "w1", Dir: "/a"},
	}
	if diff := cmp.Diff(want, panes); diff != "" {
		t.Errorf("ListPanes() (-want +got):\n%s", diff)
	}
	// A command in the foreground, the shell in the foreground, and an unknown process.
	for pane, want := range map[string]bool{"w1:p1": false, "w1:p2": true, "w1:p3": false} {
		if got, err := c.AtPrompt(ctx, pane); err != nil || got != want {
			t.Errorf("AtPrompt(%s) = %v, %v, want %v", pane, got, err, want)
		}
	}
}

func TestClientTypeInPane(t *testing.T) {
	t.Parallel()
	c := fakeHerdr(t, `case "$*" in
"pane send-keys w1:p2 ctrl+c") ;;
"pane run w1:p2 cd -- '/a b'") [ "$#" = 4 ] || exit 9 ;;
"pane split w1:p2 --direction right --cwd /a b --focus") echo '{"result":{"pane":{"pane_id":"w1:p4"}}}' ;;
"pane split w1:p3 --direction right --cwd /a b --focus") echo '{"result":{}}' ;;
*) exit 9 ;;
esac`)
	ctx := t.Context()
	if err := c.ClearInput(ctx, "w1:p2"); err != nil {
		t.Errorf("ClearInput() = %v", err)
	}
	if err := c.RunInPane(ctx, "w1:p2", "cd -- '/a b'"); err != nil {
		t.Errorf("RunInPane() = %v", err)
	}
	if got, err := c.SplitPane(ctx, "w1:p2", "/a b"); err != nil || got != "w1:p4" {
		t.Errorf("SplitPane() = %q, %v", got, err)
	}
	if _, err := c.SplitPane(ctx, "w1:p3", "/a b"); !errors.Is(err, errNoSplitPane) {
		t.Errorf("SplitPane() without a pane = %v, want errNoSplitPane", err)
	}
}

func TestHasCode(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("wrapped: %w", &Error{Code: CodePaneBusy, Message: "busy"})
	if !HasCode(err, CodePaneBusy) || HasCode(err, CodeAgentBlocked) || HasCode(errors.New("x"), CodePaneBusy) {
		t.Error("HasCode() is wrong")
	}
}

func TestClientPaneAgent(t *testing.T) {
	t.Parallel()
	c := fakeHerdr(t, `[ "$*" = "pane get $3" ] || exit 9
case "$3" in
w1:p1) echo '{"result":{"pane":{"pane_id":"w1:p1","agent":"claude","agent_session":{"agent":"claude","kind":"id","value":"s1"},"agent_status":"idle"}}}' ;;
w1:p2) echo '{"result":{"pane":{"pane_id":"w1:p2","agent":"claude","agent_session":null,"agent_status":"blocked"}}}' ;;
w1:p3) echo '{"result":{"pane":{"pane_id":"w1:p3","agent":null,"agent_session":null,"agent_status":"idle"}}}' ;;
*) echo '{"error":{"code":"pane_not_found","message":"pane not found"}}' >&2; exit 1 ;;
esac`)
	tests := []struct {
		pane string
		want *Agent
	}{
		{pane: "w1:p1", want: &Agent{PaneID: "w1:p1", Kind: "claude", SessionID: "s1"}},
		// Claude Code waiting at a dialog during startup: no session is recorded yet.
		{pane: "w1:p2", want: &Agent{PaneID: "w1:p2", Kind: "claude"}},
		// Claude Code exited and only the shell is left.
		{pane: "w1:p3", want: &Agent{PaneID: "w1:p3"}},
	}
	for _, tt := range tests {
		got, err := c.PaneAgent(t.Context(), tt.pane)
		if err != nil {
			t.Fatalf("PaneAgent(%s) = %v", tt.pane, err)
		}
		if diff := cmp.Diff(tt.want, got); diff != "" {
			t.Errorf("PaneAgent(%s) (-want +got):\n%s", tt.pane, diff)
		}
	}
	if _, err := c.PaneAgent(t.Context(), "w1:p9"); !HasCode(err, "pane_not_found") {
		t.Errorf("PaneAgent() of a closed pane = %v, want pane_not_found", err)
	}
}

func TestClientWorkspaceCommands(t *testing.T) {
	t.Parallel()
	// The shapes of the outputs of herdr 0.9.5, with fields this package doesn't use.
	c := fakeHerdr(t, `case "$1 $2" in
"workspace list") [ "$#" = 2 ] || exit 9
  echo '{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[{"label":"aqua-registry-g2","number":1,"tab_count":24,"workspace_id":"w5","worktree":{"repo_name":"aqua-registry-g2"}},{"label":"ar2","workspace_id":"w6"}]}}' ;;
"workspace create") [ "$*" = "workspace create --cwd /repo/saki --label ar2 --focus" ] || exit 9
  echo '{"result":{"type":"workspace_created","workspace":{"workspace_id":"w7","label":"ar2"},"tab":{"tab_id":"w7:t1"},"root_pane":{"pane_id":"w7:p1"}}}' ;;
"tab rename") [ "$#" = 4 ] && [ "$3" = w7:t1 ] && [ "$4" = "task foo bar" ] || exit 9 ;;
"tab get") [ "$3" = w7:t1 ] || exit 9; echo '{"result":{"tab":{"label":"task foo","tab_id":"w7:t1"},"type":"tab_info"}}' ;;
*) exit 9 ;;
esac`)
	ctx := t.Context()
	ws, err := c.ListWorkspaces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]Workspace{{WorkspaceID: "w5", Label: "aqua-registry-g2"}, {WorkspaceID: "w6", Label: "ar2"}}, ws); diff != "" {
		t.Errorf("ListWorkspaces() (-want +got):\n%s", diff)
	}
	tab, pane, err := c.CreateWorkspace(ctx, "/repo/saki", "ar2")
	if err != nil || tab != "w7:t1" || pane != "w7:p1" {
		t.Errorf("CreateWorkspace() = %q, %q, %v", tab, pane, err)
	}
	if err := c.RenameTab(ctx, "w7:t1", "task foo bar"); err != nil {
		t.Errorf("RenameTab() = %v", err)
	}
	if label, err := c.TabLabel(ctx, "w7:t1"); err != nil || label != "task foo" {
		t.Errorf("TabLabel() = %q, %v", label, err)
	}
}

func TestClientGetPane(t *testing.T) {
	t.Parallel()
	c := fakeHerdr(t, `[ "$*" = "pane get w5:pCY" ] || exit 9
echo '{"result":{"pane":{"agent":"claude","focused":true,"pane_id":"w5:pCY","tab_id":"w5:t8N","workspace_id":"w5"}}}'`)
	p, err := c.GetPane(t.Context(), "w5:pCY")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(&Pane{PaneID: "w5:pCY", TabID: "w5:t8N", WorkspaceID: "w5", Focused: true, Agent: "claude"}, p); diff != "" {
		t.Errorf("GetPane() (-want +got):\n%s", diff)
	}
}

func TestClientClosePane(t *testing.T) {
	t.Parallel()
	c := fakeHerdr(t, `[ "$*" = "pane close w1:p1" ] || exit 9`)
	if err := c.ClosePane(t.Context(), "w1:p1"); err != nil {
		t.Errorf("ClosePane() = %v", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name        string
		script      string
		ctx         context.Context //nolint:containedctx
		timeout     time.Duration
		interrupted bool
		wantMsg     string
	}{
		{name: "herdr's error", script: `echo '{"error":{"code":"pane_not_found","message":"not found"}}' >&2; exit 1`, ctx: t.Context(), timeout: fakeTimeout},
		{name: "the timeout", script: "exec sleep 60", ctx: t.Context(), timeout: 100 * time.Millisecond, wantMsg: "herdr pane close timed out after 100ms"},
		{name: "herdr is killed", script: "kill -HUP $$; exec sleep 60", ctx: t.Context(), timeout: fakeTimeout, interrupted: true},
		{name: "the context is cancelled", script: "exit 0", ctx: cancelled, timeout: fakeTimeout, interrupted: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := fakeHerdr(t, tt.script)
			c.timeout = tt.timeout
			err := c.ClosePane(tt.ctx, "w1:p1")
			if err == nil {
				t.Fatal("no error")
			}
			if got := errors.Is(err, ErrInterrupted); got != tt.interrupted {
				t.Errorf("interrupted = %v, want %v: %v", got, tt.interrupted, err)
			}
			if tt.wantMsg != "" && err.Error() != tt.wantMsg {
				t.Errorf("error = %q, want %q", err.Error(), tt.wantMsg)
			}
		})
	}
	missing := &Client{command: filepath.Join(t.TempDir(), "herdr"), timeout: fakeTimeout}
	if err := missing.ClosePane(t.Context(), "w1:p1"); err == nil || errors.Is(err, ErrInterrupted) {
		t.Errorf("a missing herdr: %v", err)
	}
}

func TestClientMovePane(t *testing.T) {
	t.Parallel()
	moved := `echo '{"result":{"type":"pane_move","move_result":{"changed":true,"pane":{"pane_id":"w6:p2"}}}}'`
	tests := []struct {
		name    string
		script  string
		move    func(c *Client) error
		wantErr bool
	}{
		{
			name:   "new tab with focus",
			script: `[ "$*" = "pane move w5:pCY --new-tab --workspace w6 --label task foo --focus" ] || exit 9; ` + moved,
			move: func(c *Client) error {
				return c.MovePaneToNewTab(t.Context(), "w5:pCY", "w6", "task foo", true)
			},
		},
		{
			name:   "new workspace without focus",
			script: `[ "$*" = "pane move w5:pCY --new-workspace --label ar2 --tab-label task foo --no-focus" ] || exit 9; ` + moved,
			move: func(c *Client) error {
				return c.MovePaneToNewWorkspace(t.Context(), "w5:pCY", "ar2", "task foo", false)
			},
		},
		{
			// herdr reports a pane of a zoomed tab as unchanged rather than as an error.
			name:    "zoomed tab",
			script:  `echo '{"result":{"type":"pane_move","move_result":{"changed":false,"reason":"zoomed_tab"}}}'`,
			wantErr: true,
			move: func(c *Client) error {
				return c.MovePaneToNewTab(t.Context(), "w5:pCY", "w6", "task foo", true)
			},
		},
		{
			name:    "herdr error",
			script:  `echo '{"error":{"code":"workspace_not_found","message":"workspace w6 not found"}}' >&2; exit 1`,
			wantErr: true,
			move: func(c *Client) error {
				return c.MovePaneToNewTab(t.Context(), "w5:pCY", "w6", "task foo", true)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.move(fakeHerdr(t, tt.script))
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, want an error: %v", err, tt.wantErr)
			}
		})
	}
}
