package task

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// The keys of task.yaml.
const (
	KeyName          = "name"
	KeyDescription   = "description"
	KeyType          = "type"
	KeyStatus        = "status"
	KeyStatusDetail  = "status_detail"
	KeyDueDate       = "due_date"
	KeyTags          = "tags"
	KeyAssignees     = "assignees"
	KeySession       = "session"
	KeyParentSession = "parent_session"
	KeyParent        = "parent"
	KeyDerivedFrom   = "derived_from"
	KeyDerivedTasks  = "derived_tasks"
	KeyRepositories  = "repositories"
	KeyIssues        = "issues"
	KeyPullRequests  = "pull_requests"
	KeyWorktrees     = "worktrees"
)

// Keys are the keys of task.yaml, in the order a new task.yaml has them.
var Keys = []string{ //nolint:gochecknoglobals
	KeyName, KeyDescription, KeyType, KeyStatus, KeyStatusDetail, KeyDueDate, KeyTags, KeyAssignees, KeySession, KeyParentSession,
	KeyParent, KeyDerivedFrom, KeyDerivedTasks,
	KeyRepositories, KeyIssues, KeyPullRequests, KeyWorktrees,
}

// The types of tasks other than TypePRReview and TypeProject.
const (
	TypeImplementation = "implementation"
	TypeInvestigation  = "investigation"
)

// Types are the values of type.
var Types = []string{TypeImplementation, TypeInvestigation, TypePRReview, TypeProject, TypeItem} //nolint:gochecknoglobals

// taskStatuses are the values of status of implementation and investigation tasks. The
// prefix tells whose turn it is: agent- while the agent works, human- while the task waits
// for the human (an approval, a decision, a merge, or an answer to a question).
var taskStatuses = []string{ //nolint:gochecknoglobals
	StatusDraft,
	statusAgentOverview, statusHumanOverview,
	statusAgentDesign, statusHumanDesign,
	statusAgentImpl, statusHumanImpl, statusHumanPR,
	statusHumanClose,
	statusBlocked, statusPending, statusCancel, statusDone,
}

// StatusDraft is the status of an implementation or investigation task, or a review of
// pr-review, not started in a session yet.
const StatusDraft = "draft"

// The values of status of implementation and investigation tasks, telling the stage and whose
// turn it is.
const (
	statusAgentOverview = "agent-overview"
	statusHumanOverview = "human-overview"
	statusAgentDesign   = "agent-design"
	statusHumanDesign   = "human-design"
	statusHumanImpl     = "human-impl"
	statusHumanPR       = "human-pr"
	statusHumanClose    = "human-close"
)

// statusAgentImpl is the status of an implementation or investigation task while the agent
// implements or investigates, and of a parent task while its sub tasks progress.
const statusAgentImpl = "agent-impl"

// statusBlocked is the status of an implementation or investigation task stopped because a
// blocker was found. Projects and items have the status with the same name.
const statusBlocked = "blocked"

// The values of status shared by tasks and reviews of pr-review. statusDoing and
// statusInReview are only of reviews.
const (
	statusDoing    = "doing"
	statusInReview = "in-review"
	statusPending  = "pending"
	statusCancel   = "cancel"
	statusDone     = "done"
)

// reviewStatuses are the values of status of reviews of pr-review. A draft is a review saki
// serve created for a request, which nobody has started.
var reviewStatuses = []string{StatusDraft, statusDoing, statusInReview, statusPending, statusCancel, statusDone} //nolint:gochecknoglobals

// projectStatuses are the values of status of projects and items.
var projectStatuses = []string{ //nolint:gochecknoglobals
	ProjectNotStarted, ProjectInProgress, ProjectBlocked, ProjectWaiting, ProjectCompleted, ProjectCancelled,
}

// The values of status of projects and items. They're also the statuses of the rows of a
// project's Checklist.
const (
	ProjectNotStarted = "not-started"
	ProjectInProgress = "in-progress"
	ProjectBlocked    = statusBlocked
	ProjectWaiting    = "waiting"
	ProjectCompleted  = "completed"
	ProjectCancelled  = "cancelled"
)

