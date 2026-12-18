package serve

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// prKey identifies a pull request. The owner and the repository are in lower case, as
// GitHub ignores their case.
type prKey struct {
	owner  string
	repo   string
	number string
}

func newPRKey(owner, repo, number string) prKey {
	return prKey{owner: strings.ToLower(owner), repo: strings.ToLower(repo), number: number}
}

// String returns <owner>/<repo>#<number>.
func (k prKey) String() string {
	return k.owner + "/" + k.repo + "#" + k.number
}

// prSnapshot is the state of a pull request fetched from GitHub.
type prSnapshot struct {
	URL        string     `json:"url"`
	State      string     `json:"state"`
	ClosedAt   *time.Time `json:"closedAt"`
	HeadRefOid string     `json:"headRefOid"`
	Commits    struct {
		Nodes []struct {
			Commit *snapCommit `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
	Comments struct {
		Nodes []*snapComment `json:"nodes"`
	} `json:"comments"`
	Reviews struct {
		Nodes []*snapReview `json:"nodes"`
	} `json:"reviews"`
}

type snapCommit struct {
	Oid           string    `json:"oid"`
	CommittedDate time.Time `json:"committedDate"`
	Author        *gitActor `json:"author"`
	Committer     *gitActor `json:"committer"`
}

// gitActor is the author or the committer of a commit. User is nil when the email isn't
// that of a GitHub user, as for the committer of a commit GitHub creates.
type gitActor struct {
	User *struct {
		Login string `json:"login"`
	} `json:"user"`
}

func (a *gitActor) login() string {
	if a == nil || a.User == nil {
		return ""
	}
	return a.User.Login
}

// actor is the author of a comment or a review. It's nil for a deleted account.
type actor struct {
	Typename string `json:"__typename"`
	Login    string `json:"login"`
}

type snapComment struct {
	DatabaseID int64     `json:"databaseId"`
	URL        string    `json:"url"`
	CreatedAt  time.Time `json:"createdAt"`
	Author     *actor    `json:"author"`
}

type snapReview struct {
	DatabaseID  int64      `json:"databaseId"`
	URL         string     `json:"url"`
	State       string     `json:"state"`
	Body        string     `json:"body"`
	SubmittedAt *time.Time `json:"submittedAt"`
	Author      *actor     `json:"author"`
	Comments    struct {
		Nodes []*struct {
			DatabaseID int64  `json:"databaseId"`
			URL        string `json:"url"`
		} `json:"nodes"`
	} `json:"comments"`
}

// The states of a review and a pull request.
const (
	reviewPending          = "PENDING"
	reviewApproved         = "APPROVED"
	reviewChangesRequested = "CHANGES_REQUESTED"
	prOpen                 = "OPEN"
	prMerged               = "MERGED"
	prClosed               = "CLOSED"
)

// prFields are the fields of a pull request fetched. 100 is the most GitHub returns for a
// connection.
const prFields = `url state closedAt headRefOid
commits(last: 100) { nodes { commit { oid committedDate author { user { login } } committer { user { login } } } } }
comments(last: 100) { nodes { databaseId url createdAt author { __typename login } } }
reviews(last: 100) { nodes { databaseId url state body submittedAt author { __typename login } comments(first: 100) { nodes { databaseId url } } } }`

// prBatchSize is the number of pull requests fetched by a query. A pull request can take
// about 10,000 nodes of the 500,000 GitHub allows for a query (100 reviews with 100
// comments each).
const prBatchSize = 20

// prQuery returns the GraphQL query fetching the pull requests, the i-th as the alias pi.
func prQuery(keys []prKey) string {
	var b strings.Builder
	b.WriteString("query {\n")
	for i, k := range keys {
		// The owner, the repository, and the number come from task.ParsePullRequestURL, which
		// accepts only ASCII letters, digits, ".", "_", and "-" in them, so they can't change
		// the query.
		fmt.Fprintf(&b, "p%d: repository(owner: %q, name: %q) { pullRequest(number: %s) { %s } }\n", i, k.owner, k.repo, k.number, prFields)
	}
	b.WriteString("}")
	return b.String()
}

// prResult is the result of fetching a pull request: its snapshot or why it wasn't fetched.
type prResult struct {
	snap *prSnapshot
	err  error
}

var errNoData = errors.New("the response has no data")

// parsePRResponse returns the result of each pull request of keys from the output of the
// query prQuery returns. A pull request with an error is a failure, even with data. An error is returned when the response as a whole failed: it isn't
// JSON, it has no data (bad credentials, a rate limit, a timeout of GitHub), or it has an
// error that isn't about one of the pull requests.
func parsePRResponse(out []byte, keys []prKey) ([]*prResult, error) {
	var resp struct {
		Data map[string]*struct {
			PullRequest *prSnapshot `json:"pullRequest"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
			Path    []any  `json:"path"`
		} `json:"errors"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, fmt.Errorf("parse the response of the GraphQL query: %w", err)
	}
	errsByAlias := map[string]string{}
	for _, e := range resp.Errors {
		alias := errorAlias(e.Path)
		if alias == "" {
			return nil, fmt.Errorf("the GraphQL query failed: %s", e.Message)
		}
		if errsByAlias[alias] == "" {
			errsByAlias[alias] = e.Message
		}
	}
	if resp.Data == nil {
		if resp.Message != "" {
			return nil, fmt.Errorf("the GraphQL query failed: %s", resp.Message)
		}
		return nil, errNoData
	}
	results := make([]*prResult, len(keys))
	for i := range keys {
		alias := "p" + strconv.Itoa(i)
		var snap *prSnapshot
		if d := resp.Data[alias]; d != nil {
			snap = d.PullRequest
		}
		results[i] = newPRResult(snap, errsByAlias[alias])
	}
	return results, nil
}

// newPRResult returns the result of a pull request with the data snap and the first error
// under its alias. An error, such as of its reviews, leaves a field null, so a pull request
// with one isn't taken as fetched, rather than taking a base missing its reviews.
func newPRResult(snap *prSnapshot, errMsg string) *prResult {
	if snap != nil && errMsg == "" {
		return &prResult{snap: snap}
	}
	return &prResult{err: errors.New(cmp.Or(errMsg, "the pull request wasn't returned"))}
}

// errorAlias returns the alias of the pull request an error of GraphQL is about, the first
// element of its path, or "" when it has none.
func errorAlias(path []any) string {
	if len(path) == 0 {
		return ""
	}
	alias, _ := path[0].(string)
	return alias
}

// prState is what was seen of a pull request, the base to tell new events by.
type prState struct {
	head    string
	commits map[string]struct{}
	// maxComment is the largest id of the comments seen. A comment gets its id when it's
	// posted, so a new comment has a larger one.
	maxComment int64
	// reviews are the ids of the reviews seen, except pending ones. A review gets its id when
	// it's started as pending, not when it's submitted, so a new review may have a smaller id.
	reviews map[int64]struct{}
	// lastSubmitted is when the latest review seen was submitted. A review older than it, but
	// not in reviews, is an old one that came back into the last 100 reviews, such as when a
	// pending review is deleted.
	lastSubmitted time.Time
}

func newPRState(snap *prSnapshot) *prState {
	s := &prState{
		head:    snap.HeadRefOid,
		commits: map[string]struct{}{},
		reviews: map[int64]struct{}{},
	}
	for _, n := range snap.Commits.Nodes {
		if n.Commit != nil {
			s.commits[n.Commit.Oid] = struct{}{}
		}
	}
	for _, c := range snap.Comments.Nodes {
		if c != nil {
			s.maxComment = max(s.maxComment, c.DatabaseID)
		}
	}
	for _, r := range snap.Reviews.Nodes {
		if r != nil && r.State != reviewPending {
			s.reviews[r.DatabaseID] = struct{}{}
			if r.SubmittedAt != nil && r.SubmittedAt.After(s.lastSubmitted) {
				s.lastSubmitted = *r.SubmittedAt
			}
		}
	}
	return s
}

// eventItem is an event of a pull request to tell a session of.
type eventItem struct {
	kind string
	url  string
	// at orders the events other than updated.
	at time.Time
}

// detectEvents returns the events of the pull request snap since base, oldest first, after
// updated, and then merged or closed. With no base, the events are those after since. Events
// of login, and comments of a bot, aren't returned, but merged and closed are whoever merged
// or closed the pull request.
func detectEvents(base *prState, since time.Time, snap *prSnapshot, login string) []*eventItem {
	isSelf := func(s string) bool { return s != "" && strings.EqualFold(s, login) }
	var events []*eventItem
	if updated(base, since, snap, isSelf) {
		events = append(events, &eventItem{kind: eventUpdated, url: snap.URL})
	}
	others := slices.Concat(commentEvents(base, since, snap, isSelf), reviewEvents(base, since, snap, isSelf))
	slices.SortStableFunc(others, func(a, b *eventItem) int { return a.at.Compare(b.at) })
	events = append(events, others...)
	if e := closedEvent(base, since, snap); e != nil {
		events = append(events, e)
	}
	return events
}

// closedEvent returns merged or closed if the pull request snap was merged or closed since
// base (it was open then), or after since with no base.
func closedEvent(base *prState, since time.Time, snap *prSnapshot) *eventItem {
	var kind string
	switch snap.State {
	case prMerged:
		kind = eventMerged
	case prClosed:
		kind = eventClosed
	default:
		return nil
	}
	if base == nil && (snap.ClosedAt == nil || !snap.ClosedAt.After(since)) {
		return nil
	}
	return &eventItem{kind: kind, url: snap.URL}
}

// isClosedEvent reports whether e is merged or closed, which is told after the other events.
func isClosedEvent(e *eventItem) bool {
	return e.kind == eventMerged || e.kind == eventClosed
}

// commentEvents returns the comments posted since base, or after since with no base, except
// those of the user and of bots.
func commentEvents(base *prState, since time.Time, snap *prSnapshot, isSelf func(string) bool) []*eventItem {
	var events []*eventItem
	for _, c := range snap.Comments.Nodes {
		if c == nil || !newComment(base, since, c) {
			continue
		}
		if c.Author != nil && (isSelf(c.Author.Login) || c.Author.Typename == "Bot") {
			continue
		}
		events = append(events, &eventItem{kind: eventComment, url: c.URL, at: c.CreatedAt})
	}
	return events
}

func newComment(base *prState, since time.Time, c *snapComment) bool {
	if base != nil {
		return c.DatabaseID > base.maxComment
	}
	return c.CreatedAt.After(since)
}

// reviewEvents returns the reviews submitted since base, or after since with no base, except
// those of the user: a review with a body, an approval, or a request for changes as review,
// and the comments of any other review (such as a reply in a thread) as review comments.
func reviewEvents(base *prState, since time.Time, snap *prSnapshot, isSelf func(string) bool) []*eventItem {
	var events []*eventItem
	for _, r := range snap.Reviews.Nodes {
		if !newReview(base, since, r) || (r.Author != nil && isSelf(r.Author.Login)) {
			continue
		}
		if r.Body != "" || r.State == reviewApproved || r.State == reviewChangesRequested {
			events = append(events, &eventItem{kind: eventReview, url: r.URL, at: *r.SubmittedAt})
			continue
		}
		for _, c := range r.Comments.Nodes {
			if c != nil {
				events = append(events, &eventItem{kind: eventReviewComment, url: c.URL, at: *r.SubmittedAt})
			}
		}
	}
	return events
}

// newReview reports whether r is a review submitted since base, or after since with no base.
func newReview(base *prState, since time.Time, r *snapReview) bool {
	if r == nil || r.State == reviewPending || r.SubmittedAt == nil {
		return false
	}
	if base != nil {
		_, seen := base.reviews[r.DatabaseID]
		return !seen && !r.SubmittedAt.Before(base.lastSubmitted)
	}
	return r.SubmittedAt.After(since)
}

// updated reports whether commits were added to the pull request by someone else than the
// user: a commit not seen (with no base, committed after since) whose author and committer
// aren't the user. A commit the user rebased has the user as its committer. When the head
// changed with no new commit (a force push back to a commit seen), the head commit tells.
func updated(base *prState, since time.Time, snap *prSnapshot, isSelf func(string) bool) bool {
	if base != nil && base.head == snap.HeadRefOid {
		return false
	}
	mine := func(c *snapCommit) bool { return isSelf(c.Author.login()) || isSelf(c.Committer.login()) }
	commits := newCommits(base, since, snap)
	if len(commits) > 0 {
		return slices.ContainsFunc(commits, func(c *snapCommit) bool { return !mine(c) })
	}
	if base == nil {
		return false
	}
	for _, n := range snap.Commits.Nodes {
		if n.Commit != nil && n.Commit.Oid == snap.HeadRefOid {
			return !mine(n.Commit)
		}
	}
	return true
}

// newCommits returns the commits of snap not seen in base, or committed after since with no
// base.
func newCommits(base *prState, since time.Time, snap *prSnapshot) []*snapCommit {
	var commits []*snapCommit
	for _, n := range snap.Commits.Nodes {
		c := n.Commit
		if c == nil {
			continue
		}
		if base != nil {
			if _, ok := base.commits[c.Oid]; ok {
				continue
			}
		} else if !c.CommittedDate.After(since) {
			continue
		}
		commits = append(commits, c)
	}
	return commits
}

// mergeEvents returns the events of a and b without duplicates: one updated first, then the
// others oldest first, and then merged or closed.
func mergeEvents(a, b []*eventItem) []*eventItem {
	var head *eventItem
	var others, last []*eventItem
	seen := map[string]bool{}
	for _, e := range slices.Concat(a, b) {
		if e.kind == eventUpdated {
			if head == nil {
				head = e
			}
			continue
		}
		// merged and closed have the URL of the pull request, as updated does.
		key := e.kind + " " + e.url
		if seen[key] {
			continue
		}
		seen[key] = true
		if isClosedEvent(e) {
			last = append(last, e)
			continue
		}
		others = append(others, e)
	}
	slices.SortStableFunc(others, func(x, y *eventItem) int { return x.at.Compare(y.at) })
	others = append(others, last...)
	if head != nil {
		return append([]*eventItem{head}, others...)
	}
	return others
}

// eventsKey returns a string telling lists of events apart.
func eventsKey(events []*eventItem) string {
	parts := make([]string, len(events))
	for i, e := range events {
		parts[i] = e.kind + " " + e.url
	}
	return strings.Join(parts, "; ")
}

// sortKeys sorts the keys of pull requests.
func sortKeys(keys []prKey) {
	slices.SortFunc(keys, func(a, b prKey) int {
		return cmp.Or(cmp.Compare(a.owner, b.owner), cmp.Compare(a.repo, b.repo), cmp.Compare(len(a.number), len(b.number)), cmp.Compare(a.number, b.number))
	})
}
