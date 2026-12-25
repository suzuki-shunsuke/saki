// Package task implements the 'saki task' commands, which create and update a task's
// task.yaml.
package task

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/suzuki-shunsuke/saki/pkg/config"
	"github.com/suzuki-shunsuke/saki/pkg/controller/assignee"
	ctrl "github.com/suzuki-shunsuke/saki/pkg/controller/task"
	"github.com/suzuki-shunsuke/saki/pkg/gh"
	"github.com/suzuki-shunsuke/saki/pkg/git"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// Assignee returns the login to write to assignees of a new task.
type Assignee func(ctx context.Context) (string, error)

const taskLong = `Create and update the task.yaml of a task, and search the tasks.

Coding agents following dev-flow or pr-review write task.yaml with these commands instead
of sed or an editor. The values are always written as valid YAML, so a description with
": " or "#" doesn't break task.yaml, and the commands work the same on every OS.

A task is given by its task id, the name of its directory in the tasks directory. The tasks
directory is ./tasks, the directory saki serve reads, unless --tasks-dir is given. Give its
absolute path with --tasks-dir when you have moved to another directory, such as a worktree.
The commands fail when the tasks directory doesn't exist.

set-pane names the tab of your herdr pane after the task, and moves the pane to the
workspace of the task's repository. See 'saki task set-pane --help'.

cleanup removes the worktrees of a finished task. See 'saki task cleanup --help'.

search finds the tasks with a query and prints them as JSON. See 'saki task search --help'.

parent is the task id of the parent of a task. When the parent is a project, the task is a
row of the project's Checklist; otherwise the task is a sub task of the parent. The parent
has no list of its children: they're the tasks naming it in parent.

When create, set, add, or remove changes task.yaml, the projects found by following parent
up from the task (and the task itself if it's a project) get their Checklist and status
generated from the task.yaml of their children. The Checklist is generated
between these lines of the project's document:

  <!-- saki:checklist:start -->
  <!-- saki:checklist:end -->

The commands writing task.yaml run one at a time with a lock file in the user's cache
directory (saki/locks), waiting for up to 30 seconds. The environment variable
SAKI_CACHE_DIR replaces the user's cache directory.

When updating task.yaml, only the lines of the changed key are rewritten, and the other
lines, including comments, are kept. Nothing is written when nothing changes. Values with
a control character, such as a tab or a line break, are rejected. Except for search, put --
before the arguments when a value starts with "-", or it is read as a flag.`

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
		Short: "Create, update, and search the tasks",
		Long:  taskLong,
	}
	cmd.PersistentFlags().StringVar(&tasksDir, "tasks-dir", task.DefaultDir, "the directory holding the task directories")
	newCtrl := func(c *cobra.Command) *ctrl.Controller {
		ct := ctrl.New(tasksDir, c.OutOrStdout(), c.ErrOrStderr())
		ct.SetCacheDir(getenv("SAKI_CACHE_DIR"))
		return ct
	}
	cmd.AddCommand(
		newCreate(newCtrl, assignee),
		newSet(newCtrl),
		newAdd(newCtrl),
		newRemove(newCtrl),
		newSetSession(newCtrl, getenv),
		newSetPane(newCtrl, getenv),
		newUpdateProject(newCtrl),
		newCleanup(newCtrl, getenv),
		newAddSession(),
		newSearch(getenv),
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

Every key is written: name (the task id), description, type, status, status_detail,
due_date, tags, assignees, session, parent_session, parent, derived_from, derived_tasks,
repositories, issues, pull_requests, and worktrees.

status defaults to draft, doing for pr-review, and not-started for project and item.
parent can't be the task itself.
due_date is a date as YYYY-MM-DD. assignees is
the login 'saki assignee' prints unless --assignee is given; when it can't be decided,
assignees is left empty with a warning. session and parent_session are empty: set them
with set-session.

$ saki task create foo --description 'Fix X: when Y' --status agent-overview \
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
	fs.StringVar(&in.Type, "type", task.TypeImplementation, "the type: implementation, investigation, pr-review, project, or item")
	fs.StringVar(&in.Status, "status", "", "the status (default: draft, doing for pr-review, not-started for project and item)")
	fs.StringVar(&in.StatusDetail, "status-detail", "", "the current situation in a few words, shown in the panel of saki serve and in the Checklist of the project")
	fs.StringVar(&in.DueDate, "due-date", "", "the due date as YYYY-MM-DD")
	fs.StringVar(&in.Parent, "parent", "", "the task id of the parent: a project, to be a row of its Checklist, or a task, to be its sub task (unlike set-session --parent-session)")
	fs.StringVar(&in.DerivedFrom, "derived-from", "", "the task id of the investigation task the task comes from")
	fs.StringArrayVar(&in.Tags, "tag", nil, "a tag (repeatable)")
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
status_detail, due_date, parent, or derived_from. An empty value is allowed except for
description, e.g. to take the task out of its parent's project or sub tasks.

- status must be one of the values of the task's type
- type fails when the current status isn't allowed for the new type. Give --status to
  change both at once
- due_date must be a date as YYYY-MM-DD
- parent can't be the task itself. Setting it replaces the current parent
- name must be the task id. To rename a task, rename its directory, and then set name with
  the new id

$ saki task set foo status agent-impl
set status of foo to "agent-impl"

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

const listKeys = "tags, derived_tasks, repositories, issues,\npull_requests, or worktrees"

func newUpdateProject(newCtrl func(*cobra.Command) *ctrl.Controller) *cobra.Command {
	return &cobra.Command{
		Use:   "update-project <project id>",
		Short: "Generate the Checklist and the status of a project and the projects above it",
		Long: `Generate the Checklist and the status of a project and the projects above it from the
task.yaml of their children.

The other commands writing task.yaml do this for the projects found by following parent up
from the task they change. This command follows parent up from the project. Run it
when task.yaml was changed without saki task, such as when a task was deleted or a conflict
was resolved with git, when the title of a child's document was changed, or when moving an
existing project to the generated Checklist.

It fails when the project has no document or the document has no markers of the Checklist.
Even then, the status and the projects above are generated. Problems of the projects above
are warnings.

$ saki task update-project my-project
updated the checklist of my-project
set status of my-project to "in-progress"`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return newCtrl(cmd).UpdateProject(args[0])
		},
	}
}

