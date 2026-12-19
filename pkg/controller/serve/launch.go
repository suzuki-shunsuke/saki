package serve

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// The results of a launch request.
const (
	launchStarted      = "started"
	launchOutsideHerdr = "outside_herdr"
	// newHasSession is the result of the new button of a task with a session.
	newHasSession     = "has_session"
	launchUnavailable = "unavailable"
	launchBlocked     = "blocked"
	launchError       = "error"
	launchEmpty       = "empty"
	launchTooLong     = "too_long"
	launchInvalidURL  = "invalid_url"
	launchBadRequest  = "bad_request"

	// launchFocusedExisting means a tab was already reviewing the pull request, and it was
	// focused instead of starting another review.
	launchFocusedExisting = "focused_existing"
)

// The kinds of a launch request: create a task with dev-flow, or review a pull request
// with pr-review. The browser decides the kind, so that what happens is what its button
// said even if its check of the text and the server's differed.
const (
	launchKindTask   = "task"
	launchKindReview = "review"
)

const (
	// maxLaunchTextLength is the longest task description in Unicode characters.
	maxLaunchTextLength = 10000
	// maxLaunchRequestSize holds the longest description of 4-byte characters escaped in
	// JSON, so that a long description is reported as too long rather than a bad request.
	maxLaunchRequestSize = 256 << 10
	// defaultLaunchTimeout is how long to wait for the shell and Claude Code to be ready.
	defaultLaunchTimeout = 60 * time.Second
	// defaultLaunchRetryInterval is how long to wait before trying again while the new
	// pane's shell isn't at its prompt yet.
	defaultLaunchRetryInterval = 500 * time.Millisecond
	// launchTabLabel is the label of the new tab.
	launchTabLabel = "new task"
	// dedicatedPane tells Claude Code that the new pane is the task's own, so that the flow,
	// which otherwise opens a pane for each task, doesn't open another one.
	dedicatedPane = "This pane is dedicated to this task. Don't open another pane."
	// launchPromptPrefix is put before the description, so that Claude Code creates a task
	// with the dev-flow flow embedded in saki. No skill needs to be installed.
	launchPromptPrefix = `Run "saki skill show dev-flow" and follow the instructions. ` + dedicatedPane + " Create a task:\n"
	// reviewPromptPrefix is put before the URL of a pull request, so that Claude Code
	// reviews it with the pr-review flow embedded in saki.
	reviewPromptPrefix = `Run "saki skill show pr-review" and follow the instructions. ` + dedicatedPane + " Review "
	// reviewTabPrefix starts the label of a review's tab, followed by <owner>/<repo>#<number>.
	reviewTabPrefix = "review "
	// sessionTabPrefix starts the label of the tab of a task's new session, followed by the
	// task's directory name.
	sessionTabPrefix = "task "
)

// outsideHerdrMessage is the message when saki serve can't create a tab outside herdr.
const outsideHerdrMessage = "saki serve isn't running in a herdr pane"

// Launcher starts Claude Code in a new herdr tab to create a task from a description, to
// review a pull request, to start a new session for a task, or to resume a task's session.
type Launcher struct {
	Herdr Herdr
	// PaneID is the herdr pane saki serve runs in (HERDR_PANE_ID). A tab not about a
	// repository is created in the workspace the pane belongs to at that time. Empty outside
	// herdr.
	PaneID string
	// Dir is the current directory of saki serve, where Claude Code runs.
	Dir string
	// Timeout and RetryInterval default to 60 seconds and 500 milliseconds.
	Timeout       time.Duration
	RetryInterval time.Duration
	// Now returns the current time, for the agent's name. It defaults to time.Now.
	Now func() time.Time

	// ConfigDir is Claude Code's configuration directory, where the records of the
	// sessions to resume are read from. Empty when it isn't known.
	ConfigDir string
	// IsDir reports whether the path is a directory, where a resumed session can start.
	// It defaults to checking the file system.
	IsDir func(path string) bool

	// mu makes looking for a review's tab and creating it one step, so that two requests
	// for the same pull request at once make one tab.
	mu sync.Mutex
	// workspaceMu makes looking for a repository's workspace and creating it one step, so
	// that two requests for the same repository at once make one workspace. It's taken inside
	// mu, never the other way round.
	workspaceMu sync.Mutex

	// resumeMu guards resuming and resumedPanes.
	resumeMu sync.Mutex
	// resuming holds the sessions being resumed, so that a second click while one is
	// starting doesn't start the session twice.
	resuming map[string]struct{}
	// resumedPanes maps a session to the pane of the tab created to resume it.
	resumedPanes map[string]string

	// startingMu guards startingSessions.
	startingMu sync.Mutex
	// startingSessions holds the directories of the tasks a new session is being started for,
	// so that a second new or open request for the task while one is starting, from another
	// browser tab for example, doesn't start two sessions.
	startingSessions map[string]struct{}
}

