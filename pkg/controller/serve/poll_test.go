package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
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
	return json.Marshal(map[string]any{"data": data, "errors": errs}) //nolint:wrapcheck
}

// set sets aquaproj/aqua#1, the pull request of the tests.
func (f *fakeGitHub) set(pr map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prs == nil {
		f.prs = map[string]map[string]any{}
	}
	f.prs["aquaproj/aqua#1"] = pr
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
	state    string
	head     int
	authors  map[int]string
	comments [][3]string // id, minute, login of a user
	bots     [][2]string // id, minute of comments of a bot
	reviews  [][4]string // id, minute, body, login
}

// json returns the pull request as GitHub's GraphQL API returns it.
func (s *prSpec) json() map[string]any {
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
	return map[string]any{
		"url": pollPR, "state": state, "headRefOid": fmt.Sprintf("c%d", s.head),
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
	var b strings.Builder
	b.WriteString("name: dev\nstatus: " + status + "\nclaude_sessions:\n  - id: s1\npull_requests:\n")
	for _, pr := range prs {
		b.WriteString("  - " + pr + "\n")
	}
	writeTask(t, e.tasksDir, "dev", b.String())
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
	return "w1:p1: saki serve: pull request event: " + events +
		`. For each of these tasks, follow "When Notified of a Pull Request Event" in its flow: ` +
		filepath.Join(e.tasksDir, "dev") + " (`saki skill show dev-flow`)"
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
	spec.reviews = [][4]string{{"100", "2", "", "bob"}, {"101", "0", "approve", "bob"}}
	e.github.set(spec.json())
	checkPrompts(t, 3, []string{e.prompt("review " + pollPR + "#pullrequestreview-101; " + comment)}, e.poll(t))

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
	e.github.mu.Lock()
	e.github.queryErr = errors.New("network")
	e.github.mu.Unlock()
	checkPrompts(t, 3, nil, e.poll(t))

	// The failure doesn't move the time the events are new after.
	e.github.mu.Lock()
	e.github.queryErr = nil
	e.github.mu.Unlock()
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
}

func TestPoller_notRunning(t *testing.T) {
	t.Parallel()
	e := newPollEnv(t)
	writeTask(t, e.tasksDir, "dev", "name: dev\nstatus: doing\nclaude_sessions:\n  - id: s9\npull_requests:\n  - "+pollPR+"\n")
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
