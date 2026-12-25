package task_test

import (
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
	"github.com/suzuki-shunsuke/saki/pkg/git"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// fakeGit removes the directory of a worktree, or fails for the names in refuse.
type fakeGit struct {
	refuse string
}

func (g *fakeGit) Head(_ context.Context, path string) (*git.Head, error) {
	switch filepath.Base(path) {
	case "detached":
		return &git.Head{Commit: "c1"}, nil
	case "nohead":
		return nil, errors.New("no commit")
	}
	return &git.Head{Branch: "feat", Commit: "c1"}, nil
}

func (g *fakeGit) RemoveWorktree(_ context.Context, path string) error {
	if g.refuse != "" && filepath.Base(path) == g.refuse {
		return errors.New("contains modified or untracked files")
	}
	return os.RemoveAll(path) //nolint:wrapcheck
}

// fakePane records the closed panes, and what details.md had then.
type fakePane struct {
	err     error
	details string
	closed  []string
	seen    string
}

func (p *fakePane) ClosePane(_ context.Context, paneID string) error {
	p.closed = append(p.closed, paneID)
	b, _ := os.ReadFile(p.details)
	p.seen = string(b)
	return p.err
}

const heading = "## 2026-12-25 Cleanup\n\n"

type cleanupTest struct {
	name string
	typ  string
	// status defaults to done.
	status string
	// worktrees are the names of the worktrees recorded, and gone the ones without a directory.
	worktrees []string
	gone      string
	refuse    string
	// details is details.md before the cleanup, or "" when it doesn't exist.
	details     string
	noClosePane bool
	outside     bool
	paneErr     error
	wantErr     bool
	// wantDetails is details.md after the cleanup. {} is the directory of the worktrees.
	wantDetails string
	// wantLeft are the names left in worktrees.
	wantLeft   []string
	wantClosed bool
	wantStdout string
}

func cleanupTests() []cleanupTest {
	return []cleanupTest{
		{
			name: "all removed", worktrees: []string{"a", "detached", "nohead", "gone"}, gone: "gone", details: "# foo\n",
			wantDetails: "# foo\n\n" + heading + `- Removed the worktree {}/a (branch feat, commit c1)
- Removed the worktree {}/detached (detached, commit c1)
- Removed the worktree {}/nohead
- The worktree {}/gone was already gone
- Closing the herdr pane
`, wantClosed: true,
		},
		{
			name: "without --close-pane", worktrees: []string{"a"}, details: "# foo", noClosePane: true,
			wantDetails: "# foo\n\n" + heading + "- Removed the worktree {}/a (branch feat, commit c1)\n",
		},
		{name: "no worktree", details: "# foo\n", wantDetails: "# foo\n\n" + heading + "- Closing the herdr pane\n", wantClosed: true},
		{name: "nothing to do", details: "# foo\n", noClosePane: true, wantDetails: "# foo\n", wantStdout: "nothing to clean up"},
		{
			name: "a worktree is refused", worktrees: []string{"a", "b", "c"}, refuse: "a", details: "# foo\n", wantErr: true,
			wantDetails: "# foo\n\n" + heading + "- Removed the worktree {}/b (branch feat, commit c1)\n- Removed the worktree {}/c (branch feat, commit c1)\n",
			wantLeft:    []string{"a"},
		},
		{name: "only a refused worktree", worktrees: []string{"a"}, refuse: "a", details: "# foo\n", wantErr: true, wantDetails: "# foo\n", wantLeft: []string{"a"}},
		{name: "no details.md", wantDetails: heading + "- Closing the herdr pane\n", wantClosed: true},
		{name: "an item without details.md", typ: "item", status: "completed", wantClosed: true, wantStdout: "isn't recorded"},
		{name: "outside herdr", worktrees: []string{"a"}, outside: true, wantDetails: heading + "- Removed the worktree {}/a (branch feat, commit c1)\n", wantStdout: "HERDR_PANE_ID isn't set"},
		{
			name: "herdr fails", paneErr: errors.New("not\nfound"), wantErr: true, wantClosed: true,
			wantDetails: heading + "- Closing the herdr pane\n- The herdr pane wasn't closed: not found\n",
		},
		{name: "interrupted", paneErr: herdr.ErrInterrupted, wantErr: true, wantClosed: true, wantDetails: heading + "- Closing the herdr pane\n"},
		{name: "not finished", status: "agent-impl", worktrees: []string{"a"}, details: "# foo\n", wantErr: true, wantDetails: "# foo\n", wantLeft: []string{"a"}},
		{name: "a project in progress", typ: "project", status: "in-progress", wantDetails: heading + "- Closing the herdr pane\n", wantClosed: true},
	}
}

func TestController_Cleanup(t *testing.T) {
	t.Parallel()
	for _, tt := range cleanupTests() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testCleanup(t, &tt)
		})
	}
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func paths(dir string, names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, filepath.Join(dir, n))
	}
	return out
}

