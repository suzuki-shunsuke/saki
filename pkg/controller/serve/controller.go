// Package serve implements the serve command.
// It serves a page listing the tasks on 127.0.0.1, reading them on every request.
package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// DefaultPort is the port the server listens on unless another one is given.
const DefaultPort = 8080

// host is the only address the server listens on.
// It's fixed to the IPv4 loopback address because the server is for the local user only.
const host = "127.0.0.1"

const (
	readHeaderTimeout = 10 * time.Second
	// shutdownTimeout is how long a stop waits for the requests being served.
	// It's short because the server is local and a stop shouldn't keep the user waiting.
	shutdownTimeout = time.Second
)

// Param is the input of Serve.
type Param struct {
	// TasksDir is the directory the tasks are read from.
	TasksDir string
	// Port is the port the server listens on.
	Port int
	// HerdrPaneID is the herdr pane saki serve runs in (HERDR_PANE_ID), empty outside herdr.
	HerdrPaneID string
	// Dir is the current directory of saki serve, where Claude Code starts for a new task.
	Dir string
	// ClaudeConfigDir is Claude Code's configuration directory, where the records of the
	// sessions to resume are read from.
	ClaudeConfigDir string
	// Version is the version of saki, shown in the page header.
	Version string
	// PRPollInterval is how often the pull requests of the tasks are fetched to tell the
	// sessions of their events. Zero turns it off.
	PRPollInterval time.Duration
	// ReviewRequestPollInterval is how often the pull requests whose review is requested from
	// the user are searched to create the tasks of their reviews. Zero turns it off.
	ReviewRequestPollInterval time.Duration
	// GitHub fetches the pull requests. It's needed when PRPollInterval or
	// ReviewRequestPollInterval isn't zero.
	GitHub GitHub
	// Assignee returns the login to write to assignees of the tasks created. It's needed when
	// ReviewRequestPollInterval isn't zero.
	Assignee func(ctx context.Context) (string, error)
	// BookmarkPath is the path of the bookmark file. BookmarkPathErr is the error locating
	// it: saki serve still starts, and shows that the bookmarks can't be used.
	BookmarkPath    string
	BookmarkPathErr error
	// CacheDir is the directory of the lock file of the tasks directory, shared with saki
	// task ($SAKI_CACHE_DIR), or empty for the user's cache directory.
	CacheDir string
}

// Serve serves the task list until ctx is canceled.
// It reads the tasks once at startup to fail fast when the tasks directory is missing.
// The cancellation of ctx (by SIGINT or SIGTERM) is a normal stop, so Serve returns nil.
func Serve(ctx context.Context, logger *slog.Logger, param *Param) error {
	result, err := task.Read(param.TasksDir)
	if err != nil {
		return err //nolint:wrapcheck
	}
	// The handler warns about the failures, before listening so that the warnings precede
	// the URL and are logged even when listen fails.
	h := herdr.New()
	launcher := &Launcher{
		Herdr:     h,
		PaneID:    param.HerdrPaneID,
		Dir:       param.Dir,
		ConfigDir: param.ClaudeConfigDir,
	}
	handler := NewHandler(logger, param.Version, param.TasksDir, result.Failures, h, launcher,
		WithBookmarks(param.BookmarkPath, param.BookmarkPathErr), WithCacheDir(param.CacheDir))

	addr := net.JoinHostPort(host, strconv.Itoa(param.Port))
	lc := &net.ListenConfig{}
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	// The URL is logged only after listen succeeds, so a busy port never prints a URL
	// pointing at another server. It's built from the listener's address so that it has
	// the port the OS chose for --port 0.
	logger.Info("started the server", "url", "http://"+ln.Addr().String())
	startPoller(ctx, logger, param, launcher)
	startReviewRequester(ctx, logger, param)

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(ln)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		// ctx is already canceled, so the shutdown needs a context of its own.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			// Shutdown doesn't close a connection which hasn't sent a request yet (such as
			// one a browser opens in advance) until it's a few seconds old. A stop by a
			// signal is still a normal stop, so the remaining connections are closed.
			logger.Debug("close the connections remaining after the shutdown timeout", "error", err)
			_ = server.Close()
		}
		return nil
	}
}

// startPoller starts telling the sessions of the tasks of the events of their pull requests
// in the background, unless it's turned off. It's on only in herdr, where the sessions are.
func startPoller(ctx context.Context, logger *slog.Logger, param *Param, launcher *Launcher) {
	if param.PRPollInterval <= 0 || param.GitHub == nil {
		return
	}
	if param.HerdrPaneID == "" {
		logger.Info("saki serve doesn't look for the events of the pull requests of the tasks, as it doesn't run in herdr")
		return
	}
	p := &Poller{
		Launcher: launcher,
		GitHub:   param.GitHub,
		TasksDir: param.TasksDir,
		Interval: param.PRPollInterval,
		Logger:   logger,
	}
	go p.Run(ctx)
}

// startReviewRequester starts creating the tasks of the reviews requested from the user in the
// background, unless it's turned off. It only writes to the tasks directory, so it's on
// outside herdr too.
func startReviewRequester(ctx context.Context, logger *slog.Logger, param *Param) {
	if param.ReviewRequestPollInterval <= 0 || param.GitHub == nil {
		return
	}
	r := &ReviewRequester{
		GitHub:   param.GitHub,
		TasksDir: param.TasksDir,
		CacheDir: param.CacheDir,
		Interval: param.ReviewRequestPollInterval,
		Logger:   logger,
		Assignee: param.Assignee,
	}
	go r.Run(ctx)
}
