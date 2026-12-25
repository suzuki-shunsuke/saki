package serve_test

import (
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// TestParent clicks the parent button of the task "draft", which has parent_session.
func TestParent(t *testing.T) { //nolint:funlen,cyclop // one table of cases
	t.Parallel()
	resumePane := []herdr.Agent{{PaneID: "w1:p5", Kind: "claude", SessionID: resumeSession}}
	tests := []struct {
		name string
		// tasks are the task.yaml of the tasks by their directory names.
		tasks  map[string]string
		task   string
		agents []herdr.Agent
		tabs   []herdr.Tab
		// noLauncher clicks it without a launcher, which only finds panes.
		noLauncher bool
		// outsideHerdr runs saki serve outside herdr.
		outsideHerdr bool
		want         focusResult
		calls        []string
		focused      []string
	}{
		{
			name:  "unknown task",
			tasks: map[string]string{"draft": "name: draft\nparent_session: " + resumeSession + "\n"},
			task:  "three",
			want:  focusResult{Result: "unknown_task", Message: "three isn't found"},
		},
		{
			name:  "no parent_session",
			tasks: map[string]string{"draft": "name: draft\n"},
			task:  "draft",
			want:  focusResult{Result: "no_parent_session", Message: "draft has no parent_session"},
		},
		{
			// The task the session created draft from has it as its session: it's opened as
			// the open button of that task does.
			name: "the pane of the original task",
			tasks: map[string]string{
				"src":   "name: src\nsession: " + resumeSession + "\n",
				"draft": "name: draft\nparent_session: " + resumeSession + "\n",
			},
			task:    "draft",
			agents:  resumePane,
			want:    focusResult{Result: "focused", Message: "Focused the pane of src"},
			focused: []string{"w1:p5"},
		},
		{
			name: "the original task's session is resumed in its tab",
			tasks: map[string]string{
				"src":   "name: src\nsession: " + resumeSession + "\n",
				"draft": "name: draft\nparent_session: " + resumeSession + "\n",
			},
			task:   "draft",
			agents: noPaneAgents(),
			want:   focusResult{Result: "resumed", Message: "Resumed the session of src in a new tab"},
			calls:  []string{"tab list", "tab list", "pane get w1:p1", "tab create w1 /work/last task src", "agent start w1:p9"},
		},
		{
			// A Claude Code pane whose session herdr doesn't know in the original task's tab is
			// focused, as that task's open button does.
			name: "the tab of the original task",
			tasks: map[string]string{
				"src":   "name: src\nsession: " + resumeSession + "\n",
				"draft": "name: draft\nparent_session: " + resumeSession + "\n",
			},
			task:    "draft",
			agents:  []herdr.Agent{{PaneID: "w1:p3", Kind: "claude", TabID: "w1:t3"}},
			tabs:    []herdr.Tab{{TabID: "w1:t3", Label: "task src", WorkspaceID: "w1"}},
			want:    focusResult{Result: "focused", Message: "Focused the pane in the tab task src"},
			calls:   []string{"tab list"},
			focused: []string{"w1:p3"},
		},
		{
			// Another task with the session wins over the task itself, and no hint is given.
			name: "the original task and the task's own session",
			tasks: map[string]string{
				"src":  "name: src\nsession: " + noRecordSession + "\n",
				"self": "name: self\nsession: " + noRecordSession + "\nparent_session: " + noRecordSession + "\n",
			},
			task:   "self",
			agents: noPaneAgents(),
			want:   focusResult{Result: "no_record", Message: "No record of the session " + noRecordSession + " of src"},
			calls:  []string{"tab list"},
		},
		{
			// The hint to empty session isn't given: it would empty the original task's session.
			name: "the original task's session can't be resumed",
			tasks: map[string]string{
				"src":   "name: src\nsession: " + noRecordSession + "\n",
				"draft": "name: draft\nparent_session: " + noRecordSession + "\n",
			},
			task:   "draft",
			agents: noPaneAgents(),
			want:   focusResult{Result: "no_record", Message: "No record of the session " + noRecordSession + " of src"},
			calls:  []string{"tab list"},
		},
		{
			// The session that created the task works on it: it's opened as the task's open
			// button does, with the hint to empty its session.
			name:   "the task's own session",
			tasks:  map[string]string{"self": "name: self\nsession: " + noRecordSession + "\nparent_session: " + noRecordSession + "\n"},
			task:   "self",
			agents: noPaneAgents(),
			want: focusResult{
				Result:  "no_record",
				Message: "No record of the session " + noRecordSession + " of self. Run 'saki task set-session --tasks-dir <tasks> --clear self' to start a new session with the open button",
			},
			calls: []string{"tab list"},
		},
		{
			name:    "the pane of the session alone",
			tasks:   map[string]string{"draft": "name: draft\nparent_session: " + resumeSession + "\n"},
			task:    "draft",
			agents:  resumePane,
			want:    focusResult{Result: "focused", Message: "Focused the pane of the parent session of draft"},
			focused: []string{"w1:p5"},
		},
		{
			// No task has the session: it's resumed in a tab of its own, not in the task's tab,
			// and a Claude Code pane whose session herdr doesn't know in the task's tab isn't
			// taken for it.
			name:   "the session alone is resumed",
			tasks:  map[string]string{"draft": "name: draft\nparent_session: " + resumeSession + "\n"},
			task:   "draft",
			agents: []herdr.Agent{{PaneID: "w1:p3", Kind: "claude", TabID: "w1:t3"}},
			tabs:   []herdr.Tab{{TabID: "w1:t3", Label: "task draft", WorkspaceID: "w1"}},
			want:   focusResult{Result: "resumed", Message: "Resumed the parent session of draft in a new tab"},
			calls:  []string{"tab list", "tab list", "pane get w1:p1", "tab create w1 /work/last parent draft", "agent start w1:p9"},
		},
		{
			name:   "the session alone can't be resumed",
			tasks:  map[string]string{"draft": "name: draft\nparent_session: " + noRecordSession + "\n"},
			task:   "draft",
			agents: noPaneAgents(),
			want:   focusResult{Result: "no_record", Message: "No record of the parent session " + noRecordSession + " of draft"},
			calls:  []string{"tab list"},
		},
		{
			name:   "the session alone has an invalid ID",
			tasks:  map[string]string{"draft": "name: draft\nparent_session: \"x; rm -rf ~\"\n"},
			task:   "draft",
			agents: noPaneAgents(),
			want:   focusResult{Result: "invalid_session", Message: "The parent session ID of draft is invalid: x; rm -rf ~"},
			calls:  []string{"tab list"},
		},
		{
			name:         "the session alone outside herdr",
			tasks:        map[string]string{"draft": "name: draft\nparent_session: " + resumeSession + "\n"},
			task:         "draft",
			agents:       noPaneAgents(),
			outsideHerdr: true,
			want:         focusResult{Result: "outside_herdr", Message: "saki serve isn't running in a herdr pane"},
			calls:        []string{"tab list"},
		},
		{
			name:       "without a launcher",
			tasks:      map[string]string{"draft": "name: draft\nparent_session: " + resumeSession + "\n"},
			task:       "draft",
			agents:     noPaneAgents(),
			noLauncher: true,
			want:       focusResult{Result: "not_found", Message: "No herdr pane for the parent session of draft"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			for name, content := range tt.tasks {
				writeTask(t, dir, name, content)
			}
			f := &fakeHerdr{agents: tt.agents, tabs: tt.tabs}
			var l *serve.Launcher
			if !tt.noLauncher {
				l = newResumeLauncher(t, f, "/work/first", "/work/last")
				if tt.outsideHerdr {
					l.PaneID = ""
				}
			}
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, l)
			got := maskTasksDir(postParent(t, h, tt.task))
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.calls, f.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.focused, f.focused); diff != "" {
				t.Errorf("focused (-want +got):\n%s", diff)
			}
			if tt.want.Result == "unknown_task" || tt.want.Result == "no_parent_session" {
				if f.agentLists != 0 {
					t.Errorf("herdr's agents were listed for %s", tt.want.Result)
				}
			}
		})
	}
}