// Statuses returns the values of status allowed for the type typ, and false when typ isn't
// one of Types. Then every value of every type is returned.
func Statuses(typ string) ([]string, bool) {
	switch typ {
	case TypeImplementation, TypeInvestigation:
		return taskStatuses, true
	case TypePRReview:
		return reviewStatuses, true
	case TypeProject, TypeItem:
		return projectStatuses, true
	default:
		all := slices.Concat(taskStatuses, reviewStatuses, projectStatuses)
		slices.Sort(all)
		return slices.Compact(all), false
	}
}

// Finished reports whether status means that a task of the type typ is finished: completed or
// cancelled for a project and an item, and done or cancel for the others.
func Finished(typ, status string) bool {
	switch typ {
	case TypeProject, TypeItem:
		return status == ProjectCompleted || status == ProjectCancelled
	}
	return status == statusDone || status == statusCancel
}

// DefaultStatus returns the status of a new task of the type typ.
func DefaultStatus(typ string) string {
	switch typ {
	case TypePRReview:
		return statusDoing
	case TypeProject, TypeItem:
		return ProjectNotStarted
	default:
		return StatusDraft
	}
}

// ErrControlCharacter is returned for a value holding a control character, such as a tab
// or a line break.
var ErrControlCharacter = errors.New("the value has a control character, such as a tab or a line break")

// CheckValue returns ErrControlCharacter when v holds a control character. Such a value
// isn't written: a tab, for example, could come back changed when task.yaml is read.
func CheckValue(v string) error {
	if strings.ContainsFunc(v, isControl) {
		return ErrControlCharacter
	}
	return nil
}

func isControl(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// File is a task.yaml read to be updated.
type File struct {
	// Task is the content of the file.
	Task *Task
	path string
	src  []byte
	mode fs.FileMode
}

// Load reads the task.yaml of the task directory dir to update it.
func Load(dir string) (*File, error) {
	path := filepath.Join(dir, FileName)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat task.yaml: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errNotFile
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read task.yaml: %w", err)
	}
	t, err := parse(src)
	if err != nil {
		return nil, err
	}
	return &File{Task: t, path: path, src: src, mode: info.Mode().Perm()}, nil
}

func parse(src []byte) (*Task, error) {
	t := &Task{}
	if err := yaml.Unmarshal(src, t); err != nil {
		return nil, fmt.Errorf("parse task.yaml: %w", err)
	}
	return t, nil
}

// Write writes t to the file, rewriting only the lines of keys. The other lines, including
// comments, are kept byte for byte. A key missing from the file is added to its end.
// Before writing, it reads the new content back and checks that keys have the values of t
// and the other keys keep their values, and fails without writing otherwise.
func (f *File) Write(t *Task, keys []string) error {
	src, err := rewrite(f.src, t, keys)
	if err != nil {
		return err
	}
	want := clone(f.Task)
	for _, key := range keys {
		copyKey(want, t, key)
	}
	if err := verify(src, want); err != nil {
		return err
	}
	return writeFile(f.path, src, f.mode)
}

// Create writes the task.yaml of a new task in the task directory dir, which is created if
// missing. Its parent directory must exist. It fails when task.yaml exists.
func Create(dir string, t *Task) error {
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) { //nolint:mnd
		return fmt.Errorf("create the task directory: %w", err)
	}
	path := filepath.Join(dir, FileName)
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s: %w", path, fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("stat task.yaml: %w", err)
	}
	var b strings.Builder
	for _, key := range Keys {
		b.WriteString(render(t, key, ""))
	}
	src := []byte(b.String())
	if err := verify(src, t); err != nil {
		return err
	}
	return writeFile(path, src, 0o644) //nolint:mnd
}

// verify checks that src is read as want.
func verify(src []byte, want *Task) error {
	got, err := parse(src)
	if err != nil {
		return fmt.Errorf("the updated task.yaml can't be read, so it isn't written: %w", err)
	}
	if !reflect.DeepEqual(normalize(got), normalize(want)) {
		return errors.New("the updated task.yaml isn't read as expected, so it isn't written")
	}
	return nil
}

// normalize returns a copy of t without the fields not read from task.yaml, and with empty
// lists as nil, so that a missing key, a null, and [] are the same.
func normalize(t *Task) *Task {
	c := clone(t)
	c.Dir = ""
	c.UpdatedAt = time.Time{}
	for _, p := range []*[]string{
		&c.Tags, &c.Assignees, &c.DerivedTasks, &c.Repositories, &c.Issues, &c.PullRequests, &c.Worktrees,
	} {
		if len(*p) == 0 {
			*p = nil
		}
	}
	return c
}

