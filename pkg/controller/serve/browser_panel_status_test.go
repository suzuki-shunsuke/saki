package serve_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// The browser tests of the status and the status_detail the panel shows under the task's name.

// panelStatus returns the text the panel shows for the status, or "" when it's hidden.
func (p *panelPage) panelStatus() string {
	p.t.Helper()
	s, err := chromedp.Run(p.ctx, chromedp.Evaluate[string](`(() => {
  if (document.getElementById("doc-task-status").hidden) {
    return "";
  }
  const text = (id) => document.getElementById(id).textContent.trim();
  return text("doc-task-status-value") + "|" + text("doc-task-status-detail");
})()`))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

func (p *panelPage) waitPanelStatus(label, want string) {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		got := p.panelStatus()
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: the status is %q, want %q", label, got, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// writeTaskYAML replaces the task.yaml of the task at once, so that the page never reads it
// half written.
func (p *panelPage) writeTaskYAML(dir, content string) {
	p.t.Helper()
	path := filepath.Join(p.tasksDir, dir, "task.yaml")
	tmp := filepath.Join(p.tasksDir, dir, ".task.yaml.tmp")
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		p.t.Fatal(err)
	}
}

func TestBrowserPanelStatus(t *testing.T) {
	t.Parallel()
	b := startBrowser(t)
	p := openPanel(t, t, b, "?task=alpha")
	p.waitPanel("opened", shows("Alpha main"))
	if s := p.panelStatus(); s != "" {
		t.Errorf("a status is shown for a task without one: %q", s)
	}

	p.writeTaskYAML("alpha", "name: Alpha\nstatus: agent-impl\n")
	p.waitPanelStatus("the status is set", "agent-impl|")
	p.writeTaskYAML("alpha", "name: Alpha\nstatus: pending\nstatus_detail: 'wait for [beta](../beta/README.md) <b>x</b>'\n")
	p.waitPanelStatus("the detail is set", "pending|wait for beta <b>x</b>")

	// A link in the detail opens the task in the panel, which has no status.
	p.eval(`document.querySelector("#doc-task-status-detail a").click()`)
	p.waitPanel("the link", shows("Beta main"))
	p.waitPanelStatus("another task", "")

	p.clickDocs("alpha")
	p.waitPanelStatus("back", "pending|wait for beta <b>x</b>")
	if err := os.RemoveAll(filepath.Join(p.tasksDir, "alpha")); err != nil {
		t.Fatal(err)
	}
	p.waitPanel("removed", shows("alpha isn't found"))
	p.waitPanelStatus("a task which doesn't exist", "")
}
