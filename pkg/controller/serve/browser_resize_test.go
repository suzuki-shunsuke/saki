package serve_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

// The browser tests of resizing the panel by dragging its left edge.

const panelWidthKey = "saki.tasks.panelWidth"

// panelWidths is what the tests check of the panel's width.
type panelWidths struct {
	Window float64 `json:"window"`
	Panel  float64 `json:"panel"`
	Main   float64 `json:"main"`
	// ToastRight is the right edge of the toast, shown for the measurement.
	ToastRight float64 `json:"toastRight"`
	// Handle is true when the handle to drag is shown.
	Handle bool    `json:"handle"`
	Stored *string `json:"stored"`
}

const panelWidthsJS = `(() => {
  const toast = document.getElementById("toast");
  const hidden = toast.hidden;
  toast.hidden = false;
  const toastRight = toast.getBoundingClientRect().right;
  toast.hidden = hidden;
  return {
    window: window.innerWidth,
    panel: document.getElementById("doc-panel").getBoundingClientRect().width,
    main: document.getElementById("main").getBoundingClientRect().width,
    toastRight: toastRight,
    handle: getComputedStyle(document.getElementById("doc-resizer")).display !== "none",
    stored: localStorage.getItem(` + "`" + panelWidthKey + "`" + `),
  };
})()`

func (p *panelPage) widths() *panelWidths {
	p.t.Helper()
	w, err := chromedp.Run(p.ctx, chromedp.Evaluate[*panelWidths](panelWidthsJS))
	if err != nil {
		p.t.Fatal(err)
	}
	return w
}

// checkPanelWidth fails the test unless the panel is want wide and the list and the toast
// take the rest of the window.
func (p *panelPage) checkPanelWidth(label string, want float64) *panelWidths {
	p.t.Helper()
	w := p.widths()
	if math.Abs(w.Panel-want) > 1 || math.Abs(w.Panel+w.Main-w.Window) > 1 ||
		math.Abs(w.ToastRight-(w.Window-w.Panel-16)) > 1 {
		p.t.Errorf("%s: want the panel %v wide, got %+v", label, want, w)
	}
	return w
}

// mouse sends a mouse event of the left button at x, halfway down the page.
func (p *panelPage) mouse(typ input.DispatchMouseEventType, x float64) {
	p.t.Helper()
	params := input.DispatchMouseEventParams{Type: typ, X: x, Y: 400, Button: input.MouseButtonLeft}
	switch typ { //nolint:exhaustive // the other types aren't sent
	case input.DispatchMouseEventTypeMousePressed, input.DispatchMouseEventTypeMouseReleased:
		params.ClickCount = 1
	}
	if typ != input.DispatchMouseEventTypeMouseReleased {
		params.Buttons = 1
	}
	if _, err := chromedp.Call(p.ctx, input.DispatchMouseEvent, params); err != nil {
		p.t.Fatal(err)
	}
}

// press presses the left button on the handle of the panel's edge.
func (p *panelPage) press() float64 {
	p.t.Helper()
	w := p.widths()
	x := w.Window - w.Panel
	p.mouse(input.DispatchMouseEventTypeMousePressed, x)
	return x
}

// moveTo moves the pressed pointer from x to the target in steps, as a hand does.
func (p *panelPage) moveTo(from, to float64) {
	p.t.Helper()
	const steps = 5
	for i := 1; i <= steps; i++ {
		p.mouse(input.DispatchMouseEventTypeMouseMoved, from+(to-from)*float64(i)/steps)
	}
}

// drag drags the panel's edge to x.
func (p *panelPage) drag(x float64) {
	p.t.Helper()
	from := p.press()
	p.moveTo(from, x)
	p.mouse(input.DispatchMouseEventTypeMouseReleased, x)
}

// setPanelRatio writes the saved ratio to localStorage, and opens the page with the panel of
// alpha so that it reads it.
func (p *panelPage) setPanelRatio(value string) {
	p.t.Helper()
	p.eval(fmt.Sprintf("localStorage.setItem(%s, %s)", jsString(panelWidthKey), jsString(value)))
	p.navigate(p.base + "/?task=alpha")
}

func (p *panelPage) viewport(width int64) {
	p.t.Helper()
	p.do(chromedp.EmulateViewport(width, 800))
}

func checkStored(t *testing.T, label string, w *panelWidths, want *string) {
	t.Helper()
	switch {
	case want == nil && w.Stored == nil:
	case want != nil && w.Stored != nil && *w.Stored == *want:
	default:
		t.Errorf("%s: want the saved width %v, got %+v", label, ptrText(want), w)
	}
}

