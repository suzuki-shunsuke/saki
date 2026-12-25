package serve_test

import (
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// taskTabs are the tabs of the fake herdr in the tests of finding the task's tab: two tabs
// of the task one, tabs of other tasks, and the tabs task <task id> of the reviews.
func taskTabs() []herdr.Tab {
	return []herdr.Tab{
		{TabID: "w1:t1", Label: "task other", WorkspaceID: "w1"},
		{TabID: "w1:t2", Label: "task one", WorkspaceID: "w1"},
		{TabID: "w1:t3", Label: "task one", WorkspaceID: "w1"},
		{TabID: "w1:t4", Label: "task invalid", WorkspaceID: "w1"},
		{TabID: "w1:t5", Label: "task review_o_r_1", WorkspaceID: "w1"},
		{TabID: "w1:t6", Label: "task review_nourl", WorkspaceID: "w1"},
	}
}

// taskTabAgents are Claude Code panes whose session herdr doesn't know: in the tab of
// another task, after a pane of another session and a pane without Claude Code in the
// task's tab, and two in the task's tabs.
func taskTabAgents() []herdr.Agent {
	return []herdr.Agent{
		{PaneID: "w1:p2", Kind: "claude", SessionID: "other", TabID: "w1:t2"},
		{PaneID: "w1:p3", Kind: "claude", TabID: "w1:t1"},
		{PaneID: "w1:p4", TabID: "w1:t2"},
		{PaneID: "w1:p5", Kind: "claude", TabID: "w1:t3"},
		{PaneID: "w1:p6", Kind: "claude", TabID: "w1:t2"},
		{PaneID: "w1:p7", Kind: "claude", TabID: "w1:t4"},
		{PaneID: "w1:p8", Kind: "claude", TabID: "w1:t5"},
		{PaneID: "w1:p10", Kind: "claude", TabID: "w1:t6"},
	}
}

type taskTabCase struct {
	name string
	task string
	// pane is saki serve's pane; outside herdr when it's empty.
	pane        string
	herdr       *fakeHerdr
	want        focusResult
	wantCalls   []string
	wantFocused []string
}

func taskTabFoundCases() []taskTabCase {
	return []taskTabCase{
		{
			// A pane running another session, such as that after /clear, is focused when no
			// pane in the tab may run the session.
			name:        "another session",
			task:        "one",
			pane:        "w1:p1",
			herdr:       &fakeHerdr{agents: taskTabAgents()[:3], tabs: taskTabs()},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task one, which runs another session"},
			wantCalls:   []string{"tab list"},
			wantFocused: []string{"w1:p2"},
		},
		{
			// The first pane herdr lists among the task's tabs wins.
			name:        "found",
			task:        "one",
			pane:        "w1:p1",
			herdr:       &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task one"},
			wantCalls:   []string{"tab list"},
			wantFocused: []string{"w1:p5"},
		},
		{
			name:        "outside herdr",
			task:        "one",
			herdr:       &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task one"},
			wantCalls:   []string{"tab list"},
			wantFocused: []string{"w1:p5"},
		},
		{
			// The tab is looked for without the session ID.
			name:        "invalid session ID",
			task:        "invalid",
			pane:        "w1:p1",
			herdr:       &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task invalid"},
			wantCalls:   []string{"tab list"},
			wantFocused: []string{"w1:p7"},
		},
		{
			// A review without the URL of a pull request is looked for by the tab task
			// <task id>, as the other tasks are.
			name:        "review without the URL of a pull request",
			task:        "review_nourl",
			pane:        "w1:p1",
			herdr:       &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task review_nourl"},
			wantCalls:   []string{"tab list"},
			wantFocused: []string{"w1:p10"},
		},
		{
			name:        "review without the URL of a pull request outside herdr",
			task:        "review_nourl",
			herdr:       &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task review_nourl"},
			wantCalls:   []string{"tab list"},
			wantFocused: []string{"w1:p10"},
		},
	}
}

func taskTabNotFoundCases() []taskTabCase {
	return []taskTabCase{
		{
			// A pane without Claude Code isn't focused. The tabs have no pane any more when
			// they're looked for again, so a tab is created.
			name:      "no Claude Code pane in the tab",
			task:      "one",
			pane:      "w1:p1",
			herdr:     &fakeHerdr{agents: slices.Concat(taskTabAgents()[1:3], noPaneAgents()), tabs: taskTabs()},
			want:      focusResult{Result: "resumed", Message: "Resumed the session of one in a new tab"},
			wantCalls: []string{"tab list", "tab list", "pane list", "pane get w1:p1", "tab create w1 /work/last task one", "agent start w1:p9"},
		},
		{
			// The tabs aren't listed to look for Claude Code when it runs nowhere.
			name:      "no Claude Code pane",
			task:      "one",
			pane:      "w1:p1",
			herdr:     &fakeHerdr{agents: taskTabAgents()[2:3], tabs: taskTabs()[:1]},
			want:      focusResult{Result: "resumed", Message: "Resumed the session of one in a new tab"},
			wantCalls: []string{"tab list", "pane get w1:p1", "tab create w1 /work/last task one", "agent start w1:p9"},
		},
		{
			name:      "the label differs",
			task:      "one",
			pane:      "w1:p1",
			herdr:     &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()[:1]},
			want:      focusResult{Result: "resumed", Message: "Resumed the session of one in a new tab"},
			wantCalls: []string{"tab list", "tab list", "pane get w1:p1", "tab create w1 /work/last task one", "agent start w1:p9"},
		},
		{
			// A review of pr-review with the URL of a pull request isn't looked for by the tab
			// task <task id>.
			name: "review",
			task: "review_o_r_1",
			pane: "w1:p1",
			// The repository's workspace exists, so the tab is created in it.
			herdr:     &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs(), workspaces: []herdr.Workspace{{WorkspaceID: "w1", Label: "saki"}, {WorkspaceID: "w3", Label: "r"}}},
			want:      focusResult{Result: "resumed", Message: "Resumed the session of review_o_r_1 in a new tab"},
			wantCalls: []string{"tab list", "workspace list", "tab create w3 /work/last review O/R#1", "agent start w1:p9"},
		},
		{
			// A review without the URL of a pull request is resumed in the tab task <task id>.
			name:      "review without the URL of a pull request",
			task:      "review_nourl",
			pane:      "w1:p1",
			herdr:     &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()[:5]},
			want:      focusResult{Result: "resumed", Message: "Resumed the session of review_nourl in a new tab"},
			wantCalls: []string{"tab list", "tab list", "pane get w1:p1", "tab create w1 /work/last task review_nourl", "agent start w1:p9"},
		},
		{
			name:      "outside herdr",
			task:      "one",
			herdr:     &fakeHerdr{agents: taskTabAgents()[1:3], tabs: taskTabs()},
			want:      focusResult{Result: "outside_herdr", Message: "saki serve isn't running in a herdr pane"},
			wantCalls: []string{"tab list"},
		},
		{
			name:      "invalid session ID",
			task:      "invalid",
			pane:      "w1:p1",
			herdr:     &fakeHerdr{agents: taskTabAgents()[:3], tabs: taskTabs()},
			want:      focusResult{Result: "invalid_session", Message: "The session ID of invalid is invalid: x; rm -rf ~. Run 'saki task set-session --tasks-dir <tasks> --clear invalid' to start a new session with the open button"},
			wantCalls: []string{"tab list"},
		},
	}
}

