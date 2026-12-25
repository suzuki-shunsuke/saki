package serve_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/google/go-cmp/cmp"
)

// The browser tests of the explain PR button of the panel, which asks for the PR Explanation
// of a pull request of the task shown.

const (
	explainPR2 = "https://github.com/o/r/pull/2"
	explainPR3 = "https://github.com/o/r/pull/3"
)

// explainBrowserTasks writes the tasks of the tests: one with a pull request, two with two of
// them, none without, and review, a review of pr-review.
func explainBrowserTasks(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	writeBrowserTask(t, dir, "one", "name: One\npull_requests:\n  - "+explainPR+"\n")
	writeBrowserTask(t, dir, "two", twoPullRequests)
	writeBrowserTask(t, dir, "none", "name: None\npull_requests:\n  - https://example.com/x\n")
	writeBrowserTask(t, dir, "review", "name: Review\ntype: pr-review\npull_requests:\n  - "+explainPR+"\n")
	return dir
}

const twoPullRequests = "name: Two\npull_requests:\n  - " + explainPR + "\n  - " + explainPR2 + "\n"

// explainState is what the tests check of the button and its selectbox.
type explainState struct {
	Shown       bool     `json:"shown"`
	Label       string   `json:"label"`
	Disabled    bool     `json:"disabled"`
	SelectShown bool     `json:"selectShown"`
	Options     []string `json:"options"`
	Value       string   `json:"value"`
}

func (p *browserPage) explainState() explainState {
	p.t.Helper()
	s, err := chromedp.Run(p.ctx, chromedp.Evaluate[explainState](`(() => {
  const b = document.getElementById("doc-explain-button");
  const s = document.getElementById("doc-explain-pr");
  return { shown: b.offsetParent !== null, label: b.textContent, disabled: b.disabled, selectShown: s.offsetParent !== null, options: [...s.options].map((o) => o.textContent), value: s.value };
})()`))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

func (p *browserPage) waitExplain(label string, cond func(explainState) bool) explainState {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		s := p.explainState()
		if cond(s) {
			return s
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: the button is %+v", label, s)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (p *browserPage) choosePR(u string) {
	p.t.Helper()
	p.eval(`(() => { const s = document.getElementById("doc-explain-pr"); s.value = "` + u + `"; s.dispatchEvent(new Event("change")); })()`)
}

func (p *browserPage) clickExplain() {
	p.t.Helper()
	p.eval(`document.getElementById("doc-explain-button").click()`)
}

func explainShown(s explainState) bool { return s.Shown }

func explainBody(dir, pr string) map[string]any {
	return map[string]any{"task": dir, "pull_request": pr}
}

func TestBrowserExplain(t *testing.T) { //nolint:funlen,cyclop // one scenario per subtest
	t.Parallel()
	e := &requestEnv{b: startBrowser(t), top: t, tasksDir: explainBrowserTasks(t)}

	t.Run("one pull request", func(t *testing.T) {
		t.Parallel()
		p := e.openAt(t, "?task=one")
		s := p.waitExplain("the panel is opened", explainShown)
		if s.Label != "explain PR" || s.Disabled || s.SelectShown {
			t.Fatalf("the button is %+v, want explain PR without the selectbox", s)
		}
		r := held(result("requested", "Asked"))
		p.fake.reply("/explain", r)
		p.clearToast()
		before := p.state().FetchCount
		p.clickExplain()
		<-r.received
		if s := p.explainState(); s.Label != "Requesting..." || !s.Disabled {
			t.Errorf("the button is %+v while waiting, want Requesting... disabled", s)
		}
		p.clickExplain()
		if got := p.state().FetchCount; got != before+1 {
			t.Errorf("fetch is called %d times, want 1", got-before)
		}
		close(r.release)
		if got := p.waitToast(); got != "Asked" {
			t.Errorf("toast = %q, want Asked", got)
		}
		p.waitExplain("after the reply", func(s explainState) bool { return s.Label == "explain PR" && !s.Disabled })
		p.checkRequests("requests", fakeRequest{Path: "/explain", Body: explainBody("one", explainPR)})
	})

	t.Run("the request fails", func(t *testing.T) {
		t.Parallel()
		p := e.openAt(t, "?task=one")
		p.waitExplain("the panel is opened", explainShown)
		p.fake.reply("/explain", &fakeReply{cut: true})
		p.clearToast()
		p.clickExplain()
		if got := p.waitToast(); !strings.HasPrefix(got, failedRequest) {
			t.Errorf("toast = %q, want the error of the fetch", got)
		}
		p.waitExplain("after the failure", func(s explainState) bool { return s.Label == "explain PR" && !s.Disabled })
	})

	t.Run("two pull requests", func(t *testing.T) {
		t.Parallel()
		p := e.openAt(t, "?task=two")
		s := p.waitExplain("the panel is opened", explainShown)
		want := explainState{Shown: true, Label: "explain PR", SelectShown: true, Options: []string{"o/r#1", "o/r#2"}, Value: explainPR2}
		if diff := cmp.Diff(want, s); diff != "" {
			t.Fatalf("the last one should be chosen (-want +got):\n%s", diff)
		}
		p.fake.reply("/explain", result("started", "Last"), result("started", "First"))
		p.clearToast()
		p.clickExplain()
		p.waitToast()
		p.waitExplain("after the reply", func(s explainState) bool { return !s.Disabled })
		p.choosePR(explainPR)
		p.clearToast()
		p.clickExplain()
		p.waitToast()
		p.checkRequests("requests",
			fakeRequest{Path: "/explain", Body: explainBody("two", explainPR2)},
			fakeRequest{Path: "/explain", Body: explainBody("two", explainPR)})
	})

	t.Run("tasks without the button", func(t *testing.T) {
		t.Parallel()
		p := e.openAt(t, "?task=one")
		p.waitExplain("the panel is opened", explainShown)
		for _, dir := range []string{"none", "review"} {
			p.eval(`document.querySelector('tr[data-dir="one"] .docs-button').click()`)
			p.waitExplain("one", explainShown)
			p.eval(`document.querySelector('tr[data-dir="` + dir + `"] .docs-button').click()`)
			p.waitExplain(dir, func(s explainState) bool { return !s.Shown && !s.SelectShown })
		}
	})
}

// TestBrowserExplainReload checks the pull request chosen when the automatic update adds one.
func TestBrowserExplainReload(t *testing.T) {
	t.Parallel()
	top, b := t, startBrowser(t)
	const added = twoPullRequests + "  - " + explainPR3 + "\n"
	tests := []struct {
		name   string
		choose string
		want   string
	}{
		{name: "the chosen one is kept", choose: explainPR, want: explainPR},
		{name: "the last one until the human chooses", want: explainPR3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := explainBrowserTasks(t)
			p := openReloadAt(t, top, b, dir, 100*time.Millisecond, "/?task=two")
			p.waitExplain("the panel is opened", explainShown)
			if tt.choose != "" {
				p.choosePR(tt.choose)
			}
			writeBrowserTask(t, dir, "two", added)
			s := p.waitExplain("a pull request is added", func(s explainState) bool { return len(s.Options) == 3 })
			if s.Value != tt.want {
				t.Errorf("%s is chosen, want %s", s.Value, tt.want)
			}
		})
	}
}
