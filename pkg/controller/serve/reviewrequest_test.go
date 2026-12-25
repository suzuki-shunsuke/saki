package serve_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// searchGitHub returns out or err for any GraphQL query, and keeps the last query.
type searchGitHub struct {
	out   string
	err   error
	query string
}

func (g *searchGitHub) Login(context.Context) (string, error) {
	return "", errors.New("the login is taken from the response of the query")
}

func (g *searchGitHub) GraphQL(_ context.Context, query string) ([]byte, error) {
	g.query = query
	return []byte(g.out), g.err
}

// requestNow is when the rounds run.
func requestNow() time.Time {
	return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
}

// ago is the time d before the round.
func ago(d time.Duration) string {
	return requestNow().Add(-d).Format(time.RFC3339)
}

// request is a request of a review: when, and the login, or "" for a team.
type request [2]string

func prNode(url, title string, requests ...request) map[string]any {
	events := make([]any, 0, len(requests))
	for _, r := range requests {
		reviewer := map[string]any{}
		if r[1] != "" {
			reviewer["login"] = r[1]
		}
		events = append(events, map[string]any{"createdAt": r[0], "requestedReviewer": reviewer})
	}
	return map[string]any{"url": url, "title": title, "timelineItems": map[string]any{"nodes": events}}
}

