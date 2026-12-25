package task

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/suzuki-shunsuke/saki/pkg/git"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// detailsFile is the document of a task the cleanup is recorded in.
const detailsFile = "details.md"

// Git is what Cleanup calls in git.
type Git interface {
	Head(ctx context.Context, path string) (*git.Head, error)
	RemoveWorktree(ctx context.Context, path string) error
}

// PaneCloser is what Cleanup calls in herdr.
type PaneCloser interface {
	ClosePane(ctx context.Context, paneID string) error
}

// CleanupInput is the input of Cleanup.
type CleanupInput struct {
	ID string
	// ClosePane closes the pane PaneID at the end.
	ClosePane bool
	// PaneID is the herdr pane the command runs in (HERDR_PANE_ID), or empty outside herdr.
	PaneID string
	// Now is the time of the cleanup, whose date is recorded.
	Now time.Time
}

// ErrWorktreeLeft is returned by Cleanup when a worktree couldn't be removed.
var ErrWorktreeLeft = errors.New("some worktrees couldn't be removed")

// Cleanup removes the worktrees of a finished task, records it in details.md and task.yaml, and
// closes the pane with in.ClosePane. When a worktree can't be removed, the others are removed
// and recorded, and the pane isn't closed.
func (c *Controller) Cleanup(ctx context.Context, in *CleanupInput, g Git, pane PaneCloser) error {
	// The current directory may be in a worktree to remove, and then a relative path stops
	// working.
	tasksDir, err := filepath.Abs(c.tasksDir)
	if err != nil {
		return fmt.Errorf("get the absolute path of the tasks directory: %w", err)
	}
	abs := *c
	abs.tasksDir = tasksDir
	return abs.cleanup(ctx, in, g, pane)
}

func (c *Controller) cleanup(ctx context.Context, in *CleanupInput, g Git, pane PaneCloser) error {
	f, err := c.load(in.ID)
	if err != nil {
		return err
	}
	t := f.Task
	if err := checkFinished(in.ID, t); err != nil {
		return err
	}
	closePane := c.canClosePane(in)
	if len(t.Worktrees) == 0 && !closePane {
		fmt.Fprintf(c.stdout, "%s has nothing to clean up\n", in.ID)
		return nil
	}
	rec, err := c.newRecorder(in, t.Type)
	if err != nil {
		return err
	}
	if err := c.cleanupWorktrees(ctx, in.ID, t.Worktrees, g, rec); err != nil || !closePane {
		return err
	}
	return c.closePane(ctx, in.PaneID, pane, rec)
}

// canClosePane reports whether to close the pane, telling when it's asked to outside herdr.
func (c *Controller) canClosePane(in *CleanupInput) bool {
	if in.ClosePane && in.PaneID == "" {
		fmt.Fprintln(c.stdout, "The pane isn't closed: HERDR_PANE_ID isn't set, so the command isn't running in a herdr pane")
		return false
	}
	return in.ClosePane
}

// checkFinished checks that the task is finished, so that a wrong task id doesn't remove the
// worktrees of a task being worked on. The session of a project is cleaned up once it has
// created the children, so any status is allowed for a project.
func checkFinished(id string, t *task.Task) error {
	if t.Type == task.TypeProject || task.Finished(t.Type, t.Status) {
		return nil
	}
	return fmt.Errorf("the task %s isn't finished: its status is %q. Nothing was cleaned up", id, t.Status)
}

// cleanupWorktrees removes the worktrees, and records the removed ones in details.md and then
// in task.yaml. If it fails between them, the next run finds the worktrees already gone.
func (c *Controller) cleanupWorktrees(ctx context.Context, id string, paths []string, g Git, rec *recorder) error {
	var removed, lines []string
	failed := false
	for _, path := range paths {
		line, err := c.removeWorktree(ctx, path, g)
		if err != nil {
			failed = true
			fmt.Fprintf(c.stderr, "The worktree %s couldn't be removed: %v\n", path, err)
			continue
		}
		fmt.Fprintln(c.stdout, line)
		removed = append(removed, path)
		lines = append(lines, line)
	}
	if len(removed) > 0 {
		if err := rec.write(lines...); err != nil {
			return err
		}
		if err := c.forgetWorktrees(ctx, id, removed); err != nil {
			return err
		}
	}
	if failed {
		fmt.Fprintln(c.stderr, "Don't use --force or discard the changes on your own judgment: tell the human the reasons, and ask what to do.")
		return ErrWorktreeLeft
	}
	return nil
}

