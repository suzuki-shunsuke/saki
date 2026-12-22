package task

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestToRowStatus(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"draft":          ProjectNotStarted,
		"agent-overview": ProjectInProgress,
		"agent-design":   ProjectInProgress,
		"agent-impl":     ProjectInProgress,
		"human-overview": ProjectWaiting,
		"human-design":   ProjectWaiting,
		"human-impl":     ProjectWaiting,
		"human-pr":       ProjectWaiting,
		"human-close":    ProjectWaiting,
		"pending":        ProjectWaiting,
		"blocked":        ProjectBlocked,
		"done":           ProjectCompleted,
		"cancel":         ProjectCancelled,
		"not-started":    ProjectNotStarted,
		"in-progress":    ProjectInProgress,
		"waiting":        ProjectWaiting,
		"completed":      ProjectCompleted,
		"cancelled":      ProjectCancelled,
		"doing":          statusUnknown,
		"":               statusUnknown,
	}
	for in, want := range tests {
		if got := toRowStatus(in); got.value != want {
			t.Errorf("toRowStatus(%q) = %q, want %q", in, got.value, want)
		}
	}
	if got := toRowStatus("doing"); got.raw != "doing" {
		t.Errorf("raw = %q, want doing", got.raw)
	}
}

func rs(values ...string) []rowStatus {
	statuses := make([]rowStatus, len(values))
	for i, v := range values {
		statuses[i] = rowStatus{value: v}
	}
	return statuses
}

