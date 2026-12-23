package serve_test

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// The browser tests of the panel showing a task's documents.

const (
	panelInterval   = 100 * time.Millisecond
	panelCantUpdate = "Can't update the documents from saki serve"
	restartedText   = "saki serve was restarted. Reload the page."
)

// panelState is what the tests check of the panel.
type panelState struct {
	Open        bool     `json:"open"`
	Name        string   `json:"name"`
	Docs        []string `json:"docs"`
	Shown       string   `json:"shown"`
	Body        string   `json:"body"`
	Status      *string  `json:"status"`
	URLTask     *string  `json:"urlTask"`
	URLDoc      *string  `json:"urlDoc"`
	URLQuery    *string  `json:"urlQuery"`
	Highlighted []string `json:"highlighted"`
	// WindowScrolls is true when the window itself can scroll.
	WindowScrolls bool `json:"windowScrolls"`
	// SameBody is true while the first element of the body is the one marked by markBody.
	SameBody bool `json:"sameBody"`
}

const panelStateJS = `(() => {
  const el = (id) => document.getElementById(id);
  const status = el("doc-status");
  const url = new URL(location.href);
  const body = el("doc-body");
  return {
    open: !el("doc-panel").hidden,
    name: el("doc-name").textContent,
    docs: el("doc-select").hidden ? [] : [...el("doc-select").options].map((o) => o.textContent),
    shown: el("doc-select").value,
    body: body.innerText.trim(),
    status: status.hidden ? null : status.textContent,
    urlTask: url.searchParams.get("task"),
    urlDoc: url.searchParams.get("doc"),
    urlQuery: url.searchParams.get("q"),
    highlighted: [...document.querySelectorAll("#task-rows tr.doc-shown")].map((tr) => tr.dataset.dir),
    windowScrolls: document.scrollingElement.scrollHeight > document.scrollingElement.clientHeight,
    sameBody: window.sakiTestBody !== undefined && body.firstElementChild === window.sakiTestBody,
  };
})()`

// panelServer serves the task list with a handler which a test can replace, to restart saki
// serve or make it fail, and can hold the requests of a path.
type panelServer struct {
	mu   sync.Mutex
	h    http.Handler
	hold map[string]chan struct{}
}

func (s *panelServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	h := s.h
	release := s.hold[r.URL.Path]
	s.mu.Unlock()
	if release != nil {
		<-release
	}
	h.ServeHTTP(w, r)
}

func (s *panelServer) setHandler(h http.Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.h = h
}

// holdPath makes the requests of the path wait until the returned function is called.
func (s *panelServer) holdPath(path string) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hold == nil {
		s.hold = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	s.hold[path] = ch
	return func() {
		s.mu.Lock()
		delete(s.hold, path)
		s.mu.Unlock()
		close(ch)
	}
}

type panelPage struct {
	*browserPage

	srv      *panelServer
	base     string
	tasksDir string
}

// panelTasks writes the tasks of the panel tests: alpha with three documents linking to each
// other and to beta, beta with one, and filler tasks with long descriptions after them.
func panelTasks(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	writeBrowserTask(t, dir, "alpha", "name: Alpha\n")
	writePanelDoc(t, dir, "alpha", "README.md", "# Alpha main\n\nSee [details](details.md) and [beta](../beta/README.md).\n\n"+
		"[web](https://example.com) <b>raw</b>\n")
	writePanelDoc(t, dir, "alpha", "details.md", "# Alpha details\n")
	writePanelDoc(t, dir, "alpha", "pr-explanation.md", "# Alpha PR\n")
	writeBrowserTask(t, dir, "beta", "name: Beta\n")
	writePanelDoc(t, dir, "beta", "README.md", "# Beta main\n")
	long := strings.Repeat("a long description which wraps in the half of the page ", 6)
	for i := 1; i <= 40; i++ {
		writeBrowserTask(t, dir, fmt.Sprintf("filler%02d", i), fmt.Sprintf("name: filler%02d\ndescription: %s\n", i, long))
	}
	return dir
}

