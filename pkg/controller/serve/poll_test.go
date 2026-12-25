package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// fakeGitHub returns the pull requests in prs by <owner>/<repo>#<number>, as GitHub's
// GraphQL API does. A pull request missing in prs isn't found.
type fakeGitHub struct {
	mu       sync.Mutex
	prs      map[string]map[string]any
	loginErr error
	queryErr error
	// failQuery, if not nil, fails a query asking for the pull requests it returns true for.
	failQuery func(names []string) bool
	// fetched are the pull requests each query asked for, one string for each query.
	fetched []string
}

var aliasPattern = regexp.MustCompile(`(p\d+): repository\(owner: "([^"]+)", name: "([^"]+)"\) \{ pullRequest\(number: (\d+)\)`)

func (f *fakeGitHub) Login(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loginErr != nil {
		return "", f.loginErr
	}
	return "me", nil
}

func (f *fakeGitHub) GraphQL(_ context.Context, query string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data := map[string]any{}
	var errs []any
	var names []string
	for _, m := range aliasPattern.FindAllStringSubmatch(query, -1) {
		name := m[2] + "/" + m[3] + "#" + m[4]
		names = append(names, name)
		pr, ok := f.prs[name]
		if !ok {
			data[m[1]] = map[string]any{"pullRequest": nil}
			errs = append(errs, map[string]any{"message": "not found " + name, "path": []string{m[1], "pullRequest"}})
			continue
		}
		data[m[1]] = map[string]any{"pullRequest": pr}
	}
	f.fetched = append(f.fetched, strings.Join(names, ","))
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	if f.failQuery != nil && f.failQuery(names) {
		return nil, errors.New("timeout")
	}
	return json.Marshal(map[string]any{"data": data, "errors": errs}) //nolint:wrapcheck
}

// set sets aquaproj/aqua#1, the pull request of the tests.
func (f *fakeGitHub) set(pr map[string]any) {
	f.setPR(1, pr)
}

// setPR sets aquaproj/aqua#<number>.
func (f *fakeGitHub) setPR(number int, pr map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prs == nil {
		f.prs = map[string]map[string]any{}
	}
	f.prs[fmt.Sprintf("aquaproj/aqua#%d", number)] = pr
}

func (f *fakeGitHub) setQueryErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queryErr = err
}

const pollPR = "https://github.com/aquaproj/aqua/pull/1"

// pollTime is the time n minutes after the first round starts. Each round starts a minute
// after the last one.
func pollTime(n int) time.Time {
	return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Minute)
}

func minute(n int) string {
	return pollTime(n).Format(time.RFC3339)
}

// prSpec describes a pull request, with the commits c1 to c<head>, authored by the user
// unless authors says otherwise.
type prSpec struct {
	// number is the number of the pull request, 1 unless it's given.
	number   int
	state    string
	closedAt string // the minute the pull request was merged or closed
	head     int
	authors  map[int]string
	comments [][3]string // id, minute, login of a user
	bots     [][2]string // id, minute of comments of a bot
	reviews  [][4]string // id, minute, body, login
}

