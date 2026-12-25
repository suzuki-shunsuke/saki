package git_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/suzuki-shunsuke/saki/pkg/git"
)

// runGit runs git in dir without the user's configuration, and returns its output. git.Env keeps
// it from operating on the repository of saki when the tests run in a git hook.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{ //nolint:gosec
		"-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
	}, args...)...)
	cmd.Env = append(git.Env(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newWorktree creates a repository and its worktree with the arguments of git worktree add, and
// returns their paths.
func newWorktree(t *testing.T, args ...string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	repo, wt := filepath.Join(dir, "repo"), filepath.Join(dir, "wt")
	runGit(t, dir, "init", "-q", repo)
	runGit(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	runGit(t, repo, append([]string{"worktree", "add", "-q", wt}, args...)...)
	return repo, wt
}

func TestClient_Head(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		args   []string
		branch string
	}{
		{name: "branch", args: []string{"-b", "feat/a"}, branch: "feat/a"},
		{name: "detached", args: []string{"--detach"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, wt := newWorktree(t, tt.args...)
			want := git.Head{Branch: tt.branch, Commit: runGit(t, wt, "rev-parse", "HEAD")}
			got, err := git.New().Head(t.Context(), wt)
			if err != nil {
				t.Fatal(err)
			}
			if *got != want {
				t.Errorf("Head() = %+v, want %+v", *got, want)
			}
		})
	}
	if _, err := git.New().Head(t.Context(), t.TempDir()); err == nil {
		t.Error("no error outside a repository")
	}
}

func TestClient_RemoveWorktree(t *testing.T) {
	t.Parallel()
	repo, wt := newWorktree(t, "-b", "a")
	if err := git.New().RemoveWorktree(t.Context(), wt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree remains: %v", err)
	}
	if got := runGit(t, repo, "branch", "--list", "a"); got == "" {
		t.Error("the branch was deleted")
	}
}

// TestClient_env checks that the repository of the path is used even if the environment
// variables tell another one, as in a git hook.
func TestClient_env(t *testing.T) {
	other, _ := newWorktree(t, "-b", "other")
	_, wt := newWorktree(t, "-b", "a")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	c := git.New()
	head, err := c.Head(t.Context(), wt)
	if err != nil {
		t.Fatal(err)
	}
	if head.Branch != "a" {
		t.Errorf("branch = %q, want a", head.Branch)
	}
	if err := c.RemoveWorktree(t.Context(), wt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree remains: %v", err)
	}
}

func TestClient_RemoveWorktree_untracked(t *testing.T) {
	t.Parallel()
	repo, wt := newWorktree(t, "-b", "a")
	// With this configuration, git worktree remove ignores untracked files.
	runGit(t, repo, "config", "status.showUntrackedFiles", "no")
	file := filepath.Join(wt, "new")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := git.New().RemoveWorktree(t.Context(), wt)
	if err == nil || !strings.Contains(err.Error(), "untracked") {
		t.Errorf("RemoveWorktree() = %v, want the reason of git", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the untracked file was removed: %v", err)
	}
}
