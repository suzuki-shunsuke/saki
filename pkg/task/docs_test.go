package task_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

func TestDocuments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		files []string
		task  *task.Task
		want  []string
	}{
		{name: "every document", files: []string{"foo.md", "README.md", "details.md", "pr-explanation.md", "notes.md"}, task: &task.Task{Dir: "foo"}, want: []string{"foo.md", "details.md", "pr-explanation.md"}},
		{name: "README.md of an old task", files: []string{"README.md", "pr-explanation.md"}, task: &task.Task{Dir: "foo"}, want: []string{"README.md", "pr-explanation.md"}},
		{name: "review.md of pr-review", files: []string{"foo.md", "review.md"}, task: &task.Task{Dir: "foo", Type: task.TypePRReview}, want: []string{"review.md"}},
		{name: "none", task: &task.Task{Dir: "foo"}, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			for _, f := range tt.files {
				if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil { //nolint:gosec
					t.Fatal(err)
				}
			}
			if diff := cmp.Diff(tt.want, task.Documents(dir, tt.task)); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}

func TestAllDocuments(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, f := range []string{
		"foo.md", "README.md", "pr-explanation.md", "pr-explanation.html", "b.markdown", "a.HTM", "Z.MD",
		"sub/deep/x.md", "sub/details.md", ".hidden.md", ".git/x.md", "old.md~", "task.yaml", "data.json", "md",
	} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil { //nolint:gosec
			t.Fatal(err)
		}
	}
	// A link of one of the names Documents returns is listed, and so is the file it points to.
	for name, target := range map[string]string{"details.md": "Z.MD", "link.md": "foo.md"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"foo.md", "details.md", "pr-explanation.md",
		"README.md", "Z.MD", "a.HTM", "b.markdown", "pr-explanation.html", "sub/deep/x.md", "sub/details.md",
	}
	if diff := cmp.Diff(want, task.AllDocuments(dir, &task.Task{Dir: "foo"})); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func TestAllDocumentsCase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Readme.md"), nil, 0o644); err != nil { //nolint:gosec
		t.Fatal(err)
	}
	// It's listed once, also on a case-insensitive file system, where it's found as README.md.
	if got := task.AllDocuments(dir, &task.Task{Dir: "foo"}); len(got) != 1 {
		t.Errorf("got %v, want one document", got)
	}
}
