package task_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	ctrl "github.com/suzuki-shunsuke/saki/pkg/controller/task"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

const baseYAML = `name: foo
description: 'Fix X: when Y'
type: implementation
status: draft # draft, agent-overview
tags: []
assignees:
  - octocat
session: s1
parent_session: ""
parent: ""
derived_from: ""
derived_tasks: [a]
repositories: []
issues: []
pull_requests: []
`

type fixture struct {
	tasksDir string
	path     string
	stdout   *bytes.Buffer
	stderr   *bytes.Buffer
	ctrl     *ctrl.Controller
}

// newFixture creates a tasks directory with the task foo whose task.yaml is content, or no
// task when content is empty. The modification time of task.yaml is set to the past, so
// that a test can tell whether it was written.
func newFixture(t *testing.T, content string) *fixture {
	t.Helper()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	if err := os.Mkdir(tasksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tasksDir, "foo", task.FileName)
	if content != "" {
		if err := os.Mkdir(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		past := time.Now().Add(-time.Hour)
		if err := os.Chtimes(path, past, past); err != nil {
			t.Fatal(err)
		}
	}
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
	c := ctrl.New(tasksDir, stdout, stderr)
	c.SetCacheDir(t.TempDir())
	return &fixture{
		tasksDir: tasksDir,
		path:     path,
		stdout:   stdout,
		stderr:   stderr,
		ctrl:     c,
	}
}

func (f *fixture) read(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// assertUnchanged checks that task.yaml is neither changed nor rewritten.
func (f *fixture) assertUnchanged(t *testing.T) {
	t.Helper()
	if got := f.read(t); got != baseYAML {
		t.Errorf("task.yaml was changed:\n%s", got)
	}
	info, err := os.Stat(f.path)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(info.ModTime()) < time.Minute {
		t.Error("task.yaml was rewritten")
	}
}

func readTask(t *testing.T, path string) *task.Task {
	t.Helper()
	tk, err := task.ReadTask(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

func TestController_Create(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "")
	in := &ctrl.CreateInput{
		ID:          "foo",
		Description: "Fix X: when Y # Z",
		Type:        "pr-review",
		Tags:        []string{"a", "a", "b"},
	}
	assignee := func(context.Context) (string, error) { return "octocat", nil }
	if err := f.ctrl.Create(t.Context(), in, assignee); err != nil {
		t.Fatal(err)
	}
	got := readTask(t, f.path)
	want := &task.Task{
		Name: "foo", Description: "Fix X: when Y # Z", Type: "pr-review", Status: "doing",
		Tags: []string{"a", "b"}, Assignees: []string{"octocat"}, Dir: "foo",
		DerivedTasks: []string{},
		Repositories: []string{}, Issues: []string{}, PullRequests: []string{}, Worktrees: []string{},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("task (-want +got):\n%s", diff)
	}
	if err := f.ctrl.Create(t.Context(), in, assignee); !errors.Is(err, fs.ErrExist) {
		t.Errorf("err = %v, wanted fs.ErrExist when task.yaml exists", err)
	}
}

func TestController_Create_defaultStatus(t *testing.T) {
	t.Parallel()
	for typ, want := range map[string]string{
		"implementation": "draft",
		"investigation":  "draft",
		"pr-review":      "doing",
		"project":        "not-started",
	} {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "")
			in := &ctrl.CreateInput{ID: "foo", Description: "d", Type: typ}
			if err := f.ctrl.Create(t.Context(), in, func(context.Context) (string, error) { return "a", nil }); err != nil {
				t.Fatal(err)
			}
			if got := readTask(t, f.path).Status; got != want {
				t.Errorf("status = %q, want %q", got, want)
			}
		})
	}
}

// guideLine is the line telling the file of dev-flow, spelled out to pin the text the
// specification gives.
func guideLine(path string) string {
	return "If you work on foo in this session, its steps are now in " + path +
		" of dev-flow. Unless you have read it, run: saki skill show dev-flow " + path + "\n"
}

// reviewGuideLine is the line telling the file of pr-review.
func reviewGuideLine(path string) string {
	return "If you work on foo in this session, its steps are now in " + path +
		" of pr-review. Unless you have read it, run: saki skill show pr-review " + path + "\n"
}

