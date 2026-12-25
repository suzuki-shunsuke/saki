package task_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	ctrl "github.com/suzuki-shunsuke/saki/pkg/controller/task"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// fakeSetter stands in for herdr with one pane, recording the changes in order. The changes
// are applied, so that the command can be run again.
type fakeSetter struct {
	pane       herdr.Pane
	label      string
	workspaces []herdr.Workspace
	// fail is the call to fail.
	fail  string
	calls []string
}

var errHerdr = errors.New("herdr failed")

func (f *fakeSetter) GetPane(context.Context, string) (*herdr.Pane, error) {
	p := f.pane
	return &p, f.err("get")
}

func (f *fakeSetter) TabLabel(_ context.Context, tabID string) (string, error) {
	if tabID != f.pane.TabID {
		return "", errors.New("unknown tab " + tabID)
	}
	return f.label, f.err("label")
}

func (f *fakeSetter) RenameTab(_ context.Context, tabID, label string) error {
	if err := f.err("rename"); err != nil {
		return err
	}
	f.calls = append(f.calls, "rename "+tabID+" "+label)
	f.label = label
	return nil
}

func (f *fakeSetter) ListWorkspaces(context.Context) ([]herdr.Workspace, error) {
	return f.workspaces, f.err("list")
}

func (f *fakeSetter) MovePaneToNewTab(_ context.Context, paneID, workspaceID, label string, focus bool) error {
	if err := f.err("move"); err != nil {
		return err
	}
	f.calls = append(f.calls, "move "+paneID+" to "+workspaceID+" "+label+" focus="+strconv.FormatBool(focus))
	f.pane.WorkspaceID = workspaceID
	f.label = label
	return nil
}

func (f *fakeSetter) MovePaneToNewWorkspace(_ context.Context, paneID, label, tabLabel string, focus bool) error {
	if err := f.err("move"); err != nil {
		return err
	}
	f.calls = append(f.calls, "move "+paneID+" to new "+label+" "+tabLabel+" focus="+strconv.FormatBool(focus))
	return nil
}

func (f *fakeSetter) err(call string) error {
	if f.fail == call {
		return errHerdr
	}
	return nil
}

const (
	noRepoTask = "name: foo\n"
	ar2Task    = "name: foo\nrepositories:\n  - https://github.com/aquaproj/ar2\n"
)

// writePaneTask writes the task.yaml of the task foo and returns the tasks directory.
func writePaneTask(t *testing.T, content string) string {
	t.Helper()
	tasksDir := t.TempDir()
	dir := filepath.Join(tasksDir, "foo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "task.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return tasksDir
}

func TestController_SetPane(t *testing.T) { //nolint:funlen
	t.Parallel()
	// The pane is in the workspace saki, w1.
	workspaces := []herdr.Workspace{{WorkspaceID: "w1", Label: "saki"}, {WorkspaceID: "w4", Label: "AR2"}, {WorkspaceID: "w5", Label: "ar2"}}
	const (
		rename = "rename w1:t2 task foo"
		moved  = "Moved the pane to the workspace AR2\n"
	)
	tests := []struct {
		name       string
		task       string
		label      string
		oldID      string
		focused    bool
		workspaces []herdr.Workspace
		want       string
		wantCalls  []string
	}{
		{
			// The workspace is the first one named after the repository, ignoring case.
			name: "new task", task: ar2Task, label: "new task", focused: true, workspaces: workspaces,
			want:      "Renamed the tab from \"new task\" to \"task foo\"\n" + moved,
			wantCalls: []string{rename, "move w1:p3 to w4 task foo focus=true"},
		},
		{
			name: "new task in the workspace", task: ar2Task, label: "new task",
			workspaces: []herdr.Workspace{{WorkspaceID: "w1", Label: "ar2"}},
			want:       "Renamed the tab from \"new task\" to \"task foo\"\nThe pane wasn't moved: it's already in the workspace ar2\n",
			wantCalls:  []string{rename},
		},
		{
			name: "new task without a repository", task: noRepoTask, label: "new task", workspaces: workspaces,
			want:      "Renamed the tab from \"new task\" to \"task foo\"\nThe pane wasn't moved: the task has no GitHub repository\n",
			wantCalls: []string{rename},
		},
		{
			name: "no workspace", task: ar2Task, label: "new task", workspaces: workspaces[:1],
			want:      "Renamed the tab from \"new task\" to \"task foo\"\nMoved the pane to a new workspace ar2\n",
			wantCalls: []string{rename, "move w1:p3 to new ar2 task foo focus=false"},
		},
		{
			// A pane not in front is moved without changing what the human sees.
			name: "tab of the task", task: ar2Task, label: "task foo", workspaces: workspaces,
			want:      moved,
			wantCalls: []string{"move w1:p3 to w4 task foo focus=false"},
		},
		{
			name: "tab of the task in the workspace", task: ar2Task, label: "task foo",
			workspaces: []herdr.Workspace{{WorkspaceID: "w1", Label: "ar2"}},
			want:       "The pane wasn't moved: it's already in the workspace ar2\n",
		},
		{
			name: "tab of the task without a repository", task: noRepoTask, label: "task foo", workspaces: workspaces,
			want: "The pane wasn't moved: the task has no GitHub repository\n",
		},
		{
			name: "another name", task: ar2Task, label: "task foobar", workspaces: workspaces,
			want: "Nothing was changed: the tab is named \"task foobar\", not \"new task\" or \"task foo\"\n",
		},
		{
			name: "old id", task: ar2Task, label: "task bar", oldID: "bar", workspaces: workspaces,
			want:      "Renamed the tab from \"task bar\" to \"task foo\"\n" + moved,
			wantCalls: []string{rename, "move w1:p3 to w4 task foo focus=false"},
		},
		{
			name: "another name with old id", task: ar2Task, label: "review a/b#1", oldID: "bar", workspaces: workspaces,
			want: "Nothing was changed: the tab is named \"review a/b#1\", not \"new task\" or \"task foo\"\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := &fakeSetter{
				pane:       herdr.Pane{PaneID: "w1:p3", TabID: "w1:t2", WorkspaceID: "w1", Focused: tt.focused},
				label:      tt.label,
				workspaces: tt.workspaces,
			}
			out := &bytes.Buffer{}
			in := &ctrl.SetPaneInput{ID: "foo", OldID: tt.oldID, HasOldID: tt.oldID != "", PaneID: "w1:p3"}
			if err := ctrl.New(writePaneTask(t, tt.task), out, io.Discard).SetPane(t.Context(), in, h); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, out.String()); diff != "" {
				t.Errorf("output (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantCalls, h.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
		})
	}
}

