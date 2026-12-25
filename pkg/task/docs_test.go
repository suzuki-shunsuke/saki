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
		want  []string
	}{
		{name: "every document", files: []string{"foo.md", "README.md", "details.md", "pr-explanation.md", "notes.md"}, want: []string{"README.md", "details.md", "pr-explanation.md"}},
		{
			name:  "PR Explanations named after their pull requests",
			files: []string{"pr-explanation-o-r-2.md", "pr-explanation-o-r-1.md", "pr-explanation.md", "README.md", "pr-explanation-o-r-1.html", "my-pr-explanation-o-r-1.md"},
			want:  []string{"README.md", "pr-explanation.md", "pr-explanation-o-r-1.md", "pr-explanation-o-r-2.md"},
		},
		{name: "no README.md", files: []string{"foo.md", "review.md", "details.md"}, want: []string{"details.md"}},
		{name: "none", want: []string{}},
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
			if diff := cmp.Diff(tt.want, task.Documents(dir)); diff != "" {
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
		"README.md", "details.md", "pr-explanation.md",
		"Z.MD", "a.HTM", "b.markdown", "foo.md", "pr-explanation.html", "sub/deep/x.md", "sub/details.md",
	}
	if diff := cmp.Diff(want, task.AllDocuments(dir)); diff != "" {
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
	if got := task.AllDocuments(dir); len(got) != 1 {
		t.Errorf("got %v, want one document", got)
	}
}
