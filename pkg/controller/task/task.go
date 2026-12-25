// Package task creates and updates the task.yaml of a task, so that coding agents don't
// rewrite it with sed or an editor, which can break the YAML.
package task

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// Controller creates and updates task.yaml in the tasks directory.
type Controller struct {
	tasksDir string
	stdout   io.Writer
	stderr   io.Writer
	// cacheDir is the directory of the lock file, or empty for the user's cache directory.
	cacheDir string
}

// New creates a Controller. tasksDir is the directory holding the task directories.
func New(tasksDir string, stdout, stderr io.Writer) *Controller {
	return &Controller{tasksDir: tasksDir, stdout: stdout, stderr: stderr}
}

// SetCacheDir sets the directory holding the lock file instead of the user's cache directory.
func (c *Controller) SetCacheDir(dir string) {
	c.cacheDir = dir
}

func checkValue(key, v string) error {
	if err := task.CheckValue(v); err != nil {
		return fmt.Errorf("%s %q: %w", key, v, err)
	}
	return nil
}

func checkType(typ string) error {
	if !slices.Contains(task.Types, typ) {
		return fmt.Errorf("unknown type %q: it must be one of %s", typ, strings.Join(task.Types, ", "))
	}
	return nil
}

// checkStatus checks that status is allowed for the type typ. When typ is empty or unknown,
// any status of any type is allowed.
func checkStatus(typ, status string) error {
	statuses, known := task.Statuses(typ)
	if slices.Contains(statuses, status) {
		return nil
	}
	if known {
		return fmt.Errorf("status %q isn't allowed for the type %s: it must be one of %s", status, typ, strings.Join(statuses, ", "))
	}
	return fmt.Errorf("unknown status %q: it must be one of %s", status, strings.Join(statuses, ", "))
}

// checkScalar checks the value of description, status, or due_date to set to the task t.
func checkScalar(key, value string, t *task.Task) error {
	switch key {
	case task.KeyDescription:
		if value == "" {
			return errors.New("description can't be empty")
		}
	case task.KeyStatus:
		return checkStatus(t.Type, value)
	case task.KeyDueDate:
		return CheckDueDate(value)
	}
	return nil
}

// CheckDueDate checks that a due date is empty or a date as YYYY-MM-DD.
func CheckDueDate(v string) error {
	if v == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, v); err != nil {
		return fmt.Errorf("due_date %q must be a date as YYYY-MM-DD, or empty", v)
	}
	return nil
}

// errKey returns the error for a key the command doesn't write.
func errKey(key, command string) error {
	switch {
	case key == task.KeyAssignees:
		return errors.New("assignees is set by create and edited by humans afterwards, so it can't be changed with this command")
	case key == task.KeySession || key == task.KeyParentSession:
		return fmt.Errorf("use set-session to set %s", key)
	case slices.Contains(task.Keys, key):
		if _, ok := task.ScalarField(&task.Task{}, key); ok {
			return fmt.Errorf("%s isn't a list: use set", key)
		}
		return fmt.Errorf("%s is a list: use add or remove", key)
	default:
		return fmt.Errorf("unknown key %q for %s", key, command)
	}
}

// CreateInput is the values of a new task.
type CreateInput struct {
	ID          string
	Description string
	Type        string
	// Status is the status, or empty for the default of the type.
	Status       string
	StatusDetail string
	DueDate      string
	// Parent is the task id of the parent: a project to be a row of its Checklist, or a task to
	// be its sub task.
	Parent       string
	DerivedFrom  string
	Tags         []string
	DerivedTasks []string
	Repositories []string
	Issues       []string
	PullRequests []string
	// Assignees are the assignees. When empty, assignee is called.
	Assignees []string
}

