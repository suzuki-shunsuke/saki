package serve_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// projectDocSource is the main document of the project of the tests, with an empty Checklist
// for saki to generate.
const projectDocSource = "# Project\n\n<!-- saki:checklist:start -->\n<!-- saki:checklist:end -->\n\n| a | b |\n| - | - |\n| x | y |\n"

// dueDateTasks writes the project proj with the task a (due 2027-02-01), the item b (without a
// due date), and the task c (due "TBD"), generates the Checklist of proj, and returns the
// tasks directory. The task other isn't a project but has the markers in its document.
func dueDateTasks(t *testing.T) string {
	t.Helper()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "proj", "name: proj\ntype: project\nstatus: not-started\n")
	writeDoc(t, dir, "proj", "README.md", projectDocSource)
	writeDoc(t, dir, "proj", "details.md", projectDocSource)
	writeTask(t, dir, "a", "name: a\ndescription: task a\ntype: implementation\nstatus: draft\nparent: proj\ndue_date: \"2027-02-01\"\n")
	writeTask(t, dir, "b", "name: b\ndescription: item b\ntype: item\nstatus: not-started\nparent: proj\n")
	writeTask(t, dir, "c", "name: c\ndescription: task c\ntype: implementation\nstatus: draft\nparent: proj\ndue_date: TBD\n")
	writeTask(t, dir, "other", "name: other\ntype: implementation\nstatus: draft\n")
	writeDoc(t, dir, "other", "README.md", projectDocSource)
	updateProject(t, dir)
	return dir
}

// updateProject generates the Checklist of the project proj again.
func updateProject(t *testing.T, dir string) {
	t.Helper()
	p, err := task.ReadProjects(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Update("proj"); err != nil {
		t.Fatal(err)
	}
}

func newDueDateHandler(t *testing.T, dir string) http.Handler {
	t.Helper()
	return serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil,
		serve.WithInstance("abc"), serve.WithCacheDir(t.TempDir()))
}

var (
	checklistAttrPattern = regexp.MustCompile(`<table data-checklist(-stale)?="([^"]*)"`)
	rowAttrPattern       = regexp.MustCompile(`<tr data-task="([^"]*)" data-due-date="([^"]*)">`)
)

// checklistAttrs returns the attributes of the Checklist in the document rendered: the name of
// the table's attribute with its value, and the task and the due date of each row.
func checklistAttrs(t *testing.T, h http.Handler, path string) (string, []string) {
	t.Helper()
	rec := getPath(h, path)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status = %d, body = %s", path, rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	table := ""
	if m := checklistAttrPattern.FindAllStringSubmatch(body, -1); len(m) > 0 {
		if len(m) > 1 {
			t.Errorf("%s: more than one table is marked", path)
		}
		table = "data-checklist" + m[0][1] + "=" + m[0][2]
	}
	matches := rowAttrPattern.FindAllStringSubmatch(body, -1)
	var rows []string
	if len(matches) > 0 {
		rows = make([]string, 0, len(matches))
	}
	for _, m := range matches {
		rows = append(rows, m[1]+"="+m[2])
	}
	return table, rows
}

func TestServeDocChecklist(t *testing.T) {
	t.Parallel()
	dir := dueDateTasks(t)
	h := newDueDateHandler(t, dir)

	table, rows := checklistAttrs(t, h, "/tasks/proj/docs/README.md")
	if table != "data-checklist=proj" {
		t.Errorf("table = %q", table)
	}
	// Ordered by due_date, the empty one last. "TBD" is ordered as a string.
	if diff := cmp.Diff([]string{"a=2027-02-01", "c=TBD", "b="}, rows); diff != "" {
		t.Errorf("rows (-want +got):\n%s", diff)
	}

	// Only the main document of a project is marked.
	for _, path := range []string{"/tasks/proj/docs/details.md", "/tasks/other/docs/README.md"} {
		if table, rows := checklistAttrs(t, h, path); table != "" || rows != nil {
			t.Errorf("%s: table = %q, rows = %v", path, table, rows)
		}
	}
}

func TestServeDocChecklistNotEditable(t *testing.T) {
	t.Parallel()
	dir := dueDateTasks(t)
	h := newDueDateHandler(t, dir)

	// task.yaml changed without generating the Checklist again: it's out of sync.
	writeTask(t, dir, "a", "name: a\ndescription: task a\ntype: implementation\nstatus: draft\nparent: proj\ndue_date: \"2027-03-01\"\n")
	if table, rows := checklistAttrs(t, h, "/tasks/proj/docs/README.md"); table != "data-checklist-stale=proj" || rows != nil {
		t.Errorf("out of sync: table = %q, rows = %v", table, rows)
	}

	// A document without markers, or with broken ones, is rendered as before.
	for name, doc := range map[string]string{
		"no markers":     "# Project\n\n| a | b |\n| - | - |\n| x | y |\n",
		"broken markers": "# Project\n\n<!-- saki:checklist:start -->\n\n| a | b |\n| - | - |\n| x | y |\n",
	} {
		writeDoc(t, dir, "proj", "README.md", doc)
		if table, rows := checklistAttrs(t, h, "/tasks/proj/docs/README.md"); table != "" || rows != nil {
			t.Errorf("%s: table = %q, rows = %v", name, table, rows)
		}
	}
}