type launchRequest struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
}

// launchJob is what differs between creating a task, reviewing a pull request, and
// resuming a session.
type launchJob struct {
	tabLabel string
	// reuseTab is true when a tab already labeled tabLabel is focused instead of creating
	// another one.
	reuseTab    bool
	agentPrefix string
	prompt      string
	started     string
	// cwd is the directory Claude Code starts in. Empty means the Launcher's Dir.
	cwd string
	// args are the arguments of Claude Code.
	args []string
	// failurePrefix starts the message of a failure. Empty means "Failed to start Claude
	// Code: ".
	failurePrefix string
	// repo is the name of the repository the session is about, which names the workspace the
	// tab is created in. Empty means saki serve's workspace.
	repo string
}

// taskJob checks a task description and returns the job to create the task with dev-flow.
func taskJob(text string) (*launchJob, *focusResponse) {
	if strings.TrimSpace(text) == "" {
		return nil, &focusResponse{Result: launchEmpty, Message: "The task description is empty"}
	}
	if utf8.RuneCountInString(text) > maxLaunchTextLength {
		return nil, &focusResponse{Result: launchTooLong, Message: "The task description is too long"}
	}
	return &launchJob{
		tabLabel:    launchTabLabel,
		agentPrefix: "task",
		prompt:      launchPromptPrefix + text,
		started:     "Started Claude Code in a new tab",
	}, nil
}

// reviewJob checks a pull request URL and returns the job to review it with pr-review. The
// URL is built from its parts, so whatever followed the number isn't sent.
func reviewJob(text string) (*launchJob, *focusResponse) {
	owner, repo, number, ok := task.ParsePullRequestURL(text)
	if !ok {
		return nil, &focusResponse{Result: launchInvalidURL, Message: "The pull request URL is invalid"}
	}
	return &launchJob{
		tabLabel:    reviewTabPrefix + owner + "/" + repo + "#" + number,
		reuseTab:    true,
		agentPrefix: "review",
		prompt:      reviewPromptPrefix + "https://github.com/" + owner + "/" + repo + "/pull/" + number,
		started:     "Started Claude Code to review the PR in a new tab",
		repo:        repo,
	}, nil
}

// sessionJob returns the job to start a new Claude Code session for the task t of tasksDir,
// so that the task is worked on in its own session rather than in the session it was
// created in. The session sets session of task.yaml to its own ID, so that the task's open
// button focuses it afterwards. absTasksDir is the absolute path of tasksDir, given to the
// command adding the ID, so that it works after the session has moved to another directory.
// A review of pr-review is resumed with pr-review (see reviewSessionJob).
func sessionJob(tasksDir, absTasksDir string, t *task.Task) *launchJob {
	taskDir := filepath.ToSlash(filepath.Join(tasksDir, t.Dir))
	if t.Type == task.TypePRReview {
		return reviewSessionJob(taskDir, absTasksDir, t)
	}
	return &launchJob{
		tabLabel:    sessionTabPrefix + t.Dir,
		agentPrefix: "session",
		prompt: `Run "saki skill show dev-flow" and follow the instructions. ` + dedicatedPane +
			" Work on the task in " + taskDir + " in this new session." +
			appendSessionPrompt(absTasksDir, t.Dir),
		started: startedSessionMessage(t.Dir),
		repo:    taskRepo(t),
	}
}

// reviewSessionJob returns the job to resume the review t in taskDir with pr-review in a
// new session. With the URL of a pull request in pull_requests, the first one, its tab has
// the label of a tab started from the form to review the pull request, and a tab already
// reviewing it is focused instead, so that the form and the new button don't start two
// sessions for one review. The URL is built from its parts, as the form does.
func reviewSessionJob(taskDir, absTasksDir string, t *task.Task) *launchJob {
	label, reuse, prURL := sessionTab(t)
	job := &launchJob{
		tabLabel:    label,
		reuseTab:    reuse,
		agentPrefix: "session",
		started:     startedSessionMessage(t.Dir),
		repo:        taskRepo(t),
	}
	resume := " Resume the review in " + taskDir + " in this new session."
	if prURL != "" {
		resume = " Resume the review of " + prURL + " in " + taskDir + " in this new session."
	}
	job.prompt = `Run "saki skill show pr-review" and follow the instructions. ` + dedicatedPane + resume + appendSessionPrompt(absTasksDir, t.Dir)
	return job
}

