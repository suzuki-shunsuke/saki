package task_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	ctrl "github.com/suzuki-shunsuke/saki/pkg/controller/task"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// projectEnv is a tasks directory to test the generation of projects.
type projectEnv struct {
	dir    string
	stdout *bytes.Buffer
	stderr *bytes.Buffer
	ctrl   *ctrl.Controller
}

func newProjectEnv(t *testing.T) *projectEnv {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
	c := ctrl.New(dir, stdout, stderr)
	c.SetCacheDir(t.TempDir())
	return &projectEnv{dir: dir, stdout: stdout, stderr: stderr, ctrl: c}
}

// add writes the task.yaml of a task, and its main document when doc isn't empty.
func (e *projectEnv) add(t *testing.T, tk *task.Task, doc string) {
	t.Helper()
	tk.Name = tk.Dir
	if tk.Description == "" {
		tk.Description = "desc of " + tk.Dir
	}
	if err := task.Create(filepath.Join(e.dir, tk.Dir), tk); err != nil {
		t.Fatal(err)
	}
	if doc != "" {
		e.write(t, tk.Dir+"/README.md", doc)
	}
}

func (e *projectEnv) write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.dir, path), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (e *projectEnv) read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.dir, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *projectEnv) status(t *testing.T, id string) string {
	t.Helper()
	tk, err := task.ReadTask(filepath.Join(e.dir, id))
	if err != nil {
		t.Fatal(err)
	}
	return tk.Status
}

// table returns the lines between the markers of the Checklist of the project id.
func (e *projectEnv) table(t *testing.T, id string) string {
	t.Helper()
	s := e.read(t, id+"/README.md")
	_, after, ok := strings.Cut(s, "-->\n")
	if !ok {
		t.Fatalf("no start marker in %s", s)
	}
	body, _, ok := strings.Cut(after, "<!-- saki:checklist:end -->")
	if !ok {
		t.Fatalf("no end marker in %s", s)
	}
	return strings.TrimSpace(body)
}

func projectDoc(title, lang string) string {
	attr := ""
	if lang != "" {
		attr = " lang=" + lang
	}
	return "# " + title + "\n\n## Status\n\nnote\n\n<!-- saki:checklist:start" + attr + " -->\n<!-- saki:checklist:end -->\n\n## Goal\n\ng\n"
}

const header = "status | due date | check | status detail\n--- | --- | --- | ---\n"

func TestController_Set_updatesProjects(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	// lang was once the language of the labels. It's ignored.
	e.add(t, &task.Task{Dir: "top", Type: task.TypeProject, Status: "in-progress"}, projectDoc("Top", "ja"))
	e.add(t, &task.Task{Dir: "child", Type: task.TypeProject, Status: "not-started", Parent: "top", DueDate: "2027-01-31", StatusDetail: "running"}, projectDoc("Child", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "child"}, "# Task A\n")
	e.add(t, &task.Task{Dir: "b", Type: task.TypeItem, Status: "waiting", Parent: "child", Description: "DB | team"}, "")
	e.add(t, &task.Task{Dir: "c", Type: task.TypeInvestigation, Status: "done", Parent: "top", DueDate: "2026-12-31"}, "")

	if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "status", Value: "agent-impl"}); err != nil {
		t.Fatal(err)
	}
	wantChild := header +
		"🏃 In progress |  | [Task A](../a/README.md) |\n" +
		"⏳ Waiting |  | DB \\| team |"
	if diff := cmp.Diff(wantChild, e.table(t, "child")); diff != "" {
		t.Errorf("child (-want +got):\n%s", diff)
	}
	if got := e.status(t, "child"); got != "in-progress" {
		t.Errorf("status of child = %q", got)
	}
	// The child project is generated before the top one, so the top one shows its new status.
	wantTop := header +
		"✅ Completed | 2026-12-31 | [desc of c](../c/README.md) |\n" +
		"🏃 In progress | 2027-01-31 | [Child](../child/README.md) | running (⏳ 1 🏃 1)"
	if diff := cmp.Diff(wantTop, e.table(t, "top")); diff != "" {
		t.Errorf("top (-want +got):\n%s", diff)
	}
	if got := e.status(t, "top"); got != "in-progress" {
		t.Errorf("status of top = %q", got)
	}
	wantOut := "set status of a to \"agent-impl\"\n" +
		strings.ReplaceAll(guideLine("steps/implement.md"), "foo", "a") +
		"updated the checklist of child\n" +
		"set status of child to \"in-progress\"\n" +
		"updated the checklist of top\n"
	if diff := cmp.Diff(wantOut, e.stdout.String()); diff != "" {
		t.Errorf("stdout (-want +got):\n%s", diff)
	}
	if e.stderr.Len() != 0 {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

func TestController_Set_unchangedProjectIsntWritten(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: "not-started"}, projectDoc("P", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p"}, "")
	if err := e.ctrl.UpdateProject("p"); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(e.dir, "p", "README.md")
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, path := range []string{doc, filepath.Join(e.dir, "p", task.FileName)} {
		if err := os.Chtimes(path, past, past); err != nil {
			t.Fatal(err)
		}
	}
	// The tags of a aren't shown in the Checklist.
	if err := e.ctrl.Add("a", "tags", []string{"x"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{doc, filepath.Join(e.dir, "p", task.FileName)} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(past) {
			t.Errorf("%s was written", path)
		}
	}
}

func TestController_Set_projectChanged(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p1", Type: task.TypeProject, Status: "in-progress"}, projectDoc("P1", ""))
	e.add(t, &task.Task{Dir: "p2", Type: task.TypeProject, Status: "not-started"}, projectDoc("P2", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "agent-impl", Parent: "p1"}, "")
	if err := e.ctrl.UpdateProject("p1"); err != nil {
		t.Fatal(err)
	}
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "parent", Value: "p2"}); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(strings.TrimSpace(header), e.table(t, "p1")); diff != "" {
		t.Errorf("p1 (-want +got):\n%s", diff)
	}
	// The status of a project without rows isn't changed.
	if got := e.status(t, "p1"); got != "in-progress" {
		t.Errorf("status of p1 = %q", got)
	}
	if diff := cmp.Diff(header+"🏃 In progress |  | [desc of a](../a/README.md) |", e.table(t, "p2")); diff != "" {
		t.Errorf("p2 (-want +got):\n%s", diff)
	}
	if got := e.status(t, "p2"); got != "in-progress" {
		t.Errorf("status of p2 = %q", got)
	}
}

