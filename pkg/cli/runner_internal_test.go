package cli

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/cobra-util/cobrautil"
	"github.com/suzuki-shunsuke/saki/pkg/cli/flag"
	"github.com/suzuki-shunsuke/saki/pkg/cli/serve"
	"github.com/suzuki-shunsuke/saki/pkg/task"
	"github.com/suzuki-shunsuke/slog-util/slogutil"
)

// program is the name of the program, which is the first element of the arguments.
const program = "saki"

// received records the flag values each command's action was called with.
type received struct {
	Serve    *serve.Args
	Assignee bool
}

// execute runs the real command tree with args and env, with the actions replaced
// so that nothing is run but the values they receive are recorded.
func execute(t *testing.T, args []string, env map[string]string) (*received, string, error) {
	t.Helper()
	got := &received{}
	acts := &actions{
		serve: func(_ context.Context, a *serve.Args) error {
			got.Serve = a
			return nil
		},
		assignee: func(_ context.Context, _ io.Writer) error {
			got.Assignee = true
			return nil
		},
		taskAssignee: func(context.Context) (string, error) {
			return "octocat", nil
		},
	}
	logger := &slogutil.Logger{Logger: slog.New(slog.DiscardHandler)}
	cmd := newCommand(logger, &cobrautil.Env{
		Program: program,
		Version: "v1.2.3",
		Getenv: func(k string) string {
			return env[k]
		},
		Args: append([]string{program}, args...),
	}, &flag.GlobalFlags{}, acts)
	out := &bytes.Buffer{}
	cmd.SetOut(out)
	cmd.SetErr(out)
	err := cmd.ExecuteContext(t.Context())
	return got, out.String(), err
}

func TestNewCommand_flags(t *testing.T) { //nolint:funlen
	t.Parallel()
	tests := []struct {
		name string
		args []string
		env  map[string]string
		exp  *received
	}{
		{
			name: "serve defaults",
			args: []string{"serve"},
			exp: &received{Serve: &serve.Args{
				GlobalFlags:    &flag.GlobalFlags{},
				Port:           8080,
				Version:        "v1.2.3",
				PRPollInterval: 5 * time.Minute,

				ReviewRequestPollInterval: 5 * time.Minute,
			}},
		},
		{
			name: "serve flags",
			args: []string{"serve", "--port", "3000", "--log-level", "debug"},
			exp: &received{Serve: &serve.Args{
				GlobalFlags:    &flag.GlobalFlags{LogLevel: "debug"},
				Port:           3000,
				Version:        "v1.2.3",
				PRPollInterval: 5 * time.Minute,

				ReviewRequestPollInterval: 5 * time.Minute,
			}},
		},
		{
			name: "serve environment variables",
			args: []string{"serve"},
			env:  map[string]string{"SAKI_PORT": "9000", "SAKI_LOG_LEVEL": "info"},
			exp: &received{Serve: &serve.Args{
				GlobalFlags:    &flag.GlobalFlags{LogLevel: "info"},
				Port:           9000,
				Version:        "v1.2.3",
				PRPollInterval: 5 * time.Minute,

				ReviewRequestPollInterval: 5 * time.Minute,
			}},
		},
		{
			name: "flags win over environment variables",
			args: []string{"serve", "--port", "3000"},
			env:  map[string]string{"SAKI_PORT": "9000"},
			exp: &received{Serve: &serve.Args{
				GlobalFlags:    &flag.GlobalFlags{},
				Port:           3000,
				Version:        "v1.2.3",
				PRPollInterval: 5 * time.Minute,

				ReviewRequestPollInterval: 5 * time.Minute,
			}},
		},
		{
			name: "an empty environment variable is unset",
			args: []string{"serve"},
			env:  map[string]string{"SAKI_PORT": ""},
			exp: &received{Serve: &serve.Args{
				GlobalFlags:    &flag.GlobalFlags{},
				Port:           8080,
				Version:        "v1.2.3",
				PRPollInterval: 5 * time.Minute,

				ReviewRequestPollInterval: 5 * time.Minute,
			}},
		},
		{
			name: "serve pr poll interval",
			args: []string{"serve", "--pr-poll-interval", "0"},
			exp: &received{Serve: &serve.Args{
				GlobalFlags: &flag.GlobalFlags{},
				Port:        8080,
				Version:     "v1.2.3",

				ReviewRequestPollInterval: 5 * time.Minute,
			}},
		},
		{
			name: "assignee",
			args: []string{"assignee"},
			exp:  &received{Assignee: true},
		},
		{
			name: "global flags before the subcommand",
			args: []string{"--log-level", "error", "serve"},
			exp: &received{Serve: &serve.Args{
				GlobalFlags:    &flag.GlobalFlags{LogLevel: "error"},
				Port:           8080,
				Version:        "v1.2.3",
				PRPollInterval: 5 * time.Minute,

				ReviewRequestPollInterval: 5 * time.Minute,
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _, err := execute(t, tt.args, tt.env)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.exp, got); diff != "" {
				t.Fatalf("(-want, +got)\n%s", diff)
			}
		})
	}
}

