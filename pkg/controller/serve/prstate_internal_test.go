package serve

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

const testPR = "https://github.com/aquaproj/aqua/pull/1"

func at(minutes int) time.Time {
	return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
}

func user(login string) *gitActor {
	if login == "" {
		return &gitActor{}
	}
	return &gitActor{User: &struct {
		Login string `json:"login"`
	}{Login: login}}
}

func commit(oid string, minutes int, author, committer string) *snapCommit {
	return &snapCommit{Oid: oid, CommittedDate: at(minutes), Author: user(author), Committer: user(committer)}
}

func comment(id int64, minutes int, typename, login string) *snapComment {
	return &snapComment{
		DatabaseID: id,
		URL:        testPR + "#issuecomment-" + itoa(id),
		CreatedAt:  at(minutes),
		Author:     &actor{Typename: typename, Login: login},
	}
}

func review(id int64, minutes int, state, body, login string, comments ...int64) *snapReview {
	submitted := at(minutes)
	r := &snapReview{
		DatabaseID:  id,
		URL:         testPR + "#pullrequestreview-" + itoa(id),
		State:       state,
		Body:        body,
		SubmittedAt: &submitted,
		Author:      &actor{Typename: "User", Login: login},
	}
	if state == reviewPending {
		r.SubmittedAt = nil
	}
	for _, c := range comments {
		r.Comments.Nodes = append(r.Comments.Nodes, &struct {
			DatabaseID int64  `json:"databaseId"`
			URL        string `json:"url"`
		}{DatabaseID: c, URL: testPR + "#discussion_r" + itoa(c)})
	}
	return r
}

func itoa(i int64) string {
	return strconv.FormatInt(i, 10)
}

func snapshot(head string, commits []*snapCommit, comments []*snapComment, reviews []*snapReview) *prSnapshot {
	s := &prSnapshot{URL: testPR, State: prOpen, HeadRefOid: head}
	for _, c := range commits {
		s.Commits.Nodes = append(s.Commits.Nodes, struct {
			Commit *snapCommit `json:"commit"`
		}{Commit: c})
	}
	s.Comments.Nodes = comments
	s.Reviews.Nodes = reviews
	return s
}

func eventStrings(events []*eventItem) []string {
	s := make([]string, len(events))
	for i, e := range events {
		s[i] = e.kind + " " + e.url
	}
	return s
}

