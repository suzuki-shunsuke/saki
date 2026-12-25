// Package herdr implements the removed 'saki herdr' commands.
package herdr

import (
	"errors"

	"github.com/spf13/cobra"
)

var errMoveRemoved = errors.New("herdr move was removed: " +
	"to name the tab of your herdr pane after the task and move the pane to the workspace of the task's repository, run 'saki task set-pane <task id>'")

// New creates the herdr command, whose only command, move, was removed. They are kept hidden,
// so that a session following an old flow gets an error telling which command to use instead of
// "unknown command".
func New() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "herdr",
		Short:  "Removed: use 'saki task set-pane'",
		Hidden: true,
	}
	cmd.AddCommand(&cobra.Command{
		Use:    "move",
		Short:  "Removed: use 'saki task set-pane'",
		Hidden: true,
		Args:   cobra.ArbitraryArgs,
		RunE: func(*cobra.Command, []string) error {
			return errMoveRemoved
		},
	})
	return cmd
}
