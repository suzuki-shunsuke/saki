package serve_test

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

const (
	explainPR      = "https://github.com/o/r/pull/1"
	explainAsked   = "Asked the session of one to write the PR Explanation of o/r#1"
	explainCheck   = "\nCheck in its pane that it started writing"
	explainResumed = "Resumed the session of one in a new tab\n" + explainAsked + explainCheck
	explainStarted = "Started Claude Code to write the PR Explanation of o/r#1 in a new tab"
	explainClose   = "Claude Code is waiting for input in the new tab, so it wasn't asked to write the PR Explanation. Close the tab and click the button again"
	explainOpen    = "The tab to write the PR Explanation of o/r#1 is already open: focused it. If it isn't writing, ask it there, or close the tab and click the button again"
	explainTab     = "explain o/r#1 one"
)

// explainTask is the task.yaml of the task one with the pull request explainPR and the session.
func explainTask(session string) string {
	return "name: one\ntype: implementation\nsession: " + session + "\npull_requests:\n  - " + explainPR + "\n"
}

// explainPrompt is the prompt spelled out, to pin the text and the absolute path in it.
func explainPrompt(tasksDir, dir string) string {
	return "saki serve: write the PR Explanation of " + explainPR + " for the task in " + filepath.ToSlash(filepath.Join(tasksDir, dir)) +
		`. Run "saki skill show pr-explanation" and follow the instructions.`
}

