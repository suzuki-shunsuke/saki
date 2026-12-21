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
// after: the projects of the task and of the tasks it's a sub task of, before and after, the
// task itself if it's a project, and the projects above them. before is nil for a new task.
func projectsToUpdate(p *task.Projects, id string, before, after *task.Task, warn func(string)) []string {
	var starts []string
	var parents []string
	for _, t := range []*task.Task{before, after} {
		if t == nil {
			continue
		}
		starts = append(starts, t.Project)
		parents = append(parents, t.ParentTask)
	}
	parents = append(parents, p.SubTaskOf(id)...)
	starts = append(starts, projectsOfParents(p, parents)...)
	if after.Type == task.TypeProject {
		starts = append(starts, id)
	}
	return withAncestors(p, starts, warn)
}

// projectsOfParents follows parent_task and sub_tasks up from the tasks ids, and returns the
// projects of the first tasks with project.
func projectsOfParents(p *task.Projects, ids []string) []string {
	var projects []string
	visited := map[string]bool{}
	queue := slices.Clone(ids)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if id == "" || visited[id] {
			continue
		}
		visited[id] = true
		t := p.Task(id)
		if t == nil {
			continue
		}
		if t.Project != "" {
			projects = append(projects, t.Project)
			continue
		}
		queue = append(queue, t.ParentTask)
		queue = append(queue, p.SubTaskOf(id)...)
	}
	return projects
}

// withAncestors returns the projects ids and the projects above them, the deepest first.
// An id which isn't found or isn't a project is left out with a warning, and isn't followed
// up.
func withAncestors(p *task.Projects, ids []string, warn func(string)) []string {
	set := map[string]bool{}
	for _, id := range ids {
		chain := map[string]bool{}
		for cur := id; cur != "" && !set[cur]; {
			t := p.Task(cur)
			if t == nil {
				warn(fmt.Sprintf("the project %s isn't found", cur))
				break
			}
			if t.Type != task.TypeProject {
				warn(fmt.Sprintf("%s is given as a project but its type is %s", cur, strconv.Quote(t.Type)))
				break
			}
			set[cur] = true
			chain[cur] = true
			if chain[t.Project] {
				warn("the projects are in a cycle at " + t.Project)
				break
			}
			cur = t.Project
		}
	}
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
		if a < b {
			return -1
		}
		return 1
	})
	return projects
}

// depth returns the number of the projects above the project id.
func depth(p *task.Projects, id string) int {
	visited := map[string]bool{id: true}
	n := 0
	for t := p.Task(id); t != nil && t.Project != "" && !visited[t.Project]; t = p.Task(t.Project) {
		visited[t.Project] = true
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
		for _, pid := range withAncestors(p, []string{id}, c.warn) {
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