// json returns the pull request as GitHub's GraphQL API returns it.
func (s *prSpec) json() map[string]any {
	pollPR := pollPR
	if s.number != 0 {
		pollPR = fmt.Sprintf("https://github.com/aquaproj/aqua/pull/%d", s.number)
	}
	state := s.state
	if state == "" {
		state = "OPEN"
	}
	var commits []any
	for i := 1; i <= s.head; i++ {
		author := s.authors[i]
		if author == "" {
			author = "me"
		}
		commits = append(commits, map[string]any{"commit": map[string]any{
			"oid": fmt.Sprintf("c%d", i), "committedDate": minute(i - 10),
			"author": map[string]any{"user": map[string]any{"login": author}}, "committer": map[string]any{"user": nil},
		}})
	}
	comments := make([]any, 0, len(s.comments)+len(s.bots))
	for _, c := range s.comments {
		comments = append(comments, map[string]any{
			"databaseId": json.Number(c[0]), "url": pollPR + "#issuecomment-" + c[0], "createdAt": minute(atoi(c[1])),
			"author": map[string]any{"__typename": "User", "login": c[2]},
		})
	}
	for _, c := range s.bots {
		comments = append(comments, map[string]any{
			"databaseId": json.Number(c[0]), "url": pollPR + "#issuecomment-" + c[0], "createdAt": minute(atoi(c[1])),
			"author": map[string]any{"__typename": "Bot", "login": "github-actions"},
		})
	}
	reviews := make([]any, 0, len(s.reviews))
	for _, r := range s.reviews {
		reviews = append(reviews, map[string]any{
			"databaseId": json.Number(r[0]), "url": pollPR + "#pullrequestreview-" + r[0], "state": "COMMENTED", "body": r[2],
			"submittedAt": minute(atoi(r[1])), "author": map[string]any{"__typename": "User", "login": r[3]},
			"comments": map[string]any{"nodes": []any{}},
		})
	}
	var closedAt any
	if s.closedAt != "" {
		closedAt = minute(atoi(s.closedAt))
	}
	return map[string]any{
		"url": pollPR, "state": state, "closedAt": closedAt, "headRefOid": fmt.Sprintf("c%d", s.head),
		"commits":  map[string]any{"nodes": commits},
		"comments": map[string]any{"nodes": comments},
		"reviews":  map[string]any{"nodes": reviews},
	}
}

func atoi(s string) int {
	var n int
	_, _ = fmt.Sscan(s, &n)
	return n
}

// pollEnv is a poller with the task dev, whose session s1 runs in w1:p1, and the fakes.
type pollEnv struct {
	tasksDir string
	herdr    *fakeHerdr
	github   *fakeGitHub
	poller   *serve.Poller
	round    int
}

func newPollEnv(t *testing.T) *pollEnv {
	t.Helper()
	e := &pollEnv{
		tasksDir: emptyTasksDir(t),
		herdr:    notifyHerdr(),
		github:   &fakeGitHub{},
	}
	e.poller = &serve.Poller{
		Launcher: &serve.Launcher{Herdr: e.herdr, PaneID: "w1:p0"},
		GitHub:   e.github,
		TasksDir: e.tasksDir,
		Interval: time.Minute,
		Logger:   slog.New(slog.DiscardHandler),
		Now: func() time.Time {
			return pollTime(e.round - 1)
		},
	}
	return e
}

func (e *pollEnv) writeDev(t *testing.T, status string, prs ...string) {
	t.Helper()
	e.writeTask(t, "dev", status, prs...)
}

// writeTask writes the task dir, whose session is s1 as dev's.
func (e *pollEnv) writeTask(t *testing.T, dir, status string, prs ...string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("name: " + dir + "\nstatus: " + status + "\nsession: s1\npull_requests:\n")
	for _, pr := range prs {
		b.WriteString("  - " + pr + "\n")
	}
	writeTask(t, e.tasksDir, dir, b.String())
}

// poll runs a round and returns the prompts sent in it.
func (e *pollEnv) poll(t *testing.T) []string {
	t.Helper()
	e.round++
	e.herdr.mu.Lock()
	before := len(e.herdr.prompts)
	e.herdr.mu.Unlock()
	e.poller.Poll(t.Context())
	e.herdr.mu.Lock()
	defer e.herdr.mu.Unlock()
	return append([]string(nil), e.herdr.prompts[before:]...)
}

func (e *pollEnv) prompt(events string) string {
	return e.promptTo(events, "dev")
}

// promptTo is the prompt of the events to w1:p1 for the dev-flow tasks dirs.
func (e *pollEnv) promptTo(events string, dirs ...string) string {
	refs := make([]string, len(dirs))
	for i, d := range dirs {
		refs[i] = filepath.Join(e.tasksDir, d) + " (`saki skill show dev-flow topics/pr-event.md`)"
	}
	return "w1:p1: saki serve: pull request event: " + events +
		`. For each of these tasks, follow "When Notified of a Pull Request Event" in its flow: ` +
		strings.Join(refs, ", ")
}

func (e *pollEnv) setPromptErr(err error) {
	e.herdr.mu.Lock()
	defer e.herdr.mu.Unlock()
	if err == nil {
		e.herdr.promptErrs = nil
		return
	}
	e.herdr.promptErrs = map[string]error{"w1:p1": err}
}

