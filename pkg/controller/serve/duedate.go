package serve

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	ctask "github.com/suzuki-shunsuke/saki/pkg/controller/task"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// WithCacheDir sets the directory of the lock file of the tasks directory, shared with saki
// task, instead of the user's cache directory. saki serve gives $SAKI_CACHE_DIR, as saki task
// does, so that they take the same lock.
func WithCacheDir(dir string) HandlerOption {
	return func(c *handlerConfig) {
		c.cacheDir = dir
	}
}

// dueDateRequest is the body of POST /due-date.
type dueDateRequest struct {
	// Task is the task's directory name.
	Task string `json:"task"`
	// DueDate is the due date to set, empty for undecided.
	DueDate *string `json:"due_date"`
	// Current is the due date the page showed. The due date isn't set when it's no longer it.
	Current *string `json:"current"`
}

// dueDateResponse is the response of POST /due-date.
type dueDateResponse struct {
	// DueDate is the task's due_date after the request, set when the response is 200.
	DueDate string `json:"due_date"`
	// Message tells why the request failed, set unless the response is 200.
	Message string `json:"message,omitempty"`
}

// serveDueDate handles POST /due-date: it sets due_date of the task as "saki task set <task>
// due_date <value>" does, taking the same lock and generating the projects again, only if
// its due_date is still the one the page showed. A request from another site is 403, an
// invalid body or due date 400, a task which doesn't exist 404, a due date changed since the
// page showed it 409, and a failure to take the lock or write task.yaml 500.
func serveDueDate(w http.ResponseWriter, r *http.Request, logger *slog.Logger, tasksDir, cacheDir string) {
	if !isLocalJSONRequest(r) {
		http.Error(w, "forbidden request", http.StatusForbidden)
		return
	}
	req, code, msg := readDueDateRequest(w, r, logger, tasksDir)
	if req == nil {
		writeJSON(w, logger, code, &dueDateResponse{Message: msg})
		return
	}
	stderr := &bytes.Buffer{}
	ctrl := ctask.New(tasksDir, io.Discard, stderr)
	ctrl.SetCacheDir(cacheDir)
	err := ctrl.SetIfUnchanged(r.Context(), &ctask.SetInput{ID: req.Task, Key: task.KeyDueDate, Value: *req.DueDate}, *req.Current)
	logWarnings(logger, req.Task, stderr)
	switch {
	case err == nil:
		logger.Info("set due_date", "task", req.Task, "due_date", *req.DueDate)
		writeJSON(w, logger, http.StatusOK, &dueDateResponse{DueDate: *req.DueDate})
	case errors.Is(err, ctask.ErrConflict):
		writeJSON(w, logger, http.StatusConflict, &dueDateResponse{Message: "due_date of " + req.Task + " was changed elsewhere, so it wasn't saved"})
	case errors.Is(err, fs.ErrNotExist):
		writeJSON(w, logger, http.StatusNotFound, &dueDateResponse{Message: req.Task + " isn't found"})
	default:
		logger.Error("set due_date", "task", req.Task, "error", err)
		writeJSON(w, logger, http.StatusInternalServerError, &dueDateResponse{Message: "Failed to save the due date: " + err.Error()})
	}
}

// readDueDateRequest reads the body of POST /due-date, and checks the due date and that the
// task exists. When the request can't be handled, it returns nil with the status and the
// message of the response.
func readDueDateRequest(w http.ResponseWriter, r *http.Request, logger *slog.Logger, tasksDir string) (*dueDateRequest, int, string) {
	req := &dueDateRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTaskRequestSize)).Decode(req); err != nil || req.Task == "" || req.DueDate == nil || req.Current == nil {
		return nil, http.StatusBadRequest, msgInvalidRequest
	}
	if err := ctask.CheckDueDate(*req.DueDate); err != nil {
		return nil, http.StatusBadRequest, err.Error()
	}
	found, err := lookupTask(tasksDir, req.Task)
	switch {
	case err != nil:
		logger.Error("read the tasks", "error", err)
		return nil, http.StatusInternalServerError, msgReadTasksFailed
	case found.failure != nil:
		return nil, http.StatusInternalServerError, "failed to read task.yaml: " + found.failure.Err.Error()
	case found.task == nil:
		return nil, http.StatusNotFound, req.Task + " isn't found"
	}
	return req, http.StatusOK, ""
}

// logWarnings logs the warnings the controller wrote, such as a project whose Checklist
// couldn't be generated, one per line without the "WARNING: " prefix.
func logWarnings(logger *slog.Logger, id string, stderr *bytes.Buffer) {
	scanner := bufio.NewScanner(stderr)
	for scanner.Scan() {
		line := strings.TrimPrefix(scanner.Text(), "WARNING: ")
		if line != "" {
			logger.Warn(line, "task", id)
		}
	}
}
