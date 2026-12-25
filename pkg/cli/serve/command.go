// Package serve implements the 'saki serve' command.
// It wires the flags into the serve controller.
package serve

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/suzuki-shunsuke/cobra-util/cobrautil"
	"github.com/suzuki-shunsuke/saki/pkg/bookmark"
	"github.com/suzuki-shunsuke/saki/pkg/claudesession"
	"github.com/suzuki-shunsuke/saki/pkg/cli/flag"
	"github.com/suzuki-shunsuke/saki/pkg/cli/skill"
	"github.com/suzuki-shunsuke/saki/pkg/config"
	"github.com/suzuki-shunsuke/saki/pkg/controller/assignee"
	"github.com/suzuki-shunsuke/saki/pkg/controller/serve"
	"github.com/suzuki-shunsuke/saki/pkg/gh"
	"github.com/suzuki-shunsuke/saki/pkg/task"
	"github.com/suzuki-shunsuke/slog-util/slogutil"
)

// Args holds the flag values of the serve command.
type Args struct {
	*flag.GlobalFlags

	Port int
	// PRPollInterval is how often the pull requests of the tasks are fetched. Zero turns it off.
	PRPollInterval time.Duration
	// ReviewRequestPollInterval is how often the pull requests whose review is requested are
	// searched. Zero turns it off.
	ReviewRequestPollInterval time.Duration
	// Version is the version of saki, shown in the page header.
	Version string
}

var (
	errNegativeInterval              = errors.New("--pr-poll-interval must not be negative")
	errNegativeReviewRequestInterval = errors.New("--review-request-poll-interval must not be negative")
)

// Action runs the serve command with the parsed flag values.
type Action func(ctx context.Context, args *Args) error