func blocked() error {
	return &herdr.Error{Code: herdr.CodeAgentBlocked, Message: "blocked"}
}

func checkPrompts(t *testing.T, round int, want, got []string) {
	t.Helper()
	if len(want) == 0 && len(got) == 0 {
		return
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("round %d: (-want, +got)\n%s", round, diff)
	}
}

func TestPoller_events(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1, comments: [][3]string{{"10", "-5", "alice"}}}
	e.github.set(spec.json())
	checkPrompts(t, 1, nil, e.poll(t)) // the first round only takes the state

	spec.head = 2
	spec.authors = map[int]string{2: "autofix-ci"}
	spec.comments = append(spec.comments, [3]string{"11", "1", "alice"}, [3]string{"12", "1", "me"})
	spec.bots = [][2]string{{"13", "1"}}
	spec.reviews = [][4]string{{"100", "0", "please fix", "bob"}}
	e.github.set(spec.json())
	checkPrompts(t, 2, []string{e.prompt("updated " + pollPR + "; review " + pollPR + "#pullrequestreview-100; comment " + pollPR + "#issuecomment-11")}, e.poll(t))

	checkPrompts(t, 3, nil, e.poll(t)) // nothing new
}

func TestPoller_blocked(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "in-review", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	spec.comments = [][3]string{{"11", "1", "alice"}}
	e.github.set(spec.json())
	e.herdr.promptErrs = map[string]error{"w1:p1": &herdr.Error{Code: herdr.CodeAgentBlocked, Message: "blocked"}}
	comment := "comment " + pollPR + "#issuecomment-11"
	checkPrompts(t, 2, []string{e.prompt(comment)}, e.poll(t))

	// The pending event is sent again with the new one, even after the pull request is merged.
	e.herdr.mu.Lock()
	e.herdr.promptErrs = nil
	e.herdr.mu.Unlock()
	spec.state = "MERGED"
	spec.closedAt = "2"
	spec.reviews = [][4]string{{"100", "2", "", "bob"}, {"101", "0", "approve", "bob"}}
	e.github.set(spec.json())
	checkPrompts(t, 3, []string{e.prompt("review " + pollPR + "#pullrequestreview-101; " + comment + "; merged " + pollPR)}, e.poll(t))

	// A merged pull request isn't fetched again.
	checkPrompts(t, 4, nil, e.poll(t))
	if diff := cmp.Diff([]string{"aquaproj/aqua#1", "aquaproj/aqua#1", "aquaproj/aqua#1"}, e.github.fetched); diff != "" {
		t.Errorf("fetched (-want, +got)\n%s", diff)
	}
}

func TestPoller_newPullRequest(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing")
	e.poll(t) // round 1 starts at minute 0

	e.poll(t) // round 2 starts at minute 1

	// The pull request is added after round 2 started, and the bot's review came before round 3.
	// Events after the start of round 2 are new; the comment before isn't.
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1, comments: [][3]string{{"10", "0", "alice"}}, reviews: [][4]string{{"100", "2", "fix this", "coderabbitai"}}}
	e.github.set(spec.json())
	e.github.setQueryErr(errors.New("network"))
	checkPrompts(t, 3, nil, e.poll(t))

	// The failure doesn't move the time the events are new after.
	e.github.setQueryErr(nil)
	checkPrompts(t, 4, []string{e.prompt("review " + pollPR + "#pullrequestreview-100")}, e.poll(t))
}

func TestPoller_doneTask(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "done", pollPR)
	e.github.set((&prSpec{head: 1}).json())
	e.poll(t)
	e.poll(t)
	if len(e.github.fetched) != 0 {
		t.Errorf("the pull request of a done task shouldn't be fetched: %v", e.github.fetched)
	}
}

func TestPoller_unreadableTask(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	// The task as last read is still watched, however many rounds its task.yaml is broken.
	writeTask(t, e.tasksDir, "dev", "name: [")
	e.poll(t)
	spec.comments = [][3]string{{"11", "1", "alice"}}
	e.github.set(spec.json())
	checkPrompts(t, 3, []string{e.prompt("comment " + pollPR + "#issuecomment-11")}, e.poll(t))

	// Fixed, the task keeps its base: only the comment since is new.
	e.writeDev(t, "doing", pollPR)
	spec.comments = append(spec.comments, [3]string{"12", "3", "alice"})
	e.github.set(spec.json())
	checkPrompts(t, 4, []string{e.prompt("comment " + pollPR + "#issuecomment-12")}, e.poll(t))
}

