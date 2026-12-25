package serve_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
)

// The browser tests of the automatic update of the list. Each subtest has a tasks directory
// and a server of its own, as it changes the tasks.

const (
	// reloadInterval is how often the page of the tests asks whether the tasks have changed,
	// short so that the tests don't wait long.
	reloadInterval = 100 * time.Millisecond
	// quietPeriod is how long a test waits to see that the list isn't updated: several
	// intervals.
	quietPeriod     = 6 * reloadInterval
	cantUpdate      = "Can't update the list from saki serve"
	restartedStatus = "saki serve was restarted. Reload the page."
	// testHooks lets a test tell whether the tab is hidden and whether the window has the
	// focus. Headless Chrome shows every tab and doesn't promise the focus, so the tests set
	// both rather than depend on the browser.
	testHooks = `(() => {
  window.sakiTestHidden = false;
  window.sakiTestFocus = true;
  Object.defineProperty(document, "hidden", { configurable: true, get: () => window.sakiTestHidden });
  Object.defineProperty(document, "visibilityState", {
    configurable: true,
    get: () => (window.sakiTestHidden ? "hidden" : "visible"),
  });
  document.hasFocus = () => window.sakiTestFocus;
})();`
)

// reloadServer serves the task list with the automatic update, counts the requests of the page
// and of the fingerprint, and lets the test hold the page, answer the buttons with
// fakeEndpoints, and replace the handler as a restart of saki serve does.
type reloadServer struct {
	fake *fakeEndpoints
	mu   sync.Mutex
	h    http.Handler
	// counts are the requests received for "/" and "/fingerprint".
	counts map[string]int
	// holdPage, if not nil, makes the next request of "/" wait until it's released.
	holdPage *fakeReply
}

func (s *reloadServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/parent", "/open", "/launch", "/explain":
		s.fake.ServeHTTP(w, r)
		return
	}
	s.mu.Lock()
	s.counts[r.URL.Path]++
	var hold *fakeReply
	if r.URL.Path == "/" {
		hold = s.holdPage
		s.holdPage = nil
	}
	s.mu.Unlock()
	if hold != nil {
		close(hold.received)
		select {
		case <-hold.release:
		case <-r.Context().Done():
			return
		}
	}
	// The handler is taken after the hold, so that a handler replaced meanwhile, as a restart
	// does, answers the held request.
	s.mu.Lock()
	h := s.h
	s.mu.Unlock()
	h.ServeHTTP(w, r)
}

func (s *reloadServer) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counts[path]
}

func (s *reloadServer) setHandler(h http.Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.h = h
}

// holdNextPage makes the next request of "/" wait until the returned reply is released.
func (s *reloadServer) holdNextPage() *fakeReply {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holdPage = held(&fakeReply{})
	return s.holdPage
}

// reloadPage is a tab showing the task list of a tasks directory of its own.
type reloadPage struct {
	*browserPage

	srv      *reloadServer
	tasksDir string
}

func reloadHandler(tasksDir, instance string, interval time.Duration) http.Handler {
	return serve.NewHandler(slog.New(slog.DiscardHandler), "", tasksDir, nil, nil, nil,
		serve.WithInstance(instance), serve.WithReloadInterval(interval))
}

// openReload writes browserTasks, serves them, and opens the list in a new tab.
func openReload(t, top *testing.T, b *testBrowser, interval time.Duration) *reloadPage {
	t.Helper()
	return openReloadAt(t, top, b, browserTasks(t), interval, "/")
}

// openReloadAt serves the tasks of dir, and opens the path of the list in a new tab.
func openReloadAt(t, top *testing.T, b *testBrowser, dir string, interval time.Duration, path string) *reloadPage {
	t.Helper()
	s := &reloadServer{
		fake:   &fakeEndpoints{replies: map[string][]*fakeReply{}},
		h:      reloadHandler(dir, "first", interval),
		counts: map[string]int{},
	}
	srv := httptest.NewServer(s)
	// The server lives until the top-level test ends, so that no later subtest gets its port.
	top.Cleanup(srv.Close)
	p := b.openTab(t)
	p.addScript(testHooks)
	p.navigate(srv.URL + path)
	return &reloadPage{browserPage: p, srv: s, tasksDir: dir}
}

