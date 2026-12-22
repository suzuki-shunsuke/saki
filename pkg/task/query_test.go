package task_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

func TestParseQuery(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		query string
		want  *task.Query
	}{
		{name: "blank", query: " \u3000\t", want: &task.Query{}},
		{
			name:  "words are lowercase and split by spaces including full-width spaces",
			query: " Herdr\u3000TAB ",
			want:  &task.Query{Words: []*task.Word{{Text: "herdr"}, {Text: "tab"}}},
		},
		{
			name:  "conditions and exclusions",
			query: "status:Done,agent-impl -tag:saki,,web",
			want: &task.Query{Conditions: []*task.Condition{
				{Key: "status", Values: []string{"done", "agent-impl"}},
				{Key: "tag", Exclude: true, Values: []string{"saki", "web"}},
			}},
		},
		{
			name:  "a condition without values is ignored",
			query: "tag: -repo: status:,",
			want:  &task.Query{},
		},
		{
			name:  "-word and an unknown key are words",
			query: "-tab foo:bar -foo:bar",
			want:  &task.Query{Words: []*task.Word{{Text: "-tab"}, {Text: "foo:bar"}, {Text: "-foo:bar"}}},
		},
		{
			name:  "a URL as the value of a condition",
			query: "pr:https://github.com/o/r/pull/1",
			want:  &task.Query{Conditions: []*task.Condition{{Key: "pr", Values: []string{"https://github.com/o/r/pull/1"}}}},
		},
		{
			name:  "URLs as words",
			query: "https://github.com/O/R/pull/1/files https://github.com/o/r/issues/2#issuecomment-3 https://github.com/o/r/tree/main https://example.com/o/r",
			want: &task.Query{Words: []*task.Word{
				{Text: "https://github.com/o/r/pull/1/files", Ref: "o/r#1"},
				{Text: "https://github.com/o/r/issues/2#issuecomment-3", Ref: "o/r#2"},
				{Text: "https://github.com/o/r/tree/main", Repo: "o/r"},
				{Text: "https://example.com/o/r"},
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, task.ParseQuery(tt.query)); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}

func TestQuery_MatchConditions(t *testing.T) {
	t.Parallel()
	tk := &task.Task{
		Name: "foo", Type: "implementation", Status: "Done", Assignees: []string{"octocat"},
		Parent: "p1", Tags: []string{"saki"},
		Repositories: []string{"https://github.com/o/r"},
		Issues:       []string{"https://github.com/o/r/issues/2"},
		PullRequests: []string{"https://github.com/o/r/pull/1"},
	}
	project := &task.Task{Name: "proj", Dir: "proj", Type: task.TypeProject}
	renamed := &task.Task{Name: "old", Dir: "new"}
	tests := []struct {
		name  string
		task  *task.Task
		query string
		want  bool
	}{
		{name: "no condition", task: tk, query: "foo", want: true},
		{name: "one of the values", task: tk, query: "status:agent-impl,done", want: true},
		{name: "no value", task: tk, query: "status:agent-impl", want: false},
		{name: "excluded", task: tk, query: "-tag:saki", want: false},
		{name: "not excluded", task: tk, query: "-tag:web", want: true},
		{name: "every condition", task: tk, query: "assignee:octocat parent:p2", want: false},
		{name: "repo by the short form", task: tk, query: "repo:o/r", want: true},
		{name: "pr by the URL", task: tk, query: "pr:https://github.com/o/r/pull/1", want: true},
		{name: "issue by the short form", task: tk, query: "issue:o/r#2", want: true},
		{name: "the parent", task: tk, query: "parent:p1", want: true},
		{name: "the task's own id", task: project, query: "parent:proj", want: true},
		{name: "the task's own id is the directory, not name", task: renamed, query: "parent:new", want: true},
		{name: "name isn't the task's own id", task: renamed, query: "parent:old", want: false},
		{name: "the task's own id excluded", task: project, query: "-parent:proj", want: false},
		{name: "empty type has no value", task: &task.Task{}, query: "-type:implementation", want: true},
		{name: "prefix", task: tk, query: "status:do*", want: true},
		{name: "prefix not matched", task: tk, query: "status:agent-*", want: false},
		{name: "prefix in upper case", task: tk, query: "STATUS:DO*", want: true},
		{name: "prefix or exact value", task: tk, query: "status:agent-*,done", want: true},
		{name: "prefix excluded", task: tk, query: "-tag:sa*", want: false},
		{name: "prefix not excluded", task: tk, query: "-tag:web-*", want: true},
		{name: "star alone matches any value", task: tk, query: "parent:*", want: true},
		{name: "star alone doesn't match the task's own id", task: project, query: "parent:*", want: false},
		{name: "star alone excludes no parent", task: project, query: "-parent:*", want: true},
		{name: "star alone without a value", task: &task.Task{}, query: "tag:*", want: false},
		{name: "star alone excludes no value", task: &task.Task{}, query: "-tag:*", want: true},
		{name: "star in the middle is a character", task: tk, query: "status:d*e", want: false},
		{name: "only the last star is removed", task: tk, query: "status:do**", want: false},
		{name: "repo by the prefix of the short form", task: tk, query: "repo:o/*", want: true},
		{name: "pr by the prefix of the URL", task: tk, query: "pr:https://github.com/o/r/*", want: true},
		{name: "the task's own id isn't matched by the prefix", task: project, query: "parent:pr*", want: false},
		{name: "the parent by the prefix", task: tk, query: "parent:p*", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := task.ParseQuery(tt.query).MatchConditions(task.SearchFields(tt.task)); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWord_MatchURL(t *testing.T) {
	t.Parallel()
	fields := task.SearchFields(&task.Task{
		Repositories: []string{"https://github.com/o/r"},
		PullRequests: []string{"https://github.com/o/r/pull/1"},
	})
	tests := []struct {
		word string
		want bool
	}{
		{word: "https://github.com/o/r/pull/1/files", want: true},
		// A pull request and an issue share the numbers of a repository.
		{word: "https://github.com/o/r/issues/1", want: true},
		{word: "https://github.com/o/r/pull/2", want: false},
		{word: "https://github.com/o/r/blob/main/README.md", want: true},
		{word: "https://github.com/o/other", want: false},
		{word: "o/r", want: false},
	}
	for _, tt := range tests {
		w := task.ParseQuery(tt.word).Words[0]
		if got := w.MatchURL(fields); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.word, got, tt.want)
		}
	}
}
