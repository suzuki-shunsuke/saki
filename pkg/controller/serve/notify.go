package serve

import (
	"context"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// launchKindNotify is the kind of a launch request that notifies the sessions of the tasks of
// a pull request of an event of the pull request, sent as "notify <URL>".
const launchKindNotify = "notify"

// notifyPrefix starts the text of a notification, followed by spaces and a URL.
const notifyPrefix = "notify"

// The results of a notification.
const (
	// notifyNotified means the sessions of all the tasks were notified.
	notifyNotified = "notified"
	// notifyPartiallyNotified means some sessions were notified but not all.
	notifyPartiallyNotified = "partially_notified"
	// notifyNotNotified means tasks were found but no session was notified.
	notifyNotNotified = "not_notified"
	// notifyNoTask means no task has the pull request in pull_requests.
	notifyNoTask = "no_task"
	// notifyInvalidURL means the text isn't "notify" followed by a URL notify accepts.
	notifyInvalidURL = "invalid_event_url"
)

// notifySection is the section of dev-flow and pr-review a notified session follows.
const notifySection = "When Notified of a Pull Request Event"

// The events of a pull request.
const (
	eventUpdated       = "updated"
	eventComment       = "comment"
	eventReview        = "review"
	eventReviewComment = "review comment"
	// eventMerged and eventClosed are told only by the poller, which sees the state of the
	// pull request: the URL of "notify <URL>" can't tell them.
	eventMerged = "merged"
	eventClosed = "closed"
)

// eventFragmentPattern matches the fragment of the URL of a comment, a review, or a comment of
// a review of a pull request, as GitHub links to them.
var eventFragmentPattern = regexp.MustCompile(`^(issuecomment-|pullrequestreview-|discussion_r)[0-9]+$`)

// eventOfFragment returns the event of the prefix of a fragment eventFragmentPattern matched.
func eventOfFragment(prefix string) string {
	switch prefix {
	case "issuecomment-":
		return eventComment
	case "pullrequestreview-":
		return eventReview
	default:
		return eventReviewComment
	}
}

// prEvent is an event of a pull request to notify the sessions of.
type prEvent struct {
	owner  string
	repo   string
	number string
	// kind is one of the events: updated, comment, review, and review comment.
	kind string
	// url is the URL in the prompt, built from its parts: the pull request's URL, followed by
	// the fragment of a comment or a review.
	url string
}

// label returns <owner>/<repo>#<number>.
func (e *prEvent) label() string {
	return e.owner + "/" + e.repo + "#" + e.number
}

// parseNotifyText returns the event of text, "notify" followed by spaces and a URL, with only
// spaces around it. The URL is one of a pull request, which means it was updated, or one of a
// comment, a review, or a comment of a review of it, told by its fragment. Its path and query
// are dropped. Any other fragment rejects it, rather than notifying a wrong event. The spaces
// are those of task.IsSpace, as in the browser's check.
func parseNotifyText(text string) (*prEvent, bool) {
	s := strings.TrimFunc(text, task.IsSpace)
	rest, ok := strings.CutPrefix(s, notifyPrefix)
	if !ok || rest == "" || !startsWithSpace(rest) {
		return nil, false
	}
	u := strings.TrimFunc(rest, task.IsSpace)
	owner, repo, number, ok := task.ParsePullRequestURL(u)
	if !ok {
		return nil, false
	}
	ev := &prEvent{
		owner:  owner,
		repo:   repo,
		number: number,
		kind:   eventUpdated,
		url:    "https://github.com/" + owner + "/" + repo + "/pull/" + number,
	}
	_, fragment, found := strings.Cut(u, "#")
	if !found {
		return ev, true
	}
	m := eventFragmentPattern.FindStringSubmatch(fragment)
	if m == nil {
		return nil, false
	}
	ev.kind = eventOfFragment(m[1])
	ev.url += "#" + fragment
	return ev, true
}

func startsWithSpace(s string) bool {
	for _, r := range s {
		return task.IsSpace(r)
	}
	return false
}

// findPRTasks returns the tasks with the pull request of ev in pull_requests, sorted by their
// directory names. The owner and the repository are compared ignoring ASCII case, as GitHub
// does, and what follows the number in pull_requests is ignored.
func findPRTasks(tasksDir string, ev *prEvent) ([]*task.Task, error) {
	result, err := task.Read(tasksDir)
	if err != nil {
		return nil, err //nolint:wrapcheck
	}
	var tasks []*task.Task
	for _, t := range result.Tasks {
		if slices.ContainsFunc(t.PullRequests, ev.matches) {
			tasks = append(tasks, t)
		}
	}
	slices.SortFunc(tasks, func(a, b *task.Task) int {
		return strings.Compare(a.Dir, b.Dir)
	})
	return tasks, nil
}

// matches reports whether u is the URL of the pull request of e.
func (e *prEvent) matches(u string) bool {
	owner, repo, number, ok := task.ParsePullRequestURL(u)
	return ok && number == e.number && equalFoldASCII(owner, e.owner) && equalFoldASCII(repo, e.repo)
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lowerASCII(a[i]) != lowerASCII(b[i]) {
			return false
		}
	}
	return true
}