func testCleanup(t *testing.T, tt *cleanupTest) {
	t.Helper()
	f, dir := cleanupFixture(t, tt)
	details := filepath.Join(filepath.Dir(f.path), "details.md")
	in := &ctrl.CleanupInput{ID: "foo", ClosePane: !tt.noClosePane, PaneID: "w1:p1", Now: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
	if tt.outside {
		in.PaneID = ""
	}
	pane := &fakePane{err: tt.paneErr, details: details}
	if err := f.ctrl.Cleanup(t.Context(), in, &fakeGit{refuse: tt.refuse}, pane); (err != nil) != tt.wantErr {
		t.Errorf("Cleanup() = %v, want an error: %v", err, tt.wantErr)
	}
	b, err := os.ReadFile(details)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if diff := cmp.Diff(strings.ReplaceAll(tt.wantDetails, "{}", dir), string(b)); diff != "" {
		t.Errorf("details.md (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(paths(dir, tt.wantLeft), append([]string{}, readTask(t, f.path).Worktrees...)); diff != "" {
		t.Errorf("worktrees (-want +got):\n%s", diff)
	}
	checkCleanupPane(t, tt, pane)
	if !strings.Contains(f.stdout.String(), tt.wantStdout) {
		t.Errorf("stdout = %q, want %q", f.stdout.String(), tt.wantStdout)
	}
	if tt.refuse != "" && !strings.Contains(f.stderr.String(), "(branch feat, commit c1): contains modified or untracked files") {
		t.Errorf("stderr doesn't have the commit and git's reason: %q", f.stderr.String())
	}
}

func checkCleanupPane(t *testing.T, tt *cleanupTest, pane *fakePane) {
	t.Helper()
	if got := len(pane.closed) > 0; got != tt.wantClosed {
		t.Errorf("closed = %v, want %v", pane.closed, tt.wantClosed)
	}
	if tt.wantClosed && tt.typ != "item" && !strings.Contains(pane.seen, "Closing the herdr pane") {
		t.Errorf("the pane was closed before it was recorded: %q", pane.seen)
	}
}

// cleanupFixture creates the task of tt, and returns it with the directory of its worktrees.
func cleanupFixture(t *testing.T, tt *cleanupTest) (*fixture, string) {
	t.Helper()
	f := newFixture(t, strings.NewReplacer(
		"type: implementation", "type: "+or(tt.typ, "implementation"),
		"status: draft", "status: "+or(tt.status, "done")).Replace(baseYAML))
	dir := t.TempDir()
	for _, p := range paths(dir, tt.worktrees) {
		if filepath.Base(p) != tt.gone {
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.ctrl.Add("foo", "worktrees", []string{p}); err != nil {
			t.Fatal(err)
		}
	}
	if tt.details != "" {
		if err := os.WriteFile(filepath.Join(filepath.Dir(f.path), "details.md"), []byte(tt.details), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return f, dir
}

// TestController_Cleanup_tasksDir checks that a worktree holding the tasks directory isn't
// removed, also when it's recorded through a symbolic link.
func TestController_Cleanup_tasksDir(t *testing.T) {
	t.Parallel()
	f := newFixture(t, strings.Replace(baseYAML, "status: draft", "status: done", 1))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Dir(f.tasksDir), link); err != nil {
		t.Fatal(err)
	}
	if err := f.ctrl.Add("foo", "worktrees", []string{filepath.Dir(f.tasksDir), link}); err != nil {
		t.Fatal(err)
	}
	pane := &fakePane{}
	in := &ctrl.CleanupInput{ID: "foo", ClosePane: true, PaneID: "w1:p1"}
	if err := f.ctrl.Cleanup(t.Context(), in, &fakeGit{}, pane); !errors.Is(err, ctrl.ErrWorktreeLeft) {
		t.Errorf("Cleanup() = %v, want %v", err, ctrl.ErrWorktreeLeft)
	}
	if got := readTask(t, f.path).Worktrees; len(got) != 2 {
		t.Errorf("worktrees = %v", got)
	}
	if len(pane.closed) > 0 {
		t.Error("the pane was closed")
	}
}

// TestController_Cleanup_unwritable checks that the pane isn't closed when the cleanup can't be
// recorded, and that the next run goes on.
func TestController_Cleanup_unwritable(t *testing.T) {
	t.Parallel()
	f := newFixture(t, strings.Replace(baseYAML, "status: draft", "status: done", 1))
	if err := f.ctrl.Add("foo", "worktrees", []string{filepath.Join(t.TempDir(), "gone")}); err != nil {
		t.Fatal(err)
	}
	details := filepath.Join(filepath.Dir(f.path), "details.md")
	if err := os.Mkdir(details, 0o755); err != nil {
		t.Fatal(err)
	}
	pane := &fakePane{}
	in := &ctrl.CleanupInput{ID: "foo", ClosePane: true, PaneID: "w1:p1"}
	if err := f.ctrl.Cleanup(t.Context(), in, &fakeGit{}, pane); err == nil {
		t.Error("no error")
	}
	if len(pane.closed) > 0 {
		t.Error("the pane was closed")
	}
	if err := os.Remove(details); err != nil {
		t.Fatal(err)
	}
	if err := f.ctrl.Cleanup(t.Context(), in, &fakeGit{}, pane); err != nil {
		t.Fatal(err)
	}
	if got := readTask(t, f.path).Worktrees; len(got) != 0 || len(pane.closed) != 1 {
		t.Errorf("worktrees = %v, closed = %v", got, pane.closed)
	}
}