// clone returns a deep copy of t.
func clone(t *Task) *Task {
	c := *t
	c.Tags = slices.Clone(t.Tags)
	c.Assignees = slices.Clone(t.Assignees)
	c.DerivedTasks = slices.Clone(t.DerivedTasks)
	c.Repositories = slices.Clone(t.Repositories)
	c.Issues = slices.Clone(t.Issues)
	c.PullRequests = slices.Clone(t.PullRequests)
	c.Worktrees = slices.Clone(t.Worktrees)
	return &c
}

// copyKey copies the value of key from src to dst.
func copyKey(dst, src *Task, key string) {
	if p, ok := scalarField(dst, key); ok {
		q, _ := scalarField(src, key)
		*p = *q
		return
	}
	if p, ok := listField(dst, key); ok {
		q, _ := listField(src, key)
		*p = slices.Clone(*q)
	}
}

// ScalarField returns the field of the scalar key, and false when key isn't a scalar key.
func ScalarField(t *Task, key string) (*string, bool) {
	return scalarField(t, key)
}

func scalarField(t *Task, key string) (*string, bool) {
	f, ok := scalarFields[key]
	if !ok {
		return nil, false
	}
	return f(t), true
}

// scalarFields are the fields of the scalar keys.
var scalarFields = map[string]func(t *Task) *string{ //nolint:gochecknoglobals
	KeyName:          func(t *Task) *string { return &t.Name },
	KeyDescription:   func(t *Task) *string { return &t.Description },
	KeyType:          func(t *Task) *string { return &t.Type },
	KeyStatus:        func(t *Task) *string { return &t.Status },
	KeyStatusDetail:  func(t *Task) *string { return &t.StatusDetail },
	KeyDueDate:       func(t *Task) *string { return &t.DueDate },
	KeyParent:        func(t *Task) *string { return &t.Parent },
	KeyDerivedFrom:   func(t *Task) *string { return &t.DerivedFrom },
	KeySession:       func(t *Task) *string { return &t.Session },
	KeyParentSession: func(t *Task) *string { return &t.ParentSession },
}

// ListField returns the field of the key holding a list of strings, and false when key
// isn't such a key.
func ListField(t *Task, key string) (*[]string, bool) {
	return listField(t, key)
}

func listField(t *Task, key string) (*[]string, bool) {
	switch key {
	case KeyTags:
		return &t.Tags, true
	case KeyAssignees:
		return &t.Assignees, true
	case KeyDerivedTasks:
		return &t.DerivedTasks, true
	case KeyRepositories:
		return &t.Repositories, true
	case KeyIssues:
		return &t.Issues, true
	case KeyPullRequests:
		return &t.PullRequests, true
	case KeyWorktrees:
		return &t.Worktrees, true
	default:
		return nil, false
	}
}

// writeFile replaces the file at path with src through a temporary file in the same
// directory, so that a failure doesn't leave a partly written file. The temporary file's
// name starts with ".", so that saki serve doesn't count it as an update of the task.
func writeFile(path string, src []byte, mode fs.FileMode) (gErr error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("create a temporary file: %w", err)
	}
	tmp := f.Name()
	defer func() {
		if gErr != nil {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(src); err != nil {
		_ = f.Close()
		return fmt.Errorf("write a temporary file: %w", err)
	}
	// Flushed before the rename, so that a power failure doesn't leave an empty task.yaml.
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("flush a temporary file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close a temporary file: %w", err)
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return fmt.Errorf("change the mode of a temporary file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace %s: %w", filepath.Base(path), err)
	}
	return nil
}

// entry is the lines a top level key of task.yaml takes.
type entry struct {
	// start and end are the first and the last line, counted from 1.
	start, end int
	// comment is the comment at the end of the key's line, such as "# draft, agent-overview", or
	// empty.
	comment string
}

