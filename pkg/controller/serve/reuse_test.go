package serve_test

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// shellTabs are a tab of another task and two tabs of the task one, the second in another
// workspace.
func shellTabs() []herdr.Tab {
	return []herdr.Tab{
		{TabID: "w1:t1", Label: "task other", WorkspaceID: "w1"},
		{TabID: "w1:t2", Label: "task one", WorkspaceID: "w1"},
		{TabID: "w3:t3", Label: "task one", WorkspaceID: "w3"},
	}
}

// shellPanes are panes without an agent in shellTabs.
func shellPanes() []herdr.Pane {
	return []herdr.Pane{
		{PaneID: "w3:p4", TabID: "w3:t3", WorkspaceID: "w3", Dir: "/x"},
		{PaneID: "w1:p1", TabID: "w1:t1", WorkspaceID: "w1", Dir: "/x"},
		{PaneID: "w1:p2", TabID: "w1:t2", WorkspaceID: "w1", Dir: "/x"},
		{PaneID: "w1:p3", TabID: "w1:t2", WorkspaceID: "w1", Dir: "/work/last"},
	}
}

type reuseCase struct {
	name string
	// dir is the last directory of the session; /work/last when it's empty.
	dir         string
	herdr       *fakeHerdr
	want        focusResult
	wantCalls   []string
	wantFocused []string
}

func resumedInExisting() focusResult {
	return focusResult{Result: "resumed", Message: "Resumed the session of one in its existing tab"}
}

func reuseShellCases() []reuseCase {
	look := []string{"tab list", "pane list"}
	return []reuseCase{
		{
			// The first pane of the first tab is used. The input is cleared before typing.
			name:  "shell in another directory",
			herdr: &fakeHerdr{tabs: shellTabs(), panes: shellPanes()},
			want:  resumedInExisting(),
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "tab focus w1:t2", "pane clear w1:p2", "pane run w1:p2 cd -- /work/last", "agent start w1:p2",
			}),
			wantFocused: []string{"w1:p2"},
		},
		{
			// The directory may have been removed and created again, so cd isn't omitted.
			name:  "shell in the directory",
			herdr: &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), busyPanes: []string{"w1:p2"}},
			want:  resumedInExisting(),
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "pane process-info w1:p3",
				"tab focus w1:t2", "pane clear w1:p3", "pane run w1:p3 cd -- /work/last", "agent start w1:p3",
			}),
			wantFocused: []string{"w1:p3"},
		},
		{
			name:  "shell only in the second tab",
			herdr: &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), busyPanes: []string{"w1:p2", "w1:p3"}},
			want:  resumedInExisting(),
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "pane process-info w1:p3", "pane process-info w3:p4",
				"tab focus w3:t3", "pane clear w3:p4", "pane run w3:p4 cd -- /work/last", "agent start w3:p4",
			}),
			wantFocused: []string{"w3:p4"},
		},
		{
			name:  "directory to quote",
			dir:   "/work/a b",
			herdr: &fakeHerdr{tabs: shellTabs()[:2], panes: shellPanes()},
			want:  resumedInExisting(),
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "tab focus w1:t2", "pane clear w1:p2", "pane run w1:p2 cd -- '/work/a b'", "agent start w1:p2",
			}),
			wantFocused: []string{"w1:p2"},
		},
		{
			name:  "Claude Code stops at a dialog",
			herdr: &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), startErrs: []error{blocked()}},
			want:  focusResult{Result: "blocked", Message: "Claude Code is waiting for input in the existing tab"},
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "tab focus w1:t2", "pane clear w1:p2", "pane run w1:p2 cd -- /work/last", "agent start w1:p2",
			}),
			wantFocused: []string{"w1:p2"},
		},
		{
			// Failing to focus the pane doesn't make the start a failure.
			name:  "focus fails after the start",
			herdr: &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), focusErr: errors.New("boom")},
			want:  resumedInExisting(),
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "tab focus w1:t2", "pane clear w1:p2", "pane run w1:p2 cd -- /work/last", "agent start w1:p2",
			}),
			wantFocused: []string{"w1:p2"},
		},
	}
}