func TestPoller_notRunning(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	writeTask(t, e.tasksDir, "dev", "name: dev\nstatus: doing\nsession: s9\npull_requests:\n  - "+pollPR+"\n")
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)
	spec.comments = [][3]string{{"11", "1", "alice"}}
	e.github.set(spec.json())
	checkPrompts(t, 2, nil, e.poll(t))
	checkPrompts(t, 3, nil, e.poll(t)) // the event was dropped
}

func TestPoller_loginFailure(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	e.github.loginErr = errors.New("no token")
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)
	if len(e.github.fetched) != 0 {
		t.Fatalf("nothing should be fetched without the login: %v", e.github.fetched)
	}
	// The first fetch takes the state.
	e.github.mu.Lock()
	e.github.loginErr = nil
	e.github.mu.Unlock()
	spec.comments = [][3]string{{"11", "1", "alice"}}
	e.github.set(spec.json())
	checkPrompts(t, 2, nil, e.poll(t))
}

func TestPoller_pendingWithDifferentEvents(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	e.writeTask(t, "sub", "doing")
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t) // round 1 at minute 0

	// Round 2 at minute 1: dev's session is waiting at a dialog.
	spec.comments = [][3]string{{"11", "0", "alice"}}
	e.github.set(spec.json())
	e.setPromptErr(blocked())
	e.poll(t)

	// Round 3: sub, in the same session, watches the pull request from now on. Its events are
	// after the start of round 2, so the comment isn't one of them, and it gets its own prompt.
	e.setPromptErr(nil)
	e.writeTask(t, "sub", "doing", pollPR)
	spec.reviews = [][4]string{{"100", "2", "fix", "bob"}}
	e.github.set(spec.json())
	review := "review " + pollPR + "#pullrequestreview-100"
	checkPrompts(t, 3, []string{
		e.promptTo("comment "+pollPR+"#issuecomment-11; "+review, "dev"),
		e.promptTo(review, "sub"),
	}, e.poll(t))
}

func TestPoller_pendingUpdated(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1, authors: map[int]string{2: "alice", 3: "alice"}}
	e.github.set(spec.json())
	e.poll(t)

	spec.head = 2
	e.github.set(spec.json())
	e.setPromptErr(blocked())
	e.poll(t)

	// The pending updated and the new one are one, and the fetch failing doesn't stop sending.
	e.setPromptErr(nil)
	spec.head = 3
	e.github.set(spec.json())
	checkPrompts(t, 3, []string{e.prompt("updated " + pollPR)}, e.poll(t))

	e.setPromptErr(blocked())
	spec.comments = [][3]string{{"11", "2", "alice"}}
	e.github.set(spec.json())
	e.poll(t)
	e.setPromptErr(nil)
	e.github.setQueryErr(errors.New("network"))
	checkPrompts(t, 5, []string{e.prompt("comment " + pollPR + "#issuecomment-11")}, e.poll(t))
}

func TestPoller_pendingSessionGone(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	spec.comments = [][3]string{{"11", "0", "alice"}}
	e.github.set(spec.json())
	e.setPromptErr(blocked())
	e.poll(t)

	// The session is gone: the pending events are dropped, and not sent when it's back.
	e.setPromptErr(nil)
	agents := e.herdr.agents
	e.herdr.agents = nil
	checkPrompts(t, 3, nil, e.poll(t))
	e.herdr.agents = agents
	checkPrompts(t, 4, nil, e.poll(t))
}

