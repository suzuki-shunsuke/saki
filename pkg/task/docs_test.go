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