func TestController_Create_guide(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ, status, want string
	}{
		{typ: "implementation", status: "agent-overview", want: guideLine("steps/overview.md")},
		{typ: "implementation", status: "agent-design", want: guideLine("steps/design.md")},
		{typ: "investigation", status: "agent-overview", want: guideLine("steps/investigation.md")},
		{typ: "implementation"},
		{typ: "investigation"},
		{typ: "project"},
		{typ: "pr-review"},
		{typ: "item"},
	}
	for _, tt := range tests {
		t.Run(tt.typ+" "+tt.status, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "")
			in := &ctrl.CreateInput{ID: "foo", Description: "d", Type: tt.typ, Status: tt.status}
			if err := f.ctrl.Create(t.Context(), in, func(context.Context) (string, error) { return "a", nil }); err != nil {
				t.Fatal(err)
			}
			want := "created " + f.path + "\n" + tt.want
			if diff := cmp.Diff(want, f.stdout.String()); diff != "" {
				t.Errorf("stdout (-want +got):\n%s", diff)
			}
		})
	}
}

func TestController_Set_guide(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, from, to, want string
	}{
		{name: "the stage changes", from: "human-overview", to: "agent-design", want: guideLine("steps/design.md")},
		{name: "only the turn changes", from: "agent-overview", to: "human-overview"},
		{name: "the status doesn't change", from: "agent-impl", to: "agent-impl"},
		{name: "to pending", from: "agent-impl", to: "pending"},
		{name: "back from pending", from: "pending", to: "agent-impl", want: guideLine("steps/implement.md")},
		{name: "done", from: "human-close", to: "done", want: guideLine("steps/cleanup.md")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, strings.Replace(baseYAML, "status: draft", "status: "+tt.from, 1))
			if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "status", Value: tt.to}); err != nil {
				t.Fatal(err)
			}
			_, got, _ := strings.Cut(f.stdout.String(), "\n")
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("stdout after the first line (-want +got):\n%s", diff)
			}
		})
	}
}

func TestController_Set_reviewGuide(t *testing.T) {
	t.Parallel()
	tests := []struct {
		from, to, want string
	}{
		{from: "draft", to: "doing"},
		{from: "doing", to: "in-review", want: reviewGuideLine("steps/handover.md")},
		{from: "in-review", to: "doing"},
		{from: "in-review", to: "in-review"},
		{from: "in-review", to: "pending"},
		{from: "in-review", to: "done", want: reviewGuideLine("shared/cleanup.md")},
		{from: "doing", to: "cancel", want: reviewGuideLine("shared/cleanup.md")},
		{from: "done", to: "cancel"},
	}
	for _, tt := range tests {
		t.Run(tt.from+" to "+tt.to, func(t *testing.T) {
			t.Parallel()
			yaml := strings.Replace(baseYAML, "status: draft", "status: "+tt.from, 1)
			yaml = strings.Replace(yaml, "type: implementation", "type: pr-review", 1)
			f := newFixture(t, yaml)
			if got := readTask(t, f.path).Type; got != "pr-review" {
				t.Fatalf("type = %q, want pr-review", got)
			}
			if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "status", Value: tt.to}); err != nil {
				t.Fatal(err)
			}
			_, got, _ := strings.Cut(f.stdout.String(), "\n")
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("stdout after the first line (-want +got):\n%s", diff)
			}
		})
	}
}

// A review of pr-review can be a draft, though it isn't the default.
func TestController_Create_draftReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "")
	in := &ctrl.CreateInput{ID: "foo", Description: "d", Type: "pr-review", Status: "draft"}
	if err := f.ctrl.Create(t.Context(), in, func(context.Context) (string, error) { return "a", nil }); err != nil {
		t.Fatal(err)
	}
	if got := readTask(t, f.path).Status; got != "draft" {
		t.Errorf("status = %q, want draft", got)
	}
}

// An old status left in task.yaml isn't an error when it's replaced with a new one.
func TestController_Set_oldStatus(t *testing.T) {
	t.Parallel()
	f := newFixture(t, strings.Replace(baseYAML, "status: draft # draft, agent-overview", "status: overview-design", 1))
	if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "status", Value: "human-overview"}); err != nil {
		t.Fatal(err)
	}
	if got := readTask(t, f.path).Status; got != "human-overview" {
		t.Errorf("status = %q, want human-overview", got)
	}
}