// sessionTab returns the label of the tab of a session for the task t, and whether a tab
// already labeled so is focused instead of creating another one. A review of pr-review with
// the URL of a pull request in pull_requests, the first one, has the label of a tab started
// from the form to review the pull request, so that the form, the new button, and the open button
// don't start two sessions for one review; the URL, built from its parts, is returned too.
func sessionTab(t *task.Task) (string, bool, string) {
	if t.Type == task.TypePRReview {
		for _, u := range t.PullRequests {
			owner, repo, number, ok := task.ParsePullRequestURL(u)
			if !ok {
				continue
			}
			return reviewTabPrefix + owner + "/" + repo + "#" + number, true,
				"https://github.com/" + owner + "/" + repo + "/pull/" + number
		}
	}
	return sessionTabPrefix + t.Dir, false, ""
}

// taskRepo returns the name of the repository the task t is about, or "" when it has none.
func taskRepo(t *task.Task) string {
	_, repo, ok := t.Repo()
	if !ok {
		return ""
	}
	return repo
}

// appendSessionPrompt asks the new session to set session of the task to its own ID with
// 'saki task set-session', which writes task.yaml without breaking it.
func appendSessionPrompt(absTasksDir, id string) string {
	return " Set session of the task to this session's ID by running `saki task set-session --tasks-dir " +
		shellQuote(filepath.ToSlash(absTasksDir)) + " " + shellQuote(id) + "`."
}

// shellQuote returns s quoted for a shell when it has a character a shell treats specially.
func shellQuote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("_-./+@:,=", r)
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func startedSessionMessage(dir string) string {
	return "Started a new Claude Code session for " + dir + " in a new tab"
}

// newLaunchJob returns the job of the request's kind, or a response when its text is
// rejected. known is false for an unknown kind.
func newLaunchJob(req *launchRequest) (*launchJob, *focusResponse, bool) {
	switch req.Kind {
	case "", launchKindTask:
		job, res := taskJob(req.Text)
		return job, res, true
	case launchKindReview:
		job, res := reviewJob(req.Text)
		return job, res, true
	default:
		return nil, nil, false
	}
}

// launch creates a tab, starts Claude Code there, and submits the job's prompt. The tab is
// left open when it fails, so that what happened can be seen.
func (l *Launcher) launch(ctx context.Context, logger *slog.Logger, job *launchJob) *focusResponse {
	if l.PaneID == "" {
		return &focusResponse{Result: launchOutsideHerdr, Message: outsideHerdrMessage}
	}
	paneID, res := l.openTab(ctx, logger, job)
	if res != nil {
		return res
	}
	name := l.agentName(job.agentPrefix)
	if err := l.start(ctx, name, paneID, job.args); err != nil {
		return l.failure(logger, job, err)
	}
	if err := l.Herdr.Prompt(ctx, name, job.prompt); err != nil {
		return l.failure(logger, job, err)
	}
	return &focusResponse{Result: launchStarted, Message: job.started}
}

// openTab creates the job's tab and returns its pane. When the job reuses a tab and one is
// already labeled the same, it focuses that tab instead and returns the response.
func (l *Launcher) openTab(ctx context.Context, logger *slog.Logger, job *launchJob) (string, *focusResponse) {
	if job.reuseTab {
		// Held until the tab is created, so that a request for the same pull request
		// waiting here finds it. Starting Claude Code takes longer and is left outside.
		l.mu.Lock()
		defer l.mu.Unlock()
		tabs, err := l.Herdr.ListTabs(ctx)
		if err != nil {
			return "", tabFailure(logger, "Failed to list the herdr tabs: ", err)
		}
		if i := slices.IndexFunc(tabs, func(t herdr.Tab) bool { return sameReviewTab(t.Label, job.tabLabel) }); i >= 0 {
			if err := l.Herdr.FocusTab(ctx, tabs[i].TabID); err != nil {
				return "", tabFailure(logger, "Failed to focus the tab: ", err)
			}
			return "", &focusResponse{
				Result:  launchFocusedExisting,
				Message: "A tab is already reviewing " + strings.TrimPrefix(tabs[i].Label, reviewTabPrefix) + ": focused it",
			}
		}
	}
	paneID, err := l.createTab(ctx, job)
	if err != nil {
		return "", l.failure(logger, job, err)
	}
	return paneID, nil
}

