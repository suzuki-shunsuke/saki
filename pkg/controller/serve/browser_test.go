package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	cdpruntime "github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
)

// The browser tests drive headless Chrome to check the JavaScript of the task list. Each
// subtest serves the page on a port of its own, so that the pages of the subtests have
// different origins and don't share localStorage.

const (
	// browserTimeout limits each subtest, so that a page stalled by a dialog fails the test
	// rather than hanging it.
	browserTimeout = 60 * time.Second
	// waitTimeout limits waiting for an asynchronous change, such as a storage event.
	waitTimeout = 5 * time.Second
	savedKey    = "saki.tasks.savedQueries"
	heading     = "=Saved queries"
	emptyName   = "The name is empty"
	storeFailed = "Couldn't store the saved queries in the browser; they're lost on reload"
)

// testBrowser is headless Chrome started for a test.
type testBrowser struct {
	ctx context.Context //nolint:containedctx // the context is the first tab, from which the tabs of the subtests open
}

// startBrowser starts headless Chrome for the test. It skips the test with -short, and when
// Chrome isn't found outside CI.
func startBrowser(t *testing.T) *testBrowser {
	t.Helper()
	if testing.Short() {
		t.Skip("the browser tests are skipped with -short")
	}
	opts := chromedp.DefaultExecAllocatorOptions[:]
	if runtime.GOOS == "linux" {
		// chromedp looks for chromium before google-chrome. Prefer Google Chrome, which the
		// GitHub Actions runner installs from its package, to the Chromium snapshot.
		if p, err := exec.LookPath("google-chrome"); err == nil {
			opts = append(opts, chromedp.ExecPath(p))
		}
	}
	// The browser lives until the subtests, which run after this function returns, finish.
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(t.Context(), opts...)
	t.Cleanup(cancelAlloc)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	t.Cleanup(cancelBrowser)
	// The first action starts the browser. It has no timeout, which would close the browser.
	if err := chromedp.Do(browserCtx); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			if os.Getenv("CI") != "" {
				t.Fatalf("Chrome isn't found: %v", err)
			}
			t.Skipf("Chrome isn't found, so the browser tests are skipped: %v", err)
		}
		t.Fatalf("start Chrome: %v", err)
	}
	// The timeout is only for this call: on the context of the first action, it would close
	// the browser.
	versionCtx, cancelVersion := context.WithTimeout(browserCtx, browserTimeout)
	defer cancelVersion()
	v, err := chromedp.CallBrowser(versionCtx, browser.GetVersion, struct{}{})
	if err != nil {
		t.Fatalf("get the version of the browser: %v", err)
	}
	t.Logf("browser: %s", v.Product)
	return &testBrowser{ctx: browserCtx}
}

// taskTime is the modification time of every task.yaml the browser tests write. The list is
// sorted by the time the tasks were updated and then by their directory names, so the same
// time keeps the rows in the order of the names even if writing the tasks crosses a minute.
var taskTime = time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC) //nolint:gochecknoglobals

// writeBrowserTask writes task.yaml of a task the browser tests show, with taskTime as its
// modification time.
func writeBrowserTask(t *testing.T, tasksDir, dir, content string) {
	t.Helper()
	writeTask(t, tasksDir, dir, content)
	setMtime(t, filepath.Join(tasksDir, dir, "task.yaml"), taskTime)
}

// browserTasks writes the tasks the browser tests show: 11 tasks, so that a page size of 10
// makes two pages. Every task has the tag "all" and the word "task" in its name, so that
// tag:all and task are two queries that match all of them.
func browserTasks(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	for i := 1; i <= 11; i++ {
		name := fmt.Sprintf("task%02d", i)
		status := "todo"
		switch i {
		case 1, 3:
			status = "doing"
		case 2:
			status = "done"
		}
		writeBrowserTask(t, dir, name, fmt.Sprintf("name: %s\nstatus: %s\ntags:\n  - all\n", name, status))
	}
	return dir
}