func TestController_Create_assigneeFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "")
	in := &ctrl.CreateInput{ID: "foo", Description: "d", Type: "project"}
	assignee := func(context.Context) (string, error) { return "", errors.New("gh failed") }
	if err := f.ctrl.Create(t.Context(), in, assignee); err != nil {
		t.Fatal(err)
	}
	got := readTask(t, f.path)
	if got.Status != "not-started" || len(got.Assignees) != 0 {
		t.Errorf("status = %q, assignees = %v", got.Status, got.Assignees)
	}
	if !strings.Contains(f.stderr.String(), "gh failed") {
		t.Errorf("no warning: %q", f.stderr.String())
	}
}

func TestController_Create_errors(t *testing.T) {
	t.Parallel()
	assignee := func(context.Context) (string, error) { return "octocat", nil }
	tests := []struct {
		name string
		in   *ctrl.CreateInput
	}{
		{name: "no description", in: &ctrl.CreateInput{ID: "foo", Type: "implementation"}},
		{name: "unknown type", in: &ctrl.CreateInput{ID: "foo", Description: "d", Type: "bug"}},
		{name: "status of another type", in: &ctrl.CreateInput{ID: "foo", Description: "d", Type: "implementation", Status: "completed"}},
		{name: "a tab", in: &ctrl.CreateInput{ID: "foo", Description: "a\tb", Type: "implementation"}},
		{name: "a path as the id", in: &ctrl.CreateInput{ID: "tasks/foo", Description: "d", Type: "implementation"}},
		{name: "a line break in the id", in: &ctrl.CreateInput{ID: "foo\n", Description: "d", Type: "implementation"}},
		{name: "an empty tag", in: &ctrl.CreateInput{ID: "foo", Description: "d", Type: "implementation", Tags: []string{""}}},
		{name: "parent is the task itself", in: &ctrl.CreateInput{ID: "foo", Description: "d", Type: "implementation", Parent: "foo"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "")
			if err := f.ctrl.Create(t.Context(), tt.in, assignee); err == nil {
				t.Fatal("no error")
			}
			if _, err := os.Stat(f.path); err == nil {
				t.Error("task.yaml was created")
			}
		})
	}
}

func TestController_missingTasksDir(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tasks")
	c := ctrl.New(dir, &bytes.Buffer{}, &bytes.Buffer{})
	c.SetCacheDir(t.TempDir())
	in := &ctrl.CreateInput{ID: "foo", Description: "d", Type: "implementation"}
	err := c.Create(t.Context(), in, func(context.Context) (string, error) { return "a", nil })
	if err == nil || !strings.Contains(err.Error(), "--tasks-dir") {
		t.Errorf("error = %v, want one suggesting --tasks-dir", err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the tasks directory was created")
	}
}

func TestController_Set(t *testing.T) {
	t.Parallel()
	f := newFixture(t, baseYAML)
	if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "status", Value: "agent-impl"}); err != nil {
		t.Fatal(err)
	}
	if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "description", Value: "a: b"}); err != nil {
		t.Fatal(err)
	}
	if err := f.ctrl.Set(&ctrl.SetInput{
		ID: "foo", Key: "type", Value: "project", Status: "in-progress", HasStatus: true,
	}); err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		"status: draft # draft, agent-overview", `status: "in-progress" # draft, agent-overview`,
		"description: 'Fix X: when Y'", `description: "a: b"`,
		"type: implementation", `type: "project"`,
	).Replace(baseYAML)
	if diff := cmp.Diff(want, f.read(t)); diff != "" {
		t.Errorf("task.yaml (-want +got):\n%s", diff)
	}
	wantOut := `set status of foo to "agent-impl"
If you work on foo in this session, its steps are now in steps/implement.md of dev-flow. Unless you have read it, run: saki skill show dev-flow steps/implement.md
set description of foo to "a: b"
set type of foo to "project"
set status of foo to "in-progress"
If you work on foo in this session, its steps are now in topics/project.md of dev-flow. Unless you have read it, run: saki skill show dev-flow topics/project.md
`
	if diff := cmp.Diff(wantOut, f.stdout.String()); diff != "" {
		t.Errorf("stdout (-want +got):\n%s", diff)
	}
}

func TestController_Set_unchanged(t *testing.T) {
	t.Parallel()
	f := newFixture(t, baseYAML)
	if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "status", Value: "draft"}); err != nil {
		t.Fatal(err)
	}
	f.assertUnchanged(t)
	if want := "status of foo is already \"draft\"\n"; f.stdout.String() != want {
		t.Errorf("stdout = %q, want %q", f.stdout.String(), want)
	}
}

