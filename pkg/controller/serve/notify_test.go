package serve_test

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

const notifyPR = "https://github.com/aquaproj/aqua/pull/1"

// notifyTasksDir has tasks with the pull request aquaproj/aqua#1 in pull_requests, and one
// with another pull request:
//   - dev: a dev-flow task whose session s1 runs in w1:p1
//   - parent and sub: tasks of the same session s1, the parent with the URL in another case
//   - review_aquaproj_aqua_1: a review whose session herdr doesn't know, in its review tab
//   - stopped: a task whose session s9 doesn't run
//   - other: a task with another pull request, whose session s2 runs in w1:p2
//   - draft: a task without a session, created by the session s2 (parent_session)
func notifyTasksDir(t *testing.T, dirs ...string) string {
	t.Helper()
	tasks := map[string]string{
		"dev":                    "name: dev\nsession: s1\npull_requests:\n  - " + notifyPR + "\n",
		"parent":                 "name: parent\nsession: s1\npull_requests:\n  - https://github.com/AquaProj/Aqua/pull/1\n",
		"sub":                    "name: sub\nsession: s1\npull_requests:\n  - " + notifyPR + "\n",
		"review_aquaproj_aqua_1": "name: review_aquaproj_aqua_1\ntype: pr-review\nsession: s3\npull_requests:\n  - " + notifyPR + "\n",
		"stopped":                "name: stopped\nsession: s9\npull_requests:\n  - " + notifyPR + "#issuecomment-1\n",
		"other":                  "name: other\nsession: s2\npull_requests:\n  - https://github.com/aquaproj/aqua/pull/2\n",
		"draft":                  "name: draft\nparent_session: s2\npull_requests:\n  - " + notifyPR + "\n",
	}
	dir := emptyTasksDir(t)
	for _, d := range dirs {
		writeTask(t, dir, d, tasks[d])
	}
	return dir
}

// notifyHerdr has the sessions s1 in w1:p1 and s2 in w1:p2, and Claude Code whose session it
// doesn't know in w1:p3, in the review's tab.
func notifyHerdr() *fakeHerdr {
	return &fakeHerdr{
		agents: []herdr.Agent{
			{PaneID: "w1:p1", Kind: "claude", SessionID: "s1", TabID: "w1:t1"},
			{PaneID: "w1:p2", Kind: "claude", SessionID: "s2", TabID: "w1:t2"},
			{PaneID: "w1:p3", Kind: "claude", TabID: "w1:t3"},
		},
		tabs: []herdr.Tab{
			{TabID: "w1:t1", Label: "task dev"},
			{TabID: "w1:t2", Label: "task other"},
			{TabID: "w1:t3", Label: "review aquaproj/aqua#1"},
		},
	}
}

