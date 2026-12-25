package serve

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// DefaultPRPollInterval is how often saki serve looks for the events of the pull requests of
// the tasks unless another interval is given.
const DefaultPRPollInterval = 5 * time.Minute

// The statuses of a task that has ended. The pull requests of such a task aren't watched.
const (
	statusDone   = "done"
	statusCancel = "cancel"
)

// GitHub fetches from GitHub.
type GitHub interface {
	// Login returns the login of the user GitHub is accessed as.
	Login(ctx context.Context) (string, error)
	// GraphQL runs a GraphQL query and returns the response, also when it has errors.
	GraphQL(ctx context.Context, query string) ([]byte, error)
}

// taskPR is a pull request of a task.
type taskPR struct {
	dir string
	pr  prKey
}

// Poller looks for the events of the pull requests of the tasks on GitHub at an interval, and
// tells the running sessions of the tasks of them, as "notify <URL>" does. Only one goroutine
// runs it.
type Poller struct {
	Launcher *Launcher
	GitHub   GitHub
	TasksDir string
	Interval time.Duration
	Logger   *slog.Logger
	// Now returns the current time. It defaults to time.Now.
	Now func() time.Time

	// login is the user's login, once it's fetched.
	login string
	// started tells whether a round has read the tasks, and prevStart when the last one began.
	started   bool
	prevStart time.Time
	// lastTasks are the tasks as last read, by directory, standing in for a task whose
	// task.yaml can't be read.
	lastTasks map[string]*task.Task
	// failures are the errors of the task.yaml that couldn't be read in the last round, so that
	// each is logged once.
	failures map[string]string
	// baselines are what was seen of the pull requests watched.
	baselines map[prKey]*prState
	// since is, for a pull request watched without a baseline yet, the time after which its
	// events are new: the start of the round before the one it was first watched in. It's
	// zero for a pull request watched since the first round, whose state is only taken.
	since map[prKey]time.Time
	// closed are the pull requests found merged or closed, which aren't fetched again.
	closed map[prKey]bool
	// pending are the events to send again in the next round, as the session was waiting at a
	// dialog, or herdr failed before the prompt was sent.
	pending map[taskPR][]*eventItem
	// lastErr is the last error of fetching each pull request, so that it's logged once.
	lastErr map[prKey]string
	// names are the owner and the repository of each pull request as written in pull_requests.
	names map[prKey]*prEvent
}

// Run polls until ctx is canceled: first at once, then at the interval from the end of the
// last round.
func (p *Poller) Run(ctx context.Context) {
	runAtInterval(ctx, p.Interval, p.poll)
}

// runAtInterval runs round until ctx is canceled: first at once, then at the interval from
// the end of the last one.
func runAtInterval(ctx context.Context, interval time.Duration, round func(ctx context.Context)) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		round(ctx)
		timer.Reset(interval)
	}
}

func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Poller) init() {
	if p.lastTasks != nil {
		return
	}
	p.lastTasks = map[string]*task.Task{}
	p.baselines = map[prKey]*prState{}
	p.since = map[prKey]time.Time{}
	p.closed = map[prKey]bool{}
	p.pending = map[taskPR][]*eventItem{}
	p.lastErr = map[prKey]string{}
	p.names = map[prKey]*prEvent{}
}

// poll is a round: it reads the tasks, fetches the pull requests watched, and sends the new
// events and the pending ones to the sessions of the tasks.
func (p *Poller) poll(ctx context.Context) {
	p.init()
	start := p.now()
	result, err := task.Read(p.TasksDir)
	if err != nil {
		p.Logger.Error("read the tasks to look for the events of their pull requests", "error", err)
		return
	}
	first := !p.started
	prevStart := p.prevStart
	p.started = true
	p.prevStart = start

	watched := p.updateTasks(result)
	p.forget(watched)
	for k := range watched {
		if _, ok := p.baselines[k]; ok || p.closed[k] {
			continue
		}
		if _, ok := p.since[k]; !ok {
			if first {
				p.since[k] = time.Time{}
			} else {
				p.since[k] = prevStart
			}
		}
	}

	toSend := maps.Clone(p.pending)
	if toSend == nil {
		toSend = map[taskPR][]*eventItem{}
	}
	clear(p.pending)
	for k, events := range p.fetchEvents(ctx, watched) {
		for _, t := range watched[k] {
			tp := taskPR{dir: t.Dir, pr: k}
			toSend[tp] = mergeEvents(toSend[tp], events)
		}
	}
	p.send(ctx, toSend)
}