// createTab creates the job's tab and returns its pane. A job about a repository gets its tab
// in the workspace named after the repository, which is created when there is none; the first
// tab herdr creates with the workspace becomes the job's tab, so that no tab with only a shell
// is left. Any other job gets its tab in the workspace of saki serve's pane.
func (l *Launcher) createTab(ctx context.Context, job *launchJob) (string, error) {
	cwd := job.cwd
	if cwd == "" {
		cwd = l.Dir
	}
	if job.repo == "" {
		workspaceID, err := l.Herdr.PaneWorkspace(ctx, l.PaneID)
		if err != nil {
			return "", err //nolint:wrapcheck
		}
		return l.Herdr.CreateTab(ctx, workspaceID, cwd, job.tabLabel) //nolint:wrapcheck
	}
	// Held from looking for the workspace until it's created, so that two requests for the
	// same repository at once make one workspace.
	l.workspaceMu.Lock()
	defer l.workspaceMu.Unlock()
	workspaces, err := l.Herdr.ListWorkspaces(ctx)
	if err != nil {
		return "", err //nolint:wrapcheck
	}
	if w, ok := herdr.FindWorkspace(workspaces, job.repo); ok {
		return l.Herdr.CreateTab(ctx, w.WorkspaceID, cwd, job.tabLabel) //nolint:wrapcheck
	}
	// The workspace's first pane starts in cwd, where Claude Code is started, so that a
	// resumed session starts in its own directory.
	tabID, paneID, err := l.Herdr.CreateWorkspace(ctx, cwd, job.repo)
	if err != nil {
		return "", err //nolint:wrapcheck
	}
	if err := l.Herdr.RenameTab(ctx, tabID, job.tabLabel); err != nil {
		return "", err //nolint:wrapcheck
	}
	return paneID, nil
}

// sameReviewTab reports whether label is the label of want's review: "review " and the
// number are the same, and the owner and the repository are the same ignoring ASCII case,
// as GitHub does. strings.EqualFold isn't used: its Unicode case folding would match the
// Kelvin sign with "k".
func sameReviewTab(label, want string) bool {
	if len(label) != len(want) || !strings.HasPrefix(label, reviewTabPrefix) {
		return false
	}
	i := strings.LastIndexByte(want, '#')
	if i < 0 || label[i:] != want[i:] {
		return false
	}
	for j := len(reviewTabPrefix); j < i; j++ {
		if lowerASCII(label[j]) != lowerASCII(want[j]) {
			return false
		}
	}
	return true
}

func lowerASCII(b byte) byte {
	if 'A' <= b && b <= 'Z' {
		return b + 'a' - 'A'
	}
	return b
}

// tabFailure is the response when listing or focusing the tabs failed. No tab is created
// then, because starting a duplicate review is worse than doing nothing.
func tabFailure(logger *slog.Logger, prefix string, err error) *focusResponse {
	if herdr.IsNotRunning(err) {
		return &focusResponse{Result: launchUnavailable, Message: herdrNotRunningMessage}
	}
	logger.Error("look for the review's herdr tab", "error", err)
	return &focusResponse{Result: launchError, Message: prefix + err.Error()}
}

// start starts Claude Code, trying again only while the new pane's shell isn't at its
// prompt yet. Any other error is final: Claude Code may already be starting, and trying
// again would type "claude" into it.
func (l *Launcher) start(ctx context.Context, name, paneID string, args []string) error {
	deadline := l.now().Add(l.timeout())
	for {
		// herdr's errors are returned as they are, because their message is shown to the
		// user and their code decides the result.
		err := l.Herdr.StartAgent(ctx, name, paneID, deadline.Sub(l.now()), args...)
		if !herdr.HasCode(err, herdr.CodePaneBusy) {
			return err //nolint:wrapcheck
		}
		if !l.now().Add(l.retryInterval()).Before(deadline) {
			// The last error from herdr tells why it timed out.
			return err //nolint:wrapcheck
		}
		select {
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck
		case <-time.After(l.retryInterval()):
		}
	}
}

