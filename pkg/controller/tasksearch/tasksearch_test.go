package tasksearch_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/suzuki-shunsuke/saki/pkg/controller/tasksearch"
)

// writeTask creates the task directory id with task.yaml and the documents in files, and
// sets the modification time of every file to mtime, so that the order of task.Read is
// decided.
func writeTask(t *testing.T, tasksDir, id, yaml string, files map[string]string, mtime time.Time) {
	t.Helper()
	dir := filepath.Join(tasksDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	all := map[string]string{"task.yaml": yaml}
	maps.Copy(all, files)
	for name, content := range all {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil { //nolint:gosec
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
}

func taskYAML(name, description, status string, extra string) string {
	return "name: " + name + "\ndescription: " + description + "\ntype: implementation\nstatus: " + status + "\n" + extra
}

// setup creates a tasks directory:
//
//   - herdr_tab: "herdr" and "tab" in the name, done
//   - tab_label: "tab" in the name, "herdr" in details.md
//   - pane_many: "herdr" in the description, "tab" in the main document many times
//   - pane_once: "herdr" in the description, "tab" in the main document once
//   - other: neither word
//   - broken: task.yaml which can't be read
func setup(t *testing.T) string {
	t.Helper()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	writeTask(t, tasksDir, "herdr_tab", taskYAML("herdr_tab", "Rename the tab", "done",
		"tags: [saki]\npull_requests: [https://github.com/o/r/pull/1]\nrepositories: [https://github.com/o/r]\nsession: s1\nparent_session: p1\n"),
		map[string]string{"README.md": "# Rename the herdr tab\n\nbody\n"}, base)
	writeTask(t, tasksDir, "tab_label", taskYAML("tab_label", "Keep the label", "agent-impl", ""),
		map[string]string{"details.md": "line 1\n  herdr move  \n"}, base.Add(time.Hour))
	writeTask(t, tasksDir, "pane_many", taskYAML("pane_many", "Move the herdr pane", "draft", ""),
		map[string]string{"README.md": "a tab\nanother tab\nTAB, Tab\nlast tab\n"}, base.Add(2*time.Hour))
	writeTask(t, tasksDir, "pane_once", taskYAML("pane_once", "Close the herdr pane", "draft", ""),
		map[string]string{"README.md": "one tab\n"}, base.Add(3*time.Hour))
	writeTask(t, tasksDir, "other", taskYAML("other", "Something else", "draft", ""), nil, base.Add(4*time.Hour))
	writeTask(t, tasksDir, "broken", "name: [", nil, base)
	return tasksDir
}

func search(t *testing.T, in *tasksearch.Input) (*tasksearch.Output, string, error) {
	t.Helper()
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	if err := tasksearch.Search(in, stdout, stderr); err != nil {
		return nil, stderr.String(), err
	}
	out := &tasksearch.Output{}
	if err := json.Unmarshal(stdout.Bytes(), out); err != nil {
		t.Fatalf("parse the output: %v\n%s", err, stdout.String())
	}
	return out, stderr.String(), nil
}

// summary is the part of a result most tests compare.
type summary struct {
	ID    string
	Score int
}

func summaries(out *tasksearch.Output) []summary {
	s := make([]summary, 0, len(out.Tasks))
	for _, r := range out.Tasks {
		s = append(s, summary{ID: r.ID, Score: r.Score})
	}
	return s
}

func TestSearch_order(t *testing.T) { //nolint:funlen
	t.Parallel()
	tasksDir := setup(t)
	tests := []struct {
		name  string
		query string
		limit int
		want  []summary
		total int
	}{
		{
			// pane_many, pane_once, and tab_label tie on the score. pane_many has the most
			// occurrences, and pane_once and tab_label tie on them too, so they are in the order
			// of saki serve's list (the most recently updated first).
			name:  "ordered by the score and the occurrences",
			query: "herdr tab",
			want: []summary{
				{ID: "herdr_tab", Score: 8},
				{ID: "pane_many", Score: 5},
				{ID: "pane_once", Score: 5},
				{ID: "tab_label", Score: 5},
			},
			total: 4,
		},
		{
			name:  "limit",
			query: "herdr tab",
			limit: 2,
			want:  []summary{{ID: "herdr_tab", Score: 8}, {ID: "pane_many", Score: 5}},
			total: 4,
		},
		{
			// With no words, every task has the score 0, in the order of saki serve's list.
			name:  "conditions only",
			query: "status:draft",
			want:  []summary{{ID: "other"}, {ID: "pane_once"}, {ID: "pane_many"}},
			total: 3,
		},
		{
			name:  "prefix",
			query: "status:agent-*",
			want:  []summary{{ID: "tab_label"}},
			total: 1,
		},
		{
			name:  "exclusion",
			query: "herdr -status:done,draft",
			want:  []summary{{ID: "tab_label", Score: 1}},
			total: 1,
		},
		{
			name:  "-word looks for the text",
			query: "herdr -tab",
			want:  []summary{},
		},
		{
			name:  "the URL of a pull request",
			query: "https://github.com/o/r/pull/1/files",
			want:  []summary{{ID: "herdr_tab", Score: 4}},
			total: 1,
		},
		{
			name:  "the URL of a page in a repository",
			query: "https://github.com/O/R/tree/main",
			want:  []summary{{ID: "herdr_tab", Score: 4}},
			total: 1,
		},
		{
			name:  "no match",
			query: "nothing",
			want:  []summary{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, _, err := search(t, &tasksearch.Input{TasksDir: tasksDir, Query: tt.query, Limit: tt.limit})
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, summaries(out)); diff != "" {
				t.Errorf("tasks (-want +got):\n%s", diff)
			}
			if out.Total != tt.total {
				t.Errorf("total: got %d, want %d", out.Total, tt.total)
			}
		})
	}
}

func TestSearch_output(t *testing.T) { //nolint:funlen
	t.Parallel()
	tasksDir := setup(t)
	stdout := &bytes.Buffer{}
	if err := tasksearch.Search(&tasksearch.Input{TasksDir: tasksDir, Query: "HERDR"}, stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	// The JSON has [] instead of null, and no session or parent_session.
	if strings.Contains(stdout.String(), "null") || strings.Contains(stdout.String(), "session") {
		t.Errorf("unexpected null or session in the output: %s", stdout.String())
	}
	out := &tasksearch.Output{}
	if err := json.Unmarshal(stdout.Bytes(), out); err != nil {
		t.Fatal(err)
	}
	want := &tasksearch.Output{
		Total: 4,
		Tasks: []*tasksearch.Result{
			{
				ID: "herdr_tab", Path: filepath.Join(tasksDir, "herdr_tab"), Name: "herdr_tab", Description: "Rename the tab",
				Type: "implementation", Status: "done", Tags: []string{"saki"}, Assignees: []string{},
				DerivedTasks: []string{},
				Repositories: []string{"https://github.com/o/r"}, Issues: []string{},
				PullRequests: []string{"https://github.com/o/r/pull/1"},
				Documents:    []string{"README.md"}, Score: 4,
				Matches: []*tasksearch.Match{{File: "README.md", Line: 1, Text: "# Rename the herdr tab"}},
			},
			{
				ID: "pane_once", Path: filepath.Join(tasksDir, "pane_once"), Name: "pane_once", Description: "Close the herdr pane",
				Type: "implementation", Status: "draft", Tags: []string{}, Assignees: []string{},
				DerivedTasks: []string{}, Repositories: []string{}, Issues: []string{}, PullRequests: []string{},
				Documents: []string{"README.md"}, Score: 3, Matches: []*tasksearch.Match{},
			},
			{
				ID: "pane_many", Path: filepath.Join(tasksDir, "pane_many"), Name: "pane_many", Description: "Move the herdr pane",
				Type: "implementation", Status: "draft", Tags: []string{}, Assignees: []string{},
				DerivedTasks: []string{}, Repositories: []string{}, Issues: []string{}, PullRequests: []string{},
				Documents: []string{"README.md"}, Score: 3, Matches: []*tasksearch.Match{},
			},
			{
				ID: "tab_label", Path: filepath.Join(tasksDir, "tab_label"), Name: "tab_label", Description: "Keep the label",
				Type: "implementation", Status: "agent-impl", Tags: []string{}, Assignees: []string{},
				DerivedTasks: []string{}, Repositories: []string{}, Issues: []string{}, PullRequests: []string{},
				Documents: []string{"details.md"}, Score: 1,
				// The line is trimmed.
				Matches: []*tasksearch.Match{{File: "details.md", Line: 2, Text: "herdr move"}},
			},
		},
		Failures: []*tasksearch.Failure{{ID: "broken"}},
	}
	opts := []cmp.Option{
		cmpopts.IgnoreFields(tasksearch.Result{}, "UpdatedAt"),
		cmpopts.IgnoreFields(tasksearch.Failure{}, "Error"),
		cmpopts.IgnoreUnexported(tasksearch.Result{}),
	}
	if diff := cmp.Diff(want, out, opts...); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if out.Tasks[0].UpdatedAt.IsZero() {
		t.Error("updated_at is empty")
	}
	if out.Failures[0].Error == "" {
		t.Error("the error of the failure is empty")
	}
}

func TestSearch_matches(t *testing.T) {
	t.Parallel()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	now := time.Now()
	// The multi-byte runes before the word check that the cut is by runes, not bytes.
	long := strings.Repeat("\u3042", 300) + "needle" + strings.Repeat("y", 300)
	writeTask(t, tasksDir, "foo", taskYAML("foo", "desc", "draft", ""), map[string]string{
		"README.md":         "needle 1\n",
		"details.md":        "a\n" + long + "\nneedle 3\nneedle 4\n",
		"pr-explanation.md": "needle 5\n",
	}, now)
	out, _, err := search(t, &tasksearch.Input{TasksDir: tasksDir, Query: "NEEDLE"})
	if err != nil {
		t.Fatal(err)
	}
	want := []*tasksearch.Match{
		{File: "README.md", Line: 1, Text: "needle 1"},
		// start+length/2-100 = 300+3-100 = 203.
		{File: "details.md", Line: 2, Text: "…" + strings.Repeat("\u3042", 97) + "needle" + strings.Repeat("y", 97) + "…"},
		{File: "details.md", Line: 3, Text: "needle 3"},
	}
	if diff := cmp.Diff(want, out.Tasks[0].Matches); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	// Each document counts once in the score, the heaviest: the main document.
	if out.Tasks[0].Score != 2 {
		t.Errorf("score: got %d, want 2", out.Tasks[0].Score)
	}
}

// TestSearch_numberedExplanation checks that the PR Explanation named after its pull request is
// searched with the weight of pr-explanation.md.
func TestSearch_numberedExplanation(t *testing.T) {
	t.Parallel()
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	writeTask(t, tasksDir, "foo", taskYAML("foo", "desc", "draft", ""), map[string]string{
		"pr-explanation-o-r-1.md": "needle\n",
	}, time.Now())
	out, _, err := search(t, &tasksearch.Input{TasksDir: tasksDir, Query: "needle"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Tasks) != 1 {
		t.Fatalf("got %d tasks, want 1", len(out.Tasks))
	}
	if diff := cmp.Diff([]*tasksearch.Match{{File: "pr-explanation-o-r-1.md", Line: 1, Text: "needle"}}, out.Tasks[0].Matches); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if out.Tasks[0].Score != 1 {
		t.Errorf("score: got %d, want 1", out.Tasks[0].Score)
	}
}

func TestSearch_unreadableDocument(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("chmod doesn't make a file unreadable on Windows")
	}
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	writeTask(t, tasksDir, "foo", taskYAML("foo", "desc", "draft", ""), map[string]string{
		"README.md":  "needle\n",
		"details.md": "needle\n",
	}, time.Now())
	main := filepath.Join(tasksDir, "foo", "README.md")
	if err := os.Chmod(main, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(main, 0o644) })
	if f, err := os.Open(main); err == nil {
		_ = f.Close()
		t.Skip("the file is readable without the permission, e.g. as root")
	}
	out, stderr, err := search(t, &tasksearch.Input{TasksDir: tasksDir, Query: "needle"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "WARNING: the document README.md of the task foo is skipped") {
		t.Errorf("no warning: %q", stderr)
	}
	r := out.Tasks[0]
	if diff := cmp.Diff([]string{"README.md", "details.md"}, r.Documents); diff != "" {
		t.Errorf("documents (-want +got):\n%s", diff)
	}
	if r.Score != 1 {
		t.Errorf("score: got %d, want 1 (only details.md)", r.Score)
	}
}

func TestSearch_errors(t *testing.T) {
	t.Parallel()
	tasksDir := setup(t)
	tests := []struct {
		name string
		in   *tasksearch.Input
		is   error
	}{
		{name: "empty", in: &tasksearch.Input{TasksDir: tasksDir, Query: ""}, is: tasksearch.ErrEmptyQuery},
		{name: "blank", in: &tasksearch.Input{TasksDir: tasksDir, Query: " \u3000"}, is: tasksearch.ErrEmptyQuery},
		{name: "conditions without values", in: &tasksearch.Input{TasksDir: tasksDir, Query: "tag: -repo:"}, is: tasksearch.ErrEmptyQuery},
		{name: "negative limit", in: &tasksearch.Input{TasksDir: tasksDir, Query: "foo", Limit: -1}},
		{name: "no tasks directory", in: &tasksearch.Input{TasksDir: filepath.Join(tasksDir, "missing"), Query: "foo"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := search(t, tt.in)
			if err == nil {
				t.Fatal("no error")
			}
			if tt.is != nil && !errors.Is(err, tt.is) {
				t.Errorf("got %v, want %v", err, tt.is)
			}
		})
	}
}
