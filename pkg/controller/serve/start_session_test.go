package serve_test

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// startingTasksDir returns tasks without a session: one and two, and a review of pr-review.
func startingTasksDir(t *testing.T) string {
	t.Helper()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "one", "name: one\n")
	writeTask(t, dir, "two", "name: two\n")
	writeTask(t, dir, "review_o_r_1", "name: review_o_r_1\ntype: pr-review\npull_requests:\n  - https://github.com/o/r/pull/1\n")
	return dir
}

func newStartingHandler(t *testing.T, f *fakeHerdr) http.Handler {
	t.Helper()
	return serve.NewHandler(slog.New(slog.DiscardHandler), "", startingTasksDir(t), nil, f, nil, newLauncher(f))
}

// postSession sends a new or open request for the task.
func postSession(t *testing.T, h http.Handler, path, task string) focusResult {
	t.Helper()
	if path == "/new" {
		return postNew(t, h, task)
	}
	return postFocusTask(t, h, task)
}

// waitCall waits until herdr has been called with call.
func waitCall(t *testing.T, f *fakeHerdr, call string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		ok := slices.Contains(f.calls, call)
		f.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("herdr wasn't called with %q", call)
		}
		time.Sleep(time.Millisecond)
	}
}

func countCalls(f *fakeHerdr, prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// TestStartSessionAlreadyStarting sends a second new or open request for a task while a new
// session is being started for it: no other session is started.
func TestStartSessionAlreadyStarting(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		first  string
		second string
	}{
		{name: "new while new", first: "/new", second: "/new"},
		{name: "open while new", first: "/new", second: "/open"},
		{name: "new while open", first: "/open", second: "/new"},
		{name: "open while open", first: "/open", second: "/open"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			release := make(chan struct{})
			f := &fakeHerdr{startRelease: release}
			h := newStartingHandler(t, f)
			var first focusResult
			var wg sync.WaitGroup
			wg.Go(func() {
				first = postSession(t, h, tt.first, "one")
			})
			waitCall(t, f, "agent start w1:p9")
			got := postSession(t, h, tt.second, "one")
			want := focusResult{Result: "already_starting", Message: "A new session of one is already starting"}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("second request (-want +got):\n%s", diff)
			}
			// Another task isn't held up by it: its session is started too.
			var other focusResult
			wg.Go(func() {
				other = postSession(t, h, tt.second, "two")
			})
			waitCall(t, f, "tab create w1 /repo/saki task two")
			close(release)
			wg.Wait()
			if other.Result != "started" {
				t.Errorf("another task = %+v, want started", other)
			}
			if first.Result != "started" {
				t.Errorf("first request = %+v, want started", first)
			}
			if n := countCalls(f, "tab create w1 /repo/saki task one"); n != 1 {
				t.Errorf("created %d tabs for one, want 1", n)
			}
			// Once the first has finished, a new request starts another session.
			if got := postNew(t, h, "one"); got.Result != "started" {
				t.Errorf("new after the start = %+v, want started", got)
			}
		})
	}
}

// TestStartSessionAlreadyStartingWhileLooking sends a new or open request for a task while
// an open request for it is looking for a pane in the task's tab: it's marked before looking,
// so no other session is started.
func TestStartSessionAlreadyStartingWhileLooking(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/new", "/open"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			listed := make(chan struct{})
			release := make(chan struct{})
			f := &fakeHerdr{agentsListed: listed, agentsRelease: release}
			h := newStartingHandler(t, f)
			var first focusResult
			var wg sync.WaitGroup
			wg.Go(func() {
				first = postFocusTask(t, h, "one")
			})
			<-listed
			got := postSession(t, h, path, "one")
			want := focusResult{Result: "already_starting", Message: "A new session of one is already starting"}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("second request (-want +got):\n%s", diff)
			}
			if n := countCalls(f, "tab create"); n != 0 {
				t.Errorf("created %d tabs while the first was looking, want 0", n)
			}
			close(release)
			wg.Wait()
			if first.Result != "started" {
				t.Errorf("first request = %+v, want started", first)
			}
		})
	}
}

