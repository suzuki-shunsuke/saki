package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	ctask "github.com/suzuki-shunsuke/saki/pkg/controller/task"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// DefaultReviewRequestPollInterval is how often saki serve looks for the pull requests whose
// review is requested from the user unless another interval is given.
const DefaultReviewRequestPollInterval = 5 * time.Minute

const (
	// reviewRequestAge is how old the request of a review can be for its task to be created.
	reviewRequestAge = 72 * time.Hour
	// reviewRequestLimit is how many pull requests a round looks at, the most GitHub returns
	// for a page.
	reviewRequestLimit = 100
)

// ReviewRequester looks for the open pull requests whose review is requested from the user on
// GitHub at an interval, and creates the task of the review of each without one, as a draft.
// It starts no session. Only one goroutine runs it.
type ReviewRequester struct {
	GitHub   GitHub
	TasksDir string
	// CacheDir is the directory of the lock file of the tasks directory (see WithCacheDir).
	CacheDir string
	Interval time.Duration
	Logger   *slog.Logger
	// Assignee returns the login to write to assignees of a task created.
	Assignee func(ctx context.Context) (string, error)
	// Now returns the current time. It defaults to time.Now.
	Now func() time.Time

	// warned are the pull requests warned about for having no request from the user, so that
	// each is logged once.
	warned map[prKey]bool
}

// Run looks for the requests until ctx is canceled: first at once, then at the interval from
// the end of the last round.
func (r *ReviewRequester) Run(ctx context.Context) {
	runAtInterval(ctx, r.Interval, r.poll)
}

func (r *ReviewRequester) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// poll is a round: it searches the pull requests, and creates the tasks of those requested
// recently without a task.
func (r *ReviewRequester) poll(ctx context.Context) {
	since := r.now().Add(-reviewRequestAge)
	out, err := r.GitHub.GraphQL(ctx, reviewRequestQuery(since))
	if err != nil {
		r.Logger.Error("search the pull requests whose review is requested", "error", err)
		return
	}
	found, err := parseReviewRequests(out)
	if err != nil {
		r.Logger.Error("search the pull requests whose review is requested", "error", err)
		return
	}
	for _, msg := range found.errs {
		r.Logger.Error("a part of the pull requests whose review is requested couldn't be fetched", "error", msg)
	}
	if found.count > reviewRequestLimit {
		r.Logger.Warn("only the pull requests updated last are looked at, as the review of too many is requested", "limit", reviewRequestLimit, "found", found.count)
	}
	prs := r.recent(found, since)
	if len(prs) == 0 {
		return
	}
	// The tasks are read after the search, so that a task created meanwhile is found.
	result, err := task.Read(r.TasksDir)
	if err != nil {
		r.Logger.Error("read the tasks to look for the reviews requested", "error", err)
		return
	}
	known := taskPRKeys(result.Tasks)
	for _, pr := range prs {
		if known[pr.key()] {
			continue
		}
		r.create(ctx, pr)
	}
}

// recent returns the pull requests whose review was last requested from the user at since or
// later. It warns once about a pull request with no request from the user.
func (r *ReviewRequester) recent(found *reviewRequests, since time.Time) []*requestedPR {
	var prs []*requestedPR
	for _, pr := range found.prs {
		if pr.requestedAt.IsZero() {
			if !r.warned[pr.key()] {
				if r.warned == nil {
					r.warned = map[prKey]bool{}
				}
				r.warned[pr.key()] = true
				r.Logger.Warn("don't create the task of a review, as when it was requested isn't known", "pull_request", pr.url())
			}
			continue
		}
		if !pr.requestedAt.Before(since) {
			prs = append(prs, pr)
		}
	}
	return prs
}

// create creates the task of the review of pr, unless its directory has something: a review
// whose task.yaml is missing or broken is left as it is. An empty directory is what a failure
// to create the task leaves.
func (r *ReviewRequester) create(ctx context.Context, pr *requestedPR) {
	id := pr.reviewID()
	entries, err := os.ReadDir(filepath.Join(r.TasksDir, id))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.Logger.Error("read the directory of a review", "error", err, "task", id, "pull_request", pr.url())
		return
	}
	if len(entries) > 0 {
		return
	}
	stderr := &bytes.Buffer{}
	ctrl := ctask.New(r.TasksDir, io.Discard, stderr)
	ctrl.SetCacheDir(r.CacheDir)
	err = ctrl.Create(ctx, &ctask.CreateInput{
		ID:           id,
		Description:  "Review " + pr.owner + "/" + pr.repo + "#" + pr.number + ": " + replaceControl(pr.title),
		Type:         task.TypePRReview,
		Status:       task.StatusDraft,
		Repositories: []string{"https://github.com/" + pr.owner + "/" + pr.repo},
		PullRequests: []string{pr.url()},
	}, r.Assignee)
	logWarnings(r.Logger, id, stderr)
	switch {
	case err == nil:
		r.Logger.Info("created the task of a review requested", "task", id, "pull_request", pr.url())
	case errors.Is(err, fs.ErrExist):
		// Another process, such as the session of the review, created it meanwhile.
	default:
		r.Logger.Error("create the task of a review requested", "error", err, "task", id, "pull_request", pr.url())
	}
}