func taskTabFailureCases() []taskTabCase {
	return []taskTabCase{
		{
			name:      "listing the tabs fails",
			task:      "one",
			pane:      "w1:p1",
			herdr:     &fakeHerdr{agents: taskTabAgents(), tabsErr: errors.New("exec: herdr not found")},
			want:      focusResult{Result: "error", Message: "Failed to focus the pane: exec: herdr not found"},
			wantCalls: []string{"tab list"},
		},
		{
			name:      "herdr not running",
			task:      "one",
			pane:      "w1:p1",
			herdr:     &fakeHerdr{agents: taskTabAgents(), tabsErr: &herdr.Error{Code: herdr.CodeServerNotRunning, Message: "not running"}},
			want:      focusResult{Result: "unavailable", Message: "herdr isn't running"},
			wantCalls: []string{"tab list"},
		},
		{
			name:        "focus fails",
			task:        "one",
			pane:        "w1:p1",
			herdr:       &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs(), focusErr: errors.New("focus failed")},
			want:        focusResult{Result: "error", Message: "Failed to focus the pane: focus failed"},
			wantCalls:   []string{"tab list"},
			wantFocused: []string{"w1:p5"},
		},
	}
}

func TestOpenTaskTab(t *testing.T) {
	t.Parallel()
	tests := slices.Concat(taskTabFoundCases(), taskTabNotFoundCases(), taskTabFailureCases())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l := newResumeLauncher(t, tt.herdr, "/work/first", "/work/last")
			l.PaneID = tt.pane
			got := maskTasksDir(postFocusTask(t, newResumeHandler(t, tt.herdr, l), tt.task))
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantCalls, tt.herdr.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantFocused, tt.herdr.focused); diff != "" {
				t.Errorf("focused (-want +got):\n%s", diff)
			}
		})
	}
}

