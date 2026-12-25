package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// TestOpenInRepoWorkspace starts a task's session in the workspace named after the first of
// its repositories.
func TestOpenInRepoWorkspace(t *testing.T) {
	t.Parallel()
	const started = "Started a new Claude Code session for foo in a new tab"
	tests := []struct {
		name       string
		task       string
		workspaces []herdr.Workspace
		wantCalls  []string
	}{
		{
			// The first workspace named after the repository, ignoring case, is used.
			name: "workspace exists",
			task: "name: foo\nrepositories:\n  - https://github.com/aquaproj/ar2\n  - https://github.com/aquaproj/aqua\n",
			workspaces: []herdr.Workspace{
				{WorkspaceID: "w1", Label: "aqua"}, {WorkspaceID: "w3", Label: "AR2"}, {WorkspaceID: "w4", Label: "ar2"},
			},
			wantCalls: []string{"tab list", "workspace list", "tab create w3 /repo/saki task foo", "agent start w1:p9", "agent prompt"},
		},
		{
			// The workspace is created in saki serve's directory, and its first tab is the
			// session's.
			name:       "no workspace",
			task:       "name: foo\nrepositories:\n  - https://github.com/aquaproj/ar2.git/\n",
			workspaces: []herdr.Workspace{{WorkspaceID: "w1", Label: "ar2-old"}},
			wantCalls:  []string{"tab list", "workspace list", "workspace create /repo/saki ar2", "tab rename w3:t1 task foo", "agent start w3:p1", "agent prompt"},
		},
		{
			// A task without a repository gets its tab in saki serve's workspace, as before.
			name:      "no repository",
			task:      "name: foo\nrepositories: []\n",
			wantCalls: []string{"tab list", "pane get w1:p1", "tab create w1 /repo/saki task foo", "agent start w1:p9", "agent prompt"},
		},
		{
			// The first of repositories is used only when it's the URL of a GitHub repository.
			name:      "not a GitHub repository",
			task:      "name: foo\nrepositories:\n  - https://gitlab.com/aquaproj/ar2\n  - https://github.com/aquaproj/aqua\n",
			wantCalls: []string{"tab list", "pane get w1:p1", "tab create w1 /repo/saki task foo", "agent start w1:p9", "agent prompt"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			writeTask(t, dir, "foo", tt.task)
			f := &fakeHerdr{workspaces: tt.workspaces}
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, newLauncher(f))
			got := postFocusTask(t, h, "foo")
			if diff := cmp.Diff(focusResult{Result: "started", Message: started}, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantCalls, f.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
		})
	}
}

// TestOpenInRepoWorkspaceFailure fails without falling back to saki serve's workspace.
func TestOpenInRepoWorkspaceFailure(t *testing.T) {
	t.Parallel()
	notRunning := &herdr.Error{Code: herdr.CodeServerNotRunning, Message: "not running"}
	tests := []struct {
		name      string
		herdr     *fakeHerdr
		want      focusResult
		wantCalls []string
	}{
		{
			name:      "list: not running",
			herdr:     &fakeHerdr{listWorkspacesErr: notRunning},
			want:      focusResult{Result: "unavailable", Message: "herdr isn't running"},
			wantCalls: []string{"tab list", "workspace list"},
		},
		{
			name:      "list fails",
			herdr:     &fakeHerdr{listWorkspacesErr: errors.New("boom")},
			want:      focusResult{Result: "error", Message: "Failed to start Claude Code: boom"},
			wantCalls: []string{"tab list", "workspace list"},
		},
		{
			name:      "create fails",
			herdr:     &fakeHerdr{createWorkspaceErr: errors.New("boom")},
			want:      focusResult{Result: "error", Message: "Failed to start Claude Code: boom"},
			wantCalls: []string{"tab list", "workspace list", "workspace create /repo/saki ar2"},
		},
		{
			// The workspace and its tab are left, as a tab is when starting fails.
			name:      "rename fails",
			herdr:     &fakeHerdr{renameErr: errors.New("boom")},
			want:      focusResult{Result: "error", Message: "Failed to start Claude Code: boom"},
			wantCalls: []string{"tab list", "workspace list", "workspace create /repo/saki ar2", "tab rename w2:t1 task foo"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := emptyTasksDir(t)
			writeTask(t, dir, "foo", "name: foo\nrepositories:\n  - https://github.com/aquaproj/ar2\n")
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, tt.herdr, newLauncher(tt.herdr))
			got := postFocusTask(t, h, "foo")
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("response (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantCalls, tt.herdr.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
		})
	}
}

// sendOpen sends a request of the open button without failing the test, so that it can be
// called from another goroutine.
func sendOpen(ctx context.Context, h http.Handler, task string) (focusResult, error) {
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/open", strings.NewReader(`{"task":"`+task+`"}`))
	req.Host = "127.0.0.1:8080"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	got := focusResult{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		return got, fmt.Errorf("status %d: %w", rec.Code, err)
	}
	return got, nil
}

// TestOpenInRepoWorkspaceAtOnce creates one workspace for two sessions of the same repository
// started at once.
func TestOpenInRepoWorkspaceAtOnce(t *testing.T) {
	t.Parallel()
	// The first request is held while creating the workspace, and the second is sent meanwhile.
	f := &fakeHerdr{workspaceListed: make(chan struct{}), createWorkspaceRelease: make(chan struct{})}
	dir := emptyTasksDir(t)
	writeTask(t, dir, "foo", "name: foo\nrepositories:\n  - https://github.com/aquaproj/ar2\n")
	writeTask(t, dir, "bar", "name: bar\nrepositories:\n  - https://github.com/aquaproj/AR2\n")
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, f, newLauncher(f))
	var wg sync.WaitGroup
	for _, task := range []string{"foo", "bar"} {
		wg.Go(func() {
			if got, err := sendOpen(t.Context(), h, task); err != nil || got.Result != "started" {
				t.Errorf("open %s = %+v, %v", task, got, err)
			}
		})
		if task == "foo" {
			<-f.workspaceListed
		}
	}
	// The second waits for the first to create the workspace. Something not happening can
	// only be checked for a while.
	select {
	case <-f.workspaceListed:
		t.Fatal("the second request listed the workspaces while the first was creating one")
	case <-time.After(100 * time.Millisecond):
	}
	close(f.createWorkspaceRelease)
	<-f.workspaceListed
	wg.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	creates := slices.DeleteFunc(slices.Clone(f.calls), func(c string) bool { return !strings.HasPrefix(c, "workspace create ") })
	if len(creates) != 1 || !slices.Contains(f.calls, "tab create w2 /repo/saki task bar") {
		t.Errorf("want one workspace created and the second session started in it: %v", f.calls)
	}
}
