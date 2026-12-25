// Package git runs git on the worktrees of tasks.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// Client runs git.
type Client struct {
	command string
}

// New creates a Client running the git command in PATH.
func New() *Client {
	return &Client{command: "git"}
}

// Head is what a worktree has checked out.
type Head struct {
	// Branch is the name of the branch, or empty when HEAD is detached.
	Branch string
	// Commit is the full commit hash.
	Commit string
}

// Head returns what the worktree at path has checked out.
func (c *Client) Head(ctx context.Context, path string) (*Head, error) {
	commit, err := c.run(ctx, path, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return nil, err
	}
	branch, err := c.run(ctx, path, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			return nil, err
		}
		// With --quiet, git exits with 1 when HEAD is detached.
		branch = ""
	}
	return &Head{Branch: branch, Commit: commit}, nil
}

// RemoveWorktree removes the worktree at path, an absolute path, without --force, so git refuses to
// remove one with modified or untracked files, a locked one, and the main one. Ignored files
// are removed with the worktree. The branch isn't deleted.
func (c *Client) RemoveWorktree(ctx context.Context, path string) error {
	// With status.showUntrackedFiles=no in the user's configuration, git would remove a worktree
	// with untracked files.
	_, err := c.run(ctx, path, "-c", "status.showUntrackedFiles=normal", "worktree", "remove", path)
	return err
}

// repoEnv are the environment variables telling git which repository to use, printed by
// git rev-parse --local-env-vars. git sets some of them for hooks, and GIT_DIR takes precedence
// over -C.
var repoEnv = []string{ //nolint:gochecknoglobals
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
	"GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
	"GIT_SHALLOW_FILE", "GIT_COMMON_DIR",
}

// Env returns the environment variables without the ones telling git which repository to use,
// so that git uses the repository of the directory it runs in.
func Env() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(repoEnv, name)
	})
}

// run runs git in the directory dir without a shell, and returns the standard output without
// the spaces around it. There is no timeout, because removing a large worktree takes long.
func (c *Client) run(ctx context.Context, dir string, args ...string) (string, error) {
	// The command is git, and it runs without a shell, so a path can't inject a command.
	cmd := exec.CommandContext(ctx, c.command, append([]string{"-C", dir}, args...)...) //nolint:gosec
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	cmd.Env = Env()
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if s := strings.TrimSpace(stderr.String()); s != "" {
			return "", fmt.Errorf("%s: %w", s, err)
		}
		return "", fmt.Errorf("run git: %w", err)
	}
	return strings.TrimSpace(stdout.String()), nil
}
