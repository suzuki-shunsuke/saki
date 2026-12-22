package task

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// lockTimeout is how long a command waits for the lock of the tasks directory.
const lockTimeout = 30 * time.Second

// lock takes the lock of the tasks directory, so that the commands writing task.yaml and the
// generation of the projects run one at a time. The lock file is in the user's cache
// directory, named after the real path of the tasks directory, so that it doesn't appear in
// the tasks directory shared with git. It returns the function to release the lock.
func (c *Controller) lock(ctx context.Context) (func(), error) {
	path, err := c.lockPath()
	if err != nil {
		return nil, fmt.Errorf("decide the lock file of the tasks directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:mnd
		return nil, fmt.Errorf("create the directory of the lock file: %w", err)
	}
	fl := flock.New(path)
	ctx, cancel := context.WithTimeout(ctx, lockTimeout)
	defer cancel()
	locked, err := fl.TryLockContext(ctx, 100*time.Millisecond) //nolint:mnd
	if err != nil {
		return nil, fmt.Errorf("lock the tasks directory with %s: %w", path, err)
	}
	if !locked {
		return nil, fmt.Errorf("the tasks directory is locked by another command for %s: %s", lockTimeout, path)
	}
	return func() { _ = fl.Unlock() }, nil
}

func (c *Controller) lockPath() (string, error) {
	abs, err := filepath.Abs(c.tasksDir)
	if err != nil {
		return "", fmt.Errorf("get the absolute path of the tasks directory: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve the path of the tasks directory: %w", err)
	}
	cacheDir := c.cacheDir
	if cacheDir == "" {
		cacheDir, err = os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("get the user's cache directory: %w", err)
		}
	}
	sum := sha256.Sum256([]byte(resolved))
	return filepath.Join(cacheDir, "saki", "locks", hex.EncodeToString(sum[:])+".lock"), nil
}