// TestOpenTaskTabWithoutLauncher looks for the task's tab without a launcher.
func TestOpenTaskTabWithoutLauncher(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		task        string
		herdr       *fakeHerdr
		want        focusResult
		wantFocused []string
	}{
		{
			name:        "found",
			task:        "one",
			herdr:       &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task one"},
			wantFocused: []string{"w1:p5"},
		},
		{
			name:  "not found",
			task:  "one",
			herdr: &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()[:1]},
			want:  focusResult{Result: "not_found", Message: "No herdr pane for the sessions of one"},
		},
		{
			name:        "review without the URL of a pull request",
			task:        "review_nourl",
			herdr:       &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task review_nourl"},
			wantFocused: []string{"w1:p10"},
		},
		{
			name:  "review with the URL of a pull request",
			task:  "review_o_r_1",
			herdr: &fakeHerdr{agents: taskTabAgents(), tabs: taskTabs()},
			want:  focusResult{Result: "not_found", Message: "No herdr pane for the sessions of review_o_r_1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", resumeTasksDir(t), nil, tt.herdr, nil)
			got := postFocusTask(t, h, tt.task)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantFocused, tt.herdr.focused); diff != "" {
				t.Errorf("focused (-want +got):\n%s", diff)
			}
		})
	}
}

// TestOpenTaskTabAfterResumedPane focuses the pane the session was resumed in before rather
// than a pane in another tab of the task.
func TestOpenTaskTabAfterResumedPane(t *testing.T) {
	t.Parallel()
	f := &fakeHerdr{agents: noPaneAgents(), startErrs: []error{&herdr.Error{Code: herdr.CodeAgentNotReady, Message: "blocked"}}}
	l := newResumeLauncher(t, f, "/work/first", "/work/last")
	h := newResumeHandler(t, f, l)
	if got := postFocusTask(t, h, "one"); got.Result != "blocked" {
		t.Fatalf("first click = %+v, want blocked", got)
	}
	f.mu.Lock()
	f.agents = taskTabAgents()
	f.tabs = taskTabs()
	f.paneAgents = map[string]*herdr.Agent{"w1:p9": {PaneID: "w1:p9", Kind: "claude"}}
	f.calls = nil
	f.mu.Unlock()
	checkFocusedResumedPane(t, f, postFocusTask(t, h, "one"))
}

// TestOpenTaskTabWhileResuming clicks while the session is being resumed, after saki serve
// remembered the new pane but before herdr sees Claude Code in it: the pane isn't forgotten,
// and is focused once the resume has finished.
func TestOpenTaskTabWhileResuming(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	f := &fakeHerdr{
		agents:       taskTabAgents()[1:3],
		tabs:         taskTabs(),
		startRelease: release,
	}
	l := newResumeLauncher(t, f, "/work/first", "/work/last")
	h := newResumeHandler(t, f, l)
	var first focusResult
	var wg sync.WaitGroup
	wg.Go(func() {
		first = postFocusTask(t, h, "one")
	})
	// Wait until the first click is starting Claude Code, after the pane is remembered.
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		starting := slices.Contains(f.calls, "agent start w1:p9")
		f.mu.Unlock()
		if starting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first click didn't start Claude Code")
		}
		time.Sleep(time.Millisecond)
	}
	// herdr doesn't see Claude Code in the pane yet.
	f.mu.Lock()
	f.paneAgents = map[string]*herdr.Agent{"w1:p9": {PaneID: "w1:p9"}}
	f.mu.Unlock()
	got := postFocusTask(t, h, "one")
	if diff := cmp.Diff(focusResult{Result: "already_starting", Message: "The session of one is already starting"}, got); diff != "" {
		t.Errorf("second click (-want +got):\n%s", diff)
	}
	close(release)
	wg.Wait()
	if first.Result != "resumed" {
		t.Errorf("first click = %+v, want resumed", first)
	}
	f.mu.Lock()
	f.paneAgents = map[string]*herdr.Agent{"w1:p9": {PaneID: "w1:p9", Kind: "claude"}}
	f.calls = nil
	f.mu.Unlock()
	checkFocusedResumedPane(t, f, postFocusTask(t, h, "one"))
}