func TestCombine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   []rowStatus
		want string
	}{
		{"none", nil, ProjectNotStarted},
		{"blocked wins", rs(ProjectInProgress, ProjectBlocked, ProjectWaiting), ProjectBlocked},
		{"unknown is blocked", rs(ProjectCompleted, statusUnknown), ProjectBlocked},
		{"in progress", rs(ProjectInProgress, ProjectWaiting), ProjectInProgress},
		{"waiting", rs(ProjectWaiting, ProjectNotStarted, ProjectCompleted), ProjectWaiting},
		{"all cancelled", rs(ProjectCancelled, ProjectCancelled), ProjectCancelled},
		{"completed or cancelled", rs(ProjectCompleted, ProjectCancelled), ProjectCompleted},
		{"some completed", rs(ProjectCompleted, ProjectNotStarted), ProjectInProgress},
		{"not started", rs(ProjectNotStarted, ProjectCancelled), ProjectNotStarted},
	}
	for _, tt := range tests {
		if got := combine(tt.in); got != tt.want {
			t.Errorf("%s: combine() = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestFormatCounts(t *testing.T) {
	t.Parallel()
	got := formatCounts(rs(ProjectCompleted, ProjectNotStarted, ProjectWaiting, ProjectCompleted, ProjectNotStarted, ProjectNotStarted, statusUnknown))
	if want := "❓ 1 ⏳ 1 ⚪ 3 ✅ 2"; got != want {
		t.Errorf("formatCounts() = %q, want %q", got, want)
	}
	if got := formatCounts(nil); got != "" {
		t.Errorf("formatCounts(nil) = %q, want empty", got)
	}
}

func TestEscapeCell(t *testing.T) {
	t.Parallel()
	if got, want := escapeCell("a | b\nc\td"), `a \| b c d`; got != want {
		t.Errorf("escapeCell() = %q, want %q", got, want)
	}
}

func TestDetail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		t       *Task
		counted []rowStatus
		want    string
	}{
		{"task", &Task{StatusDetail: "waiting for the review"}, nil, "waiting for the review"},
		{"sub tasks", &Task{Type: TypeImplementation, StatusDetail: "implementing X"}, rs(ProjectCompleted, ProjectInProgress, ProjectCompleted), "implementing X (sub tasks: 🏃 1 ✅ 2)"},
		{"project", &Task{Type: TypeProject, StatusDetail: "a"}, rs(ProjectWaiting), "a (⏳ 1)"},
		{"project without detail", &Task{Type: TypeProject}, rs(ProjectWaiting), "(⏳ 1)"},
		{"empty", &Task{}, nil, ""},
	}
	for _, tt := range tests {
		if got := detail(tt.t, tt.counted); got != tt.want {
			t.Errorf("%s: detail() = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestFindMarkers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		lines       []string
		wantErr     error
		wantLang    string
		unknownLang string
		start, end  int
	}{
		{
			name:     "default lang",
			lines:    []string{"a\n", "<!-- saki:checklist:start -->\n", "x\n", "<!-- saki:checklist:end -->\n"},
			wantLang: LangEnglish, start: 1, end: 3,
		},
		{
			name:     "ja",
			lines:    []string{"<!-- saki:checklist:start lang=ja -->\n", "<!-- saki:checklist:end -->\n"},
			wantLang: LangJapanese, start: 0, end: 1,
		},
		{
			name:     "unknown lang",
			lines:    []string{"<!-- saki:checklist:start lang=fr -->\n", "<!-- saki:checklist:end -->\n"},
			wantLang: LangEnglish, unknownLang: "fr", start: 0, end: 1,
		},
		{
			name: "markers in a code block are ignored",
			lines: []string{
				"```markdown\n", "<!-- saki:checklist:start -->\n", "<!-- saki:checklist:end -->\n", "```\n",
				"<!-- saki:checklist:start -->\n", "<!-- saki:checklist:end -->\n",
			},
			wantLang: LangEnglish, start: 4, end: 5,
		},
		{name: "no markers", lines: []string{"a\n"}, wantErr: ErrNoChecklistMarker},
		{name: "no end", lines: []string{"<!-- saki:checklist:start -->\n"}, wantErr: errBrokenChecklistMarker},
		{name: "no start", lines: []string{"<!-- saki:checklist:end -->\n"}, wantErr: errBrokenChecklistMarker},
		{name: "reversed", lines: []string{"<!-- saki:checklist:end -->\n", "<!-- saki:checklist:start -->\n"}, wantErr: errBrokenChecklistMarker},
		{
			name:    "twice",
			lines:   []string{"<!-- saki:checklist:start -->\n", "<!-- saki:checklist:end -->\n", "<!-- saki:checklist:start -->\n", "<!-- saki:checklist:end -->\n"},
			wantErr: errBrokenChecklistMarker,
		},
	}
	for _, tt := range tests {
		m, err := findMarkers(tt.lines)
		if tt.wantErr != nil {
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("%s: error = %v, want %v", tt.name, err, tt.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		got := []any{m.start, m.end, m.lang, m.unknownLang}
		want := []any{tt.start, tt.end, tt.wantLang, tt.unknownLang}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s: (-want +got):\n%s", tt.name, diff)
		}
	}
}

func TestReplaceChecklist(t *testing.T) {
	t.Parallel()
	src := "# P\n\n## Status\n\nnote\n\n<!-- saki:checklist:start lang=ja -->\nold\n<!-- saki:checklist:end -->\n\n## Goal\n"
	got, _, err := replaceChecklist([]byte(src), func(lang string) string { return "table " + lang + "\n" })
	if err != nil {
		t.Fatal(err)
	}
	want := "# P\n\n## Status\n\nnote\n\n<!-- saki:checklist:start lang=ja -->\n\ntable ja\n\n<!-- saki:checklist:end -->\n\n## Goal\n"
	if diff := cmp.Diff(want, string(got)); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func TestReadTitle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "a.md")
	if err := os.WriteFile(path, []byte("```sh\n# comment\n```\n\n# Title | x \n\n# Second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readTitle(path); got != "Title | x" {
		t.Errorf("readTitle() = %q", got)
	}
	if got := readTitle(filepath.Join(dir, "missing.md")); got != "" {
		t.Errorf("readTitle(missing) = %q", got)
	}
}

func TestRenderTable(t *testing.T) {
	t.Parallel()
	rows := []*row{
		{status: rowStatus{value: ProjectWaiting}, dueDate: "2027-01-31", check: "[A](../a/a.md)", detail: "x"},
		{status: rowStatus{value: statusUnknown, raw: "doing"}, check: "B"},
	}
	want := "status | due date | check | status detail\n--- | --- | --- | ---\n" +
		"⏳ 待ち | 2027-01-31 | [A](../a/a.md) | x\n" + //nolint:gosmopolitan
		"❓ doing |  | B |\n"
	if diff := cmp.Diff(want, renderTable(rows, LangJapanese)); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func TestChecklist_children(t *testing.T) {
	t.Parallel()
	tasks := []*Task{
		{Dir: "p", Type: TypeProject},
		{Dir: "self", Parent: "self"},
		{Dir: "b", Parent: "p"},
		{Dir: "a", Parent: "p"},
		{Dir: "c", Parent: "p", DueDate: "2027-02-01"},
		{Dir: "d", Parent: "p", DueDate: "2027-01-01"},
		{Dir: "s", Parent: "a"},
	}
	c := newChecklist("", tasks, func(string) {})
	ids := func(children []*Task) []string {
		out := make([]string, len(children))
		for i, t := range children {
			out[i] = t.Dir
		}
		return out
	}
	// By due_date, the empty ones last, and then by the ids.
	if diff := cmp.Diff([]string{"d", "c", "a", "b"}, ids(c.children("p"))); diff != "" {
		t.Errorf("children of p (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"s"}, ids(c.children("a"))); diff != "" {
		t.Errorf("children of a (-want +got):\n%s", diff)
	}
	// A task naming itself in parent isn't its own child.
	if got := c.children("self"); len(got) != 0 {
		t.Errorf("children of self = %v", ids(got))
	}
}
