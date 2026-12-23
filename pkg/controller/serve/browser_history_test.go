package serve_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// The browser tests of going back and forward through the tasks shown in the panel.

func (p *panelPage) number(expression string) float64 {
	p.t.Helper()
	v, err := chromedp.Run(p.ctx, chromedp.Evaluate[float64](expression))
	if err != nil {
		p.t.Fatal(err)
	}
	return v
}

func (p *panelPage) historyLen() int {
	p.t.Helper()
	return int(p.number("history.length"))
}

// checkAdded fails the test unless the action adds want history entries.
func (p *panelPage) checkAdded(label string, want int, action func()) {
	p.t.Helper()
	before := p.historyLen()
	action()
	if got := p.historyLen() - before; got != want {
		p.t.Errorf("%s: want %d history entries added, got %d", label, want, got)
	}
}

func (p *panelPage) goHistory(delta int) {
	p.t.Helper()
	p.eval(fmt.Sprintf("history.go(%d)", delta))
}

// openTask opens the task as choosing it in the dropdown of the bookmarks does.
func (p *panelPage) openTask(dir string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.dispatchEvent(new CustomEvent("saki:open-task", { detail: { task: %s } }))`, jsString(dir)))
}

func closed(s *panelState) bool {
	return !s.Open && s.URLTask == nil && s.URLDoc == nil && len(s.Highlighted) == 0
}

// showsTask reports whether the panel shows the text, and the URL and the highlighted row are
// those of the task and the document (empty for the first one).
func showsTask(task, doc, text string) func(*panelState) bool {
	return func(s *panelState) bool {
		urlDoc := ""
		if s.URLDoc != nil {
			urlDoc = *s.URLDoc
		}
		return s.Open && shows(text)(s) && s.URLTask != nil && *s.URLTask == task && urlDoc == doc &&
			len(s.Highlighted) == 1 && s.Highlighted[0] == task
	}
}

// rowTop returns the top of the row in the viewport.
func (p *panelPage) rowTop(dir string) float64 {
	p.t.Helper()
	return p.number(fmt.Sprintf(`document.querySelector('tr[data-dir=%s]').getBoundingClientRect().top`, jsString(dir)))
}

// scrollToTop scrolls the window so that the row is the first one starting on the screen, and
// returns the top of the row.
func (p *panelPage) scrollToTop(dir string) float64 {
	p.t.Helper()
	p.eval(fmt.Sprintf(`window.scrollBy(0, document.querySelector('tr[data-dir=%s]').getBoundingClientRect().top - 5)`, jsString(dir)))
	return p.rowTop(dir)
}

func TestBrowserHistory(t *testing.T) { //nolint:funlen,maintidx,cyclop // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("back and forward through the tasks", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		p.checkAdded("the docs button", 1, func() {
			p.clickDocs("alpha")
			p.waitPanel("alpha", showsTask("alpha", "", "Alpha main"))
		})
		p.checkAdded("a link to another task", 1, func() {
			p.clickLink("beta")
			p.waitPanel("beta", showsTask("beta", "", "Beta main"))
		})
		p.checkAdded("a bookmark", 1, func() {
			p.openTask("alpha")
			p.waitPanel("alpha again", showsTask("alpha", "", "Alpha main"))
		})
		p.checkAdded("going back and forward", 0, func() {
			p.goHistory(-1)
			p.waitPanel("back to beta", showsTask("beta", "", "Beta main"))
			p.goHistory(-1)
			p.waitPanel("back to alpha", showsTask("alpha", "", "Alpha main"))
			p.goHistory(-1)
			p.waitPanel("back to the list", closed)
			p.goHistory(1)
			p.waitPanel("forward to alpha", showsTask("alpha", "", "Alpha main"))
			p.goHistory(1)
			p.waitPanel("forward to beta", showsTask("beta", "", "Beta main"))
		})
	})

	t.Run("closing the panel is an entry", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.checkAdded("the close button", 1, func() { p.click("doc-close") })
		p.waitPanel("closed", closed)
		p.goHistory(-1)
		p.waitPanel("back", showsTask("alpha", "", "Alpha main"))
		// The new entry replaces the one gone back from.
		p.checkAdded("Escape", 0, func() { p.do(chromedp.KeyEvent("\x1b")) })
		p.waitPanel("closed with Escape", closed)
		p.goHistory(-1)
		p.waitPanel("back after Escape", showsTask("alpha", "", "Alpha main"))
	})

	t.Run("documents of a task aren't entries", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.checkAdded("documents", 0, func() {
			p.waitPanel("opened", shows("Alpha main"))
			p.chooseDoc("pr-explanation.md")
			p.waitPanel("chosen", shows("Alpha PR"))
			p.chooseDoc("README.md")
			p.waitPanel("first document", shows("Alpha main"))
			p.clickLink("details")
			p.waitPanel("link", shows("Alpha details"))
			p.clickDocs("alpha")
		})
		p.clickDocs("beta")
		p.waitPanel("beta", shows("Beta main"))
		p.goHistory(-1)
		s := p.waitPanel("back", showsTask("alpha", "details.md", "Alpha details"))
		if s.Shown != "details.md" {
			t.Errorf("the document shown is %q", s.Shown)
		}
	})

	t.Run("another entry of the same task", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha&doc=details.md")
		p.waitPanel("details", shows("Alpha details"))
		p.clickDocs("beta")
		p.waitPanel("beta", shows("Beta main"))
		p.clickDocs("alpha")
		p.waitPanel("main", shows("Alpha main"))
		p.goHistory(-2)
		p.waitPanel("to details", showsTask("alpha", "details.md", "Alpha details"))
		p.goHistory(2)
		p.waitPanel("to main", showsTask("alpha", "", "Alpha main"))

		// While the documents are being got, the document of the entry is shown after them.
		p.goHistory(-1)
		p.waitPanel("beta again", shows("Beta main"))
		release := sync.OnceFunc(p.srv.holdPath("/tasks/alpha/docs"))
		defer release()
		p.goHistory(1)
		p.waitPanel("loading", func(s *panelState) bool { return s.Name == "alpha" && len(s.Docs) == 0 })
		p.goHistory(-2)
		p.waitPanel("loading details", func(s *panelState) bool { return s.URLDoc != nil && *s.URLDoc == "details.md" })
		release()
		p.waitPanel("loaded details", showsTask("alpha", "details.md", "Alpha details"))
	})

	t.Run("a task which doesn't exist anymore", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha&doc=details.md")
		p.waitPanel("details", shows("Alpha details"))
		p.clickDocs("beta")
		p.waitPanel("beta", shows("Beta main"))
		p.clickDocs("alpha")
		p.waitPanel("main", shows("Alpha main"))
		if err := os.RemoveAll(filepath.Join(p.tasksDir, "alpha")); err != nil {
			t.Fatal(err)
		}
		p.waitPanel("removed", shows("alpha isn't found"))
		p.goHistory(-2)
		p.waitPanel("another entry of it", func(s *panelState) bool {
			return shows("alpha isn't found")(s) && s.URLDoc != nil && *s.URLDoc == "details.md"
		})
		p.goHistory(1)
		p.waitPanel("beta after it", showsTask("beta", "", "Beta main"))
	})

	t.Run("the list isn't changed", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.setPageSize("10")
		p.typeQuery("filler")
		p.click("page-next")
		p.openTask("beta")
		p.waitPanel("beta", shows("Beta main"))
		p.typeQuery("name")
		p.typeQuery("fill")
		p.click("page-next")
		p.click("page-next")
		want := p.state().Order
		p.goHistory(-1)
		p.waitPanel("back", func(s *panelState) bool {
			return shows("Alpha main")(s) && *s.URLTask == "alpha" && s.URLQuery != nil && *s.URLQuery == "fill"
		})
		s := p.state()
		if s.Query != "fill" || s.URLPage == nil || *s.URLPage != "3" || fmt.Sprint(s.Order) != fmt.Sprint(want) {
			t.Errorf("the list was changed: %+v", s)
		}
	})

	t.Run("the list keeps its position", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		// The rows wrap differently with the panel open only in a wide window.
		p.do(chromedp.EmulateViewport(1920, 800))
		p.setPageSize("all")
		check := func(label, row string, want float64) {
			t.Helper()
			if got := p.rowTop(row); math.Abs(got-want) > 1 {
				t.Errorf("%s: %s moved from %v to %v", label, row, want, got)
			}
		}
		// The browser would restore the position of an entry after popstate.
		settle := func() { time.Sleep(300 * time.Millisecond) }

		top := p.scrollToTop("filler20")
		p.openTask("alpha")
		p.waitPanel("a bookmark above the screen", shows("Alpha main"))
		check("a bookmark above the screen", "filler20", top)
		p.goHistory(-1)
		p.waitPanel("back", closed)
		settle()
		check("back", "filler20", top)

		// The list is scrolled after going back, so that going forward has to keep a position
		// other than the one the list had when the panel was open.
		top = p.scrollToTop("filler10")
		p.goHistory(1)
		p.waitPanel("forward", shows("Alpha main"))
		settle()
		check("forward", "filler10", top)

		p.click("doc-close")
		p.waitPanel("closed", closed)
		top = p.scrollToTop("filler05")
		p.openTask("filler25")
		p.waitPanel("a bookmark below the screen", shows("filler25 has no document"))
		check("a bookmark below the screen", "filler05", top)
	})

	t.Run("reload", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		p.clickDocs("alpha")
		p.waitPanel("alpha", shows("Alpha main"))
		p.clickDocs("beta")
		p.waitPanel("beta", shows("Beta main"))
		p.checkAdded("reload", 0, func() {
			p.do(chromedp.Reload())
			p.waitPanel("reloaded", showsTask("beta", "", "Beta main"))
		})
		p.goHistory(-1)
		p.waitPanel("back", showsTask("alpha", "", "Alpha main"))
		p.goHistory(-1)
		p.waitPanel("the list", closed)
		p.eval("window.scrollTo(0, 1500)")
		time.Sleep(300 * time.Millisecond)
		p.do(chromedp.Reload())
		p.waitScroll(1500)
	})

	t.Run("going back quickly", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha&doc=details.md")
		p.waitPanel("alpha", shows("Alpha details"))
		p.clickDocs("beta")
		p.waitPanel("beta", shows("Beta main"))
		p.clickDocs("filler01")
		p.waitPanel("filler01", shows("filler01 has no document"))
		release := sync.OnceFunc(p.srv.holdPath("/tasks/beta/docs"))
		defer release()
		p.goHistory(-1)
		p.waitPanel("beta loading", func(s *panelState) bool { return s.Name == "beta" })
		p.goHistory(-1)
		p.waitPanel("alpha again", showsTask("alpha", "details.md", "Alpha details"))
		release()
		time.Sleep(300 * time.Millisecond)
		if s := p.panel(); !showsTask("alpha", "details.md", "Alpha details")(s) {
			t.Errorf("a late response changed the panel: %+v", s)
		}
	})

	t.Run("after saki serve was restarted", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha&doc=details.md")
		p.waitPanel("alpha", shows("Alpha details"))
		p.clickDocs("beta")
		p.waitPanel("beta", shows("Beta main"))
		p.clickDocs("alpha")
		p.waitPanel("alpha again", shows("Alpha main"))
		p.srv.setHandler(reloadHandler(p.tasksDir, "second", panelInterval))
		restarted := func(s *panelState) bool { return s.Status != nil && *s.Status == restartedText }
		p.waitPanel("restarted", restarted)
		for _, e := range []struct {
			delta int
			task  string
			doc   string
		}{{-1, "beta", ""}, {-1, "alpha", "details.md"}, {2, "alpha", ""}} {
			p.goHistory(e.delta)
			s := p.waitPanel(fmt.Sprintf("moved to %+v", e), func(s *panelState) bool {
				return s.Name == e.task && showsTask(e.task, e.doc, "")(s)
			})
			if !restarted(s) || s.Body != "" {
				t.Errorf("unexpected panel at %+v: %+v", e, s)
			}
		}
	})
}

// waitScroll waits until the window is scrolled to want.
func (p *panelPage) waitScroll(want float64) {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		got := p.number("window.scrollY")
		if math.Abs(got-want) <= 1 {
			return
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("want the window scrolled to %v, got %v", want, got)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
