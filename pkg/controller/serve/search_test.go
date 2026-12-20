package serve_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
)

var (
	rowDirPattern   = regexp.MustCompile(`<tr data-dir="([^"]*)">`)
	searchAttrsPart = regexp.MustCompile(`data-query="([^"]*)" data-filtering="([^"]*)" data-total="([^"]*)">`)
)

// searchIndex gets the page for the query of the search box, and returns the directories of
// the rows in order and the attributes of the body telling the query, whether it filters, and
// the number of tasks.
func searchIndex(t *testing.T, h http.Handler, query string) ([]string, []string) {
	t.Helper()
	target := "/"
	if query != "" {
		target = "/?q=" + url.QueryEscape(query)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newRequest(target, "127.0.0.1:8080"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	ms := rowDirPattern.FindAllStringSubmatch(body, -1)
	dirs := make([]string, 0, len(ms))
	for _, m := range ms {
		dirs = append(dirs, m[1])
	}
	m := searchAttrsPart.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("the body has no attributes of the search")
	}
	return dirs, m[1:]
}

// writeSearchTask writes a task with task.yaml and the documents, all with the modification
// time, which orders the list.
func writeSearchTask(t *testing.T, tasksDir, dir, yaml string, docs map[string]string, mtime time.Time) {
	t.Helper()
	writeTask(t, tasksDir, dir, yaml)
	setMtime(t, filepath.Join(tasksDir, dir, "task.yaml"), mtime)
	for name, content := range docs {
		p := filepath.Join(tasksDir, dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		setMtime(t, p, mtime)
	}
}

func TestHandlerSearch(t *testing.T) {
	t.Parallel()
	dir := emptyTasksDir(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// The list is ordered by the update, the newest first: details, desc, name, none.
	writeSearchTask(t, dir, "name", "name: zebra name\nstatus: done\n", nil, base)
	writeSearchTask(t, dir, "desc", "name: desc\ndescription: a zebra\nstatus: doing\n", nil, base.Add(time.Hour))
	writeSearchTask(t, dir, "details", "name: details\nstatus: done\n",
		map[string]string{"details.md": "about the zebra\n"}, base.Add(2*time.Hour))
	writeSearchTask(t, dir, "none", "name: none\nstatus: doing\n", nil, base.Add(3*time.Hour))
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil)

	tests := []struct {
		name  string
		query string
		dirs  []string
		attrs []string
	}{
		{name: "no query", query: "", dirs: []string{"none", "details", "desc", "name"}, attrs: []string{"", "false", "4"}},
		{name: "blank", query: "  ", dirs: []string{"none", "details", "desc", "name"}, attrs: []string{"  ", "false", "4"}},
		{name: "condition without values", query: "tag:", dirs: []string{"none", "details", "desc", "name"}, attrs: []string{"tag:", "false", "4"}},
		// The name weighs more than the description, and the description more than details.md.
		{name: "relevance", query: "ZEBRA", dirs: []string{"name", "desc", "details"}, attrs: []string{"ZEBRA", "true", "4"}},
		// Without words, the order of the list is kept.
		{name: "condition", query: "status:done", dirs: []string{"details", "name"}, attrs: []string{"status:done", "true", "4"}},
		{name: "word and condition", query: "zebra -status:done", dirs: []string{"desc"}, attrs: []string{"zebra -status:done", "true", "4"}},
		{name: "no match", query: "giraffe", dirs: []string{}, attrs: []string{"giraffe", "true", "4"}},
		// The query is written escaped.
		{name: "escaped", query: `"<x>`, dirs: []string{}, attrs: []string{"&#34;&lt;x&gt;", "true", "4"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dirs, attrs := searchIndex(t, h, tt.query)
			if diff := cmp.Diff(tt.dirs, dirs); diff != "" {
				t.Errorf("rows (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.attrs, attrs); diff != "" {
				t.Errorf("attributes (-want +got):\n%s", diff)
			}
		})
	}
}

func TestHandlerSearchWarnsOnce(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("a file can't be made unreadable")
	}
	dir := emptyTasksDir(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	writeSearchTask(t, dir, "broken", "name: broken\nstatus: done\n", map[string]string{"details.md": "zebra\n"}, base)
	writeSearchTask(t, dir, "other", "name: other\nstatus: doing\n", nil, base)
	details := filepath.Join(dir, "broken", "details.md")
	chmod := func(mode os.FileMode) {
		t.Helper()
		if err := os.Chmod(details, mode); err != nil {
			t.Fatal(err)
		}
	}
	chmod(0)
	t.Cleanup(func() { _ = os.Chmod(details, 0o600) })
	var logs bytes.Buffer
	h := serve.NewHandler(slog.New(slog.NewTextHandler(&logs, nil)), "", dir, nil, nil, nil)
	warnings := func() int {
		return strings.Count(logs.String(), "the search skipped a document which couldn't be read")
	}

	searchIndex(t, h, "zebra")
	if got := warnings(); got != 1 {
		t.Fatalf("warnings after the first search = %d, want 1", got)
	}
	if !strings.Contains(logs.String(), "document=details.md") {
		t.Errorf("the warning doesn't tell the document: %s", logs.String())
	}
	// Searches which read the document again, or don't read it, don't warn again.
	searchIndex(t, h, "zebra")
	searchIndex(t, h, "status:done")
	searchIndex(t, h, "")
	searchIndex(t, h, "zebra -status:done")
	searchIndex(t, h, "zebra")
	if got := warnings(); got != 1 {
		t.Fatalf("warnings after searching again = %d, want 1", got)
	}
	// Once the document is read, it's warned again when it becomes unreadable.
	chmod(0o600)
	searchIndex(t, h, "zebra")
	chmod(0)
	searchIndex(t, h, "zebra")
	if got := warnings(); got != 2 {
		t.Fatalf("warnings after the document became unreadable again = %d, want 2", got)
	}
}
