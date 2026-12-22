package task

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/suzuki-shunsuke/saki/pkg/bookmark"
	"github.com/suzuki-shunsuke/saki/pkg/controller/tasksearch"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// searchHelp is the description of the search command.
const searchHelp = `Search the tasks with a query and print the matched tasks as JSON, the most relevant
first. Coding agents use it to find the tasks related to the one they work on.

The arguments are joined with spaces into one query, so "saki task search herdr tab" and
"saki task search 'herdr tab'" are the same. Arguments starting with "-" are part of the
query unless they are --limit, --tasks-dir, --log-level, -h, or --help, so -status:done
needs no "--". Everything after "--" is the query.

The query has the syntax of the search box of saki serve. It is split by spaces into terms,
compared ignoring case:

- <key>:<a>,<b> keeps the tasks whose field has a or b, and -<key>:<a>,<b> the tasks whose
  field has neither. The keys are type, status, assignee, parent, tag, repo, issue, pr,
  and bookmark. parent:<id> keeps the children of the task <id> (the tasks with <id> in
  parent) and the task <id> itself; a value ending with "*" doesn't match the task's own id,
  so parent:* keeps the tasks with a parent. repo:, issue:, and pr: match
  the URL or its short form, <owner>/<repo> or <owner>/<repo>#<number>. bookmark:true keeps
  the tasks bookmarked in saki serve, and bookmark:false the others. A condition without
  values, such as tag:, is ignored
- A value ending with "*" matches the values starting with it without that "*", so
  status:human-* keeps the tasks whose status starts with human-, and tag:* the tasks with
  a tag. Only the last "*" is special: a "*" elsewhere is compared as it is
- Any other term is a word, looked for in the name, the description, and the documents of
  the task: the main document (<task id>.md, or README.md, or review.md for pr-review),
  details.md, and pr-explanation.md. The URL of a pull request or an issue also matches the
  tasks with it in pull_requests or issues, and the URL of another page in a repository the
  tasks with the repository in repositories. Only -<key>: excludes: -word is a word that
  looks for "-word"

The bookmarks are read from the bookmark file of saki serve only when the query has a
bookmark: condition: $SAKI_BOOKMARKS, else $XDG_DATA_HOME/saki/bookmarks.yaml, else
~/.local/share/saki/bookmarks.yaml. The bookmarks of the tasks directory (--tasks-dir) are
used. The query fails when the file can't be read.

A task matches when it meets every word and every condition. The query fails when it has
neither a word nor a condition.

The tasks are ordered by the score, the sum over the words of the heaviest place each word
is found in: the name 4, the description 3, the main document 2, details.md and
pr-explanation.md 1, a URL 4. Tasks with the same score are ordered by how many times the
words appear, and then by the order of the list of saki serve (the most recently updated
first).

The output has total (the number of the matched tasks), tasks (the first --limit tasks),
and failures (the task directories whose task.yaml can't be read). Each task has id, path
(the absolute path of its directory), the values of task.yaml except session and
parent_session, updated_at, documents, score, and matches: at most 3 lines of the
documents containing a word, with the file and the line number.

$ saki task search herdr tab -status:cancel
{"total":2,"tasks":[{"id":"rename_herdr_tab","path":"/home/foo/tasks/rename_herdr_tab",...}],"failures":[]}`

func newSearch(getenv func(string) string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search [--limit <n>] <query>...",
		Short: "Search the tasks with a query and print them as JSON",
		Long:  searchHelp,
		// The query is parsed by hand, so that a term such as -status:done isn't taken as a
		// flag. Flags of the parent commands written before "search" are in args too.
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			in, help, err := parseSearchArgs(args)
			if err != nil {
				return err
			}
			if help {
				return cmd.Help()
			}
			in.BookmarkPath, in.BookmarkPathErr = bookmark.Locate(getenv)
			return tasksearch.Search(in, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	// --limit is registered only to be shown in the help. cobra doesn't parse it.
	cmd.Flags().Int("limit", tasksearch.DefaultLimit, "the most tasks to print, 0 for every matched task")
	return cmd
}

// searchValueFlags are the flags search parses that take a value. --log-level is the global
// flag of saki, and is dropped: the commands of saki task don't log.
var searchValueFlags = []string{"--limit", "--tasks-dir", "--log-level"} //nolint:gochecknoglobals

// parseSearchArgs parses the arguments of search: --limit, --tasks-dir, and --log-level
// (each as "--flag value" or "--flag=value"), -h and --help, and the query. It returns true
// for -h and --help.
func parseSearchArgs(args []string) (*tasksearch.Input, bool, error) {
	in := &tasksearch.Input{TasksDir: task.DefaultDir, Limit: tasksearch.DefaultLimit}
	words := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			words = append(words, args[i+1:]...)
			break
		}
		if a == "-h" || a == "--help" {
			return nil, true, nil
		}
		name, value, hasValue := strings.Cut(a, "=")
		if !slices.Contains(searchValueFlags, name) {
			words = append(words, a)
			continue
		}
		if !hasValue {
			if i+1 == len(args) {
				return nil, false, fmt.Errorf("flag needs an argument: %s", name)
			}
			i++
			value = args[i]
		}
		if err := setSearchFlag(in, name, value); err != nil {
			return nil, false, err
		}
	}
	in.Query = strings.Join(words, " ")
	return in, false, nil
}

func setSearchFlag(in *tasksearch.Input, name, value string) error {
	switch name {
	case "--limit":
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("invalid argument %q for --limit: %w", value, err)
		}
		in.Limit = n
	case "--tasks-dir":
		in.TasksDir = value
	}
	return nil
}
