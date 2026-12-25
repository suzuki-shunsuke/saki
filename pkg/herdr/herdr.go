// Package herdr calls the herdr CLI, the terminal workspace manager running the coding
// agents, to find the pane of a Claude Code session and focus it.
package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// timeout limits each call of the herdr CLI New gives, except StartAgent. herdr answers in
// far less, but only starting its process can take several seconds when the machine is busy,
// such as while running many tests at once.
const timeout = 30 * time.Second

// startMargin is how much longer than herdr's own timeout the process of "agent start" may
// run, so that herdr reports the timeout rather than the process being killed.
const startMargin = 5 * time.Second

// Error codes herdr returns.
const (
	// CodeServerNotRunning means herdr's server isn't running.
	CodeServerNotRunning = "server_not_running"
	// CodePaneBusy means the pane isn't at its interactive shell prompt, e.g. right after
	// it's created.
	CodePaneBusy = "agent_pane_busy"
	// CodeAgentNotReady means the agent stopped during startup, e.g. at a dialog.
	CodeAgentNotReady = "agent_not_ready"
	// CodePaneNotFound means the pane doesn't exist, e.g. it was closed.
	CodePaneNotFound = "pane_not_found"
	// CodeAgentBlocked means the agent is waiting at a dialog, so a prompt wasn't sent.
	CodeAgentBlocked = "agent_blocked"
	// CodeAgentNotFound means no agent runs in the target, e.g. its pane was closed.
	CodeAgentNotFound = "agent_not_found"
)

// Agent is a coding agent herdr recognizes in a pane.
type Agent struct {
	PaneID string
	// Kind is the kind of the agent, such as "claude".
	Kind string
	// SessionID is the agent's session ID, empty unless an integration reported it.
	SessionID string
	// TabID is the tab the agent's pane belongs to.
	TabID string
}

// Tab is a herdr tab.
type Tab struct {
	TabID       string
	Label       string
	WorkspaceID string
}

// Workspace is a herdr workspace.
type Workspace struct {
	WorkspaceID string
	// Label is the name herdr shows: the name a human or saki gave it, or else the name herdr
	// derives from the directory of its first pane.
	Label string
}

// Pane is a herdr pane.
type Pane struct {
	PaneID      string
	TabID       string
	WorkspaceID string
	// Focused is true when the pane is the one in front in herdr: its workspace, its tab, and
	// the pane in the tab are all active.
	Focused bool
	// Dir is the current directory of what runs in the pane.
	Dir string
	// Agent is the kind of the agent in the pane, such as "claude", or empty.
	Agent string
	// SessionID is the agent's session ID, empty unless an integration reported it.
	SessionID string
}

// Error is an error herdr returned.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string {
	return e.Message
}

// timeoutError is returned when herdr was killed because it didn't finish within the limit.
type timeoutError struct {
	// command is the subcommand of herdr, such as "agent prompt", without its arguments, which
	// can hold the text of a prompt.
	command string
	limit   time.Duration
	// stderr is what herdr wrote to the standard error before it was killed.
	stderr string
}

func (e *timeoutError) Error() string {
	// The limit of StartAgent is the time left, which has a fraction.
	msg := fmt.Sprintf("herdr %s timed out after %s", e.command, e.limit.Round(100*time.Millisecond)) //nolint:mnd
	if e.stderr != "" {
		msg += ": " + e.stderr
	}
	return msg
}

// Client calls the herdr CLI.
type Client struct {
	command string
	// timeout limits each call of the herdr CLI. StartAgent may run longer (see StartAgent).
	timeout time.Duration
}

// New creates a Client running the herdr command in PATH.
func New() *Client {
	return &Client{command: "herdr", timeout: timeout}
}

// ListAgents returns the agents herdr recognizes.
func (c *Client) ListAgents(ctx context.Context) ([]Agent, error) {
	out, err := c.run(ctx, c.timeout, "agent", "list")
	if err != nil {
		return nil, err
	}
	return ParseAgents(out)
}

// Focus brings the pane to the front in herdr.
func (c *Client) Focus(ctx context.Context, paneID string) error {
	_, err := c.run(ctx, c.timeout, "agent", "focus", paneID)
	return err
}

// ListTabs returns the tabs of all workspaces, in herdr's order.
func (c *Client) ListTabs(ctx context.Context) ([]Tab, error) {
	out, err := c.run(ctx, c.timeout, "tab", "list")
	if err != nil {
		return nil, err
	}
	return ParseTabs(out)
}

