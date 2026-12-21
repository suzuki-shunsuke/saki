package serve

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/suzuki-shunsuke/saki/pkg/bookmark"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

const (
	msgInvalidRequest  = "invalid request"
	msgReadTasksFailed = "failed to read the tasks directory"
)

// bookmarkUnreadableMessage is shown in the page header while the bookmark file can't be
// used.
const bookmarkUnreadableMessage = "Can't read the bookmark file"

// WithBookmarks turns the bookmarks on, kept in the file at path. pathErr is the error
// locating the file: the bookmarks are then shown as unusable. Without this option the page
// has no bookmark, so that the tests don't read the bookmarks of the person running them.
func WithBookmarks(path string, pathErr error) HandlerOption {
	return func(c *handlerConfig) {
		c.bookmarks = true
		c.bookmarkPath = path
		c.bookmarkPathErr = pathErr
	}
}

// bookmarker reads and writes the bookmarks of the tasks directory for the handler. It logs
// only when the file becomes unusable and when it becomes usable again, because the page
// reads the bookmarks on every search and every automatic update.
type bookmarker struct {
	logger   *slog.Logger
	tasksDir string
	// store is nil when the path of the file couldn't be located.
	store   *bookmark.Store
	pathErr error
	mu      sync.Mutex
	failed  bool
}

func newBookmarker(logger *slog.Logger, tasksDir string, cfg *handlerConfig) *bookmarker {
	if !cfg.bookmarks {
		return nil
	}
	b := &bookmarker{logger: logger, tasksDir: tasksDir, pathErr: cfg.bookmarkPathErr}
	if cfg.bookmarkPathErr == nil {
		b.store = bookmark.NewStore(cfg.bookmarkPath)
	}
	return b
}

// bookmarkState is the bookmarks read once for a request, so that the fingerprint and what
// the response shows come from the same content of the file.
type bookmarkState struct {
	// enabled is false when the bookmarks are turned off.
	enabled bool
	// snap is nil when the file can't be used: nothing is bookmarked then.
	snap *bookmark.Snapshot
	err  error
}

// load reads the bookmarks. A nil bookmarker returns the state of the bookmarks turned off.
func (b *bookmarker) load() *bookmarkState {
	if b == nil {
		return &bookmarkState{}
	}
	if b.store == nil {
		b.report(b.pathErr)
		return &bookmarkState{enabled: true, err: b.pathErr}
	}
	snap, err := b.store.Load(b.tasksDir)
	b.report(err)
	if err != nil {
		return &bookmarkState{enabled: true, err: err}
	}
	return &bookmarkState{enabled: true, snap: snap}
}

// set bookmarks the task, or removes its bookmark.
func (b *bookmarker) set(dir string, bookmarked bool) *bookmarkState {
	if b.store == nil {
		b.report(b.pathErr)
		return &bookmarkState{enabled: true, err: b.pathErr}
	}
	snap, err := b.store.Set(b.tasksDir, dir, bookmarked)
	if err != nil {
		// A failure to write tells nothing of whether the file can be read, which the reporter
		// tracks, so it's logged for the request.
		if errors.Is(err, bookmark.ErrWrite) {
			b.logger.Error("save the bookmark", "error", err)
		} else {
			b.report(err)
		}
		return &bookmarkState{enabled: true, err: err}
	}
	b.report(nil)
	return &bookmarkState{enabled: true, snap: snap}
}

func (b *bookmarker) report(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		if !b.failed {
			b.logger.Error("the bookmark file can't be used", "error", err)
		}
		b.failed = true
		return
	}
	if b.failed {
		b.logger.Info("the bookmark file can be used again")
	}
	b.failed = false
}

// fingerprint combines the fingerprint of the tasks directory with the content of the
// bookmark file, so that a change of the bookmarks updates the list and the panel. The
// fingerprint of the tasks directory is returned as it is when the bookmarks are off.
func (s *bookmarkState) fingerprint(tasksFP string) string {
	if !s.enabled {
		return tasksFP
	}
	bm := "error:"
	if s.snap != nil {
		bm = "digest:" + s.snap.Digest
	} else if s.err != nil {
		bm += s.err.Error()
	}
	sum := sha256.Sum256([]byte(tasksFP + "\x00" + bm))
	return hex.EncodeToString(sum[:])
}