// TestStartSessionAfterFailure starts a session again after a start failed.
func TestStartSessionAfterFailure(t *testing.T) {
	t.Parallel()
	f := &fakeHerdr{createErr: errors.New("boom")}
	h := newStartingHandler(t, f)
	if got := postNew(t, h, "one"); got.Result != "error" {
		t.Fatalf("first request = %+v, want error", got)
	}
	f.mu.Lock()
	f.createErr = nil
	f.mu.Unlock()
	if got := postNew(t, h, "one"); got.Result != "started" {
		t.Errorf("request after the failure = %+v, want started", got)
	}
}

// TestOpenWithoutSessionFocusesTab opens a task without a session whose tab has Claude Code:
// the session started for it before, which hasn't written its ID yet, or a session started
// from the new task form. Its pane is focused whether or not herdr knows its session, in
// any workspace.
func TestOpenWithoutSessionFocusesTab(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		session string
	}{
		{name: "unknown session"},
		{name: "known session", session: "e3b0c442-98fc-4c14-9afb-f4c8996fb924"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &fakeHerdr{
				agents: []herdr.Agent{
					{PaneID: "w1:p2", Kind: "claude", TabID: "w1:t2"},
					{PaneID: "w3:p4", Kind: "claude", SessionID: tt.session, TabID: "w3:t4"},
				},
				tabs: []herdr.Tab{
					{TabID: "w1:t2", Label: "task two", WorkspaceID: "w1"},
					{TabID: "w3:t4", Label: "task one", WorkspaceID: "w3"},
				},
			}
			got := postFocusTask(t, newStartingHandler(t, f), "one")
			want := focusResult{Result: "focused", Message: "Focused the pane in the tab task one"}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]string{"w3:p4"}, f.focused); diff != "" {
				t.Errorf("focused (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]string{"tab list"}, f.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
			// The new button focuses it too, rather than starting a second session.
			f.focused = nil
			if got := postNew(t, newStartingHandler(t, f), "one"); got != want {
				t.Errorf("new = %+v, want %+v", got, want)
			}
			if diff := cmp.Diff([]string{"w3:p4"}, f.focused); diff != "" {
				t.Errorf("focused by new (-want +got):\n%s", diff)
			}
		})
	}
}

// TestNewWithSession clicks the new button of a task with a session: it's refused without
// calling herdr, and parent_session alone doesn't count as a session.
func TestNewWithSession(t *testing.T) {
	t.Parallel()
	f := &fakeHerdr{}
	dir := emptyTasksDir(t)
	writeTask(t, dir, "one", "name: one\nsession: s1\n")
	writeTask(t, dir, "draft", "name: draft\nparent_session: s1\n")
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, nil, newLauncher(f))
	got := postNew(t, h, "one")
	want := focusResult{
		Result:  "has_session",
		Message: "one already has a session: use open. To start over with a clean context, run /clear in its pane",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("response (-want +got):\n%s", diff)
	}
	if len(f.calls) != 0 {
		t.Errorf("herdr was called: %v", f.calls)
	}
	if got := postNew(t, h, "draft"); got.Result != "started" {
		t.Errorf("new of a task with only parent_session = %+v, want started", got)
	}
}

