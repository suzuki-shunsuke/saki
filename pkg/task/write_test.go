package task_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// writeTaskYAML writes content as the task.yaml of a new task directory and returns the
// directory.
func writeTaskYAML(t *testing.T, content string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "foo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, task.FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readTaskYAML(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, task.FileName))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const templateYAML = `name: foo
description: 'Fix X: when Y'
type: implementation # implementation, investigation, project
# backlog - not started this week
# todo - doing this week but not started
status: todo # backlog, todo, doing
tags: []
assignees: [] # GitHub logins
session: "" # <session id>
parent: ""
derived_from: ""
derived_tasks: []
repositories: [a, b] # repos
issues:
  - https://example.com/1
  # an issue to add later
  - https://example.com/2
pull_requests: []
# the end of the file
`

func TestFile_Write(t *testing.T) { //nolint:funlen
	t.Parallel()
	tests := []struct {
		name   string
		src    string
		update func(tk *task.Task) []string
		want   string
	}{
		{
			name: "a scalar keeps its comment and the comments before the next key",
			src:  templateYAML,
			update: func(tk *task.Task) []string {
				tk.Type = "project"
				return []string{task.KeyType}
			},
			want: `name: foo
description: 'Fix X: when Y'
type: "project" # implementation, investigation, project
# backlog - not started this week
# todo - doing this week but not started
status: todo # backlog, todo, doing
tags: []
assignees: [] # GitHub logins
session: "" # <session id>
parent: ""
derived_from: ""
derived_tasks: []
repositories: [a, b] # repos
issues:
  - https://example.com/1
  # an issue to add later
  - https://example.com/2
pull_requests: []
# the end of the file
`,
		},
		{
			name: "values needing quotes",
			src:  templateYAML,
			update: func(tk *task.Task) []string {
				tk.Description = `? x: "y" # z \ .inf`
				tk.Parent = ".inf"
				return []string{task.KeyDescription, task.KeyParent}
			},
			want: `name: foo
description: "? x: \"y\" # z \\ .inf"
type: implementation # implementation, investigation, project
# backlog - not started this week
# todo - doing this week but not started
status: todo # backlog, todo, doing
tags: []
assignees: [] # GitHub logins
session: "" # <session id>
parent: ".inf"
derived_from: ""
derived_tasks: []
repositories: [a, b] # repos
issues:
  - https://example.com/1
  # an issue to add later
  - https://example.com/2
pull_requests: []
# the end of the file
`,
		},
		{
			name: "lists become block sequences, and an empty one becomes []",
			src:  templateYAML,
			update: func(tk *task.Task) []string {
				tk.Assignees = []string{"octocat"}
				tk.Repositories = append(tk.Repositories, "c")
				tk.Issues = nil
				tk.PullRequests = []string{"https://example.com/pull/1"}
				return []string{task.KeyAssignees, task.KeyRepositories, task.KeyIssues, task.KeyPullRequests}
			},
			want: `name: foo
description: 'Fix X: when Y'
type: implementation # implementation, investigation, project
# backlog - not started this week
# todo - doing this week but not started
status: todo # backlog, todo, doing
tags: []
assignees: # GitHub logins
  - "octocat"
session: "" # <session id>
parent: ""
derived_from: ""
derived_tasks: []
repositories: # repos
  - "a"
  - "b"
  - "c"
issues: []
pull_requests:
  - "https://example.com/pull/1"
# the end of the file
`,
		},
		{
			name: "the old claude_sessions is kept as is, and a missing parent_session is added",
			src: `name: foo
claude_sessions:
  - id: a
    description: |
      line 1
      line 2
session: ""
status: doing
`,
			update: func(tk *task.Task) []string {
				tk.Session = "b"
				tk.ParentSession = "c"
				return []string{task.KeySession, task.KeyParentSession}
			},
			want: `name: foo
claude_sessions:
  - id: a
    description: |
      line 1
      line 2
session: "b"
status: doing
parent_session: "c"
`,
		},
		{
			name: "a block list with a comment at the key's line is updated again",
			src: `name: foo
pull_requests: # PRs
  - "a"
`,
			update: func(tk *task.Task) []string {
				tk.PullRequests = []string{"a", "b"}
				return []string{task.KeyPullRequests}
			},
			want: `name: foo
pull_requests: # PRs
  - "a"
  - "b"
`,
		},
		{
			name: "a multi-line scalar",
			src: `description: "a
  b"
status: doing
`,
			update: func(tk *task.Task) []string {
				tk.Description = "c"
				return []string{task.KeyDescription}
			},
			want: `description: "c"
status: doing
`,
		},
		{
			name: "a missing key is added to the end",
			src:  "name: foo\nstatus: doing",
			update: func(tk *task.Task) []string {
				tk.Parent = "bar"
				tk.Status = "done"
				return []string{task.KeyParent, task.KeyStatus}
			},
			want: "name: foo\nstatus: \"done\"\nparent: \"bar\"\n",
		},
		{
			name: "keys saki doesn't know, such as the removed project, parent_task, and sub_tasks, are kept",
			src:  "name: foo\nproject: p\nparent_task: t\nsub_tasks:\n  - s\nparent: \"\"\n",
			update: func(tk *task.Task) []string {
				tk.Parent = "t"
				return []string{task.KeyParent}
			},
			want: "name: foo\nproject: p\nparent_task: t\nsub_tasks:\n  - s\nparent: \"t\"\n",
		},
		{
			name: "a key without a value",
			src:  "name: foo\nassignees:\nstatus: doing\n",
			update: func(tk *task.Task) []string {
				tk.Assignees = []string{"a"}
				return []string{task.KeyAssignees}
			},
			want: "name: foo\nassignees:\n  - \"a\"\nstatus: doing\n",
		},
		{
			name: "the last key keeps the comment at the end of the file",
			src:  "name: foo\nstatus: doing # s\n# end\n",
			update: func(tk *task.Task) []string {
				tk.Status = "done"
				return []string{task.KeyStatus}
			},
			want: "name: foo\nstatus: \"done\" # s\n# end\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := writeTaskYAML(t, tt.src)
			f, err := task.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			keys := tt.update(f.Task)
			if err := f.Write(f.Task, keys); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, readTaskYAML(t, dir)); diff != "" {
				t.Errorf("task.yaml (-want +got):\n%s", diff)
			}
			if _, err := task.ReadTask(dir); err != nil {
				t.Errorf("read the written task.yaml: %v", err)
			}
		})
	}
}