// serveTasks serves the task list of the tasks directory, and returns its URL. The server is
// closed when the top-level test ends, so that no later subtest gets its port, and with it
// the origin and the localStorage of this one. The automatic update of the list is off, as
// the tests of the automatic update have their own server.
func serveTasks(t *testing.T, tasksDir string) string {
	t.Helper()
	srv := httptest.NewServer(serve.NewHandler(slog.New(slog.DiscardHandler), "", tasksDir, nil, nil, nil, serve.WithReloadInterval(0)))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

type dialogAnswer struct {
	accept bool
	text   string
}

type dialog struct {
	Type    string
	Message string
	Default string
}

// browserPage is a tab of the browser. It answers dialogs with the answers queued by the test,
// and records the dialogs and the uncaught exceptions. The records are written from other
// goroutines, so they're guarded by mu, and checked at the end of the subtest.
type browserPage struct {
	t          *testing.T
	ctx        context.Context //nolint:containedctx // the context is the tab, which the helpers drive
	mu         sync.Mutex
	answers    []dialogAnswer
	dialogs    []dialog
	unexpected []dialog
	exceptions []string
}

// cancelAnswer cancels a prompt or a confirm dialog.
var cancelAnswer = dialogAnswer{} //nolint:gochecknoglobals

// okAnswer accepts a confirm dialog.
var okAnswer = dialogAnswer{accept: true} //nolint:gochecknoglobals

// promptAnswer enters text into a prompt dialog.
func promptAnswer(text string) dialogAnswer {
	return dialogAnswer{accept: true, text: text}
}

// openTab opens a new tab of the browser.
func (b *testBrowser) openTab(t *testing.T) *browserPage {
	t.Helper()
	tabCtx, cancelTab := chromedp.NewContext(b.ctx)
	t.Cleanup(cancelTab)
	ctx, cancel := context.WithTimeout(tabCtx, browserTimeout)
	t.Cleanup(cancel)
	if err := chromedp.Do(ctx); err != nil {
		t.Fatalf("open a tab: %v", err)
	}
	p := &browserPage{t: t, ctx: ctx}
	// Listen sees an exception before the command that follows it returns, so that an
	// exception thrown by the last action isn't missed.
	if err := chromedp.Listen(ctx, func(ev any) {
		if ev, ok := ev.(*cdpruntime.EventExceptionThrown); ok {
			text := ev.ExceptionDetails.Text
			if ev.ExceptionDetails.Exception != nil {
				text += " " + ev.ExceptionDetails.Exception.Description
			}
			p.mu.Lock()
			p.exceptions = append(p.exceptions, text)
			p.mu.Unlock()
		}
	}); err != nil {
		t.Fatalf("listen to the events of the tab: %v", err)
	}
	dialogs := chromedp.Events(ctx, page.JavascriptDialogOpening)
	go func() {
		// A dialog stalls the page and the action that opened it, so it's answered here.
		for ev, err := range dialogs {
			if err != nil {
				return
			}
			d := dialog{Type: string(ev.Type), Message: ev.Message, Default: ev.DefaultPrompt}
			p.mu.Lock()
			var a dialogAnswer
			if len(p.answers) == 0 {
				p.unexpected = append(p.unexpected, d)
			} else {
				a = p.answers[0]
				p.answers = p.answers[1:]
				p.dialogs = append(p.dialogs, d)
			}
			p.mu.Unlock()
			// The error is reported by the action that waits for the dialog.
			_, _ = chromedp.Call(ctx, page.HandleJavaScriptDialog, page.HandleJavaScriptDialogParams{
				Accept:     a.accept,
				PromptText: a.text,
			})
		}
	}()
	t.Cleanup(p.checkEnd)
	return p
}

// checkEnd fails the test for an uncaught exception, a dialog without an answer, or an answer
// left unused.
func (p *browserPage) checkEnd() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.exceptions) > 0 {
		p.t.Errorf("uncaught exceptions: %v", p.exceptions)
	}
	if len(p.unexpected) > 0 {
		p.t.Errorf("unexpected dialogs: %+v", p.unexpected)
	}
	if len(p.answers) > 0 {
		p.t.Errorf("answers to dialogs which didn't open: %+v", p.answers)
	}
}

// answer queues the answers to the dialogs that the next actions open.
func (p *browserPage) answer(answers ...dialogAnswer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.answers = append(p.answers, answers...)
}

// takeDialogs returns the dialogs answered so far, and forgets them.
func (p *browserPage) takeDialogs() []dialog {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := p.dialogs
	p.dialogs = nil
	return d
}

