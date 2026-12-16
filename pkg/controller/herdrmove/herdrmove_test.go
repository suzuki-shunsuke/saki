package herdrmove_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/herdrmove"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// fakeHerdr stands in for herdr, recording the calls in order.
type fakeHerdr struct {
	pane       *herdr.Pane
	paneErr    error
	workspaces []herdr.Workspace
	listErr    error
	label      string
	labelErr   error
	moveErr    error
	calls      []string
}

func (f *fakeHerdr) GetPane(_ context.Context, paneID string) (*herdr.Pane, error) {
	f.calls = append(f.calls, "pane get "+paneID)
	return f.pane, f.paneErr
}

func (f *fakeHerdr) ListWorkspaces(context.Context) ([]herdr.Workspace, error) {
	f.calls = append(f.calls, "workspace list")
	return f.workspaces, f.listErr
}

func (f *fakeHerdr) TabLabel(_ context.Context, tabID string) (string, error) {
	f.calls = append(f.calls, "tab get "+tabID)
	return f.label, f.labelErr
}

func (f *fakeHerdr) MovePaneToNewTab(_ context.Context, paneID, workspaceID, label string, focus bool) error {
	f.calls = append(f.calls, "pane move "+paneID+" --new-tab "+workspaceID+" "+label+" focus="+strconv.FormatBool(focus))
	return f.moveErr
}

func (f *fakeHerdr) MovePaneToNewWorkspace(_ context.Context, paneID, label, tabLabel string, focus bool) error {
	f.calls = append(f.calls, "pane move "+paneID+" --new-workspace "+label+" "+tabLabel+" focus="+strconv.FormatBool(focus))
	return f.moveErr
}

// writeTask writes task.yaml of the task foo and returns the task directory.
func writeTask(t *testing.T, content string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks", "foo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "task.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

const ar2Task = "name: foo\nrepositories:\n  - https://github.com/aquaproj/ar2\n"

func TestMove(t *testing.T) { //nolint:funlen
	t.Parallel()
	tests := []struct {
		name      string
		task      string
		herdr     *fakeHerdr
		want      string
		wantCalls []string
	}{
		{
			// The pane in front is moved to a new tab of the first workspace named after the
			// repository, ignoring case, keeping the label of its tab, and brought to the front.
			name: "workspace exists",
			task: ar2Task,
			herdr: &fakeHerdr{
				pane:       &herdr.Pane{PaneID: "w1:p3", TabID: "w1:t2", WorkspaceID: "w1", Focused: true},
				workspaces: []herdr.Workspace{{WorkspaceID: "w1", Label: "saki"}, {WorkspaceID: "w4", Label: "AR2"}, {WorkspaceID: "w5", Label: "ar2"}},
				label:      "task foo",
			},
			want:      "Moved the pane to the workspace AR2",
			wantCalls: []string{"pane get w1:p3", "workspace list", "tab get w1:t2", "pane move w1:p3 --new-tab w4 task foo focus=true"},
		},
		{
			// A pane not in front is moved without changing what the human sees.
			name: "pane not in front",
			task: ar2Task,
			herdr: &fakeHerdr{
				pane:       &herdr.Pane{PaneID: "w1:p3", TabID: "w1:t2", WorkspaceID: "w1"},
				workspaces: []herdr.Workspace{{WorkspaceID: "w4", Label: "ar2"}},
				label:      "task foo",
			},
			want:      "Moved the pane to the workspace ar2",
			wantCalls: []string{"pane get w1:p3", "workspace list", "tab get w1:t2", "pane move w1:p3 --new-tab w4 task foo focus=false"},
		},
		{
			// Without the workspace, one is created holding only the pane.
			name: "no workspace",
			task: ar2Task,
			herdr: &fakeHerdr{
				pane:       &herdr.Pane{PaneID: "w1:p3", TabID: "w1:t2", WorkspaceID: "w1", Focused: true},
				workspaces: []herdr.Workspace{{WorkspaceID: "w1", Label: "saki"}},
				label:      "task foo",
			},
			want:      "Moved the pane to a new workspace ar2",
			wantCalls: []string{"pane get w1:p3", "workspace list", "tab get w1:t2", "pane move w1:p3 --new-workspace ar2 task foo focus=true"},
		},
		{
			name: "already in the workspace",
			task: ar2Task,
			herdr: &fakeHerdr{
				pane:       &herdr.Pane{PaneID: "w1:p3", TabID: "w4:t2", WorkspaceID: "w4"},
				workspaces: []herdr.Workspace{{WorkspaceID: "w4", Label: "ar2"}},
			},
			want:      "The pane is already in the workspace ar2",
			wantCalls: []string{"pane get w1:p3", "workspace list"},
		},
		{
			// A review of pr-review goes to the repository of its pull request.
			name: "review",
			task: "name: foo\ntype: pr-review\nrepositories:\n  - https://github.com/aquaproj/ar2\npull_requests:\n  - https://github.com/aquaproj/aqua/pull/1\n",
			herdr: &fakeHerdr{
				pane:  &herdr.Pane{PaneID: "w1:p3", TabID: "w1:t2", WorkspaceID: "w1"},
				label: "review aquaproj/aqua#1",
			},
			want:      "Moved the pane to a new workspace aqua",
			wantCalls: []string{"pane get w1:p3", "workspace list", "tab get w1:t2", "pane move w1:p3 --new-workspace aqua review aquaproj/aqua#1 focus=false"},
		},
		{
			name:  "no repository",
			task:  "name: foo\n",
			herdr: &fakeHerdr{},
			want:  "foo has no GitHub repository: the pane isn't moved",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := herdrmove.New(tt.herdr, "w1:p3").Move(t.Context(), writeTask(t, tt.task))
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("message = %q, want %q", got, tt.want)
			}
			if diff := cmp.Diff(tt.wantCalls, tt.herdr.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMoveFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	pane := &herdr.Pane{PaneID: "w1:p3", TabID: "w1:t2", WorkspaceID: "w1"}
	tests := []struct {
		name   string
		paneID string
		noTask bool
		herdr  *fakeHerdr
	}{
		{name: "outside herdr", herdr: &fakeHerdr{}},
		{name: "no task.yaml", paneID: "w1:p3", noTask: true, herdr: &fakeHerdr{}},
		{name: "pane get fails", paneID: "w1:p3", herdr: &fakeHerdr{paneErr: boom}},
		{name: "workspace list fails", paneID: "w1:p3", herdr: &fakeHerdr{pane: pane, listErr: boom}},
		{name: "tab get fails", paneID: "w1:p3", herdr: &fakeHerdr{pane: pane, labelErr: boom}},
		{name: "move fails", paneID: "w1:p3", herdr: &fakeHerdr{pane: pane, moveErr: boom}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := writeTask(t, ar2Task)
			if tt.noTask {
				dir = filepath.Join(filepath.Dir(dir), "bar")
			}
			if _, err := herdrmove.New(tt.herdr, tt.paneID).Move(t.Context(), dir); err == nil {
				t.Fatal("an error should be returned")
			}
		})
	}
	if _, err := herdrmove.New(&fakeHerdr{}, "").Move(t.Context(), "tasks/foo"); !errors.Is(err, herdrmove.ErrOutsideHerdr) {
		t.Errorf("outside herdr: %v, want ErrOutsideHerdr", err)
	}
}
