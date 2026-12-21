package task

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Projects reads the tasks and generates the Checklists and the statuses of projects.
type Projects struct {
	tasksDir string
	tasks    []*Task
	byID     map[string]*Task
	// Warnings are the warnings found while reading the tasks and generating the projects.
	Warnings []string
	cl       *checklist
}

// ReadProjects reads the tasks in tasksDir to generate projects. A task.yaml which can't be
// read is a warning.
func ReadProjects(tasksDir string) (*Projects, error) {
	result, err := Read(tasksDir)
	if err != nil {
		return nil, err
	}
	p := &Projects{tasksDir: tasksDir, tasks: result.Tasks, byID: make(map[string]*Task, len(result.Tasks))}
	for _, f := range result.Failures {
		p.warn(fmt.Sprintf("%s is skipped because its task.yaml can't be read: %v", f.Dir, f.Err))
	}
	for _, t := range result.Tasks {
		p.byID[t.Dir] = t
	}
	p.cl = newChecklist(tasksDir, result.Tasks, p.warn)
	return p, nil
}

// Task returns the task id, or nil if it isn't found.
func (p *Projects) Task(id string) *Task {
	return p.byID[id]
}

// SubTaskOf returns the ids of the tasks having id in their sub_tasks.
func (p *Projects) SubTaskOf(id string) []string {
	return p.cl.subTaskOf[id]
}

// ProjectUpdate is the result of generating a project.
type ProjectUpdate struct {
	ID string
	// ChecklistUpdated is true when the Checklist in the document was rewritten.
	ChecklistUpdated bool
	// OldStatus and NewStatus are the status before and after, set when it changed.
	OldStatus string
	NewStatus string
	// DocMissing is true when the project has no document, so the Checklist wasn't written.
	DocMissing bool
	// DocErr is why the Checklist wasn't written to the document, such as missing markers.
	DocErr error
	// UnknownLang is the value of lang of the markers which isn't supported, or empty.
	UnknownLang string
}

// ErrNotProject is returned when the task to generate isn't a project.
var ErrNotProject = errors.New("the task isn't a project")

// Update generates the Checklist in the document of the project id and its status in
// task.yaml from the tasks read. Nothing is written when nothing changes. A problem of the
// document is returned in DocMissing or DocErr, and the status is generated even then.
func (p *Projects) Update(id string) (*ProjectUpdate, error) {
	t := p.byID[id]
	if t == nil {
		return nil, fmt.Errorf("the project %s isn't found", id)
	}
	if t.Type != TypeProject {
		return nil, fmt.Errorf("%s: %w (type: %s)", id, ErrNotProject, t.Type)
	}
	rows := p.cl.rows(id)
	res := &ProjectUpdate{ID: id}
	if err := p.writeChecklist(t, rows, res); err != nil {
		return res, err
	}
	if err := p.writeStatus(t, rows, res); err != nil {
		return res, err
	}
	return res, nil
}

// writeChecklist writes the table of the rows between the markers of the project's main
// document.
func (p *Projects) writeChecklist(t *Task, rows []*row, res *ProjectUpdate) error {
	dir := filepath.Join(p.tasksDir, t.Dir)
	docs := Documents(dir, t)
	if len(docs) == 0 || !IsMainDocument(docs[0]) {
		res.DocMissing = true
		return nil
	}
	path := filepath.Join(dir, docs[0])
	info, err := os.Stat(path)
	if err != nil {
		res.DocErr = fmt.Errorf("stat %s: %w", docs[0], err)
		return nil
	}
	src, err := os.ReadFile(path)
	if err != nil {
		res.DocErr = fmt.Errorf("read %s: %w", docs[0], err)
		return nil
	}
	out, m, err := replaceChecklist(src, func(lang string) string { return renderTable(rows, lang) })
	if err != nil {
		res.DocErr = fmt.Errorf("%s: %w", docs[0], err)
		return nil
	}
	res.UnknownLang = m.unknownLang
	if string(out) == string(src) {
		return nil
	}
	if err := writeFile(path, out, info.Mode().Perm()); err != nil {
		return fmt.Errorf("write the Checklist of %s: %w", t.Dir, err)
	}
	res.ChecklistUpdated = true
	return nil
}

// writeStatus writes the status combined from the rows to the project's task.yaml. The
// status isn't changed when the project has no rows, or is completed or cancelled.
func (p *Projects) writeStatus(t *Task, rows []*row, res *ProjectUpdate) error {
	status, ok := projectStatus(t, rows)
	if !ok || status == t.Status {
		return nil
	}
	f, err := Load(filepath.Join(p.tasksDir, t.Dir))
	if err != nil {
		return fmt.Errorf("read the task %s: %w", t.Dir, err)
	}
	if f.Task.Status == status {
		return nil
	}
	newT := *f.Task
	newT.Status = status
	if err := f.Write(&newT, []string{KeyStatus}); err != nil {
		return fmt.Errorf("update the status of %s: %w", t.Dir, err)
	}
	res.OldStatus = f.Task.Status
	res.NewStatus = status
	t.Status = status
	return nil
}

// projectStatus returns the status of the project t combined from its rows, and false when
// the status isn't changed: the project has no rows, or is completed or cancelled.
func projectStatus(t *Task, rows []*row) (string, bool) {
	if len(rows) == 0 || t.Status == ProjectCompleted || t.Status == ProjectCancelled {
		return "", false
	}
	statuses := make([]rowStatus, len(rows))
	for i, r := range rows {
		statuses[i] = r.status
	}
	status := combine(statuses)
	if status == ProjectCompleted || status == ProjectCancelled {
		// Whether the Goal is reached is decided by the human.
		return ProjectWaiting, true
	}
	return status, true
}

func (p *Projects) warn(msg string) {
	p.Warnings = append(p.Warnings, msg)
}