// writePanelDoc writes a document, under a hidden name first so that the page never reads it
// half written.
func writePanelDoc(t *testing.T, tasksDir, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(tasksDir, dir), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(tasksDir, dir, "."+name+".tmp")
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(tasksDir, dir, name)); err != nil {
		t.Fatal(err)
	}
}

// openPanel serves the panel tasks with the automatic update on, and opens the page with the
// query in a new tab.
func openPanel(t, top *testing.T, b *testBrowser, query string) *panelPage {
	t.Helper()
	dir := panelTasks(t)
	s := &panelServer{h: reloadHandler(dir, "first", panelInterval)}
	srv := httptest.NewServer(s)
	top.Cleanup(srv.Close)
	p := b.openTab(t)
	p.do(chromedp.EmulateViewport(1200, 800))
	p.navigate(srv.URL + "/" + query)
	return &panelPage{browserPage: p, srv: s, base: srv.URL, tasksDir: dir}
}

func (p *panelPage) panel() *panelState {
	p.t.Helper()
	s, err := chromedp.Run(p.ctx, chromedp.Evaluate[*panelState](panelStateJS))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

// waitPanel waits until the panel satisfies cond, and fails the test with label if it doesn't.
func (p *panelPage) waitPanel(label string, cond func(*panelState) bool) *panelState {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		s := p.panel()
		if cond(s) {
			return s
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: the panel is %+v", label, s)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (p *panelPage) clickDocs(dir string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.querySelector('tr[data-dir=%s] .docs-button').click()`, jsString(dir)))
}

// chooseDoc chooses the document in the selectbox.
func (p *panelPage) chooseDoc(name string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`(() => {
  const select = document.getElementById("doc-select");
  select.value = %s;
  select.dispatchEvent(new Event("change", { bubbles: true }));
})()`, jsString(name)))
}

func (p *panelPage) clickLink(text string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`[...document.querySelectorAll("#doc-body a")].find((a) => a.textContent === %s).click()`, jsString(text)))
}

// markBody marks the first element of the body, to tell whether it's replaced.
func (p *panelPage) markBody() {
	p.t.Helper()
	p.eval(`window.sakiTestBody = document.getElementById("doc-body").firstElementChild`)
}

// anchorRow is the row the test of the list's position clicks.
const anchorRow = "filler30"

// anchorTop returns the top of anchorRow in the viewport.
func (p *panelPage) anchorTop() float64 {
	p.t.Helper()
	top, err := chromedp.Run(p.ctx, chromedp.Evaluate[float64](fmt.Sprintf(
		`document.querySelector('tr[data-dir=%s]').getBoundingClientRect().top`, jsString(anchorRow))))
	if err != nil {
		p.t.Fatal(err)
	}
	return top
}

func shows(text string) func(*panelState) bool {
	return func(s *panelState) bool { return strings.Contains(s.Body, text) }
}

