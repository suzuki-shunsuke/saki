// Package task implements the 'saki task' commands, which create and update a task's
// task.yaml.
package task

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/suzuki-shunsuke/saki/pkg/config"
	"github.com/suzuki-shunsuke/saki/pkg/controller/assignee"
	ctrl "github.com/suzuki-shunsuke/saki/pkg/controller/task"
	"github.com/suzuki-shunsuke/saki/pkg/gh"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// Assignee returns the login to write to assignees of a new task.
type Assignee func(ctx context.Context) (string, error)

// New creates the task command. getenv reads CLAUDE_CODE_SESSION_ID and the environment
// variables locating the configuration file. assignee replaces how create decides the
// assignee, so that a test can run it without gh; nil runs the same as 'saki assignee'.
func New(getenv func(string) string, assignee Assignee) *cobra.Command {
	if assignee == nil {
		assignee = func(ctx context.Context) (string, error) {
			return defaultAssignee(ctx, getenv)
		}
	}
	var tasksDir string
	cmd := &cobra.Command{
		Use:   "task",
		Short: "Create and update the task.yaml of a task",
		Long: `Create and update the task.yaml of a task.

Coding agents following dev-flow or pr-review write task.yaml with these commands instead
of sed or an editor. The values are always written as valid YAML, so a description with
": " or "#" doesn't break task.yaml, and the commands work the same on every OS.

A task is given by its task id, the name of its directory in the tasks directory. The tasks
directory is ./tasks, the directory saki serve reads, unless --tasks-dir is given. Give its
absolute path with --tasks-dir when you have moved to another directory, such as a worktree.
The commands fail when the tasks directory doesn't exist.

When updating task.yaml, only the lines of the changed key are rewritten, and the other
lines, including comments, are kept. Nothing is written when nothing changes. Values with
a control character, such as a tab or a line break, are rejected. Put -- before the
arguments when a value starts with "-", or it is read as a flag.`,
	}
	cmd.PersistentFlags().StringVar(&tasksDir, "tasks-dir", task.DefaultDir, "the directory holding the task directories")
	newCtrl := func(c *cobra.Command) *ctrl.Controller {
		return ctrl.New(tasksDir, c.OutOrStdout(), c.ErrOrStderr())
	}
	cmd.AddCommand(
		newCreate(newCtrl, assignee),
		newSet(newCtrl),
		newAdd(newCtrl),
		newRemove(newCtrl),
		newAddSession(newCtrl, getenv),
	)
	return cmd
}

func defaultAssignee(ctx context.Context, getenv func(string) string) (string, error) {
	login, err := assignee.New(getenv, config.Read, gh.New()).Get(ctx)
	if err != nil {
		return "", fmt.Errorf("decide the assignee: %w", err)
	}
	return login, nil
}

func newCreate(newCtrl func(*cobra.Command) *ctrl.Controller, assignee Assignee) *cobra.Command {
	in := &ctrl.CreateInput{}
	cmd := &cobra.Command{
		Use:   "create <task id>",
		Short: "Create the task.yaml of a new task",
		Long: `Create the task.yaml of a new task, in the task directory, which is created if missing.
It fails when task.yaml exists.

Every key is written: name (the task id), description, type, status, tags, assignees,
claude_sessions, project, parent_task, sub_tasks, derived_from, derived_tasks,
repositories, issues, and pull_requests.

status defaults to todo, doing for pr-review, and not-started for project. assignees is
the login 'saki assignee' prints unless --assignee is given; when it can't be decided,
assignees is left empty with a warning. claude_sessions is empty: add the session with
add-session.

$ saki task create foo --description 'Fix X: when Y' --status overview-design \
    --tag saki --repository https://github.com/suzuki-shunsuke/saki
created tasks/foo/task.yaml`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.ID = args[0]
			return newCtrl(cmd).Create(cmd.Context(), in, assignee)
		},
	}
	fs := cmd.Flags()
	fs.StringVar(&in.Description, "description", "", "the short description of the task (required)")
	fs.StringVar(&in.Type, "type", task.TypeImplementation, "the type: implementation, investigation, pr-review, or project")
	fs.StringVar(&in.Status, "status", "", "the status (default: todo, doing for pr-review, not-started for project)")
	fs.StringVar(&in.Project, "project", "", "the task id of the project the task belongs to")
	fs.StringVar(&in.ParentTask, "parent-task", "", "the task id of the parent task")
	fs.StringVar(&in.DerivedFrom, "derived-from", "", "the task id of the investigation task the task comes from")
	fs.StringArrayVar(&in.Tags, "tag", nil, "a tag (repeatable)")
	fs.StringArrayVar(&in.SubTasks, "sub-task", nil, "the task id of a sub task (repeatable)")
	fs.StringArrayVar(&in.DerivedTasks, "derived-task", nil, "the task id of a derived task (repeatable)")
	fs.StringArrayVar(&in.Repositories, "repository", nil, "the URL of a repository (repeatable)")
	fs.StringArrayVar(&in.Issues, "issue", nil, "the URL of an issue (repeatable)")
	fs.StringArrayVar(&in.PullRequests, "pull-request", nil, "the URL of a pull request (repeatable)")
	fs.StringArrayVar(&in.Assignees, "assignee", nil, "a GitHub login of an assignee (repeatable, default: the output of 'saki assignee')")
	_ = cmd.MarkFlagRequired("description")
	return cmd
}