func (l *Launcher) failure(logger *slog.Logger, job *launchJob, err error) *focusResponse {
	switch {
	case herdr.IsNotRunning(err):
		return &focusResponse{Result: launchUnavailable, Message: herdrNotRunningMessage}
	case herdr.HasCode(err, herdr.CodeAgentNotReady), herdr.HasCode(err, herdr.CodeAgentBlocked):
		return &focusResponse{Result: launchBlocked, Message: "Claude Code is waiting for input in the new tab"}
	}
	prefix := job.failurePrefix
	if prefix == "" {
		prefix = "Failed to start Claude Code: "
	}
	logger.Error("start Claude Code in a new herdr tab", "error", err, "tab", job.tabLabel)
	return &focusResponse{Result: launchError, Message: prefix + err.Error()}
}

// agentName returns a name herdr accepts ([a-z][a-z0-9_-]{0,31}), unique enough even for
// two launches in the same second. rand.Text is base32 (A-Z, 2-7), lowercased for herdr.
// "session-" makes the longest name, 28 characters.
func (l *Launcher) agentName(prefix string) string {
	return prefix + "-" + l.now().Format("20060102-150405") + "-" + strings.ToLower(rand.Text()[:4])
}

func (l *Launcher) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l *Launcher) timeout() time.Duration {
	if l.Timeout > 0 {
		return l.Timeout
	}
	return defaultLaunchTimeout
}

func (l *Launcher) retryInterval() time.Duration {
	if l.RetryInterval > 0 {
		return l.RetryInterval
	}
	return defaultLaunchRetryInterval
}

// serveLaunch handles POST /launch.
func serveLaunch(w http.ResponseWriter, r *http.Request, logger *slog.Logger, l *Launcher, tasksDir string) {
	if !isLocalJSONRequest(r) {
		http.Error(w, "forbidden request", http.StatusForbidden)
		return
	}
	req := &launchRequest{}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLaunchRequestSize)).Decode(req)
	if err == nil && req.Kind == launchKindNotify {
		writeJSON(w, logger, http.StatusOK, serveNotify(r.Context(), logger, l, tasksDir, req.Text))
		return
	}
	var job *launchJob
	var res *focusResponse
	known := false
	if err == nil {
		job, res, known = newLaunchJob(req)
	}
	if !known {
		writeJSON(w, logger, http.StatusBadRequest, &focusResponse{Result: launchBadRequest, Message: "invalid request"})
		return
	}
	if res == nil {
		// Starting goes on even if the browser goes away, because stopping halfway would
		// leave a tab without the prompt. The result is logged too, so that it isn't lost
		// when the browser has gone (an error is already logged by failure).
		res = l.launch(context.WithoutCancel(r.Context()), logger, job)
	}
	switch res.Result {
	case launchError:
	case launchFocusedExisting:
		logger.Info("focus the herdr tab already reviewing the pull request", "result", res.Result, "message", res.Message)
	default:
		logger.Info("start Claude Code in a new herdr tab", "result", res.Result, "message", res.Message)
	}
	writeJSON(w, logger, http.StatusOK, res)
}

// serveNotify notifies the sessions of the tasks of a pull request of the event of text,
// "notify <URL>". As with a launch, notifying goes on even if the browser goes away.
func serveNotify(ctx context.Context, logger *slog.Logger, l *Launcher, tasksDir, text string) *focusResponse {
	ev, ok := parseNotifyText(text)
	if !ok {
		return &focusResponse{Result: notifyInvalidURL, Message: "The URL to notify is invalid"}
	}
	res := l.notify(context.WithoutCancel(ctx), logger, tasksDir, ev)
	if res.Result != launchError {
		logger.Info("notify the sessions of the pull request's tasks", "pull_request", ev.label(), "event", ev.kind, "result", res.Result, "message", res.Message)
	}
	return res
}

// serveNew handles POST /new, which starts a new Claude Code session for a task in a new
// herdr tab. A task with a session in task.yaml is refused with has_session: its open button
// opens the session, and /clear in its pane starts over with a clean context. A task without
// one is opened as its open button does (see openWithoutSession), so that a Claude Code pane
// already in the task's tab, such as that of the session started by an earlier click that
// hasn't written its ID yet, is focused instead of starting a second session.
func serveNew(w http.ResponseWriter, r *http.Request, logger *slog.Logger, l *Launcher, tasksDir string) {
	dir, ok := readTaskRequest(w, r, logger)
	if !ok {
		return
	}
	var res *focusResponse
	if t := findTask(tasksDir, dir); t == nil {
		res = &focusResponse{Result: focusUnknownTask, Message: dir + " isn't found"}
	} else if t.Session != "" {
		res = &focusResponse{
			Result:  newHasSession,
			Message: dir + " already has a session: use open. To start over with a clean context, run /clear in its pane",
		}
	} else {
		res = l.openWithoutSession(r.Context(), logger, tasksDir, t)
	}
	writeJSON(w, logger, http.StatusOK, res)
}