// writeTask writes the task.yaml of the task, with taskTime as its modification time, so that
// the change is noticed by its size and the order of the rows is kept.
// The file is written under a hidden name, which the fingerprint ignores, and renamed, so that
// the page, asking every reloadInterval, never sees it empty or with another modification time.
func (p *reloadPage) writeTask(dir, status string) {
	p.t.Helper()
	taskDir := filepath.Join(p.tasksDir, dir)
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		p.t.Fatal(err)
	}
	tmp := filepath.Join(taskDir, ".task.yaml.tmp")
	content := fmt.Sprintf("name: %s\nstatus: %s\ntags:\n  - all\n", dir, status)
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
	setMtime(p.t, tmp, taskTime)
	if err := os.Rename(tmp, filepath.Join(taskDir, "task.yaml")); err != nil {
		p.t.Fatal(err)
	}
}

func (p *reloadPage) removeTask(dir string) {
	p.t.Helper()
	if err := os.RemoveAll(filepath.Join(p.tasksDir, dir)); err != nil {
		p.t.Fatal(err)
	}
}

// waitStatus waits until the list shows the status of the task, and fails the test if it
// doesn't.
func (p *reloadPage) waitStatus(dir, status string) *pageState {
	p.t.Helper()
	s := p.waitState(func(s *pageState) bool { return s.Statuses[dir] == status })
	if got := s.Statuses[dir]; got != status {
		p.t.Fatalf("the status of %s = %q, want %q", dir, got, status)
	}
	return s
}

// checkStaysStatus checks that the list keeps showing the status of the task, while the page
// keeps asking for the fingerprint.
func (p *reloadPage) checkStaysStatus(label, dir, status string) {
	p.t.Helper()
	before := p.srv.count("/fingerprint")
	p.checkKeepsStatus(label, dir, status)
	if p.srv.count("/fingerprint") == before {
		p.t.Errorf("%s: the page didn't ask for the fingerprint", label)
	}
}

// checkKeepsStatus checks that the list keeps showing the status of the task for a while. The
// page may not ask for the fingerprint meanwhile: it doesn't while replacing the rows would
// lose what the user is doing.
func (p *reloadPage) checkKeepsStatus(label, dir, status string) {
	p.t.Helper()
	time.Sleep(quietPeriod)
	if got := p.state().Statuses[dir]; got != status {
		p.t.Errorf("%s: the status of %s = %q, want %q", label, dir, got, status)
	}
}

// setHidden makes the tab hidden or shown, and tells the page as the browser does.
func (p *reloadPage) setHidden(hidden bool) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`(() => {
  window.sakiTestHidden = %t;
  document.dispatchEvent(new Event("visibilitychange"));
})()`, hidden))
}

// selectCell selects the text of the cell of the column of the task's row.
func (p *reloadPage) selectCell(dir, col string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`(() => {
  const td = document.querySelector('tr[data-dir=%s] td[data-col=%s]');
  const range = document.createRange();
  range.selectNodeContents(td);
  const sel = document.getSelection();
  sel.removeAllRanges();
  sel.addRange(range);
})()`, jsString(dir), jsString(col)))
}