// TestParentFirstOriginalTask opens the parent session that two other tasks have as their
// session: the first in the order of the list, the most recently updated, is opened.
func TestParentFirstOriginalTask(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "src-a", "name: src-a\nsession: "+resumeSession+"\n")
	writeTask(t, dir, "src-b", "name: src-b\nsession: "+resumeSession+"\n")
	writeTask(t, dir, "draft", "name: draft\nparent_session: "+resumeSession+"\n")
	now := time.Now()
	setMtime(t, filepath.Join(dir, "src-a", "task.yaml"), now.Add(-2*time.Hour))
	setMtime(t, filepath.Join(dir, "src-b", "task.yaml"), now.Add(-time.Hour))
	f := &fakeHerdr{agents: noPaneAgents()}
	l := newResumeLauncher(t, f, "/work/first", "/work/last")
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, l)
	got := postParent(t, h, "draft")
	if diff := cmp.Diff(focusResult{Result: "resumed", Message: "Resumed the session of src-b in a new tab"}, got); diff != "" {
		t.Errorf("response (-want +got):\n%s", diff)
	}
	if n := countCalls(f, "tab create w1 /work/last task src-b"); n != 1 {
		t.Errorf("calls = %v, want a tab for src-b", f.calls)
	}
}

// TestParentFocusesResumedPane clicks the parent button again after it resumed the session
// alone: the pane it resumed the session in is focused, though herdr doesn't know its
// session yet.
func TestParentFocusesResumedPane(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "draft", "name: draft\nparent_session: "+resumeSession+"\n")
	f := &fakeHerdr{agents: noPaneAgents()}
	l := newResumeLauncher(t, f, "/work/first", "/work/last")
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, l)
	if got := postParent(t, h, "draft"); got.Result != "resumed" {
		t.Fatalf("first click = %+v, want resumed", got)
	}
	f.mu.Lock()
	f.paneAgents = map[string]*herdr.Agent{"w1:p9": {PaneID: "w1:p9", Kind: "claude"}}
	f.calls = nil
	f.mu.Unlock()
	got := postParent(t, h, "draft")
	want := focusResult{Result: "focused_resumed", Message: "Focused the tab where the parent session of draft was resumed"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("second click (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"pane agent w1:p9"}, f.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"w1:p9"}, f.focused); diff != "" {
		t.Errorf("focused (-want +got):\n%s", diff)
	}
}