func TestPoller_tasksDirUnreadable(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	spec.comments = [][3]string{{"11", "0", "alice"}}
	e.github.set(spec.json())
	e.setPromptErr(blocked())
	e.poll(t)

	// While the tasks directory can't be read, nothing is fetched or sent.
	e.setPromptErr(nil)
	moved := e.tasksDir + ".moved"
	if err := os.Rename(e.tasksDir, moved); err != nil {
		t.Fatal(err)
	}
	fetched := len(e.github.fetched)
	checkPrompts(t, 3, nil, e.poll(t))
	if len(e.github.fetched) != fetched {
		t.Errorf("nothing should be fetched while the tasks can't be read")
	}
	if err := os.Rename(moved, e.tasksDir); err != nil {
		t.Fatal(err)
	}
	checkPrompts(t, 4, []string{e.prompt("comment " + pollPR + "#issuecomment-11")}, e.poll(t))
}

func TestPoller_backToWatched(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t) // round 1 at minute 0

	e.writeDev(t, "done", pollPR)
	e.poll(t) // round 2 at minute 1

	e.poll(t) // round 3 at minute 2

	// Watched again in round 4: the events after the start of round 3 are new.
	e.writeDev(t, "doing", pollPR)
	spec.comments = [][3]string{{"11", "1", "alice"}, {"12", "3", "alice"}}
	e.github.set(spec.json())
	checkPrompts(t, 4, []string{e.prompt("comment " + pollPR + "#issuecomment-12")}, e.poll(t))
}

func TestPoller_partialFailure(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	prs := make([]string, 0, 22)
	specs := make([]*prSpec, 21)
	for i := range specs {
		prs = append(prs, fmt.Sprintf("https://github.com/aquaproj/aqua/pull/%d", i+1))
		specs[i] = &prSpec{number: i + 1, head: 1}
		e.github.setPR(i+1, specs[i].json())
	}
	// #42 isn't found, which fails only itself.
	e.writeDev(t, "doing", append(prs, "https://github.com/aquaproj/aqua/pull/42")...)
	e.poll(t)

	// The query of #21, the second of 20 each, fails; #1 is told.
	e.github.mu.Lock()
	e.github.failQuery = func(names []string) bool { return slices.Contains(names, "aquaproj/aqua#21") }
	e.github.mu.Unlock()
	specs[0].comments = [][3]string{{"11", "1", "alice"}}
	e.github.setPR(1, specs[0].json())
	specs[20].comments = [][3]string{{"21", "1", "alice"}}
	e.github.setPR(21, specs[20].json())
	checkPrompts(t, 2, []string{e.prompt("comment " + pollPR + "#issuecomment-11")}, e.poll(t))

	// #21 keeps its base, so its comment is told when it's fetched.
	e.github.mu.Lock()
	e.github.failQuery = nil
	e.github.mu.Unlock()
	checkPrompts(t, 3, []string{e.prompt("comment https://github.com/aquaproj/aqua/pull/21#issuecomment-21")}, e.poll(t))
}

func TestPoller_pendingOfTaskDone(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	spec.comments = [][3]string{{"11", "0", "alice"}}
	e.github.set(spec.json())
	e.setPromptErr(blocked())
	e.poll(t)

	// The task is done: its pending events are dropped, and not sent when it's resumed.
	e.setPromptErr(nil)
	e.writeDev(t, "done", pollPR)
	checkPrompts(t, 3, nil, e.poll(t))
	e.writeDev(t, "doing", pollPR)
	checkPrompts(t, 4, nil, e.poll(t))
}

func TestPoller_merged(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"MERGED", "CLOSED"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			e := newPollEnv(t)
			e.writeDev(t, "in-review", pollPR)
			spec := &prSpec{head: 1}
			e.github.set(spec.json())
			checkPrompts(t, 1, nil, e.poll(t))

			// Told whoever merged or closed it.
			spec.state = state
			spec.closedAt = "1"
			e.github.set(spec.json())
			checkPrompts(t, 2, []string{e.prompt(strings.ToLower(state) + " " + pollPR)}, e.poll(t))

			checkPrompts(t, 3, nil, e.poll(t))
		})
	}
}

func TestPoller_mergedBeforeStart(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "in-review", pollPR)
	spec := &prSpec{head: 1, state: "MERGED", closedAt: "-5"}
	e.github.set(spec.json())
	checkPrompts(t, 1, nil, e.poll(t))
	checkPrompts(t, 2, nil, e.poll(t))
}

