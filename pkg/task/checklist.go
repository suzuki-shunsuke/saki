package task

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The markers of the Checklist in a project's document. saki generates the lines between
// them. The start marker may have attributes, such as lang=ja.
const (
	checklistStartPrefix = "<!-- saki:checklist:start"
	checklistEnd         = "<!-- saki:checklist:end -->"
	commentEnd           = "-->"
)

// The languages of the labels of the Checklist.
const (
	LangEnglish  = "en"
	LangJapanese = "ja"
)

// statusUnknown is the row status of a task whose status isn't one of the known values.
// It's combined as blocked.
const statusUnknown = "unknown"

// rowStatus is the status of a row of a Checklist.
type rowStatus struct {
	// value is one of the statuses of projects, or statusUnknown.
	value string
	// raw is the task's status when value is statusUnknown.
	raw string
}

// statusEmojis are the emojis of the row statuses.
var statusEmojis = map[string]string{ //nolint:gochecknoglobals
	ProjectNotStarted: "⚪",
	ProjectInProgress: "🏃",
	ProjectBlocked:    "🚨",
	ProjectWaiting:    "⏳",
	ProjectCompleted:  "✅",
	ProjectCancelled:  "🚫",
	statusUnknown:     "❓",
}

// statusLabels are the labels of the row statuses by language.
var statusLabels = map[string]map[string]string{ //nolint:gochecknoglobals
	LangEnglish: {
		ProjectNotStarted: "Not started",
		ProjectInProgress: "In progress",
		ProjectBlocked:    "Blocked",
		ProjectWaiting:    "Waiting",
		ProjectCompleted:  "Completed",
		ProjectCancelled:  "Cancelled",
	},
	LangJapanese: {
		ProjectNotStarted: "未着手",  //nolint:gosmopolitan
		ProjectInProgress: "進行中",  //nolint:gosmopolitan
		ProjectBlocked:    "問題あり", //nolint:gosmopolitan
		ProjectWaiting:    "待ち",   //nolint:gosmopolitan
		ProjectCompleted:  "完了",   //nolint:gosmopolitan
		ProjectCancelled:  "中止",   //nolint:gosmopolitan
	},
}

// countOrder is the order of the statuses in the counts of the rows, the ones that need
// attention first.
var countOrder = []string{ //nolint:gochecknoglobals
	statusUnknown, ProjectBlocked, ProjectWaiting, ProjectInProgress, ProjectNotStarted, ProjectCompleted, ProjectCancelled,
}

// toRowStatus converts the status of a task to the status of its row.
func toRowStatus(status string) rowStatus {
	switch status {
	case statusDraft, ProjectNotStarted:
		return rowStatus{value: ProjectNotStarted}
	case "agent-overview", "agent-design", statusAgentImpl, ProjectInProgress:
		return rowStatus{value: ProjectInProgress}
	case "human-overview", "human-design", "human-impl", "human-pr", "human-close", statusPending, ProjectWaiting:
		return rowStatus{value: ProjectWaiting}
	case statusBlocked:
		return rowStatus{value: ProjectBlocked}
	case statusDone, ProjectCompleted:
		return rowStatus{value: ProjectCompleted}
	case statusCancel, ProjectCancelled:
		return rowStatus{value: ProjectCancelled}
	default:
		return rowStatus{value: statusUnknown, raw: status}
	}
}

// combine combines the row statuses into one, by the first of these rules that applies.
// An unknown status is combined as blocked.
func combine(statuses []rowStatus) string {
	if len(statuses) == 0 {
		return ProjectNotStarted
	}
	count := map[string]int{}
	for _, s := range statuses {
		v := s.value
		if v == statusUnknown {
			v = ProjectBlocked
		}
		count[v]++
	}
	for _, v := range []string{ProjectBlocked, ProjectInProgress, ProjectWaiting} {
		if count[v] > 0 {
			return v
		}
	}
	n := len(statuses)
	switch {
	case count[ProjectCancelled] == n:
		return ProjectCancelled
	case count[ProjectCompleted]+count[ProjectCancelled] == n:
		return ProjectCompleted
	case count[ProjectCompleted] > 0:
		return ProjectInProgress
	default:
		return ProjectNotStarted
	}
}