func reuseSplitCases() []reuseCase {
	look := []string{"tab list", "pane list"}
	return []reuseCase{
		{
			// Nothing is typed into the panes in use, nor into the new pane, whose shell is starting.
			name:  "every pane is in use",
			herdr: &fakeHerdr{tabs: shellTabs()[:2], panes: shellPanes(), busyPanes: []string{"w1:p2", "w1:p3"}, startErrs: []error{busy()}},
			want:  resumedInExisting(),
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "pane process-info w1:p3",
				"tab focus w1:t2", "pane split w1:p2 /work/last", "agent start w1:p20", "agent start w1:p20",
			}),
			wantFocused: []string{"w1:p20"},
		},
		{
			name:  "cd doesn't work",
			herdr: &fakeHerdr{tabs: shellTabs()[:2], panes: shellPanes(), cdFails: true},
			want:  resumedInExisting(),
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "tab focus w1:t2", "pane clear w1:p2", "pane run w1:p2 cd -- /work/last",
				"pane split w1:p2 /work/last", "agent start w1:p20",
			}),
			wantFocused: []string{"w1:p20"},
		},
		{
			// A control character isn't typed even in quotes.
			name:  "directory with a control character",
			dir:   "/work/a\nb",
			herdr: &fakeHerdr{tabs: shellTabs()[:2], panes: shellPanes()},
			want:  resumedInExisting(),
			wantCalls: slices.Concat(look, []string{
				"pane process-info w1:p2", "tab focus w1:t2", "pane split w1:p2 /work/a\nb", "agent start w1:p20",
			}),
			wantFocused: []string{"w1:p20"},
		},
	}
}

// reuseLateCases are the cases where Claude Code started in the tab after herdr's agents were
// listed: it's only in the list of the panes.
func reuseLateCases() []reuseCase {
	panes := func(sessions ...string) []herdr.Pane {
		ps := shellPanes()
		for i, s := range sessions {
			ps[i+2].Agent = "claude"
			ps[i+2].SessionID = s
		}
		return ps
	}
	look := []string{"tab list", "pane list"}
	return []reuseCase{
		{
			name:        "the session started late",
			herdr:       &fakeHerdr{tabs: shellTabs(), panes: panes("other", resumeSession)},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task one"},
			wantCalls:   look,
			wantFocused: []string{"w1:p3"},
		},
		{
			name:        "an unknown session started late",
			herdr:       &fakeHerdr{tabs: shellTabs(), panes: panes("other", "")},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task one"},
			wantCalls:   look,
			wantFocused: []string{"w1:p3"},
		},
		{
			name:        "another session started late",
			herdr:       &fakeHerdr{tabs: shellTabs(), panes: panes("other")},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab task one, which runs another session"},
			wantCalls:   look,
			wantFocused: []string{"w1:p2"},
		},
	}
}

func reuseFailureCases() []reuseCase {
	boom := errors.New("boom")
	failed := focusResult{Result: "error", Message: "Failed to resume the session: boom"}
	look := []string{"tab list", "pane list"}
	info := slices.Concat(look, []string{"pane process-info w1:p2"})
	return []reuseCase{
		{name: "listing the tabs fails", herdr: &fakeHerdr{tabsErr: boom}, want: failed, wantCalls: look[:1]},
		{name: "listing the panes fails", herdr: &fakeHerdr{tabs: shellTabs(), panesErr: boom}, want: failed, wantCalls: look},
		{name: "process-info fails", herdr: &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), atPromptErr: boom}, want: failed, wantCalls: info},
		{
			name:      "focusing the tab fails",
			herdr:     &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), focusTabErr: boom},
			want:      failed,
			wantCalls: slices.Concat(info, []string{"tab focus w1:t2"}),
		},
		{
			// Nothing is typed when the input can't be cleared.
			name:      "clearing the input fails",
			herdr:     &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), clearErr: boom},
			want:      failed,
			wantCalls: slices.Concat(info, []string{"tab focus w1:t2", "pane clear w1:p2"}),
		},
		{
			name:      "typing cd fails",
			herdr:     &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), runErr: boom},
			want:      failed,
			wantCalls: slices.Concat(info, []string{"tab focus w1:t2", "pane clear w1:p2", "pane run w1:p2 cd -- /work/last"}),
		},
		{
			name:  "splitting fails",
			herdr: &fakeHerdr{tabs: shellTabs()[:2], panes: shellPanes()[:3], busyPanes: []string{"w1:p2"}, splitErr: boom},
			want:  failed,
			wantCalls: slices.Concat(info, []string{
				"tab focus w1:t2", "pane split w1:p2 /work/last",
			}),
		},
	}
}