// updateTasks updates lastTasks with the tasks read, keeping the tasks whose task.yaml
// couldn't be read as last read, and returns the tasks watching each pull request: those not
// done or cancelled with it in pull_requests, in the order of their directories.
func (p *Poller) updateTasks(result *task.Result) map[prKey][]*task.Task {
	tasks := make(map[string]*task.Task, len(result.Tasks))
	for _, t := range result.Tasks {
		tasks[t.Dir] = t
	}
	failures := make(map[string]string, len(result.Failures))
	for _, f := range result.Failures {
		failures[f.Dir] = f.Err.Error()
		t, ok := p.lastTasks[f.Dir]
		if ok {
			tasks[f.Dir] = t
		}
		if p.failures[f.Dir] == f.Err.Error() {
			continue
		}
		if ok {
			p.Logger.Warn("watch the pull requests of a task as last read, as its task.yaml can't be read", "task", f.Dir, "error", f.Err)
		} else {
			p.Logger.Warn("don't watch the pull requests of a task, as its task.yaml has never been read", "task", f.Dir, "error", f.Err)
		}
	}
	p.failures = failures
	p.lastTasks = tasks
	watched := map[prKey][]*task.Task{}
	for _, dir := range slices.Sorted(maps.Keys(tasks)) {
		t := tasks[dir]
		if t.Status == statusDone || t.Status == statusCancel {
			continue
		}
		for _, u := range t.PullRequests {
			p.watch(watched, t, u)
		}
	}
	return watched
}

// watch adds the task t to the tasks watching the pull request of the URL u.
func (p *Poller) watch(watched map[prKey][]*task.Task, t *task.Task, u string) {
	owner, repo, number, ok := task.ParsePullRequestURL(u)
	if !ok {
		return
	}
	k := newPRKey(owner, repo, number)
	if slices.Contains(watched[k], t) {
		return
	}
	watched[k] = append(watched[k], t)
	if _, ok := p.names[k]; !ok {
		p.names[k] = &prEvent{owner: owner, repo: repo, number: number}
	}
}

// forget drops what is kept of the pull requests no longer watched, and the pending events of
// a task no longer watching the pull request.
func (p *Poller) forget(watched map[prKey][]*task.Task) {
	unwatched := func(k prKey) bool {
		_, ok := watched[k]
		return !ok
	}
	maps.DeleteFunc(p.baselines, func(k prKey, _ *prState) bool { return unwatched(k) })
	maps.DeleteFunc(p.since, func(k prKey, _ time.Time) bool { return unwatched(k) })
	maps.DeleteFunc(p.lastErr, func(k prKey, _ string) bool { return unwatched(k) })
	maps.DeleteFunc(p.names, func(k prKey, _ *prEvent) bool { return unwatched(k) })
	maps.DeleteFunc(p.pending, func(tp taskPR, _ []*eventItem) bool {
		return !slices.ContainsFunc(watched[tp.pr], func(t *task.Task) bool { return t.Dir == tp.dir })
	})
}

