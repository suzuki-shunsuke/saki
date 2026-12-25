package serve_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/google/go-cmp/cmp"
)

// The browser tests of the search on saki serve: the search box gets the rows of its query from
// saki serve, which searches the documents too and orders the rows by relevance.

const cantSearch = "Can't search the tasks on saki serve"

// zebraTasks writes four tasks, the newest first in the list: none, details, desc, and name.
// "zebra" is in the name of name, the description of desc, and details.md of details, so
// that the search orders them name, desc, details by relevance.
func zebraTasks(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	writeSearchTask(t, dir, "name", "name: zebra name\nstatus: done\n", nil, base)
	writeSearchTask(t, dir, "desc", "name: desc\ndescription: a zebra\nstatus: doing\n", nil, base.Add(time.Hour))
	writeSearchTask(t, dir, "details", "name: details\nstatus: done\n",
		map[string]string{"details.md": "about the zebra\n"}, base.Add(2*time.Hour))
	writeSearchTask(t, dir, "none", "name: none\nstatus: doing\n", nil, base.Add(3*time.Hour))
	return dir
}

var (
	zebraAll   = []string{"none", "details", "desc", "zebra name"} //nolint:gochecknoglobals
	zebraOrder = []string{"zebra name", "desc", "details"}         //nolint:gochecknoglobals
)

// holdTimers makes the page hold its new timers instead of running them after their delay, so
// that a test doesn't depend on how long its own steps take. sakiTestRunTimers runs the timers
// held, and returns their delays. The ids are negative to differ from those of the timers set
// before, which are still cleared.
const holdTimers = `(() => {
  const held = new Map();
  const clear = window.clearTimeout.bind(window);
  let id = 0;
  window.setTimeout = (run, delay) => {
    id--;
    held.set(id, { run, delay });
    return id;
  };
  window.clearTimeout = (i) => {
    if (!held.delete(i)) {
      clear(i);
    }
  };
  window.sakiTestRunTimers = () => {
    const timers = [...held.values()];
    held.clear();
    timers.forEach((t) => t.run());
    return timers.map((t) => t.delay);
  };
})()`

