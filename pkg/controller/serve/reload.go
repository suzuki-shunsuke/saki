package serve

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// DefaultReloadInterval is how often the page asks whether the tasks have changed.
const DefaultReloadInterval = 2 * time.Second

// HandlerOption changes a setting of NewHandler.
type HandlerOption func(*handlerConfig)

type handlerConfig struct {
	instance        string
	reloadInterval  time.Duration
	bookmarks       bool
	bookmarkPath    string
	bookmarkPathErr error
	// cacheDir is the directory of the lock file of the tasks directory (see WithCacheDir).
	cacheDir string
}

// WithReloadInterval sets how often the page asks whether the tasks have changed.
// Zero turns the automatic update of the list off.
func WithReloadInterval(d time.Duration) HandlerOption {
	return func(c *handlerConfig) {
		c.reloadInterval = d
	}
}

// WithInstance sets the value identifying the running saki serve, instead of a random one.
// The page stops updating its list and asks for a reload when the value changes.
func WithInstance(id string) HandlerOption {
	return func(c *handlerConfig) {
		c.instance = id
	}
}

// newInstanceID returns a random value identifying the running saki serve.
func newInstanceID() string {
	b := make([]byte, 16) //nolint:mnd
	_, _ = rand.Read(b)   // crypto/rand.Read never returns an error
	return hex.EncodeToString(b)
}

// fingerprintResponse is the response of GET /fingerprint.
type fingerprintResponse struct {
	Instance    string `json:"instance"`
	Fingerprint string `json:"fingerprint"`
}

// fingerprintReporter logs the failures to take the fingerprint. The page asks for it every
// few seconds in each tab, so it logs only when the tasks directory becomes unreadable and
// when it becomes readable again, rather than on every request.
type fingerprintReporter struct {
	logger *slog.Logger
	mu     sync.Mutex
	failed bool
}

func (r *fingerprintReporter) fingerprint(dir string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fp, err := task.Fingerprint(dir)
	if err != nil {
		if !r.failed {
			r.logger.Error("the tasks directory can't be read, so the list of the open pages isn't updated", "error", err)
		}
		r.failed = true
		return "", err //nolint:wrapcheck
	}
	if r.failed {
		r.logger.Info("the tasks directory can be read again")
	}
	r.failed = false
	return fp, nil
}

func serveFingerprint(w http.ResponseWriter, r *fingerprintReporter, b *bookmarker, instance, tasksDir string) {
	fp, err := r.fingerprint(tasksDir)
	if err != nil {
		http.Error(w, msgReadTasksFailed, http.StatusInternalServerError)
		return
	}
	fp = b.load().fingerprint(fp)
	body, err := json.Marshal(&fingerprintResponse{Instance: instance, Fingerprint: fp})
	if err != nil {
		http.Error(w, "failed to encode the fingerprint", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
