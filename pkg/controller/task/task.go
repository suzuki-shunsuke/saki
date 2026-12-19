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

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// Controller creates and updates task.yaml in the tasks directory.
type Controller struct {
	tasksDir string
	stdout   io.Writer
	stderr   io.Writer
}

// New creates a Controller. tasksDir is the directory holding the task directories.
func New(tasksDir string, stdout, stderr io.Writer) *Controller {
	return &Controller{tasksDir: tasksDir, stdout: stdout, stderr: stderr}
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

// errKey returns the error for a key the command doesn't write.
func errKey(key, command string) error {
	switch {
	case key == task.KeyAssignees:
		return errors.New("assignees is set by create and edited by humans afterwards, so it can't be changed with this command")
	case key == task.KeyClaudeSessions:
		return errors.New("use add-session to add a session to claude_sessions")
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
	Project      string
	ParentTask   string
	DerivedFrom  string
	Tags         []string
	SubTasks     []string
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
	if err := task.Create(dir, t); err != nil {
		return fmt.Errorf("create the task %s: %w", in.ID, err)
	}
	fmt.Fprintf(c.stdout, "created %s\n", filepath.Join(dir, task.FileName))
	return nil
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
		Name:        in.ID,
		Description: in.Description,
		Type:        in.Type,
		Status:      status,
		Project:     in.Project,
		ParentTask:  in.ParentTask,
		DerivedFrom: in.DerivedFrom,
	}
	for _, key := range []string{task.KeyDescription, task.KeyProject, task.KeyParentTask, task.KeyDerivedFrom} {
		p, _ := task.ScalarField(t, key)
		if err := checkValue(key, *p); err != nil {
			return nil, err
		}
	}
	lists := []struct {
		key    string
		values []string
	}{
		{task.KeyTags, in.Tags},
		{task.KeySubTasks, in.SubTasks},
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

// Set sets the scalar key of a task.
func (c *Controller) Set(in *SetInput) error {
	if in.HasStatus && in.Key != task.KeyType {
		return errors.New("--status can only be given when setting type")
	}
	if _, ok := task.ScalarField(&task.Task{}, in.Key); !ok {
		return errKey(in.Key, "set")
	}
	if err := checkValue(in.Key, in.Value); err != nil {
		return err
	}
	f, err := c.load(in.ID)
	if err != nil {
		return err
	}
	values, err := setValues(in, f.Task)
	if err != nil {
		return err
	}
	return c.writeValues(f, in.ID, values)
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
	case task.KeyDescription:
		if in.Value == "" {
			return nil, errors.New("description can't be empty")
		}
	case task.KeyStatus:
		if err := checkStatus(t.Type, in.Value); err != nil {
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

// AddSession adds the Claude Code session sessionID to the end of claude_sessions of a task.
// When the session is already there, only its description is set, if description isn't
// empty.
func (c *Controller) AddSession(id, sessionID, description string) error {
	if sessionID == "" {
		return errors.New("the session id is empty: give it with --id, or run it in Claude Code, which sets CLAUDE_CODE_SESSION_ID")
	}
	if err := checkValue("the session id", sessionID); err != nil {
		return err
	}
	if err := checkValue("the description", description); err != nil {
		return err
	}
	f, err := c.load(id)
	if err != nil {
		return err
	}
	newT := *f.Task
	sessions, added := addSession(newT.ClaudeSessions, sessionID, description)
	if sessions == nil {
		fmt.Fprintf(c.stdout, "claude_sessions of %s already has the session %s\n", id, sessionID)
		return nil
	}
	newT.ClaudeSessions = sessions
	if err := f.Write(&newT, []string{task.KeyClaudeSessions}); err != nil {
		return fmt.Errorf("update the task %s: %w", id, err)
	}
	if added {
		fmt.Fprintf(c.stdout, "added the session %s to claude_sessions of %s\n", sessionID, id)
	} else {
		fmt.Fprintf(c.stdout, "set the description of the session %s in claude_sessions of %s\n", sessionID, id)
	}
	return nil
}

// addSession returns a copy of sessions with the session sessionID added, or its
// description set, and true if it was added. It returns nil when nothing changes.
func addSession(sessions []*task.ClaudeSession, sessionID, description string) ([]*task.ClaudeSession, bool) {
	out := make([]*task.ClaudeSession, 0, len(sessions)+1)
	var found *task.ClaudeSession
	for _, s := range sessions {
		if s == nil {
			continue
		}
		sc := *s
		if sc.ID == sessionID && found == nil {
			found = &sc
		}
		out = append(out, &sc)
	}
	switch {
	case found == nil:
		return append(out, &task.ClaudeSession{ID: sessionID, Description: description}), true
	case description != "" && found.Description != description:
		found.Description = description
		return out, false
	default:
		return nil, false
	}
}

// taskDir checks the task id and the tasks directory, and returns the task's directory.
func (c *Controller) taskDir(id string) (string, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return "", fmt.Errorf("invalid task id %q: give the name of the task's directory, without tasks/", id)
	}
	if err := checkValue("the task id", id); err != nil {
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

func (c *Controller) updateList(id, key string, values []string, add bool) error {
	command := "remove"
	if add {
		command = "add"
	}
	if _, ok := task.ListField(&task.Task{}, key); !ok || key == task.KeyAssignees {
		return errKey(key, command)
	}
	values, err := listValues(key, values)
	if err != nil {
		return err
	}
	f, err := c.load(id)
	if err != nil {
		return err
	}
	newT := *f.Task
	p, _ := task.ListField(&newT, key)
	list, done, skipped := updatedList(*p, values, add)
	if len(done) > 0 {
		*p = list
		if err := f.Write(&newT, []string{key}); err != nil {
			return fmt.Errorf("update the task %s: %w", id, err)
		}
	}
	c.reportList(id, key, done, skipped, add)
	return nil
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

// writeValues sets the values to the task id read in f, and writes it if any changes.
func (c *Controller) writeValues(f *task.File, id string, values []keyValue) error {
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
		return nil
	}
	if err := f.Write(&newT, changed); err != nil {
		return fmt.Errorf("update the task %s: %w", id, err)
	}
	for _, key := range changed {
		p, _ := task.ScalarField(&newT, key)
		fmt.Fprintf(c.stdout, "set %s of %s to %s\n", key, id, strconv.Quote(*p))
	}
	return nil
}