func searchResponse(t *testing.T, count int, nodes ...map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"data": map[string]any{
		"viewer": map[string]any{"login": "me"},
		"search": map[string]any{"issueCount": count, "nodes": append([]map[string]any{}, nodes...)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type reviewRequestEnv struct {
	*serve.ReviewRequester

	gh   *searchGitHub
	dir  string
	logs *bytes.Buffer
}

func newReviewRequestEnv(t *testing.T, out string) *reviewRequestEnv {
	t.Helper()
	e := &reviewRequestEnv{gh: &searchGitHub{out: out}, dir: filepath.Join(t.TempDir(), "tasks"), logs: &bytes.Buffer{}}
	if err := os.Mkdir(e.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e.ReviewRequester = &serve.ReviewRequester{
		GitHub:   e.gh,
		TasksDir: e.dir,
		CacheDir: t.TempDir(),
		Logger:   slog.New(slog.NewTextHandler(e.logs, nil)),
		Assignee: func(context.Context) (string, error) { return "octocat", nil },
		Now:      requestNow,
	}
	return e
}

func (e *reviewRequestEnv) write(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join(e.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// dirs returns the names of the directories in the tasks directory.
func (e *reviewRequestEnv) dirs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func (e *reviewRequestEnv) checkLog(t *testing.T, want string, count int) {
	t.Helper()
	if got := strings.Count(e.logs.String(), want); got != count {
		t.Errorf("the log has %q %d times, wanted %d:\n%s", want, got, count, e.logs)
	}
}

const (
	requestedURL = "https://github.com/AquaProj/Aqua/pull/12"
	requestedID  = "review_aquaproj_aqua_12"
)

func TestReviewRequester_create(t *testing.T) {
	t.Parallel()
	e := newReviewRequestEnv(t, searchResponse(t, 1, prNode(requestedURL, "fix: a\tb # \"c\"", request{ago(time.Hour), "Me"})))
	e.Poll(t.Context())
	got, err := task.ReadTask(filepath.Join(e.dir, requestedID))
	if err != nil {
		t.Fatal(err)
	}
	want := &task.Task{
		Name:         requestedID,
		Description:  `Review AquaProj/Aqua#12: fix: a b # "c"`,
		Type:         "pr-review",
		Status:       "draft",
		Assignees:    []string{"octocat"},
		Repositories: []string{"https://github.com/AquaProj/Aqua"},
		PullRequests: []string{requestedURL}, Worktrees: []string{},
		Tags: []string{}, DerivedTasks: []string{}, Issues: []string{},
		Dir: requestedID,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
	for _, s := range []string{"is:pr is:open user-review-requested:@me -is:draft", "updated:>=2026-12-20T12:00:00Z"} {
		if !strings.Contains(e.gh.query, s) {
			t.Errorf("the query doesn't have %q: %s", s, e.gh.query)
		}
	}
	e.checkLog(t, "created the task of a review requested", 1)
	// The next round finds the task.
	e.Poll(t.Context())
	e.checkLog(t, "created the task of a review requested", 1)
}

func TestReviewRequester_requestedAt(t *testing.T) {
	t.Parallel()
	old := 73 * time.Hour
	tests := []struct {
		name     string
		requests []request
		created  bool
		warned   int
	}{
		{name: "72 hours ago", requests: []request{{ago(72 * time.Hour), "me"}}, created: true},
		{name: "older", requests: []request{{ago(72*time.Hour + time.Second), "me"}}},
		{name: "requested again", requests: []request{{ago(old), "me"}, {ago(time.Hour), "me"}}, created: true},
		{name: "another user recently", requests: []request{{ago(old), "me"}, {ago(time.Hour), "you"}}},
		{name: "a team recently", requests: []request{{ago(old), "me"}, {ago(time.Hour), ""}}},
		{name: "unknown", requests: []request{{ago(time.Hour), "you"}}, warned: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newReviewRequestEnv(t, searchResponse(t, 1, prNode(requestedURL, "title", tt.requests...)))
			e.Poll(t.Context())
			e.Poll(t.Context())
			want := []string{}
			if tt.created {
				want = append(want, requestedID)
			}
			if diff := cmp.Diff(want, e.dirs(t)); diff != "" {
				t.Error(diff)
			}
			e.checkLog(t, "level=WARN", tt.warned)
		})
	}
}

func TestReviewRequester_skip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		file    string
		content string
		created bool
	}{
		{name: "a finished review", file: "x/task.yaml", content: "type: pr-review\nstatus: done\npull_requests: [https://github.com/aquaproj/aqua/pull/12]\n"},
		{name: "another type", file: "x/task.yaml", content: "type: implementation\npull_requests: [https://github.com/aquaproj/aqua/pull/12/files]\n"},
		{name: "another pull request", file: "x/task.yaml", content: "type: pr-review\npull_requests: [https://github.com/aquaproj/aqua/pull/1]\n", created: true},
		{name: "a directory without task.yaml", file: requestedID + "/details.md", content: "a"},
		{name: "a broken task.yaml of the review", file: requestedID + "/task.yaml", content: "a: [\n"},
		{name: "a broken task.yaml of another task", file: "x/task.yaml", content: "a: [\n", created: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newReviewRequestEnv(t, searchResponse(t, 1, prNode(requestedURL, "title", request{ago(time.Hour), "me"})))
			e.write(t, tt.file, tt.content)
			e.Poll(t.Context())
			count := 0
			if tt.created {
				count = 1
			}
			e.checkLog(t, "created the task of a review requested", count)
			e.checkLog(t, "level=ERROR", 0)
			b, err := os.ReadFile(filepath.Join(e.dir, tt.file))
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.content, string(b)); diff != "" {
				t.Error(diff)
			}
		})
	}
}

// A directory left empty by a failure to create the task doesn't stop creating it.
func TestReviewRequester_emptyDirectory(t *testing.T) {
	t.Parallel()
	e := newReviewRequestEnv(t, searchResponse(t, 1, prNode(requestedURL, "title", request{ago(time.Hour), "me"})))
	if err := os.Mkdir(filepath.Join(e.dir, requestedID), 0o755); err != nil {
		t.Fatal(err)
	}
	e.Poll(t.Context())
	if _, err := task.ReadTask(filepath.Join(e.dir, requestedID)); err != nil {
		t.Error(err)
	}
}

// A failure to create a task doesn't stop the others, and is tried again in the next round.
func TestReviewRequester_createFailure(t *testing.T) {
	t.Parallel()
	e := newReviewRequestEnv(t, searchResponse(t, 2,
		prNode(requestedURL, "title", request{ago(time.Hour), "me"}),
		prNode("https://github.com/aquaproj/aqua/pull/13", "title", request{ago(time.Hour), "me"})))
	// A file with the name of the directory makes creating the task fail.
	e.write(t, requestedID, "")
	e.Poll(t.Context())
	e.checkLog(t, "level=ERROR", 1)
	if _, err := task.ReadTask(filepath.Join(e.dir, "review_aquaproj_aqua_13")); err != nil {
		t.Error(err)
	}
	if err := os.Remove(filepath.Join(e.dir, requestedID)); err != nil {
		t.Fatal(err)
	}
	e.Poll(t.Context())
	if _, err := task.ReadTask(filepath.Join(e.dir, requestedID)); err != nil {
		t.Error(err)
	}
}

func TestReviewRequester_assigneeFailure(t *testing.T) {
	t.Parallel()
	e := newReviewRequestEnv(t, searchResponse(t, 1, prNode(requestedURL, "title", request{ago(time.Hour), "me"})))
	e.Assignee = func(context.Context) (string, error) { return "", errors.New("no login") }
	e.Poll(t.Context())
	got, err := task.ReadTask(filepath.Join(e.dir, requestedID))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Assignees) != 0 {
		t.Errorf("assignees = %v, wanted none", got.Assignees)
	}
	e.checkLog(t, "assignees is left empty", 1)
}

func TestReviewRequester_response(t *testing.T) {
	t.Parallel()
	node, err := json.Marshal(prNode(requestedURL, "title", request{ago(time.Hour), "me"}))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		out     string
		err     error
		created bool
		log     string
	}{
		{name: "gh failed", err: errors.New("no network"), log: "no network"},
		{name: "not JSON", out: "<html>", log: "parse the response"},
		{name: "bad credentials", out: `{"message":"Bad credentials"}`, log: "Bad credentials"},
		{name: "no data", out: `{}`, log: "the response has no data"},
		{name: "no login", out: `{"data":{"viewer":null,"search":{"issueCount":1,"nodes":[` + string(node) + `]}},"errors":[{"message":"no viewer"}]}`, log: "no viewer"},
		{name: "no search", out: `{"data":{"viewer":{"login":"me"},"search":null},"errors":[{"message":"timeout"}]}`, log: "timeout"},
		{
			name: "a part failed", created: true, log: "forbidden by SAML",
			out: `{"data":{"viewer":{"login":"me"},"search":{"issueCount":2,"nodes":[null,` + string(node) + `]}},"errors":[{"message":"forbidden by SAML","path":["search","nodes",0]}]}`,
		},
		{name: "too many", created: true, log: "too many", out: searchResponse(t, 101, prNode(requestedURL, "title", request{ago(time.Hour), "me"}))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newReviewRequestEnv(t, tt.out)
			e.gh.err = tt.err
			e.Poll(t.Context())
			e.checkLog(t, tt.log, 1)
			want := []string{}
			if tt.created {
				want = append(want, requestedID)
			}
			if diff := cmp.Diff(want, e.dirs(t)); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestReviewRequester_noTasksDir(t *testing.T) {
	t.Parallel()
	e := newReviewRequestEnv(t, searchResponse(t, 1, prNode(requestedURL, "title", request{ago(time.Hour), "me"})))
	if err := os.Remove(e.dir); err != nil {
		t.Fatal(err)
	}
	e.Poll(t.Context())
	e.checkLog(t, "level=ERROR", 1)
	if _, err := os.Stat(e.dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the tasks directory was created: %v", err)
	}
}

// countGitHub counts the queries, and returns out for each.
type countGitHub struct {
	out     string
	queries atomic.Int32
}

func (g *countGitHub) Login(context.Context) (string, error) {
	return "me", nil
}

func (g *countGitHub) GraphQL(context.Context, string) ([]byte, error) {
	g.queries.Add(1)
	return []byte(g.out), nil
}

// serveRequests runs saki serve outside herdr, with the events of pull requests turned off,
// until done returns true or the time is up.
func serveRequests(t *testing.T, gh serve.GitHub, tasksDir string, interval, limit time.Duration, done func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- serve.Serve(ctx, slog.New(slog.DiscardHandler), &serve.Param{
			TasksDir:                  tasksDir,
			GitHub:                    gh,
			Assignee:                  func(context.Context) (string, error) { return "octocat", nil },
			CacheDir:                  t.TempDir(),
			ReviewRequestPollInterval: interval,
		})
	}()
	for deadline := time.Now().Add(limit); !done() && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

// saki serve looks for the requests right after it starts, without herdr and with the events
// of pull requests turned off.
func TestServe_reviewRequest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := time.Now().Add(-time.Hour).Format(time.RFC3339)
	gh := &countGitHub{out: searchResponse(t, 1, prNode(requestedURL, "title", request{at, "me"}))}
	created := func() bool {
		_, err := task.ReadTask(filepath.Join(dir, requestedID))
		return err == nil
	}
	serveRequests(t, gh, dir, time.Hour, 10*time.Second, created)
	if !created() {
		t.Error("the task of the review wasn't created")
	}
}

func TestServe_reviewRequestOff(t *testing.T) {
	t.Parallel()
	gh := &countGitHub{out: searchResponse(t, 0)}
	serveRequests(t, gh, t.TempDir(), 0, 300*time.Millisecond, func() bool { return false })
	if n := gh.queries.Load(); n != 0 {
		t.Errorf("GitHub was asked %d times, wanted none", n)
	}
}