func TestPoller_mergedBeforeFirstFetch(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "in-review", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.github.setQueryErr(errors.New("network"))
	checkPrompts(t, 1, nil, e.poll(t))

	// Watched since the first round, it has no base until it's fetched.
	e.github.setQueryErr(nil)
	spec.state = "MERGED"
	spec.closedAt = "1"
	e.github.set(spec.json())
	checkPrompts(t, 2, nil, e.poll(t))
}

func TestPoller_mergedNewPullRequest(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		closedAt string
		want     bool
	}{
		{name: "merged after the round before", closedAt: "2", want: true},
		{name: "merged before the round before", closedAt: "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newPollEnv(t)
			e.writeDev(t, "doing")
			e.poll(t) // round 1 starts at minute 0
			e.poll(t) // round 2 starts at minute 1

			e.writeDev(t, "doing", pollPR)
			e.github.set((&prSpec{head: 1, state: "MERGED", closedAt: tt.closedAt}).json())
			var want []string
			if tt.want {
				want = []string{e.prompt("merged " + pollPR)}
			}
			checkPrompts(t, 3, want, e.poll(t))
		})
	}
}

func TestPoller_mergedBlocked(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "in-review", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	spec.state = "MERGED"
	spec.closedAt = "1"
	e.github.set(spec.json())
	e.setPromptErr(blocked())
	merged := e.prompt("merged " + pollPR)
	checkPrompts(t, 2, []string{merged}, e.poll(t))

	// Sent again though the merged pull request isn't fetched again.
	e.setPromptErr(nil)
	checkPrompts(t, 3, []string{merged}, e.poll(t))
	checkPrompts(t, 4, nil, e.poll(t))
}

// setHerdr changes the fake herdr by set.
func (e *pollEnv) setHerdr(set func(f *fakeHerdr)) {
	e.herdr.mu.Lock()
	defer e.herdr.mu.Unlock()
	set(e.herdr)
}

func TestPoller_listAgentsFailure(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	// Round 2: the session is waiting at a dialog, so the comment is pending.
	comment := "comment " + pollPR + "#issuecomment-11"
	spec.comments = [][3]string{{"11", "0", "alice"}}
	e.github.set(spec.json())
	e.setPromptErr(blocked())
	checkPrompts(t, 2, []string{e.prompt(comment)}, e.poll(t))
	e.setPromptErr(nil)

	// Rounds 3 and 4: the agents can't be listed. Neither the pending event nor the new ones
	// are lost, also when the pull request is merged and there is nothing new.
	e.setHerdr(func(f *fakeHerdr) { f.listErr = errors.New("herdr agent list timed out after 30s") })
	spec.reviews = [][4]string{{"100", "2", "fix", "bob"}}
	spec.state = "MERGED"
	spec.closedAt = "2"
	e.github.set(spec.json())
	checkPrompts(t, 3, nil, e.poll(t))
	checkPrompts(t, 4, nil, e.poll(t))

	// herdr is back: all of them are sent once.
	e.setHerdr(func(f *fakeHerdr) { f.listErr = nil })
	checkPrompts(t, 5, []string{e.prompt(comment + "; review " + pollPR + "#pullrequestreview-100; merged " + pollPR)}, e.poll(t))
	checkPrompts(t, 6, nil, e.poll(t))
}

// The events kept as herdr failed are dropped when the session turns out not to be running,
// or the task is done.
func TestPoller_listAgentsFailureDropped(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status string
		agents []herdr.Agent
	}{
		{name: "session not running", status: "doing"},
		{name: "task done", status: "done", agents: notifyHerdr().agents},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newPollEnv(t)
			e.writeDev(t, "doing", pollPR)
			spec := &prSpec{head: 1}
			e.github.set(spec.json())
			e.poll(t)

			spec.comments = [][3]string{{"11", "0", "alice"}}
			e.github.set(spec.json())
			e.setHerdr(func(f *fakeHerdr) { f.listErr = errors.New("timeout") })
			checkPrompts(t, 2, nil, e.poll(t))

			e.writeDev(t, tt.status, pollPR)
			e.setHerdr(func(f *fakeHerdr) {
				f.listErr = nil
				f.agents = tt.agents
			})
			checkPrompts(t, 3, nil, e.poll(t))

			e.writeDev(t, "doing", pollPR)
			e.setHerdr(func(f *fakeHerdr) { f.agents = notifyHerdr().agents })
			checkPrompts(t, 4, nil, e.poll(t))
		})
	}
}