func TestFile_Write_keepsMode(t *testing.T) {
	t.Parallel()
	dir := writeTaskYAML(t, "name: foo\nstatus: todo\n")
	path := filepath.Join(dir, task.FileName)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	f, err := task.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Task.Status = "doing"
	if err := f.Write(f.Task, []string{task.KeyStatus}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("mode = %o, want 640", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the task directory has %d entries, want only task.yaml", len(entries))
	}
}

func TestFile_Write_duplicateKey(t *testing.T) {
	t.Parallel()
	src := "name: foo\nstatus: todo\nstatus: doing\n"
	dir := writeTaskYAML(t, src)
	f, err := task.Load(dir)
	if err != nil {
		// A duplicate key may already fail the read, which also keeps the file.
		if got := readTaskYAML(t, dir); got != src {
			t.Errorf("task.yaml was changed: %q", got)
		}
		return
	}
	f.Task.Status = "done"
	if err := f.Write(f.Task, []string{task.KeyStatus}); err == nil {
		t.Error("no error for a duplicate key")
	}
	if got := readTaskYAML(t, dir); got != src {
		t.Errorf("task.yaml was changed: %q", got)
	}
}

func TestCreate(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "foo")
	tk := &task.Task{
		Name:          "foo",
		Description:   "Fix X: when Y",
		Type:          "implementation",
		Status:        "todo",
		Assignees:     []string{"octocat"},
		ParentSession: "p",
		Repositories:  []string{"https://github.com/o/r"},
	}
	if err := task.Create(dir, tk); err != nil {
		t.Fatal(err)
	}
	want := `name: "foo"
description: "Fix X: when Y"
type: "implementation"
status: "todo"
status_detail: ""
due_date: ""
tags: []
assignees:
  - "octocat"
session: ""
parent_session: "p"
parent: ""
derived_from: ""
derived_tasks: []
repositories:
  - "https://github.com/o/r"
issues: []
pull_requests: []
worktrees: []
`
	if diff := cmp.Diff(want, readTaskYAML(t, dir)); diff != "" {
		t.Errorf("task.yaml (-want +got):\n%s", diff)
	}
	if err := task.Create(dir, tk); err == nil {
		t.Error("no error when task.yaml exists")
	}
}

func TestFinished(t *testing.T) {
	t.Parallel()
	finished := map[string][]string{
		task.TypeImplementation: {"cancel", "done"},
		task.TypeInvestigation:  {"cancel", "done"},
		task.TypePRReview:       {"cancel", "done"},
		task.TypeProject:        {"completed", "cancelled"},
		task.TypeItem:           {"completed", "cancelled"},
	}
	for typ, want := range finished {
		statuses, _ := task.Statuses(typ)
		var got []string
		for _, s := range statuses {
			if task.Finished(typ, s) {
				got = append(got, s)
			}
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", typ, diff)
		}
	}
}

func TestCheckValue(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"a\tb", "a\nb", "a\rb", "a\u2028b", "\x00"} {
		if err := task.CheckValue(v); !errors.Is(err, task.ErrControlCharacter) {
			t.Errorf("CheckValue(%q) = %v, want ErrControlCharacter", v, err)
		}
	}
	for _, v := range []string{"", "a: b # c", "é", `"'\`} {
		if err := task.CheckValue(v); err != nil {
			t.Errorf("CheckValue(%q) = %v, want nil", v, err)
		}
	}
}
