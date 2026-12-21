package serve_test

import (
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/suzuki-shunsuke/saki/pkg/bookmark"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
)

// bookmarkState is what the browser tests of the bookmarks look at.
type bookmarkState struct {
	// Rows are the rows shown, with their bookmark buttons: "<dir>=<label>".
	Rows []string `json:"rows"`
	// Options are the choices of the dropdown, without its heading: "<dir>=<name>".
	Options   []string `json:"options"`
	BoxHidden bool     `json:"boxHidden"`
	PanelTask string   `json:"panelTask"`
	// PanelButton is the label of the panel's bookmark button, empty when it's hidden.
	PanelButton string   `json:"panelButton"`
	Status      string   `json:"status"`
	Toast       string   `json:"toast"`
	Pending     []string `json:"pending"`
}

const bookmarkStateJS = `(() => {
  const panel = document.getElementById("doc-bookmark");
  const toast = document.getElementById("toast");
  return {
    rows: [...document.querySelectorAll("#task-rows tr")].filter((tr) => !tr.classList.contains("paged-out")).map((tr) =>
      tr.dataset.dir + "=" + tr.querySelector(".bookmark-button").textContent),
    options: [...document.getElementById("bookmarks").options].slice(1).map((o) => o.value + "=" + o.textContent),
    boxHidden: document.getElementById("bookmarks-box").classList.contains("hidden"),
    panelTask: new URLSearchParams(location.search).get("task") ?? "",
    panelButton: panel.hidden ? "" : panel.textContent,
    status: document.getElementById("bookmark-status").hidden ? "" : document.getElementById("bookmark-status").textContent,
    toast: toast.hidden ? "" : toast.textContent,
    pending: [...document.querySelectorAll(".bookmark-button[data-pending]")].map((b) => b.id || b.closest("tr").dataset.dir),
  };
})()`

func (p *browserPage) bookmarks() *bookmarkState {
	p.t.Helper()
	s, err := chromedp.Run(p.ctx, chromedp.Evaluate[*bookmarkState](bookmarkStateJS))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

func (p *browserPage) waitBookmarks(label string, cond func(*bookmarkState) bool) {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		s := p.bookmarks()
		if cond(s) {
			return
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: unexpected state: %+v", label, s)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (p *browserPage) clickRowBookmark(dir string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.querySelector('#task-rows tr[data-dir=%s] .bookmark-button').click()`, jsString(dir)))
}

func (p *browserPage) chooseBookmark(dir string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`(() => {
  const s = document.getElementById("bookmarks");
  s.value = %s;
  s.dispatchEvent(new Event("change"));
})()`, jsString(dir)))
}

func joined(v []string) string {
	return strings.Join(v, ",")
}

func TestBrowserBookmarks(t *testing.T) { //nolint:cyclop // one scenario
	t.Parallel()
	b := startBrowser(t)
	tasksDir := filepath.Join(t.TempDir(), "tasks")
	writeBrowserTask(t, tasksDir, "alpha", "name: Alpha\n")
	writeBrowserTask(t, tasksDir, "beta", "name: beta\n")
	path := filepath.Join(t.TempDir(), "bookmarks.yaml")
	srv := httptest.NewServer(serve.NewHandler(slog.New(slog.DiscardHandler), "", tasksDir, nil, nil, nil,
		serve.WithReloadInterval(100*time.Millisecond), serve.WithBookmarks(path, nil)))
	t.Cleanup(srv.Close)

	p := b.openTab(t)
	p.navigate(srv.URL + "/")
	s := p.bookmarks()
	if joined(s.Rows) != "alpha=☆,beta=☆" || !s.BoxHidden || s.PanelButton != "" || s.Status != "" {
		t.Fatalf("initial state: %+v", s)
	}

	// A row's button bookmarks the task, and the dropdown lists it.
	p.clickRowBookmark("beta")
	p.waitBookmarks("bookmark beta", func(s *bookmarkState) bool {
		return joined(s.Rows) == "alpha=☆,beta=★" && joined(s.Options) == "beta=beta" && !s.BoxHidden && len(s.Pending) == 0
	})
	p.clickRowBookmark("alpha")
	p.waitBookmarks("bookmark alpha", func(s *bookmarkState) bool {
		return joined(s.Rows) == "alpha=★,beta=★" && joined(s.Options) == "alpha=Alpha,beta=beta"
	})

	// Choosing a bookmark opens the panel, whose button shows the bookmark.
	p.chooseBookmark("alpha")
	p.waitBookmarks("choose alpha", func(s *bookmarkState) bool {
		return s.PanelTask == "alpha" && s.PanelButton == "★"
	})

	// bookmark:true keeps the bookmarked tasks. Removing the bookmark in the panel updates the
	// row's button and the dropdown at once, and the automatic update removes the row.
	p.typeQuery("bookmark:true")
	p.waitBookmarks("bookmark:true", func(s *bookmarkState) bool { return joined(s.Rows) == "alpha=★,beta=★" })
	p.click("doc-bookmark")
	p.waitBookmarks("remove alpha in the panel", func(s *bookmarkState) bool {
		return s.PanelButton == "☆" && joined(s.Options) == "beta=beta" && joined(s.Rows) == "beta=★"
	})

	// A bookmark made elsewhere shows through the automatic update.
	if _, err := bookmark.NewStore(path).Set(tasksDir, "alpha", true); err != nil {
		t.Fatal(err)
	}
	p.waitBookmarks("bookmarked elsewhere", func(s *bookmarkState) bool {
		return joined(s.Rows) == "alpha=★,beta=★" && joined(s.Options) == "alpha=Alpha,beta=beta" && s.PanelButton == "★"
	})
}

