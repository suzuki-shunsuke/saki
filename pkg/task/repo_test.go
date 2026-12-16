package task_test

import (
	"path/filepath"
	"testing"

	"github.com/suzuki-shunsuke/saki/pkg/task"
)

func TestTaskRepo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		task  *task.Task
		owner string
		repo  string
	}{
		{name: "the first repository", task: &task.Task{Repositories: []string{"https://github.com/aquaproj/ar2", "https://github.com/aquaproj/aqua"}}, owner: "aquaproj", repo: "ar2"},
		{name: "trailing .git and slash", task: &task.Task{Repositories: []string{"https://github.com/aquaproj/ar2.git/"}}, owner: "aquaproj", repo: "ar2"},
		{name: "dots", task: &task.Task{Repositories: []string{"https://github.com/aquaproj/.github"}}, owner: "aquaproj", repo: ".github"},
		{name: "no repository", task: &task.Task{}},
		{name: "not GitHub", task: &task.Task{Repositories: []string{"https://gitlab.com/aquaproj/ar2", "https://github.com/aquaproj/aqua"}}},
		{name: "a path below the repository", task: &task.Task{Repositories: []string{"https://github.com/aquaproj/ar2/pull/1"}}},
		{name: "parent directory", task: &task.Task{Repositories: []string{"https://github.com/aquaproj/.."}}},
		{
			// A review goes to the repository of the first URL of a pull request.
			name:  "review",
			task:  &task.Task{Type: task.TypePRReview, Repositories: []string{"https://github.com/aquaproj/ar2"}, PullRequests: []string{"https://github.com/o/r/issues/1", "https://github.com/O/R/pull/2/files"}},
			owner: "O", repo: "R",
		},
		{
			name:  "review without a pull request",
			task:  &task.Task{Type: task.TypePRReview, Repositories: []string{"https://github.com/aquaproj/ar2"}},
			owner: "aquaproj", repo: "ar2",
		},
		{
			// The pull requests of a task other than a review aren't looked at.
			name:  "implementation with a pull request",
			task:  &task.Task{Type: "implementation", Repositories: []string{"https://github.com/aquaproj/ar2"}, PullRequests: []string{"https://github.com/o/r/pull/2"}},
			owner: "aquaproj", repo: "ar2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			owner, repo, ok := tt.task.Repo()
			if owner != tt.owner || repo != tt.repo || ok != (tt.repo != "") {
				t.Errorf("Repo() = %q, %q, %v, want %q, %q", owner, repo, ok, tt.owner, tt.repo)
			}
		})
	}
}

func TestReadTask(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tasks", "foo")
	writeFile(t, filepath.Join(dir, "task.yaml"), "name: foo\nrepositories:\n  - https://github.com/aquaproj/ar2\n")
	got, err := task.ReadTask(dir + "/")
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != "foo" || len(got.Repositories) != 1 {
		t.Errorf("ReadTask() = %+v", got)
	}
	if _, err := task.ReadTask(filepath.Join(filepath.Dir(dir), "bar")); err == nil {
		t.Error("ReadTask() of a missing task should fail")
	}
}
