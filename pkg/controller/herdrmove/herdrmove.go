// Package herdrmove moves the herdr pane a coding agent runs in to the workspace of its task's
// repository, the workspace saki serve creates the tabs of the task's sessions in.
package herdrmove

import (
	"context"
	"errors"
	"fmt"

	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// Herdr is what the controller calls in herdr.
type Herdr interface {
	GetPane(ctx context.Context, paneID string) (*herdr.Pane, error)
	ListWorkspaces(ctx context.Context) ([]herdr.Workspace, error)
	TabLabel(ctx context.Context, tabID string) (string, error)
	MovePaneToNewTab(ctx context.Context, paneID, workspaceID, label string, focus bool) error
	MovePaneToNewWorkspace(ctx context.Context, paneID, label, tabLabel string, focus bool) error
}

// Controller moves a pane.
type Controller struct {
	herdr Herdr
	// paneID is the pane to move (HERDR_PANE_ID), empty outside herdr.
	paneID string
}

// New creates a Controller moving the pane paneID.
func New(h Herdr, paneID string) *Controller {
	return &Controller{herdr: h, paneID: paneID}
}

// ErrOutsideHerdr is returned when no pane is given, because the command doesn't run in herdr.
var ErrOutsideHerdr = errors.New("HERDR_PANE_ID isn't set: the command isn't running in a herdr pane")

// Move moves the pane to a new tab of the workspace named after the repository of the task in
// taskDir, creating the workspace when there is none, and returns a message telling what it
// did. The tab keeps the label of the pane's tab. The new tab is brought to the front only when
// the pane was in front, so that a human working in another pane isn't taken away from it.
// Nothing is moved when the task has no repository or the pane is already in the workspace.
func (c *Controller) Move(ctx context.Context, taskDir string) (string, error) {
	if c.paneID == "" {
		return "", ErrOutsideHerdr
	}
	t, err := task.ReadTask(taskDir)
	if err != nil {
		return "", fmt.Errorf("read the task: %w", err)
	}
	_, repo, ok := t.Repo()
	if !ok {
		return t.Dir + " has no GitHub repository: the pane isn't moved", nil
	}
	pane, err := c.herdr.GetPane(ctx, c.paneID)
	if err != nil {
		return "", fmt.Errorf("get the pane: %w", err)
	}
	workspaces, err := c.herdr.ListWorkspaces(ctx)
	if err != nil {
		return "", fmt.Errorf("list the workspaces: %w", err)
	}
	w, found := herdr.FindWorkspace(workspaces, repo)
	if found && w.WorkspaceID == pane.WorkspaceID {
		return "The pane is already in the workspace " + w.Label, nil
	}
	return c.move(ctx, pane, repo, w, found)
}

// move moves the pane to a new tab of the workspace w, or to a new workspace named repo when
// the workspace isn't found.
func (c *Controller) move(ctx context.Context, pane *herdr.Pane, repo string, w herdr.Workspace, found bool) (string, error) {
	label, err := c.herdr.TabLabel(ctx, pane.TabID)
	if err != nil {
		return "", fmt.Errorf("get the label of the pane's tab: %w", err)
	}
	if found {
		if err := c.herdr.MovePaneToNewTab(ctx, c.paneID, w.WorkspaceID, label, pane.Focused); err != nil {
			return "", fmt.Errorf("move the pane to the workspace %s: %w", w.Label, err)
		}
		return "Moved the pane to the workspace " + w.Label, nil
	}
	if err := c.herdr.MovePaneToNewWorkspace(ctx, c.paneID, repo, label, pane.Focused); err != nil {
		return "", fmt.Errorf("move the pane to a new workspace %s: %w", repo, err)
	}
	return "Moved the pane to a new workspace " + repo, nil
}
