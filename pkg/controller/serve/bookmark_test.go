package serve_test

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
)

type bookmarkOption struct {
	Dir  string `json:"dir"`
	Name string `json:"name"`
}

type bookmarkResult struct {
	Bookmarked bool             `json:"bookmarked"`
	Bookmarks  []bookmarkOption `json:"bookmarks"`
	Message    string           `json:"message"`
}

// bookmarkTasks writes the tasks alpha (named "Zeta"), beta (named "alpha"), gamma (without a
// name), z-foo (named "Foo"), and a-foo (named "foo"), and returns the tasks directory and the path of the bookmark file.
func bookmarkTasks(t *testing.T) (string, string) {
	t.Helper()
	dir := emptyTasksDir(t)
	writeTask(t, dir, "alpha", "name: Zeta\n")
	writeTask(t, dir, "beta", "name: alpha\n")
	writeTask(t, dir, "gamma", "description: no name\n")
	// The same names but for case are ordered by the directory name.
	writeTask(t, dir, "z-foo", "name: Foo\n")
	writeTask(t, dir, "a-foo", "name: foo\n")
	return dir, filepath.Join(t.TempDir(), "data", "bookmarks.yaml")
}

func newBookmarkHandler(dir, path string, pathErr error) http.Handler {
	return serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil,
		serve.WithInstance("abc"), serve.WithBookmarks(path, pathErr))
}