func TestBrowserReload(t *testing.T) { //nolint:funlen,cyclop // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("a change, an added task, and a removed task show up, keeping what the user is doing", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		p.setStoredKey(savedKey, *storedJSON("all", "tag:all"))
		p.setPageSize("30")
		p.toggleColumn("tags")
		p.typeInto("launch-text", "a draft")
		p.typeQuery("tag:all")
		p.writeTask("task01", "in-review")
		p.writeTask("task12", "todo")
		p.removeTask("task02")
		s := p.waitState(func(s *pageState) bool {
			_, removed := s.Statuses["task02"]
			return s.Statuses["task01"] == "in-review" && s.Statuses["task12"] == "todo" && !removed
		})
		want := append(allRows(), "task12")
		want = append(want[:1], want[2:]...)
		checkState(t, "updated", s, map[string]any{
			"rows":          want,
			"query":         "tag:all",
			"count":         "1-11 of 11 tasks (filtered from 11)",
			"launchText":    "a draft",
			"pageSize":      "30",
			"hiddenColumns": []string{"tags"},
			"mixedColumns":  []string{},
			"options":       []string{heading, "all=all"},
			"selected":      "all",
			"reloadStatus":  nil,
		})
		// The buttons of the replaced rows still send their requests.
		p.srv.fake.reply("/open", result("focused", "Focused"))
		p.clearToast()
		p.eval(`document.querySelector('tr[data-dir="task12"] .open-button').click()`)
		if got := p.waitState(func(s *pageState) bool { return s.Toast != nil }).Toast; got == nil || *got != "Focused" {
			t.Errorf("toast = %v, want Focused", got)
		}
		if got := p.srv.fake.takeRequests(); len(got) != 1 || got[0].Path != "/open" || got[0].Body["task"] != "task12" {
			t.Errorf("requests = %+v, want /open of task12", got)
		}
	})

	t.Run("the page isn't got again unless the tasks change", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		p.checkStaysStatus("unchanged", "task01", "doing")
		if got := p.srv.count("/"); got != 1 {
			t.Errorf("requests of the page without a change = %d, want 1", got)
		}
		p.writeTask("task01", "in-review")
		p.waitStatus("task01", "in-review")
		p.checkStaysStatus("after a change", "task01", "in-review")
		if got := p.srv.count("/"); got != 2 {
			t.Errorf("requests of the page after a change = %d, want 2", got)
		}
	})

	t.Run("a document of a task is a change too", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		p.checkStaysStatus("unchanged", "task01", "doing")
		before := p.srv.count("/")
		if err := os.WriteFile(filepath.Join(p.tasksDir, "task05", "details.md"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(waitTimeout)
		for p.srv.count("/") == before && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if p.srv.count("/") == before {
			t.Error("the page wasn't got again after a document changed")
		}
	})

	t.Run("the page is kept, and moves to the last page when it no longer exists", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		p.setPageSize("10")
		p.nextPage()
		p.writeTask("task12", "todo")
		s := p.waitStatus("task12", "todo")
		checkState(t, "added", s, map[string]any{"pageInfo": "Page 2 of 2", "rows": []string{"task11", "task12"}})
		for _, dir := range []string{"task10", "task11", "task12"} {
			p.removeTask(dir)
		}
		s = p.waitState(func(s *pageState) bool { return len(s.Statuses) == 9 })
		checkState(t, "removed", s, map[string]any{"pageInfo": "Page 1 of 1", "urlPage": nil})
	})

	t.Run("a disabled parent button of a task without parent_session doesn't stop the update", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		taskDir := filepath.Join(p.tasksDir, "task00")
		if err := os.MkdirAll(taskDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(taskDir, "task.yaml"), []byte("name: task00\nstatus: doing\nsession: s1\ntags:\n  - all\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		p.waitStatus("task00", "doing")
		if got := p.state().Buttons["task00/parent"]; got != "parent (disabled)" {
			t.Errorf("the parent button of a task without parent_session = %q, want it disabled", got)
		}
		p.writeTask("task02", "in-review")
		p.waitStatus("task02", "in-review")
	})

	t.Run("the list isn't replaced while an open button waits for its result", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		rep := held(result("focused", "Focused"))
		p.srv.fake.reply("/open", rep)
		p.eval(`document.querySelector('tr[data-dir="task01"] .open-button').click()`)
		<-rep.received
		p.writeTask("task02", "in-review")
		p.checkKeepsStatus("waiting", "task02", "done")
		if got := p.state().Buttons["task01/open"]; got != "Opening... (disabled)" {
			t.Errorf("the open button = %q, want it waiting", got)
		}
		close(rep.release)
		s := p.waitStatus("task02", "in-review")
		if got := s.Buttons["task01/open"]; got != "open" {
			t.Errorf("the open button after the result = %q, want open", got)
		}
		p.srv.fake.takeRequests()
	})

	t.Run("a page got while a button was clicked is thrown away", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		page := p.srv.holdNextPage()
		p.writeTask("task02", "in-review")
		<-page.received
		rep := held(result("focused", "Focused"))
		p.srv.fake.reply("/open", rep)
		p.eval(`document.querySelector('tr[data-dir="task01"] .open-button').click()`)
		<-rep.received
		close(page.release)
		p.checkKeepsStatus("waiting", "task02", "done")
		close(rep.release)
		p.waitStatus("task02", "in-review")
		p.srv.fake.takeRequests()
	})

	t.Run("the list isn't replaced while text in it is selected in the focused window", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		p.selectCell("task03", "name")
		p.writeTask("task02", "in-review")
		p.checkKeepsStatus("selected", "task02", "done")
		p.eval(`document.getSelection().removeAllRanges()`)
		p.waitStatus("task02", "in-review")

		// After moving to another window, the selection left in the list doesn't stop the update.
		p.selectCell("task03", "name")
		p.eval(`window.sakiTestFocus = false`)
		p.writeTask("task02", "done")
		p.waitStatus("task02", "done")
	})
}