type dueDateResult struct {
	DueDate string `json:"due_date"`
	Message string `json:"message"`
}

func postDueDate(t *testing.T, h http.Handler, body, origin string) (int, *dueDateResult) {
	t.Helper()
	rec := postFocusPath(t, h, "/due-date", body, "application/json", origin)
	res := &dueDateResult{}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), res); err != nil {
			t.Fatalf("parse %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, res
}

func readDueDate(t *testing.T, dir, id string) string {
	t.Helper()
	tk, err := task.ReadTask(filepath.Join(dir, id))
	if err != nil {
		t.Fatal(err)
	}
	return tk.DueDate
}

func TestServeDueDate(t *testing.T) {
	t.Parallel()
	dir := dueDateTasks(t)
	h := newDueDateHandler(t, dir)

	// Set the due date of the item b, which moves it before a in the Checklist.
	code, res := postDueDate(t, h, `{"task":"b","due_date":"2027-01-15","current":""}`, "")
	if code != http.StatusOK || res.DueDate != "2027-01-15" {
		t.Fatalf("set: %d %+v", code, res)
	}
	if got := readDueDate(t, dir, "b"); got != "2027-01-15" {
		t.Errorf("due_date of b = %q", got)
	}
	if _, rows := checklistAttrs(t, h, "/tasks/proj/docs/README.md"); strings.Join(rows, ",") != "b=2027-01-15,a=2027-02-01,c=TBD" {
		t.Errorf("rows after the set = %v", rows)
	}

	// The same value writes nothing and succeeds.
	checkDueDateSet(t, h, dir)
}

func checkDueDateSet(t *testing.T, h http.Handler, dir string) {
	t.Helper()
	if code, res := postDueDate(t, h, `{"task":"b","due_date":"2027-01-15","current":"2027-01-15"}`, ""); code != http.StatusOK {
		t.Errorf("same value: %d %+v", code, res)
	}

	// Empty makes it undecided.
	if code, res := postDueDate(t, h, `{"task":"c","due_date":"","current":"TBD"}`, ""); code != http.StatusOK {
		t.Errorf("clear: %d %+v", code, res)
	}
	if got := readDueDate(t, dir, "c"); got != "" {
		t.Errorf("due_date of c = %q", got)
	}
}

func TestServeDueDateFailures(t *testing.T) {
	t.Parallel()
	dir := dueDateTasks(t)
	h := newDueDateHandler(t, dir)
	tests := []struct {
		name string
		body string
		// origin is the Origin header, empty for none.
		origin string
		code   int
	}{
		{name: "changed elsewhere", body: `{"task":"a","due_date":"2027-05-01","current":"2027-01-01"}`, code: http.StatusConflict},
		{name: "not a date", body: `{"task":"a","due_date":"2027-02-30","current":"2027-02-01"}`, code: http.StatusBadRequest},
		{name: "no current", body: `{"task":"a","due_date":"2027-05-01"}`, code: http.StatusBadRequest},
		{name: "no task", body: `{"due_date":"2027-05-01","current":""}`, code: http.StatusBadRequest},
		{name: "not found", body: `{"task":"zzz","due_date":"2027-05-01","current":""}`, code: http.StatusNotFound},
		{name: "path", body: `{"task":"../a","due_date":"2027-05-01","current":"2027-02-01"}`, code: http.StatusNotFound},
		{name: "another site", body: `{"task":"a","due_date":"2027-05-01","current":"2027-02-01"}`, origin: "https://example.com", code: http.StatusForbidden},
		{name: "a sandboxed document", body: `{"task":"a","due_date":"2027-05-01","current":"2027-02-01"}`, origin: "null", code: http.StatusForbidden},
	}
	for _, tt := range tests {
		code, res := postDueDate(t, h, tt.body, tt.origin)
		if code != tt.code {
			t.Errorf("%s: status = %d, want %d (%+v)", tt.name, code, tt.code, res)
		}
		if code != http.StatusForbidden && res.Message == "" {
			t.Errorf("%s: no message", tt.name)
		}
	}
	if got := readDueDate(t, dir, "a"); got != "2027-02-01" {
		t.Errorf("due_date of a = %q after the failed requests", got)
	}
}

func TestHandlerDueDateColumn(t *testing.T) {
	t.Parallel()
	dir := dueDateTasks(t)
	rec := getIndex(newDueDateHandler(t, dir))
	if !regexp.MustCompile(`<tr data-dir="a">.*?<td data-col="due_date"><div>2027-02-01</div></td>`).MatchString(rec.Body.String()) {
		t.Error("the due_date column of a doesn't show its due date")
	}
}