func postExplain(t *testing.T, h http.Handler, pr string) focusResult {
	t.Helper()
	body, err := json.Marshal(map[string]string{"task": "one", "pull_request": pr})
	if err != nil {
		t.Fatal(err)
	}
	rec := postFocusPath(t, h, "/explain", string(body), "application/json", "http://127.0.0.1:8080")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	got := focusResult{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// newTabCalls are the calls starting a new session in the new workspace of the repository r.
func newTabCalls(more ...string) []string {
	return append([]string{"tab list", "workspace list", "workspace create /repo/saki r", "tab rename w2:t1 " + explainTab, "agent start w2:p1"}, more...)
}

func TestExplain(t *testing.T) { //nolint:funlen // one table of cases
	t.Parallel()
	running := []herdr.Agent{{PaneID: "w1:p5", Kind: "claude", SessionID: resumeSession}}
	resumeCalls := []string{"tab list", "pane get w1:p1", "tab create w1 /work/last task one", "agent start w1:p9"}
	blocked := &herdr.Error{Code: herdr.CodeAgentBlocked, Message: "agent is blocked"}
	notReady := &herdr.Error{Code: herdr.CodeAgentNotReady, Message: "agent isn't ready"}
	tests := []struct {
		name string
		yaml string
		// pr is the pull request requested, explainPR when it's empty.
		pr    string
		herdr *fakeHerdr
		// noDirs makes the directories of the session missing.
		noDirs  bool
		outside bool
		want    focusResult
		calls   []string
		focused []string
		// pane is the pane which gets the prompt, or "" when none does. A new session gets it
		// by its agent name.
		pane string
	}{
		{
			name: "the running session", yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: running},
			want: focusResult{Result: "requested", Message: explainAsked}, calls: []string{"agent prompt"}, focused: []string{"w1:p5"}, pane: "w1:p5",
		},
		{
			name: "the URL in another case with more after the number", pr: "https://github.com/O/R/pull/1/files",
			yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: running},
			want: focusResult{Result: "requested", Message: explainAsked}, calls: []string{"agent prompt"}, focused: []string{"w1:p5"}, pane: "w1:p5",
		},
		{
			name: "an investigation task", yaml: strings.Replace(explainTask(resumeSession), "implementation", "investigation", 1), herdr: &fakeHerdr{agents: running},
			want: focusResult{Result: "requested", Message: explainAsked}, calls: []string{"agent prompt"}, focused: []string{"w1:p5"}, pane: "w1:p5",
		},
		{
			// The request was sent, so it's a success: a failure would make the human send it twice.
			name: "focusing fails", yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: running, focusErr: errors.New("no focus")},
			want:  focusResult{Result: "requested", Message: explainAsked + "\nFailed to focus the session: no focus"},
			calls: []string{"agent prompt"}, focused: []string{"w1:p5"}, pane: "w1:p5",
		},
		{
			name: "the session waits for input", yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: running, promptErr: blocked},
			want:  focusResult{Result: "blocked", Message: "The session of one is waiting for input, so it wasn't asked to write the PR Explanation. Answer it and click the button again"},
			calls: []string{"agent prompt"}, focused: []string{"w1:p5"}, pane: "w1:p5",
		},
		{
			// No new session is started, so that two sessions don't write the same document.
			name: "sending fails", yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: running, promptErr: errors.New("broken")},
			want: focusResult{Result: "error", Message: "Failed to ask the session of one: broken"}, calls: []string{"agent prompt"}, pane: "w1:p5",
		},
		{
			name: "the closed session is resumed", yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: noPaneAgents()},
			want: focusResult{Result: "requested", Message: explainResumed}, calls: append(slices.Clone(resumeCalls), "agent prompt"), focused: []string{"w1:p9"}, pane: "w1:p9",
		},
		{
			// Claude Code after /clear runs another session in the task's tab until it's recorded:
			// it isn't asked, and the session is resumed beside it.
			name: "another session in the task's tab", yaml: explainTask(resumeSession),
			herdr: &fakeHerdr{
				agents: []herdr.Agent{{PaneID: "w1:p2", Kind: "claude", SessionID: "other", TabID: "w1:t2"}},
				tabs:   []herdr.Tab{{TabID: "w1:t2", Label: "task one"}},
				panes:  []herdr.Pane{{PaneID: "w1:p2", TabID: "w1:t2", Agent: "claude", SessionID: "other"}},
			},
			want:    focusResult{Result: "requested", Message: strings.Replace(explainResumed, "a new tab", "its existing tab", 1)},
			calls:   []string{"tab list", "pane list", "tab focus w1:t2", "pane split w1:p2 /work/last", "agent start w1:p20", "agent prompt"},
			focused: []string{"w1:p20", "w1:p20"}, pane: "w1:p20",
		},
		{
			// Claude Code started in the tab after herdr's agents were listed, and may run the
			// session, so the session isn't resumed twice.
			name: "Claude Code started late in the task's tab", yaml: explainTask(resumeSession),
			herdr: &fakeHerdr{
				agents: noPaneAgents(),
				tabs:   []herdr.Tab{{TabID: "w1:t2", Label: "task one"}},
				panes:  []herdr.Pane{{PaneID: "w1:p2", TabID: "w1:t2", Agent: "claude"}},
			},
			want:    focusResult{Result: "focused", Message: "Focused the pane in the tab task one. It wasn't asked to write the PR Explanation: click the button again"},
			calls:   []string{"tab list", "pane list"},
			focused: []string{"w1:p2"},
		},
		{
			name: "resuming stops at a dialog", yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: noPaneAgents(), startErrs: []error{notReady}},
			want:  focusResult{Result: "blocked", Message: "Claude Code is waiting for input in the resumed session of one, so it wasn't asked to write the PR Explanation. Answer it and click the button again"},
			calls: resumeCalls,
		},
		{
			name: "resuming fails", yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: noPaneAgents(), startErrs: []error{errors.New("broken")}},
			want: focusResult{Result: "error", Message: "Failed to resume the session: broken"}, calls: resumeCalls,
		},
		{
			name: "no session", yaml: explainTask(`""`), herdr: &fakeHerdr{agents: noPaneAgents()},
			want: focusResult{Result: "started", Message: explainStarted}, calls: newTabCalls("agent prompt"), pane: "explain-",
		},
		{
			name: "no record of the session", yaml: explainTask(noRecordSession), herdr: &fakeHerdr{agents: noPaneAgents()},
			want: focusResult{Result: "started", Message: explainStarted}, calls: newTabCalls("agent prompt"), pane: "explain-",
		},
		{
			name: "the directories of the session are gone", yaml: explainTask(resumeSession), noDirs: true, herdr: &fakeHerdr{agents: noPaneAgents()},
			want: focusResult{Result: "started", Message: explainStarted}, calls: newTabCalls("agent prompt"), pane: "explain-",
		},
		{
			name: "an invalid session ID", yaml: explainTask(`"x; rm"`), herdr: &fakeHerdr{agents: noPaneAgents()},
			want: focusResult{Result: "started", Message: explainStarted}, calls: newTabCalls("agent prompt"), pane: "explain-",
		},
		{
			name: "the new session stops at a dialog", yaml: explainTask(`""`), herdr: &fakeHerdr{agents: noPaneAgents(), startErrs: []error{notReady}},
			want: focusResult{Result: "blocked", Message: explainClose}, calls: newTabCalls(),
		},
		{
			// The owner and the repository ignore case.
			name: "the tab is already open", yaml: explainTask(`""`),
			herdr: &fakeHerdr{agents: noPaneAgents(), tabs: []herdr.Tab{{TabID: "w1:t1", Label: "review o/r#1"}, {TabID: "w1:t2", Label: "explain O/R#1 one"}}},
			want:  focusResult{Result: "focused_existing", Message: explainOpen}, calls: []string{"tab list", "tab focus w1:t2"},
		},
		{
			name: "the tab of another task with the same pull request", yaml: explainTask(`""`),
			herdr: &fakeHerdr{agents: noPaneAgents(), tabs: []herdr.Tab{{TabID: "w1:t2", Label: "explain o/r#1 two"}}},
			want:  focusResult{Result: "started", Message: explainStarted}, calls: newTabCalls("agent prompt"), pane: "explain-",
		},
		{
			name: "a pull request the task doesn't have", pr: "https://github.com/o/r/pull/2", yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: running},
			want: focusResult{Result: "unknown_pull_request", Message: "one doesn't have the pull request in pull_requests"},
		},
		{
			name: "a review of pr-review", yaml: strings.Replace(explainTask(resumeSession), "implementation", "pr-review", 1), herdr: &fakeHerdr{agents: running},
			want: focusResult{Result: "unsupported", Message: "one is a review of pr-review, which writes the PR Explanation itself"},
		},
		{
			name: "outside herdr", outside: true, yaml: explainTask(resumeSession), herdr: &fakeHerdr{agents: running},
			want: focusResult{Result: "outside_herdr", Message: "saki serve isn't running in a herdr pane"},
		},
		{
			name: "herdr isn't running", yaml: explainTask(resumeSession), herdr: &fakeHerdr{listErr: &herdr.Error{Code: herdr.CodeServerNotRunning}},
			want: focusResult{Result: "unavailable", Message: "herdr isn't running"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			writeTask(t, dir, "one", tt.yaml)
			dirs := []string{"/work/first", "/work/last"}
			if tt.noDirs {
				dirs = nil
			}
			l := newResumeLauncher(t, tt.herdr, dirs...)
			if tt.outside {
				l.PaneID = ""
			}
			pr := tt.pr
			if pr == "" {
				pr = explainPR
			}
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, tt.herdr, l)
			if diff := cmp.Diff(tt.want, postExplain(t, h, pr)); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.calls, tt.herdr.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.focused, tt.herdr.focused); diff != "" {
				t.Errorf("focused (-want +got):\n%s", diff)
			}
			checkExplainPrompt(t, tt.herdr, tt.pane, explainPrompt(dir, "one"))
		})
	}
}