func TestBrowserPanel(t *testing.T) { //nolint:funlen,maintidx,gocognit,gocyclo,cyclop // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("the docs button opens the panel", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?q=a")
		p.clickDocs("alpha")
		s := p.waitPanel("opened", shows("Alpha main"))
		if !s.Open || s.Name != "Alpha" || s.Shown != "README.md" || s.WindowScrolls ||
			strings.Join(s.Docs, ",") != "README.md,details.md,pr-explanation.md" ||
			strings.Join(s.Highlighted, ",") != "alpha" ||
			s.URLTask == nil || *s.URLTask != "alpha" || s.URLDoc != nil ||
			s.URLQuery == nil || *s.URLQuery != "a" {
			t.Errorf("unexpected panel: %+v", s)
		}
		if !strings.Contains(s.Body, "<b>raw</b>") {
			t.Errorf("raw HTML isn't shown as text: %q", s.Body)
		}

		p.chooseDoc("details.md")
		s = p.waitPanel("chosen", shows("Alpha details"))
		if s.Shown != "details.md" || s.URLDoc == nil || *s.URLDoc != "details.md" {
			t.Errorf("unexpected panel after choosing a document: %+v", s)
		}

		p.clickDocs("beta")
		s = p.waitPanel("another task", shows("Beta main"))
		if s.Name != "Beta" || strings.Join(s.Highlighted, ",") != "beta" || s.URLDoc != nil {
			t.Errorf("unexpected panel for another task: %+v", s)
		}

		p.click("doc-close")
		s = p.panel()
		if s.Open || len(s.Highlighted) != 0 || s.URLTask != nil || s.URLDoc != nil {
			t.Errorf("unexpected panel after closing: %+v", s)
		}
	})

	t.Run("links", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.clickLink("details")
		s := p.waitPanel("same task", shows("Alpha details"))
		if s.Shown != "details.md" || *s.URLTask != "alpha" {
			t.Errorf("unexpected panel: %+v", s)
		}
		p.chooseDoc("README.md")
		p.waitPanel("back", shows("Alpha main"))
		p.clickLink("beta")
		s = p.waitPanel("another task", shows("Beta main"))
		if *s.URLTask != "beta" || strings.Join(s.Highlighted, ",") != "beta" {
			t.Errorf("unexpected panel: %+v", s)
		}
	})

	t.Run("the URL restores the panel", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha&doc=details.md")
		s := p.waitPanel("restored", shows("Alpha details"))
		if s.Shown != "details.md" || strings.Join(s.Highlighted, ",") != "alpha" {
			t.Errorf("unexpected panel: %+v", s)
		}
		p.navigate(p.base + "/?task=alpha&doc=missing.md")
		s = p.waitPanel("a missing document", shows("Alpha main"))
		if s.URLDoc != nil {
			t.Errorf("doc is left in the URL: %+v", s)
		}
		p.navigate(p.base + "/?task=unknown")
		s = p.waitPanel("unknown task", shows("unknown isn't found"))
		if len(s.Docs) != 0 {
			t.Errorf("documents are shown: %+v", s)
		}
	})

	t.Run("Escape closes the panel unless typing", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.eval(`document.getElementById("search").focus()`)
		p.do(chromedp.KeyEvent("\x1b"))
		if !p.panel().Open {
			t.Fatal("Escape in the search box closed the panel")
		}
		p.eval(`document.activeElement.blur()`)
		p.do(chromedp.KeyEvent("\x1b"))
		if p.panel().Open {
			t.Error("Escape didn't close the panel")
		}
	})

	t.Run("the automatic update", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.markBody()
		// A change of another task doesn't replace the body.
		writePanelDoc(t, p.tasksDir, "beta", "details.md", "# Beta details\n")
		time.Sleep(5 * panelInterval)
		if s := p.panel(); !s.SameBody {
			t.Errorf("the body was replaced by a change of another task: %+v", s)
		}
		writePanelDoc(t, p.tasksDir, "alpha", "README.md", "# Alpha updated\n")
		p.waitPanel("updated", shows("Alpha updated"))

		// A removed document shows the first one.
		p.chooseDoc("pr-explanation.md")
		p.waitPanel("chosen", shows("Alpha PR"))
		if err := os.Remove(filepath.Join(p.tasksDir, "alpha", "pr-explanation.md")); err != nil {
			t.Fatal(err)
		}
		s := p.waitPanel("removed", shows("Alpha updated"))
		if s.URLDoc != nil || strings.Join(s.Docs, ",") != "README.md,details.md" {
			t.Errorf("unexpected panel: %+v", s)
		}

		// A renamed task isn't found.
		if err := os.Rename(filepath.Join(p.tasksDir, "alpha"), filepath.Join(p.tasksDir, "gamma")); err != nil {
			t.Fatal(err)
		}
		s = p.waitPanel("renamed", shows("alpha isn't found"))
		if len(s.Docs) != 0 {
			t.Errorf("documents are left: %+v", s)
		}
	})

	t.Run("a document added before the shown one doesn't take the panel", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=epsilon")
		writeBrowserTask(t, p.tasksDir, "epsilon", "name: Epsilon\n")
		writePanelDoc(t, p.tasksDir, "epsilon", "details.md", "# Epsilon details\n")
		p.waitPanel("details", shows("Epsilon details"))
		p.markBody()
		writePanelDoc(t, p.tasksDir, "epsilon", "README.md", "# Epsilon main\n")
		p.waitPanel("added", func(s *panelState) bool { return len(s.Docs) == 2 })
		time.Sleep(5 * panelInterval)
		s := p.panel()
		if !s.SameBody || s.Shown != "details.md" || s.URLDoc == nil || *s.URLDoc != "details.md" {
			t.Errorf("the panel left details.md: %+v", s)
		}
	})

	t.Run("documents created after all were removed show the first one", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=zeta")
		writeBrowserTask(t, p.tasksDir, "zeta", "name: Zeta\n")
		writePanelDoc(t, p.tasksDir, "zeta", "details.md", "# Zeta details\n")
		p.waitPanel("details", shows("Zeta details"))
		// An update of the shown document makes the panel keep it as the shown one.
		writePanelDoc(t, p.tasksDir, "zeta", "details.md", "# Zeta details 2\n")
		p.waitPanel("updated", shows("Zeta details 2"))
		if err := os.Remove(filepath.Join(p.tasksDir, "zeta", "details.md")); err != nil {
			t.Fatal(err)
		}
		p.waitPanel("no document", shows("zeta has no document"))
		// Both documents appear in one check.
		release := p.srv.holdPath("/fingerprint")
		writePanelDoc(t, p.tasksDir, "zeta", "README.md", "# Zeta main\n")
		writePanelDoc(t, p.tasksDir, "zeta", "details.md", "# Zeta details 3\n")
		release()
		s := p.waitPanel("created", shows("Zeta main"))
		if s.URLDoc != nil || s.Shown != "README.md" {
			t.Errorf("unexpected panel: %+v", s)
		}
	})

	t.Run("a task created after the panel opened", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=delta")
		p.waitPanel("not found", shows("delta isn't found"))
		writeBrowserTask(t, p.tasksDir, "delta", "name: Delta\n")
		p.waitPanel("no document", shows("delta has no document"))
		writePanelDoc(t, p.tasksDir, "delta", "README.md", "# Delta main\n")
		p.waitPanel("created", shows("Delta main"))
	})

	t.Run("saki serve can't be reached", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		good := p.srv.h
		p.srv.setHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		}))
		s := p.waitPanel("unreachable", func(s *panelState) bool { return s.Status != nil && *s.Status == panelCantUpdate })
		if !strings.Contains(s.Body, "Alpha main") {
			t.Errorf("the document isn't kept: %+v", s)
		}
		p.srv.setHandler(good)
		p.waitPanel("reached again", func(s *panelState) bool { return s.Status == nil })
	})

	t.Run("saki serve is restarted", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.srv.setHandler(reloadHandler(p.tasksDir, "second", panelInterval))
		s := p.waitPanel("restarted", func(s *panelState) bool { return s.Status != nil && *s.Status == restartedText })
		if !strings.Contains(s.Body, "Alpha main") {
			t.Errorf("the document isn't kept: %+v", s)
		}
		p.chooseDoc("details.md")
		s = p.panel()
		if s.Body != "" || len(s.Docs) != 0 || *s.Status != restartedText || s.URLDoc == nil || *s.URLDoc != "details.md" {
			t.Errorf("unexpected panel after a document is chosen after the restart: %+v", s)
		}
		p.clickDocs("beta")
		s = p.panel()
		if s.Body != "" || *s.Status != restartedText || *s.URLTask != "beta" || strings.Join(s.Highlighted, ",") != "beta" {
			t.Errorf("unexpected panel after the restart: %+v", s)
		}
	})

	t.Run("restarted while the panel is closed", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		p.srv.setHandler(reloadHandler(p.tasksDir, "second", panelInterval))
		p.clickDocs("alpha")
		s := p.waitPanel("restarted", func(s *panelState) bool { return s.Status != nil && *s.Status == restartedText })
		if s.Body != "" || !s.Open || *s.URLTask != "alpha" {
			t.Errorf("unexpected panel: %+v", s)
		}
	})

	t.Run("a stale response isn't shown", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		release := p.srv.holdPath("/tasks/alpha/docs")
		p.clickDocs("alpha")
		p.clickDocs("beta")
		p.waitPanel("beta", shows("Beta main"))
		release()
		time.Sleep(5 * panelInterval)
		if s := p.panel(); s.Name != "Beta" || !strings.Contains(s.Body, "Beta main") || strings.Join(s.Docs, ",") != "README.md" {
			t.Errorf("the stale response was shown: %+v", s)
		}
	})

	t.Run("the update waits while text in the panel is selected", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.eval(`(() => {
  const range = document.createRange();
  range.selectNodeContents(document.querySelector("#doc-body h1"));
  const sel = document.getSelection();
  sel.removeAllRanges();
  sel.addRange(range);
})()`)
		writePanelDoc(t, p.tasksDir, "alpha", "README.md", "# Alpha updated\n")
		time.Sleep(5 * panelInterval)
		if s := p.panel(); !strings.Contains(s.Body, "Alpha main") {
			t.Errorf("the panel was updated while text was selected: %+v", s)
		}
		p.eval(`document.getSelection().removeAllRanges()`)
		p.waitPanel("updated", shows("Alpha updated"))
	})

	t.Run("the panel's head and the list's head stay", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		writePanelDoc(t, p.tasksDir, "alpha", "README.md", "# Alpha long\n\n"+strings.Repeat("line\n\n", 300))
		p.waitPanel("long", shows("Alpha long"))
		p.setPageSize("all")
		tops, err := chromedp.Run(p.ctx, chromedp.Evaluate[[]float64](`(() => {
  const body = document.getElementById("doc-body");
  body.scrollTop = body.scrollHeight;
  const main = document.getElementById("main");
  main.scrollTop = main.scrollHeight;
  return [
    document.getElementById("doc-close").getBoundingClientRect().top,
    document.querySelector("thead th").getBoundingClientRect().top,
    body.scrollTop,
    main.scrollTop,
  ];
})()`))
		if err != nil {
			t.Fatal(err)
		}
		if tops[0] < 0 || tops[0] > 50 {
			t.Errorf("the close button scrolled away: top = %v", tops[0])
		}
		if tops[1] < -1 || tops[1] > 1 {
			t.Errorf("the list's head isn't at the top: top = %v", tops[1])
		}
		if tops[2] == 0 || tops[3] == 0 {
			t.Errorf("the body or the list didn't scroll: %v", tops)
		}
	})

	t.Run("the list keeps its position", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		p.setPageSize("all")
		p.eval(`document.querySelector('tr[data-dir="filler30"]').scrollIntoView({block: "center"})`)
		before := p.anchorTop()
		p.clickDocs("filler30")
		s := p.waitPanel("opened", shows("filler30 has no document"))
		if s.WindowScrolls {
			t.Error("the window scrolls while the panel is open")
		}
		if after := p.anchorTop(); math.Abs(after-before) > 2 {
			t.Errorf("the row moved from %v to %v when the panel opened", before, after)
		}
		before = p.anchorTop()
		p.click("doc-close")
		if after := p.anchorTop(); math.Abs(after-before) > 2 {
			t.Errorf("the row moved from %v to %v when the panel closed", before, after)
		}
	})
}
