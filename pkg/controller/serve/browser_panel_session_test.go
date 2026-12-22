package serve_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// The browser tests of the parent and open buttons of the panel, which open the Claude Code
// sessions of the task shown as the buttons of its row do.

// panelSessionTasks writes the tasks of the tests: dir-a with parent_session, and dir-n
// without it.
func panelSessionTasks(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	writeBrowserTask(t, dir, "dir-a", "name: Task A\nparent_session: pa\n")
	writeBrowserTask(t, dir, "dir-n", "name: Task N\n")
	return dir
}

// panelButton is what the test checks of a parent or open button of the panel.
type panelButton struct {
	Shown    bool   `json:"shown"`
	Label    string `json:"label"`
	Disabled bool   `json:"disabled"`
	Title    string `json:"title"`
}

// panelButtons returns the parent and open buttons of the panel, keyed by parent and open.
func (p *requestPage) panelButtons() map[string]panelButton {
	p.t.Helper()
	m, err := chromedp.Run(p.ctx, chromedp.Evaluate[map[string]panelButton](`(() => Object.fromEntries(["parent", "open"].map((kind) => {
  const b = document.getElementById("doc-" + kind);
  return [kind, { shown: getComputedStyle(b).display !== "none", label: b.textContent, disabled: b.disabled, title: b.title }];
})))()`))
	if err != nil {
		p.t.Fatal(err)
	}
	return m
}