// TestBrowserReloadStatus tests what the page shows and does when it can't update the list,
// and when asking stops.
func TestBrowserReloadStatus(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("a failure is shown, and the list is updated once it recovers", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		moved := p.tasksDir + ".moved"
		if err := os.Rename(p.tasksDir, moved); err != nil {
			t.Fatal(err)
		}
		s := p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		checkState(t, "failed", s, map[string]any{"reloadStatus": cantUpdate, "rows": allRows()})
		writeBrowserTask(t, moved, "task02", "name: task02\nstatus: in-review\ntags:\n  - all\n")
		if err := os.Rename(moved, p.tasksDir); err != nil {
			t.Fatal(err)
		}
		p.waitStatus("task02", "in-review")
		s = p.waitState(func(s *pageState) bool { return s.ReloadStatus == nil })
		checkState(t, "recovered", s, map[string]any{"reloadStatus": nil})
	})

	t.Run("a restart of saki serve stops the update and asks for a reload", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		p.srv.setHandler(reloadHandler(p.tasksDir, "second", reloadInterval))
		p.writeTask("task02", "in-review")
		s := p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		checkState(t, "restarted", s, map[string]any{"reloadStatus": restartedStatus, "rows": allRows()})
		p.checkStopped()
		if got := p.state().Statuses["task02"]; got != "done" {
			t.Errorf("the status of task02 after the restart = %q, want the list kept", got)
		}
	})

	t.Run("a restart while the page is got stops the update too", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		page := p.srv.holdNextPage()
		p.writeTask("task02", "in-review")
		<-page.received
		p.srv.setHandler(reloadHandler(p.tasksDir, "second", reloadInterval))
		close(page.release)
		s := p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		checkState(t, "restarted", s, map[string]any{"reloadStatus": restartedStatus})
		p.checkStopped()
		if got := p.state().Statuses["task02"]; got != "done" {
			t.Errorf("the status of task02 after the restart = %q, want the list kept", got)
		}
	})

	t.Run("a failure stays shown while the user is busy", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		moved := p.tasksDir + ".moved"
		if err := os.Rename(p.tasksDir, moved); err != nil {
			t.Fatal(err)
		}
		p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		p.selectCell("task03", "name")
		time.Sleep(quietPeriod)
		checkState(t, "busy", p.state(), map[string]any{"reloadStatus": cantUpdate})
		if err := os.Rename(moved, p.tasksDir); err != nil {
			t.Fatal(err)
		}
		p.eval(`document.getSelection().removeAllRanges()`)
		s := p.waitState(func(s *pageState) bool { return s.ReloadStatus == nil })
		checkState(t, "recovered", s, map[string]any{"reloadStatus": nil})
	})

	t.Run("saki serve without the automatic update asks for a reload", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		p.srv.setHandler(http.NotFoundHandler())
		s := p.waitState(func(s *pageState) bool { return s.ReloadStatus != nil })
		checkState(t, "replaced", s, map[string]any{"reloadStatus": restartedStatus})
		p.checkStopped()
	})

	t.Run("asking stops while the tab is hidden", func(t *testing.T) {
		t.Parallel()
		p := openReload(t, t, b, reloadInterval)
		p.setHidden(true)
		// A check running when the tab was hidden may still finish.
		time.Sleep(reloadInterval)
		before := p.srv.count("/fingerprint")
		p.writeTask("task02", "in-review")
		time.Sleep(quietPeriod)
		if got := p.srv.count("/fingerprint"); got != before {
			t.Errorf("requests of the fingerprint while hidden = %d, want 0", got-before)
		}
		p.setHidden(false)
		p.waitStatus("task02", "in-review")
	})

	t.Run("the page asks at once when the tab is shown again", func(t *testing.T) {
		t.Parallel()
		// The interval is too long for a scheduled check to come during the test.
		p := openReload(t, t, b, time.Hour)
		p.setHidden(true)
		p.writeTask("task02", "in-review")
		p.setHidden(false)
		p.waitStatus("task02", "in-review")
	})
}