// rewrite returns src with the lines of keys replaced with the values of t.
func rewrite(src []byte, t *Task, keys []string) ([]byte, error) {
	entries, err := scan(src)
	if err != nil {
		return nil, err
	}
	lines := strings.SplitAfter(string(src), "\n")
	// Replace the entries from the bottom, so that the line numbers of the others hold.
	type replacement struct {
		e    *entry
		text string
	}
	var reps []replacement
	var appended strings.Builder
	for _, key := range keys {
		e, ok := entries[key]
		if !ok {
			appended.WriteString(render(t, key, ""))
			continue
		}
		reps = append(reps, replacement{e: e, text: render(t, key, e.comment)})
	}
	slices.SortFunc(reps, func(a, b replacement) int { return b.e.start - a.e.start })
	for _, r := range reps {
		end := min(r.e.end, len(lines))
		text := r.text
		if !strings.HasSuffix(lines[end-1], "\n") {
			text = strings.TrimSuffix(text, "\n")
		}
		lines = slices.Replace(lines, r.e.start-1, end, text)
	}
	out := strings.Join(lines, "")
	if appended.Len() > 0 {
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += appended.String()
	}
	return []byte(out), nil
}

// scan returns the lines each top level key of src takes. A key's lines run from the key to
// the last token of its value that isn't a comment, so that the comments before the next key
// stay with the next key.
func scan(src []byte) (map[string]*entry, error) {
	keyOffsets, err := topLevelKeys(src)
	if err != nil {
		return nil, err
	}
	entries := map[string]*entry{}
	var cur *entry
	for _, tk := range lexer.Tokenize(string(src)) {
		if name, ok := keyOffsets[tk.Position.Offset]; ok && isKeyToken(tk) {
			if _, dup := entries[name]; dup {
				return nil, fmt.Errorf("task.yaml has the key %s twice", name)
			}
			cur = &entry{start: tk.Position.Line, end: tk.Position.Line}
			entries[name] = cur
			continue
		}
		if cur != nil {
			cur.add(tk)
		}
	}
	return entries, nil
}

// add extends the entry to the token tk of its value. A comment isn't a part of the value,
// but a comment at the end of the key's line is kept to be written again.
func (e *entry) add(tk *token.Token) {
	if tk.Type != token.CommentType {
		// A token's position is the line it starts at, and a multi-line token, such as a
		// block scalar, ends some lines below.
		e.end = tk.Position.Line + strings.Count(strings.TrimSpace(tk.Origin), "\n")
		return
	}
	if tk.Position.Line == e.start {
		e.comment = "#" + tk.Value
	}
}

// topLevelKeys returns the names of the top level keys of src by the offsets of their tokens.
func topLevelKeys(src []byte) (map[int]string, error) {
	file, err := parser.ParseBytes(src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse task.yaml: %w", err)
	}
	keyOffsets := map[int]string{}
	if len(file.Docs) == 0 || file.Docs[0].Body == nil {
		return keyOffsets, nil
	}
	values, err := topLevelValues(file.Docs[0].Body)
	if err != nil {
		return nil, err
	}
	for _, v := range values {
		tk := v.Key.GetToken()
		keyOffsets[tk.Position.Offset] = tk.Value
	}
	return keyOffsets, nil
}

func isKeyToken(tk *token.Token) bool {
	switch tk.Type { //nolint:exhaustive
	case token.StringType, token.DoubleQuoteType, token.SingleQuoteType:
		return true
	default:
		return false
	}
}

// topLevelValues returns the key-value pairs of the mapping at the top of a document.
func topLevelValues(body ast.Node) ([]*ast.MappingValueNode, error) {
	switch n := body.(type) {
	case *ast.MappingNode:
		return n.Values, nil
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{n}, nil
	case *ast.CommentGroupNode:
		return nil, nil
	default:
		return nil, errors.New("task.yaml isn't a mapping")
	}
}

// render returns the lines of key with the value of t, ending with a line break. comment
// is put at the end of the key's line.
func render(t *Task, key, comment string) string {
	suffix := ""
	if comment != "" {
		suffix = " " + comment
	}
	if p, ok := scalarField(t, key); ok {
		return key + ": " + quote(*p) + suffix + "\n"
	}
	var items []string
	if p, ok := listField(t, key); ok {
		for _, v := range *p {
			items = append(items, "  - "+quote(v)+"\n")
		}
	}
	if len(items) == 0 {
		return key + ": []" + suffix + "\n"
	}
	return key + ":" + suffix + "\n" + strings.Join(items, "")
}

// quote returns s as a double-quoted YAML string. Control characters are escaped, so that
// a value already in task.yaml, such as a description written as a block scalar, keeps its
// value.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case isControl(r) || r == '\ufeff':
			b.WriteString(`\u` + leftPad(strconv.FormatInt(int64(r), 16)))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func leftPad(h string) string {
	return strings.Repeat("0", max(0, 4-len(h))) + h //nolint:mnd
}
