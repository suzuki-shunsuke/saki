package serve_test

import (
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
)

// The browser tests of editing the due dates of a project's Checklist in the panel.

// checklistState is what the tests check of the Checklist in the panel.
type checklistState struct {
	// Rows are the rows as "<task>=<due date cell text>", in order.
	Rows []string `json:"rows"`
	// Buttons is the number of the edit buttons, and Disabled that of the disabled ones.
	Buttons  int `json:"buttons"`
	Disabled int `json:"disabled"`
	// Editing is the task whose due date is edited, empty when none.
	Editing string `json:"editing"`
	// Note and Error are the texts of the edit's note and error.
	Note   string `json:"note"`
	Error  string `json:"error"`
	Clear  bool   `json:"clear"`
	Stale  string `json:"stale"`
	Alerts string `json:"alerts"`
	Status string `json:"status"`
	Open   bool   `json:"open"`
}

const checklistStateJS = `(() => {
  const body = document.getElementById("doc-body");
  const editor = body.querySelector(".due-date-editor");
  const status = document.getElementById("doc-status");
  return {
    rows: [...body.querySelectorAll("table[data-checklist] tr[data-task]")].map((tr) => tr.dataset.task + "=" + (tr.cells[1].querySelector("input") ? "<editing>" : tr.cells[1].firstChild?.nodeType === Node.TEXT_NODE ? tr.cells[1].firstChild.textContent.trim() : "")),
    buttons: body.querySelectorAll(".due-date-edit").length,
    disabled: body.querySelectorAll(".due-date-edit:disabled").length,
    editing: editor?.closest("tr")?.dataset.task ?? "",
    note: editor?.querySelector(".due-date-note")?.textContent ?? "",
    error: editor?.querySelector(".due-date-error")?.textContent ?? "",
    clear: editor?.querySelector(".due-date-clear") != null,
    stale: body.querySelector(".checklist-stale")?.textContent ?? "",
    alerts: [...body.querySelectorAll("tr[data-task] > td > .due-date-error")].map((e) => e.textContent).join("\n"),
    status: status.hidden ? "" : status.textContent,
    open: !document.getElementById("doc-panel").hidden,
  };
})()`

type dueDatePage struct {
	*browserPage

	dir string
	srv *panelServer
}

// openDueDate serves the tasks of dueDateTasks with the automatic update on, and opens the
// panel of the project proj.
func openDueDate(t, top *testing.T, b *testBrowser) *dueDatePage {
	t.Helper()
	dir := dueDateTasks(t)
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil,
		serve.WithInstance("first"), serve.WithReloadInterval(panelInterval), serve.WithCacheDir(t.TempDir()))
	ps := &panelServer{h: h}
	srv := httptest.NewServer(ps)
	top.Cleanup(srv.Close)
	p := b.openTab(t)
	p.do(chromedp.EmulateViewport(1200, 800))
	p.navigate(srv.URL + "/?task=proj")
	d := &dueDatePage{browserPage: p, dir: dir, srv: ps}
	d.waitChecklist("opened", func(s *checklistState) bool { return s.Buttons == 3 })
	return d
}