// Create creates the task.yaml of a new task. When in.Assignees is empty, the assignee is
// decided with assignee; when that fails, assignees is left empty with a warning.
func (c *Controller) Create(ctx context.Context, in *CreateInput, assignee func(ctx context.Context) (string, error)) error {
	dir, err := c.taskDir(in.ID)
	if err != nil {
		return err
	}
	t, err := newTask(in)
	if err != nil {
		return err
	}
	if len(t.Assignees) == 0 {
		login, err := assignee(ctx)
		if err != nil {
			fmt.Fprintf(c.stderr, "WARNING: assignees is left empty because the assignee couldn't be decided: %v\n", err)
		} else {
			t.Assignees = []string{login}
		}
	}
	return c.withLock(ctx, func() error {
		if err := task.Create(dir, t); err != nil {
			return fmt.Errorf("create the task %s: %w", in.ID, err)
		}
		fmt.Fprintf(c.stdout, "created %s\n", filepath.Join(dir, task.FileName))
		if t.Type != task.TypeProject {
			// A project has no draft, so a project created to be started later in another
			// session can't be told from one this session goes on to work on.
			c.reportGuide(in.ID, task.GuideFile{}, task.Guide(t.Type, t.Status))
		}
		c.afterWrite(in.ID, nil, t)
		return nil
	})
}

func newTask(in *CreateInput) (*task.Task, error) {
	if in.Description == "" {
		return nil, errors.New("description is empty: give it with --description")
	}
	if err := checkType(in.Type); err != nil {
		return nil, err
	}
	status := in.Status
	if status == "" {
		status = task.DefaultStatus(in.Type)
	}
	if err := checkStatus(in.Type, status); err != nil {
		return nil, err
	}
	t := &task.Task{
		Name:         in.ID,
		Description:  in.Description,
		Type:         in.Type,
		Status:       status,
		StatusDetail: in.StatusDetail,
		DueDate:      in.DueDate,
		Parent:       in.Parent,
		DerivedFrom:  in.DerivedFrom,
	}
	if err := checkNewScalars(in.ID, t); err != nil {
		return nil, err
	}
	lists := []struct {
		key    string
		values []string
	}{
		{task.KeyTags, in.Tags},
		{task.KeyDerivedTasks, in.DerivedTasks},
		{task.KeyRepositories, in.Repositories},
		{task.KeyIssues, in.Issues},
		{task.KeyPullRequests, in.PullRequests},
		{task.KeyAssignees, in.Assignees},
	}
	for _, l := range lists {
		values, err := listValues(l.key, l.values)
		if err != nil {
			return nil, err
		}
		p, _ := task.ListField(t, l.key)
		*p = values
	}
	return t, nil
}

// checkNewScalars checks the scalar values of the new task t with the id id.
func checkNewScalars(id string, t *task.Task) error {
	for _, key := range []string{task.KeyDescription, task.KeyStatusDetail, task.KeyDueDate, task.KeyParent, task.KeyDerivedFrom} {
		p, _ := task.ScalarField(t, key)
		if err := checkValue(key, *p); err != nil {
			return err
		}
	}
	if err := CheckDueDate(t.DueDate); err != nil {
		return err
	}
	return checkParent(id, t.Parent)
}