func newAdd(newCtrl func(*cobra.Command) *ctrl.Controller) *cobra.Command {
	return &cobra.Command{
		Use:   "add <task id> <key> <value>...",
		Short: "Add values to the end of a list of task.yaml",
		Long: `Add values to the end of a list of task.yaml: ` + listKeys + `.
Values already in the list aren't added again.

worktrees are the git worktrees created for the task, which 'saki task cleanup' removes. They
must be absolute paths.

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

$ saki task remove foo tags old-tag
removed old-tag from tags of foo`,
		Args: cobra.MinimumNArgs(3), //nolint:mnd
		RunE: func(cmd *cobra.Command, args []string) error {
			return newCtrl(cmd).Remove(args[0], args[1], args[2:])
		},
	}
}

func newCleanup(newCtrl func(*cobra.Command) *ctrl.Controller, getenv func(string) string) *cobra.Command {
	in := &ctrl.CleanupInput{}
	cmd := &cobra.Command{
		Use:   "cleanup <task id>",
		Short: "Remove the worktrees of a finished task and close your herdr pane",
		Long: `Remove the worktrees of a finished task, record it in details.md, and close your herdr
pane with --close-pane.

A coding agent following dev-flow or pr-review runs it once the task is finished and nothing
is left for the human. It fails and does nothing when status isn't done or cancel (completed
or cancelled for an item). Any status is allowed for a project.

1. The worktrees in worktrees of task.yaml are removed with git worktree remove, without
   --force. A worktree whose directory doesn't exist is treated as removed. Branches aren't
   deleted
2. The removed worktrees are recorded at the end of details.md, with their branches and
   commits, and removed from worktrees
3. With --close-pane, the pane in HERDR_PANE_ID is closed, after recording it in details.md.
   This stops the agent running in the pane. Outside herdr, no pane is closed

git refuses to remove a worktree with modified or untracked files, but removes ignored files
without asking. A worktree holding the tasks directory isn't removed. When a worktree can't be
removed, the reason is printed, the others are removed, the pane isn't closed, and the command
fails. Run it again after dealing with the worktree: remove it, or keep it with
'saki task remove <task id> worktrees <path>'.

$ saki task cleanup foo --close-pane
Removed the worktree /src/saki+worktrees/foo (branch feat-foo, commit 0123abc...)`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.ID = args[0]
			in.PaneID = getenv("HERDR_PANE_ID")
			in.Now = time.Now()
			return newCtrl(cmd).Cleanup(cmd.Context(), in, git.New(), herdr.New())
		},
	}
	cmd.Flags().BoolVar(&in.ClosePane, "close-pane", false, "close the herdr pane the command runs in. Only for an agent whose pane is dedicated to the task")
	return cmd
}