// removeWorktree removes the worktree at path, and returns the line to record.
func (c *Controller) removeWorktree(ctx context.Context, path string, g Git) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("it isn't an absolute path")
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "The worktree " + path + " was already gone", nil
		}
		return "", fmt.Errorf("check the directory: %w", err)
	}
	inside, err := isInside(c.tasksDir, info)
	if err != nil {
		return "", err
	}
	if inside {
		// git removes ignored files without a word, and the tasks directory may be ignored.
		return "", fmt.Errorf("the tasks directory %s is in it", c.tasksDir)
	}
	desc := ""
	// The commit is recorded so that commits on a detached HEAD, which no branch has, can be
	// found later. The worktree is removed even if it can't be read.
	if head, err := g.Head(ctx, path); err == nil {
		branch := "detached"
		if head.Branch != "" {
			branch = "branch " + head.Branch
		}
		desc = fmt.Sprintf(" (%s, commit %s)", branch, head.Commit)
	}
	if err := g.RemoveWorktree(ctx, path); err != nil {
		// git may fail after removing a part of the worktree, and then the commit can't be read
		// any more.
		return "", fmt.Errorf("git worktree remove%s: %w", desc, err)
	}
	return "Removed the worktree " + path + desc, nil
}

// isInside reports whether path is the directory dir or in it, following symbolic links.
func isInside(path string, dir fs.FileInfo) (bool, error) {
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, fmt.Errorf("resolve the path of the tasks directory: %w", err)
	}
	for {
		info, err := os.Stat(p)
		if err != nil {
			return false, fmt.Errorf("check a directory above the tasks directory: %w", err)
		}
		if os.SameFile(info, dir) {
			return true, nil
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false, nil
		}
		p = parent
	}
}

// forgetWorktrees removes the paths from worktrees of task.yaml. task.yaml is read again
// holding the lock, because the lock isn't held while the worktrees are removed.
func (c *Controller) forgetWorktrees(ctx context.Context, id string, paths []string) error {
	return c.withLock(ctx, func() error {
		f, err := c.load(id)
		if err != nil {
			return err
		}
		newT := *f.Task
		newT.Worktrees = slices.DeleteFunc(slices.Clone(newT.Worktrees), func(p string) bool {
			return slices.Contains(paths, p)
		})
		if err := f.Write(&newT, []string{task.KeyWorktrees}); err != nil {
			return fmt.Errorf("update the task %s: %w", id, err)
		}
		return nil
	})
}

// closePane records that the pane is closed and closes it. Closing the pane stops this process
// when it runs in the pane, so it's recorded before that.
func (c *Controller) closePane(ctx context.Context, paneID string, pane PaneCloser, rec *recorder) error {
	if err := rec.write("Closing the herdr pane"); err != nil {
		return err
	}
	err := pane.ClosePane(ctx, paneID)
	if err == nil {
		return nil
	}
	if errors.Is(err, herdr.ErrInterrupted) {
		// The pane may have been closed, so the record is left as it is.
		return fmt.Errorf("close the pane: %w", err)
	}
	reason := strings.Join(strings.Fields(err.Error()), " ")
	return errors.Join(fmt.Errorf("close the pane: %w", err), rec.write("The herdr pane wasn't closed: "+reason))
}

// recorder appends the record of a cleanup to details.md.
type recorder struct {
	// path is details.md, or empty when nothing is recorded.
	path string
	date string
	// started is true once the heading is written.
	started bool
}

// newRecorder returns the recorder of the task. An item has only task.yaml, so nothing is
// recorded for an item without details.md.
func (c *Controller) newRecorder(in *CleanupInput, typ string) (*recorder, error) {
	path := filepath.Join(c.tasksDir, in.ID, detailsFile)
	if typ == task.TypeItem {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintln(c.stdout, "The cleanup isn't recorded: an item has no "+detailsFile)
			return &recorder{}, nil
		} else if err != nil {
			return nil, fmt.Errorf("check %s: %w", detailsFile, err)
		}
	}
	return &recorder{path: path, date: in.Now.Format(time.DateOnly)}, nil
}

// write appends the lines as list items, with the heading before the first ones.
func (r *recorder) write(lines ...string) error {
	if r.path == "" {
		return nil
	}
	text := "- " + strings.Join(lines, "\n- ") + "\n"
	if !r.started {
		b, err := os.ReadFile(r.path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("read %s: %w", detailsFile, err)
		}
		text = separator(string(b)) + "## " + r.date + " Cleanup\n\n" + text
	}
	if err := appendFile(r.path, text); err != nil {
		return fmt.Errorf("record the cleanup in %s: %w", detailsFile, err)
	}
	r.started = true
	return nil
}

// separator returns what to put between the content of a document and a new section.
func separator(content string) string {
	switch {
	case content == "", strings.HasSuffix(content, "\n\n"):
		return ""
	case strings.HasSuffix(content, "\n"):
		return "\n"
	}
	return "\n\n"
}

func appendFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:mnd
	if err != nil {
		return err //nolint:wrapcheck
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}