func TestDetectEvents(t *testing.T) { //nolint:funlen
	t.Parallel()
	base := snapshot("c1",
		[]*snapCommit{commit("c1", 0, "me", "me")},
		[]*snapComment{comment(10, 0, "User", "alice")},
		[]*snapReview{review(100, 0, "COMMENTED", "looks good", "alice"), review(90, 0, reviewPending, "", "alice")},
	)
	tests := []struct {
		name  string
		base  *prSnapshot
		since time.Time
		now   *prSnapshot
		want  []string
	}{
		{
			name: "no change",
			base: base,
			now:  base,
		},
		{
			name: "a commit of someone else",
			base: base,
			now:  snapshot("c2", []*snapCommit{commit("c1", 0, "me", "me"), commit("c2", 5, "autofix-ci[bot]", "")}, base.Comments.Nodes, base.Reviews.Nodes),
			want: []string{"updated " + testPR},
		},
		{
			name: "a commit of the user",
			base: base,
			now:  snapshot("c2", []*snapCommit{commit("c1", 0, "me", "me"), commit("c2", 5, "me", "")}, base.Comments.Nodes, base.Reviews.Nodes),
		},
		{
			name: "a commit of a bot the user rebased",
			base: base,
			now:  snapshot("c3", []*snapCommit{commit("c2", 0, "me", "me"), commit("c3", 0, "", "me")}, base.Comments.Nodes, base.Reviews.Nodes),
		},
		{
			name: "a new commit listed before the old head",
			base: base,
			now:  snapshot("c2", []*snapCommit{commit("c2", -10, "alice", "alice"), commit("c1", 0, "me", "me")}, base.Comments.Nodes, base.Reviews.Nodes),
			want: []string{"updated " + testPR},
		},
		{
			name: "a force push back to a commit seen by someone else",
			base: snapshot("c2", []*snapCommit{commit("c1", 0, "alice", "alice"), commit("c2", 1, "me", "me")}, nil, nil),
			now:  snapshot("c1", []*snapCommit{commit("c1", 0, "alice", "alice")}, nil, nil),
			want: []string{"updated " + testPR},
		},
		{
			name: "a force push back to a commit seen of the user",
			base: snapshot("c2", []*snapCommit{commit("c1", 0, "me", "me"), commit("c2", 1, "alice", "alice")}, nil, nil),
			now:  snapshot("c1", []*snapCommit{commit("c1", 0, "me", "me")}, nil, nil),
		},
		{
			name: "comments: of someone, of the user, of a bot",
			base: base,
			now: snapshot("c1", nil, []*snapComment{
				comment(10, 0, "User", "alice"),
				comment(11, 5, "User", "bob"),
				comment(12, 6, "User", "ME"),
				comment(13, 7, "Bot", "github-actions"),
			}, base.Reviews.Nodes),
			want: []string{"comment " + testPR + "#issuecomment-11"},
		},
		{
			name: "reviews: with a body, an approval without a body, a reply, of the user",
			base: base,
			now: snapshot("c1", nil, base.Comments.Nodes, append(base.Reviews.Nodes[:1:1],
				review(101, 3, "COMMENTED", "", "alice", 1001, 1002),
				review(102, 2, reviewApproved, "", "bob"),
				review(103, 1, "COMMENTED", "fix this", "coderabbitai", 1003),
				review(104, 4, "COMMENTED", "", "me", 1004),
			)),
			want: []string{
				"review " + testPR + "#pullrequestreview-103",
				"review " + testPR + "#pullrequestreview-102",
				"review comment " + testPR + "#discussion_r1001",
				"review comment " + testPR + "#discussion_r1002",
			},
		},
		{
			name: "a pending review submitted later has a smaller id",
			base: base,
			now:  snapshot("c1", nil, base.Comments.Nodes, []*snapReview{review(100, 0, "COMMENTED", "looks good", "alice"), review(90, 8, "CHANGES_REQUESTED", "", "alice")}),
			want: []string{"review " + testPR + "#pullrequestreview-90"},
		},
		{
			name: "an old review back in the last 100 isn't new",
			base: snapshot("c1", nil, base.Comments.Nodes, []*snapReview{review(100, 5, "COMMENTED", "looks good", "alice")}),
			now:  snapshot("c1", nil, base.Comments.Nodes, []*snapReview{review(50, 1, "COMMENTED", "old", "bob"), review(100, 5, "COMMENTED", "looks good", "alice")}),
		},
		{
			name:  "no base: events after since",
			since: at(2),
			now: snapshot("c3",
				[]*snapCommit{commit("c1", 0, "me", "me"), commit("c2", 1, "alice", "alice"), commit("c3", 3, "autofix-ci[bot]", "")},
				[]*snapComment{comment(10, 1, "User", "alice"), comment(11, 3, "User", "alice")},
				[]*snapReview{review(100, 1, "COMMENTED", "x", "alice"), review(101, 4, "COMMENTED", "y", "alice")},
			),
			want: []string{
				"updated " + testPR,
				"comment " + testPR + "#issuecomment-11",
				"review " + testPR + "#pullrequestreview-101",
			},
		},
		{
			name:  "no base: only commits of the user after since",
			since: at(2),
			now:   snapshot("c2", []*snapCommit{commit("c1", 1, "alice", "alice"), commit("c2", 3, "me", "me")}, nil, nil),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			now := *tt.now
			if now.Commits.Nodes == nil && tt.base != nil {
				// The commits are those of the base.
				now.HeadRefOid = tt.base.HeadRefOid
				now.Commits = tt.base.Commits
			}
			var b *prState
			if tt.base != nil {
				b = newPRState(tt.base)
			}
			got := eventStrings(detectEvents(b, tt.since, &now, "me"))
			if diff := cmp.Diff(tt.want, got, cmpEmpty()); diff != "" {
				t.Errorf("(-want, +got)\n%s", diff)
			}
		})
	}
}

// cmpEmpty treats a nil slice and an empty one as equal.
func cmpEmpty() cmp.Option {
	return cmp.FilterValues(func(a, b []string) bool { return len(a) == 0 && len(b) == 0 }, cmp.Ignore())
}

func TestMergeEvents(t *testing.T) {
	t.Parallel()
	a := []*eventItem{
		{kind: eventUpdated, url: testPR},
		{kind: eventComment, url: testPR + "#issuecomment-2", at: at(2)},
	}
	b := []*eventItem{
		{kind: eventUpdated, url: testPR},
		{kind: eventReview, url: testPR + "#pullrequestreview-1", at: at(1)},
		{kind: eventComment, url: testPR + "#issuecomment-2", at: at(2)},
	}
	want := []string{
		"updated " + testPR,
		"review " + testPR + "#pullrequestreview-1",
		"comment " + testPR + "#issuecomment-2",
	}
	if diff := cmp.Diff(want, eventStrings(mergeEvents(a, b))); diff != "" {
		t.Errorf("(-want, +got)\n%s", diff)
	}
}

