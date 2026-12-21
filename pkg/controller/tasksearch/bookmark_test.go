package tasksearch_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/bookmark"
	"github.com/suzuki-shunsuke/saki/pkg/controller/tasksearch"
)

func TestSearch_bookmark(t *testing.T) {
	t.Parallel()
	tasksDir := setup(t)
	path := filepath.Join(t.TempDir(), "bookmarks.yaml")
	store := bookmark.NewStore(path)
	for _, id := range []string{"herdr_tab", "other"} {
		if _, err := store.Set(tasksDir, id, true); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{name: "bookmarked", query: "bookmark:true", want: []string{"other", "herdr_tab"}},
		{name: "not bookmarked", query: "bookmark:false", want: []string{"pane_once", "pane_many", "tab_label"}},
		{name: "excluded", query: "-bookmark:true", want: []string{"pane_once", "pane_many", "tab_label"}},
		{name: "case and a word", query: "herdr BOOKMARK:TRUE", want: []string{"herdr_tab"}},
		{name: "unknown value", query: "bookmark:yes", want: []string{}},
		{name: "excluded unknown value", query: "-bookmark:yes", want: []string{"other", "pane_once", "pane_many", "tab_label", "herdr_tab"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, _, err := search(t, &tasksearch.Input{TasksDir: tasksDir, Query: tt.query, BookmarkPath: path})
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, r := range out.Tasks {
				got = append(got, r.ID)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}

func TestSearch_bookmarkFile(t *testing.T) {
	t.Parallel()
	tasksDir := setup(t)
	errLocate := errors.New("no home")
	// Without a bookmark: condition, the file isn't read.
	if _, _, err := search(t, &tasksearch.Input{TasksDir: tasksDir, Query: "status:done", BookmarkPathErr: errLocate}); err != nil {
		t.Errorf("without bookmark: %v", err)
	}
	if _, _, err := search(t, &tasksearch.Input{TasksDir: tasksDir, Query: "bookmark:true", BookmarkPathErr: errLocate}); !errors.Is(err, errLocate) {
		t.Errorf("the path can't be located: %v", err)
	}
	// A missing file has no bookmark.
	out, _, err := search(t, &tasksearch.Input{TasksDir: tasksDir, Query: "bookmark:true", BookmarkPath: filepath.Join(t.TempDir(), "none.yaml")})
	if err != nil {
		t.Fatal(err)
	}
	if out.Total != 0 {
		t.Errorf("total %d, want 0", out.Total)
	}
}
