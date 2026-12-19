package serve_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
)

// The browser tests of the requests the page sends to the server: the mo, new, and open
// buttons of each row, and the form to create a task. The server's replies are made by the
// test, so that the page's handling of each reply is checked without herdr or mo.

const (
	// countFetch counts the calls of fetch. A request the page sends is counted as soon as
	// the click or the key that sends it returns, while the server sees it later.
	countFetch = `(() => {
  const f = window.fetch;
  window.sakiTestFetchCount = 0;
  window.fetch = (...args) => {
    window.sakiTestFetchCount++;
    return f(...args);
  };
})();`
	moWindowName  = "saki-mo"
	failedRequest = "Failed to request: "
	failedMo      = "Failed to request opening in mo: "
	// Modifiers of the key events.
	modCtrl = 2
	modMeta = 4
	// keyCodeIME is the key code of a key pressed while an input method is composing text.
	keyCodeIME   = 229
	keyCodeEnter = 13
)

// fakeReply is a reply of the fake server to a request.
type fakeReply struct {
	status int
	body   string
	// cut closes the connection with a broken response instead of replying, so that the
	// page's fetch fails. Closing it without a response would make Chrome send the request
	// again on a new connection.
	cut bool
	// hold makes the reply wait until release is closed. received is closed when the request
	// arrives.
	hold     bool
	release  chan struct{}
	received chan struct{}
}

// jsonReply is a reply of the status with the JSON of the body.
func jsonReply(status int, body map[string]any) *fakeReply {
	b, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return &fakeReply{status: status, body: string(b)}
}

// result is the reply of 200 with the result and the message.
func result(r, message string) *fakeReply {
	return jsonReply(http.StatusOK, map[string]any{"result": r, "message": message})
}

// held makes the reply wait until the test releases it.
func held(r *fakeReply) *fakeReply {
	r.hold = true
	r.release = make(chan struct{})
	r.received = make(chan struct{})
	return r
}

type fakeRequest struct {
	Path string
	Body map[string]any
}

// fakeEndpoints answers the requests the page sends, with the replies queued by the test for
// each path, and records them.
type fakeEndpoints struct {
	mu         sync.Mutex
	replies    map[string][]*fakeReply
	requests   []fakeRequest
	unexpected []string
}

func (f *fakeEndpoints) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The body is read to the end first: the server watches for the client going away, which
	// cancels the context a held reply waits on, only after that.
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	var body map[string]any
	_ = json.Unmarshal(b, &body)
	f.mu.Lock()
	f.requests = append(f.requests, fakeRequest{Path: r.URL.Path, Body: body})
	queue := f.replies[r.URL.Path]
	var rep *fakeReply
	if len(queue) > 0 {
		rep = queue[0]
		f.replies[r.URL.Path] = queue[1:]
	} else {
		f.unexpected = append(f.unexpected, r.URL.Path+" "+string(b))
	}
	f.mu.Unlock()
	if rep == nil {
		http.Error(w, "no reply", http.StatusInternalServerError)
		return
	}
	if rep.hold {
		close(rep.received)
		select {
		case <-rep.release:
		case <-r.Context().Done():
			return
		}
	}
	if rep.cut {
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		// Chrome doesn't send a request again once it has received the headers, and fails
		// the fetch on the conflicting Content-Length.
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\n"))
		_ = c.Close()
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rep.status)
	_, _ = io.WriteString(w, rep.body) //nolint:gosec // the body is a reply the test wrote, not input from a request
}

// reply queues the replies to the next requests of the path.
func (f *fakeEndpoints) reply(path string, replies ...*fakeReply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[path] = append(f.replies[path], replies...)
}

// takeRequests returns the requests received so far, and forgets them.
func (f *fakeEndpoints) takeRequests() []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.requests
	f.requests = nil
	return r
}

// requestTasks writes the tasks the request tests show. Their names differ from their
// directory names, so that what a button sends is told apart.
func requestTasks(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	for _, s := range []string{"a", "b", "c"} {
		writeBrowserTask(t, dir, "dir-"+s, fmt.Sprintf("name: Task %s\n", strings.ToUpper(s)))
	}
	return dir
}