// listValues checks the values to put in the list key, and returns them without duplicates.
func listValues(key string, values []string) ([]string, error) {
	var out []string
	for _, v := range values {
		if v == "" {
			return nil, fmt.Errorf("an empty value can't be put in %s", key)
		}
		if err := checkValue(key, v); err != nil {
			return nil, err
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, nil
}

// SetInput is the input of Set.
type SetInput struct {
	ID    string
	Key   string
	Value string
	// Status is given with the type key, to change the status together.
	Status    string
	HasStatus bool
}

// ErrConflict is returned by SetIfUnchanged when the value isn't the one expected.
var ErrConflict = errors.New("the value was changed")

// Set sets the scalar key of a task.
func (c *Controller) Set(in *SetInput) error {
	return c.set(context.Background(), in, nil)
}

// SetIfUnchanged sets the scalar key of a task as Set does, only if its current value is
// current. Otherwise it writes nothing and returns ErrConflict. The value is compared holding
// the lock, so that a change by another command between them isn't overwritten. ctx limits
// waiting for the lock.
func (c *Controller) SetIfUnchanged(ctx context.Context, in *SetInput, current string) error {
	return c.set(ctx, in, func(t *task.Task) error {
		p, ok := task.ScalarField(t, in.Key)
		if !ok {
			return errKey(in.Key, "set")
		}
		if *p != current {
			return fmt.Errorf("%w: %s of %s is %s, not %s", ErrConflict, in.Key, in.ID, strconv.Quote(*p), strconv.Quote(current))
		}
		return nil
	})
}

// checkSetInput checks the input of Set before the task is read.
func checkSetInput(in *SetInput) error {
	if in.HasStatus && in.Key != task.KeyType {
		return errors.New("--status can only be given when setting type")
	}
	if _, ok := task.ScalarField(&task.Task{}, in.Key); !ok || isSessionKey(in.Key) {
		return errKey(in.Key, "set")
	}
	return checkValue(in.Key, in.Value)
}

type keyValue struct {
	key   string
	value string
}

// setValues checks the input of Set against the task t, and returns the keys to set with
// their values.
func setValues(in *SetInput, t *task.Task) ([]keyValue, error) {
	values := []keyValue{{key: in.Key, value: in.Value}}
	switch in.Key {
	case task.KeyName:
		if in.Value != in.ID {
			return nil, fmt.Errorf("name must be the task id %s. To rename a task, rename its directory first, and then set name with the new id", in.ID)
		}
	case task.KeyDescription, task.KeyStatus, task.KeyDueDate:
		if err := checkScalar(in.Key, in.Value, t); err != nil {
			return nil, err
		}
	case task.KeyParent:
		if err := checkParent(in.ID, in.Value); err != nil {
			return nil, err
		}
	case task.KeyType:
		status, err := typeStatus(in, t)
		if err != nil {
			return nil, err
		}
		if in.HasStatus {
			values = append(values, keyValue{key: task.KeyStatus, value: status})
		}
	}
	return values, nil
}

// checkParent checks the parent of the task id: a task can't be its own parent.
func checkParent(id, parent string) error {
	if parent == id {
		return fmt.Errorf("the parent of %s can't be %s itself", id, id)
	}
	return nil
}

// typeStatus checks the new type of in, and returns the status the task has with it: the
// status given with --status, or the current one.
func typeStatus(in *SetInput, t *task.Task) (string, error) {
	if err := checkType(in.Value); err != nil {
		return "", err
	}
	if !in.HasStatus {
		if _, known := task.Statuses(t.Type); !known {
			// A task.yaml with an empty or unknown type is being fixed: its status isn't
			// checked, so that the type can be set first.
			return t.Status, nil
		}
		if err := checkStatus(in.Value, t.Status); err != nil {
			return "", fmt.Errorf("the current %w. Change both with --status", err)
		}
		return t.Status, nil
	}
	if err := checkValue(task.KeyStatus, in.Status); err != nil {
		return "", err
	}
	if err := checkStatus(in.Value, in.Status); err != nil {
		return "", err
	}
	return in.Status, nil
}

// Add adds values to the end of the list key of a task. Values already in the list aren't
// added.
func (c *Controller) Add(id, key string, values []string) error {
	return c.updateList(id, key, values, true)
}

// Remove removes values from the list key of a task. Values not in the list are ignored.
func (c *Controller) Remove(id, key string, values []string) error {
	return c.updateList(id, key, values, false)
}

// isSessionKey reports whether key is session or parent_session, which only SetSession writes.
func isSessionKey(key string) bool {
	return key == task.KeySession || key == task.KeyParentSession
}

// ErrAddSessionRemoved is the error of the removed add-session command. It tells which
// command records a session now, telling apart the session working on the task from the
// session that only created it for another task.
var ErrAddSessionRemoved = errors.New("add-session was removed: " +
	"to record this session as the session working on the task, run 'saki task set-session <task id>'; " +
	"to record it as the session that only created the task for another task, such as from its Follow-ups, run 'saki task set-session --parent-session <task id>'")

// SetSessionInput is the values of SetSession.
type SetSessionInput struct {
	// ID is the task id.
	ID string
	// SessionID is the Claude Code session ID to set. It isn't used when Clear is true.
	SessionID string
	// ParentSession sets parent_session instead of session.
	ParentSession bool
	// Clear empties the key instead of setting SessionID.
	Clear bool
}

// SetSession sets session, or parent_session with ParentSession, of a task to the Claude Code
// session SessionID, replacing the session already there. With Clear, it empties the key.
// Nothing is written when the value doesn't change.
func (c *Controller) SetSession(in *SetSessionInput) error {
	key := task.KeySession
	if in.ParentSession {
		key = task.KeyParentSession
	}
	value, err := sessionValue(in)
	if err != nil {
		return err
	}
	return c.withLock(context.Background(), func() error {
		return c.setSession(in.ID, key, value)
	})
}

// reportGuide tells the file of the task's flow holding the steps of the task's stage, when it
// changed from old to guide.
func (c *Controller) reportGuide(id string, old, guide task.GuideFile) {
	if guide.Path == "" || guide == old {
		return
	}
	fmt.Fprintf(c.stdout, "If you work on %s in this session, its steps are now in %s of %s. Unless you have read it, run: saki skill show %s %s\n", id, guide.Path, guide.Flow, guide.Flow, guide.Path)
}

// set sets the scalar key of a task. precondition, if not nil, checks the task read holding
// the lock before anything is written.
func (c *Controller) set(ctx context.Context, in *SetInput, precondition func(t *task.Task) error) error {
	if err := checkSetInput(in); err != nil {
		return err
	}
	return c.withLock(ctx, func() error {
		f, err := c.load(in.ID)
		if err != nil {
			return err
		}
		if precondition != nil {
			if err := precondition(f.Task); err != nil {
				return err
			}
		}
		values, err := setValues(in, f.Task)
		if err != nil {
			return err
		}
		after, err := c.writeValues(f, in.ID, values)
		if err != nil || after == nil {
			return err
		}
		c.reportGuide(in.ID, task.Guide(f.Task.Type, f.Task.Status), task.Guide(after.Type, after.Status))
		c.afterWrite(in.ID, f.Task, after)
		return nil
	})
}

func (c *Controller) setSession(id, key, value string) error {
	f, err := c.load(id)
	if err != nil {
		return err
	}
	newT := *f.Task
	p, _ := task.ScalarField(&newT, key)
	old := *p
	if old == value {
		c.reportSessionUnchanged(id, key, value)
		return nil
	}
	*p = value
	if err := f.Write(&newT, []string{key}); err != nil {
		return fmt.Errorf("update the task %s: %w", id, err)
	}
	c.reportSessionSet(id, key, old, value)
	return nil
}

// sessionValue returns the value SetSession writes: empty with Clear, and otherwise the
// session ID, which must not be empty.
func sessionValue(in *SetSessionInput) (string, error) {
	if in.Clear {
		return "", nil
	}
	if in.SessionID == "" {
		return "", errors.New("the session id is empty: give it with --id, or run it in Claude Code, which sets CLAUDE_CODE_SESSION_ID")
	}
	if err := checkValue("the session id", in.SessionID); err != nil {
		return "", err
	}
	return in.SessionID, nil
}

func (c *Controller) reportSessionUnchanged(id, key, value string) {
	if value == "" {
		fmt.Fprintf(c.stdout, "%s of %s is already empty\n", key, id)
		return
	}
	fmt.Fprintf(c.stdout, "%s of %s is already %s\n", key, id, value)
}

func (c *Controller) reportSessionSet(id, key, old, value string) {
	switch {
	case value == "":
		fmt.Fprintf(c.stdout, "cleared %s of %s (it was %s)\n", key, id, old)
	case old == "":
		fmt.Fprintf(c.stdout, "set %s of %s to %s\n", key, id, value)
	default:
		fmt.Fprintf(c.stdout, "replaced %s of %s: %s -> %s\n", key, id, old, value)
	}
}

// checkID checks that id has the form of a task id.
func checkID(id string) error {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("invalid task id %q: give the name of the task's directory, without tasks/", id)
	}
	return checkValue("the task id", id)
}

// taskDir checks the task id and the tasks directory, and returns the task's directory.
func (c *Controller) taskDir(id string) (string, error) {
	if err := checkID(id); err != nil {
		return "", err
	}
	info, err := os.Stat(c.tasksDir)
	if err != nil {
		return "", fmt.Errorf("the tasks directory %s: %w. Give its absolute path with --tasks-dir when you aren't in the directory holding it", c.tasksDir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("the tasks directory %s isn't a directory", c.tasksDir)
	}
	return filepath.Join(c.tasksDir, id), nil
}

func (c *Controller) load(id string) (*task.File, error) {
	dir, err := c.taskDir(id)
	if err != nil {
		return nil, err
	}
	f, err := task.Load(dir)
	if err != nil {
		return nil, fmt.Errorf("read the task %s: %w", id, err)
	}
	return f, nil
}

// checkListInput checks the input of Add or Remove before the task is read, and returns the
// values without duplicates.
func checkListInput(key string, values []string, add bool) ([]string, error) {
	command := "remove"
	if add {
		command = "add"
	}
	if _, ok := task.ListField(&task.Task{}, key); !ok || key == task.KeyAssignees {
		return nil, errKey(key, command)
	}
	values, err := listValues(key, values)
	if err != nil {
		return nil, err
	}
	if add && key == task.KeyWorktrees {
		return worktreePaths(values)
	}
	return values, nil
}

func (c *Controller) updateList(id, key string, values []string, add bool) error {
	values, err := checkListInput(key, values, add)
	if err != nil {
		return err
	}
	return c.withLock(context.Background(), func() error {
		f, err := c.load(id)
		if err != nil {
			return err
		}
		newT := *f.Task
		p, _ := task.ListField(&newT, key)
		if !add && key == task.KeyWorktrees {
			values = recordedPaths(*p, values)
		}
		list, done, skipped := updatedList(*p, values, add)
		if len(done) > 0 {
			*p = list
			if err := f.Write(&newT, []string{key}); err != nil {
				return fmt.Errorf("update the task %s: %w", id, err)
			}
		}
		c.reportList(id, key, done, skipped, add)
		if len(done) > 0 {
			c.afterWrite(id, f.Task, &newT)
		}
		return nil
	})
}

// worktreePaths checks that the paths to add to worktrees are absolute, and returns them
// cleaned, without duplicates.
func worktreePaths(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("worktrees %q must be an absolute path", p)
		}
		if p = filepath.Clean(p); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// recordedPaths returns the paths to remove from worktrees as they're recorded in list: a path
// not in list is cleaned, as add does.
func recordedPaths(list, paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		if !slices.Contains(list, p) {
			p = filepath.Clean(p)
		}
		out[i] = p
	}
	return out
}

// updatedList returns list with values added or removed, the values added or removed, and
// the values skipped: already in the list to add, or not in it to remove.
func updatedList(list, values []string, add bool) ([]string, []string, []string) {
	list = slices.Clone(list)
	var done, skipped []string
	for _, v := range values {
		has := slices.Contains(list, v)
		switch {
		case add && !has:
			list = append(list, v)
			done = append(done, v)
		case !add && has:
			list = slices.DeleteFunc(list, func(s string) bool { return s == v })
			done = append(done, v)
		default:
			skipped = append(skipped, v)
		}
	}
	return list, done, skipped
}

func (c *Controller) reportList(id, key string, done, skipped []string, add bool) {
	switch {
	case len(done) == 0:
	case add:
		fmt.Fprintf(c.stdout, "added %s to %s of %s\n", strings.Join(done, ", "), key, id)
	default:
		fmt.Fprintf(c.stdout, "removed %s from %s of %s\n", strings.Join(done, ", "), key, id)
	}
	switch {
	case len(skipped) == 0:
	case add:
		fmt.Fprintf(c.stdout, "%s of %s already has %s\n", key, id, strings.Join(skipped, ", "))
	default:
		fmt.Fprintf(c.stdout, "%s of %s doesn't have %s\n", key, id, strings.Join(skipped, ", "))
	}
}

// writeValues sets the values to the task id read in f, and writes it if any changes. It
// returns the task written, or nil when nothing changes.
func (c *Controller) writeValues(f *task.File, id string, values []keyValue) (*task.Task, error) {
	newT := *f.Task
	var changed []string
	for _, kv := range values {
		p, _ := task.ScalarField(&newT, kv.key)
		if *p == kv.value {
			fmt.Fprintf(c.stdout, "%s of %s is already %s\n", kv.key, id, strconv.Quote(kv.value))
			continue
		}
		*p = kv.value
		changed = append(changed, kv.key)
	}
	if len(changed) == 0 {
		return nil, nil //nolint:nilnil
	}
	if err := f.Write(&newT, changed); err != nil {
		return nil, fmt.Errorf("update the task %s: %w", id, err)
	}
	for _, key := range changed {
		p, _ := task.ScalarField(&newT, key)
		fmt.Fprintf(c.stdout, "set %s of %s to %s\n", key, id, strconv.Quote(*p))
	}
	return &newT, nil
}