// checkExplainPrompt checks that only the target starting with pane got the prompt, once, or
// that none did when pane is empty.
func checkExplainPrompt(t *testing.T, f *fakeHerdr, pane, prompt string) {
	t.Helper()
	if pane == "" {
		if len(f.prompts) != 0 {
			t.Errorf("prompts = %v, want none", f.prompts)
		}
		return
	}
	if len(f.prompts) != 1 || !strings.HasPrefix(f.prompts[0], pane) || f.prompted != prompt {
		t.Errorf("prompts = %q, want %q to %s", f.prompts, prompt, pane)
	}
	// They would make the new session the task's own.
	for _, s := range []string{"dedicated", "set-session"} {
		if strings.Contains(f.prompted, s) {
			t.Errorf("the prompt has %q: %s", s, f.prompted)
		}
	}
}

func TestExplainUnknownTask(t *testing.T) {
	t.Parallel()
	f := &fakeHerdr{}
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", emptyTasksDir(t), nil, f, newLauncher(f))
	if diff := cmp.Diff(focusResult{Result: "unknown_task", Message: "one isn't found"}, postExplain(t, h, explainPR)); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

// TestExplainWhileOpening requests the PR Explanation while the open button is starting
// Claude Code for the task: nothing is sent to it, and its pane isn't forgotten.
func TestExplainWhileOpening(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		session string
		opened  string
		want    string
	}{
		{name: "resuming the session", session: resumeSession, opened: "resumed", want: "The session of one is already starting"},
		{name: "starting a new session", session: `""`, opened: "started", want: "A new session of one is already starting"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			writeTask(t, dir, "one", "name: one\nsession: "+tt.session+"\npull_requests:\n  - "+explainPR+"\n")
			release := make(chan struct{})
			// The agent of the new pane isn't detected yet.
			f := &fakeHerdr{agents: noPaneAgents(), startRelease: release, paneAgents: map[string]*herdr.Agent{"w1:p9": {PaneID: "w1:p9"}}}
			l := newResumeLauncher(t, f, "/work/first", "/work/last")
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, l)
			done := make(chan focusResult)
			go func() {
				done <- postFocusTask(t, h, "one")
			}()
			waitCall(t, f, "agent start w1:p9")
			if diff := cmp.Diff(focusResult{Result: "already_starting", Message: tt.want}, postExplain(t, h, explainPR)); diff != "" {
				t.Errorf("explain (-want +got):\n%s", diff)
			}
			for _, call := range []string{"agent prompt", "pane agent"} {
				if n := countCalls(f, call); n != 0 {
					t.Errorf("%s is called %d times while starting, want 0", call, n)
				}
			}
			close(release)
			if first := <-done; first.Result != tt.opened {
				t.Errorf("open = %+v, want %s", first, tt.opened)
			}
		})
	}
}

