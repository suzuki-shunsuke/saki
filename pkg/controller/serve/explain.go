package serve

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"

	"github.com/suzuki-shunsuke/saki/pkg/claudesession"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// explainTabPrefix starts the label of the tab of a new session writing a PR Explanation,
// followed by <owner>/<repo>#<number> and the task id.
const explainTabPrefix = "explain "

// The results of a request to write a PR Explanation, besides those of resuming the task's
// session and starting a new one.
const (
	// explainRequested means the task's session was asked to write it.
	explainRequested = "requested"
	// explainUnknownPullRequest means the task doesn't have the pull request.
	explainUnknownPullRequest = "unknown_pull_request"
	// explainUnsupported means the task is a review of pr-review, whose flow writes it.
	explainUnsupported = "unsupported"
)

// explainRequest is the body of a request to write the PR Explanation of a pull request.
type explainRequest struct {
	Task        string `json:"task"`
	PullRequest string `json:"pull_request"`
}

// taskPullRequest is a pull request of a task shown in the panel.
type taskPullRequest struct {
	// Label is <owner>/<repo>#<number>.
	Label string `json:"label"`
	URL   string `json:"url"`
}

// explainablePullRequests returns the pull requests of the task t whose PR Explanation can be
// requested, in the order of pull_requests: those on GitHub, each once. A review of pr-review
// has none, because its flow writes the PR Explanation.
func explainablePullRequests(t *task.Task) []*prEvent {
	if t.Type == task.TypePRReview {
		return nil
	}
	var prs []*prEvent
	for _, u := range t.PullRequests {
		if findPullRequest(prs, u) != nil {
			continue
		}
		if owner, repo, number, ok := task.ParsePullRequestURL(u); ok {
			prs = append(prs, &prEvent{
				owner:  owner,
				repo:   repo,
				number: number,
				url:    "https://github.com/" + owner + "/" + repo + "/pull/" + number,
			})
		}
	}
	return prs
}

// findPullRequest returns the pull request of the URL u in prs, or nil.
func findPullRequest(prs []*prEvent, u string) *prEvent {
	for _, pr := range prs {
		if pr.matches(u) {
			return pr
		}
	}
	return nil
}

// panelPullRequests returns the pull requests the panel lets the human choose.
func panelPullRequests(t *task.Task) []*taskPullRequest {
	prs := explainablePullRequests(t)
	list := make([]*taskPullRequest, len(prs))
	for i, pr := range prs {
		list[i] = &taskPullRequest{Label: pr.label(), URL: pr.url}
	}
	return list
}

// explainPrompt asks a session to write the PR Explanation of pr with the skill embedded in
// saki. absTaskDir is an absolute path, because the session may have moved to a worktree. It
// doesn't tell that the pane is dedicated to the task: a new session would record itself as
// the task's session.
func explainPrompt(absTaskDir string, pr *prEvent) string {
	return "saki serve: write the PR Explanation of " + pr.url + " for the task in " + filepath.ToSlash(absTaskDir) +
		`. Run "saki skill show pr-explanation" and follow the instructions.`
}

// explainJob returns the job to start a new session writing the PR Explanation of pr. The
// label of its tab has the task id, so that another task with the same pull request gets its
// own tab.
func explainJob(t *task.Task, pr *prEvent, prompt string) *launchJob {
	return &launchJob{
		tabLabel:    explainTabPrefix + pr.label() + " " + t.Dir,
		tabPrefix:   explainTabPrefix,
		reuseTab:    true,
		agentPrefix: "explain",
		prompt:      prompt,
		started:     "Started Claude Code to write the PR Explanation of " + pr.label() + " in a new tab",
		repo:        pr.repo,
		existingMessage: "The tab to write the PR Explanation of " + pr.label() + " is already open: focused it. " +
			"If it isn't writing, ask it there, or close the tab and click the button again",
		blockedMessage: "Claude Code is waiting for input in the new tab, so it wasn't asked to write the PR Explanation. " +
			"Close the tab and click the button again",
	}
}

// explain asks for the PR Explanation of pr. It asks the task's session, which knows the
// pull request, resuming it when it isn't running. Only when the task has no session, or its
// session can't be resumed at all, a new session is started in its own tab. Any other failure
// doesn't start a new one, so that two sessions don't write the same document.
func (l *Launcher) explain(ctx context.Context, logger *slog.Logger, tasksDir string, t *task.Task, pr *prEvent) *focusResponse {
	if l.PaneID == "" {
		return &focusResponse{Result: launchOutsideHerdr, Message: outsideHerdrMessage}
	}
	// Marked before looking for the pane and until the prompt is sent, so that a session the
	// open button is starting isn't prompted halfway, and its pane isn't forgotten.
	if t.Session != "" {
		if !l.startResuming(t.Session) {
			return alreadyResuming(taskResumeTarget(t, t.Session))
		}
		defer l.endResuming(t.Session)
	} else {
		if !l.markStartingSession(t.Dir) {
			return alreadyStartingSession(t.Dir)
		}
		defer l.endStartingSession(t.Dir)
	}
	agents, err := l.Herdr.ListAgents(ctx)
	if err != nil {
		return herdrFailure(logger, err)
	}
	paneID, err := l.findTaskPane(ctx, agents, t, pr)
	if err != nil {
		return herdrFailure(logger, err)
	}
	prompt := explainPrompt(filepath.Join(l.absPath(tasksDir), t.Dir), pr)
	if paneID != "" {
		return l.requestExplanation(ctx, logger, t, pr, paneID, prompt)
	}
	if claudesession.IsValidID(t.Session) {
		if res := l.resumeAndExplain(ctx, logger, t, pr, prompt); res != nil {
			return res
		}
	}
	return l.launch(ctx, logger, explainJob(t, pr, prompt))
}