func TestController_Set_errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   *ctrl.SetInput
	}{
		{name: "status of another type", in: &ctrl.SetInput{Key: "status", Value: "completed"}},
		{name: "status of a review of pr-review", in: &ctrl.SetInput{Key: "status", Value: "in-review"}},
		{name: "old status backlog", in: &ctrl.SetInput{Key: "status", Value: "backlog"}},
		{name: "old status todo", in: &ctrl.SetInput{Key: "status", Value: "todo"}},
		{name: "old status overview-design", in: &ctrl.SetInput{Key: "status", Value: "overview-design"}},
		{name: "old status detail-design", in: &ctrl.SetInput{Key: "status", Value: "detail-design"}},
		{name: "old status doing", in: &ctrl.SetInput{Key: "status", Value: "doing"}},
		{name: "type whose statuses don't have the current one", in: &ctrl.SetInput{Key: "type", Value: "project"}},
		{name: "type with a status of another type", in: &ctrl.SetInput{Key: "type", Value: "project", Status: "draft", HasStatus: true}},
		{name: "--status with another key", in: &ctrl.SetInput{Key: "status", Value: "doing", Status: "doing", HasStatus: true}},
		{name: "unknown type", in: &ctrl.SetInput{Key: "type", Value: "bug"}},
		{name: "name other than the task id", in: &ctrl.SetInput{Key: "name", Value: "bar"}},
		{name: "empty description", in: &ctrl.SetInput{Key: "description", Value: ""}},
		{name: "a line break", in: &ctrl.SetInput{Key: "description", Value: "a\nb"}},
		{name: "a list", in: &ctrl.SetInput{Key: "tags", Value: "a"}},
		{name: "assignees", in: &ctrl.SetInput{Key: "assignees", Value: "a"}},
		{name: "parent is the task itself", in: &ctrl.SetInput{Key: "parent", Value: "foo"}},
		{name: "the removed key project", in: &ctrl.SetInput{Key: "project", Value: "p"}},
		{name: "the removed key parent_task", in: &ctrl.SetInput{Key: "parent_task", Value: "p"}},
		{name: "claude_sessions", in: &ctrl.SetInput{Key: "claude_sessions", Value: "a"}},
		{name: "session", in: &ctrl.SetInput{Key: "session", Value: "a"}},
		{name: "parent_session", in: &ctrl.SetInput{Key: "parent_session", Value: "a"}},
		{name: "unknown key", in: &ctrl.SetInput{Key: "foo", Value: "a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, baseYAML)
			tt.in.ID = "foo"
			if err := f.ctrl.Set(tt.in); err == nil {
				t.Fatal("no error")
			}
			f.assertUnchanged(t)
		})
	}
}

func TestController_Set_missingTask(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "")
	if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "status", Value: "doing"}); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(filepath.Dir(f.path)); err == nil {
		t.Error("the task directory was created")
	}
}

func TestController_Set_unknownType(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "name: foo\nstatus: todo\n")
	if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "status", Value: "completed"}); err != nil {
		t.Fatal(err)
	}
	if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "status", Value: "unknown"}); err == nil {
		t.Error("no error for a status of no type")
	}
	// The status isn't checked when the current type is unknown, so that the type can be
	// set first.
	if err := f.ctrl.Set(&ctrl.SetInput{ID: "foo", Key: "type", Value: "implementation"}); err != nil {
		t.Errorf("set type: %v", err)
	}
}

