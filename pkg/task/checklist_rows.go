package task

import (
	"fmt"
	"strings"
)

// ChecklistRow is a row of the Checklist of a project.
type ChecklistRow struct {
	// ID is the task id of the row: a task, a child project, or an item.
	ID string
	// DueDate is due_date of the row's task.
	DueDate string
}

// ChecklistRows returns the rows of the Checklist of the project id generated from the tasks
// read, in the order of the table, and whether the Checklist in src, the content of the
// project's document, is the table generated from them. When it is, the i-th row of the table
// in src is the i-th row returned. src is given rather than read, so that the caller judges
// the same content it shows. An error is returned when the task isn't a project, or src has
// no markers of the Checklist or broken ones (ErrNoChecklistMarker or a broken marker error).
func (p *Projects) ChecklistRows(id string, src []byte) ([]*ChecklistRow, bool, error) {
	t := p.byID[id]
	if t == nil {
		return nil, false, fmt.Errorf("the project %s isn't found", id)
	}
	if t.Type != TypeProject {
		return nil, false, fmt.Errorf("%s: %w (type: %s)", id, ErrNotProject, t.Type)
	}
	rows := p.cl.rows(id)
	out, _, err := replaceChecklist(src, func(lang string) string { return renderTable(rows, lang) })
	if err != nil {
		return nil, false, err
	}
	list := make([]*ChecklistRow, len(rows))
	for i, r := range rows {
		list[i] = &ChecklistRow{ID: r.id, DueDate: r.dueDate}
	}
	return list, string(out) == string(src), nil
}

// IsChecklistStartMarker reports whether the line is the start marker of the Checklist, such
// as "<!-- saki:checklist:start lang=ja -->", as findMarkers reads it.
func IsChecklistStartMarker(line string) bool {
	m := &checklistMarkers{start: -1, end: -1}
	_ = m.scanLine(0, strings.TrimSpace(line))
	return m.start == 0
}