// withLock runs fn holding the lock of the tasks directory. The tasks directory is checked
// first, so that a missing tasks directory is told as such rather than as a lock failure.
func (c *Controller) withLock(ctx context.Context, fn func() error) error {
	if _, err := c.taskDir("x"); err != nil {
		return err
	}
	unlock, err := c.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

func (c *Controller) warn(msg string) {
	fmt.Fprintf(c.stderr, "WARNING: %s\n", msg)
}

// projectsToUpdate returns the projects to generate after the task changed from before to
// after: the projects found by following parent up from the task's parent before and after,
// and from the task itself if it's a project, the deepest first. before is nil for a new task.
// A parent which isn't found is a warning only on the way up from after: a write that moves
// a task away from a missing parent isn't warned about.
func projectsToUpdate(p *task.Projects, id string, before, after *task.Task, warn func(string)) []string {
	set := map[string]bool{}
	if before != nil {
		addProjectsAbove(p, id, before.Parent, set, nil)
	}
	addProjectsAbove(p, id, after.Parent, set, warn)
	if after.Type == task.TypeProject {
		set[id] = true
	}
	return sortByDepth(p, set)
}

// projectsFrom returns the project id and the projects above it, the deepest first.
func projectsFrom(p *task.Projects, id string, warn func(string)) []string {
	set := map[string]bool{id: true}
	t := p.Task(id)
	if t != nil {
		addProjectsAbove(p, id, t.Parent, set, warn)
	}
	return sortByDepth(p, set)
}

// addProjectsAbove follows parent up from parent, the parent of the task child, and adds the
// projects on the way to set. A parent which isn't found and a cycle stop the walk, with a
// warning when warn isn't nil.
func addProjectsAbove(p *task.Projects, child, parent string, set map[string]bool, warn func(string)) {
	visited := map[string]bool{child: true}
	for cur := parent; cur != ""; {
		if visited[cur] {
			if warn != nil {
				warn("the tasks are in a cycle of parents at " + cur)
			}
			return
		}
		visited[cur] = true
		t := p.Task(cur)
		if t == nil {
			if warn != nil {
				warn(fmt.Sprintf("the parent %s of %s isn't found", cur, child))
			}
			return
		}
		if t.Type == task.TypeProject {
			set[cur] = true
		}
		child, cur = cur, t.Parent
	}
}

// sortByDepth returns the ids in set, the deepest first: the ones with more tasks above them
// by parent, counting the tasks which aren't projects, come first, so that a project is
// generated after the projects below it. Ties are ordered by the ids.
func sortByDepth(p *task.Projects, set map[string]bool) []string {
	projects := make([]string, 0, len(set))
	depths := make(map[string]int, len(set))
	for id := range set {
		projects = append(projects, id)
		depths[id] = depth(p, id)
	}
	slices.SortFunc(projects, func(a, b string) int {
		if depths[a] != depths[b] {
			return depths[b] - depths[a]
		}
		return strings.Compare(a, b)
	})
	return projects
}

// depth returns the number of the tasks above the task id by parent.
func depth(p *task.Projects, id string) int {
	visited := map[string]bool{id: true}
	n := 0
	for t := p.Task(id); t != nil && t.Parent != "" && !visited[t.Parent]; t = p.Task(t.Parent) {
		visited[t.Parent] = true
		n++
	}
	return n
}

// afterWrite generates the projects affected by the change of a task from before to after.
// A failure is a warning, because task.yaml was written.
func (c *Controller) afterWrite(id string, before, after *task.Task) {
	p, err := task.ReadProjects(c.tasksDir)
	if err != nil {
		c.warn(fmt.Sprintf("the projects aren't updated: %v", err))
		return
	}
	for _, pid := range projectsToUpdate(p, id, before, after, c.warn) {
		if err := c.updateProject(p, pid, false); err != nil {
			c.warn(err.Error())
		}
	}
	for _, w := range p.Warnings {
		c.warn(w)
	}
}

func (c *Controller) reportProject(res *task.ProjectUpdate) {
	if res == nil {
		return
	}
	if res.UnknownLang != "" {
		c.warn(fmt.Sprintf("lang %s of the Checklist of %s isn't supported, so en is used", strconv.Quote(res.UnknownLang), res.ID))
	}
	if res.ChecklistUpdated {
		fmt.Fprintf(c.stdout, "updated the checklist of %s\n", res.ID)
	}
	if res.NewStatus != "" {
		fmt.Fprintf(c.stdout, "set status of %s to %s\n", res.ID, strconv.Quote(res.NewStatus))
	}
}

// UpdateProject generates the Checklist and the status of the project id and of the projects
// above it. A problem of the document of the project id is an error, returned after the
// status and the projects above are generated. Problems of the projects above are warnings.
func (c *Controller) UpdateProject(id string) error {
	if _, err := c.taskDir(id); err != nil {
		return err
	}
	return c.withLock(context.Background(), func() error {
		p, err := task.ReadProjects(c.tasksDir)
		if err != nil {
			return fmt.Errorf("read the tasks: %w", err)
		}
		t := p.Task(id)
		if t == nil {
			return fmt.Errorf("the task %s isn't found", id)
		}
		if t.Type != task.TypeProject {
			return fmt.Errorf("%s isn't a project: its type is %s", id, strconv.Quote(t.Type))
		}
		var errs []error
		for _, pid := range projectsFrom(p, id, c.warn) {
			if err := c.updateProject(p, pid, pid == id); err != nil {
				errs = append(errs, err)
			}
		}
		for _, w := range p.Warnings {
			c.warn(w)
		}
		return errors.Join(errs...)
	})
}

// updateProject generates the project id. A problem of its document is an error when strict,
// and a warning otherwise.
func (c *Controller) updateProject(p *task.Projects, id string, strict bool) error {
	res, err := p.Update(id)
	c.reportProject(res)
	if err != nil {
		return fmt.Errorf("update the project %s: %w", id, err)
	}
	switch {
	case strict && res.DocMissing:
		return fmt.Errorf("the document of the project %s isn't found", id)
	case strict && res.DocErr != nil:
		return fmt.Errorf("the Checklist of %s isn't updated: %w", id, res.DocErr)
	case res.DocErr != nil:
		c.warn(fmt.Sprintf("the Checklist of %s isn't updated: %v", id, res.DocErr))
	}
	return nil
}