func TestNewCommand_errors(t *testing.T) {
	t.Parallel()
	// An error returned here makes cobrautil.Main exit with 1, since none of these
	// errors carries an exit code.
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{name: "unknown subcommand", args: []string{"foo"}},
		{name: "positional argument", args: []string{"serve", "foo"}},
		{name: "help after a subcommand", args: []string{"serve", "help"}},
		{name: "single dash long flag", args: []string{"serve", "-port", "3000"}},
		{name: "removed config flag", args: []string{"serve", "--config", "foo.yaml"}},
		{name: "removed subcommand", args: []string{"track-items"}},
		{name: "unknown flag", args: []string{"serve", "--foo"}},
		{name: "invalid value", args: []string{"serve", "--port", "abc"}},
		{name: "negative pr poll interval", args: []string{"serve", "--pr-poll-interval", "-1m"}},
		{name: "invalid environment variable", args: []string{"serve"}, env: map[string]string{"SAKI_PORT": "abc"}},
		{name: "h alias", args: []string{"h", "serve"}},
		{name: "assignee with an argument", args: []string{"assignee", "foo"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _, err := execute(t, tt.args, tt.env)
			if err == nil {
				t.Fatal("an error should be returned")
			}
			if diff := cmp.Diff(&received{}, got); diff != "" {
				t.Fatalf("no action should run (-want, +got)\n%s", diff)
			}
		})
	}
}

func TestNewCommand_version(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		exp  string
	}{
		{name: "--version", args: []string{"--version"}, exp: "saki version v1.2.3\n"},
		{name: "-v", args: []string{"-v"}, exp: "saki version v1.2.3\n"},
		{name: "version", args: []string{"version"}, exp: "v1.2.3\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, out, err := execute(t, tt.args, nil)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.exp, out); diff != "" {
				t.Fatalf("(-want, +got)\n%s", diff)
			}
		})
	}
}

func TestNewCommand_help(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"--help"}, {"help", "serve"}, {"serve", "-h"}, {"assignee", "--help"}, {"task", "set-pane", "--help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			got, out, err := execute(t, args, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, "Usage:") {
				t.Fatalf("the help should be output: %q", out)
			}
			if diff := cmp.Diff(&received{}, got); diff != "" {
				t.Fatalf("no action should run (-want, +got)\n%s", diff)
			}
		})
	}
}

func TestNewCommand_skill(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    []string
		want    string
		wantErr bool
	}{
		{name: "list", args: []string{"skill", "list"}, want: "dev-flow        Design"},
		{name: "show", args: []string{"skill", "show", "dev-flow"}, want: "## Principles"},
		{name: "show a file", args: []string{"skill", "show", "pr-review", "templates/review.md"}, want: "## Background"},
		{name: "show without a name", args: []string{"skill", "show"}, wantErr: true},
		{name: "show with too many arguments", args: []string{"skill", "show", "dev-flow", "a", "b"}, wantErr: true},
		{name: "unknown skill", args: []string{"skill", "show", "foo"}, wantErr: true},
		{name: "list with an argument", args: []string{"skill", "list", "foo"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, out, err := execute(t, tt.args, nil)
			if tt.wantErr {
				if err == nil {
					t.Fatal("an error should be returned")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, tt.want) {
				t.Fatalf("the output should contain %q: %q", tt.want, out)
			}
			if diff := cmp.Diff(&received{}, got); diff != "" {
				t.Fatalf("no other action should run (-want, +got)\n%s", diff)
			}
		})
	}
}