// FocusTab brings the tab to the front in herdr, switching to its workspace.
func (c *Client) FocusTab(ctx context.Context, tabID string) error {
	_, err := c.run(ctx, c.timeout, "tab", "focus", tabID)
	return err
}

// PaneWorkspace returns the workspace the pane belongs to.
func (c *Client) PaneWorkspace(ctx context.Context, paneID string) (string, error) {
	out, err := c.run(ctx, c.timeout, "pane", "get", paneID)
	if err != nil {
		return "", err
	}
	var v struct {
		Result struct {
			Pane struct {
				WorkspaceID string `json:"workspace_id"`
			} `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("parse the output of herdr pane get: %w", err)
	}
	if v.Result.Pane.WorkspaceID == "" {
		return "", errNoWorkspace
	}
	return v.Result.Pane.WorkspaceID, nil
}

// ListWorkspaces returns the workspaces, in herdr's order.
func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	out, err := c.run(ctx, c.timeout, "workspace", "list")
	if err != nil {
		return nil, err
	}
	return ParseWorkspaces(out)
}

// FindWorkspace returns the first workspace whose label is label, ignoring the case of ASCII
// letters, as GitHub does for the names of repositories. strings.EqualFold isn't used: its
// Unicode case folding would match the Kelvin sign with "k".
func FindWorkspace(workspaces []Workspace, label string) (Workspace, bool) {
	for _, w := range workspaces {
		if equalFoldASCII(w.Label, label) {
			return w, true
		}
	}
	return Workspace{}, false
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lowerASCII(a[i]) != lowerASCII(b[i]) {
			return false
		}
	}
	return true
}

func lowerASCII(b byte) byte {
	if 'A' <= b && b <= 'Z' {
		return b + 'a' - 'A'
	}
	return b
}

// CreateWorkspace creates a workspace labeled label, whose first tab has a shell in cwd, brings
// it to the front, and returns the first tab and its pane.
func (c *Client) CreateWorkspace(ctx context.Context, cwd, label string) (string, string, error) {
	out, err := c.run(ctx, c.timeout, "workspace", "create", "--cwd", cwd, "--label", label, "--focus")
	if err != nil {
		return "", "", err
	}
	var v struct {
		Result struct {
			Tab struct {
				TabID string `json:"tab_id"`
			} `json:"tab"`
			RootPane struct {
				PaneID string `json:"pane_id"`
			} `json:"root_pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", "", fmt.Errorf("parse the output of herdr workspace create: %w", err)
	}
	if v.Result.Tab.TabID == "" || v.Result.RootPane.PaneID == "" {
		return "", "", errNoWorkspaceTab
	}
	return v.Result.Tab.TabID, v.Result.RootPane.PaneID, nil
}

// RenameTab sets the label of the tab.
func (c *Client) RenameTab(ctx context.Context, tabID, label string) error {
	_, err := c.run(ctx, c.timeout, "tab", "rename", tabID, label)
	return err
}

// TabLabel returns the label of the tab.
func (c *Client) TabLabel(ctx context.Context, tabID string) (string, error) {
	out, err := c.run(ctx, c.timeout, "tab", "get", tabID)
	if err != nil {
		return "", err
	}
	var v struct {
		Result struct {
			Tab struct {
				Label string `json:"label"`
			} `json:"tab"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("parse the output of herdr tab get: %w", err)
	}
	return v.Result.Tab.Label, nil
}

// ErrInterrupted is returned by ClosePane when it was stopped before herdr answered, not by
// its own timeout: the context was cancelled, or a signal killed herdr. It happens when the
// pane being closed is the one the command runs in, so the pane may have been closed.
var ErrInterrupted = errors.New("interrupted while closing the pane")

// ClosePane closes the pane, and its tab when the tab has no other pane. The processes in the
// pane are stopped, including this one when it runs in the pane.
func (c *Client) ClosePane(ctx context.Context, paneID string) error {
	_, err := c.run(ctx, c.timeout, "pane", "close", paneID)
	if err == nil {
		return nil
	}
	// A timeout isn't an *exec.ExitError but a *timeoutError, so this is another signal.
	var exitErr *exec.ExitError
	killed := errors.As(err, &exitErr) && exitErr.ExitCode() == -1
	if ctx.Err() != nil || killed {
		return fmt.Errorf("%w: %w", ErrInterrupted, err)
	}
	return err
}

// paneJSON is a pane in herdr's output.
type paneJSON struct {
	PaneID        string `json:"pane_id"`
	TabID         string `json:"tab_id"`
	WorkspaceID   string `json:"workspace_id"`
	Focused       bool   `json:"focused"`
	Cwd           string `json:"cwd"`
	ForegroundCwd string `json:"foreground_cwd"`
	Agent         string `json:"agent"`
	AgentSession  *struct {
		Value string `json:"value"`
	} `json:"agent_session"`
}

func (p *paneJSON) pane() Pane {
	pane := Pane{
		PaneID: p.PaneID, TabID: p.TabID, WorkspaceID: p.WorkspaceID, Focused: p.Focused,
		Dir: p.ForegroundCwd, Agent: p.Agent,
	}
	if pane.Dir == "" {
		pane.Dir = p.Cwd
	}
	if p.AgentSession != nil {
		pane.SessionID = p.AgentSession.Value
	}
	return pane
}

// GetPane returns the pane.
func (c *Client) GetPane(ctx context.Context, paneID string) (*Pane, error) {
	out, err := c.run(ctx, c.timeout, "pane", "get", paneID)
	if err != nil {
		return nil, err
	}
	var v struct {
		Result struct {
			Pane paneJSON `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("parse the output of herdr pane get: %w", err)
	}
	p := v.Result.Pane.pane()
	if p.WorkspaceID == "" || p.TabID == "" {
		return nil, errNoWorkspace
	}
	return &p, nil
}

// ListPanes returns the panes of all workspaces, in herdr's order.
func (c *Client) ListPanes(ctx context.Context) ([]Pane, error) {
	out, err := c.run(ctx, c.timeout, "pane", "list")
	if err != nil {
		return nil, err
	}
	var v struct {
		Result struct {
			Panes []paneJSON `json:"panes"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("parse the output of herdr pane list: %w", err)
	}
	panes := make([]Pane, 0, len(v.Result.Panes))
	for i := range v.Result.Panes {
		panes = append(panes, v.Result.Panes[i].pane())
	}
	return panes, nil
}

// AtPrompt reports whether the pane's shell waits at its prompt: the shell itself is in the
// foreground, not a command it runs. Input may be left at the prompt (see ClearInput).
func (c *Client) AtPrompt(ctx context.Context, paneID string) (bool, error) {
	out, err := c.run(ctx, c.timeout, "pane", "process-info", "--pane", paneID)
	if err != nil {
		return false, err
	}
	var v struct {
		Result struct {
			ProcessInfo struct {
				ShellPID                 int `json:"shell_pid"`
				ForegroundProcessGroupID int `json:"foreground_process_group_id"`
			} `json:"process_info"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return false, fmt.Errorf("parse the output of herdr pane process-info: %w", err)
	}
	info := v.Result.ProcessInfo
	return info.ShellPID != 0 && info.ShellPID == info.ForegroundProcessGroupID, nil
}

// ClearInput discards the input left at the prompt of the pane's shell with Ctrl-C. What
// RunInPane and StartAgent type is appended to the input otherwise.
func (c *Client) ClearInput(ctx context.Context, paneID string) error {
	_, err := c.run(ctx, c.timeout, "pane", "send-keys", paneID, "ctrl+c")
	return err
}

// RunInPane types the command line into the pane's shell and runs it. The shell interprets it,
// so the caller must quote the values in it.
func (c *Client) RunInPane(ctx context.Context, paneID, command string) error {
	_, err := c.run(ctx, c.timeout, "pane", "run", paneID, command)
	return err
}

// SplitPane creates a pane whose shell starts in cwd on the right of the pane, in the same tab,
// brings it to the front, and returns it.
func (c *Client) SplitPane(ctx context.Context, paneID, cwd string) (string, error) {
	out, err := c.run(ctx, c.timeout, "pane", "split", paneID, "--direction", "right", "--cwd", cwd, "--focus")
	if err != nil {
		return "", err
	}
	var v struct {
		Result struct {
			Pane paneJSON `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("parse the output of herdr pane split: %w", err)
	}
	if v.Result.Pane.PaneID == "" {
		return "", errNoSplitPane
	}
	return v.Result.Pane.PaneID, nil
}

// MovePaneToNewTab moves the pane to a new tab labeled label in the workspace. With focus, the
// tab is brought to the front.
func (c *Client) MovePaneToNewTab(ctx context.Context, paneID, workspaceID, label string, focus bool) error {
	return c.movePane(ctx, paneID, focus, "--new-tab", "--workspace", workspaceID, "--label", label)
}

// MovePaneToNewWorkspace moves the pane to a new workspace labeled label, whose only tab is
// labeled tabLabel. No shell is started. With focus, the workspace is brought to the front.
func (c *Client) MovePaneToNewWorkspace(ctx context.Context, paneID, label, tabLabel string, focus bool) error {
	return c.movePane(ctx, paneID, focus, "--new-workspace", "--label", label, "--tab-label", tabLabel)
}

// CreateTab creates a tab in the workspace, brings it to the front, and returns its pane.
func (c *Client) CreateTab(ctx context.Context, workspaceID, cwd, label string) (string, error) {
	out, err := c.run(ctx, c.timeout, "tab", "create", "--workspace", workspaceID, "--cwd", cwd, "--label", label, "--focus")
	if err != nil {
		return "", err
	}
	var v struct {
		Result struct {
			RootPane struct {
				PaneID string `json:"pane_id"`
			} `json:"root_pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("parse the output of herdr tab create: %w", err)
	}
	if v.Result.RootPane.PaneID == "" {
		return "", errNoPane
	}
	return v.Result.RootPane.PaneID, nil
}

// StartAgent starts Claude Code named name in the pane with the arguments args, and waits
// up to wait until it's ready for input. herdr is given the wait, because its default is
// 30 seconds. herdr types the command line into the pane's shell, so args must not hold
// anything the shell interprets. The process may run for wait and startMargin, or for the
// Client's timeout if that is longer.
func (c *Client) StartAgent(ctx context.Context, name, paneID string, wait time.Duration, args ...string) error {
	cmdArgs := []string{
		"agent", "start", name, "--kind", "claude", "--pane", paneID,
		"--timeout", strconv.FormatInt(wait.Milliseconds(), 10),
	}
	if len(args) > 0 {
		cmdArgs = append(append(cmdArgs, "--"), args...)
	}
	_, err := c.run(ctx, max(wait+startMargin, c.timeout), cmdArgs...)
	return err
}

// PaneAgent returns the agent herdr recognizes in the pane. Its Kind is empty when no
// agent runs there, e.g. Claude Code exited and only the shell is left.
func (c *Client) PaneAgent(ctx context.Context, paneID string) (*Agent, error) {
	out, err := c.run(ctx, c.timeout, "pane", "get", paneID)
	if err != nil {
		return nil, err
	}
	var v struct {
		Result struct {
			Pane struct {
				PaneID       string `json:"pane_id"`
				Agent        string `json:"agent"`
				AgentSession *struct {
					Value string `json:"value"`
				} `json:"agent_session"`
			} `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("parse the output of herdr pane get: %w", err)
	}
	p := v.Result.Pane
	agent := &Agent{PaneID: p.PaneID, Kind: p.Agent}
	if p.AgentSession != nil {
		agent.SessionID = p.AgentSession.Value
	}
	return agent, nil
}

// Prompt submits the text to the agent. target is the agent's name or the ID of the pane it
// runs in. The text is one argument, without a shell.
func (c *Client) Prompt(ctx context.Context, target, text string) error {
	_, err := c.run(ctx, c.timeout, "agent", "prompt", target, text)
	return err
}

func (c *Client) movePane(ctx context.Context, paneID string, focus bool, dest ...string) error {
	focusFlag := "--no-focus"
	if focus {
		focusFlag = "--focus"
	}
	args := append(append([]string{"pane", "move", paneID}, dest...), focusFlag)
	out, err := c.run(ctx, c.timeout, args...)
	if err != nil {
		return err
	}
	var v struct {
		Result struct {
			MoveResult struct {
				Changed bool   `json:"changed"`
				Reason  string `json:"reason"`
			} `json:"move_result"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return fmt.Errorf("parse the output of herdr pane move: %w", err)
	}
	if !v.Result.MoveResult.Changed {
		// herdr doesn't move a pane of a zoomed tab, and reports it as a success.
		return fmt.Errorf("herdr didn't move the pane (reason: %s): %w", v.Result.MoveResult.Reason, errNotMoved)
	}
	return nil
}

var (
	errNoWorkspace = errors.New("herdr pane get returned no workspace")
	errNoPane      = errors.New("herdr tab create returned no pane")
	errNoSplitPane = errors.New("herdr pane split returned no pane")
	// errNoWorkspaceTab is returned when herdr workspace create returns no tab or pane.
	errNoWorkspaceTab = errors.New("herdr workspace create returned no tab or pane")
	errNotMoved       = errors.New("the pane wasn't moved")
)

// run runs herdr without a shell. When herdr fails, it reads the error herdr writes to the
// standard error as JSON, and falls back to the output or the error of the command. When herdr
// didn't finish within limit, it returns a *timeoutError. args start with the two words of a
// subcommand, such as "agent" and "list".
func (c *Client) run(ctx context.Context, limit time.Duration, args ...string) ([]byte, error) {
	tctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// The command is herdr, and it runs without a shell, so the arguments (pane IDs herdr
	// returned, the directory of saki serve, and the text of a prompt) can't inject a command.
	cmd := exec.CommandContext(tctx, c.command, args...) //nolint:gosec
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if herdrErr := parseError(stderr.Bytes()); herdrErr != nil {
			return nil, herdrErr
		}
		s := strings.TrimSpace(stderr.String())
		if ctx.Err() == nil && errors.Is(tctx.Err(), context.DeadlineExceeded) {
			return nil, &timeoutError{command: strings.Join(args[:2], " "), limit: limit, stderr: s}
		}
		if s != "" {
			return nil, fmt.Errorf("%s: %w", s, err)
		}
		return nil, fmt.Errorf("run herdr: %w", err)
	}
	return stdout.Bytes(), nil
}

func parseError(b []byte) *Error {
	var v struct {
		Error *Error `json:"error"`
	}
	// Output which isn't the JSON error leaves v.Error nil.
	_ = json.Unmarshal(b, &v)
	if v.Error == nil || v.Error.Message == "" {
		return nil
	}
	return v.Error
}

// ParseAgents parses the output of "herdr agent list".
func ParseAgents(b []byte) ([]Agent, error) {
	var v struct {
		Result struct {
			Agents []struct {
				PaneID       string `json:"pane_id"`
				TabID        string `json:"tab_id"`
				Agent        string `json:"agent"`
				AgentSession *struct {
					Value string `json:"value"`
				} `json:"agent_session"`
			} `json:"agents"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("parse the output of herdr agent list: %w", err)
	}
	agents := make([]Agent, 0, len(v.Result.Agents))
	for _, a := range v.Result.Agents {
		agent := Agent{PaneID: a.PaneID, Kind: a.Agent, TabID: a.TabID}
		if a.AgentSession != nil {
			agent.SessionID = a.AgentSession.Value
		}
		agents = append(agents, agent)
	}
	return agents, nil
}

// ParseTabs parses the output of "herdr tab list".
func ParseTabs(b []byte) ([]Tab, error) {
	var v struct {
		Result struct {
			Tabs []struct {
				TabID       string `json:"tab_id"`
				Label       string `json:"label"`
				WorkspaceID string `json:"workspace_id"`
			} `json:"tabs"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("parse the output of herdr tab list: %w", err)
	}
	tabs := make([]Tab, 0, len(v.Result.Tabs))
	for _, t := range v.Result.Tabs {
		tabs = append(tabs, Tab{TabID: t.TabID, Label: t.Label, WorkspaceID: t.WorkspaceID})
	}
	return tabs, nil
}

// ParseWorkspaces parses the output of "herdr workspace list".
func ParseWorkspaces(b []byte) ([]Workspace, error) {
	var v struct {
		Result struct {
			Workspaces []struct {
				WorkspaceID string `json:"workspace_id"`
				Label       string `json:"label"`
			} `json:"workspaces"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("parse the output of herdr workspace list: %w", err)
	}
	workspaces := make([]Workspace, 0, len(v.Result.Workspaces))
	for _, w := range v.Result.Workspaces {
		workspaces = append(workspaces, Workspace{WorkspaceID: w.WorkspaceID, Label: w.Label})
	}
	return workspaces, nil
}

// IsNotRunning reports whether the error means herdr's server isn't running.
func IsNotRunning(err error) bool {
	return HasCode(err, CodeServerNotRunning)
}

// HasCode reports whether the error is a herdr error with the code.
func HasCode(err error, code string) bool {
	var herdrErr *Error
	return errors.As(err, &herdrErr) && herdrErr.Code == code
}