func (p *browserPage) do(actions ...chromedp.Action[chromedp.Void]) {
	p.t.Helper()
	if err := chromedp.Do(p.ctx, actions...); err != nil {
		p.t.Fatal(err)
	}
}

func (p *browserPage) eval(expression string) {
	p.t.Helper()
	p.do(chromedp.Evaluate[chromedp.Void](expression))
}

// addScript runs the script in every document the tab opens from now on, before the scripts
// of the document.
func (p *browserPage) addScript(source string) {
	p.t.Helper()
	if _, err := chromedp.Call(p.ctx, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{
		Source: source,
	}); err != nil {
		p.t.Fatal(err)
	}
}

func (p *browserPage) navigate(u string) {
	p.t.Helper()
	p.do(chromedp.Navigate(u))
}

// setStored writes the saved queries to localStorage as they are, and reloads the page so
// that it reads them.
func (p *browserPage) setStored(value string) {
	p.t.Helper()
	p.eval(fmt.Sprintf("localStorage.setItem(%s, %s)", jsString(savedKey), jsString(value)))
	p.do(chromedp.Reload())
}

// typeQuery replaces the text of the search box as typing does, with input events, and waits
// for its search to show its rows. An empty text is typed as Backspace on the selected text.
func (p *browserPage) typeQuery(text string) {
	p.t.Helper()
	p.typeInto("search", text)
	p.waitSearched()
}

// waitSearched waits until the rows shown are those of the query in the search box: the
// search runs on saki serve after the typing stops.
func (p *browserPage) waitSearched() {
	p.t.Helper()
	p.waitState(func(s *pageState) bool { return s.DataQuery == s.Query })
}

// typeInto replaces the text of the input or the textarea of the id as typing does, with
// input events. An empty text is typed as Backspace on the selected text.
func (p *browserPage) typeInto(id, text string) {
	p.t.Helper()
	// select() works on every OS, while the key of select all differs.
	p.eval(fmt.Sprintf(`(() => { const i = document.getElementById(%s); i.focus(); i.select(); })()`, jsString(id)))
	if text == "" {
		for _, typ := range []input.DispatchKeyEventType{input.DispatchKeyEventTypeKeyDown, input.DispatchKeyEventTypeKeyUp} {
			if _, err := chromedp.Call(p.ctx, input.DispatchKeyEvent, input.DispatchKeyEventParams{
				Type: typ, Key: "Backspace", Code: "Backspace", WindowsVirtualKeyCode: 8,
			}); err != nil {
				p.t.Fatal(err)
			}
		}
		return
	}
	if _, err := chromedp.Call(p.ctx, input.InsertText, input.InsertTextParams{Text: text}); err != nil {
		p.t.Fatal(err)
	}
}

// click clicks the element of the id. It returns once the dialogs it opens are answered.
func (p *browserPage) click(id string) {
	p.t.Helper()
	p.eval(fmt.Sprintf("document.getElementById(%s).click()", jsString(id)))
}

// choose chooses the option of the value in the dropdown of saved queries, as the user does.
func (p *browserPage) choose(value string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`(() => {
  const s = document.getElementById("saved-queries");
  s.value = %s;
  s.dispatchEvent(new Event("change"));
})()`, jsString(value)))
	p.waitSearched()
}

// setPageSize chooses the page size, as the user does.
func (p *browserPage) setPageSize(size string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`(() => {
  const s = document.getElementById("page-size");
  s.value = %s;
  s.dispatchEvent(new Event("change"));
})()`, jsString(size)))
}

// clearToast hides the toast, so that a toast shown by the next action can be told from an
// earlier one, which stays for a few seconds.
func (p *browserPage) clearToast() {
	p.t.Helper()
	p.eval(`(() => { const t = document.getElementById("toast"); t.hidden = true; t.textContent = ""; })()`)
}