// taskPRKeys returns the pull requests in pull_requests of the tasks, whatever their type and
// status are.
func taskPRKeys(tasks []*task.Task) map[prKey]bool {
	keys := map[prKey]bool{}
	for _, t := range tasks {
		for _, u := range t.PullRequests {
			if owner, repo, number, ok := task.ParsePullRequestURL(u); ok {
				keys[newPRKey(owner, repo, number)] = true
			}
		}
	}
	return keys
}

// replaceControl replaces the control characters of s, which task.yaml can't have, with
// spaces.
func replaceControl(s string) string {
	return strings.Map(func(r rune) rune {
		if task.CheckValue(string(r)) != nil {
			return ' '
		}
		return r
	}, s)
}

// requestedPR is a pull request whose review is requested from the user.
type requestedPR struct {
	owner  string
	repo   string
	number string
	title  string
	// requestedAt is when the review was last requested from the user, or zero if unknown.
	requestedAt time.Time
}

func (p *requestedPR) key() prKey {
	return newPRKey(p.owner, p.repo, p.number)
}

func (p *requestedPR) url() string {
	return "https://github.com/" + p.owner + "/" + p.repo + "/pull/" + p.number
}

// reviewID returns the task id pr-review gives the review of the pull request.
func (p *requestedPR) reviewID() string {
	k := p.key()
	return "review_" + k.owner + "_" + k.repo + "_" + k.number
}

// reviewRequestQuery returns the GraphQL query searching the open pull requests whose review
// is requested from the user, not from a team. Requesting a review updates the pull request,
// so those not updated at from or later are left out; when the review was requested is told by the
// events. The time is formatted here, because GraphQL returns nothing, without an error, for
// a relative date such as @today-3d.
func reviewRequestQuery(from time.Time) string {
	search := "is:pr is:open user-review-requested:@me -is:draft updated:>=" + from.UTC().Format(time.RFC3339) + " sort:updated-desc"
	return fmt.Sprintf(`query {
viewer { login }
search(type: ISSUE, first: %d, query: %q) { issueCount nodes { ... on PullRequest { url title
timelineItems(last: 100, itemTypes: [REVIEW_REQUESTED_EVENT]) { nodes { ... on ReviewRequestedEvent { createdAt requestedReviewer { ... on User { login } } } } } } } }
}`, reviewRequestLimit, search)
}

// reviewRequests is the result of the search.
type reviewRequests struct {
	prs []*requestedPR
	// count is the number of the pull requests found, including those not returned.
	count int
	// errs are the errors of a part of the response.
	errs []string
}

type requestedPRNode struct {
	URL           string `json:"url"`
	Title         string `json:"title"`
	TimelineItems struct {
		Nodes []*struct {
			CreatedAt time.Time `json:"createdAt"`
			// RequestedReviewer has no login for a team, and is nil for a deleted account.
			RequestedReviewer *struct {
				Login string `json:"login"`
			} `json:"requestedReviewer"`
		} `json:"nodes"`
	} `json:"timelineItems"`
}

// requestedAt returns when the review was last requested from login, or zero.
func (n *requestedPRNode) requestedAt(login string) time.Time {
	var at time.Time
	for _, e := range n.TimelineItems.Nodes {
		if e != nil && e.RequestedReviewer != nil && strings.EqualFold(e.RequestedReviewer.Login, login) && e.CreatedAt.After(at) {
			at = e.CreatedAt
		}
	}
	return at
}

// parseReviewRequests parses the output of the query reviewRequestQuery returns. An error is
// returned when the search as a whole failed: the output isn't JSON, or has no login of the
// user or no result of the search.
func parseReviewRequests(out []byte) (*reviewRequests, error) {
	var resp struct {
		Data struct {
			Viewer *struct {
				Login string `json:"login"`
			} `json:"viewer"`
			Search *struct {
				IssueCount int                `json:"issueCount"`
				Nodes      []*requestedPRNode `json:"nodes"`
			} `json:"search"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, fmt.Errorf("parse the response of the GraphQL query: %w", err)
	}
	found := &reviewRequests{}
	for _, e := range resp.Errors {
		found.errs = append(found.errs, e.Message)
	}
	viewer, search := resp.Data.Viewer, resp.Data.Search
	if viewer == nil || viewer.Login == "" || search == nil || search.Nodes == nil {
		return nil, searchError(found.errs, resp.Message)
	}
	found.count = search.IssueCount
	for _, n := range search.Nodes {
		if pr := newRequestedPR(n, viewer.Login); pr != nil {
			found.prs = append(found.prs, pr)
		}
	}
	return found, nil
}

// searchError returns the error of a search which failed as a whole, with the messages of the
// response.
func searchError(errs []string, message string) error {
	if message != "" {
		errs = append(errs, message)
	}
	if len(errs) == 0 {
		return errNoData
	}
	return fmt.Errorf("the GraphQL query failed: %s", strings.Join(errs, "; "))
}

// newRequestedPR returns the pull request of n, whose review is requested from login, or nil
// when n isn't one, such as one which couldn't be fetched.
func newRequestedPR(n *requestedPRNode, login string) *requestedPR {
	if n == nil {
		return nil
	}
	owner, repo, number, ok := task.ParsePullRequestURL(n.URL)
	if !ok {
		return nil
	}
	return &requestedPR{owner: owner, repo: repo, number: number, title: n.Title, requestedAt: n.requestedAt(login)}
}