func TestController_Set_projectStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		project    string
		childState string
		want       string
	}{
		{"all done is waiting", "in-progress", "done", "waiting"},
		{"completed is kept", "completed", "agent-impl", "completed"},
		{"cancelled is kept", "cancelled", "agent-impl", "cancelled"},
		{"blocked", "in-progress", "blocked", "blocked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newProjectEnv(t)
			e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: tt.project}, projectDoc("P", ""))
			e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p"}, "")
			if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "status", Value: tt.childState}); err != nil {
				t.Fatal(err)
			}
			if got := e.status(t, "p"); got != tt.want {
				t.Errorf("status = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestController_Set_subTasks(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: "not-started"}, projectDoc("P", ""))
	e.add(t, &task.Task{Dir: "parent", Type: task.TypeImplementation, Status: "agent-impl", Parent: "p", StatusDetail: "X"}, "")
	e.add(t, &task.Task{Dir: "s1", Type: task.TypeImplementation, Status: "done", Parent: "parent"}, "")
	e.add(t, &task.Task{Dir: "s2", Type: task.TypeImplementation, Status: "agent-impl", Parent: "parent"}, "")
	e.add(t, &task.Task{Dir: "g", Type: task.TypeImplementation, Status: "draft", Parent: "s2"}, "")
	e.add(t, &task.Task{Dir: "p2", Type: task.TypeProject, Status: "not-started"}, projectDoc("P2", ""))
	e.add(t, &task.Task{Dir: "parent2", Type: task.TypeImplementation, Status: "agent-impl", Parent: "p2"}, "")
	e.add(t, &task.Task{Dir: "u", Type: task.TypePRReview, Status: "doing", Parent: "parent2"}, "")
	e.add(t, &task.Task{Dir: "orphan", Type: task.TypeImplementation, Status: "draft", Parent: "gone"}, "")

	// A change of a sub task of a sub task updates the project of the top task.
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "g", Key: "status", Value: "blocked"}); err != nil {
		t.Fatal(err)
	}
	want := header + "🚨 Blocked |  | [desc of parent](../parent/README.md) | X (sub tasks: 🚨 1 ✅ 1)"
	if diff := cmp.Diff(want, e.table(t, "p")); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if got := e.status(t, "p"); got != "blocked" {
		t.Errorf("status = %q", got)
	}
	// A task naming a missing parent isn't warned about by a write of another task.
	if strings.Contains(e.stderr.String(), "gone") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "orphan", Key: "status", Value: "agent-impl"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.stderr.String(), "the parent gone of orphan isn't found") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
	// An unknown status of a sub task is combined as blocked with a warning.
	if err := e.ctrl.UpdateProject("p2"); err != nil {
		t.Fatal(err)
	}
	if got := e.status(t, "p2"); got != "blocked" {
		t.Errorf("status of p2 = %q", got)
	}
	if !strings.Contains(e.stderr.String(), `the status "doing" of u isn't known`) {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

func TestController_Set_noSubTaskLeft(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: "not-started"}, projectDoc("P", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p"}, "")
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "status", Value: "agent-impl"}); err != nil {
		t.Fatal(err)
	}
	if got := e.status(t, "p"); got != "in-progress" {
		t.Errorf("status = %q, want in-progress from the parent's own status", got)
	}
}

