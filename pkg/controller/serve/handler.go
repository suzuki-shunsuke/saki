package serve

import (
	"bytes"
	_ "embed"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/suzuki-shunsuke/saki/pkg/bookmark"
	"github.com/suzuki-shunsuke/saki/pkg/controller/tasksearch"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

//go:embed index.html
var indexHTML string

// faviconSVG is the icon of the page: a cherry blossom, for saki read as "blooming".
//
//go:embed favicon.svg
var faviconSVG []byte

var indexTemplate = template.Must(template.New("index").Parse(indexHTML)) //nolint:gochecknoglobals

// column is a column of the task list: one per key of task.yaml, and updated_at.
type column struct {
	// Key is the key of task.yaml, or updated_at. It also identifies the column in the
	// page's script and in the hidden columns saved in the browser.
	Key   string
	cells func(t *task.Task) []item
}

// item is one line in a cell. A list value has one item per element.
type item struct {
	Text string
	// URL is set when the item is rendered as a link.
	URL string
}

type cell struct {
	Key   string
	Items []item
}

// row is a row of the task list.
type row struct {
	// Dir is the task's directory name, which the row's buttons send to the server.
	Dir string
	// HasParentSession tells that the task has a parent_session, so that its parent button
	// is enabled.
	HasParentSession bool
	// Bookmarked tells that the task is bookmarked.
	Bookmarked bool
	Cells      []cell
}

type pageData struct {
	Version string
	// Instance identifies the running saki serve, so that the page tells when saki serve is
	// restarted and its list may no longer fit the page.
	Instance string
	// Fingerprint is the fingerprint of the tasks directory taken before the tasks are read,
	// which the page compares with the current one to tell whether to update the list.
	Fingerprint string
	// ReloadInterval is how often the page asks whether the tasks have changed, in
	// milliseconds. Zero turns the automatic update off.
	ReloadInterval int64
	// Query is the query of the search box the rows were made for, as it was given.
	Query string
	// Filtering tells that the query has a word or a field condition, so that the rows may
	// be fewer than the tasks.
	Filtering bool
	// Total is the number of the tasks, before the query filters them.
	Total int
	// BookmarksEnabled tells that the bookmarks are turned on, so that the page shows the
	// bookmark buttons and the dropdown of the bookmarks.
	BookmarksEnabled bool
	// Bookmarks are the choices of the dropdown of the bookmarks: every bookmarked task,
	// whatever the query.
	Bookmarks []bookmarkOption
	// BookmarkError is shown in the header while the bookmark file can't be used.
	BookmarkError string
	Columns       []column
	Rows          []row
}

// columns are the columns of the task list, in the order they are shown.
// session and parent_session are last because their values are long.
var columns = []column{ //nolint:gochecknoglobals
	{Key: "name", cells: func(t *task.Task) []item { return texts(t.Name) }},
	{Key: "description", cells: func(t *task.Task) []item { return texts(t.Description) }},
	{Key: "type", cells: func(t *task.Task) []item { return texts(t.Type) }},
	{Key: "status", cells: func(t *task.Task) []item { return texts(t.Status) }},
	{Key: task.KeyDueDate, cells: func(t *task.Task) []item { return texts(t.DueDate) }},
	{Key: "assignees", cells: func(t *task.Task) []item { return texts(t.Assignees...) }},
	{Key: task.KeyParent, cells: func(t *task.Task) []item { return texts(t.Parent) }},
	{Key: "updated_at", cells: updatedAt},
	{Key: "tags", cells: func(t *task.Task) []item { return texts(t.Tags...) }},
	{Key: "derived_from", cells: func(t *task.Task) []item { return texts(t.DerivedFrom) }},
	{Key: "derived_tasks", cells: func(t *task.Task) []item { return texts(t.DerivedTasks...) }},
	{Key: "repositories", cells: func(t *task.Task) []item { return links(t.Repositories) }},
	{Key: "issues", cells: func(t *task.Task) []item { return links(t.Issues) }},
	{Key: "pull_requests", cells: func(t *task.Task) []item { return links(t.PullRequests) }},
	{Key: task.KeySession, cells: func(t *task.Task) []item { return texts(t.Session) }},
	{Key: task.KeyParentSession, cells: func(t *task.Task) []item { return texts(t.ParentSession) }},
}

// texts returns an item per non-empty value.
func texts(values ...string) []item {
	items := make([]item, 0, len(values))
	for _, v := range values {
		if v == "" {
			continue
		}
		items = append(items, item{Text: v})
	}
	return items
}

// links returns an item per non-empty value, and makes the http and https URLs links.
// The text of a link to a GitHub repository, issue, or pull request is shortened (see
// task.ShortGitHubRef); the link still points to the original URL.
// Other values stay text: html/template would replace a URL of another scheme with
// "#ZgotmplZ" and render a broken link.
func links(values []string) []item {
	items := texts(values...)
	for i, it := range items {
		if strings.HasPrefix(it.Text, "http://") || strings.HasPrefix(it.Text, "https://") {
			items[i].URL = it.Text
			if ref, ok := task.ShortGitHubRef(it.Text); ok {
				items[i].Text = ref
			}
		}
	}
	return items
}

// updatedAtFormat is the format of updated_at. Tasks are ordered by the minute, so seconds
// aren't shown.
const updatedAtFormat = "2006-01-02 15:04"

// updatedAt shows the time in the time zone of the machine running saki serve.
func updatedAt(t *task.Task) []item {
	if t.UpdatedAt.IsZero() {
		return nil
	}
	// The spec shows the time in the local time zone of the machine running saki serve.
	return []item{{Text: t.UpdatedAt.Local().Format(updatedAtFormat)}} //nolint:gosmopolitan
}

// NewHandler returns the handler serving the list of the tasks. It reads the tasks of
// tasksDir on every request of the page. The page asks the handler for the fingerprint of
// tasksDir at an interval and updates its list when it changes, so changes to the tasks
// show up without a reload. version is the version of saki, shown in the page header.
// initialFailures are the failures of the read at startup, which NewHandler warns about so
// that the first request doesn't repeat the warnings. When a task's open button is clicked,
// h focuses the herdr pane of the task's session, l resumes the session in the task's
// tab, created when there is none, when no pane is found, and l starts a new session when the task has none. When a task's parent
// button is clicked, the session in its parent_session is opened likewise (see openParent).
// l starts Claude Code in a new tab to create a task, and asks a session for the PR
// Explanation of a task's pull request (see Launcher.explain). The page shows a task's documents in
// its panel, got from GET /tasks/{dir}/docs/{file...}.
func NewHandler(logger *slog.Logger, version, tasksDir string, initialFailures []*task.Failure, h Herdr, l *Launcher, opts ...HandlerOption) http.Handler {
	cfg := &handlerConfig{reloadInterval: DefaultReloadInterval}
	for _, opt := range opts {
		opt(cfg)
	}
	if cfg.instance == "" {
		cfg.instance = newInstanceID()
	}
	reporter := newFailureReporter(logger, initialFailures)
	docReporter := newDocumentReporter(logger)
	fpReporter := &fingerprintReporter{logger: logger}
	bm := newBookmarker(logger, tasksDir, cfg)
	list := &listConfig{
		version: version, tasksDir: tasksDir, cfg: cfg, reporter: reporter,
		docReporter: docReporter, bookmarks: bm,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		serveList(w, r, logger, list)
	})
	mux.HandleFunc("GET /favicon.svg", serveFavicon)
	mux.HandleFunc("GET /fingerprint", func(w http.ResponseWriter, _ *http.Request) {
		serveFingerprint(w, fpReporter, bm, cfg.instance, tasksDir)
	})
	mux.HandleFunc("POST /open", func(w http.ResponseWriter, r *http.Request) {
		serveOpen(w, r, logger, h, l, tasksDir)
	})
	mux.HandleFunc("GET /tasks/{dir}/docs", func(w http.ResponseWriter, r *http.Request) {
		serveDocs(w, r, logger, bm, cfg.instance, tasksDir)
	})
	mux.HandleFunc("GET /tasks/{dir}/docs/{file...}", func(w http.ResponseWriter, r *http.Request) {
		serveDoc(w, r, logger, tasksDir)
	})
	mux.HandleFunc("POST /launch", func(w http.ResponseWriter, r *http.Request) {
		serveLaunch(w, r, logger, l, tasksDir)
	})
	mux.HandleFunc("POST /bookmark", func(w http.ResponseWriter, r *http.Request) {
		serveBookmark(w, r, logger, bm, tasksDir)
	})
	mux.HandleFunc("POST /due-date", func(w http.ResponseWriter, r *http.Request) {
		serveDueDate(w, r, logger, tasksDir, cfg.cacheDir)
	})
	mux.HandleFunc("POST /explain", func(w http.ResponseWriter, r *http.Request) {
		serveExplain(w, r, logger, l, tasksDir)
	})
	mux.HandleFunc("POST /parent", func(w http.ResponseWriter, r *http.Request) {
		serveParent(w, r, logger, h, l, tasksDir)
	})
	return checkHost(mux)
}

