package task

import (
	"context"
	"errors"
	"fmt"

	"github.com/suzuki-shunsuke/saki/pkg/herdr"
	"github.com/suzuki-shunsuke/saki/pkg/task"
)

// PaneSetter is what SetPane calls in herdr.
type PaneSetter interface {
	GetPane(ctx context.Context, paneID string) (*herdr.Pane, error)
	TabLabel(ctx context.Context, tabID string) (string, error)
	RenameTab(ctx context.Context, tabID, label string) error
	ListWorkspaces(ctx context.Context) ([]herdr.Workspace, error)
	MovePaneToNewTab(ctx context.Context, paneID, workspaceID, label string, focus bool) error
	MovePaneToNewWorkspace(ctx context.Context, paneID, label, tabLabel string, focus bool) error
}

// SetPaneInput is the input of SetPane.
type SetPaneInput struct {
	ID string
	// OldID is the task id before the task was renamed. It is used only with HasOldID.
	OldID    string
	HasOldID bool
	// PaneID is the herdr pane the command runs in (HERDR_PANE_ID), or empty outside herdr.
	PaneID string
}

// SetPane names the tab of the pane in.PaneID after the task, and moves the pane to the
// workspace of the task's repository, the workspace saki serve creates the tabs of the task's
// sessions in. Only a tab whose label is that of the new task form, of the task, or of its old
// task id is touched, so that a name someone else gave isn't overwritten.
func (c *Controller) SetPane(ctx context.Context, in *SetPaneInput, h PaneSetter) error {
	if err := checkSetPaneInput(in); err != nil {
		return err
	}
	if in.PaneID == "" {
		fmt.Fprintln(c.stdout, "Nothing was changed: the command isn't running in a herdr pane")
		return nil
	}
	dir, err := c.taskDir(in.ID)
	if err != nil {
		return err
	}
	t, err := task.ReadTask(dir)
	if err != nil {
		return fmt.Errorf("read the task: %w", err)
	}
	// The tab is that of the pane now. HERDR_TAB_ID isn't used, because it's the closed tab after
	// the pane is moved.
	pane, err := h.GetPane(ctx, in.PaneID)
	if err != nil {
		return fmt.Errorf("get the pane: %w", err)
	}
	named, err := c.nameTab(ctx, in, pane.TabID, h)
	if err != nil || !named {
		return err
	}
	return c.movePane(ctx, in.PaneID, pane, t, task.TabLabel(in.ID), h)
}

// nameTab names the tab after the task, and reports whether the tab has the name of the task
// now. It is false when the tab has a name that must not be overwritten.
func (c *Controller) nameTab(ctx context.Context, in *SetPaneInput, tabID string, h PaneSetter) (bool, error) {
	current, err := h.TabLabel(ctx, tabID)
	if err != nil {
		return false, fmt.Errorf("get the label of the pane's tab: %w", err)
	}
	label := task.TabLabel(in.ID)
	if current == label {
		return true, nil
	}
	if current != task.NewTaskTabLabel && (!in.HasOldID || current != task.TabLabel(in.OldID)) {
		fmt.Fprintf(c.stdout, "Nothing was changed: the tab is named %q, not %q or %q\n", current, task.NewTaskTabLabel, label)
		return false, nil
	}
	// Renamed before the pane is moved, so that the tab tells the task even if moving fails.
	if err := h.RenameTab(ctx, tabID, label); err != nil {
		return false, fmt.Errorf("rename the tab to %q: %w", label, err)
	}
	fmt.Fprintf(c.stdout, "Renamed the tab from %q to %q\n", current, label)
	return true, nil
}

func checkSetPaneInput(in *SetPaneInput) error {
	if err := checkID(in.ID); err != nil {
		return err
	}
	if !in.HasOldID {
		return nil
	}
	if err := checkID(in.OldID); err != nil {
		return fmt.Errorf("the old task id: %w", err)
	}
	if in.OldID == in.ID {
		return errors.New("the old task id is the same as the task id")
	}
	return nil
}

// movePane moves the pane to a new tab labeled label of the workspace named after the
// repository of the task t, creating the workspace when there is none. The new tab is brought
// to the front only when the pane was in front, so that a human working in another pane isn't
// taken away from it.
func (c *Controller) movePane(ctx context.Context, paneID string, pane *herdr.Pane, t *task.Task, label string, h PaneSetter) error {
	_, repo, ok := t.Repo()
	if !ok {
		fmt.Fprintln(c.stdout, "The pane wasn't moved: the task has no GitHub repository")
		return nil
	}
	workspaces, err := h.ListWorkspaces(ctx)
	if err != nil {
		return fmt.Errorf("list the workspaces: %w", err)
	}
	w, found := herdr.FindWorkspace(workspaces, repo)
	if !found {
		if err := h.MovePaneToNewWorkspace(ctx, paneID, repo, label, pane.Focused); err != nil {
			return fmt.Errorf("move the pane to a new workspace %s: %w", repo, err)
		}
		fmt.Fprintf(c.stdout, "Moved the pane to a new workspace %s\n", repo)
		return nil
	}
	if w.WorkspaceID == pane.WorkspaceID {
		fmt.Fprintf(c.stdout, "The pane wasn't moved: it's already in the workspace %s\n", w.Label)
		return nil
	}
	if err := h.MovePaneToNewTab(ctx, paneID, w.WorkspaceID, label, pane.Focused); err != nil {
		return fmt.Errorf("move the pane to the workspace %s: %w", w.Label, err)
	}
	fmt.Fprintf(c.stdout, "Moved the pane to the workspace %s\n", w.Label)
	return nil
}
