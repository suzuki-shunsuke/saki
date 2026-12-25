package serve

import (
	_ "embed"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// docFrameJS is the script added to an HTML document. It handles the links and the Esc key in
// the document, and talks with the panel, which can't look into the document.
//
//go:embed doc_frame.js
var docFrameJS string

// docSandbox is the sandbox an HTML document is shown in, the same as the panel's iframe. The
// scripts of the document run, but in an origin of their own as allow-same-origin isn't
// given, so that they can neither read what saki serve returns nor send it a request it accepts
// (see isLocalJSONRequest).
const docSandbox = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox"

// docsResponse is the response of GET /tasks/{dir}/docs.
type docsResponse struct {
	// Instance identifies the running saki serve, so that the page tells when it's restarted.
	Instance string `json:"instance"`
	// Fingerprint is the fingerprint of the tasks directory taken before the documents were
	// looked for, the same value GET /fingerprint returns. The panel compares it with the
	// current one to tell whether to get the documents again.
	Fingerprint string `json:"fingerprint"`
	// Name is the task's name, or its directory name when the name is empty.
	Name string `json:"name,omitempty"`
	// Docs are the paths of the task's documents in its directory, in the order they're shown.
	Docs []string `json:"docs"`
	// Bookmarks tells that the bookmarks are turned on, so that the panel shows its bookmark
	// button for a task which is found.
	Bookmarks bool `json:"bookmarks"`
	// Bookmarked tells whether the task is bookmarked.
	Bookmarked bool `json:"bookmarked"`
	// HasParentSession tells that the task has a parent_session, so that the panel enables its
	// parent button, as the parent button of the task's row.
	HasParentSession bool `json:"has_parent_session"`
	// PullRequests are the pull requests of the task whose PR Explanation the panel's button
	// can request (see explainablePullRequests).
	PullRequests []*taskPullRequest `json:"pull_requests,omitempty"`
	// Status is the task's status, shown under its name.
	Status string `json:"status,omitempty"`
	// StatusDetail is the task's status_detail rendered as an HTML fragment, shown next to the
	// status. It's Markdown as in the Checklist of a project, where it may have links.
	StatusDetail string `json:"status_detail,omitempty"`
	// Message tells why the documents can't be shown, set unless the response is 200.
	Message string `json:"message,omitempty"`
}

// taskLookup is the result of looking for a task.
type taskLookup struct {
	task *task.Task
	// failure is set when the task's directory exists but its task.yaml can't be read.
	failure *task.Failure
}

// lookupTask looks for the task in the directory dir. dir is only compared with the names of
// the task directories, so a path such as "../x" just isn't found.
func lookupTask(tasksDir, dir string) (*taskLookup, error) {
	result, err := task.Read(tasksDir)
	if err != nil {
		return nil, err //nolint:wrapcheck
	}
	for _, t := range result.Tasks {
		if t.Dir == dir {
			return &taskLookup{task: t}, nil
		}
	}
	for _, f := range result.Failures {
		if f.Dir == dir {
			return &taskLookup{failure: f}, nil
		}
	}
	return &taskLookup{}, nil
}

// serveDocs handles GET /tasks/{dir}/docs: the names of the task's documents. A task which
// doesn't exist is 404, and a task without documents is 200 with no documents, so that the
// panel shows these states and keeps checking. A task whose task.yaml can't be read is 500,
// as it isn't a task which doesn't exist. Every response has the instance and the fingerprint.
func serveDocs(w http.ResponseWriter, r *http.Request, logger *slog.Logger, b *bookmarker, instance, tasksDir string) {
	dir := r.PathValue("dir")
	res := &docsResponse{Instance: instance, Docs: []string{}}
	// The fingerprint is taken before the documents are looked for, so that a change made
	// while they're looked for changes the fingerprint the panel compares next.
	fp, err := task.Fingerprint(tasksDir)
	if err != nil {
		logger.Error("take the fingerprint of the tasks directory", "error", err)
		res.Message = msgReadTasksFailed
		writeJSON(w, logger, http.StatusInternalServerError, res)
		return
	}
	bookmarks := b.load()
	res.Fingerprint = bookmarks.fingerprint(fp)
	res.Bookmarks = bookmarks.enabled
	found, err := lookupTask(tasksDir, dir)
	if err != nil {
		logger.Error("read the tasks", "error", err)
		res.Message = msgReadTasksFailed
		writeJSON(w, logger, http.StatusInternalServerError, res)
		return
	}
	if found.failure != nil {
		res.Message = "failed to read task.yaml: " + found.failure.Err.Error()
		writeJSON(w, logger, http.StatusInternalServerError, res)
		return
	}
	t := found.task
	if t == nil {
		res.Message = dir + " isn't found"
		writeJSON(w, logger, http.StatusNotFound, res)
		return
	}
	res.Bookmarked = bookmarks.has(t.Dir)
	res.HasParentSession = t.ParentSession != ""
	res.PullRequests = panelPullRequests(t)
	res.Name = t.Name
	if res.Name == "" {
		res.Name = t.Dir
	}
	res.Docs = task.AllDocuments(filepath.Join(tasksDir, t.Dir))
	res.Status = t.Status
	res.StatusDetail = renderStatusDetail(logger, tasksDir, t, res.Docs)
	writeJSON(w, logger, http.StatusOK, res)
}

// renderStatusDetail renders the status_detail of the task t, whose documents are docs. A link
// is relative to the task's main document, as one in the Checklist of a project is. It returns
// "" when it can't be rendered, so that the documents are still shown.
func renderStatusDetail(logger *slog.Logger, tasksDir string, t *task.Task, docs []string) string {
	if strings.TrimSpace(t.StatusDetail) == "" {
		return ""
	}
	current := &documentPath{dir: t.Dir, file: task.MainDocument}
	body, err := renderMarkdown(current, []byte(t.StatusDetail), documentFinder(tasksDir, t.Dir, docs), nil)
	if err != nil {
		logger.Error("render the status_detail", "task", t.Dir, "error", err)
		return ""
	}
	return string(body)
}

// serveDoc handles GET /tasks/{dir}/docs/{file...}: a Markdown document rendered as an HTML
// fragment, or an HTML document as it is, with docFrameJS added. file must be one of the
// task's documents, so that no other file is read.
func serveDoc(w http.ResponseWriter, r *http.Request, logger *slog.Logger, tasksDir string) {
	dir := r.PathValue("dir")
	file := r.PathValue("file")
	found, err := lookupTask(tasksDir, dir)
	if err != nil {
		logger.Error("read the tasks", "error", err)
		http.Error(w, msgReadTasksFailed, http.StatusInternalServerError)
		return
	}
	if found.failure != nil {
		http.Error(w, "failed to read task.yaml: "+found.failure.Err.Error(), http.StatusInternalServerError)
		return
	}
	t := found.task
	if t == nil {
		http.Error(w, dir+" isn't found", http.StatusNotFound)
		return
	}
	taskDir := filepath.Join(tasksDir, t.Dir)
	docs := task.AllDocuments(taskDir)
	if !slices.Contains(docs, file) {
		http.Error(w, file+" isn't found", http.StatusNotFound)
		return
	}
	// file is one of the paths task.AllDocuments returns, so it's a file under taskDir.
	source, err := os.ReadFile(filepath.Join(taskDir, filepath.FromSlash(file))) //nolint:gosec // file is checked above
	if err != nil {
		logger.Error("read the document", "task", dir, "file", file, "error", err)
		http.Error(w, "failed to read "+file, http.StatusInternalServerError)
		return
	}
	if task.IsHTML(file) {
		w.Header().Set("Content-Security-Policy", docSandbox)
		writeDoc(w, append(source, "\n<script>\n"+docFrameJS+"</script>\n"...))
		return
	}
	current := &documentPath{dir: t.Dir, file: file}
	body, err := renderMarkdown(current, source, documentFinder(tasksDir, t.Dir, docs), checklistOf(logger, tasksDir, t, file, source))
	if err != nil {
		logger.Error("render the document", "task", dir, "file", file, "error", err)
		http.Error(w, "failed to render "+file, http.StatusInternalServerError)
		return
	}
	writeDoc(w, body)
}

// writeDoc writes a document: Markdown rendered with its HTML escaped, or HTML the browser
// sandboxes (see docSandbox).
func writeDoc(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body) //nolint:gosec // see above
}