// lateServer serves the handler, and can make the response of a path wait after it's made,
// so that a test can save a bookmark between the making of a page and its arrival.
type lateServer struct {
	h    http.Handler
	mu   sync.Mutex
	late map[string]*lateResponse
}

type lateResponse struct {
	// made is closed when the response is made.
	made    chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *lateServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	l := s.late[r.URL.Path]
	if l != nil && r.Method == http.MethodGet {
		delete(s.late, r.URL.Path)
	} else {
		l = nil
	}
	s.mu.Unlock()
	if l == nil {
		s.h.ServeHTTP(w, r)
		return
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, r)
	close(l.made)
	<-l.release
	maps.Copy(w.Header(), rec.Header())
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

// delay makes the next GET of the path wait after its response is made, until release is
// called. made is closed when the response is made.
func (s *lateServer) delay(t *testing.T, path string) (<-chan struct{}, func()) {
	t.Helper()
	l := &lateResponse{made: make(chan struct{}), release: make(chan struct{})}
	s.mu.Lock()
	if s.late == nil {
		s.late = map[string]*lateResponse{}
	}
	s.late[path] = l
	s.mu.Unlock()
	release := func() { l.once.Do(func() { close(l.release) }) }
	t.Cleanup(release)
	return l.made, release
}

func waitMade(t *testing.T, made <-chan struct{}) {
	t.Helper()
	select {
	case <-made:
	case <-time.After(waitTimeout):
		t.Fatal("the response wasn't made")
	}
}

// TestBrowserBookmarksStale checks that a page or a panel made before a bookmark was saved
// doesn't bring back the state before the save when it arrives after.
func TestBrowserBookmarksStale(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	start := func(t *testing.T, interval time.Duration) (*browserPage, *lateServer, string) {
		t.Helper()
		tasksDir := filepath.Join(t.TempDir(), "tasks")
		writeBrowserTask(t, tasksDir, "alpha", "name: Alpha\n")
		writeBrowserTask(t, tasksDir, "beta", "name: beta\n")
		path := filepath.Join(t.TempDir(), "bookmarks.yaml")
		ls := &lateServer{h: serve.NewHandler(slog.New(slog.DiscardHandler), "", tasksDir, nil, nil, nil,
			serve.WithReloadInterval(interval), serve.WithBookmarks(path, nil))}
		srv := httptest.NewServer(ls)
		t.Cleanup(srv.Close)
		p := b.openTab(t)
		p.navigate(srv.URL + "/")
		return p, ls, tasksDir
	}

	t.Run("a search made before the save", func(t *testing.T) {
		t.Parallel()
		p, ls, _ := start(t, 0)
		made, release := ls.delay(t, "/")
		p.typeInto("search", "a")
		waitMade(t, made)
		p.clickRowBookmark("alpha")
		p.waitBookmarks("saved", func(s *bookmarkState) bool {
			return joined(s.Rows) == "alpha=★,beta=☆" && joined(s.Options) == "alpha=Alpha" && len(s.Pending) == 0
		})
		release()
		p.waitSearched()
		// The page made before the save is got again, so the rows of the query keep the star.
		time.Sleep(300 * time.Millisecond)
		s := p.bookmarks()
		if joined(s.Rows) != "alpha=★,beta=☆" || joined(s.Options) != "alpha=Alpha" {
			t.Errorf("unexpected state: %+v", s)
		}
	})

	t.Run("a panel made before the save", func(t *testing.T) {
		t.Parallel()
		p, ls, tasksDir := start(t, 100*time.Millisecond)
		p.openDocs("alpha")
		p.waitBookmarks("opened", func(s *bookmarkState) bool { return s.PanelButton == "☆" })
		// A change of the tasks directory makes the panel get the documents again.
		made, release := ls.delay(t, "/tasks/alpha/docs")
		writeBrowserTask(t, tasksDir, "gamma", "name: gamma\n")
		waitMade(t, made)
		p.clickRowBookmark("alpha")
		p.waitBookmarks("saved", func(s *bookmarkState) bool {
			return s.PanelButton == "★" && len(s.Pending) == 0
		})
		// Every label the button shows from now on is recorded, as a wrong one would be fixed by
		// the next check.
		p.eval(`(() => {
  const b = document.getElementById("doc-bookmark");
  window.sakiTestLabels = [];
  new MutationObserver(() => window.sakiTestLabels.push(b.hidden ? "" : b.textContent)).observe(b, { childList: true, characterData: true, subtree: true, attributes: true });
})()`)
		release()
		time.Sleep(500 * time.Millisecond)
		labels, err := chromedp.Run(p.ctx, chromedp.Evaluate[[]string]("window.sakiTestLabels"))
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range labels {
			if l != "★" {
				t.Errorf("the panel's button showed %q after the save: %v", l, labels)
				break
			}
		}
		if s := p.bookmarks(); s.PanelButton != "★" {
			t.Errorf("unexpected state: %+v", s)
		}
	})
}

// openDocs opens the task in the panel with its docs button.
func (p *browserPage) openDocs(dir string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.querySelector('#task-rows tr[data-dir=%s] .docs-button').click()`, jsString(dir)))
}