// checkStopped checks that the page asks for nothing, even when the tab is shown again.
func (p *reloadPage) checkStopped() {
	p.t.Helper()
	time.Sleep(reloadInterval)
	before := p.srv.count("/fingerprint")
	p.setHidden(true)
	p.setHidden(false)
	time.Sleep(quietPeriod)
	if got := p.srv.count("/fingerprint"); got != before {
		p.t.Errorf("requests of the fingerprint after stopping = %d, want 0", got-before)
	}
}

// The rows of a table in a document shown in the panel aren't tasks: the automatic update
// doesn't count or page them with the rows of the list.
func TestBrowserReloadDocTable(t *testing.T) {
	t.Parallel()
	b := startBrowser(t)
	dir := browserTasks(t)
	table := "| a | b |\n| - | - |\n| 1 | 2 |\n| 3 | 4 |\n| 5 | 6 |\n"
	if err := os.WriteFile(filepath.Join(dir, "task05", "details.md"), []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	p := openReloadAt(t, t, b, dir, reloadInterval, "/?task=task05&doc=details.md")
	p.setPageSize("10")
	docRows := `document.querySelectorAll("#doc-body tbody tr").length`
	p.waitState(func(*pageState) bool { return p.count(docRows) == 3 })
	if got := p.count(docRows); got != 3 {
		t.Fatalf("rows of the table in the panel = %d, want 3", got)
	}
	p.writeTask("task01", "in-review")
	s := p.waitStatus("task01", "in-review")
	checkState(t, "updated", s, map[string]any{
		"count":    "1-10 of 11 tasks",
		"pageInfo": "Page 1 of 2",
	})
	if hidden := p.count(`document.querySelectorAll("#doc-body tr.paged-out").length`); hidden != 0 {
		t.Errorf("rows of the table in the panel hidden as paged out = %d, want 0", hidden)
	}
}

// count evaluates the expression, a number, in the page.
func (p *reloadPage) count(expression string) int {
	p.t.Helper()
	n, err := chromedp.Run(p.ctx, chromedp.Evaluate[int](expression))
	if err != nil {
		p.t.Fatal(err)
	}
	return n
}
