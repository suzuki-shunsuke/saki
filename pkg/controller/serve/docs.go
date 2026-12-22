package serve

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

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
	// Docs are the file names of the task's documents, in the order they're shown.
	Docs []string `json:"docs"`
	// Bookmarks tells that the bookmarks are turned on, so that the panel shows its bookmark
	// button for a task which is found.
	Bookmarks bool `json:"bookmarks"`
	// Bookmarked tells whether the task is bookmarked.
	Bookmarked bool `json:"bookmarked"`
	// HasParentSession tells that the task has a parent_session, so that the panel enables its
	// parent button, as the parent button of the task's row.
	HasParentSession bool `json:"has_parent_session"`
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
	res.Name = t.Name
	if res.Name == "" {
		res.Name = t.Dir
	}
	res.Docs = task.Documents(filepath.Join(tasksDir, t.Dir), t)
	writeJSON(w, logger, http.StatusOK, res)
}

// serveDoc handles GET /tasks/{dir}/docs/{file}: the document rendered as an HTML fragment.
// file must be one of the task's documents, so that no other file is read.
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
	if !slices.Contains(task.Documents(taskDir, t), file) {
		http.Error(w, file+" isn't found", http.StatusNotFound)
		return
	}
	// file is one of the names task.Documents returns, so it's a file directly in taskDir.
	source, err := os.ReadFile(filepath.Join(taskDir, file)) //nolint:gosec // file is checked above
	if err != nil {
		logger.Error("read the document", "task", dir, "file", file, "error", err)
		http.Error(w, "failed to read "+file, http.StatusInternalServerError)
		return
	}
	body, err := renderMarkdown(t.Dir, source, checklistOf(logger, tasksDir, t, file, source))
	if err != nil {
		logger.Error("render the document", "task", dir, "file", file, "error", err)
		http.Error(w, "failed to render "+file, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// checklistOf returns the Checklist of the document file of the task t to mark, or nil when
// the document isn't the main document of a project, or has no markers of the Checklist or
// broken ones: the document is then rendered as it is. source is the content rendered, so
// that whether the Checklist is in sync is judged on what is shown.
func checklistOf(logger *slog.Logger, tasksDir string, t *task.Task, file string, source []byte) *checklistView {
	if t.Type != task.TypeProject {
		return nil
	}
	docs := task.Documents(filepath.Join(tasksDir, t.Dir), t)
	if len(docs) == 0 || docs[0] != file || !task.IsMainDocument(file) {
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