// longHelp is the description of the serve command.
const longHelp = `Start a web server listing the tasks.

It serves a page listing the tasks on 127.0.0.1. Every time the page is opened, it reads
task.yaml of every directory under the tasks directory of the current directory.
The page updates its list without a reload: every 2 seconds while the tab is shown, it asks
whether a file of a task directory was added, removed, or changed, and if so reads the list
again. The query, the page, the hidden columns, and the text being typed are kept. The list
isn't replaced while an open or parent button waits for its result, or while text in the
list is selected in the focused window. When saki serve is restarted, the page asks for a
reload.
It stops on SIGINT (Ctrl-C) or SIGTERM.

A task's open button focuses the herdr pane where Claude Code runs the task's session,
session of task.yaml. parent_session, the session that created the task for another task,
isn't opened: the parent button opens it. This needs herdr's Claude Code integration (herdr
integration install claude), which tells herdr the session of each pane. If the session has
no pane, it focuses the pane where saki serve resumed the session before, or else a Claude
Code pane in the tab labeled "task <task id>", the label saki gives the tab of a task's
session (except a review of pr-review with the URL of a pull request in pull_requests, whose
tab is "review <owner>/<repo>#<number>"), even if it runs another session, such as that after
/clear. Otherwise it resumes the session (claude --resume) in that tab, in the directory the
session was last working in. If the session can't be resumed, 'saki task set-session --clear <task id>'
empties session. If the task has no session, it focuses a Claude Code pane in the task's tab
"task <task id>", such as that of a session started by an earlier click (a review of pr-review
with the URL of a pull request focuses its tab "review <owner>/<repo>#<number>" instead, if
any), and otherwise starts a new Claude Code session for the task in that tab, which sets
session of task.yaml to itself. To start over with a clean context, run /clear in the
session's pane.

A task's tab is created only when there is none, so that no two tabs have the same name. In a
tab without Claude Code, Claude Code is started in a pane whose shell waits at its prompt: the
input left at the prompt is discarded, and the directory of the shell is changed. If there is
no such pane, because an editor runs there for example, the tab is split.

The panel showing the documents of a task with pull requests on GitHub in pull_requests has the
explain PR button, except for a review of pr-review. It asks the task's session to write the PR
Explanation, a document explaining the code of the pull request, which the panel then lists.
With two or more pull requests, choose one next to the button. The session is looked for and
resumed as the open button does, except that it's resumed in another pane of the task's tab
when Claude Code runs another session there, and is told to run "saki skill show
pr-explanation". A session waiting for input isn't asked: answer it, and click the button
again. If the task has no
session, or its session can't be resumed, a new session is started in a new herdr tab labeled
"explain <owner>/<repo>#<number> <task id>", or the tab is focused if there is one already. The
new session doesn't become the task's session. This needs saki serve to run in a herdr pane.

The star button before a task's name bookmarks the task, and clicking it again removes the
bookmark. The panel showing a task has the same button. The dropdown "Bookmarks" lists the
bookmarked tasks, and choosing one opens it in the panel. bookmark:true in the search box
keeps the bookmarked tasks. The bookmarks belong to the person rather than the repository,
so they're kept in a file outside the tasks directory: $SAKI_BOOKMARKS, else
$XDG_DATA_HOME/saki/bookmarks.yaml, else ~/.local/share/saki/bookmarks.yaml. The file keeps
the bookmarks per tasks directory, by its absolute path, and keeps the bookmarks of tasks
which no longer exist. While the file can't be read, the page says so and nothing can be
bookmarked; saki serve doesn't overwrite a broken file.

The list has a due_date column showing due_date of task.yaml. The due dates are edited in the
Checklist of a project: when the panel shows the main document of a project, the edit button
of each row's due date cell sets due_date of the row's task, as "saki task set <task id>
due_date <date>" does. It takes the same lock as saki task, $SAKI_CACHE_DIR/saki/locks or the
user's cache directory, and generates the Checklists again. Emptying the date makes the due
date undecided. A due date changed elsewhere since the panel showed it isn't overwritten. A
Checklist which isn't the one generated from task.yaml, such as one edited by hand, can't be
edited until "saki task update-project <project id>" generates it again.

A task's parent button opens parent_session, the session that created the task for another
task, to look back at how the task came about. It is disabled when the task has none. If
another task has the session as its session, it does what that task's open button does. If
only the task itself has it, it does what the task's open button does. Otherwise it focuses
the herdr pane where Claude Code runs the session, or the pane where saki serve resumed it
before, or a Claude Code pane in the tab labeled "parent <task id>", and else resumes it in
that tab, which is created or used as a task's tab is. Without herdr's
Claude Code integration, herdr doesn't know the session of a pane, so a session still running
in a pane isn't found and is resumed again. The parent button never starts a new session.

The form at the top of the page starts Claude Code in a new herdr tab. Claude Code is
told to run "saki skill show dev-flow" (or pr-review) and follow it, so saki needs to be
in PATH there. saki serve needs to run in a herdr pane.

"notify <URL>" in the form tells the running Claude Code sessions of the tasks with the
pull request of the URL in pull_requests of an event of it: updated for the URL of the pull
request, and comment, review, or review comment for the URL of one (#issuecomment-<id>,
#pullrequestreview-<id>, #discussion_r<id>). Each session gets the prompt once, and follows
"When Notified of a Pull Request Event" of its flow. A session not running isn't resumed.

saki serve also tells them of the events by itself. Every --pr-poll-interval (5 minutes by
default; 0 turns it off), it fetches from GitHub with gh the open pull requests in
pull_requests of the tasks that aren't done or cancelled, and sends the prompt of the new
events to the running sessions of their tasks, as "notify <URL>" does, without focusing
them. Several events of a pull request go in one prompt, separated by "; ". It needs to run
in a herdr pane. What it fetches first after it starts is the base, so the events while it
was stopped aren't told. A pull request merged or closed isn't fetched again until it
restarts. Not told are the events of the user of gh's token (commits whose author or
committer is the user, comments, and reviews), comments of bots (such as the results of CI),
and other changes, such as labels. A pull request merged or closed is told as "merged" or
"closed" after its other events, whoever merged or closed it. The events of a session
waiting at a dialog, and those whose session can't be looked for as herdr fails, are sent
again in the next round; those of a session not running are dropped.

saki serve also creates the task of a review requested from you. Every
--review-request-poll-interval (5 minutes by default; 0 turns it off), it searches GitHub with
gh for the open pull requests, except drafts, whose review is requested from the user of gh's
token, not from a team, in the last 72 hours. For each without a task, it creates
tasks/review_<owner>_<repo>_<number>/task.yaml, a review of pr-review whose status is draft.
It starts no session: the task's open button does. A pull request in pull_requests of a task,
whatever its type and status are, has a task, so requesting the review again creates nothing.
If you don't need the review, set its status to cancel instead of deleting its directory, or
it's created again while the request is recent. This doesn't need herdr.

The tab of a session about a repository is created in the herdr workspace named after the
repository, so that the sessions of each repository are together: the repository of the
pull request for a review, and the first of repositories in task.yaml for a task (for a
review of pr-review, the repository of its pull request). The workspace is the first one
whose name is the repository's name, ignoring the case of ASCII letters, and is created when
there is none, starting in the directory of the session. Other tabs, such as the tab of the
new task form, are created in the workspace of saki serve's pane. A session started from the
new task form moves itself to the repository's workspace with "saki task set-pane" once its
task's repository is known.

` + skill.PermissionHelp + `

$ saki serve
$ saki serve --port 3000
$ saki serve --pr-poll-interval 0
$ saki serve --review-request-poll-interval 0`

