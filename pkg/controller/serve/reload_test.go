package serve_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

type fingerprintBody struct {
	Instance    string `json:"instance"`
	Fingerprint string `json:"fingerprint"`
}

func getFingerprint(t *testing.T, h http.Handler) (*httptest.ResponseRecorder, *fingerprintBody) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newRequest("/fingerprint", "127.0.0.1:8080"))
	if rec.Code != http.StatusOK {
		return rec, nil
	}
	body := &fingerprintBody{}
	if err := json.Unmarshal(rec.Body.Bytes(), body); err != nil {
		t.Fatalf("the fingerprint isn't JSON: %v: %s", err, rec.Body.String())
	}
	return rec, body
}

func TestHandlerFingerprint(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "alpha", "name: alpha\n")
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil, nil, serve.WithInstance("abc"))
	rec, got := getFingerprint(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	want, err := task.Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(&fingerprintBody{Instance: "abc", Fingerprint: want}, got); diff != "" {
		t.Errorf("body (-want +got):\n%s", diff)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}

	writeTask(t, dir, "beta", "name: beta\n")
	if _, after := getFingerprint(t, h); after.Fingerprint == got.Fingerprint {
		t.Error("the fingerprint didn't change when a task was added")
	}
}

func TestHandlerFingerprintHost(t *testing.T) {
	t.Parallel()
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", emptyTasksDir(t), nil, nil, nil, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newRequest("/fingerprint", "evil.example.com"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}

// getFingerprints requests the fingerprint n times, and checks the status of each response.
func getFingerprints(t *testing.T, h http.Handler, n, status int) {
	t.Helper()
	for range n {
		if rec, _ := getFingerprint(t, h); rec.Code != status {
			t.Errorf("status = %d, want %d", rec.Code, status)
		}
	}
}

// TestHandlerFingerprintFailure checks that a tasks directory which can't be read fails the
// requests, and is logged only when it becomes unreadable and when it recovers, as the page
// asks every few seconds.
func TestHandlerFingerprintFailure(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "alpha", "name: alpha\n")
	var logs bytes.Buffer
	h := serve.NewHandler(slog.New(slog.NewTextHandler(&logs, nil)), "", dir, nil, nil, nil, nil)
	moved := dir + ".moved"
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	getFingerprints(t, h, 3, http.StatusInternalServerError)
	if n := strings.Count(logs.String(), "level=ERROR"); n != 1 {
		t.Errorf("the failure was logged %d times, want 1: %s", n, logs.String())
	}
	if err := os.Rename(moved, dir); err != nil {
		t.Fatal(err)
	}
	getFingerprints(t, h, 2, http.StatusOK)
	if n := strings.Count(logs.String(), "can be read again"); n != 1 {
		t.Errorf("the recovery was logged %d times, want 1: %s", n, logs.String())
	}
	// The page logs its own failure on every request, as before.
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	logs.Reset()
	getIndex(h)
	getIndex(h)
	if n := strings.Count(logs.String(), `msg="read the tasks"`); n != 2 {
		t.Errorf("the failures of the page were logged %d times, want 2: %s", n, logs.String())
	}
}

var bodyAttrs = regexp.MustCompile(`<body data-instance="([^"]*)" data-fingerprint="([^"]*)" data-reload-interval="([^"]*)">`)

func TestHandlerPageReloadAttrs(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "alpha", "name: alpha\n")
	tests := []struct {
		name     string
		opts     []serve.HandlerOption
		interval string
	}{
		{name: "default", interval: "2000"},
		{name: "interval", opts: []serve.HandlerOption{serve.WithReloadInterval(500 * time.Millisecond)}, interval: "500"},
		{name: "off", opts: []serve.HandlerOption{serve.WithReloadInterval(0)}, interval: "0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil, nil, tt.opts...)
			m := bodyAttrs.FindStringSubmatch(getIndex(h).Body.String())
			if m == nil {
				t.Fatal("the page has no body with the attributes of the automatic update")
			}
			_, fp := getFingerprint(t, h)
			if diff := cmp.Diff([]string{fp.Instance, fp.Fingerprint, tt.interval}, m[1:]); diff != "" {
				t.Errorf("attributes (-want +got):\n%s", diff)
			}
			if fp.Instance == "" {
				t.Error("the instance is empty")
			}
		})
	}
}

func TestHandlerInstancePerHandler(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	_, a := getFingerprint(t, serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil, nil))
	_, b := getFingerprint(t, serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil, nil))
	if a.Instance == b.Instance {
		t.Errorf("two handlers have the same instance %q", a.Instance)
	}
}