func TestPRQuery(t *testing.T) {
	t.Parallel()
	got := prQuery([]prKey{newPRKey("AquaProj", "aqua", "1"), newPRKey("suzuki-shunsuke", "saki", "34")})
	for _, want := range []string{
		`p0: repository(owner: "aquaproj", name: "aqua") { pullRequest(number: 1) {`,
		`p1: repository(owner: "suzuki-shunsuke", name: "saki") { pullRequest(number: 34) {`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the query should contain %q:\n%s", want, got)
		}
	}
}

func TestParsePRResponse(t *testing.T) { //nolint:funlen
	t.Parallel()
	keys := []prKey{newPRKey("a", "b", "1"), newPRKey("a", "b", "2"), newPRKey("a", "c", "3")}
	tests := []struct {
		name    string
		out     string
		want    []string
		wantErr string
	}{
		{
			name: "partial errors",
			out: `{"data":{"p0":{"pullRequest":{"url":"u1","state":"OPEN"}},"p1":{"pullRequest":null},"p2":null},
"errors":[{"message":"no pull request 2","path":["p1","pullRequest"]},{"message":"no repository","path":["p2"]}]}`,
			want: []string{"u1", "no pull request 2", "no repository"},
		},
		{
			name: "an error of a field of a pull request",
			out: `{"data":{"p0":{"pullRequest":{"url":"u1","state":"OPEN","reviews":null}},"p1":{"pullRequest":{"url":"u2","state":"OPEN"}},"p2":{"pullRequest":{"url":"u3","state":"OPEN"}}},
"errors":[{"message":"timeout of reviews","path":["p0","pullRequest","reviews"]}]}`,
			want: []string{"timeout of reviews", "u2", "u3"},
		},
		{
			name:    "bad credentials",
			out:     `{"message":"Bad credentials","documentation_url":"https://docs.github.com/rest"}`,
			wantErr: "Bad credentials",
		},
		{
			name:    "an error without a path",
			out:     `{"data":null,"errors":[{"message":"API rate limit exceeded"}]}`,
			wantErr: "API rate limit exceeded",
		},
		{
			name:    "no data",
			out:     `{}`,
			wantErr: "no data",
		},
		{
			name:    "not JSON",
			out:     `oops`,
			wantErr: "parse",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			results, err := parsePRResponse([]byte(tt.out), keys)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("the error should contain %q: %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, len(results))
			for i, r := range results {
				if r.err != nil {
					got[i] = r.err.Error()
				} else {
					got[i] = r.snap.URL
				}
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("(-want, +got)\n%s", diff)
			}
		})
	}
}

func TestDetectEvents_closed(t *testing.T) {
	t.Parallel()
	base := snapshot("c1", []*snapCommit{commit("c1", 0, "me", "me")}, nil, nil)
	closed := func(state string, minutes int, reviews ...*snapReview) *prSnapshot {
		s := snapshot("c1", nil, nil, reviews)
		s.Commits = base.Commits
		s.State = state
		closedAt := at(minutes)
		s.ClosedAt = &closedAt
		return s
	}
	tests := []struct {
		name  string
		base  *prSnapshot
		since time.Time
		now   *prSnapshot
		want  []string
	}{
		{
			name: "merged",
			base: base,
			now:  closed(prMerged, 5),
			want: []string{"merged " + testPR},
		},
		{
			name: "closed",
			base: base,
			now:  closed(prClosed, 5),
			want: []string{"closed " + testPR},
		},
		{
			name: "merged after a review",
			base: base,
			now:  closed(prMerged, 1, review(100, 5, "APPROVED", "", "alice")),
			want: []string{"review " + testPR + "#pullrequestreview-100", "merged " + testPR},
		},
		{
			name:  "merged after since with no base",
			since: at(2),
			now:   closed(prMerged, 3),
			want:  []string{"merged " + testPR},
		},
		{
			name:  "merged before since with no base",
			since: at(2),
			now:   closed(prMerged, 1),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var b *prState
			if tt.base != nil {
				b = newPRState(tt.base)
			}
			got := eventStrings(detectEvents(b, tt.since, tt.now, "me"))
			if diff := cmp.Diff(tt.want, got, cmpEmpty()); diff != "" {
				t.Errorf("(-want, +got)\n%s", diff)
			}
		})
	}
}

func TestMergeEvents_closed(t *testing.T) {
	t.Parallel()
	a := []*eventItem{
		{kind: eventUpdated, url: testPR},
		{kind: eventMerged, url: testPR},
	}
	b := []*eventItem{
		{kind: eventUpdated, url: testPR},
		{kind: eventComment, url: testPR + "#issuecomment-2", at: at(2)},
	}
	want := []string{
		"updated " + testPR,
		"comment " + testPR + "#issuecomment-2",
		"merged " + testPR,
	}
	if diff := cmp.Diff(want, eventStrings(mergeEvents(a, b))); diff != "" {
		t.Errorf("(-want, +got)\n%s", diff)
	}
}