// startSession starts a new Claude Code session for the task t in a new herdr tab, when its
// new or open button is clicked and it has no session yet. While a
// session is being started for a task other than a review of pr-review, another one isn't:
// the result is already_starting. A review of pr-review focuses the tab already reviewing
// the pull request instead (see reviewSessionJob).
func (l *Launcher) startSession(ctx context.Context, logger *slog.Logger, tasksDir string, t *task.Task) *focusResponse {
	if t.Type != task.TypePRReview {
		if !l.markStartingSession(t.Dir) {
			return alreadyStartingSession(t.Dir)
		}
		defer l.endStartingSession(t.Dir)
	}
	return l.launchSession(ctx, logger, tasksDir, t)
}

// openWithoutSession opens the task t, which has no session in task.yaml, when its
// new or open button is clicked. It focuses a Claude Code pane in the task's tab, "task <task
// id>", and otherwise starts a new session. The pane is focused whether or not herdr knows
// its session: with no session written, there is none to compare with. It is the session
// started by the new button or the open button that hasn't written its ID yet, or the session
// started from the new task form before it writes its ID. A review of pr-review is started by
// startSession, which focuses the tab already reviewing the pull request.
func (l *Launcher) openWithoutSession(ctx context.Context, logger *slog.Logger, tasksDir string, t *task.Task) *focusResponse {
	if t.Type == task.TypePRReview {
		return l.startSession(ctx, logger, tasksDir, t)
	}
	if l.PaneID == "" {
		return &focusResponse{Result: launchOutsideHerdr, Message: outsideHerdrMessage}
	}
	// Marked before looking for the pane, so that a request for the task while this one is
	// looking or starting doesn't start another session.
	if !l.markStartingSession(t.Dir) {
		return alreadyStartingSession(t.Dir)
	}
	defer l.endStartingSession(t.Dir)
	agents, err := l.Herdr.ListAgents(ctx)
	if err != nil {
		return herdrFailure(logger, err)
	}
	label := sessionTabPrefix + t.Dir
	paneID, err := findLabeledTabPane(ctx, l.Herdr, agents, isClaude, func(s string) bool { return s == label })
	if err != nil {
		return herdrFailure(logger, err)
	}
	if paneID == "" {
		return l.launchSession(ctx, logger, tasksDir, t)
	}
	if err := l.Herdr.Focus(ctx, paneID); err != nil {
		return herdrFailure(logger, err)
	}
	return &focusResponse{Result: focusFocused, Message: "Focused the pane in the tab " + label}
}

// absPath returns path as an absolute path, resolving a relative one from the directory
// saki serve runs in.
func (l *Launcher) absPath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(l.Dir, path)
}

// launchSession starts a new Claude Code session for the task t in a new herdr tab.
func (l *Launcher) launchSession(ctx context.Context, logger *slog.Logger, tasksDir string, t *task.Task) *focusResponse {
	// As with serveLaunch, starting goes on even if the browser goes away.
	res := l.launch(context.WithoutCancel(ctx), logger, sessionJob(tasksDir, l.absPath(tasksDir), t))
	if res.Result != launchError {
		logger.Info("start a new Claude Code session for the task in a new herdr tab", "task", t.Dir, "result", res.Result, "message", res.Message)
	}
	return res
}

func alreadyStartingSession(dir string) *focusResponse {
	return &focusResponse{Result: resumeAlreadyStarting, Message: "A new session of " + dir + " is already starting"}
}

// markStartingSession marks a new session being started for the task in the directory dir,
// and returns false if one already is.
func (l *Launcher) markStartingSession(dir string) bool {
	l.startingMu.Lock()
	defer l.startingMu.Unlock()
	if _, ok := l.startingSessions[dir]; ok {
		return false
	}
	if l.startingSessions == nil {
		l.startingSessions = map[string]struct{}{}
	}
	l.startingSessions[dir] = struct{}{}
	return true
}

func (l *Launcher) endStartingSession(dir string) {
	l.startingMu.Lock()
	defer l.startingMu.Unlock()
	delete(l.startingSessions, dir)
}
