package serve_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// writeDoc writes a document of the task dir.
func writeDoc(t *testing.T, tasksDir, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(tasksDir, dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// docsTasksDir writes the tasks of the tests of the documents.
func docsTasksDir(t *testing.T) string {
	t.Helper()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "full", "name: Full task\nparent_session: abc\n")
	writeDoc(t, dir, "full", "README.md", "# Full\n\nSee [details](details.md).\n")
	writeDoc(t, dir, "full", "full.md", "# old\n")
	writeDoc(t, dir, "full", "details.md", "# Details\n")
	writeDoc(t, dir, "full", "pr-explanation.md", "# PR\n")
	writeDoc(t, dir, "full", "notes.md", "# Notes\n")
	writeDoc(t, dir, "full", "page.html", "<!DOCTYPE html>\n<h1>Page</h1>\n")
	writeDoc(t, dir, "full", "data.json", "{}\n")
	if err := os.Mkdir(filepath.Join(dir, "full", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, dir, "full", "sub/a b.md", "[notes](../notes.md) [old](../../old/old.md)\n")
	writeTask(t, dir, "old", "")
	writeDoc(t, dir, "old", "old.md", "# Old\n")
	writeDoc(t, dir, "old", "pr-explanation.md", "# PR\n")
	writeTask(t, dir, "review", "type: pr-review\n")
	writeDoc(t, dir, "review", "review.md", "# Review\n")
	writeDoc(t, dir, "review", "review.md~", "# backup\n")
	writeTask(t, dir, "empty", "name: Empty\n")
	writeTask(t, dir, "status", "status: pending\nstatus_detail: 'wait for [old](../old/old.md) <b>x</b>'\n")
	const prs = "pull_requests:\n  - https://github.com/o/r/pull/1\n  - https://github.com/O/R/pull/1/files\n  - https://example.com/x\n  - https://github.com/o/r/pull/2#issuecomment-1\n"
	writeTask(t, dir, "prs", "name: prs\n"+prs)
	writeTask(t, dir, "review_prs", "name: review_prs\ntype: pr-review\n"+prs)
	writeTask(t, dir, "broken", "name: [\n")
	writeDoc(t, dir, "broken", "broken.md", "# Broken\n")
	return dir
}

type docsPR struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type docsBody struct {
	Instance         string   `json:"instance"`
	Fingerprint      string   `json:"fingerprint"`
	Name             string   `json:"name"`
	Docs             []string `json:"docs"`
	HasParentSession bool     `json:"has_parent_session"`
	PullRequests     []docsPR `json:"pull_requests"`
	Status           string   `json:"status"`
	StatusDetail     string   `json:"status_detail"`
	Message          string   `json:"message"`
}

func getPath(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newRequest(path, "127.0.0.1:8080"))
	return rec
}

func TestServeDocs(t *testing.T) {
	t.Parallel()
	dir := docsTasksDir(t)
	fp, err := task.Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil, serve.WithInstance("abc"))
	tests := []struct {
		name   string
		dir    string
		status int
		want   *docsBody
	}{
		{name: "the main document first", dir: "full", status: http.StatusOK, want: &docsBody{Name: "Full task", Docs: []string{"README.md", "details.md", "pr-explanation.md", "full.md", "notes.md", "page.html", "sub/a b.md"}, HasParentSession: true}},
		{name: "no README.md, and the directory as the name", dir: "old", status: http.StatusOK, want: &docsBody{Name: "old", Docs: []string{"pr-explanation.md", "old.md"}}},
		{name: "review.md is like any other document", dir: "review", status: http.StatusOK, want: &docsBody{Name: "review", Docs: []string{"review.md"}}},
		{name: "no document", dir: "empty", status: http.StatusOK, want: &docsBody{Name: "Empty", Docs: []string{}}},
		{name: "status and status_detail", dir: "status", status: http.StatusOK, want: &docsBody{
			Name: "status", Docs: []string{}, Status: "pending",
			StatusDetail: `<p>wait for <a href="/?doc=old.md&amp;task=old" data-task="old" data-doc="old.md">old</a> &lt;b&gt;x&lt;/b&gt;</p>` + "\n",
		}},
		{name: "the pull requests on GitHub, each once", dir: "prs", status: http.StatusOK, want: &docsBody{Name: "prs", Docs: []string{}, PullRequests: []docsPR{
			{Label: "o/r#1", URL: "https://github.com/o/r/pull/1"}, {Label: "o/r#2", URL: "https://github.com/o/r/pull/2"},
		}}},
		{name: "no pull request for a review of pr-review", dir: "review_prs", status: http.StatusOK, want: &docsBody{Name: "review_prs", Docs: []string{}}},
		{name: "unknown task", dir: "unknown", status: http.StatusNotFound, want: &docsBody{Docs: []string{}, Message: "unknown isn't found"}},
		{name: "a path isn't a task", dir: "..%2Ffull", status: http.StatusNotFound, want: &docsBody{Docs: []string{}, Message: "../full isn't found"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := getPath(h, "/tasks/"+tt.dir+"/docs")
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.status, rec.Body)
			}
			got := &docsBody{}
			if err := json.Unmarshal(rec.Body.Bytes(), got); err != nil {
				t.Fatal(err)
			}
			tt.want.Instance = "abc"
			tt.want.Fingerprint = fp
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}

func TestServeDocsBrokenTask(t *testing.T) {
	t.Parallel()
	dir := docsTasksDir(t)
	fp, err := task.Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil, serve.WithInstance("abc"))
	// A broken task.yaml isn't a task which doesn't exist.
	{
		rec := getPath(h, "/tasks/broken/docs")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body)
		}
		got := &docsBody{}
		if err := json.Unmarshal(rec.Body.Bytes(), got); err != nil {
			t.Fatal(err)
		}
		if got.Instance != "abc" || got.Fingerprint != fp || !strings.HasPrefix(got.Message, "failed to read task.yaml: ") {
			t.Errorf("unexpected body: %+v", got)
		}
	}
}