// failSearch makes the requests of the list with a query fail, as saki serve failing does.
func failSearch(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.URL.Query().Has("q") {
			http.Error(w, "failed", http.StatusInternalServerError)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// failPages makes every request of the list fail, with or without a query, while the
// fingerprint is still answered.
func failPages(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Error(w, "failed", http.StatusInternalServerError)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func TestBrowserServerSearch(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("words are searched in the documents and ordered by relevance", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, zebraTasks(t), 0, "/")
		checkState(t, "all", p.state(), map[string]any{"order": zebraAll, "count": "1-4 of 4 tasks"})
		p.typeQuery("zebra")
		checkState(t, "zebra", p.state(), map[string]any{
			"order": zebraOrder, "count": "1-3 of 3 tasks (filtered from 4)", "urlQuery": "zebra",
		})
		// Without words, the order of the list is kept.
		p.typeQuery("status:done")
		checkState(t, "status:done", p.state(), map[string]any{
			"order": []string{"details", "zebra name"}, "count": "1-2 of 2 tasks (filtered from 4)",
		})
		p.typeQuery("")
		checkState(t, "cleared", p.state(), map[string]any{"order": zebraAll, "count": "1-4 of 4 tasks", "urlQuery": nil})
	})

	t.Run("the query in the URL shows its rows from the start", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, zebraTasks(t), 0, "/?q=zebra")
		checkState(t, "opened", p.state(), map[string]any{
			"query": "zebra", "dataQuery": "zebra", "order": zebraOrder, "count": "1-3 of 3 tasks (filtered from 4)",
		})
		time.Sleep(quietPeriod)
		if got := p.srv.count("/"); got != 1 {
			t.Errorf("requests of the list = %d, want only the page", got)
		}
	})

	t.Run("the search waits for the typing to stop", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, zebraTasks(t), 0, "/")
		p.eval(holdTimers)
		for _, text := range []string{"z", "ze", "zeb", "zebr", "zebra"} {
			p.typeInto("search", text)
		}
		// Only the search of the last text waits, for the 200 ms of searchDelay of the page.
		delays, err := chromedp.Run(p.ctx, chromedp.Evaluate[[]float64]("window.sakiTestRunTimers()"))
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff([]float64{200}, delays); diff != "" {
			t.Fatalf("delays of the searches waiting (-want +got):\n%s", diff)
		}
		p.waitSearched()
		checkState(t, "searched", p.state(), map[string]any{"order": zebraOrder})
		time.Sleep(quietPeriod)
		if got := p.srv.count("/") - 1; got != 1 {
			t.Errorf("searches = %d, want 1", got)
		}
	})

	t.Run("the result of an older query isn't shown", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, zebraTasks(t), 0, "/")
		page := p.srv.holdNextPage()
		p.typeInto("search", "zebra")
		<-page.received
		p.typeQuery("none")
		close(page.release)
		time.Sleep(quietPeriod)
		checkState(t, "newer", p.state(), map[string]any{"query": "none", "dataQuery": "none", "order": []string{"none"}})
	})

	t.Run("a failed search is shown and retried by the automatic update", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, zebraTasks(t), reloadInterval, "/")
		p.srv.setHandler(failSearch(reloadHandler(p.tasksDir, "first", reloadInterval)))
		p.typeInto("search", "zebra")
		s := p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		checkState(t, "failed", s, map[string]any{
			"reloadStatus": cantSearch, "order": zebraAll, "dataQuery": "", "urlQuery": nil,
		})
		// The automatic update keeps working, and doesn't clear the failure of the search.
		time.Sleep(quietPeriod)
		checkState(t, "still failing", p.state(), map[string]any{"reloadStatus": cantSearch, "order": zebraAll})
		p.srv.setHandler(reloadHandler(p.tasksDir, "first", reloadInterval))
		s = p.waitState(func(s *pageState) bool { return s.ReloadStatus == nil })
		checkState(t, "recovered", s, map[string]any{"dataQuery": "zebra", "order": zebraOrder, "urlQuery": "zebra"})
	})

	t.Run("a failed search of the query shown is retried too", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, zebraTasks(t), reloadInterval, "/")
		p.srv.setHandler(failPages(reloadHandler(p.tasksDir, "first", reloadInterval)))
		p.typeInto("search", "zebra")
		p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		// Going back to the query of the rows shown searches it, which fails too.
		p.typeInto("search", "")
		time.Sleep(quietPeriod)
		checkState(t, "failing", p.state(), map[string]any{"reloadStatus": cantSearch, "dataQuery": "", "query": ""})
		p.srv.setHandler(reloadHandler(p.tasksDir, "first", reloadInterval))
		s := p.waitState(func(s *pageState) bool { return s.ReloadStatus == nil })
		checkState(t, "recovered", s, map[string]any{"reloadStatus": nil, "dataQuery": "", "order": zebraAll})
	})

	t.Run("a failed search isn't retried without the automatic update", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, zebraTasks(t), 0, "/")
		p.srv.setHandler(failSearch(reloadHandler(p.tasksDir, "first", 0)))
		p.typeInto("search", "zebra")
		p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		before := p.srv.count("/")
		time.Sleep(quietPeriod)
		if got := p.srv.count("/"); got != before {
			t.Errorf("searches after the failure = %d, want 0", got-before)
		}
		p.srv.setHandler(reloadHandler(p.tasksDir, "first", 0))
		p.typeQuery("zebra ")
		checkState(t, "searched again", p.state(), map[string]any{"reloadStatus": nil, "order": zebraOrder})
	})

	t.Run("a restart found by a search asks for a reload", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, browserTasks(t), reloadInterval, "/")
		p.srv.setHandler(reloadHandler(p.tasksDir, "second", reloadInterval))
		p.typeInto("search", "task01")
		s := p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		checkState(t, "restarted", s, map[string]any{"reloadStatus": restartedStatus, "rows": allRows(), "dataQuery": ""})
		p.checkStopped()
		// Another search doesn't clear it.
		p.typeInto("search", "task02")
		time.Sleep(quietPeriod)
		checkState(t, "searched", p.state(), map[string]any{"reloadStatus": restartedStatus, "rows": allRows()})
	})

	t.Run("the result waits for a button waiting for its result", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, browserTasks(t), 0, "/")
		rep := held(result("focused", "Focused"))
		p.srv.fake.reply("/open", rep)
		p.eval(`document.querySelector('tr[data-dir="task01"] .open-button').click()`)
		<-rep.received
		p.typeInto("search", "task02")
		time.Sleep(quietPeriod)
		checkState(t, "waiting", p.state(), map[string]any{"rows": allRows(), "dataQuery": ""})
		close(rep.release)
		p.waitSearched()
		checkState(t, "shown", p.state(), map[string]any{"rows": []string{"task02"}, "urlQuery": "task02"})
		p.srv.fake.takeRequests()
	})

	t.Run("the automatic update keeps the query and the page", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, browserTasks(t), reloadInterval, "/")
		p.setPageSize("10")
		p.typeQuery("task")
		p.nextPage()
		p.writeTask("task11", "in-review")
		s := p.waitStatus("task11", "in-review")
		checkState(t, "updated", s, map[string]any{
			"dataQuery": "task", "urlQuery": "task", "pageInfo": "Page 2 of 2", "rows": []string{"task11"},
		})
	})

	t.Run("the automatic update follows a change of the documents", func(t *testing.T) {
		t.Parallel()
		p := openReloadAt(t, t, b, zebraTasks(t), reloadInterval, "/")
		p.typeQuery("zebra")
		doc := filepath.Join(p.tasksDir, "none", "README.md")
		if err := os.WriteFile(doc, []byte("a zebra\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		s := p.waitState(func(s *pageState) bool { return len(s.Order) == 4 })
		checkState(t, "updated", s, map[string]any{
			"order": []string{"zebra name", "desc", "none", "details"}, "dataQuery": "zebra",
		})
	})
}