func postBookmark(t *testing.T, h http.Handler, body string) (int, *bookmarkResult) {
	t.Helper()
	rec := postFocusPath(t, h, "/bookmark", body, "application/json", "")
	res := &bookmarkResult{}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), res); err != nil {
			t.Fatalf("parse %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, res
}

var (
	bookmarkButtonPattern = regexp.MustCompile(`<tr data-dir="([^"]+)"><td data-col="name"><button type="button" class="bookmark-button" aria-pressed="(true|false)"`)
	bookmarkOptionPattern = regexp.MustCompile(`<option value="([^"]+)">([^<]*)</option>`)
	fingerprintPattern    = regexp.MustCompile(`data-fingerprint="([^"]*)"`)
)

// indexBookmarks returns the bookmark state of each row, the choices of the dropdown of the
// bookmarks, and the fingerprint of the page.
func indexBookmarks(t *testing.T, h http.Handler, query string) (map[string]string, []bookmarkOption, string) {
	t.Helper()
	target := "/"
	if query != "" {
		target += "?q=" + query
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newRequest(target, "127.0.0.1:8080"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	rows := map[string]string{}
	for _, m := range bookmarkButtonPattern.FindAllStringSubmatch(body, -1) {
		rows[m[1]] = m[2]
	}
	start := strings.Index(body, `<select id="bookmarks"`)
	end := strings.Index(body[start:], "</select>")
	ms := bookmarkOptionPattern.FindAllStringSubmatch(body[start:start+end], -1)
	opts := make([]bookmarkOption, 0, len(ms))
	for _, m := range ms {
		opts = append(opts, bookmarkOption{Dir: m[1], Name: m[2]})
	}
	return rows, opts, fingerprintPattern.FindStringSubmatch(body)[1]
}

func bookmarkFingerprint(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newRequest("/fingerprint", "127.0.0.1:8080"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := struct {
		Fingerprint string `json:"fingerprint"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Fingerprint
}

type docsBookmark struct {
	Fingerprint string `json:"fingerprint"`
	Bookmarks   bool   `json:"bookmarks"`
	Bookmarked  bool   `json:"bookmarked"`
}

func getDocsBookmark(t *testing.T, h http.Handler, dir string) *docsBookmark {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newRequest("/tasks/"+dir+"/docs", "127.0.0.1:8080"))
	body := &docsBookmark{}
	if err := json.Unmarshal(rec.Body.Bytes(), body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestHandlerBookmark(t *testing.T) { //nolint:funlen,cyclop,gocognit,gocyclo // one scenario
	t.Parallel()
	dir, path := bookmarkTasks(t)
	h := newBookmarkHandler(dir, path, nil)

	rows, opts, fp0 := indexBookmarks(t, h, "")
	if diff := cmp.Diff(map[string]string{"a-foo": "false", "alpha": "false", "beta": "false", "gamma": "false", "z-foo": "false"}, rows); diff != "" {
		t.Errorf("rows (-want +got):\n%s", diff)
	}
	if len(opts) != 0 {
		t.Errorf("options %v", opts)
	}

	for _, d := range []string{"alpha", "gamma", "beta", "z-foo", "a-foo"} {
		code, res := postBookmark(t, h, `{"task":"`+d+`","bookmarked":true}`)
		if code != http.StatusOK || !res.Bookmarked {
			t.Fatalf("bookmark %s: %d %+v", d, code, res)
		}
	}
	// The same request again keeps the bookmark.
	code, res := postBookmark(t, h, `{"task":"alpha","bookmarked":true}`)
	if code != http.StatusOK || !res.Bookmarked {
		t.Fatalf("bookmark again: %d %+v", code, res)
	}
	// Ordered by the name shown ignoring case, then by the directory name; gamma shows its
	// directory name.
	wantOpts := []bookmarkOption{{Dir: "beta", Name: "alpha"}, {Dir: "a-foo", Name: "foo"}, {Dir: "z-foo", Name: "Foo"}, {Dir: "gamma", Name: "gamma"}, {Dir: "alpha", Name: "Zeta"}}
	if diff := cmp.Diff(wantOpts, res.Bookmarks); diff != "" {
		t.Errorf("response options (-want +got):\n%s", diff)
	}
	for _, d := range []string{"z-foo", "a-foo"} {
		if code, res := postBookmark(t, h, `{"task":"`+d+`","bookmarked":false}`); code != http.StatusOK || res.Bookmarked {
			t.Fatalf("remove %s: %d %+v", d, code, res)
		}
	}
	code, res = postBookmark(t, h, `{"task":"alpha","bookmarked":true}`)
	if code != http.StatusOK {
		t.Fatalf("bookmark alpha: %d %+v", code, res)
	}
	wantOpts = []bookmarkOption{{Dir: "beta", Name: "alpha"}, {Dir: "gamma", Name: "gamma"}, {Dir: "alpha", Name: "Zeta"}}
	if diff := cmp.Diff(wantOpts, res.Bookmarks); diff != "" {
		t.Errorf("response options (-want +got):\n%s", diff)
	}

	code, res = postBookmark(t, h, `{"task":"gamma","bookmarked":false}`)
	if code != http.StatusOK || res.Bookmarked {
		t.Fatalf("remove: %d %+v", code, res)
	}

	rows, opts, fp1 := indexBookmarks(t, h, "")
	if diff := cmp.Diff(map[string]string{"a-foo": "false", "alpha": "true", "beta": "true", "gamma": "false", "z-foo": "false"}, rows); diff != "" {
		t.Errorf("rows (-want +got):\n%s", diff)
	}
	wantOpts = []bookmarkOption{{Dir: "beta", Name: "alpha"}, {Dir: "alpha", Name: "Zeta"}}
	if diff := cmp.Diff(wantOpts, opts); diff != "" {
		t.Errorf("options (-want +got):\n%s", diff)
	}
	if fp1 == fp0 {
		t.Error("the fingerprint of the page didn't change")
	}
	if got := bookmarkFingerprint(t, h); got != fp1 {
		t.Errorf("GET /fingerprint = %s, want the page's %s", got, fp1)
	}
	docs := getDocsBookmark(t, h, "alpha")
	if !docs.Bookmarks || !docs.Bookmarked || docs.Fingerprint != fp1 {
		t.Errorf("docs of alpha: %+v, want bookmarked with the fingerprint %s", docs, fp1)
	}
	if docs := getDocsBookmark(t, h, "gamma"); !docs.Bookmarks || docs.Bookmarked {
		t.Errorf("docs of gamma: %+v", docs)
	}

	// The dropdown has every bookmark whatever the query, and bookmark: filters the rows.
	rows, opts, _ = indexBookmarks(t, h, "bookmark:false")
	if diff := cmp.Diff(map[string]string{"a-foo": "false", "gamma": "false", "z-foo": "false"}, rows); diff != "" {
		t.Errorf("bookmark:false rows (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantOpts, opts); diff != "" {
		t.Errorf("bookmark:false options (-want +got):\n%s", diff)
	}

	// The bookmark of a task which no longer exists is kept, but not shown.
	if err := os.RemoveAll(filepath.Join(dir, "beta")); err != nil {
		t.Fatal(err)
	}
	_, opts, _ = indexBookmarks(t, h, "")
	if diff := cmp.Diff([]bookmarkOption{{Dir: "alpha", Name: "Zeta"}}, opts); diff != "" {
		t.Errorf("options after removing beta (-want +got):\n%s", diff)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "beta") {
		t.Errorf("the bookmark of beta was removed from the file:\n%s", b)
	}
}

func TestHandlerBookmarkRequests(t *testing.T) {
	t.Parallel()
	dir, path := bookmarkTasks(t)
	h := newBookmarkHandler(dir, path, nil)
	tests := []struct {
		name        string
		body        string
		contentType string
		origin      string
		want        int
	}{
		{name: "another site", body: `{"task":"alpha","bookmarked":true}`, contentType: "application/json", origin: "https://example.com", want: http.StatusForbidden},
		{name: "a sandboxed document", body: `{"task":"alpha","bookmarked":true}`, contentType: "application/json", origin: "null", want: http.StatusForbidden},
		{name: "not JSON", body: `{"task":"alpha","bookmarked":true}`, contentType: "text/plain", want: http.StatusForbidden},
		{name: "no state", body: `{"task":"alpha"}`, contentType: "application/json", want: http.StatusBadRequest},
		{name: "no task", body: `{"bookmarked":true}`, contentType: "application/json", want: http.StatusBadRequest},
		{name: "broken", body: `{`, contentType: "application/json", want: http.StatusBadRequest},
		{name: "not found", body: `{"task":"../alpha","bookmarked":true}`, contentType: "application/json", want: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := postFocusPath(t, h, "/bookmark", tt.body, tt.contentType, tt.origin)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the bookmark file was written: %v", err)
	}
}

func TestHandlerBookmarkUnusable(t *testing.T) { //nolint:cyclop // one scenario per case
	t.Parallel()
	dir, path := bookmarkTasks(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	broken := "tasks_dirs: [\n"
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]http.Handler{
		"broken file":     newBookmarkHandler(dir, path, nil),
		"no path located": newBookmarkHandler(dir, "", errors.New("no home")),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rec := getIndex(h)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			if want := `<span id="bookmark-status" role="status">Can't read the bookmark file</span>`; !strings.Contains(rec.Body.String(), strings.ReplaceAll(want, "'", "&#39;")) {
				t.Errorf("the page doesn't say the file can't be read:\n%s", rec.Body.String())
			}
			rows, _, _ := indexBookmarks(t, h, "")
			if diff := cmp.Diff(map[string]string{"a-foo": "false", "alpha": "false", "beta": "false", "gamma": "false", "z-foo": "false"}, rows); diff != "" {
				t.Errorf("rows (-want +got):\n%s", diff)
			}
			bookmarkFingerprint(t, h)
			code, res := postBookmark(t, h, `{"task":"alpha","bookmarked":true}`)
			if code != http.StatusInternalServerError || res.Message == "" {
				t.Errorf("POST: %d %+v", code, res)
			}
		})
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != broken {
		t.Errorf("the broken file was overwritten: %q", b)
	}
}

func TestHandlerBookmarksOff(t *testing.T) {
	t.Parallel()
	dir, _ := bookmarkTasks(t)
	h := serve.NewHandler(slog.New(slog.DiscardHandler), "", dir, nil, nil, nil)
	body := getIndex(h).Body.String()
	for _, s := range []string{`<button type="button" class="bookmark-button"`, `<span id="bookmark-status" role="status">`} {
		if strings.Contains(body, s) {
			t.Errorf("the page has %s", s)
		}
	}
	if !strings.Contains(body, `<div id="bookmarks-box" class="hidden">`) {
		t.Error("the dropdown of the bookmarks isn't hidden")
	}
	if docs := getDocsBookmark(t, h, "alpha"); docs.Bookmarks {
		t.Errorf("docs: %+v", docs)
	}
	if code, _ := postBookmark(t, h, `{"task":"alpha","bookmarked":true}`); code != http.StatusNotFound {
		t.Errorf("POST: %d", code)
	}
}