// documentFinder returns the function telling whether a document exists, for the links of a
// document of the task in the directory dir, whose documents are docs. The documents of each
// other task are looked for once.
func documentFinder(tasksDir, dir string, docs []string) func(*documentPath) bool {
	found := map[string][]string{dir: docs}
	return func(p *documentPath) bool {
		files, ok := found[p.dir]
		if !ok {
			taskDir := filepath.Join(tasksDir, p.dir)
			if _, err := task.ReadTask(taskDir); err == nil {
				files = task.AllDocuments(taskDir)
			}
			found[p.dir] = files
		}
		return slices.Contains(files, p.file)
	}
}

// checklistOf returns the Checklist of the document file of the task t to mark, or nil when
// the document isn't the main document of a project, or has no markers of the Checklist or
// broken ones: the document is then rendered as it is. source is the content rendered, so
// that whether the Checklist is in sync is judged on what is shown.
func checklistOf(logger *slog.Logger, tasksDir string, t *task.Task, file string, source []byte) *checklistView {
	if t.Type != task.TypeProject || file != task.MainDocument {
		return nil
	}
	p, err := task.ReadProjects(tasksDir)
	if err != nil {
		logger.Error("read the tasks to show the Checklist", "task", t.Dir, "error", err)
		return nil
	}
	rows, inSync, err := p.ChecklistRows(t.Dir, source)
	if err != nil {
		return nil
	}
	return &checklistView{project: t.Dir, rows: rows, inSync: inSync}
}