// row is a row of a Checklist.
type row struct {
	id      string
	status  rowStatus
	dueDate string
	check   string
	detail  string
}

// checklist builds the Checklists of the projects from the tasks.
type checklist struct {
	tasksDir string
	tasks    map[string]*Task
	// subTaskOf are the ids of the tasks having a task in their sub_tasks, by the sub task.
	subTaskOf map[string][]string
	warn      func(string)
	// warned keeps a warning from being given twice.
	warned map[string]struct{}
}

func newChecklist(tasksDir string, tasks []*Task, warn func(string)) *checklist {
	c := &checklist{
		tasksDir:  tasksDir,
		tasks:     make(map[string]*Task, len(tasks)),
		subTaskOf: map[string][]string{},
		warn:      warn,
		warned:    map[string]struct{}{},
	}
	for _, t := range tasks {
		c.tasks[t.Dir] = t
	}
	for _, t := range tasks {
		for _, sub := range t.SubTasks {
			if !slices.Contains(c.subTaskOf[sub], t.Dir) {
				c.subTaskOf[sub] = append(c.subTaskOf[sub], t.Dir)
			}
		}
	}
	return c
}

func (c *checklist) warnOnce(msg string) {
	if _, ok := c.warned[msg]; ok {
		return
	}
	c.warned[msg] = struct{}{}
	c.warn(msg)
}

// isSubTask reports whether t is a sub task: it has parent_task, or is in sub_tasks of
// another task.
func (c *checklist) isSubTask(t *Task) bool {
	return t.ParentTask != "" || len(c.subTaskOf[t.Dir]) > 0
}

// children returns the tasks forming the rows of the project id: the tasks with the project
// in project, except sub tasks. They're ordered by due_date, the empty ones last, and then
// by their ids.
func (c *checklist) children(id string) []*Task {
	var children []*Task
	for _, t := range c.tasks {
		if t.Project != id || t.Dir == id {
			continue
		}
		if c.isSubTask(t) {
			c.warnOnce(fmt.Sprintf("%s has project %s but isn't a row of its Checklist, because it's a sub task", t.Dir, id))
			continue
		}
		children = append(children, t)
	}
	slices.SortFunc(children, func(a, b *Task) int {
		if a.DueDate != b.DueDate {
			switch {
			case a.DueDate == "":
				return 1
			case b.DueDate == "":
				return -1
			}
			return cmp.Compare(a.DueDate, b.DueDate)
		}
		return cmp.Compare(a.Dir, b.Dir)
	})
	return children
}

// rowStatusOf returns the status of the row of t, and the statuses of its direct sub tasks
// or of the rows of the child project, to be counted in the status detail. visiting has
// the tasks being looked at, to stop at a cycle.
func (c *checklist) rowStatusOf(t *Task, visiting map[string]bool) (rowStatus, []rowStatus) {
	if visiting[t.Dir] {
		c.warnOnce(t.Dir + " is in a cycle of sub tasks or projects")
		return rowStatus{value: statusUnknown, raw: t.Status}, nil
	}
	visiting[t.Dir] = true
	defer delete(visiting, t.Dir)
	if t.Type == TypeProject {
		var statuses []rowStatus
		for _, child := range c.children(t.Dir) {
			s, _ := c.rowStatusOf(child, visiting)
			statuses = append(statuses, s)
		}
		return c.ownStatus(t), statuses
	}
	subs := c.subTasks(t)
	var statuses []rowStatus
	for _, sub := range subs {
		s, _ := c.rowStatusOf(sub, visiting)
		statuses = append(statuses, s)
	}
	if len(statuses) > 0 && t.Status == statusAgentImpl {
		return rowStatus{value: combine(statuses)}, statuses
	}
	return c.ownStatus(t), statuses
}

// ownStatus converts the status of t to a row status, with a warning when it isn't known.
func (c *checklist) ownStatus(t *Task) rowStatus {
	s := toRowStatus(t.Status)
	if s.value == statusUnknown {
		c.warnOnce(fmt.Sprintf("the status %q of %s isn't known, so it's combined as blocked", s.raw, t.Dir))
	}
	return s
}