func TestNewCommand_task(t *testing.T) {
	t.Parallel()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	if err := os.Mkdir(tasksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"CLAUDE_CODE_SESSION_ID": "s1", "SAKI_CACHE_DIR": t.TempDir()}
	steps := [][]string{
		{"task", "create", "foo", "--tasks-dir", tasksDir, "--description", "Fix X: when Y", "--status", "agent-overview", "--tag", "saki"},
		{"task", "set", "--tasks-dir", tasksDir, "foo", "type", "project", "--status", "in-progress"},
		{"task", "add", "--tasks-dir", tasksDir, "foo", "pull_requests", "https://github.com/o/r/pull/1"},
		{"task", "remove", "--tasks-dir", tasksDir, "foo", "tags", "saki"},
		{"task", "set-session", "--tasks-dir", tasksDir, "foo"},
		{"task", "set-session", "--tasks-dir", tasksDir, "foo", "--parent-session", "--id", "p1"},
	}
	for _, args := range steps {
		if _, out, err := execute(t, args, env); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	got, err := task.ReadTask(filepath.Join(tasksDir, "foo"))
	if err != nil {
		t.Fatal(err)
	}
	want := &task.Task{
		Name: "foo", Description: "Fix X: when Y", Type: "project", Status: "in-progress",
		Tags: []string{}, Assignees: []string{"octocat"},
		Session: "s1", ParentSession: "p1",
		DerivedTasks: []string{}, Repositories: []string{}, Issues: []string{},
		PullRequests: []string{"https://github.com/o/r/pull/1"}, Worktrees: []string{}, Dir: "foo",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("task (-want +got):\n%s", diff)
	}
	// Without --tasks-dir, ./tasks is used, which doesn't exist in the test's directory.
	if _, _, err := execute(t, []string{"task", "set", "foo", "status", "done"}, env); err == nil {
		t.Error("no error without the tasks directory")
	}
}

func TestNewCommand_taskCleanup(t *testing.T) {
	t.Parallel()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	if err := os.Mkdir(tasksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"SAKI_CACHE_DIR": t.TempDir()}
	for _, args := range [][]string{
		{"task", "create", "foo", "--tasks-dir", tasksDir, "--description", "d", "--status", "done"},
		{"task", "add", "--tasks-dir", tasksDir, "foo", "worktrees", filepath.Join(tasksDir, "gone")},
		// HERDR_PANE_ID isn't set, so no pane is closed.
		{"task", "cleanup", "--tasks-dir", tasksDir, "foo", "--close-pane"},
	} {
		if _, out, err := execute(t, args, env); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	got, err := task.ReadTask(filepath.Join(tasksDir, "foo"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Worktrees) != 0 {
		t.Errorf("worktrees after cleanup = %v", got.Worktrees)
	}
}

func TestNewCommand_taskSetSession(t *testing.T) {
	t.Parallel()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	if err := os.Mkdir(tasksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"CLAUDE_CODE_SESSION_ID": "s1", "SAKI_CACHE_DIR": t.TempDir()}
	for _, args := range [][]string{
		{"task", "create", "foo", "--tasks-dir", tasksDir, "--description", "foo"},
		{"task", "set-session", "--tasks-dir", tasksDir, "foo"},
	} {
		if _, out, err := execute(t, args, env); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	// --clear doesn't read CLAUDE_CODE_SESSION_ID, and can't be given with --id.
	if _, out, err := execute(t, []string{"task", "set-session", "--tasks-dir", tasksDir, "foo", "--clear"}, env); err != nil {
		t.Fatalf("--clear: %v\n%s", err, out)
	}
	if got, err := task.ReadTask(filepath.Join(tasksDir, "foo")); err != nil {
		t.Fatal(err)
	} else if got.Session != "" {
		t.Errorf("session = %q after --clear", got.Session)
	}
	if _, _, err := execute(t, []string{"task", "set-session", "--tasks-dir", tasksDir, "foo", "--clear", "--id", "s2"}, env); err == nil {
		t.Error("no error for --clear with --id")
	}
}

// TestNewCommand_taskSetSessionParent checks that --parent of set-session, renamed to
// --parent-session so that it isn't taken for the parent of create, is an unknown flag.
func TestNewCommand_taskSetSessionParent(t *testing.T) {
	t.Parallel()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	if err := os.Mkdir(tasksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"CLAUDE_CODE_SESSION_ID": "s1", "SAKI_CACHE_DIR": t.TempDir()}
	if _, out, err := execute(t, []string{"task", "create", "foo", "--tasks-dir", tasksDir, "--description", "foo"}, env); err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	if _, out, err := execute(t, []string{"task", "set-session", "--tasks-dir", tasksDir, "--parent", "foo"}, env); err == nil || !strings.Contains(err.Error(), "unknown flag: --parent") {
		t.Fatalf("set-session --parent: err = %v\n%s", err, out)
	}
	if _, out, err := execute(t, []string{"task", "set-session", "--tasks-dir", tasksDir, "--parent-session", "foo"}, env); err != nil {
		t.Fatalf("set-session --parent-session: %v\n%s", err, out)
	}
	got, err := task.ReadTask(filepath.Join(tasksDir, "foo"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentSession != "s1" || got.Session != "" {
		t.Errorf("session %q, parent_session %q", got.Session, got.ParentSession)
	}
}

// TestNewCommand_herdrMove checks that the removed herdr move tells the command to use.
func TestNewCommand_herdrMove(t *testing.T) {
	t.Parallel()
	_, _, err := execute(t, []string{"herdr", "move", "tasks/foo"}, nil)
	if err == nil || !strings.Contains(err.Error(), "saki task set-pane <task id>") {
		t.Fatalf("herdr move's error doesn't tell the command to use: %v", err)
	}
}

func TestNewCommand_taskSetPane(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{name: "outside herdr", args: []string{"foo"}},
		{name: "old id outside herdr", args: []string{"foo", "--old-id", "bar"}},
		{name: "no task", wantErr: true},
		{name: "path", args: []string{"tasks/foo"}, wantErr: true},
		{name: "empty old id", args: []string{"foo", "--old-id", ""}, wantErr: true},
		{name: "same old id", args: []string{"foo", "--old-id", "foo"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, out, err := execute(t, append([]string{"task", "set-pane"}, tt.args...), nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && !strings.HasPrefix(out, "Nothing was changed") {
				t.Errorf("output = %q", out)
			}
		})
	}
}

// TestNewCommand_taskAddSession runs the removed add-session as before: its error tells
// which command to use, and nothing is written.
func TestNewCommand_taskAddSession(t *testing.T) {
	t.Parallel()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	if err := os.Mkdir(tasksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"CLAUDE_CODE_SESSION_ID": "s1", "SAKI_CACHE_DIR": t.TempDir()}
	if _, out, err := execute(t, []string{"task", "create", "foo", "--tasks-dir", tasksDir, "--description", "foo"}, env); err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	_, out, err := execute(t, []string{"task", "add-session", "--tasks-dir", tasksDir, "foo", "--description", "design"}, env)
	if err == nil {
		t.Fatal("add-session: no error")
	}
	for _, want := range []string{"set-session <task id>", "set-session --parent-session <task id>"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("add-session's error doesn't mention %q: %v\n%s", want, err, out)
		}
	}
	got, err := task.ReadTask(filepath.Join(tasksDir, "foo"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Session != "" || got.ParentSession != "" {
		t.Errorf("add-session wrote session %q, parent_session %q", got.Session, got.ParentSession)
	}
}

func TestNewCommand_taskSearch(t *testing.T) {
	t.Parallel()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	if err := os.MkdirAll(filepath.Join(tasksDir, "foo"), 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := "name: foo\ndescription: Rename the herdr tab\ntype: implementation\nstatus: done\n"
	if err := os.WriteFile(filepath.Join(tasksDir, "foo", task.FileName), []byte(yaml), 0o644); err != nil { //nolint:gosec
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "flags after search", args: []string{"task", "search", "herdr", "--tasks-dir", tasksDir, "--limit", "1"}, want: `"total":1`},
		// Flags of saki and saki task written before search reach search too.
		{name: "flags before search", args: []string{"--log-level", "debug", "task", "--tasks-dir", tasksDir, "search", "herdr"}, want: `"total":1`},
		{name: "an exclusion without --", args: []string{"task", "search", "--tasks-dir", tasksDir, "herdr", "-status:done"}, want: `"total":0`},
		{name: "help", args: []string{"task", "search", "--help"}, want: "--limit int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, out, err := execute(t, tt.args, nil)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if !strings.Contains(out, tt.want) {
				t.Errorf("%q isn't in the output:\n%s", tt.want, out)
			}
		})
	}
}