// waitPanelButtons waits until the buttons of the panel satisfy cond, and fails the test with
// label if they don't.
func (p *requestPage) waitPanelButtons(label string, cond func(map[string]panelButton) bool) map[string]panelButton {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		m := p.panelButtons()
		if cond(m) {
			return m
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: the buttons of the panel are %+v", label, m)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (p *requestPage) clickPanel(kind string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.getElementById("doc-%s").click()`, kind))
}

func shownButtons(m map[string]panelButton) bool {
	return m["parent"].Shown && m["open"].Shown
}

func TestBrowserPanelSessionButtons(t *testing.T) { //nolint:funlen,cyclop,gocognit // one scenario per subtest
	t.Parallel()
	e := &requestEnv{b: startBrowser(t), top: t, tasksDir: panelSessionTasks(t)}

	for _, kind := range []string{"parent", "open"} {
		path := "/" + kind
		t.Run(kind+": opens the session of the task shown", func(t *testing.T) {
			t.Parallel()
			p := e.openAt(t, "?task=dir-a")
			m := p.waitPanelButtons("the panel is opened", shownButtons)
			if m[kind].Label != kind || m[kind].Disabled {
				t.Fatalf("the button is %+v, want %s enabled", m[kind], kind)
			}
			r := held(result("focused", "Done A"))
			p.fake.reply(path, r)
			p.clearToast()
			before := p.state().FetchCount
			p.clickPanel(kind)
			<-r.received
			m = p.panelButtons()
			if m[kind].Label != "Opening..." || !m[kind].Disabled {
				t.Errorf("the button is %+v while waiting, want Opening... disabled", m[kind])
			}
			// The button can't be clicked again.
			p.clickPanel(kind)
			if got := p.state().FetchCount; got != before+1 {
				t.Errorf("fetch is called %d times, want 1", got-before)
			}
			// The button of the row isn't linked to the panel's.
			if got := p.state().Buttons["dir-a/"+kind]; got != kind {
				t.Errorf("the button of the row is %q while the panel's waits, want %q", got, kind)
			}
			close(r.release)
			if got := p.waitToast(); got != "Done A" {
				t.Errorf("toast = %q, want Done A", got)
			}
			p.waitPanelButtons("after the reply", func(m map[string]panelButton) bool {
				return m[kind].Label == kind && !m[kind].Disabled
			})
			p.checkRequests("requests", fakeRequest{Path: path, Body: taskBody("dir-a")})
		})

		t.Run(kind+": the request fails", func(t *testing.T) {
			t.Parallel()
			p := e.openAt(t, "?task=dir-a")
			p.waitPanelButtons("the panel is opened", shownButtons)
			p.fake.reply(path, &fakeReply{cut: true})
			p.clearToast()
			p.clickPanel(kind)
			if got := p.waitToast(); !strings.HasPrefix(got, failedRequest) {
				t.Errorf("toast = %q, want the error of the fetch", got)
			}
			p.waitPanelButtons("after the failure", func(m map[string]panelButton) bool {
				return m[kind].Label == kind && !m[kind].Disabled
			})
		})
	}

	t.Run("a task without parent_session", func(t *testing.T) {
		t.Parallel()
		p := e.openAt(t, "?task=dir-n")
		m := p.waitPanelButtons("the panel is opened", shownButtons)
		if !m["parent"].Disabled || m["parent"].Title != "This task has no parent_session" {
			t.Errorf("parent is %+v, want disabled with the title of no parent_session", m["parent"])
		}
		if m["open"].Disabled {
			t.Errorf("open is disabled")
		}
		p.fake.reply("/open", result("started", "Started N"))
		p.clearToast()
		p.clickPanel("open")
		if got := p.waitToast(); got != "Started N" {
			t.Errorf("toast = %q, want Started N", got)
		}
		p.checkRequests("requests", fakeRequest{Path: "/open", Body: taskBody("dir-n")})
	})

	t.Run("a task which isn't found", func(t *testing.T) {
		t.Parallel()
		p := e.openAt(t, "?task=unknown")
		deadline := time.Now().Add(waitTimeout)
		for {
			body, err := chromedp.Run(p.ctx, chromedp.Evaluate[string](`document.getElementById("doc-body").innerText`))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(body, "unknown isn't found") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the panel shows %q, want unknown isn't found", body)
			}
			time.Sleep(50 * time.Millisecond)
		}
		m := p.panelButtons()
		if m["parent"].Shown || m["open"].Shown {
			t.Errorf("the buttons are shown for a task which isn't found: %+v", m)
		}
	})

	t.Run("switching the task while waiting, and closing the panel", func(t *testing.T) {
		t.Parallel()
		p := e.openAt(t, "?task=dir-a")
		p.waitPanelButtons("the panel is opened", shownButtons)
		r := held(result("focused", "Done A"))
		p.fake.reply("/open", r)
		p.clearToast()
		p.clickPanel("open")
		<-r.received
		p.eval(`document.querySelector('tr[data-dir="dir-n"] .docs-button').click()`)
		m := p.waitPanelButtons("switched to dir-n", func(m map[string]panelButton) bool {
			return m["parent"].Disabled && m["parent"].Title == "This task has no parent_session"
		})
		if m["open"].Label != "Opening..." || !m["open"].Disabled {
			t.Errorf("open is %+v after switching while waiting, want Opening... disabled", m["open"])
		}
		close(r.release)
		if got := p.waitToast(); got != "Done A" {
			t.Errorf("toast = %q, want Done A", got)
		}
		p.waitPanelButtons("after the reply", func(m map[string]panelButton) bool {
			return m["open"].Label == "open" && !m["open"].Disabled
		})
		p.checkRequests("requests", fakeRequest{Path: "/open", Body: taskBody("dir-a")})
		// open now sends the task shown.
		p.fake.reply("/open", result("focused", "Done N"))
		p.clearToast()
		p.clickPanel("open")
		if got := p.waitToast(); got != "Done N" {
			t.Errorf("toast = %q, want Done N", got)
		}
		p.checkRequests("requests after switching", fakeRequest{Path: "/open", Body: taskBody("dir-n")})

		p.click("doc-close")
		p.waitPanelButtons("the panel is closed", func(m map[string]panelButton) bool {
			return !m["parent"].Shown && !m["open"].Shown
		})
	})
}