// subTasks returns the tasks in sub_tasks of t. An id whose task.yaml isn't found is left
// out with a warning.
func (c *checklist) subTasks(t *Task) []*Task {
	subs := make([]*Task, 0, len(t.SubTasks))
	for _, id := range t.SubTasks {
		sub, ok := c.tasks[id]
		if !ok {
			c.warnOnce(fmt.Sprintf("the sub task %s of %s isn't found", id, t.Dir))
			continue
		}
		subs = append(subs, sub)
	}
	return subs
}

// rows returns the rows of the Checklist of the project id.
func (c *checklist) rows(id string) []*row {
	children := c.children(id)
	rows := make([]*row, 0, len(children))
	for _, t := range children {
		status, counted := c.rowStatusOf(t, map[string]bool{id: true})
		rows = append(rows, &row{
			id:      t.Dir,
			status:  status,
			dueDate: t.DueDate,
			check:   c.check(t),
			detail:  detail(t, counted),
		})
	}
	return rows
}

// check returns the check cell of the row of t.
func (c *checklist) check(t *Task) string {
	text := t.Description
	if text == "" {
		text = t.Dir
	}
	if t.Type == TypeItem {
		return escapeCell(text)
	}
	dir := filepath.Join(c.tasksDir, t.Dir)
	doc := t.Dir + ".md"
	if docs := Documents(dir, t); len(docs) > 0 && IsMainDocument(docs[0]) {
		doc = docs[0]
		if title := readTitle(filepath.Join(dir, doc)); title != "" {
			text = title
		}
	}
	return "[" + escapeCell(text) + "](../" + t.Dir + "/" + doc + ")"
}

// detail returns the status detail cell of the row of t. counted are the statuses of the
// direct sub tasks of a task or of the rows of a child project, added as counts.
func detail(t *Task, counted []rowStatus) string {
	s := escapeCell(t.StatusDetail)
	counts := formatCounts(counted)
	if counts == "" {
		return s
	}
	if t.Type != TypeProject {
		counts = "sub tasks: " + counts
	}
	counts = "(" + counts + ")"
	if s == "" {
		return counts
	}
	return s + " " + counts
}

// formatCounts returns the numbers of the statuses, such as "⏳ 1 ⚪ 3 ✅ 2".
func formatCounts(statuses []rowStatus) string {
	count := map[string]int{}
	for _, s := range statuses {
		count[s.value]++
	}
	var parts []string
	for _, v := range countOrder {
		if n := count[v]; n > 0 {
			parts = append(parts, statusEmojis[v]+" "+strconv.Itoa(n))
		}
	}
	return strings.Join(parts, " ")
}

