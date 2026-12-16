// Package herdr implements the 'saki herdr' commands, which operate on herdr, the terminal
// workspace manager running the coding agents.
package herdr

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/suzuki-shunsuke/saki/pkg/controller/herdrmove"
	"github.com/suzuki-shunsuke/saki/pkg/herdr"
)

// MoveAction runs the move command for the task directory, writing what it did to w.
type MoveAction func(ctx context.Context, w io.Writer, taskDir string) error

// New creates the herdr command. getenv reads HERDR_PANE_ID. move replaces what the move
// command does, so that a test can run the command tree without herdr; nil runs the real
// command.
func New(getenv func(string) string, move MoveAction) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "herdr",
		Short: "Operate on herdr",
		Long:  "Operate on herdr, the terminal workspace manager running the coding agents.",
	}
	cmd.AddCommand(newMove(getenv, move))
	return cmd
}

func newMove(getenv func(string) string, action MoveAction) *cobra.Command {
	if action == nil {
		action = func(ctx context.Context, w io.Writer, taskDir string) error {
			return runMove(ctx, w, getenv, taskDir)
		}
	}
	return &cobra.Command{
		Use:   "move <task directory>",
		Short: "Move your herdr pane to the workspace of the task's repository",
		Long: `Move your herdr pane to the workspace of the task's repository.

A coding agent following dev-flow runs it in the session started from the new task form of
saki serve, once the task's repository is known, so that the session joins the other
sessions of the repository. saki serve creates the tabs of a task's sessions in the same
workspace.

The pane is the one in HERDR_PANE_ID, which herdr sets in each pane. The repository is
decided from task.yaml in the task directory:

- a review of pr-review: the repository of the first URL of a pull request in pull_requests
- otherwise, or without one: the first of repositories, when it is
  https://github.com/<owner>/<repo>

The workspace is the first herdr workspace whose name is the name of the repository,
ignoring the case of ASCII letters. The pane is moved to a new tab of the workspace, keeping
the name of its tab. When there is no such workspace, one is created with the name of the
repository, holding only the pane. The new tab is brought to the front only when the pane
was in front.

Nothing is moved when the task has no repository or the pane is already in the workspace.
It fails outside herdr, when task.yaml can't be read, when herdr fails, and when herdr
doesn't move the pane, e.g. because its tab is zoomed.

$ saki herdr move tasks/foo
Moved the pane to the workspace ar2`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return action(cmd.Context(), cmd.OutOrStdout(), args[0])
		},
	}
}

func runMove(ctx context.Context, w io.Writer, getenv func(string) string, taskDir string) error {
	msg, err := herdrmove.New(herdr.New(), getenv("HERDR_PANE_ID")).Move(ctx, taskDir)
	if err != nil {
		return fmt.Errorf("move the pane: %w", err)
	}
	fmt.Fprintln(w, msg)
	return nil
}