// Only the events of the task whose tab can't be looked for are kept.
func TestPoller_listTabsFailure(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	// herdr doesn't know the session of dev, which runs in the tab "task dev".
	writeTask(t, e.tasksDir, "dev", "name: dev\nstatus: doing\nsession: s9\npull_requests:\n  - "+pollPR+"\n")
	e.writeTask(t, "sub", "doing", pollPR)
	e.herdr.agents = append(e.herdr.agents, herdr.Agent{PaneID: "w1:p4", Kind: "claude", TabID: "w1:t4"})
	e.herdr.tabs = []herdr.Tab{{TabID: "w1:t4", Label: "task dev"}}
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	comment := "comment " + pollPR + "#issuecomment-11"
	spec.comments = [][3]string{{"11", "0", "alice"}}
	e.github.set(spec.json())
	e.setHerdr(func(f *fakeHerdr) { f.tabsErr = errors.New("timeout") })
	checkPrompts(t, 2, []string{e.promptTo(comment, "sub")}, e.poll(t))

	e.setHerdr(func(f *fakeHerdr) { f.tabsErr = nil })
	checkPrompts(t, 3, []string{strings.Replace(e.prompt(comment), "w1:p1", "w1:p4", 1)}, e.poll(t))
	checkPrompts(t, 4, nil, e.poll(t))
}

func TestPoller_resumedPaneFailure(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	writeTask(t, e.tasksDir, "dev", "name: dev\nstatus: doing\nsession: "+resumeSession+"\npull_requests:\n  - "+pollPR+"\n")
	l := newResumeLauncher(t, e.herdr, "/work/first", "/work/last")
	e.poller.Launcher = l
	// No tab of dev exists, so the session is resumed rather than a pane in the tab focused.
	e.herdr.tabs = nil
	// Resume the session in w1:p9, where it stops at a dialog: herdr doesn't know its session.
	e.herdr.startErrs = []error{&herdr.Error{Code: herdr.CodeAgentNotReady, Message: "not ready"}}
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", e.tasksDir, nil, e.herdr, l)
	if got := postFocusTask(t, h, "dev"); got.Result != "blocked" {
		t.Fatalf("resume = %+v, want blocked", got)
	}
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	spec.comments = [][3]string{{"11", "0", "alice"}}
	e.github.set(spec.json())
	e.setHerdr(func(f *fakeHerdr) { f.paneAgentErr = errors.New("timeout") })
	checkPrompts(t, 2, nil, e.poll(t))

	e.setHerdr(func(f *fakeHerdr) {
		f.paneAgentErr = nil
		f.paneAgents = map[string]*herdr.Agent{"w1:p9": {PaneID: "w1:p9", Kind: "claude"}}
	})
	want := strings.Replace(e.prompt("comment "+pollPR+"#issuecomment-11"), "w1:p1", "w1:p9", 1)
	checkPrompts(t, 3, []string{want}, e.poll(t))
}

// A prompt that failed to be sent may have reached the session, so its events, both the
// pending and the new ones, aren't sent again.
func TestPoller_promptFailure(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	e.writeDev(t, "doing", pollPR)
	spec := &prSpec{head: 1}
	e.github.set(spec.json())
	e.poll(t)

	spec.comments = [][3]string{{"11", "0", "alice"}}
	e.github.set(spec.json())
	e.setHerdr(func(f *fakeHerdr) { f.listErr = errors.New("timeout") })
	checkPrompts(t, 2, nil, e.poll(t))

	e.setHerdr(func(f *fakeHerdr) { f.listErr = nil })
	e.setPromptErr(errors.New("herdr agent prompt timed out after 30s"))
	spec.comments = append(spec.comments, [3]string{"12", "2", "alice"})
	e.github.set(spec.json())
	checkPrompts(t, 3, []string{e.prompt("comment " + pollPR + "#issuecomment-11; comment " + pollPR + "#issuecomment-12")}, e.poll(t))

	e.setPromptErr(nil)
	checkPrompts(t, 4, nil, e.poll(t))
}