// notification is what is sent to a pane: the tasks found running there.
type notification struct {
	paneID string
	tasks  []*task.Task
}

// The outcomes of notifying the session of a task.
const (
	outcomeNotified = iota
	outcomeNotRunning
	outcomeBlocked
	outcomeFailed
	outcomeLookupFailed
)

// taskOutcome is the outcome of notifying the session of a task, with the error of a failure.
type taskOutcome struct {
	kind int
	err  error
}

// line returns the line of the message about the task in the directory dir.
func (o *taskOutcome) line(dir string) string {
	switch o.kind {
	case outcomeNotified:
		return "Notified the session of " + dir
	case outcomeNotRunning:
		return "The session of " + dir + " isn't running"
	case outcomeBlocked:
		return "The session of " + dir + " is waiting for input, so it wasn't notified"
	case outcomeLookupFailed:
		return "Failed to look for the session of " + dir + ": " + o.err.Error()
	default:
		return "Failed to notify the session of " + dir + ": " + o.err.Error()
	}
}

// notify sends the prompt telling the event to the Claude Code session of each task with the
// pull request in pull_requests, once to each pane, and focuses the first pane notified. A
// session not running isn't resumed or started. The message has a line for each task.
func (l *Launcher) notify(ctx context.Context, logger *slog.Logger, tasksDir string, ev *prEvent) *focusResponse {
	if l.PaneID == "" {
		return &focusResponse{Result: launchOutsideHerdr, Message: outsideHerdrMessage}
	}
	tasks, err := findPRTasks(tasksDir, ev)
	if err != nil {
		logger.Error("read the tasks", "error", err)
		return &focusResponse{Result: launchError, Message: "Failed to read the tasks: " + err.Error()}
	}
	if len(tasks) == 0 {
		return &focusResponse{Result: notifyNoTask, Message: "No task has " + ev.label() + " in pull_requests"}
	}
	agents, err := l.Herdr.ListAgents(ctx)
	if err != nil {
		return herdrFailure(logger, err)
	}
	outcomes := make(map[string]*taskOutcome, len(tasks))
	notifications, err := l.groupByPane(ctx, logger, agents, tasks, ev, outcomes)
	if err != nil {
		return &focusResponse{Result: launchUnavailable, Message: herdrNotRunningMessage}
	}
	focusPane := ""
	for _, n := range notifications {
		o := l.sendNotification(ctx, logger, tasksDir, ev, n)
		for _, t := range n.tasks {
			outcomes[t.Dir] = o
		}
		if o.kind == outcomeNotified && focusPane == "" {
			focusPane = n.paneID
		}
	}
	return l.notifyResponse(ctx, tasks, outcomes, focusPane)
}

// groupByPane looks for the pane of the session of each task, and returns the panes found
// with their tasks, in the order of the tasks. The outcome of a task whose pane isn't found is
// put in outcomes. It returns an error only when herdr isn't running.
func (l *Launcher) groupByPane(ctx context.Context, logger *slog.Logger, agents []herdr.Agent, tasks []*task.Task, ev *prEvent, outcomes map[string]*taskOutcome) ([]*notification, error) {
	var notifications []*notification
	for _, t := range tasks {
		paneID, err := l.findTaskPane(ctx, agents, t, ev)
		if err != nil {
			if herdr.IsNotRunning(err) {
				return nil, err
			}
			logger.Error("look for the session of a task to notify", "error", err, "task", t.Dir)
			outcomes[t.Dir] = &taskOutcome{kind: outcomeLookupFailed, err: err}
			continue
		}
		if paneID == "" {
			outcomes[t.Dir] = &taskOutcome{kind: outcomeNotRunning}
			continue
		}
		if i := slices.IndexFunc(notifications, func(n *notification) bool { return n.paneID == paneID }); i >= 0 {
			notifications[i].tasks = append(notifications[i].tasks, t)
			continue
		}
		notifications = append(notifications, &notification{paneID: paneID, tasks: []*task.Task{t}})
	}
	return notifications, nil
}