// New creates the serve command. action replaces what the command does, so that a
// test can check the parsed flag values without starting the server; nil runs the
// server.
func New(logger *slogutil.Logger, gFlags *flag.GlobalFlags, version string, action Action) *cobra.Command {
	args := &Args{
		GlobalFlags: gFlags,
		Version:     version,
	}
	if action == nil {
		action = func(ctx context.Context, args *Args) error {
			return run(ctx, logger, args)
		}
	}
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start a web server listing the tasks",
		Long:  longHelp,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if args.PRPollInterval < 0 {
				return errNegativeInterval
			}
			if args.ReviewRequestPollInterval < 0 {
				return errNegativeReviewRequestInterval
			}
			return action(cmd.Context(), args)
		},
	}
	fs := cmd.Flags()
	fs.IntVar(&args.Port, "port", serve.DefaultPort, "port to listen on")
	cobrautil.Envs(fs, "port", "SAKI_PORT")
	fs.DurationVar(&args.PRPollInterval, "pr-poll-interval", serve.DefaultPRPollInterval, "how often to look for the events of the pull requests of the tasks (0 turns it off)")
	fs.DurationVar(&args.ReviewRequestPollInterval, "review-request-poll-interval", serve.DefaultReviewRequestPollInterval, "how often to look for the pull requests whose review is requested from you, to create the tasks of their reviews (0 turns it off)")
	return cmd
}

func run(ctx context.Context, logger *slogutil.Logger, args *Args) error {
	if err := logger.SetLevel(args.LogLevel); err != nil {
		return fmt.Errorf("set log level: %w", err)
	}
	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get the current directory: %w", err)
	}
	// Without a home directory, only CLAUDE_CONFIG_DIR tells where the sessions are.
	home, _ := os.UserHomeDir()
	bookmarkPath, bookmarkPathErr := bookmark.Locate(os.Getenv)
	// Shared, so that one gh runs at a time.
	ghClient := gh.New()
	return serve.Serve(ctx, logger.Logger, &serve.Param{ //nolint:wrapcheck
		TasksDir:        task.DefaultDir,
		Port:            args.Port,
		HerdrPaneID:     os.Getenv("HERDR_PANE_ID"),
		Dir:             dir,
		ClaudeConfigDir: claudesession.ConfigDir(os.Getenv, home),
		Version:         args.Version,
		PRPollInterval:  args.PRPollInterval,
		GitHub:          ghClient,
		Assignee:        assignee.New(os.Getenv, config.Read, ghClient).Get,
		BookmarkPath:    bookmarkPath,
		BookmarkPathErr: bookmarkPathErr,
		CacheDir:        os.Getenv("SAKI_CACHE_DIR"),

		ReviewRequestPollInterval: args.ReviewRequestPollInterval,
	})
}
