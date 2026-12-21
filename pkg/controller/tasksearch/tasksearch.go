// Package tasksearch searches the tasks with a query and writes the result as JSON, so that
// coding agents can find tasks related to the one they work on.
package tasksearch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/suzuki-shunsuke/saki/pkg/bookmark"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// Weights of the places a word is found. The score of a task is the sum, over the words,
// of the heaviest place each word is found in.
const (
	weightName         = 4
	weightDescription  = 3
	weightMainDocument = 2
	weightOtherDoc     = 1
	weightURL          = 4
)

const (
	// maxMatches is the most lines of the documents shown per task.
	maxMatches = 3
	// maxLineLength is the most runes of a line shown in a match.
	maxLineLength = 200
	// DefaultLimit is the default number of tasks returned.
	DefaultLimit = 20
)

// ErrEmptyQuery is returned when the query has neither a word nor a field condition.
var ErrEmptyQuery = errors.New("the query is empty: give words or field conditions such as status:agent-impl. A condition without values, such as tag:, is ignored")

// Input is the input of Search.
type Input struct {
	// TasksDir is the directory holding the task directories.
	TasksDir string
	Query    string
	// Limit is the most tasks returned. Zero returns every matched task.
	Limit int
	// BookmarkPath is the path of the bookmark file, read only when the query has a
	// bookmark: condition. BookmarkPathErr is the error locating it, returned then.
	BookmarkPath    string
	BookmarkPathErr error
}

// Output is the JSON written by Search.
type Output struct {
	// Total is the number of the matched tasks, before Limit.
	Total    int        `json:"total"`
	Tasks    []*Result  `json:"tasks"`
	Failures []*Failure `json:"failures"`
}