func ptrText(s *string) string {
	if s == nil {
		return "<none>"
	}
	return fmt.Sprintf("%q", *s)
}

func TestBrowserPanelResize(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("dragging resizes the panel and saves the width", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		w := p.checkPanelWidth("default", 600)
		if !w.Handle {
			t.Error("the handle isn't shown")
		}
		checkStored(t, "default", w, nil)

		p.drag(400)
		w = p.checkPanelWidth("dragged", 800)
		if w.Stored == nil || math.Abs(mustFloat(t, *w.Stored)-800.0/1200) > 0.001 {
			t.Errorf("the width isn't saved: %+v", w)
		}

		p.do(chromedp.Reload())
		p.waitPanel("reloaded", shows("Alpha main"))
		p.checkPanelWidth("reloaded", 800)

		p.click("doc-close")
		p.clickDocs("beta")
		p.waitPanel("reopened", shows("Beta main"))
		p.checkPanelWidth("reopened", 800)

		p.viewport(1500)
		p.checkPanelWidth("a wider window", 1000)
	})

	t.Run("the URL opens the panel at the saved width", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		p.setPanelRatio("0.75")
		p.waitPanel("opened", shows("Alpha main"))
		p.checkPanelWidth("opened", 900)
	})

	t.Run("the limits", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.drag(100)
		p.checkPanelWidth("widest", 900)
		p.drag(1150)
		w := p.checkPanelWidth("narrowest", 300)
		checkStored(t, "narrowest", w, new("0.25"))
	})

	t.Run("a broken saved width opens the half", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		for _, v := range []string{"abc", "1.5", "0", "-0.3", ""} {
			p.setPanelRatio(v)
			p.waitPanel("opened", shows("Alpha main"))
			p.checkPanelWidth(fmt.Sprintf("saved %q", v), 600)
		}
	})

	t.Run("a drag which doesn't change the width saves nothing", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		x := p.press()
		p.mouse(input.DispatchMouseEventTypeMouseReleased, x)
		checkStored(t, "a click", p.checkPanelWidth("a click", 600), nil)

		// 0.8 of 1000px is held at 700px by the limit: dragging beyond it changes nothing,
		// and leaves the saved ratio in force when the window is widened.
		p.viewport(1000)
		p.setPanelRatio("0.8")
		p.waitPanel("reopened", shows("Alpha main"))
		p.checkPanelWidth("held", 700)
		p.drag(50)
		checkStored(t, "beyond the limit", p.checkPanelWidth("beyond the limit", 700), new("0.8"))
		p.viewport(1600)
		p.checkPanelWidth("a wider window", 1280)
	})

	t.Run("a narrow window splits in half", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		p.setPanelRatio("0.8")
		p.waitPanel("opened", shows("Alpha main"))
		p.viewport(500)
		w := p.checkPanelWidth("narrow", 250)
		if w.Handle {
			t.Error("the handle is shown in a narrow window")
		}
		p.viewport(1200)
		// 0.8 of 1200px is held at 900px by the limit.
		w = p.checkPanelWidth("wide again", 900)
		checkStored(t, "wide again", w, new("0.8"))
	})

	t.Run("closing the panel cancels the drag", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		x := p.press()
		p.moveTo(x, 400)
		p.checkPanelWidth("dragging", 800)
		p.do(chromedp.KeyEvent("\x1b"))
		if p.panel().Open {
			t.Fatal("Escape didn't close the panel")
		}
		resizing, err := chromedp.Run(p.ctx, chromedp.Evaluate[bool](`document.body.classList.contains("panel-resizing")`))
		if err != nil {
			t.Fatal(err)
		}
		if resizing {
			t.Error("the drag goes on after the panel was closed")
		}
		p.mouse(input.DispatchMouseEventTypeMouseReleased, 400)
		p.clickDocs("alpha")
		p.waitPanel("reopened", shows("Alpha main"))
		checkStored(t, "reopened", p.checkPanelWidth("reopened", 600), nil)
	})

	t.Run("the list keeps its position while dragging", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		p.setPageSize("all")
		p.eval(`document.querySelector('tr[data-dir="filler30"]').scrollIntoView({block: "center"})`)
		p.clickDocs(anchorRow)
		p.waitPanel("opened", shows("filler30 has no document"))
		before := p.anchorTop()
		p.drag(300)
		p.checkPanelWidth("dragged", 900)
		if after := p.anchorTop(); math.Abs(after-before) > 2 {
			t.Errorf("the row moved from %v to %v while dragging", before, after)
		}
	})
}

func mustFloat(t *testing.T, s string) float64 {
	t.Helper()
	var f float64
	if _, err := fmt.Sscan(s, &f); err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return f
}