// resumeAndExplain resumes the session of the task t, which the caller marked as being
// resumed, and asks it for the PR Explanation. It returns nil when the session can't be
// resumed at all.
func (l *Launcher) resumeAndExplain(ctx context.Context, logger *slog.Logger, t *task.Task, pr *prEvent, prompt string) *focusResponse {
	target := taskResumeTarget(t, t.Session)
	target.blockedMessage = "Claude Code is waiting for input in the resumed session of " + t.Dir +
		", so it wasn't asked to write the PR Explanation. Answer it and click the button again"
	// Claude Code in the task's tab may run another session, such as that after /clear until it's
	// recorded. It isn't asked, because it may be working on something else.
	target.besideOther = true
	paneID, res := l.resumeInTab(ctx, logger, target)
	if cannotResume(res.Result) {
		return nil
	}
	if res.Result == focusFocused {
		// Claude Code which may run the session started in the tab after the pane was looked for.
		res.Message += ". It wasn't asked to write the PR Explanation: click the button again"
		return res
	}
	if res.Result != resumeResumed && res.Result != resumeResumedFallback {
		return res
	}
	asked := l.requestExplanation(ctx, logger, t, pr, paneID, prompt)
	if asked.Result == explainRequested {
		// Claude Code may show a dialog herdr doesn't recognize when it resumes a session, and
		// the prompt is lost there.
		asked.Message = res.Message + "\n" + asked.Message + "\nCheck in its pane that it started writing"
	}
	return asked
}

// requestExplanation sends the prompt to the session of the task t in the pane, and focuses
// the pane.
func (l *Launcher) requestExplanation(ctx context.Context, logger *slog.Logger, t *task.Task, pr *prEvent, paneID, prompt string) *focusResponse {
	res := &focusResponse{
		Result:  explainRequested,
		Message: "Asked the session of " + t.Dir + " to write the PR Explanation of " + pr.label(),
	}
	if err := l.Herdr.Prompt(ctx, paneID, prompt); err != nil {
		switch {
		case herdr.IsNotRunning(err):
			return &focusResponse{Result: launchUnavailable, Message: herdrNotRunningMessage}
		case herdr.HasCode(err, herdr.CodeAgentBlocked):
			res.Result = launchBlocked
			res.Message = "The session of " + t.Dir + " is waiting for input, so it wasn't asked to write the PR Explanation. " +
				"Answer it and click the button again"
		default:
			logger.Error("ask the session of a task for a PR Explanation", "error", err, "task", t.Dir, "pane", paneID)
			return &focusResponse{Result: launchError, Message: "Failed to ask the session of " + t.Dir + ": " + err.Error()}
		}
	}
	// A failure to focus doesn't change the result, so that the request isn't sent twice.
	if err := l.Herdr.Focus(ctx, paneID); err != nil {
		res.Message += "\nFailed to focus the session: " + err.Error()
	}
	return res
}

// serveExplain handles POST /explain: a request of the panel to write the PR Explanation of a
// pull request of a task.
func serveExplain(w http.ResponseWriter, r *http.Request, logger *slog.Logger, l *Launcher, tasksDir string) {
	if !isLocalJSONRequest(r) {
		http.Error(w, "forbidden request", http.StatusForbidden)
		return
	}
	req := &explainRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTaskRequestSize)).Decode(req); err != nil || req.Task == "" || req.PullRequest == "" {
		writeJSON(w, logger, http.StatusBadRequest, &focusResponse{Result: resultBadRequest, Message: msgInvalidRequest})
		return
	}
	writeJSON(w, logger, http.StatusOK, explainTask(r.Context(), logger, l, tasksDir, req))
}

// explainTask checks the task and the pull request of the request, and asks for the PR
// Explanation. The pull request must be one of the task's, and its URL is built from its
// parts, so that nothing else gets in the prompt.
func explainTask(ctx context.Context, logger *slog.Logger, l *Launcher, tasksDir string, req *explainRequest) *focusResponse {
	t := findTask(tasksDir, req.Task)
	if t == nil {
		return unknownTask(req.Task)
	}
	if t.Type == task.TypePRReview {
		return &focusResponse{Result: explainUnsupported, Message: t.Dir + " is a review of pr-review, which writes the PR Explanation itself"}
	}
	pr := findPullRequest(explainablePullRequests(t), req.PullRequest)
	if pr == nil {
		return &focusResponse{Result: explainUnknownPullRequest, Message: t.Dir + " doesn't have the pull request in pull_requests"}
	}
	// As with a launch, it goes on even if the browser goes away.
	res := l.explain(context.WithoutCancel(ctx), logger, tasksDir, t, pr)
	if res.Result != launchError {
		logger.Info("ask for a PR Explanation", "task", t.Dir, "pull_request", pr.label(), "result", res.Result, "message", res.Message)
	}
	return res
}