func TestController_Set_warnings(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: "not-started"}, "# P\n\nno markers\n")
	e.add(t, &task.Task{Dir: "impl", Type: task.TypeImplementation, Status: "draft"}, "")
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p"}, "")
	e.add(t, &task.Task{Dir: "r", Type: task.TypePRReview, Status: "doing", Parent: "p"}, "")
	e.add(t, &task.Task{Dir: "b", Type: task.TypeImplementation, Status: "draft", Parent: "impl"}, "")
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "status", Value: "agent-impl"}); err != nil {
		t.Fatal(err)
	}
	// The status is generated even when the document has no markers. The unknown status of
	// the review is combined as blocked.
	if got := e.status(t, "p"); got != "blocked" {
		t.Errorf("status = %q", got)
	}
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "b", Key: "status", Value: "agent-impl"}); err != nil {
		t.Fatal(err)
	}
	// b is a sub task of impl, which isn't a project: nothing is generated for impl.
	if got := e.status(t, "impl"); got != "draft" {
		t.Errorf("the status of a task which isn't a project was changed to %q", got)
	}
	for _, want := range []string{
		"the Checklist of p isn't updated",
		`the status "doing" of r isn't known`,
	} {
		if !strings.Contains(e.stderr.String(), want) {
			t.Errorf("stderr doesn't have %q:\n%s", want, e.stderr.String())
		}
	}
	if strings.Contains(e.stderr.String(), "impl") {
		t.Errorf("stderr has a warning about impl:\n%s", e.stderr.String())
	}
}

func TestController_Set_cycle(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p1", Type: task.TypeProject, Status: "not-started", Parent: "p2"}, projectDoc("P1", ""))
	e.add(t, &task.Task{Dir: "p2", Type: task.TypeProject, Status: "not-started", Parent: "p1"}, projectDoc("P2", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p1"}, "")
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "status", Value: "agent-impl"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.stderr.String(), "cycle") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

func TestController_Set_projectUnderTask(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	// p0 has the row t, whose sub task is the project p1. p1 is generated first, so that the
	// row t of p0 is made from the new status of p1.
	e.add(t, &task.Task{Dir: "p0", Type: task.TypeProject, Status: "not-started"}, projectDoc("P0", ""))
	e.add(t, &task.Task{Dir: "t", Type: task.TypeImplementation, Status: "agent-impl", Parent: "p0"}, "")
	e.add(t, &task.Task{Dir: "p1", Type: task.TypeProject, Status: "not-started", Parent: "t"}, projectDoc("P1", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p1"}, "")
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "status", Value: "human-pr"}); err != nil {
		t.Fatal(err)
	}
	if got := e.status(t, "p1"); got != "waiting" {
		t.Errorf("status of p1 = %q", got)
	}
	if got := e.status(t, "p0"); got != "waiting" {
		t.Errorf("status of p0 = %q, want waiting from the new status of p1", got)
	}
}

func TestController_Set_parentMovedFromMissing(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: "not-started"}, projectDoc("P", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "agent-impl", Parent: "old"}, "")
	// Moving a task away from a missing parent, as after renaming the parent, isn't warned
	// about.
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "parent", Value: "p"}); err != nil {
		t.Fatal(err)
	}
	if e.stderr.String() != "" {
		t.Errorf("stderr = %s", e.stderr.String())
	}
	if got := e.status(t, "p"); got != "in-progress" {
		t.Errorf("status = %q", got)
	}
	// Taking the task out of the project generates the project from before.
	if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "parent", Value: ""}); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(strings.TrimSpace(header), e.table(t, "p")); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func TestController_UpdateProject_aboveTask(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p0", Type: task.TypeProject, Status: "not-started"}, projectDoc("P0", ""))
	e.add(t, &task.Task{Dir: "t", Type: task.TypeImplementation, Status: "agent-impl", Parent: "p0"}, "")
	e.add(t, &task.Task{Dir: "p1", Type: task.TypeProject, Status: "not-started", Parent: "t"}, projectDoc("P1", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "blocked", Parent: "p1"}, "")
	// update-project follows parent up through the task t to p0.
	if err := e.ctrl.UpdateProject("p1"); err != nil {
		t.Fatal(err)
	}
	if got := e.status(t, "p0"); got != "blocked" {
		t.Errorf("status of p0 = %q", got)
	}
}