// pageState is what the page shows. Whether an element is shown is read from the computed
// style, so that a CSS rule that wins over the class hiding it is caught.
type pageState struct {
	Query    string  `json:"query"`
	URLQuery *string `json:"urlQuery"`
	PageInfo string  `json:"pageInfo"`
	// Rows are the names of the rows shown, sorted, and Order the same in the order shown.
	Rows  []string `json:"rows"`
	Order []string `json:"order"`
	// DataQuery is the query the rows were made for (data-query of the body).
	DataQuery      string   `json:"dataQuery"`
	BoxShown       bool     `json:"boxShown"`
	Selected       string   `json:"selected"`
	Options        []string `json:"options"`
	SaveDisabled   bool     `json:"saveDisabled"`
	DeleteDisabled bool     `json:"deleteDisabled"`
	Stored         *string  `json:"stored"`
	Toast          *string  `json:"toast"`
	// ToastSucceeded is whether the toast tells a success, or nil if it isn't shown.
	ToastSucceeded *bool `json:"toastSucceeded"`
	// Count is the count of the tasks next to the search box.
	Count   string `json:"count"`
	NoMatch bool   `json:"noMatch"`
	// URLPage is the page in the URL, or nil if the URL has none.
	URLPage      *string `json:"urlPage"`
	HistoryLen   int     `json:"historyLen"`
	PrevDisabled bool    `json:"prevDisabled"`
	NextDisabled bool    `json:"nextDisabled"`
	PageSize     string  `json:"pageSize"`
	// StoredPageSize is the page size saved in localStorage.
	StoredPageSize *string `json:"storedPageSize"`
	// HiddenColumns are the columns whose heading and cells are all hidden, and MixedColumns
	// those of which some are hidden and some are shown. A cell's display is its own, so the
	// cells of rows hidden by the search or the pager count too.
	HiddenColumns []string `json:"hiddenColumns"`
	MixedColumns  []string `json:"mixedColumns"`
	// Unchecked are the columns whose checkbox isn't checked.
	Unchecked []string `json:"unchecked"`
	// StoredHidden is the hidden columns saved in localStorage.
	StoredHidden *string `json:"storedHidden"`
	// FetchCount is how many times the page has called fetch, counted by countFetch.
	FetchCount int `json:"fetchCount"`
	// LaunchText, LaunchLabel, and LaunchDisabled are the text and the button of the form to
	// create a task.
	LaunchText     string `json:"launchText"`
	LaunchLabel    string `json:"launchLabel"`
	LaunchDisabled bool   `json:"launchDisabled"`
	// ReloadStatus is the text next to the version telling the automatic update of the list
	// failed or stopped, or nil if it isn't shown.
	ReloadStatus *string `json:"reloadStatus"`
	// Statuses are the status of each task in the list, keyed by its directory.
	Statuses map[string]string `json:"statuses"`
	// Buttons are the labels of the buttons of each row, keyed by "<directory>/<docs|new|open>".
	// The label of a button which can't be clicked ends with " (disabled)".
	Buttons map[string]string `json:"buttons"`
}

const stateJS = `(() => {
  const el = (id) => document.getElementById(id);
  const shown = (e) => getComputedStyle(e).display !== "none";
  // cellText returns the text of a row's cell of the column key, without its buttons.
  const cellText = (key) => (tr) => [...tr.querySelectorAll(` + "`td[data-col=\"${key}\"] > div`" + `)].map((d) => d.textContent).join("\n");
  const select = el("saved-queries");
  const read = (key) => {
    try {
      return localStorage.getItem(key);
    } catch {
      // The test may make the browser refuse to read.
      return null;
    }
  };
  const stored = read("saki.tasks.savedQueries");
  const boxes = [...document.querySelectorAll("#columns input[data-col]")];
  const hiddenColumns = [];
  const mixedColumns = [];
  for (const box of boxes) {
    const cells = [...document.querySelectorAll(` + "`th[data-col=\"${box.dataset.col}\"], td[data-col=\"${box.dataset.col}\"]`" + `)];
    const hidden = cells.filter((c) => !shown(c)).length;
    if (hidden === cells.length) {
      hiddenColumns.push(box.dataset.col);
    } else if (hidden > 0) {
      mixedColumns.push(box.dataset.col);
    }
  }
  return {
    query: el("search").value,
    urlQuery: new URL(location.href).searchParams.get("q"),
    pageInfo: el("page-info").textContent,
    rows: [...document.querySelectorAll("#task-rows tr")].filter(shown).map(cellText("name")).sort(),
    order: [...document.querySelectorAll("#task-rows tr")].filter(shown).map(cellText("name")),
    dataQuery: document.body.dataset.query,
    boxShown: shown(el("saved-queries-box")),
    selected: select.value,
    options: [...select.options].map((o) => o.value + "=" + o.textContent),
    saveDisabled: el("save-query").disabled,
    deleteDisabled: el("delete-query").disabled,
    stored,
    toast: shown(el("toast")) ? el("toast").textContent : null,
    toastSucceeded: shown(el("toast")) ? el("toast").dataset.succeeded === "true" : null,
    count: el("search-count").textContent,
    noMatch: shown(el("no-match")),
    urlPage: new URL(location.href).searchParams.get("page"),
    historyLen: history.length,
    prevDisabled: el("page-prev").disabled,
    nextDisabled: el("page-next").disabled,
    pageSize: el("page-size").value,
    storedPageSize: read("saki.tasks.pageSize"),
    hiddenColumns,
    mixedColumns,
    unchecked: boxes.filter((b) => !b.checked).map((b) => b.dataset.col),
    storedHidden: read("saki.tasks.hiddenColumns"),
    fetchCount: window.sakiTestFetchCount ?? 0,
    launchText: el("launch-text").value,
    launchLabel: el("launch-button").textContent,
    launchDisabled: el("launch-button").disabled,
    reloadStatus: shown(el("reload-status")) ? el("reload-status").textContent : null,
    statuses: Object.fromEntries([...document.querySelectorAll("#task-rows tr")].map((tr) => [tr.dataset.dir, cellText("status")(tr)])),
    buttons: Object.fromEntries([...document.querySelectorAll("#task-rows tr")].flatMap((tr) =>
      ["docs", "parent", "open"].map((kind) => {
        const b = tr.querySelector("." + kind + "-button");
        return [tr.dataset.dir + "/" + kind, b.textContent + (b.disabled ? " (disabled)" : "")];
      }))),
  };
})()`

