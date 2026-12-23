package task_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

func writeRowsTask(t *testing.T, dir string, tk *task.Task, doc string) {
	t.Helper()
	tk.Name = tk.Dir
	tk.Description = "desc of " + tk.Dir
	if err := task.Create(filepath.Join(dir, tk.Dir), tk); err != nil {
		t.Fatal(err)
	}
	if doc != "" {
		if err := os.WriteFile(filepath.Join(dir, tk.Dir, "README.md"), []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjects_ChecklistRows(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tasks")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "# P\n\n<!-- saki:checklist:start lang=ja -->\n<!-- saki:checklist:end -->\n"
	writeRowsTask(t, dir, &task.Task{Dir: "p", Type: task.TypeProject, Status: task.ProjectNotStarted}, doc)
	writeRowsTask(t, dir, &task.Task{Dir: "a", Type: task.TypeImplementation, Status: "draft", Parent: "p"}, "")
	writeRowsTask(t, dir, &task.Task{Dir: "b", Type: task.TypeItem, Status: task.ProjectNotStarted, Parent: "p", DueDate: "2027-01-31"}, "")
	writeRowsTask(t, dir, &task.Task{Dir: "c", Type: task.TypeImplementation, Status: "draft"}, "no markers\n")

	p, err := task.ReadProjects(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Update("p"); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "p", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	p, err = task.ReadProjects(dir)
	if err != nil {
		t.Fatal(err)
	}

	rows, inSync, err := p.ChecklistRows("p", src)
	if err != nil {
		t.Fatal(err)
	}
	want := []*task.ChecklistRow{{ID: "b", DueDate: "2027-01-31"}, {ID: "a"}}
	if diff := cmp.Diff(want, rows); diff != "" {
		t.Errorf("rows (-want +got):\n%s", diff)
	}
	if !inSync {
		t.Error("the generated Checklist isn't in sync")
	}
	checkChecklistRowsErrors(t, p, src)
}

func checkChecklistRowsErrors(t *testing.T, p *task.Projects, src []byte) {
	t.Helper()

	// A Checklist edited by hand isn't in sync.
	edited := strings.Replace(string(src), "2027-01-31", "2027-02-01", 1)
	if _, inSync, err := p.ChecklistRows("p", []byte(edited)); err != nil || inSync {
		t.Errorf("edited: inSync = %v, err = %v", inSync, err)
	}

	// A document without markers.
	if _, _, err := p.ChecklistRows("p", []byte("# P\n")); !errors.Is(err, task.ErrNoChecklistMarker) {
		t.Errorf("no markers: err = %v", err)
	}
	// A task which isn't a project.
	if _, _, err := p.ChecklistRows("c", []byte("x")); !errors.Is(err, task.ErrNotProject) {
		t.Errorf("not a project: err = %v", err)
	}
}

func TestIsChecklistStartMarker(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{
		"<!-- saki:checklist:start -->":             true,
		"  <!-- saki:checklist:start lang=ja -->\n": true,
		"<!-- saki:checklist:end -->":               false,
		"<!-- saki:checklist:started -->":           false,
		"text":                                      false,
	}
	for line, want := range tests {
		if got := task.IsChecklistStartMarker(line); got != want {
			t.Errorf("IsChecklistStartMarker(%q) = %v, want %v", line, got, want)
		}
	}
}