func TestController_SetPane_herdrFailure(t *testing.T) {
	t.Parallel()
	for _, fail := range []string{"get", "label", "rename", "list", "move"} {
		t.Run(fail, func(t *testing.T) {
			t.Parallel()
			h := &fakeSetter{
				pane:       herdr.Pane{PaneID: "w1:p3", TabID: "w1:t2", WorkspaceID: "w1"},
				label:      "new task",
				workspaces: []herdr.Workspace{{WorkspaceID: "w4", Label: "ar2"}},
				fail:       fail,
			}
			c := ctrl.New(writePaneTask(t, ar2Task), io.Discard, io.Discard)
			in := &ctrl.SetPaneInput{ID: "foo", PaneID: "w1:p3"}
			if err := c.SetPane(t.Context(), in, h); !errors.Is(err, errHerdr) {
				t.Fatalf("error = %v, want %v", err, errHerdr)
			}
			// Running it again does what is left.
			h.fail = ""
			if err := c.SetPane(t.Context(), in, h); err != nil {
				t.Fatal(err)
			}
			want := []string{"rename w1:t2 task foo", "move w1:p3 to w4 task foo focus=false"}
			if diff := cmp.Diff(want, h.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
		})
	}
}

func TestController_SetPane_input(t *testing.T) {
	t.Parallel()
	const pane = "w1:p3"
	missing := filepath.Join(t.TempDir(), "tasks")
	tasksDir := writePaneTask(t, ar2Task)
	tests := []struct {
		name     string
		tasksDir string
		in       *ctrl.SetPaneInput
		wantErr  bool
	}{
		{name: "outside herdr", tasksDir: tasksDir, in: &ctrl.SetPaneInput{ID: "foo"}},
		{name: "outside herdr without the tasks directory", tasksDir: missing, in: &ctrl.SetPaneInput{ID: "foo"}},
		{name: "outside herdr with a path", tasksDir: tasksDir, in: &ctrl.SetPaneInput{ID: "tasks/foo"}, wantErr: true},
		{name: "outside herdr with an empty old id", tasksDir: tasksDir, in: &ctrl.SetPaneInput{ID: "foo", HasOldID: true}, wantErr: true},
		{name: "same old id", tasksDir: tasksDir, in: &ctrl.SetPaneInput{ID: "foo", OldID: "foo", HasOldID: true, PaneID: pane}, wantErr: true},
		{name: "no tasks directory", tasksDir: missing, in: &ctrl.SetPaneInput{ID: "foo", PaneID: pane}, wantErr: true},
		{name: "no task", tasksDir: tasksDir, in: &ctrl.SetPaneInput{ID: "bar", PaneID: pane}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := &fakeSetter{pane: herdr.Pane{PaneID: pane, TabID: "w1:t2", WorkspaceID: "w1"}, label: "new task"}
			err := ctrl.New(tt.tasksDir, io.Discard, io.Discard).SetPane(t.Context(), tt.in, h)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if len(h.calls) != 0 {
				t.Errorf("herdr was changed: %v", h.calls)
			}
		})
	}
}
