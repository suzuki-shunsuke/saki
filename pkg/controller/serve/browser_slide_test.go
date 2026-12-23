package serve_test

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/suzuki-shunsuke/saki/flows"
)

// The slide tests check the JavaScript of the template of the slide skill, shown in the panel
// as a task's HTML document: in an iframe of the sandbox, as a human sees a slide in saki serve.

// slideState is the page shown and the hash, e.g. "2#2".
const slideState = `[...document.querySelectorAll(".slide")].findIndex((s) => s.classList.contains("active")) + 1 + location.hash`

// openSlide opens the panel on the template of the slide skill, with frameHook added so that
// the test can run JavaScript in it.
func openSlide(t *testing.T, b *testBrowser) *panelPage {
	t.Helper()
	b2, err := fs.ReadFile(flows.FS, "slide/templates/slide.html")
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(string(b2), "<head>\n", "<head>\n"+frameHook, 1)
	if doc == string(b2) {
		t.Fatal("the template has no <head>")
	}
	p := openHTML(t, t, b, doc)
	// The window of headless Chrome is smaller than the viewport the panel tests emulate, and a
	// click outside the window doesn't reach the iframe.
	w, err := chromedp.Call(p.ctx, browser.GetWindowForTarget, browser.GetWindowForTargetParams{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := chromedp.Call(p.ctx, browser.SetWindowBounds, browser.SetWindowBoundsParams{
		WindowID: w.WindowID,
		Bounds:   &browser.Bounds{Width: 1400, Height: 1000},
	}); err != nil {
		t.Fatal(err)
	}
	p.do(chromedp.EmulateViewport(1200, 800))
	// Headless Chrome doesn't promise the focus to a tab, while the subtests open tabs in
	// parallel.
	if _, err := chromedp.Call(p.ctx, emulation.SetFocusEmulationEnabled, emulation.SetFocusEmulationEnabledParams{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	p.waitFrame("opened", slideState, "1#1")
	return p
}

type rect struct {
	Left   float64 `json:"left"`
	Top    float64 `json:"top"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// frameRect returns the rectangle of the iframe of the panel in the page.
func (p *panelPage) frameRect() rect {
	p.t.Helper()
	r, err := chromedp.Run(p.ctx, chromedp.Evaluate[rect](`(() => {
  const r = document.querySelector("#doc-body iframe").getBoundingClientRect();
  return { left: r.left, top: r.top, width: r.width, height: r.height };
})()`))
	if err != nil {
		p.t.Fatal(err)
	}
	return r
}

// elementRect returns the rectangle of the element of the selector in the slide, in the page.
func (p *panelPage) elementRect(selector string) rect {
	p.t.Helper()
	var r rect
	if !p.frame(fmt.Sprintf(`(() => {
  const r = document.querySelector(%s).getBoundingClientRect();
  return { left: r.left, top: r.top, width: r.width, height: r.height };
})()`, jsString(selector)), &r) {
		p.t.Fatalf("the slide doesn't answer for %s", selector)
	}
	f := p.frameRect()
	r.Left += f.Left
	r.Top += f.Top
	return r
}

// clickSlide clicks the slide at the ratio x of its width, halfway down, as a mouse does.
func (p *panelPage) clickSlide(x float64) {
	p.t.Helper()
	f := p.frameRect()
	p.do(chromedp.MouseClickXY(f.Left+f.Width*x, f.Top+f.Height*0.7))
}

// key presses the key in the focused document.
func (p *panelPage) key(key string, opts ...chromedp.KeyOption) {
	p.t.Helper()
	p.do(chromedp.KeyEvent(key, opts...))
}

// stopLinks keeps the links of the slide from opening, after the slide has handled the click,
// and counts the clicks on them in window.sakiTestLinks.
const stopLinks = `(() => {
  window.sakiTestLinks = 0;
  for (const a of document.querySelectorAll("a")) {
    a.addEventListener("click", (e) => { window.sakiTestLinks++; e.preventDefault(); });
  }
  return "stopped";
})()`

func TestBrowserSlide(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("keys", func(t *testing.T) {
		t.Parallel()
		p := openSlide(t, b)
		p.eval(`document.querySelector("#doc-body iframe").focus()`)
		steps := []struct {
			key  string
			opts []chromedp.KeyOption
			want string
		}{
			{key: kb.ArrowRight, want: "2#2"},
			{key: " ", want: "3#3"},
			{key: kb.Enter, want: "4#4"},
			{key: kb.ArrowLeft, want: "3#3"},
			{key: " ", opts: []chromedp.KeyOption{chromedp.KeyModifiers(chromedp.ModifierShift)}, want: "2#2"},
			{key: kb.ArrowRight, opts: []chromedp.KeyOption{chromedp.KeyModifiers(chromedp.ModifierAlt)}, want: "2#2"},
			{key: kb.ArrowRight, opts: []chromedp.KeyOption{chromedp.KeyModifiers(chromedp.ModifierCtrl)}, want: "2#2"},
			{key: kb.ArrowRight, opts: []chromedp.KeyOption{chromedp.KeyModifiers(chromedp.ModifierMeta)}, want: "2#2"},
			{key: kb.End, want: "6#6"},
			{key: kb.ArrowRight, want: "6#6"},
			{key: kb.Home, want: "1#1"},
			{key: kb.ArrowLeft, want: "1#1"},
		}
		for i, s := range steps {
			p.key(s.key, s.opts...)
			p.waitFrame(fmt.Sprintf("step %d (%q)", i, s.key), slideState, s.want)
		}
	})

	t.Run("clicks", func(t *testing.T) {
		t.Parallel()
		p := openSlide(t, b)
		// A click while the slide doesn't have the focus, such as the first click into the
		// panel, doesn't turn the page. Whether the click moves the focus into the iframe isn't
		// checked: headless Chrome doesn't promise it, so the focus is moved by the test.
		p.eval(`document.getElementById("doc-select").focus()`)
		p.waitFrame("not focused", `document.hasFocus()`, "false")
		p.clickSlide(0.8)
		p.waitFrame("first click", slideState, "1#1")
		p.eval(`document.querySelector("#doc-body iframe").focus()`)
		p.waitFrame("focused", `document.hasFocus()`, "true")
		p.clickSlide(0.8)
		p.waitFrame("right", slideState, "2#2")
		p.clickSlide(0.8)
		p.waitFrame("right again", slideState, "3#3")
		p.clickSlide(0.1)
		p.waitFrame("left third", slideState, "2#2")
		// A drag selecting text doesn't turn the page.
		r := p.elementRect(".slide.active h2")
		y := r.Top + r.Height/2
		p.do(
			chromedp.MouseEvent(input.DispatchMouseEventTypeMousePressed, r.Left+2, y, chromedp.ButtonLeft, chromedp.ClickCount(1)),
			chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, r.Left+60, y, chromedp.ButtonLeft),
			chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, r.Left+120, y, chromedp.ButtonLeft),
			chromedp.MouseEvent(input.DispatchMouseEventTypeMouseReleased, r.Left+120, y, chromedp.ButtonLeft, chromedp.ClickCount(1)),
		)
		p.waitFrame("selected", `getSelection().toString().length > 0`, "true")
		p.waitFrame("drag", slideState, "2#2")
	})

	t.Run("links", func(t *testing.T) {
		t.Parallel()
		p := openSlide(t, b)
		p.waitFrame("web links open in a new tab", `[...document.querySelectorAll('a[href^="https:"]')].map((a) => a.target + " " + a.rel).join()`, "_blank noopener")
		p.waitFrame("stopped", stopLinks, "stopped")
		p.waitFrame("second page", `(location.hash = "#2", "")`, "")
		p.waitFrame("moved", slideState, "2#2")
		p.eval(`document.querySelector("#doc-body iframe").focus()`)
		// Enter on a link chosen with Tab opens the link, and Space still turns the page.
		p.key(kb.Tab)
		p.waitFrame("chosen with Tab", `document.activeElement.tagName`, "A")
		p.key(kb.Enter)
		p.waitFrame("opened", `window.sakiTestLinks`, "1")
		p.waitFrame("Enter on the link", slideState, "2#2")
		p.key(" ")
		p.waitFrame("Space on the link", slideState, "3#3")
		p.key(kb.ArrowLeft)
		p.waitFrame("back", slideState, "2#2")
		// A click on a link doesn't turn the page, and Enter after it does.
		r := p.elementRect(".slide.active a")
		p.do(chromedp.MouseClickXY(r.Left+r.Width/2, r.Top+r.Height/2))
		p.waitFrame("clicked", `window.sakiTestLinks`, "2")
		p.waitFrame("click on the link", slideState, "2#2")
		p.waitFrame("not focused", `document.activeElement === document.body`, "true")
		p.key(kb.Enter)
		p.waitFrame("Enter after the click", slideState, "3#3")
		p.waitFrame("not opened again", `window.sakiTestLinks`, "2")
	})

	t.Run("hash", func(t *testing.T) {
		t.Parallel()
		p := openSlide(t, b)
		p.waitFrame("changed", `(location.hash = "#4", "")`, "")
		p.waitFrame("moved", slideState, "4#4")
		p.waitFrame("out of range", `(location.hash = "#99", "")`, "")
		p.waitFrame("last", slideState, "6#6")
		// The page is read from the hash when the slide is loaded, such as when saki serve
		// reloads it.
		p.waitFrame("set", `(history.replaceState(null, "", "#3"), setTimeout(() => location.reload()), "")`, "")
		p.waitFrame("reloaded", slideState, "3#3")
	})
}