func newSetPane(newCtrl func(*cobra.Command) *ctrl.Controller, getenv func(string) string) *cobra.Command {
	in := &ctrl.SetPaneInput{}
	cmd := &cobra.Command{
		Use:   "set-pane <task id>",
		Short: "Name the tab of your herdr pane after the task and move the pane to its repository's workspace",
		Long: `Name the tab of your herdr pane after the task, and move the pane to the workspace of the
task's repository.

A coding agent following dev-flow runs it in the pane dedicated to the task. A session started
from the new task form of saki serve is in a tab named "new task", in the workspace of saki
serve, because neither the task id nor the repository is known when it starts. This gives it
the name and the workspace saki serve gives the tabs of a task's other sessions.

1. A tab named "new task" is renamed to "task <task id>"
2. The pane is moved to a new tab, with the same name, of the workspace of the repository

Nothing is changed when the tab has any other name than "new task" and "task <task id>", so
that a name a human gave isn't overwritten. After renaming a task, give the old task id with
--old-id: a tab named "task <old task id>" is renamed too.

The pane is the one in HERDR_PANE_ID, which herdr sets in each pane. Nothing is changed
outside herdr. The repository is the first of repositories in task.yaml, when it is
https://github.com/<owner>/<repo>. Without one, the pane isn't moved: run the command again
once the repository is written.

The workspace is the first herdr workspace whose name is the name of the repository, ignoring
the case of ASCII letters. When there is none, one is created with the name of the repository,
holding only the pane. The new tab is brought to the front only when the pane was in front.

It fails when task.yaml can't be read, when herdr fails, and when herdr doesn't move the pane,
e.g. because its tab is zoomed. The tab stays renamed when only moving fails.

$ saki task set-pane foo
Renamed the tab from "new task" to "task foo"
Moved the pane to the workspace saki`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.ID = args[0]
			in.HasOldID = cmd.Flags().Changed("old-id")
			in.PaneID = getenv("HERDR_PANE_ID")
			return newCtrl(cmd).SetPane(cmd.Context(), in, herdr.New())
		},
	}
	cmd.Flags().StringVar(&in.OldID, "old-id", "", "the task id before the task was renamed")
	return cmd
}

func newSetSession(newCtrl func(*cobra.Command) *ctrl.Controller, getenv func(string) string) *cobra.Command {
	in := &ctrl.SetSessionInput{}
	cmd := &cobra.Command{
		Use:   "set-session <task id>",
		Short: "Set session or parent_session of task.yaml",
		Long: `Set session of task.yaml to a Claude Code session, or parent_session with
--parent-session.

--parent-session sets parent_session, not the parent of the task: the parent is set with
'saki task set <task id> parent <parent id>'.

session is the session working on the task: saki serve's open button opens it, and the
events of the task's pull requests are sent to it. parent_session is the session that only
created the task for another task, such as from its Follow-ups: saki serve's parent button
opens it, to look back at how the task came about, and no events are sent to it.

The session is the one in CLAUDE_CODE_SESSION_ID, which Claude Code sets, unless --id is
given. A session already there is replaced. --clear empties the key instead, so that
saki serve starts a new session for the task.

$ saki task set-session foo
set session of foo to 0799e9a8-...
$ saki task set-session --parent-session foo
$ saki task set-session --clear foo`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.ID = args[0]
			if in.Clear {
				if cmd.Flags().Changed("id") {
					return errors.New("--clear and --id can't be given together")
				}
				in.SessionID = ""
			} else if !cmd.Flags().Changed("id") {
				in.SessionID = getenv("CLAUDE_CODE_SESSION_ID")
			}
			return newCtrl(cmd).SetSession(in)
		},
	}
	fs := cmd.Flags()
	fs.StringVar(&in.SessionID, "id", "", "the session id (default: $CLAUDE_CODE_SESSION_ID)")
	fs.BoolVar(&in.ParentSession, "parent-session", false, "set parent_session instead of session")
	fs.BoolVar(&in.Clear, "clear", false, "empty the key instead of setting a session")
	return cmd
}

// newAddSession returns the removed add-session command. It is kept hidden, so that a
// session following an old flow gets an error telling which command to use instead of
// "unknown command". It accepts the old arguments and flags, so that cobra doesn't fail
// on them before the error.
func newAddSession() *cobra.Command {
	var id, description string
	cmd := &cobra.Command{
		Use:    "add-session <task id>",
		Short:  "Removed: use set-session",
		Hidden: true,
		Args:   cobra.ArbitraryArgs,
		RunE: func(*cobra.Command, []string) error {
			return ctrl.ErrAddSessionRemoved
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "ignored")
	cmd.Flags().StringVar(&description, "description", "", "ignored")
	return cmd
}