// TestExplainNotifiedWhileResuming notifies the task's session of an event while the request
// is resuming it: herdr doesn't see Claude Code in its pane yet, so the pane is forgotten, but
// the request is still sent to it.
func TestExplainNotifiedWhileResuming(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "one", explainTask(resumeSession))
	release := make(chan struct{})
	f := &fakeHerdr{agents: noPaneAgents(), startRelease: release, paneAgents: map[string]*herdr.Agent{"w1:p9": {PaneID: "w1:p9"}}}
	l := newResumeLauncher(t, f, "/work/first", "/work/last")
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, l)
	done := make(chan focusResult)
	go func() {
		done <- postExplain(t, h, explainPR)
	}()
	waitCall(t, f, "agent start w1:p9")
	if got := postNotify(t, l, dir, "notify "+explainPR); got.Result != "not_notified" {
		t.Errorf("notify = %+v, want not_notified", got)
	}
	close(release)
	if diff := cmp.Diff(focusResult{Result: "requested", Message: explainResumed}, <-done); diff != "" {
		t.Errorf("explain (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"w1:p9: " + explainPrompt(dir, "one")}, f.prompts); diff != "" {
		t.Errorf("prompts (-want +got):\n%s", diff)
	}
}

func TestExplainRejected(t *testing.T) {
	t.Parallel()
	const body = `{"task":"one","pull_request":"` + explainPR + `"}`
	tests := []struct {
		name        string
		body        string
		contentType string
		origin      string
		status      int
	}{
		{name: "another site", body: body, contentType: "application/json", origin: "https://example.com", status: http.StatusForbidden},
		{name: "not JSON", body: body, contentType: "text/plain", origin: "http://127.0.0.1:8080", status: http.StatusForbidden},
		{name: "a broken body", body: "{", contentType: "application/json", origin: "http://127.0.0.1:8080", status: http.StatusBadRequest},
		{name: "no pull request", body: `{"task":"one"}`, contentType: "application/json", origin: "http://127.0.0.1:8080", status: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			writeTask(t, dir, "one", explainTask(resumeSession))
			f := &fakeHerdr{}
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, newLauncher(f))
			if rec := postFocusPath(t, h, "/explain", tt.body, tt.contentType, tt.origin); rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}
			if f.agentLists != 0 || len(f.calls) != 0 {
				t.Errorf("called herdr %v", f.calls)
			}
		})
	}
}