// TestParentAlreadyResuming clicks the parent button while the same session is being
// resumed: it isn't resumed twice. The session is resumed by the open button of the original
// task, or by the parent button of another task with the same parent_session that no task
// has as its session.
func TestParentAlreadyResuming(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// src, if not empty, is the session of the task src.
		src   string
		first func(t *testing.T, h http.Handler) focusResult
		want  focusResult
	}{
		{
			name:  "open of the original task",
			src:   resumeSession,
			first: func(t *testing.T, h http.Handler) focusResult { t.Helper(); return postFocusTask(t, h, "src") },
			want:  focusResult{Result: "already_starting", Message: "The session of src is already starting"},
		},
		{
			name:  "parent of another task",
			first: func(t *testing.T, h http.Handler) focusResult { t.Helper(); return postParent(t, h, "other") },
			want:  focusResult{Result: "already_starting", Message: "The parent session of draft is already starting"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			if tt.src != "" {
				writeTask(t, dir, "src", "name: src\nsession: "+tt.src+"\n")
			}
			writeTask(t, dir, "draft", "name: draft\nparent_session: "+resumeSession+"\n")
			writeTask(t, dir, "other", "name: other\nparent_session: "+resumeSession+"\n")
			release := make(chan struct{})
			f := &fakeHerdr{agents: noPaneAgents(), startRelease: release}
			l := newResumeLauncher(t, f, "/work/first", "/work/last")
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, l)
			done := make(chan focusResult)
			go func() {
				done <- tt.first(t, h)
			}()
			waitCall(t, f, "agent start w1:p9")
			got := postParent(t, h, "draft")
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("parent (-want +got):\n%s", diff)
			}
			close(release)
			if first := <-done; first.Result != "resumed" {
				t.Errorf("first request = %+v, want resumed", first)
			}
			if n := countCalls(f, "tab create"); n != 1 {
				t.Errorf("created %d tabs, want 1", n)
			}
		})
	}
}

// TestNewRemoved checks that the new button's endpoint is gone.
func TestNewRemoved(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "draft", "name: draft\n")
	f := &fakeHerdr{}
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, newLauncher(f))
	rec := postFocusPath(t, h, "/new", `{"task":"draft"}`, "application/json", "http://127.0.0.1:8080")
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if len(f.calls) != 0 {
		t.Errorf("called herdr %v", f.calls)
	}
}