// escapeCell returns s to be put in a cell of a Markdown table: "|" is escaped, and control
// characters, such as line breaks, are replaced with spaces.
func escapeCell(s string) string {
	s = strings.Map(func(r rune) rune {
		if isControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.ReplaceAll(s, "|", `\|`)
}

// statusCell returns the status cell of a row.
func statusCell(s rowStatus, lang string) string {
	if s.value == statusUnknown {
		if s.raw == "" {
			return statusEmojis[statusUnknown]
		}
		return statusEmojis[statusUnknown] + " " + escapeCell(s.raw)
	}
	return statusEmojis[s.value] + " " + statusLabels[lang][s.value]
}

// renderTable returns the Markdown table of the rows.
func renderTable(rows []*row, lang string) string {
	var b strings.Builder
	b.WriteString("status | due date | check | status detail\n--- | --- | --- | ---\n")
	for _, r := range rows {
		line := statusCell(r.status, lang) + " | " + escapeCell(r.dueDate) + " | " + r.check + " | " + r.detail
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	return b.String()
}

// readTitle returns the first level 1 heading of the Markdown file at path outside code
// blocks, or empty if none or the file can't be read.
func readTitle(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	fence := ""
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024) //nolint:mnd
	for scanner.Scan() {
		line := scanner.Text()
		if f := codeFence(line); f != "" {
			switch {
			case fence == "":
				fence = f
			case strings.HasPrefix(f, fence):
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		if title, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(title)
		}
	}
	return ""
}

// codeFence returns the fence (such as "```") the line starts, or empty if it isn't a fence.
func codeFence(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 { //nolint:mnd
		return ""
	}
	for _, c := range []string{"`", "~"} {
		n := len(trimmed) - len(strings.TrimLeft(trimmed, c))
		if n >= 3 { //nolint:mnd
			return strings.Repeat(c, n)
		}
	}
	return ""
}

// Errors of the markers of the Checklist.
var (
	ErrNoChecklistMarker     = errors.New("the document has no markers of the Checklist (" + checklistStartPrefix + " " + commentEnd + " and " + checklistEnd + ")")
	errBrokenChecklistMarker = errors.New("the markers of the Checklist are broken")
)

// checklistMarkers is the place of the Checklist in a document.
type checklistMarkers struct {
	// start and end are the indexes of the lines of the markers.
	start, end int
	lang       string
	// unknownLang is the value of lang which isn't supported, or empty.
	unknownLang string
}

// findMarkers returns the place of the Checklist in the lines of a document. Markers in
// code blocks are ignored.
func findMarkers(lines []string) (*checklistMarkers, error) {
	m := &checklistMarkers{start: -1, end: -1, lang: LangEnglish}
	for _, i := range outsideCodeBlocks(lines) {
		if err := m.scanLine(i, strings.TrimSpace(lines[i])); err != nil {
			return nil, err
		}
	}
	return m, m.validate()
}

// outsideCodeBlocks returns the indexes of the lines outside fenced code blocks.
func outsideCodeBlocks(lines []string) []int {
	out := make([]int, 0, len(lines))
	fence := ""
	for i, line := range lines {
		if f := codeFence(line); f != "" {
			switch {
			case fence == "":
				fence = f
			case strings.HasPrefix(f, fence):
				fence = ""
			}
			continue
		}
		if fence == "" {
			out = append(out, i)
		}
	}
	return out
}

// scanLine records the marker on the line i, trimmed.
func (m *checklistMarkers) scanLine(i int, trimmed string) error {
	if trimmed == checklistEnd {
		if m.end != -1 {
			return fmt.Errorf("%w: %s appears twice", errBrokenChecklistMarker, checklistEnd)
		}
		m.end = i
		return nil
	}
	if !strings.HasPrefix(trimmed, checklistStartPrefix) || !strings.HasSuffix(trimmed, commentEnd) {
		return nil
	}
	attrs := strings.TrimSuffix(strings.TrimPrefix(trimmed, checklistStartPrefix), commentEnd)
	if attrs != "" && !strings.HasPrefix(attrs, " ") {
		return nil
	}
	if m.start != -1 {
		return fmt.Errorf("%w: the start marker appears twice", errBrokenChecklistMarker)
	}
	m.start = i
	m.parseAttrs(attrs)
	return nil
}

func (m *checklistMarkers) validate() error {
	switch {
	case m.start == -1 && m.end == -1:
		return ErrNoChecklistMarker
	case m.start == -1:
		return fmt.Errorf("%w: the start marker is missing", errBrokenChecklistMarker)
	case m.end == -1:
		return fmt.Errorf("%w: %s is missing", errBrokenChecklistMarker, checklistEnd)
	case m.end < m.start:
		return fmt.Errorf("%w: %s comes before the start marker", errBrokenChecklistMarker, checklistEnd)
	}
	return nil
}

func (m *checklistMarkers) parseAttrs(attrs string) {
	for attr := range strings.FieldsSeq(attrs) {
		v, ok := strings.CutPrefix(attr, "lang=")
		if !ok {
			continue
		}
		if _, ok := statusLabels[v]; ok {
			m.lang = v
			continue
		}
		m.unknownLang = v
	}
}

// replaceChecklist returns src with the lines between the markers replaced with the table
// built by render for the language of the markers.
func replaceChecklist(src []byte, render func(lang string) string) ([]byte, *checklistMarkers, error) {
	lines := strings.SplitAfter(string(src), "\n")
	m, err := findMarkers(lines)
	if err != nil {
		return nil, nil, err
	}
	body := "\n" + render(m.lang) + "\n"
	out := slices.Concat(lines[:m.start+1], []string{body}, lines[m.end:])
	if !strings.HasSuffix(lines[m.start], "\n") {
		out[m.start] += "\n"
	}
	return []byte(strings.Join(out, "")), m, nil
}