// notifyResponse focuses the pane focusPane, if any, and returns the response with a line for
// each task, and one more when focusing failed.
func (l *Launcher) notifyResponse(ctx context.Context, tasks []*task.Task, outcomes map[string]*taskOutcome, focusPane string) *focusResponse {
	notified := 0
	lines := make([]string, 0, len(tasks)+1)
	for _, t := range tasks {
		o := outcomes[t.Dir]
		if o.kind == outcomeNotified {
			notified++
		}
		lines = append(lines, o.line(t.Dir))
	}
	if focusPane != "" {
		if err := l.Herdr.Focus(ctx, focusPane); err != nil {
			lines = append(lines, "Failed to focus the notified session: "+err.Error())
		}
	}
	res := &focusResponse{Result: notifyNotified, Message: strings.Join(lines, "\n")}
	switch {
	case notified == 0:
		res.Result = notifyNotNotified
	case notified < len(tasks):
		res.Result = notifyPartiallyNotified
	}
	return res
}

// sendNotification sends the prompt to the pane of n, and returns the outcome for its tasks.
func (l *Launcher) sendNotification(ctx context.Context, logger *slog.Logger, tasksDir string, ev *prEvent, n *notification) *taskOutcome {
	err := l.Herdr.Prompt(ctx, n.paneID, notifyPrompt(tasksDir, ev, n.tasks))
	switch {
	case err == nil:
		return &taskOutcome{kind: outcomeNotified}
	case herdr.HasCode(err, herdr.CodeAgentBlocked):
		return &taskOutcome{kind: outcomeBlocked}
	case herdr.HasCode(err, herdr.CodeAgentNotFound):
		return &taskOutcome{kind: outcomeNotRunning}
	}
	logger.Error("notify the session of a pull request's event", "error", err, "pane", n.paneID)
	return &taskOutcome{kind: outcomeFailed, err: err}
}

// notifyPrompt returns the prompt telling the event to the session of the tasks, each with the
// flow it follows: pr-review for a review of pr-review, and dev-flow otherwise.
func notifyPrompt(tasksDir string, ev *prEvent, tasks []*task.Task) string {
	return eventsPrompt(tasksDir, []*eventItem{{kind: ev.kind, url: ev.url}}, tasks)
}

// eventsPrompt returns the prompt telling the events, separated by "; ", to the session of
// the tasks. With one event, it's the prompt of "notify <URL>".
func eventsPrompt(tasksDir string, events []*eventItem, tasks []*task.Task) string {
	refs := make([]string, len(tasks))
	for i, t := range tasks {
		flow := "dev-flow"
		if t.Type == task.TypePRReview {
			flow = "pr-review"
		}
		refs[i] = filepath.ToSlash(filepath.Join(tasksDir, t.Dir)) + " (`saki skill show " + flow + "`)"
	}
	return "saki serve: pull request event: " + eventsKey(events) +
		`. For each of these tasks, follow "` + notifySection + `" in its flow: ` + strings.Join(refs, ", ")
}

// findTaskPane returns the pane where the session of the task t runs, or "": the pane of the
// session written last in claude_sessions that has one, the pane l resumed one of them in, or
// a Claude Code pane whose session herdr doesn't know in the task's tab. The tab of a review
// of pr-review is that of the review of the pull request of ev. agents are the agents herdr
// listed.
func (l *Launcher) findTaskPane(ctx context.Context, agents []herdr.Agent, t *task.Task, ev *prEvent) (string, error) {
	sessions := make([]string, 0, len(t.ClaudeSessions))
	for _, s := range t.ClaudeSessions {
		if s != nil && s.ID != "" {
			sessions = append(sessions, s.ID)
		}
	}
	if paneID := findPane(agents, sessions); paneID != "" {
		return paneID, nil
	}
	for _, session := range slices.Backward(sessions) {
		paneID, err := l.liveResumedPane(ctx, session)
		if err != nil {
			return "", err
		}
		if paneID != "" {
			return paneID, nil
		}
	}
	match := func(label string) bool { return label == sessionTabPrefix+t.Dir }
	if t.Type == task.TypePRReview {
		want := reviewTabPrefix + ev.label()
		match = func(label string) bool { return sameReviewTab(label, want) }
	}
	return findLabeledTabPane(ctx, l.Herdr, agents, isUnknownClaude, match)
}