// requestEnv is what the subtests of a top-level test share.
type requestEnv struct {
	b        *testBrowser
	top      *testing.T
	tasksDir string
	// moURL is the URL of a server standing for mo, on an origin of its own as mo's server is.
	moURL string
}

func newRequestEnv(t *testing.T) *requestEnv {
	t.Helper()
	b := startBrowser(t)
	mo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<!DOCTYPE html><title>mo</title>")
	}))
	t.Cleanup(mo.Close)
	return &requestEnv{b: b, top: t, tasksDir: requestTasks(t), moURL: mo.URL}
}

// requestPage is a tab showing the task list, whose requests are answered by fake.
type requestPage struct {
	*browserPage

	fake *fakeEndpoints
}

// open serves the task list with the fake endpoints on a port of its own for the subtest, and
// opens it in a new tab which counts the calls of fetch. script runs in the tab before the
// page's script, if it isn't empty.
func (e *requestEnv) open(t *testing.T, script string) *requestPage {
	t.Helper()
	f := &fakeEndpoints{replies: map[string][]*fakeReply{}}
	// The automatic update of the list is off: its requests would be counted by countFetch.
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", e.tasksDir, nil, nil, nil, nil, serve.WithReloadInterval(0))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mo", "/new", "/open", "/launch":
			f.ServeHTTP(w, r)
		default:
			h.ServeHTTP(w, r)
		}
	}))
	// The server lives until the top-level test ends, so that no later subtest gets its port.
	e.top.Cleanup(srv.Close)
	t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.unexpected) > 0 {
			t.Errorf("requests without a reply: %v", f.unexpected)
		}
		for path, queue := range f.replies {
			if len(queue) > 0 {
				t.Errorf("replies to %s left unused: %d", path, len(queue))
			}
		}
	})
	p := e.b.openTab(t)
	p.addScript(countFetch)
	if script != "" {
		p.addScript(script)
	}
	p.navigate(srv.URL + "/")
	return &requestPage{browserPage: p, fake: f}
}