func (s *bookmarkState) has(dir string) bool {
	return s.snap.Has(dir)
}

// errorMessage returns the message shown in the page header, empty when the file can be
// used.
func (s *bookmarkState) errorMessage() string {
	if !s.enabled || s.err == nil {
		return ""
	}
	return bookmarkUnreadableMessage
}

// bookmarkOption is a choice of the dropdown of the bookmarks.
type bookmarkOption struct {
	Dir  string `json:"dir"`
	Name string `json:"name"`
}

// options returns the bookmarked tasks among tasks, ordered by the name shown ignoring case,
// then by the directory name. The name shown is the task's name, or its
// directory name when the name is empty, as the list shows.
func (s *bookmarkState) options(tasks []*task.Task) []bookmarkOption {
	opts := []bookmarkOption{}
	for _, t := range tasks {
		if !s.has(t.Dir) {
			continue
		}
		name := t.Name
		if name == "" {
			name = t.Dir
		}
		opts = append(opts, bookmarkOption{Dir: t.Dir, Name: name})
	}
	slices.SortFunc(opts, func(a, b bookmarkOption) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Dir, b.Dir)
	})
	return opts
}

// bookmarkRequest is the body of POST /bookmark.
type bookmarkRequest struct {
	// Task is the task's directory name.
	Task       string `json:"task"`
	Bookmarked *bool  `json:"bookmarked"`
}

// bookmarkResponse is the response of POST /bookmark.
type bookmarkResponse struct {
	// Bookmarked tells whether the task is bookmarked after the request.
	Bookmarked bool `json:"bookmarked"`
	// Bookmarks are the choices of the dropdown after the request.
	Bookmarks []bookmarkOption `json:"bookmarks"`
	// Message tells why the request failed, set unless the response is 200.
	Message string `json:"message,omitempty"`
}

// serveBookmark handles POST /bookmark: it bookmarks the task, or removes its bookmark. The
// request sets the state rather than toggling it, so that a request sent twice doesn't
// undo itself. A request from another site is 403, an invalid body 400, a task which
// doesn't exist 404, and a failure to use the bookmark file 500.
func serveBookmark(w http.ResponseWriter, r *http.Request, logger *slog.Logger, b *bookmarker, tasksDir string) {
	if !isLocalJSONRequest(r) {
		http.Error(w, "forbidden request", http.StatusForbidden)
		return
	}
	req := &bookmarkRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTaskRequestSize)).Decode(req); err != nil || req.Task == "" || req.Bookmarked == nil {
		writeJSON(w, logger, http.StatusBadRequest, &bookmarkResponse{Bookmarks: []bookmarkOption{}, Message: msgInvalidRequest})
		return
	}
	if b == nil {
		writeJSON(w, logger, http.StatusNotFound, &bookmarkResponse{Bookmarks: []bookmarkOption{}, Message: "the bookmarks are turned off"})
		return
	}
	result, err := task.Read(tasksDir)
	if err != nil {
		logger.Error("read the tasks", "error", err)
		writeJSON(w, logger, http.StatusInternalServerError, &bookmarkResponse{Bookmarks: []bookmarkOption{}, Message: msgReadTasksFailed})
		return
	}
	if !slices.ContainsFunc(result.Tasks, func(t *task.Task) bool { return t.Dir == req.Task }) {
		writeJSON(w, logger, http.StatusNotFound, &bookmarkResponse{Bookmarks: []bookmarkOption{}, Message: req.Task + " isn't found"})
		return
	}
	st := b.set(req.Task, *req.Bookmarked)
	if st.err != nil {
		writeJSON(w, logger, http.StatusInternalServerError, &bookmarkResponse{Bookmarks: []bookmarkOption{}, Message: "Failed to save the bookmark: " + st.err.Error()})
		return
	}
	writeJSON(w, logger, http.StatusOK, &bookmarkResponse{
		Bookmarked: st.has(req.Task),
		Bookmarks:  st.options(result.Tasks),
	})
}