func (p *browserPage) state() *pageState {
	p.t.Helper()
	s, err := chromedp.Run(p.ctx, chromedp.Evaluate[*pageState](stateJS))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

// waitState waits until the state satisfies cond, for a change that happens asynchronously.
func (p *browserPage) waitState(cond func(*pageState) bool) *pageState {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		s := p.state()
		if cond(s) || time.Now().After(deadline) {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// jsString returns the JavaScript string literal of s.
func jsString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// storedJSON returns the value of saved queries stored for the pairs of a name and a query.
func storedJSON(pairs ...string) *string {
	entries := make([]map[string]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		entries = append(entries, map[string]string{"name": pairs[i], "query": pairs[i+1]})
	}
	b, err := json.Marshal(entries)
	if err != nil {
		panic(err)
	}
	s := string(b)
	return &s
}

// allRows are the names of every task of browserTasks.
func allRows() []string {
	rows := make([]string, 0, 11)
	for i := 1; i <= 11; i++ {
		rows = append(rows, fmt.Sprintf("task%02d", i))
	}
	return rows
}

var doingRows = []string{"task01", "task03"} //nolint:gochecknoglobals

// checkState compares the fields of the state that the test names, and ignores the others.
func checkState(t *testing.T, label string, got *pageState, want map[string]any) {
	t.Helper()
	gotMap := map[string]any{}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &gotMap); err != nil {
		t.Fatal(err)
	}
	wantMap := map[string]any{}
	b, err = json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &wantMap); err != nil {
		t.Fatal(err)
	}
	picked := map[string]any{}
	for k := range wantMap {
		v, ok := gotMap[k]
		if !ok {
			t.Fatalf("%s: unknown field %q", label, k)
		}
		picked[k] = v
	}
	if diff := cmp.Diff(wantMap, picked); diff != "" {
		t.Errorf("%s: the page differs (-want +got):\n%s", label, diff)
	}
}

func checkDialogs(t *testing.T, label string, p *browserPage, want []dialog) {
	t.Helper()
	if diff := cmp.Diff(want, p.takeDialogs()); diff != "" {
		t.Errorf("%s: the dialogs differ (-want +got):\n%s", label, diff)
	}
}

func namePrompt(def string) dialog {
	return dialog{Type: "prompt", Message: "Name of the query", Default: def}
}

func overwriteConfirm(name string) dialog {
	return dialog{Type: "confirm", Message: fmt.Sprintf("Overwrite the saved query %q?", name)}
}

func deleteConfirm(name string) dialog {
	return dialog{Type: "confirm", Message: fmt.Sprintf("Delete the saved query %q?", name)}
}

// save types the query and saves it with the name. It expects only the prompt of the name.
func (p *browserPage) save(query, name string) {
	p.t.Helper()
	p.typeQuery(query)
	p.answer(promptAnswer(name))
	p.click("save-query")
	p.takeDialogs()
}

func TestBrowserSavedQueries(t *testing.T) { //nolint:maintidx,funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)
	tasksDir := browserTasks(t)

	top := t

	t.Run("nothing saved", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		checkState(t, "initial", p.state(), map[string]any{
			"boxShown": false, "options": []string{heading}, "saveDisabled": true, "deleteDisabled": true,
		})
		p.typeQuery("   ")
		checkState(t, "blank query", p.state(), map[string]any{"saveDisabled": true})
		p.typeQuery("status:doing")
		checkState(t, "query typed", p.state(), map[string]any{
			"saveDisabled": false, "deleteDisabled": true, "rows": doingRows,
		})
		p.typeQuery("")
		checkState(t, "query cleared", p.state(), map[string]any{"saveDisabled": true, "rows": allRows()})
	})

	t.Run("save", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.typeQuery("status:doing")

		p.answer(cancelAnswer)
		p.click("save-query")
		checkDialogs(t, "cancel", p, []dialog{namePrompt("")})
		checkState(t, "cancel", p.state(), map[string]any{"boxShown": false, "stored": nil, "toast": nil})

		p.answer(promptAnswer("   "))
		p.click("save-query")
		checkDialogs(t, "blank name", p, []dialog{namePrompt("")})
		checkState(t, "blank name", p.state(), map[string]any{
			"boxShown": false, "stored": nil, "toast": emptyName,
		})

		p.clearToast()
		p.answer(promptAnswer("  Doing  "))
		p.click("save-query")
		checkDialogs(t, "saved", p, []dialog{namePrompt("")})
		checkState(t, "saved", p.state(), map[string]any{
			"boxShown":       true,
			"options":        []string{heading, "Doing=Doing"},
			"selected":       "Doing",
			"deleteDisabled": false,
			"stored":         storedJSON("Doing", "status:doing"),
			"query":          "status:doing",
			"urlQuery":       "status:doing",
			"rows":           doingRows,
			"toast":          nil,
		})

		// The name of the query in the box is the default.
		p.answer(cancelAnswer)
		p.click("save-query")
		checkDialogs(t, "the name is the default", p, []dialog{namePrompt("Doing")})

		// The query is saved as typed, with its spaces.
		p.save(" tag:all ", "Spaces")
		checkState(t, "spaces kept", p.state(), map[string]any{
			"stored":   storedJSON("Doing", "status:doing", "Spaces", " tag:all "),
			"selected": "Spaces",
		})
	})

	t.Run("overwrite", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.save("status:doing", "Doing")
		p.typeQuery("tag:all")
		checkState(t, "another query", p.state(), map[string]any{"selected": "", "deleteDisabled": true})

		p.answer(promptAnswer("Doing"), cancelAnswer)
		p.click("save-query")
		checkDialogs(t, "overwrite cancelled", p, []dialog{namePrompt(""), overwriteConfirm("Doing")})
		checkState(t, "overwrite cancelled", p.state(), map[string]any{
			"stored": storedJSON("Doing", "status:doing"), "selected": "",
		})

		p.answer(promptAnswer("Doing"), okAnswer)
		p.click("save-query")
		checkDialogs(t, "overwritten", p, []dialog{namePrompt(""), overwriteConfirm("Doing")})
		checkState(t, "overwritten", p.state(), map[string]any{
			"stored": storedJSON("Doing", "tag:all"), "selected": "Doing", "query": "tag:all",
		})

		// Names are compared with case, so another case is another name and asks nothing.
		p.typeQuery("status:done")
		p.answer(promptAnswer("doing"))
		p.click("save-query")
		checkDialogs(t, "another case", p, []dialog{namePrompt("")})
		checkState(t, "another case", p.state(), map[string]any{
			"options":  []string{heading, "Doing=Doing", "doing=doing"},
			"stored":   storedJSON("Doing", "tag:all", "doing", "status:done"),
			"selected": "doing",
		})
	})

	t.Run("order and several names", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.save("status:done", "gamma")
		p.save("tag:all", "alpha")
		p.save("status:todo", "Beta")
		checkState(t, "order", p.state(), map[string]any{
			"options": []string{heading, "alpha=alpha", "Beta=Beta", "gamma=gamma"},
		})

		// The same query saved under several names shows the first name.
		p.save("status:doing", "b-name")
		p.save("status:doing", "A-name")
		checkState(t, "several names", p.state(), map[string]any{"selected": "A-name"})
		p.choose("b-name")
		checkState(t, "a later name chosen", p.state(), map[string]any{
			"selected": "A-name", "query": "status:doing",
		})
	})

	t.Run("choose", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.setPageSize("10")
		p.save("tag:all", "All")
		p.save("task", "Task")
		p.save("status:doing", "Doing")

		// On the second page of tag:all.
		p.typeQuery("tag:all")
		p.click("page-next")
		checkState(t, "second page", p.state(), map[string]any{"pageInfo": "Page 2 of 2", "selected": "All"})

		// The query in the box changes nothing, not even the page.
		p.choose("All")
		checkState(t, "the same query", p.state(), map[string]any{
			"pageInfo": "Page 2 of 2", "query": "tag:all", "selected": "All",
		})

		// Another query starts from the first page.
		p.choose("Task")
		checkState(t, "another query", p.state(), map[string]any{
			"pageInfo": "Page 1 of 2", "query": "task", "urlQuery": "task", "selected": "Task",
		})
		p.choose("Doing")
		checkState(t, "filtered", p.state(), map[string]any{
			"query": "status:doing", "urlQuery": "status:doing", "rows": doingRows, "selected": "Doing",
		})

		// The heading changes nothing.
		p.choose("")
		checkState(t, "the heading", p.state(), map[string]any{
			"query": "status:doing", "rows": doingRows, "selected": "Doing",
		})

		// Typing follows: a saved query shows its name, another shows the heading.
		p.typeQuery("tag:all")
		checkState(t, "a saved query typed", p.state(), map[string]any{"selected": "All", "deleteDisabled": false})
		p.typeQuery("tag:al")
		checkState(t, "another query typed", p.state(), map[string]any{"selected": "", "deleteDisabled": true})
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.save("tag:all", "Other")
		p.save("status:doing", "b-name")
		p.save("status:doing", "A-name")
		checkState(t, "saved", p.state(), map[string]any{"selected": "A-name"})

		p.answer(cancelAnswer)
		p.click("delete-query")
		checkDialogs(t, "delete cancelled", p, []dialog{deleteConfirm("A-name")})
		checkState(t, "delete cancelled", p.state(), map[string]any{
			"options": []string{heading, "A-name=A-name", "b-name=b-name", "Other=Other"}, "selected": "A-name",
		})

		// The next name of the same query is shown, and the box and the rows stay.
		p.answer(okAnswer)
		p.click("delete-query")
		checkDialogs(t, "deleted", p, []dialog{deleteConfirm("A-name")})
		checkState(t, "deleted", p.state(), map[string]any{
			"options":  []string{heading, "b-name=b-name", "Other=Other"},
			"selected": "b-name",
			"query":    "status:doing",
			"urlQuery": "status:doing",
			"rows":     doingRows,
			"stored":   storedJSON("b-name", "status:doing", "Other", "tag:all"),
		})

		// With no other name of the query, the heading is shown.
		p.answer(okAnswer)
		p.click("delete-query")
		p.takeDialogs()
		checkState(t, "no other name", p.state(), map[string]any{
			"selected": "", "deleteDisabled": true, "boxShown": true, "query": "status:doing", "rows": doingRows,
		})

		// Deleting the last one hides the row.
		p.choose("Other")
		p.answer(okAnswer)
		p.click("delete-query")
		p.takeDialogs()
		checkState(t, "the last one deleted", p.state(), map[string]any{
			"boxShown": false, "options": []string{heading}, "stored": new("[]"), "query": "tag:all",
		})
	})

	t.Run("reload and q", func(t *testing.T) {
		t.Parallel()
		p, base := b.openOn(t, top, tasksDir)
		p.save("status:doing", "Doing")
		p.do(chromedp.Reload())
		checkState(t, "reloaded", p.state(), map[string]any{
			"options": []string{heading, "Doing=Doing"}, "selected": "Doing", "query": "status:doing",
		})
		p.navigate(base + "?q=" + url.QueryEscape("status:doing"))
		checkState(t, "opened with q", p.state(), map[string]any{
			"selected": "Doing", "query": "status:doing", "rows": doingRows,
		})
		p.navigate(base)
		checkState(t, "opened without q", p.state(), map[string]any{"selected": "", "boxShown": true})
	})

	t.Run("broken values", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		for _, v := range []string{"{bad", `{"name":"a","query":"b"}`, "1"} {
			p.setStored(v)
			checkState(t, "broken value "+v, p.state(), map[string]any{"boxShown": false, "options": []string{heading}})
		}
		p.setStored(`[{"name":"ok","query":"x"},{"name":1,"query":"y"},{"name":"q","query":2},{"name":" ","query":"z"},null,"s",{"name":"ok","query":"dup"}]`)
		checkState(t, "invalid entries", p.state(), map[string]any{
			"boxShown": true, "options": []string{heading, "ok=ok"},
		})
		p.choose("ok")
		checkState(t, "the first of a name kept", p.state(), map[string]any{"query": "x"})
	})

	t.Run("another tab", func(t *testing.T) {
		t.Parallel()
		a, base := b.openOn(t, top, tasksDir)
		c := b.openTab(t)
		c.navigate(base)
		c.save("status:done", "Done")
		s := a.waitState(func(s *pageState) bool { return len(s.Options) == 2 })
		checkState(t, "saved in another tab", s, map[string]any{
			"boxShown": true, "options": []string{heading, "Done=Done"},
		})

		c.answer(okAnswer)
		c.click("delete-query")
		c.takeDialogs()
		s = a.waitState(func(s *pageState) bool { return len(s.Options) == 1 })
		checkState(t, "deleted in another tab", s, map[string]any{"boxShown": false, "options": []string{heading}})
	})

	t.Run("writing refused", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.save("status:done", "Done")
		p.eval(`Storage.prototype.setItem = () => { throw new Error("blocked"); }`)

		p.typeQuery("status:doing")
		p.answer(promptAnswer("Blocked"))
		p.click("save-query")
		p.takeDialogs()
		checkState(t, "saved", p.state(), map[string]any{
			"toast":    storeFailed,
			"options":  []string{heading, "Blocked=Blocked", "Done=Done"},
			"selected": "Blocked",
			"stored":   storedJSON("Done", "status:done"),
		})

		p.choose("Done")
		checkState(t, "chosen", p.state(), map[string]any{"query": "status:done", "selected": "Done"})

		p.clearToast()
		p.answer(okAnswer)
		p.click("delete-query")
		p.takeDialogs()
		checkState(t, "deleted", p.state(), map[string]any{
			"toast": storeFailed, "options": []string{heading, "Blocked=Blocked"},
		})
	})

	t.Run("reading and writing refused", func(t *testing.T) {
		t.Parallel()
		base := serveTasks(top, tasksDir)
		p := b.openTab(t)
		// Before the script of the page, which reads localStorage once when it starts.
		p.addScript(`Storage.prototype.getItem = () => { throw new Error("blocked"); };
Storage.prototype.setItem = () => { throw new Error("blocked"); };`)
		p.navigate(base)
		checkState(t, "opened", p.state(), map[string]any{
			"boxShown": false, "options": []string{heading}, "rows": allRows(),
		})

		p.typeQuery("status:doing")
		p.answer(promptAnswer("Doing"))
		p.click("save-query")
		p.takeDialogs()
		checkState(t, "saved", p.state(), map[string]any{
			"toast": storeFailed, "boxShown": true, "options": []string{heading, "Doing=Doing"}, "selected": "Doing",
		})

		p.typeQuery("tag:all")
		p.choose("Doing")
		checkState(t, "chosen", p.state(), map[string]any{"query": "status:doing", "rows": doingRows})

		p.clearToast()
		p.answer(okAnswer)
		p.click("delete-query")
		p.takeDialogs()
		checkState(t, "deleted", p.state(), map[string]any{"toast": storeFailed, "boxShown": false})
	})
}

// openOn serves the task list on a port of its own for the subtest, and opens it in a new
// tab. The server lives until the top-level test ends.
func (b *testBrowser) openOn(t, top *testing.T, tasksDir string) (*browserPage, string) {
	t.Helper()
	base := serveTasks(top, tasksDir)
	p := b.openTab(t)
	p.navigate(base)
	return p, base
}