// TestResumeInExistingTab resumes the session of the task one, which has a tab: no other tab is
// created.
func TestResumeInExistingTab(t *testing.T) {
	t.Parallel()
	for _, tt := range slices.Concat(reuseShellCases(), reuseSplitCases(), reuseLateCases(), reuseFailureCases()) {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := tt.dir
			if dir == "" {
				dir = "/work/last"
			}
			l := newResumeLauncher(t, tt.herdr, dir)
			l.DirTimeout = 20 * time.Millisecond
			if tt.dir != "" {
				writeSessionRecord(t, l.ConfigDir, resumeSession, tt.dir)
			}
			got := postFocusTask(t, newResumeHandler(t, tt.herdr, l), "one")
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

// TestStartSessionInExistingTab starts a new session in the shell left in the task's tab.
func TestStartSessionInExistingTab(t *testing.T) {
	t.Parallel()
	f := &fakeHerdr{tabs: shellTabs(), panes: shellPanes()}
	got := postFocusTask(t, newStartingHandler(t, f), "one")
	want := focusResult{Result: "started", Message: "Started a new Claude Code session for one in its existing tab"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("response (-want +got):\n%s", diff)
	}
	wantCalls := []string{
		"tab list", "pane list", "pane process-info w1:p2", "tab focus w1:t2",
		"pane clear w1:p2", "pane run w1:p2 cd -- /repo/saki", "agent start w1:p2", "agent prompt",
	}
	if diff := cmp.Diff(wantCalls, f.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
}

// TestNewTaskIgnoresExistingTab starts Claude Code from the new task form while a tab named
// "new task" exists: it's that of another task, so another one is created.
func TestNewTaskIgnoresExistingTab(t *testing.T) {
	t.Parallel()
	f := &fakeHerdr{
		tabs:  []herdr.Tab{{TabID: "w1:t2", Label: "new task", WorkspaceID: "w1"}},
		panes: []herdr.Pane{{PaneID: "w1:p2", TabID: "w1:t2", WorkspaceID: "w1"}},
	}
	if got := postLaunch(t, newLauncher(f), "Export as CSV"); got.Result != "started" {
		t.Errorf("response = %+v, want started", got)
	}
	if diff := cmp.Diff([]string{"pane get w1:p1", "tab create w1 /repo/saki new task", "agent start w1:p9", "agent prompt"}, f.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
}

// TestParentInExistingTab opens the parent session of draft, which no task has as its session,
// while the tabs of both the parent session and draft exist: only the former is used.
func TestParentInExistingTab(t *testing.T) {
	t.Parallel()
	tabs := []herdr.Tab{
		{TabID: "w1:t2", Label: "task draft", WorkspaceID: "w1"},
		{TabID: "w1:t3", Label: "parent draft", WorkspaceID: "w1"},
	}
	tests := []struct {
		name        string
		herdr       *fakeHerdr
		want        focusResult
		wantCalls   []string
		wantFocused []string
	}{
		{
			name: "shell",
			herdr: &fakeHerdr{tabs: tabs, panes: []herdr.Pane{
				{PaneID: "w1:p2", TabID: "w1:t2"}, {PaneID: "w1:p3", TabID: "w1:t3"},
			}},
			want: focusResult{Result: "resumed", Message: "Resumed the parent session of draft in its existing tab"},
			wantCalls: []string{
				"tab list", "pane list", "pane process-info w1:p3", "tab focus w1:t3",
				"pane clear w1:p3", "pane run w1:p3 cd -- /work/last", "agent start w1:p3",
			},
			wantFocused: []string{"w1:p3"},
		},
		{
			name: "Claude Code",
			herdr: &fakeHerdr{tabs: tabs, agents: []herdr.Agent{
				{PaneID: "w1:p2", TabID: "w1:t2", Kind: "claude"}, {PaneID: "w1:p3", TabID: "w1:t3", Kind: "claude", SessionID: "other"},
			}},
			want:        focusResult{Result: "focused", Message: "Focused the pane in the tab parent draft, which runs another session"},
			wantCalls:   []string{"tab list"},
			wantFocused: []string{"w1:p3"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			writeTask(t, dir, "draft", "name: draft\nparent_session: "+resumeSession+"\n")
			l := newResumeLauncher(t, tt.herdr, "/work/last")
			got := postParent(t, serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, tt.herdr, l), "draft")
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

// TestOpenWhileStartingInTab opens a task whose session was changed while Claude Code is being
// started in its tab: nothing is typed into the tab until the first start ends, however many
// times it's opened, and it can be opened again afterwards, even if the start failed.
func TestOpenWhileStartingInTab(t *testing.T) {
	t.Parallel()
	for name, startErr := range map[string]error{"started": nil, "failed": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			writeTask(t, dir, "one", "name: one\nsession: "+resumeSession+"\n")
			release := make(chan struct{})
			f := &fakeHerdr{tabs: shellTabs(), panes: shellPanes(), startRelease: release, startErrs: []error{startErr}}
			l := newResumeLauncher(t, f, "/work/last")
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, l)
			done := make(chan focusResult)
			go func() { done <- postFocusTask(t, h, "one") }()
			waitCall(t, f, "agent start w1:p2")
			writeTask(t, dir, "one", "name: one\n")
			f.mu.Lock()
			calls := len(f.calls)
			f.mu.Unlock()
			want := focusResult{Result: "already_starting", Message: "Claude Code is already starting in the tab task one"}
			for range 2 {
				if diff := cmp.Diff(want, postFocusTask(t, h, "one")); diff != "" {
					t.Errorf("open while starting (-want +got):\n%s", diff)
				}
			}
			f.mu.Lock()
			if diff := cmp.Diff(calls, len(f.calls)); diff != "" {
				t.Errorf("herdr was called: %v", f.calls[calls:])
			}
			f.mu.Unlock()
			close(release)
			<-done
			if got := postFocusTask(t, h, "one"); got.Result != "started" {
				t.Errorf("open after the start = %+v, want started", got)
			}
		})
	}
}

// TestReusedPaneForgotten resumes the session of one in a pane, and then reuses the pane for
// another session after Claude Code exited there. Neither the parent button of a task with the
// first session nor an event of its pull request goes to the pane, though herdr doesn't know
// which session runs there.
func TestReusedPaneForgotten(t *testing.T) {
	t.Parallel()
	for name, session := range map[string]string{"new session": "", "another session": otherRecordSession} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			writeTask(t, dir, "one", "name: one\nsession: "+resumeSession+"\n")
			f := &fakeHerdr{tabs: shellTabs()[:2], panes: shellPanes()}
			l := newResumeLauncher(t, f, "/work/last")
			writeSessionRecord(t, l.ConfigDir, otherRecordSession, "/work/last")
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, l)
			if got := postFocusTask(t, h, "one"); got.Result != "resumed" {
				t.Fatalf("resume = %+v", got)
			}
			// Claude Code exited, and the task got another session.
			content := "name: one\n"
			if session != "" {
				content += "session: " + session + "\n"
			}
			writeTask(t, dir, "one", content)
			f.mu.Lock()
			f.paneAgents = map[string]*herdr.Agent{"w1:p2": {PaneID: "w1:p2"}}
			f.mu.Unlock()
			if got := postFocusTask(t, h, "one"); !strings.HasSuffix(got.Message, "in its existing tab") {
				t.Fatalf("reuse = %+v", got)
			}
			// The first session is now that of another task.
			const pr = "https://github.com/o/r/pull/1"
			writeTask(t, dir, "two", "name: two\nstatus: agent-impl\nsession: "+resumeSession+"\npull_requests:\n  - "+pr+"\n")
			f.mu.Lock()
			f.paneAgents["w1:p2"].Kind = "claude"
			f.agents = []herdr.Agent{{PaneID: "w1:p2", Kind: "claude", TabID: "w1:t2"}}
			f.focused = nil
			f.prompts = nil
			f.mu.Unlock()
			postNotifyURL(t, h, pr)
			if len(f.prompts) != 0 {
				t.Errorf("the event was sent to %v", f.prompts)
			}
			if got := postFocusTask(t, h, "two"); got.Result != "resumed" {
				t.Errorf("open of the first session = %+v, want resumed", got)
			}
			if slices.Contains(f.focused, "w1:p2") {
				t.Error("the reused pane was focused as the first session")
			}
		})
	}
}

// otherRecordSession is a session whose record the test writes itself.
const otherRecordSession = "3b7c0c8e-1d2f-4a3b-9c4d-5e6f7a8b9c0d"

// postNotifyURL tells the sessions of an event of the pull request with the form.
func postNotifyURL(t *testing.T, h http.Handler, pr string) {
	t.Helper()
	rec := postFocusPath(t, h, "/launch", `{"kind":"notify","text":"notify `+pr+`"}`, "application/json", "http://127.0.0.1:8080")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "two") {
		t.Fatalf("response = %s, want one about two", rec.Body)
	}
}

// writeSessionRecord writes the record of a session which worked only in cwd.
func writeSessionRecord(t *testing.T, configDir, session, cwd string) {
	t.Helper()
	b, err := json.Marshal(map[string]string{"cwd": cwd})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(configDir, "projects", "-work-first", session+".jsonl")
	if err := os.WriteFile(p, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}
