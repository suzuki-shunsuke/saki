package serve_test

import (
	"fmt"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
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
