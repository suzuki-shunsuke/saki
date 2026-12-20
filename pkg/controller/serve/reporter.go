package serve

import (
	"log/slog"
	"sync"

	"github.com/suzuki-shunsuke/saki/pkg/controller/tasksearch"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// failureReporter reads the tasks and logs a warning for each task whose task.yaml
// couldn't be read. The tasks are read on every request, so a task that stays unreadable
// for the same reason is warned only once: when it becomes unreadable or its error changes.
type failureReporter struct {
	logger *slog.Logger
	mu     sync.Mutex
	// reported maps the directory of each task warned about to its error message.
	reported map[string]string
}

// newFailureReporter creates a failureReporter and warns about the failures of the
// read at startup.
func newFailureReporter(logger *slog.Logger, initialFailures []*task.Failure) *failureReporter {
	r := &failureReporter{
		logger:   logger,
		reported: map[string]string{},
	}
	r.report(initialFailures)
	return r
}

// read reads the tasks of dir and warns about the new failures.
// Reading and updating the reported failures happen under one lock, so concurrent requests
// can't overwrite a newer result with an older one and repeat a warning.
func (r *failureReporter) read(dir string) (*task.Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result, err := task.Read(dir)
	if err != nil {
		return nil, err //nolint:wrapcheck
	}
	r.report(result.Failures)
	return result, nil
}

// report warns about the failures which weren't reported or whose error changed, and
// replaces the reported failures with them. A task which became readable is forgotten, so
// it's warned again if it becomes unreadable later.
// The caller must hold r.mu, except in newFailureReporter.
func (r *failureReporter) report(failures []*task.Failure) {
	reported := make(map[string]string, len(failures))
	for _, failure := range failures {
		msg := failure.Err.Error()
		reported[failure.Dir] = msg
		if prev, ok := r.reported[failure.Dir]; ok && prev == msg {
			continue
		}
		r.logger.Warn("skipped a task whose task.yaml couldn't be read",
			"task_dir", failure.Dir,
			"error", failure.Err)
	}
	r.reported = reported
}

// documentReporter logs a warning for each document the search of the search box couldn't
// read. The documents are read on every search with words, so a document that stays
// unreadable for the same reason is warned only once: when it becomes unreadable or its error
// changes. Unlike failureReporter, a search reads the documents of only some tasks (those
// meeting the field conditions, and none for a query without words), so a document is
// forgotten only when its task's documents are read without failing on it, or when the task
// is gone, not when a search doesn't read it.
type documentReporter struct {
	logger *slog.Logger
	mu     sync.Mutex
	// reported maps the directory of each task to its documents warned about, each with its
	// error message.
	reported map[string]map[string]string
}

func newDocumentReporter(logger *slog.Logger) *documentReporter {
	return &documentReporter{
		logger:   logger,
		reported: map[string]map[string]string{},
	}
}

// report warns about the documents of the task id which couldn't be read and weren't
// reported with the same error, and replaces the task's reported documents with them. It is a
// tasksearch.DocumentReporter.
func (r *documentReporter) report(id string, failures []*tasksearch.DocumentFailure) {
	r.mu.Lock()
	defer r.mu.Unlock()
	prev := r.reported[id]
	if len(failures) == 0 {
		delete(r.reported, id)
		return
	}
	reported := make(map[string]string, len(failures))
	for _, f := range failures {
		msg := f.Err.Error()
		reported[f.Name] = msg
		if p, ok := prev[f.Name]; ok && p == msg {
			continue
		}
		r.logger.Warn("the search skipped a document which couldn't be read",
			"task_dir", id,
			"document", f.Name,
			"error", f.Err)
	}
	r.reported[id] = reported
}

// forget forgets the documents of the tasks which are no longer in tasks, so that they're
// warned again if a task of the same directory comes back with an unreadable document.
func (r *documentReporter) forget(tasks []*task.Task) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.reported) == 0 {
		return
	}
	dirs := make(map[string]struct{}, len(tasks))
	for _, t := range tasks {
		dirs[t.Dir] = struct{}{}
	}
	for id := range r.reported {
		if _, ok := dirs[id]; !ok {
			delete(r.reported, id)
		}
	}
}