// TestOpenWithoutSessionStarts opens a task without a session whose tab has no Claude Code:
// a new session is started.
func TestOpenWithoutSessionStarts(t *testing.T) {
	t.Parallel()
	f := &fakeHerdr{
		agents: []herdr.Agent{
			{PaneID: "w1:p2", Kind: "codex", TabID: "w1:t2"},
			{PaneID: "w1:p3", Kind: "claude", TabID: "w1:t3"},
		},
		tabs: []herdr.Tab{
			{TabID: "w1:t2", Label: "task one", WorkspaceID: "w1"},
			{TabID: "w1:t3", Label: "task two", WorkspaceID: "w1"},
		},
	}
	got := postFocusTask(t, newStartingHandler(t, f), "one")
	if got.Result != "started" {
		t.Errorf("response = %+v, want started", got)
	}
	wantCalls := []string{"tab list", "pane get w1:p1", "tab create w1 /repo/saki task one", "agent start w1:p9", "agent prompt"}
	if diff := cmp.Diff(wantCalls, f.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
}

// TestOpenWithoutSessionAfterBlocked opens a task without a session again after the start
// was blocked: Claude Code, which didn't get the prompt, is in the task's tab, and it's
// focused.
func TestOpenWithoutSessionAfterBlocked(t *testing.T) {
	t.Parallel()
	f := &fakeHerdr{promptErr: blocked()}
	h := newStartingHandler(t, f)
	if got := postFocusTask(t, h, "one"); got.Result != "blocked" {
		t.Fatalf("first request = %+v, want blocked", got)
	}
	f.mu.Lock()
	f.agents = []herdr.Agent{{PaneID: "w1:p9", Kind: "claude", TabID: "w1:tN"}}
	f.mu.Unlock()
	got := postFocusTask(t, h, "one")
	want := focusResult{Result: "focused", Message: "Focused the pane in the tab task one"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("second request (-want +got):\n%s", diff)
	}
	if n := countCalls(f, "tab create"); n != 1 {
		t.Errorf("created %d tabs, want 1", n)
	}
}

// TestOpenWithoutSessionNotStarted checks the open requests for a task without a session that
// start no session.
func TestOpenWithoutSessionNotStarted(t *testing.T) {
	t.Parallel()
	notRunning := &herdr.Error{Code: herdr.CodeServerNotRunning, Message: "not running"}
	claudeInTab := []herdr.Agent{{PaneID: "w1:p2", Kind: "claude", TabID: "w1:t2"}}
	tests := []struct {
		name       string
		paneID     string
		herdr      *fakeHerdr
		want       focusResult
		agentLists int
	}{
		{
			name:   "outside herdr",
			paneID: "-",
			herdr:  &fakeHerdr{listErr: notRunning},
			want:   focusResult{Result: "outside_herdr", Message: "saki serve isn't running in a herdr pane"},
		},
		{
			name:       "herdr not running",
			herdr:      &fakeHerdr{listErr: notRunning},
			want:       focusResult{Result: "unavailable", Message: "herdr isn't running"},
			agentLists: 1,
		},
		{
			name:       "agents fail",
			herdr:      &fakeHerdr{listErr: errors.New("boom")},
			want:       focusResult{Result: "error", Message: "Failed to focus the pane: boom"},
			agentLists: 1,
		},
		{
			name:       "tabs fail",
			herdr:      &fakeHerdr{agents: claudeInTab, tabsErr: errors.New("boom")},
			want:       focusResult{Result: "error", Message: "Failed to focus the pane: boom"},
			agentLists: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := newLauncher(tt.herdr)
			if tt.paneID == "-" {
				l.PaneID = ""
			}
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", startingTasksDir(t), nil, tt.herdr, nil, l)
			got := postFocusTask(t, h, "one")
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if tt.herdr.agentLists != tt.agentLists {
				t.Errorf("ListAgents was called %d times, want %d", tt.herdr.agentLists, tt.agentLists)
			}
			if n := countCalls(tt.herdr, "tab create"); n != 0 {
				t.Errorf("created %d tabs, want 0", n)
			}
		})
	}
}

// TestStartSessionReview starts a review of pr-review as before: two requests at once don't
// return already_starting, but the second focuses the tab the first created.
func TestStartSessionReview(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	f := &fakeHerdr{startRelease: release, workspaces: []herdr.Workspace{{WorkspaceID: "w1", Label: "r"}}}
	h := newStartingHandler(t, f)
	var first focusResult
	var wg sync.WaitGroup
	wg.Go(func() {
		first = postNew(t, h, "review_o_r_1")
	})
	waitCall(t, f, "agent start w1:p9")
	got := postFocusTask(t, h, "review_o_r_1")
	if got.Result != "focused_existing" {
		t.Errorf("second request = %+v, want focused_existing", got)
	}
	close(release)
	wg.Wait()
	if first.Result != "started" {
		t.Errorf("first request = %+v, want started", first)
	}
	if f.agentLists != 0 {
		t.Errorf("ListAgents was called %d times, want 0", f.agentLists)
	}
}