func TestController_AddRemove(t *testing.T) {
	t.Parallel()
	f := newFixture(t, baseYAML)
	if err := f.ctrl.Add("foo", "derived_tasks", []string{"a", "b", "c", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := f.ctrl.Remove("foo", "derived_tasks", []string{"a", "x"}); err != nil {
		t.Fatal(err)
	}
	if got := readTask(t, f.path).DerivedTasks; !cmp.Equal(got, []string{"b", "c"}) {
		t.Errorf("derived_tasks = %v", got)
	}
	if err := f.ctrl.Remove("foo", "derived_tasks", []string{"b", "c"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.read(t), "\nderived_tasks: []\n") {
		t.Errorf("an empty list isn't []:\n%s", f.read(t))
	}
	wantOut := `added b, c to derived_tasks of foo
derived_tasks of foo already has a
removed a from derived_tasks of foo
derived_tasks of foo doesn't have x
removed b, c from derived_tasks of foo
`
	if diff := cmp.Diff(wantOut, f.stdout.String()); diff != "" {
		t.Errorf("stdout (-want +got):\n%s", diff)
	}
}

func TestController_AddRemove_worktrees(t *testing.T) {
	t.Parallel()
	// baseYAML has no worktrees.
	f := newFixture(t, baseYAML)
	if err := f.ctrl.Add("foo", "worktrees", []string{"rel/a"}); err == nil {
		t.Error("add: no error for a relative path")
	}
	f.assertUnchanged(t)
	if err := f.ctrl.Add("foo", "worktrees", []string{"/w/a/", "/w/a", "/w/x/../b"}); err != nil {
		t.Fatal(err)
	}
	if got := readTask(t, f.path).Worktrees; !cmp.Equal(got, []string{"/w/a", "/w/b"}) {
		t.Errorf("worktrees = %v", got)
	}
	if err := f.ctrl.Remove("foo", "worktrees", []string{"/w/a/"}); err != nil {
		t.Fatal(err)
	}
	if got := readTask(t, f.path).Worktrees; !cmp.Equal(got, []string{"/w/b"}) {
		t.Errorf("worktrees = %v", got)
	}
}

func TestController_AddRemove_unchanged(t *testing.T) {
	t.Parallel()
	f := newFixture(t, baseYAML)
	if err := f.ctrl.Add("foo", "derived_tasks", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if err := f.ctrl.Remove("foo", "tags", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	f.assertUnchanged(t)
}

func TestController_AddRemove_errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		key    string
		values []string
	}{
		{name: "assignees", key: "assignees", values: []string{"a"}},
		{name: "a scalar", key: "status", values: []string{"doing"}},
		{name: "the removed key sub_tasks", key: "sub_tasks", values: []string{"a"}},
		{name: "claude_sessions", key: "claude_sessions", values: []string{"a"}},
		{name: "session", key: "session", values: []string{"a"}},
		{name: "parent_session", key: "parent_session", values: []string{"a"}},
		{name: "an empty value", key: "tags", values: []string{""}},
		{name: "a tab", key: "tags", values: []string{"a\tb"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, baseYAML)
			if err := f.ctrl.Add("foo", tt.key, tt.values); err == nil {
				t.Error("add: no error")
			}
			if err := f.ctrl.Remove("foo", tt.key, tt.values); err == nil {
				t.Error("remove: no error")
			}
			f.assertUnchanged(t)
		})
	}
}

func TestController_SetSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t, baseYAML)
	steps := []*ctrl.SetSessionInput{
		{ID: "foo", SessionID: "s2"},
		{ID: "foo", SessionID: "p1", ParentSession: true},
		{ID: "foo", SessionID: "s2"},
		{ID: "foo", ParentSession: true, Clear: true, SessionID: "ignored"},
		{ID: "foo", ParentSession: true, Clear: true},
		{ID: "foo", SessionID: "s3"},
	}
	for _, in := range steps {
		if err := f.ctrl.SetSession(in); err != nil {
			t.Fatal(err)
		}
	}
	got := readTask(t, f.path)
	if got.Session != "s3" || got.ParentSession != "" {
		t.Errorf("session = %q, parent_session = %q, want s3 and empty", got.Session, got.ParentSession)
	}
	wantOut := `replaced session of foo: s1 -> s2
set parent_session of foo to p1
session of foo is already s2
cleared parent_session of foo (it was p1)
parent_session of foo is already empty
replaced session of foo: s2 -> s3
`
	if diff := cmp.Diff(wantOut, f.stdout.String()); diff != "" {
		t.Errorf("stdout (-want +got):\n%s", diff)
	}
}

func TestController_SetSession_unchanged(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		in      *ctrl.SetSessionInput
		wantErr bool
	}{
		{name: "the same session", in: &ctrl.SetSessionInput{SessionID: "s1"}},
		{name: "an empty session id", in: &ctrl.SetSessionInput{}, wantErr: true},
		{name: "an empty parent session id", in: &ctrl.SetSessionInput{ParentSession: true}, wantErr: true},
		{name: "a tab", in: &ctrl.SetSessionInput{SessionID: "a\tb"}, wantErr: true},
		{name: "unknown task", in: &ctrl.SetSessionInput{ID: "bar", SessionID: "s2"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, baseYAML)
			if tt.in.ID == "" {
				tt.in.ID = "foo"
			}
			err := f.ctrl.SetSession(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			f.assertUnchanged(t)
		})
	}
}