// Result is a matched task.
type Result struct {
	// ID is the task's directory name.
	ID string `json:"id"`
	// Path is the absolute path of the task's directory.
	Path         string    `json:"path"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	Type         string    `json:"type"`
	Status       string    `json:"status"`
	Tags         []string  `json:"tags"`
	Assignees    []string  `json:"assignees"`
	Project      string    `json:"project"`
	ParentTask   string    `json:"parent_task"`
	SubTasks     []string  `json:"sub_tasks"`
	DerivedFrom  string    `json:"derived_from"`
	DerivedTasks []string  `json:"derived_tasks"`
	Repositories []string  `json:"repositories"`
	Issues       []string  `json:"issues"`
	PullRequests []string  `json:"pull_requests"`
	UpdatedAt    time.Time `json:"updated_at"`
	Documents    []string  `json:"documents"`
	Score        int       `json:"score"`
	Matches      []*Match  `json:"matches"`
}

// Match is a line of a document containing a word.
type Match struct {
	File string `json:"file"`
	// Line is the line number, starting at 1.
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Failure is a task directory whose task.yaml couldn't be read.
type Failure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

// Hit is a task matching a query, returned by Find.
type Hit struct {
	Task *task.Task
	// Documents are the names of the task's documents, as task.Documents returns.
	Documents   []string
	score       int
	occurrences int
	// docs are the documents read for the words, without those which couldn't be read.
	docs []*document
}

// DocumentFailure is a document of a task which couldn't be read for the search.
type DocumentFailure struct {
	// Name is the file name of the document, one of task.Documents.
	Name string
	Err  error
}

// DocumentReporter is called by Find for each task whose documents it read, with the
// documents which couldn't be read, in the order of task.Documents. failures is empty when
// every document was read. Documents are read only for a query with words, and only for the
// tasks meeting its field conditions.
type DocumentReporter func(id string, failures []*DocumentFailure)

// document is a document of a task read for the search.
type document struct {
	name    string
	content string
	// lower is content in lowercase.
	lower  string
	weight int
}

// Search searches the tasks of in.TasksDir with in.Query, and writes the result to stdout as
// JSON. A document which can't be read is skipped with a warning written to stderr.
func Search(in *Input, stdout, stderr io.Writer) error {
	q := task.ParseQuery(in.Query)
	if q.IsEmpty() {
		return ErrEmptyQuery
	}
	if in.Limit < 0 {
		return fmt.Errorf("--limit must be 0 or more: %d", in.Limit)
	}
	tasksDir, err := absTasksDir(in.TasksDir)
	if err != nil {
		return err
	}
	read, err := task.Read(tasksDir)
	if err != nil {
		return err //nolint:wrapcheck
	}
	var bookmarks *bookmark.Snapshot
	if q.HasCondition(task.KeyBookmark) {
		if in.BookmarkPathErr != nil {
			return fmt.Errorf("locate the bookmark file: %w", in.BookmarkPathErr)
		}
		bookmarks, err = bookmark.NewStore(in.BookmarkPath).Load(tasksDir)
		if err != nil {
			return fmt.Errorf("read the bookmarks: %w", err)
		}
	}
	out := search(q, tasksDir, read, bookmarks, in.Limit, func(id string, failures []*DocumentFailure) {
		for _, f := range failures {
			fmt.Fprintf(stderr, "WARNING: the document %s of the task %s is skipped: %v\n", f.Name, id, f.Err)
		}
	})
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return fmt.Errorf("write the result: %w", err)
	}
	return nil
}

// search returns the tasks of read matching q, the most relevant first, at most limit (zero
// for no limit).
func search(q *task.Query, tasksDir string, read *task.Result, bookmarks *bookmark.Snapshot, limit int, report DocumentReporter) *Output {
	out := &Output{Tasks: []*Result{}, Failures: make([]*Failure, 0, len(read.Failures))}
	for _, f := range read.Failures {
		out.Failures = append(out.Failures, &Failure{ID: f.Dir, Error: f.Err.Error()})
	}
	hits := Find(q, tasksDir, read.Tasks, bookmarks, report)
	out.Total = len(hits)
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	for _, h := range hits {
		out.Tasks = append(out.Tasks, result(q, tasksDir, h))
	}
	return out
}

// Find returns the tasks matching q, the most relevant first: by the score, then by the
// occurrences of the words, then in the order of tasks. tasks are in the order of task.Read,
// the order of saki serve's list, so a query without words keeps that order. report is
// called for each task whose documents are read; it may be nil. bookmarks are the bookmarks
// of tasksDir for the bookmark: condition; nil has no bookmark.
func Find(q *task.Query, tasksDir string, tasks []*task.Task, bookmarks *bookmark.Snapshot, report DocumentReporter) []*Hit {
	hits := []*Hit{}
	for _, t := range tasks {
		if h := match(q, tasksDir, t, bookmarks.Has(t.Dir), report); h != nil {
			hits = append(hits, h)
		}
	}
	// The stable sort keeps the order of tasks for tasks with the same score and occurrences.
	slices.SortStableFunc(hits, func(a, b *Hit) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return b.occurrences - a.occurrences
	})
	return hits
}

// absTasksDir checks the tasks directory and returns its absolute path.
func absTasksDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("get the absolute path of the tasks directory %s: %w", dir, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("the tasks directory %s: %w. Give its absolute path with --tasks-dir when you aren't in the directory holding it", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("the tasks directory %s isn't a directory", dir)
	}
	return abs, nil
}

// match returns the hit of t if it matches the query, and nil otherwise.
func match(q *task.Query, tasksDir string, t *task.Task, bookmarked bool, report DocumentReporter) *Hit {
	fields := task.SearchFields(t)
	fields.SetBookmark(bookmarked)
	if !q.MatchConditions(fields) {
		return nil
	}
	taskDir := filepath.Join(tasksDir, t.Dir)
	names := task.Documents(taskDir, t)
	// The documents are read only when there are words, after the field conditions have
	// narrowed the tasks.
	var docs []*document
	if len(q.Words) > 0 {
		var failures []*DocumentFailure
		docs, failures = readDocuments(taskDir, names)
		if report != nil {
			report(t.Dir, failures)
		}
	}
	score, occurrences, ok := scoreWords(q.Words, t, fields, docs)
	if !ok {
		return nil
	}
	return &Hit{Task: t, Documents: names, score: score, occurrences: occurrences, docs: docs}
}

// result returns the JSON of a hit.
func result(q *task.Query, tasksDir string, h *Hit) *Result {
	t := h.Task
	return &Result{
		ID:           t.Dir,
		Path:         filepath.Join(tasksDir, t.Dir),
		Name:         t.Name,
		Description:  t.Description,
		Type:         t.Type,
		Status:       t.Status,
		Tags:         list(t.Tags),
		Assignees:    list(t.Assignees),
		Project:      t.Project,
		ParentTask:   t.ParentTask,
		SubTasks:     list(t.SubTasks),
		DerivedFrom:  t.DerivedFrom,
		DerivedTasks: list(t.DerivedTasks),
		Repositories: list(t.Repositories),
		Issues:       list(t.Issues),
		PullRequests: list(t.PullRequests),
		UpdatedAt:    t.UpdatedAt,
		Documents:    list(h.Documents),
		Score:        h.score,
		Matches:      matches(q.Words, h.docs),
	}
}

// scoreWords returns the score of the task and the occurrences of the words, and false if a
// word isn't found.
func scoreWords(words []*task.Word, t *task.Task, fields task.Fields, docs []*document) (int, int, bool) {
	name := strings.ToLower(t.Name)
	description := strings.ToLower(t.Description)
	score := 0
	occurrences := 0
	for _, w := range words {
		best := 0
		if strings.Contains(name, w.Text) {
			best = max(best, weightName)
		}
		if strings.Contains(description, w.Text) {
			best = max(best, weightDescription)
		}
		if w.MatchURL(fields) {
			best = max(best, weightURL)
		}
		occurrences += strings.Count(name, w.Text) + strings.Count(description, w.Text)
		for _, d := range docs {
			n := strings.Count(d.lower, w.Text)
			if n > 0 {
				best = max(best, d.weight)
				occurrences += n
			}
		}
		if best == 0 {
			return 0, 0, false
		}
		score += best
	}
	return score, occurrences, true
}

// list returns values, or an empty list instead of nil so that JSON has [] instead of null.
func list(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// readDocuments reads the documents names of taskDir, and returns those read and those
// which couldn't be read.
func readDocuments(taskDir string, names []string) ([]*document, []*DocumentFailure) {
	docs := make([]*document, 0, len(names))
	var failures []*DocumentFailure
	for _, name := range names {
		// name is one of the names task.Documents returns, a file directly in taskDir.
		b, err := os.ReadFile(filepath.Join(taskDir, name))
		if err != nil {
			failures = append(failures, &DocumentFailure{Name: name, Err: err})
			continue
		}
		weight := weightOtherDoc
		if task.IsMainDocument(name) {
			weight = weightMainDocument
		}
		content := string(b)
		docs = append(docs, &document{name: name, content: content, lower: strings.ToLower(content), weight: weight})
	}
	return docs, failures
}

// matches returns the first lines of the documents containing a word, at most maxMatches.
func matches(words []*task.Word, docs []*document) []*Match {
	ms := []*Match{}
	for _, d := range docs {
		for i, line := range strings.Split(d.content, "\n") {
			text := strings.TrimFunc(line, task.IsSpace)
			lower := strings.ToLower(text)
			start, length := leftmost(words, lower)
			if start < 0 {
				continue
			}
			ms = append(ms, &Match{File: d.name, Line: i + 1, Text: cut(text, start, length)})
			if len(ms) == maxMatches {
				return ms
			}
		}
	}
	return ms
}

// leftmost returns the rune index and the rune length of the leftmost occurrence of a word
// in lower, and -1 if no word is in it. Among words at the same index, the first word of the
// query is taken.
func leftmost(words []*task.Word, lower string) (int, int) {
	start, length := -1, 0
	for _, w := range words {
		i := strings.Index(lower, w.Text)
		if i < 0 {
			continue
		}
		s := utf8.RuneCountInString(lower[:i])
		if start < 0 || s < start {
			start, length = s, utf8.RuneCountInString(w.Text)
		}
	}
	return start, length
}

// cut returns text, or, if it is longer than maxLineLength runes, maxLineLength runes around
// the occurrence at the rune index start with the rune length length, with "…" on each side
// that is cut. The rune indexes of text and its lowercase are the same, because
// strings.ToLower maps each rune to one rune.
func cut(text string, start, length int) string {
	runes := []rune(text)
	if len(runes) <= maxLineLength {
		return text
	}
	from := start
	if length <= maxLineLength {
		from = min(max(start+length/2-maxLineLength/2, 0), len(runes)-maxLineLength)
	}
	to := from + maxLineLength
	s := string(runes[from:to])
	if from > 0 {
		s = "…" + s
	}
	if to < len(runes) {
		s += "…"
	}
	return s
}