func (p *dueDatePage) checklist() *checklistState {
	p.t.Helper()
	s, err := chromedp.Run(p.ctx, chromedp.Evaluate[*checklistState](checklistStateJS))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

func (p *dueDatePage) waitChecklist(label string, cond func(*checklistState) bool) *checklistState {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		s := p.checklist()
		if cond(s) {
			return s
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: the Checklist is %+v", label, s)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (p *dueDatePage) clickEdit(id string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.querySelector('#doc-body tr[data-task=%s] .due-date-edit').click()`, jsString(id)))
	p.waitChecklist("edit "+id, func(s *checklistState) bool { return s.Editing == id })
}

func (p *dueDatePage) clickEditor(className string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.querySelector('#doc-body .due-date-editor .%s').click()`, className))
}

// setInput sets the value of the date input, as choosing a date in the picker does.
func (p *dueDatePage) setInput(value string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`(() => { const i = document.querySelector("#doc-body .due-date-editor input"); i.value = %s; i.dispatchEvent(new Event("input", { bubbles: true })); })()`, jsString(value)))
}

func (p *dueDatePage) dueDate(id string) string {
	p.t.Helper()
	return readDueDate(p.t, p.dir, id)
}

func TestBrowserDueDate(t *testing.T) { //nolint:funlen,gocognit,cyclop // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("save a due date", func(t *testing.T) {
		t.Parallel()
		p := openDueDate(t, t, b)
		s := p.checklist()
		if strings.Join(s.Rows, ",") != "a=2027-02-01,c=TBD,b=" {
			t.Fatalf("rows = %v", s.Rows)
		}
		p.clickEdit("b")
		p.setInput("2027-01-15")
		p.clickEditor("due-date-save")
		s = p.waitChecklist("saved", func(s *checklistState) bool {
			return s.Editing == "" && strings.Join(s.Rows, ",") == "b=2027-01-15,a=2027-02-01,c=TBD"
		})
		if s.Buttons != 3 || s.Disabled != 0 {
			t.Errorf("the edit buttons after the save: %+v", s)
		}
		if got := p.dueDate("b"); got != "2027-01-15" {
			t.Errorf("due_date of b = %q", got)
		}

		// Enter saves too, and an empty input makes it undecided.
		p.clickEdit("b")
		p.setInput("")
		p.do(chromedp.KeyEvent("\r"))
		p.waitChecklist("cleared", func(s *checklistState) bool {
			return s.Editing == "" && strings.Join(s.Rows, ",") == "a=2027-02-01,c=TBD,b="
		})
		if got := p.dueDate("b"); got != "" {
			t.Errorf("due_date of b = %q", got)
		}
	})

	t.Run("Escape and Cancel discard the edit and keep the panel", func(t *testing.T) {
		t.Parallel()
		p := openDueDate(t, t, b)
		p.clickEdit("a")
		p.setInput("2027-09-09")
		p.do(chromedp.KeyEvent("\x1b"))
		s := p.waitChecklist("escaped", func(s *checklistState) bool { return s.Editing == "" })
		if !s.Open || strings.Join(s.Rows, ",") != "a=2027-02-01,c=TBD,b=" {
			t.Errorf("after Escape: %+v", s)
		}
		p.clickEdit("a")
		p.clickEditor("due-date-cancel")
		p.waitChecklist("cancelled", func(s *checklistState) bool { return s.Editing == "" })
		// Opening another row closes the first without saving it.
		p.clickEdit("a")
		p.setInput("2027-09-09")
		p.clickEdit("b")
		if got := p.dueDate("a"); got != "2027-02-01" {
			t.Errorf("due_date of a = %q", got)
		}
	})

	t.Run("a due date changed elsewhere isn't overwritten", func(t *testing.T) {
		t.Parallel()
		p := openDueDate(t, t, b)
		p.clickEdit("a")
		// Another command changes the due date while it's edited.
		writeTask(t, p.dir, "a", "name: a\ndescription: task a\ntype: implementation\nstatus: draft\nproject: proj\ndue_date: \"2027-03-03\"\n")
		updateProject(t, p.dir, "proj")
		p.setInput("2027-04-04")
		p.clickEditor("due-date-save")
		s := p.waitChecklist("conflict", func(s *checklistState) bool { return s.Editing == "" && s.Alerts != "" })
		if !strings.Contains(s.Alerts, "changed elsewhere") || strings.Join(s.Rows, ",") != "a=2027-03-03,c=TBD,b=" {
			t.Errorf("after the conflict: %+v", s)
		}
		if got := p.dueDate("a"); got != "2027-03-03" {
			t.Errorf("due_date of a = %q", got)
		}
	})

	t.Run("the panel isn't updated while a due date is edited", func(t *testing.T) {
		t.Parallel()
		p := openDueDate(t, t, b)
		p.clickEdit("a")
		writeTask(t, p.dir, "b", "name: b\ndescription: item b\ntype: item\nstatus: not-started\nproject: proj\ndue_date: \"2027-01-01\"\n")
		updateProject(t, p.dir, "proj")
		time.Sleep(10 * panelInterval)
		if s := p.checklist(); s.Editing != "a" || strings.Join(s.Rows, ",") != "a=<editing>,c=TBD,b=" {
			t.Fatalf("the panel was updated during the edit: %+v", s)
		}
		p.clickEditor("due-date-cancel")
		p.waitChecklist("updated after the edit", func(s *checklistState) bool {
			return strings.Join(s.Rows, ",") == "b=2027-01-01,a=2027-02-01,c=TBD"
		})
	})

	t.Run("an automatic update in flight doesn't discard an edit", func(t *testing.T) {
		t.Parallel()
		p := openDueDate(t, t, b)
		release := p.srv.holdPath("/tasks/proj/docs/proj.md")
		writeTask(t, p.dir, "b", "name: b\ndescription: item b\ntype: item\nstatus: not-started\nproject: proj\ndue_date: \"2027-01-01\"\n")
		updateProject(t, p.dir, "proj")
		// Let the automatic update reach the held request of the document.
		time.Sleep(5 * panelInterval)
		p.clickEdit("a")
		release()
		time.Sleep(5 * panelInterval)
		if s := p.checklist(); s.Editing != "a" {
			t.Fatalf("the edit was discarded by the automatic update: %+v", s)
		}
		p.clickEditor("due-date-cancel")
		p.waitChecklist("updated after the edit", func(s *checklistState) bool {
			return strings.Join(s.Rows, ",") == "b=2027-01-01,a=2027-02-01,c=TBD"
		})
	})

	t.Run("a value which isn't a date", func(t *testing.T) {
		t.Parallel()
		p := openDueDate(t, t, b)
		p.clickEdit("c")
		s := p.checklist()
		if !strings.Contains(s.Note, `"TBD" isn't a date`) || !s.Clear {
			t.Errorf("the edit of c: %+v", s)
		}
		// Saving without changing the input keeps the value.
		p.clickEditor("due-date-save")
		p.waitChecklist("unchanged", func(s *checklistState) bool { return s.Editing == "" })
		if got := p.dueDate("c"); got != "TBD" {
			t.Errorf("due_date of c = %q", got)
		}
		p.clickEdit("c")
		p.clickEditor("due-date-clear")
		p.waitChecklist("cleared", func(s *checklistState) bool { return strings.Join(s.Rows, ",") == "a=2027-02-01,b=,c=" })
		if got := p.dueDate("c"); got != "" {
			t.Errorf("due_date of c = %q", got)
		}
	})

	t.Run("an incomplete date isn't saved", func(t *testing.T) {
		t.Parallel()
		p := openDueDate(t, t, b)
		p.clickEdit("b")
		// Typing only the month leaves the date incomplete.
		p.do(chromedp.KeyEvent("03"))
		p.clickEditor("due-date-save")
		s := p.waitChecklist("incomplete", func(s *checklistState) bool { return s.Error != "" })
		if s.Editing != "b" || !strings.Contains(s.Error, "incomplete") {
			t.Errorf("after saving an incomplete date: %+v", s)
		}
		if got := p.dueDate("b"); got != "" {
			t.Errorf("due_date of b = %q", got)
		}
	})

	t.Run("a Checklist out of sync can't be edited", func(t *testing.T) {
		t.Parallel()
		p := openDueDate(t, t, b)
		// task.yaml changed without generating the Checklist again.
		writeTask(t, p.dir, "a", "name: a\ndescription: task a\ntype: implementation\nstatus: draft\nproject: proj\ndue_date: \"2027-03-01\"\n")
		s := p.waitChecklist("stale", func(s *checklistState) bool { return s.Stale != "" })
		if s.Buttons != 0 || !strings.Contains(s.Stale, "saki task update-project proj") {
			t.Errorf("a Checklist out of sync: %+v", s)
		}
	})
}