// fetchEvents fetches the pull requests watched and not closed, and returns the new events
// of each. It takes the baseline of a pull request fetched for the first time, and moves the
// baseline of the others to their state now.
func (p *Poller) fetchEvents(ctx context.Context, watched map[prKey][]*task.Task) map[prKey][]*eventItem {
	keys := make([]prKey, 0, len(watched))
	for k := range watched {
		if !p.closed[k] {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 || !p.ensureLogin(ctx) {
		return nil
	}
	sortKeys(keys)
	events := map[prKey][]*eventItem{}
	for chunk := range slices.Chunk(keys, prBatchSize) {
		results, err := p.fetch(ctx, chunk)
		if err != nil {
			p.Logger.Error("fetch the pull requests to look for their events", "error", err, "pull_requests", joinKeys(chunk))
			continue
		}
		for i, k := range chunk {
			if ev := p.handleResult(k, results[i]); len(ev) > 0 {
				events[k] = ev
			}
		}
	}
	return events
}

// ensureLogin gets the user's login unless it has it, and reports whether it has it.
func (p *Poller) ensureLogin(ctx context.Context) bool {
	if p.login != "" {
		return true
	}
	login, err := p.GitHub.Login(ctx)
	if err != nil {
		p.Logger.Error("get the login of the GitHub user to look for the events of the pull requests", "error", err)
		return false
	}
	p.login = login
	return true
}

// handleResult returns the new events of the pull request k fetched, logging an error of
// fetching it once.
func (p *Poller) handleResult(k prKey, r *prResult) []*eventItem {
	if r.err != nil {
		if p.lastErr[k] != r.err.Error() {
			p.Logger.Error("fetch a pull request to look for its events", "error", r.err, "pull_request", k.String())
			p.lastErr[k] = r.err.Error()
		}
		return nil
	}
	delete(p.lastErr, k)
	events := p.detect(k, r.snap)
	if len(events) > 0 {
		p.Logger.Info("found events of a pull request", "pull_request", k.String(), "events", eventsKey(events))
	}
	return events
}

func (p *Poller) fetch(ctx context.Context, keys []prKey) ([]*prResult, error) {
	out, err := p.GitHub.GraphQL(ctx, prQuery(keys))
	if err != nil {
		return nil, err //nolint:wrapcheck
	}
	return parsePRResponse(out, keys)
}

// detect returns the events of the pull request since its baseline, and updates the
// baseline. A pull request merged or closed isn't fetched again.
func (p *Poller) detect(k prKey, snap *prSnapshot) []*eventItem {
	var events []*eventItem
	if base, ok := p.baselines[k]; ok {
		events = detectEvents(base, time.Time{}, snap, p.login)
	} else if since := p.since[k]; !since.IsZero() {
		events = detectEvents(nil, since, snap, p.login)
	}
	delete(p.since, k)
	if snap.State != prOpen {
		p.closed[k] = true
		delete(p.baselines, k)
		return events
	}
	p.baselines[k] = newPRState(snap)
	return events
}

// sendGroup is a prompt to send: the events of a pull request to the tasks in a pane.
type sendGroup struct {
	pane   string
	pr     prKey
	events []*eventItem
	tasks  []*task.Task
}

func (g *sendGroup) dirs() string {
	dirs := make([]string, len(g.tasks))
	for i, t := range g.tasks {
		dirs[i] = t.Dir
	}
	return strings.Join(dirs, ",")
}

// send sends the events to the sessions of the tasks: to each pane, one prompt for each pull
// request and list of events. The events of a session waiting at a dialog, and those whose
// prompt wasn't sent yet when herdr failed, are kept in pending for the next round; the others
// are dropped.
func (p *Poller) send(ctx context.Context, toSend map[taskPR][]*eventItem) {
	if len(toSend) == 0 {
		return
	}
	agents, err := p.Launcher.Herdr.ListAgents(ctx)
	if err != nil {
		p.Logger.Error("keep the events of pull requests for the next round, as the agents of herdr can't be listed", "error", err)
		maps.Copy(p.pending, toSend)
		return
	}
	for _, g := range p.groupByPane(ctx, agents, toSend) {
		p.sendGroup(ctx, g)
	}
}

// groupByPane looks for the pane of the session of each task with events, and groups the
// tasks in a pane with the same events of a pull request. The events of a task whose session
// isn't running are dropped, and those of a task whose session can't be looked for, as herdr
// failed, are kept in pending.
func (p *Poller) groupByPane(ctx context.Context, agents []herdr.Agent, toSend map[taskPR][]*eventItem) []*sendGroup {
	tps := slices.SortedFunc(maps.Keys(toSend), func(a, b taskPR) int {
		return cmp.Or(strings.Compare(a.pr.String(), b.pr.String()), strings.Compare(a.dir, b.dir))
	})
	var groups []*sendGroup
	for _, tp := range tps {
		events := toSend[tp]
		t := p.lastTasks[tp.dir]
		name := p.names[tp.pr]
		if len(events) == 0 || t == nil || name == nil {
			continue
		}
		paneID, err := p.Launcher.findTaskPane(ctx, agents, t, name)
		if err != nil {
			p.Logger.Error("keep the events of a pull request for the next round, as the session of the task can't be looked for", "error", err, "task", tp.dir, "pull_request", tp.pr.String(), "events", eventsKey(events))
			p.pending[tp] = events
			continue
		}
		if paneID == "" {
			p.Logger.Info("drop the events of a pull request, as the session of the task isn't running", "task", tp.dir, "pull_request", tp.pr.String(), "events", eventsKey(events))
			continue
		}
		key := eventsKey(events)
		i := slices.IndexFunc(groups, func(g *sendGroup) bool { return g.pane == paneID && g.pr == tp.pr && eventsKey(g.events) == key })
		if i >= 0 {
			groups[i].tasks = append(groups[i].tasks, t)
			continue
		}
		groups = append(groups, &sendGroup{pane: paneID, pr: tp.pr, events: events, tasks: []*task.Task{t}})
	}
	return groups
}

// sendGroup sends the prompt of g, and keeps its events in pending when the session is
// waiting at a dialog.
func (p *Poller) sendGroup(ctx context.Context, g *sendGroup) {
	err := p.Launcher.Herdr.Prompt(ctx, g.pane, eventsPrompt(p.TasksDir, g.events, g.tasks))
	attrs := []any{"pane", g.pane, "tasks", g.dirs(), "pull_request", g.pr.String(), "events", eventsKey(g.events)}
	switch {
	case err == nil:
		p.Logger.Info("told the session of the events of a pull request", attrs...)
	case herdr.HasCode(err, herdr.CodeAgentBlocked):
		p.Logger.Info("keep the events of a pull request for the next round, as the session is waiting for input", attrs...)
		for _, t := range g.tasks {
			p.pending[taskPR{dir: t.Dir, pr: g.pr}] = g.events
		}
	case herdr.HasCode(err, herdr.CodeAgentNotFound):
		p.Logger.Info("drop the events of a pull request, as the session of the task isn't running", attrs...)
	default:
		p.Logger.Error("tell the session of the events of a pull request", append(attrs, "error", err)...)
	}
}

func joinKeys(keys []prKey) string {
	s := make([]string, len(keys))
	for i, k := range keys {
		s[i] = k.String()
	}
	return strings.Join(s, ",")
}