func newSet(newCtrl func(*cobra.Command) *ctrl.Controller) *cobra.Command {
	in := &ctrl.SetInput{}
	cmd := &cobra.Command{
		Use:   "set <task id> <key> <value>",
		Short: "Set a key of task.yaml that holds a single value",
		Long: `Set a key of task.yaml that holds a single value: name, description, type, status,
project, parent_task, or derived_from. An empty value is allowed except for description,
e.g. to take the task out of a project.

- status must be one of the values of the task's type
- type fails when the current status isn't allowed for the new type. Give --status to
  change both at once
- name must be the task id. To rename a task, rename its directory, and then set name with
  the new id

$ saki task set foo status doing
set status of foo to "doing"

$ saki task set foo type project --status in-progress`,
		Args: cobra.ExactArgs(3), //nolint:mnd
		RunE: func(cmd *cobra.Command, args []string) error {
			in.ID, in.Key, in.Value = args[0], args[1], args[2]
			in.HasStatus = cmd.Flags().Changed("status")
			return newCtrl(cmd).Set(in)
		},
	}
	cmd.Flags().StringVar(&in.Status, "status", "", "the status to set together, only with the key type")
	return cmd
}

const listKeys = "tags, sub_tasks, derived_tasks, repositories, issues, or pull_requests"

func newAdd(newCtrl func(*cobra.Command) *ctrl.Controller) *cobra.Command {
	return &cobra.Command{
		Use:   "add <task id> <key> <value>...",
		Short: "Add values to the end of a list of task.yaml",
		Long: `Add values to the end of a list of task.yaml: ` + listKeys + `.
Values already in the list aren't added again.

$ saki task add foo pull_requests https://github.com/suzuki-shunsuke/saki/pull/1
added https://github.com/suzuki-shunsuke/saki/pull/1 to pull_requests of foo`,
		Args: cobra.MinimumNArgs(3), //nolint:mnd
		RunE: func(cmd *cobra.Command, args []string) error {
			return newCtrl(cmd).Add(args[0], args[1], args[2:])
		},
	}
}

func newRemove(newCtrl func(*cobra.Command) *ctrl.Controller) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <task id> <key> <value>...",
		Short: "Remove values from a list of task.yaml",
		Long: `Remove values from a list of task.yaml: ` + listKeys + `.
Values not in the list are ignored.

$ saki task remove foo sub_tasks old-id
removed old-id from sub_tasks of foo`,
		Args: cobra.MinimumNArgs(3), //nolint:mnd
		RunE: func(cmd *cobra.Command, args []string) error {
			return newCtrl(cmd).Remove(args[0], args[1], args[2:])
		},
	}
}

func newAddSession(newCtrl func(*cobra.Command) *ctrl.Controller, getenv func(string) string) *cobra.Command {
	var id, description string
	cmd := &cobra.Command{
		Use:   "add-session <task id>",
		Short: "Add a Claude Code session to claude_sessions of task.yaml",
		Long: `Add a Claude Code session to the end of claude_sessions of task.yaml.

The session is the one in CLAUDE_CODE_SESSION_ID, which Claude Code sets, unless --id is
given. When the session is already there, it isn't added again; then --description, if
given, replaces the description of the session, so that a session can add its summary
later.

$ saki task add-session foo --description "Design the overview"
added the session 0799e9a8-... to claude_sessions of foo`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("id") {
				id = getenv("CLAUDE_CODE_SESSION_ID")
			}
			return newCtrl(cmd).AddSession(args[0], id, description)
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "the session id (default: $CLAUDE_CODE_SESSION_ID)")
	cmd.Flags().StringVar(&description, "description", "", "the summary of the session and how it relates to the task")
	return cmd
}