func TestController_Create_updatesProject(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: "not-started"}, projectDoc("P", ""))
	in := &ctrl.CreateInput{ID: "i", Description: "review by X", Type: task.TypeItem, Parent: "p", DueDate: "2027-01-31", StatusDetail: "asked", Assignees: []string{"a"}}
	if err := e.ctrl.Create(t.Context(), in, nil); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(header+"⚪ Not started | 2027-01-31 | review by X | asked", e.table(t, "p")); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	// A new project without a document isn't a warning.
	if err := e.ctrl.Create(t.Context(), &ctrl.CreateInput{ID: "q", Description: "d", Type: task.TypeProject, Assignees: []string{"a"}}, nil); err != nil {
		t.Fatal(err)
	}
	if e.stderr.Len() != 0 {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

func TestController_DueDate(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft"}, "")
	for _, v := range []string{"2027-02-31", "2027/01/31", "tomorrow"} {
		if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "due_date", Value: v}); err == nil {
			t.Errorf("no error for %q", v)
		}
	}
	for _, v := range []string{"2027-01-31", ""} {
		if err := e.ctrl.Set(&ctrl.SetInput{ID: "a", Key: "due_date", Value: v}); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	in := &ctrl.CreateInput{ID: "b", Description: "d", Type: task.TypeImplementation, DueDate: "x", Assignees: []string{"a"}}
	if err := e.ctrl.Create(t.Context(), in, nil); err == nil {
		t.Error("no error for an invalid due date of create")
	}
}

func TestController_UpdateProject(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "top", Type: task.TypeProject, Status: "not-started"}, "# Top\n")
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: "not-started", Parent: "top"}, "")
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "human-pr", Parent: "p"}, "")

	// The document of the project is missing: an error, after the status and the projects
	// above are generated.
	err := e.ctrl.UpdateProject("p")
	if err == nil || !strings.Contains(err.Error(), "the document of the project p isn't found") {
		t.Errorf("error = %v", err)
	}
	if got := e.status(t, "p"); got != "waiting" {
		t.Errorf("status of p = %q", got)
	}
	if got := e.status(t, "top"); got != "waiting" {
		t.Errorf("status of top = %q", got)
	}
	// The markers missing from the document of the project above is a warning.
	if !strings.Contains(e.stderr.String(), "the Checklist of top isn't updated") {
		t.Errorf("stderr = %s", e.stderr.String())
	}

	if err := e.ctrl.UpdateProject("a"); err == nil || !strings.Contains(err.Error(), "isn't a project") {
		t.Errorf("error = %v", err)
	}
	if err := e.ctrl.UpdateProject("missing"); err == nil {
		t.Error("no error for a missing task")
	}
}

func TestController_SetIfUnchanged(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: task.ProjectNotStarted}, projectDoc("P", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p", DueDate: "2027-01-31"}, "")
	e.add(t, &task.Task{Dir: "b", Type: task.TypeImplementation, Status: "draft", Parent: "p"}, "")

	// The due date was changed since it was shown: nothing is written.
	err := e.ctrl.SetIfUnchanged(t.Context(), &ctrl.SetInput{ID: "a", Key: "due_date", Value: "2027-03-01"}, "2027-02-01")
	if !errors.Is(err, ctrl.ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	tk, err := task.ReadTask(filepath.Join(e.dir, "a"))
	if err != nil {
		t.Fatal(err)
	}
	if tk.DueDate != "2027-01-31" {
		t.Errorf("due_date = %q after a conflict", tk.DueDate)
	}
}

func TestController_SetIfUnchanged_set(t *testing.T) {
	t.Parallel()
	e := newProjectEnv(t)
	e.add(t, &task.Task{Dir: "p", Type: task.TypeProject, Status: task.ProjectNotStarted}, projectDoc("P", ""))
	e.add(t, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p", DueDate: "2027-01-31"}, "")
	e.add(t, &task.Task{Dir: "b", Type: task.TypeImplementation, Status: "draft", Parent: "p"}, "")

	// The due date is the one shown: it's set, and the Checklist is generated again in the
	// order of the new due dates.
	if err := e.ctrl.SetIfUnchanged(t.Context(), &ctrl.SetInput{ID: "b", Key: "due_date", Value: "2027-01-01"}, ""); err != nil {
		t.Fatal(err)
	}
	table := e.table(t, "p")
	if i, j := strings.Index(table, "desc of b"), strings.Index(table, "desc of a"); i < 0 || j < 0 || i > j {
		t.Errorf("b isn't before a in the Checklist:\n%s", table)
	}
	if !strings.Contains(table, "2027-01-01") {
		t.Errorf("the new due date isn't in the Checklist:\n%s", table)
	}

	// An invalid due date isn't set even if the current value matches.
	if err := e.ctrl.SetIfUnchanged(t.Context(), &ctrl.SetInput{ID: "b", Key: "due_date", Value: "2027-02-30"}, "2027-01-01"); err == nil || errors.Is(err, ctrl.ErrConflict) {
		t.Errorf("error = %v, want an error of the value", err)
	}
}