// serveFavicon handles GET /favicon.svg: the icon the page links to.
func serveFavicon(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	// Make the browser ask the server before using a cached icon, so that an icon changed by an
	// update of saki replaces the old one.
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(faviconSVG)
}

// searchTasks returns the tasks matching the query of the search box, in the order saki task
// search returns them: the most relevant first for a query with words, and in the order of
// tasks otherwise. A query without a word or a field condition keeps every task, and reports
// false, unlike saki task search, which fails.
func searchTasks(tasksDir string, tasks []*task.Task, query string, bookmarks *bookmark.Snapshot, docReporter *documentReporter) ([]*task.Task, bool) {
	q := task.ParseQuery(query)
	if q.IsEmpty() {
		docReporter.forget(tasks)
		return tasks, false
	}
	hits := tasksearch.Find(q, tasksDir, tasks, bookmarks, docReporter.report)
	docReporter.forget(tasks)
	matched := make([]*task.Task, 0, len(hits))
	for _, h := range hits {
		matched = append(matched, h.Task)
	}
	return matched, true
}

// serveReadError responds to a request of the page when the tasks directory can't be read.
func serveReadError(w http.ResponseWriter, logger *slog.Logger, err error) {
	// The tasks directory was removed or became unreadable after startup.
	// The server keeps running and recovers once the directory is back.
	logger.Error("read the tasks", "error", err)
	http.Error(w, msgReadTasksFailed, http.StatusInternalServerError)
}