func TestServeDoc(t *testing.T) { //nolint:funlen // one case per row
	t.Parallel()
	dir := docsTasksDir(t)
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil)
	tests := []struct {
		name   string
		path   string
		status int
		body   string
	}{
		{
			name:   "rendered",
			path:   "/tasks/full/docs/README.md",
			status: http.StatusOK,
			body:   "<h1>Full</h1>\n<p>See <a href=\"/?doc=details.md&amp;task=full\" data-task=\"full\" data-doc=\"details.md\">details</a>.</p>\n",
		},
		{name: "another document", path: "/tasks/full/docs/details.md", status: http.StatusOK, body: "<h1>Details</h1>\n"},
		{name: "a document named after the task", path: "/tasks/full/docs/full.md", status: http.StatusOK, body: "<h1>old</h1>\n"},
		{name: "a document of another name", path: "/tasks/full/docs/notes.md", status: http.StatusOK, body: "<h1>Notes</h1>\n"},
		{
			name:   "a document in a sub directory",
			path:   "/tasks/full/docs/sub/a%20b.md",
			status: http.StatusOK,
			body: "<p><a href=\"/?doc=notes.md&amp;task=full\" data-task=\"full\" data-doc=\"notes.md\">notes</a> " +
				"<a href=\"/?doc=old.md&amp;task=old\" data-task=\"old\" data-doc=\"old.md\">old</a></p>\n",
		},
		{name: "a missing document", path: "/tasks/full/docs/missing.md", status: http.StatusNotFound},
		{name: "a directory isn't a document", path: "/tasks/full/docs/sub", status: http.StatusNotFound},
		{name: "no document name", path: "/tasks/full/docs/", status: http.StatusNotFound},
		{name: "another file isn't a document", path: "/tasks/full/docs/data.json", status: http.StatusNotFound},
		{name: "a document of another task isn't one of this", path: "/tasks/full/docs/..%2Fold%2Fold.md", status: http.StatusNotFound},
		{name: "task.yaml isn't a document", path: "/tasks/full/docs/task.yaml", status: http.StatusNotFound},
		{name: "a backup isn't a document", path: "/tasks/review/docs/review.md~", status: http.StatusNotFound},
		{name: "a path isn't a document", path: "/tasks/full/docs/..%2Ffull%2FREADME.md", status: http.StatusNotFound},
		{name: "unknown task", path: "/tasks/unknown/docs/details.md", status: http.StatusNotFound},
		{name: "broken task.yaml", path: "/tasks/broken/docs/broken.md", status: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := getPath(h, tt.path)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.status, rec.Body)
			}
			if tt.status != http.StatusOK {
				return
			}
			if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q", got)
			}
			if diff := cmp.Diff(tt.body, rec.Body.String()); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}

	t.Run("another host is rejected", func(t *testing.T) {
		t.Parallel()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newRequest("/tasks/full/docs/full.md", "evil.example.com"))
		if rec.Code != http.StatusForbidden {
			t.Errorf("status = %d, want 403", rec.Code)
		}
	})
}

func TestServeDocHTML(t *testing.T) {
	t.Parallel()
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", docsTasksDir(t), nil, nil, nil)
	rec := getPath(h, "/tasks/full/docs/page.html")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
	}
	want := map[string]string{
		"Content-Type":  "text/html; charset=utf-8",
		"Cache-Control": "no-store",
		// Without allow-same-origin, the scripts of the document can't use saki serve.
		"Content-Security-Policy": "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox",
	}
	for k, v := range want {
		if diff := cmp.Diff(v, rec.Header().Get(k)); diff != "" {
			t.Errorf("%s (-want +got):\n%s", k, diff)
		}
	}
	rest, ok := strings.CutPrefix(rec.Body.String(), "<!DOCTYPE html>\n<h1>Page</h1>\n\n<script>\n")
	if !ok {
		t.Fatalf("the document isn't returned as it is: %s", rec.Body)
	}
	// The only end tag is the one closing the script, so that the script isn't cut.
	if i := strings.Index(rest, "</script>"); i != len(rest)-len("</script>\n") {
		t.Errorf("the script is cut: %s", rest)
	}
}