// clickRow clicks the button of the kind (mo, new, or open) of the task's row.
func (p *requestPage) clickRow(dir, kind string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.querySelector('tr[data-dir=%s] .%s-button').click()`, jsString(dir), kind))
}

// waitToast waits until a toast is shown, and returns its text. Call clearToast before the
// action showing it.
func (p *requestPage) waitToast() string {
	p.t.Helper()
	s := p.waitState(func(s *pageState) bool { return s.Toast != nil })
	if s.Toast == nil {
		p.t.Fatal("no toast is shown")
	}
	return *s.Toast
}

// checkRequests checks the requests the server has received since the last check.
func (p *requestPage) checkRequests(label string, want ...fakeRequest) {
	p.t.Helper()
	if want == nil {
		want = []fakeRequest{}
	}
	got := p.fake.takeRequests()
	if got == nil {
		got = []fakeRequest{}
	}
	if diff := cmp.Diff(want, got); diff != "" {
		p.t.Errorf("%s: the requests differ (-want +got):\n%s", label, diff)
	}
}

// waitReceived waits until the held reply's request has arrived.
func (p *requestPage) waitReceived(r *fakeReply) {
	p.t.Helper()
	select {
	case <-r.received:
	case <-time.After(waitTimeout):
		p.t.Fatal("the request didn't arrive")
	}
}

// moTabs returns the tabs this tab has opened.
func (p *requestPage) moTabs() []*target.Info {
	p.t.Helper()
	infos, err := chromedp.Targets(p.ctx)
	if err != nil {
		p.t.Fatal(err)
	}
	me := chromedp.FromContext(p.ctx).Target.TargetID
	var tabs []*target.Info
	for _, info := range infos {
		if info.Type == "page" && info.OpenerID == me {
			tabs = append(tabs, info)
		}
	}
	return tabs
}

// waitMoTabs waits until the tabs this tab has opened satisfy cond, and returns them.
func (p *requestPage) waitMoTabs(label string, cond func([]*target.Info) bool) []*target.Info {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		tabs := p.moTabs()
		if cond(tabs) {
			return tabs
		}
		if time.Now().After(deadline) {
			urls := make([]string, 0, len(tabs))
			for _, tab := range tabs {
				urls = append(urls, tab.URL)
			}
			p.t.Fatalf("%s: the tabs opened for mo are %v", label, urls)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitMoTab waits until the only tab opened for mo shows the URL, and returns its target ID.
func (p *requestPage) waitMoTab(label, u string) target.ID {
	p.t.Helper()
	tabs := p.waitMoTabs(label, func(tabs []*target.Info) bool { return len(tabs) == 1 && tabs[0].URL == u })
	return tabs[0].TargetID
}

// windowName returns the window name of the tab.
func (p *requestPage) windowName(id target.ID) string {
	p.t.Helper()
	// The tab is left open when the context is canceled.
	ctx, cancel := chromedp.NewContext(p.ctx, chromedp.WithTargetID(id), chromedp.WithDetachOnCancel())
	defer cancel()
	name, err := chromedp.Run(ctx, chromedp.Evaluate[string]("window.name"))
	if err != nil {
		p.t.Fatal(err)
	}
	return name
}

// waitNoMoTab waits until no tab opened for mo is left.
func (p *requestPage) waitNoMoTab(label string) {
	p.t.Helper()
	p.waitMoTabs(label, func(tabs []*target.Info) bool { return len(tabs) == 0 })
}

// pressEnter presses Enter in the focused element with the modifiers and the key code.
func (p *requestPage) pressEnter(modifiers, keyCode int64) {
	p.t.Helper()
	for _, typ := range []input.DispatchKeyEventType{input.DispatchKeyEventTypeKeyDown, input.DispatchKeyEventTypeKeyUp} {
		params := input.DispatchKeyEventParams{
			Type: typ, Key: "Enter", Code: "Enter", WindowsVirtualKeyCode: keyCode, Modifiers: modifiers,
		}
		if typ == input.DispatchKeyEventTypeKeyDown {
			// Without the text, Enter alone inserts no newline.
			params.Text = "\r"
		}
		if _, err := chromedp.Call(p.ctx, input.DispatchKeyEvent, params); err != nil {
			p.t.Fatal(err)
		}
	}
}

func taskBody(dir string) map[string]any {
	return map[string]any{"task": dir}
}

func launchBody(text, kind string) map[string]any {
	return map[string]any{"text": text, "kind": kind}
}

func TestBrowserMo(t *testing.T) { //nolint:funlen,cyclop // one scenario per subtest
	t.Parallel()
	e := newRequestEnv(t)
	opened := func(message, u string) *fakeReply {
		return result("opened", message).withURL(u)
	}

	t.Run("opened", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, "")
		p.fake.reply("/mo", opened("Opened A", e.moURL+"/dir-a"))
		p.clearToast()
		p.clickRow("dir-a", "mo")
		tab := p.waitMoTab("opened", e.moURL+"/dir-a")
		if got := p.windowName(tab); got != moWindowName {
			t.Errorf("the name of the tab for mo is %q, want %q", got, moWindowName)
		}
		p.checkRequests("opened", fakeRequest{Path: "/mo", Body: taskBody("dir-a")})
		checkState(t, "opened", p.state(), map[string]any{"toast": nil})

		// Another task's documents replace the page in the same tab.
		p.fake.reply("/mo", opened("Opened B", e.moURL+"/dir-b"))
		p.clickRow("dir-b", "mo")
		if got := p.waitMoTab("another task", e.moURL+"/dir-b"); got != tab {
			t.Errorf("another tab %s was opened rather than %s", got, tab)
		}
		p.checkRequests("another task", fakeRequest{Path: "/mo", Body: taskBody("dir-b")})
		checkState(t, "another task", p.state(), map[string]any{"toast": nil})
	})

	failures := []struct {
		name  string
		reply *fakeReply
		toast string
	}{
		{name: "result", reply: result("error", "mo failed"), toast: "mo failed"},
		{name: "opened without url", reply: result("opened", "no url"), toast: "no url"},
		// The page has to check the status: the body would open the documents.
		{
			name:  "not 200",
			reply: jsonReply(http.StatusBadRequest, map[string]any{"result": "opened", "message": "bad", "url": e.moURL + "/x"}),
			toast: failedMo + "HTTP 400",
		},
		{name: "not JSON", reply: &fakeReply{status: http.StatusOK, body: "not json"}, toast: failedMo + "HTTP 200"},
		{
			name:  "no message",
			reply: jsonReply(http.StatusOK, map[string]any{"result": "opened", "url": e.moURL + "/x"}),
			toast: failedMo + "HTTP 200",
		},
	}
	for _, tt := range failures {
		t.Run("failure: "+tt.name, func(t *testing.T) {
			t.Parallel()
			p := e.open(t, "")
			p.fake.reply("/mo", tt.reply)
			p.clearToast()
			p.clickRow("dir-a", "mo")
			if got := p.waitToast(); got != tt.toast {
				t.Errorf("toast = %q, want %q", got, tt.toast)
			}
			// The blank tab opened for the request is closed.
			p.waitNoMoTab("failed")
		})
	}

	t.Run("failure: the request fails", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, "")
		p.fake.reply("/mo", &fakeReply{cut: true})
		p.clearToast()
		p.clickRow("dir-a", "mo")
		if got := p.waitToast(); !strings.HasPrefix(got, failedMo) || strings.HasPrefix(got, failedMo+"HTTP") {
			t.Errorf("toast = %q, want the error of the fetch", got)
		}
		p.waitNoMoTab("failed")
	})

	t.Run("failure keeps the tab showing mo", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, "")
		p.fake.reply("/mo", opened("Opened A", e.moURL+"/dir-a"))
		p.clickRow("dir-a", "mo")
		tab := p.waitMoTab("opened", e.moURL+"/dir-a")

		p.fake.reply("/mo", result("error", "mo failed"))
		p.clearToast()
		p.clickRow("dir-b", "mo")
		if got := p.waitToast(); got != "mo failed" {
			t.Errorf("toast = %q, want mo failed", got)
		}
		// The tab is still there: the next documents are shown in it.
		p.fake.reply("/mo", opened("Opened C", e.moURL+"/dir-c"))
		p.clickRow("dir-c", "mo")
		if got := p.waitMoTab("after the failure", e.moURL+"/dir-c"); got != tab {
			t.Errorf("the tab %s was closed, and %s was opened", tab, got)
		}
	})

	t.Run("replies in a different order", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, "")
		a := held(result("error", "A failed"))
		p.fake.reply("/mo", a, opened("Opened B", e.moURL+"/dir-b"))
		p.clickRow("dir-a", "mo")
		p.waitReceived(a)
		p.clickRow("dir-b", "mo")
		tab := p.waitMoTab("B opened", e.moURL+"/dir-b")

		p.clearToast()
		close(a.release)
		if got := p.waitToast(); got != "A failed" {
			t.Errorf("toast = %q, want A failed", got)
		}
		// A's failure doesn't close the tab B's documents are shown in.
		p.fake.reply("/mo", opened("Opened C", e.moURL+"/dir-c"))
		p.clickRow("dir-c", "mo")
		if got := p.waitMoTab("after A failed", e.moURL+"/dir-c"); got != tab {
			t.Errorf("the tab %s was closed, and %s was opened", tab, got)
		}
		p.checkRequests("requests",
			fakeRequest{Path: "/mo", Body: taskBody("dir-a")},
			fakeRequest{Path: "/mo", Body: taskBody("dir-b")},
			fakeRequest{Path: "/mo", Body: taskBody("dir-c")},
		)
	})

	t.Run("the browser blocks the tab", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, `window.open = () => null;`)
		u := e.moURL + "/dir-a"
		p.fake.reply("/mo", opened("Opened A", u))
		p.clearToast()
		p.clickRow("dir-a", "mo")
		want := "The browser blocked the tab for mo. Open " + u
		if got := p.waitToast(); got != want {
			t.Errorf("toast = %q, want %q", got, want)
		}
	})
}

// withURL adds the url to the JSON body of the reply.
func (r *fakeReply) withURL(u string) *fakeReply {
	var body map[string]any
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		panic(err)
	}
	body["url"] = u
	return jsonReply(r.status, body)
}

func TestBrowserSessionButtons(t *testing.T) { //nolint:funlen,cyclop // one scenario per subtest
	t.Parallel()
	e := newRequestEnv(t)

	kinds := []struct {
		kind    string
		pending string
		success string
	}{
		{kind: "new", pending: "Starting...", success: "started"},
		{kind: "open", pending: "Opening...", success: "focused"},
	}
	for _, k := range kinds {
		path := "/" + k.kind
		key := "dir-a/" + k.kind

		t.Run(k.kind+": waiting for the reply", func(t *testing.T) {
			t.Parallel()
			p := e.open(t, "")
			r := held(result(k.success, "Done A"))
			p.fake.reply(path, r)
			p.clearToast()
			p.clickRow("dir-a", k.kind)
			checkState(t, "waiting", p.state(), map[string]any{"fetchCount": 1})
			s := p.state()
			if s.Buttons[key] != k.pending+" (disabled)" {
				t.Errorf("the button is %q while waiting, want %q", s.Buttons[key], k.pending+" (disabled)")
			}
			if s.Buttons["dir-b/"+k.kind] != k.kind {
				t.Errorf("the button of another row is %q, want %q", s.Buttons["dir-b/"+k.kind], k.kind)
			}
			// The button can't be clicked again.
			p.clickRow("dir-a", k.kind)
			checkState(t, "clicked again", p.state(), map[string]any{"fetchCount": 1})

			close(r.release)
			if got := p.waitToast(); got != "Done A" {
				t.Errorf("toast = %q, want Done A", got)
			}
			if got := p.state().Buttons[key]; got != k.kind {
				t.Errorf("the button is %q after the reply, want %q", got, k.kind)
			}
			p.checkRequests("requests", fakeRequest{Path: path, Body: taskBody("dir-a")})
		})

		replies := []struct {
			name  string
			reply *fakeReply
			toast string
		}{
			{name: "failure", reply: result("error", "Failed A"), toast: "Failed A"},
			{name: "not 200", reply: jsonReply(http.StatusBadRequest, map[string]any{"result": k.success, "message": "bad"}), toast: failedRequest + "HTTP 400"},
			{name: "not JSON", reply: &fakeReply{status: http.StatusOK, body: "not json"}, toast: failedRequest + "HTTP 200"},
			{name: "no message", reply: jsonReply(http.StatusOK, map[string]any{"result": k.success}), toast: failedRequest + "HTTP 200"},
		}
		for _, tt := range replies {
			t.Run(k.kind+": "+tt.name, func(t *testing.T) {
				t.Parallel()
				p := e.open(t, "")
				p.fake.reply(path, tt.reply)
				p.clearToast()
				p.clickRow("dir-a", k.kind)
				if got := p.waitToast(); got != tt.toast {
					t.Errorf("toast = %q, want %q", got, tt.toast)
				}
				if got := p.state().Buttons[key]; got != k.kind {
					t.Errorf("the button is %q after the reply, want %q", got, k.kind)
				}
			})
		}

		t.Run(k.kind+": the request fails", func(t *testing.T) {
			t.Parallel()
			p := e.open(t, "")
			p.fake.reply(path, &fakeReply{cut: true})
			p.clearToast()
			p.clickRow("dir-a", k.kind)
			if got := p.waitToast(); !strings.HasPrefix(got, failedRequest) || strings.HasPrefix(got, failedRequest+"HTTP") {
				t.Errorf("toast = %q, want the error of the fetch", got)
			}
			if got := p.state().Buttons[key]; got != k.kind {
				t.Errorf("the button is %q after the failure, want %q", got, k.kind)
			}
		})
	}
}

// TestBrowserNewResults checks how the page tells the results of a new button: focusing the
// pane of a session already starting in the task's tab is a success, and a task with a
// session (has_session) is a failure.
func TestBrowserNewResults(t *testing.T) {
	t.Parallel()
	e := newRequestEnv(t)
	tests := []struct {
		name    string
		reply   *fakeReply
		success bool
	}{
		{name: "focused", reply: result("focused", "Focused the pane in the tab task dir-a"), success: true},
		{name: "has_session", reply: result("has_session", "dir-a already has a session: use open"), success: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := e.open(t, "")
			p.fake.reply("/new", tt.reply)
			p.clearToast()
			p.clickRow("dir-a", "new")
			toast := p.waitToast()
			var body map[string]any
			if err := json.Unmarshal([]byte(tt.reply.body), &body); err != nil {
				t.Fatal(err)
			}
			if toast != body["message"] {
				t.Errorf("toast = %q, want %q", toast, body["message"])
			}
			s := p.state()
			if s.ToastSucceeded == nil {
				t.Errorf("the toast isn't shown")
			} else if *s.ToastSucceeded != tt.success {
				t.Errorf("toast succeeded = %t, want %t", *s.ToastSucceeded, tt.success)
			}
			if got := s.Buttons["dir-a/new"]; got != "new" {
				t.Errorf("the button is %q after the reply, want new", got)
			}
		})
	}
}

func TestBrowserLaunchForm(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	e := newRequestEnv(t)
	const pr = "https://github.com/o/r/pull/1"

	t.Run("button label", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, "")
		checkState(t, "initial", p.state(), map[string]any{"launchLabel": "Create task", "launchDisabled": true})
		tests := []struct {
			text     string
			label    string
			disabled bool
		}{
			{text: " \n\t\u3000", label: "Create task", disabled: true},
			{text: "fix it", label: "Create task"},
			{text: pr, label: "Review PR"},
			{text: " \n" + pr + "/files\n ", label: "Review PR"},
			{text: pr + "?tab=x", label: "Review PR"},
			{text: pr + "#issuecomment-2", label: "Review PR"},
			{text: "\u0085" + pr + "\u0085", label: "Review PR"},
			{text: "http://github.com/o/r/pull/1", label: "Create task"},
			{text: "https://github.com/o/./pull/1", label: "Create task"},
			{text: "https://github.com/o/../pull/1", label: "Create task"},
			{text: pr + " please", label: "Create task"},
			{text: "https://github.com/o/r/issues/1", label: "Create task"},
			{text: "notify " + pr, label: "Notify"},
			{text: "notify\nhttps://example.com", label: "Notify"},
			{text: "Notify " + pr, label: "Create task"},
			{text: "notify http://example.com", label: "Create task"},
			{text: "", label: "Create task", disabled: true},
		}
		for _, tt := range tests {
			p.typeInto("launch-text", tt.text)
			checkState(t, fmt.Sprintf("text %q", tt.text), p.state(), map[string]any{
				"launchLabel": tt.label, "launchDisabled": tt.disabled,
			})
		}
	})

	t.Run("keys that don't send", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, "")
		p.typeInto("launch-text", "fix it")
		p.pressEnter(0, keyCodeEnter)
		checkState(t, "enter", p.state(), map[string]any{"launchText": "fix it\n", "fetchCount": 0})
		for _, mod := range []int64{modCtrl, modMeta} {
			p.typeInto("launch-text", "fix it")
			p.pressEnter(mod, keyCodeIME)
			checkState(t, fmt.Sprintf("composing, modifiers %d", mod), p.state(), map[string]any{"fetchCount": 0})
			p.typeInto("launch-text", " \n ")
			p.pressEnter(mod, keyCodeEnter)
			checkState(t, fmt.Sprintf("blank text, modifiers %d", mod), p.state(), map[string]any{"fetchCount": 0})
		}
	})

	t.Run("send while sending", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, "")
		r := held(result("started", "Started"))
		p.fake.reply("/launch", r)
		p.typeInto("launch-text", "fix it")
		p.clearToast()
		p.click("launch-button")
		checkState(t, "sending", p.state(), map[string]any{
			"launchLabel": "Starting...", "launchDisabled": true, "fetchCount": 1,
		})
		// Only the keys reach the sending check: the button can't be clicked.
		p.pressEnter(modCtrl, keyCodeEnter)
		p.pressEnter(modMeta, keyCodeEnter)
		// The text can be changed while sending, but the label stays.
		p.typeInto("launch-text", "notify "+pr)
		checkState(t, "sent again", p.state(), map[string]any{
			"launchLabel": "Starting...", "launchDisabled": true, "fetchCount": 1,
		})

		close(r.release)
		if got := p.waitToast(); got != "Started" {
			t.Errorf("toast = %q, want Started", got)
		}
		// The text changed after sending is kept.
		checkState(t, "replied", p.state(), map[string]any{
			"launchText": "notify " + pr, "launchLabel": "Notify", "launchDisabled": false,
		})
		p.checkRequests("requests", fakeRequest{Path: "/launch", Body: launchBody("fix it", "task")})
	})

	sends := []struct {
		name    string
		text    string
		kind    string
		pending string
		send    func(p *requestPage)
		reply   *fakeReply
		toast   string
		cleared bool
	}{
		{name: "started", text: "fix it", kind: "task", pending: "Starting...", send: clickLaunch, reply: result("started", "Started"), toast: "Started", cleared: true},
		{name: "review with ctrl+enter", text: " " + pr + "\n", kind: "review", pending: "Starting...", send: ctrlEnter, reply: result("started", "Reviewing"), toast: "Reviewing", cleared: true},
		{name: "review already in a tab", text: pr, kind: "review", pending: "Starting...", send: clickLaunch, reply: result("focused_existing", "Focused"), toast: "Focused", cleared: true},
		{name: "notify with cmd+enter", text: "notify " + pr, kind: "notify", pending: "Notifying...", send: metaEnter, reply: result("notified", "Notified"), toast: "Notified", cleared: true},
		{name: "partially notified", text: "notify " + pr, kind: "notify", pending: "Notifying...", send: clickLaunch, reply: result("partially_notified", "Partly"), toast: "Partly", cleared: true},
		{name: "failure", text: "fix it", kind: "task", pending: "Starting...", send: clickLaunch, reply: result("error", "Failed"), toast: "Failed"},
		{name: "not 200", text: "fix it", kind: "task", pending: "Starting...", send: clickLaunch, reply: jsonReply(http.StatusBadRequest, map[string]any{"result": "started", "message": "bad"}), toast: failedRequest + "HTTP 400"},
		{name: "not JSON", text: "fix it", kind: "task", pending: "Starting...", send: clickLaunch, reply: &fakeReply{status: http.StatusOK, body: "not json"}, toast: failedRequest + "HTTP 200"},
		{name: "no message", text: "fix it", kind: "task", pending: "Starting...", send: clickLaunch, reply: jsonReply(http.StatusOK, map[string]any{"result": "started"}), toast: failedRequest + "HTTP 200"},
	}
	for _, tt := range sends {
		t.Run("send: "+tt.name, func(t *testing.T) {
			t.Parallel()
			p := e.open(t, "")
			r := held(tt.reply)
			p.fake.reply("/launch", r)
			p.typeInto("launch-text", tt.text)
			p.clearToast()
			tt.send(p)
			checkState(t, "sending", p.state(), map[string]any{
				"launchLabel": tt.pending, "launchDisabled": true, "fetchCount": 1, "launchText": tt.text,
			})
			close(r.release)
			if got := p.waitToast(); got != tt.toast {
				t.Errorf("toast = %q, want %q", got, tt.toast)
			}
			want := map[string]any{"launchText": tt.text, "launchDisabled": false}
			if tt.cleared {
				want = map[string]any{"launchText": "", "launchLabel": "Create task", "launchDisabled": true}
			}
			checkState(t, "replied", p.state(), want)
			p.checkRequests("requests", fakeRequest{Path: "/launch", Body: launchBody(tt.text, tt.kind)})
		})
	}

	t.Run("send: the request fails", func(t *testing.T) {
		t.Parallel()
		p := e.open(t, "")
		p.fake.reply("/launch", &fakeReply{cut: true})
		p.typeInto("launch-text", "fix it")
		p.clearToast()
		clickLaunch(p)
		if got := p.waitToast(); !strings.HasPrefix(got, failedRequest) || strings.HasPrefix(got, failedRequest+"HTTP") {
			t.Errorf("toast = %q, want the error of the fetch", got)
		}
		checkState(t, "failed", p.state(), map[string]any{
			"launchText": "fix it", "launchLabel": "Create task", "launchDisabled": false,
		})
	})
}

func clickLaunch(p *requestPage) {
	p.t.Helper()
	p.click("launch-button")
}

func ctrlEnter(p *requestPage) {
	p.t.Helper()
	p.pressEnter(modCtrl, keyCodeEnter)
}

func metaEnter(p *requestPage) {
	p.t.Helper()
	p.pressEnter(modMeta, keyCodeEnter)
}