// serveIndex renders the page. data has the fields other than Columns and Rows.
func serveIndex(w http.ResponseWriter, logger *slog.Logger, data *pageData, tasks []*task.Task, bookmarks *bookmarkState) {
	data.Columns = columns
	data.Rows = make([]row, 0, len(tasks))
	for _, t := range tasks {
		cells := make([]cell, 0, len(columns))
		for _, c := range columns {
			cells = append(cells, cell{Key: c.Key, Items: c.cells(t)})
		}
		data.Rows = append(data.Rows, row{
			Dir:              t.Dir,
			HasParentSession: t.ParentSession != "",
			Bookmarked:       bookmarks.has(t.Dir),
			Cells:            cells,
		})
	}
	// Render into a buffer so that a template error doesn't send a half-written page.
	buf := &bytes.Buffer{}
	if err := indexTemplate.Execute(buf, data); err != nil {
		logger.Error("render the task list", "error", err)
		http.Error(w, "failed to render the task list", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Don't let the browser show a stale list, e.g. when going back to the page.
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// checkHost rejects a request whose Host header isn't the loopback host.
// A malicious site could otherwise read the page through the browser with DNS rebinding.
// Only the host name is checked, because a browser omits the port of the scheme's
// default port (e.g. --port 80).
func checkHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackHost(hostHeader string) bool {
	name := hostHeader
	if h, _, err := net.SplitHostPort(hostHeader); err == nil {
		name = h
	}
	return strings.EqualFold(name, "localhost") || name == host
}

// listConfig is what serveList needs from NewHandler.
type listConfig struct {
	version     string
	tasksDir    string
	cfg         *handlerConfig
	reporter    *failureReporter
	docReporter *documentReporter
	bookmarks   *bookmarker
}

// serveList handles GET /: the page listing the tasks matching the query q.
func serveList(w http.ResponseWriter, r *http.Request, logger *slog.Logger, c *listConfig) {
	// The fingerprint is taken before the tasks are read, so that a change made while they
	// are read changes the fingerprint the page compares next, rather than being missed.
	fp, err := task.Fingerprint(c.tasksDir)
	if err != nil {
		serveReadError(w, logger, err)
		return
	}
	result, err := c.reporter.read(c.tasksDir)
	if err != nil {
		serveReadError(w, logger, err)
		return
	}
	// The bookmarks are read once, so that the fingerprint and the rows come from the same
	// content of the file.
	bookmarks := c.bookmarks.load()
	query := r.URL.Query().Get("q")
	tasks, filtering := searchTasks(c.tasksDir, result.Tasks, query, bookmarks.snap, c.docReporter)
	serveIndex(w, logger, &pageData{
		Version:          c.version,
		Instance:         c.cfg.instance,
		Fingerprint:      bookmarks.fingerprint(fp),
		ReloadInterval:   c.cfg.reloadInterval.Milliseconds(),
		Query:            query,
		Filtering:        filtering,
		Total:            len(result.Tasks),
		BookmarksEnabled: bookmarks.enabled,
		Bookmarks:        bookmarks.options(result.Tasks),
		BookmarkError:    bookmarks.errorMessage(),
	}, tasks, bookmarks)
}