func postNotify(t *testing.T, l *serve.Launcher, tasksDir, text string) focusResult {
	t.Helper()
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", tasksDir, nil, nil, l)
	body, err := json.Marshal(map[string]string{"text": text, "kind": "notify"})
	if err != nil {
		t.Fatal(err)
	}
	rec := postFocusPath(t, h, "/launch", string(body), "application/json", "http://127.0.0.1:8080")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	got := focusResult{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// notifyPrompt is the prompt the pane gets, spelled out to pin the text the specification gives.
func notifyPrompt(event, u, refs string) string {
	return "saki serve: pull request event: " + event + " " + u +
		`. For each of these tasks, follow "When Notified of a Pull Request Event" in its flow: ` + refs
}

func TestNotify(t *testing.T) { //nolint:funlen
	t.Parallel()
	agentBlocked := &herdr.Error{Code: herdr.CodeAgentBlocked, Message: "agent is blocked"}
	agentNotFound := &herdr.Error{Code: herdr.CodeAgentNotFound, Message: "agent target w1:p1 not found"}
	tests := []struct {
		name        string
		dirs        []string
		text        string
		setup       func(f *fakeHerdr)
		paneID      string
		want        focusResult
		wantPrompts func(tasksDir string) []string
		wantFocused []string
	}{
		{
			name: "a dev-flow task",
			dirs: []string{"dev", "other"},
			text: "notify " + notifyPR,
			want: focusResult{Result: "notified", Message: "Notified the session of dev"},
			wantPrompts: func(d string) []string {
				return []string{"w1:p1: " + notifyPrompt("updated", notifyPR, filepath.Join(d, "dev")+" (`saki skill show dev-flow topics/pr-event.md`)")}
			},
			wantFocused: []string{"w1:p1"},
		},
		{
			name: "a review in its tab, with a comment",
			dirs: []string{"review_aquaproj_aqua_1"},
			text: " notify  " + notifyPR + "#issuecomment-5\n",
			want: focusResult{Result: "notified", Message: "Notified the session of review_aquaproj_aqua_1"},
			wantPrompts: func(d string) []string {
				return []string{"w1:p3: " + notifyPrompt("comment", notifyPR+"#issuecomment-5", filepath.Join(d, "review_aquaproj_aqua_1")+" (`saki skill show pr-review topics/pr-event.md`)")}
			},
			wantFocused: []string{"w1:p3"},
		},
		{
			name: "tasks of one session get one prompt",
			dirs: []string{"parent", "sub"},
			text: "notify " + notifyPR + "#pullrequestreview-7",
			want: focusResult{Result: "notified", Message: "Notified the session of parent\nNotified the session of sub"},
			wantPrompts: func(d string) []string {
				return []string{"w1:p1: " + notifyPrompt("review", notifyPR+"#pullrequestreview-7",
					filepath.Join(d, "parent")+" (`saki skill show dev-flow topics/pr-event.md`), "+filepath.Join(d, "sub")+" (`saki skill show dev-flow topics/pr-event.md`)")}
			},
			wantFocused: []string{"w1:p1"},
		},
		{
			name: "some sessions aren't running",
			dirs: []string{"dev", "review_aquaproj_aqua_1", "stopped"},
			text: "notify " + notifyPR + "/files#discussion_r3",
			want: focusResult{Result: "partially_notified", Message: "Notified the session of dev\nNotified the session of review_aquaproj_aqua_1\nThe session of stopped isn't running"},
			wantPrompts: func(d string) []string {
				return []string{
					"w1:p1: " + notifyPrompt("review comment", notifyPR+"#discussion_r3", filepath.Join(d, "dev")+" (`saki skill show dev-flow topics/pr-event.md`)"),
					"w1:p3: " + notifyPrompt("review comment", notifyPR+"#discussion_r3", filepath.Join(d, "review_aquaproj_aqua_1")+" (`saki skill show pr-review topics/pr-event.md`)"),
				}
			},
			wantFocused: []string{"w1:p1"},
		},
		{
			name: "a blocked session isn't notified, the next one is focused",
			dirs: []string{"dev", "review_aquaproj_aqua_1"},
			text: "notify " + notifyPR,
			setup: func(f *fakeHerdr) {
				f.promptErrs = map[string]error{"w1:p1": agentBlocked}
			},
			want: focusResult{Result: "partially_notified", Message: "The session of dev is waiting for input, so it wasn't notified\nNotified the session of review_aquaproj_aqua_1"},
			wantPrompts: func(d string) []string {
				return []string{
					"w1:p1: " + notifyPrompt("updated", notifyPR, filepath.Join(d, "dev")+" (`saki skill show dev-flow topics/pr-event.md`)"),
					"w1:p3: " + notifyPrompt("updated", notifyPR, filepath.Join(d, "review_aquaproj_aqua_1")+" (`saki skill show pr-review topics/pr-event.md`)"),
				}
			},
			wantFocused: []string{"w1:p3"},
		},
		{
			// parent_session is the session of another task: the event isn't sent to its pane.
			name: "parent_session isn't notified",
			dirs: []string{"dev", "draft"},
			text: "notify " + notifyPR,
			want: focusResult{Result: "partially_notified", Message: "Notified the session of dev\nThe session of draft isn't running"},
			wantPrompts: func(d string) []string {
				return []string{"w1:p1: " + notifyPrompt("updated", notifyPR, filepath.Join(d, "dev")+" (`saki skill show dev-flow topics/pr-event.md`)")}
			},
			wantFocused: []string{"w1:p1"},
		},
		{
			name: "no session notified",
			dirs: []string{"dev", "stopped"},
			text: "notify " + notifyPR,
			setup: func(f *fakeHerdr) {
				f.promptErrs = map[string]error{"w1:p1": agentNotFound}
			},
			want: focusResult{Result: "not_notified", Message: "The session of dev isn't running\nThe session of stopped isn't running"},
			wantPrompts: func(d string) []string {
				return []string{"w1:p1: " + notifyPrompt("updated", notifyPR, filepath.Join(d, "dev")+" (`saki skill show dev-flow topics/pr-event.md`)")}
			},
		},
		{
			name: "prompt fails",
			dirs: []string{"dev"},
			text: "notify " + notifyPR,
			setup: func(f *fakeHerdr) {
				f.promptErr = errors.New("broken pipe")
			},
			want: focusResult{Result: "not_notified", Message: "Failed to notify the session of dev: broken pipe"},
			wantPrompts: func(d string) []string {
				return []string{"w1:p1: " + notifyPrompt("updated", notifyPR, filepath.Join(d, "dev")+" (`saki skill show dev-flow topics/pr-event.md`)")}
			},
		},
		{
			name: "focus fails",
			dirs: []string{"dev"},
			text: "notify " + notifyPR,
			setup: func(f *fakeHerdr) {
				f.focusErr = errors.New("pane closed")
			},
			want: focusResult{Result: "notified", Message: "Notified the session of dev\nFailed to focus the notified session: pane closed"},
			wantPrompts: func(d string) []string {
				return []string{"w1:p1: " + notifyPrompt("updated", notifyPR, filepath.Join(d, "dev")+" (`saki skill show dev-flow topics/pr-event.md`)")}
			},
			wantFocused: []string{"w1:p1"},
		},
		{
			name: "no task",
			dirs: []string{"other"},
			text: "notify " + notifyPR,
			want: focusResult{Result: "no_task", Message: "No task has aquaproj/aqua#1 in pull_requests"},
		},
		{
			name: "invalid URL",
			dirs: []string{"dev"},
			text: "notify " + notifyPR + "#top",
			want: focusResult{Result: "invalid_event_url", Message: "The URL to notify is invalid"},
		},
		{
			name:   "outside herdr",
			dirs:   []string{"dev"},
			text:   "notify " + notifyPR,
			paneID: "-",
			want:   focusResult{Result: "outside_herdr", Message: "saki serve isn't running in a herdr pane"},
		},
		{
			name: "herdr isn't running",
			dirs: []string{"dev"},
			text: "notify " + notifyPR,
			setup: func(f *fakeHerdr) {
				f.listErr = &herdr.Error{Code: herdr.CodeServerNotRunning, Message: "not running"}
			},
			want: focusResult{Result: "unavailable", Message: "herdr isn't running"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tasksDir := notifyTasksDir(t, tt.dirs...)
			f := notifyHerdr()
			if tt.setup != nil {
				tt.setup(f)
			}
			l := newLauncher(f)
			if tt.paneID == "-" {
				l.PaneID = ""
			}
			got := postNotify(t, l, tasksDir, tt.text)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			var wantPrompts []string
			if tt.wantPrompts != nil {
				wantPrompts = tt.wantPrompts(filepath.ToSlash(tasksDir))
			}
			if diff := cmp.Diff(wantPrompts, f.prompts); diff != "" {
				t.Errorf("prompts (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantFocused, f.focused); diff != "" {
				t.Errorf("focused (-want +got):\n%s", diff)
			}
			// Notifying never starts or resumes a session.
			for _, c := range f.calls {
				if createsTab(c) {
					t.Errorf("created a tab: %v", f.calls)
				}
			}
		})
	}
}
