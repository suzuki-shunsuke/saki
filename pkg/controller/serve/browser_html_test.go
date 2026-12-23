package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// frameHook lets the tests run JavaScript in an HTML document shown in the panel, which the
// page can't look into: the document runs the code sent to it, and sends back the result.
const frameHook = `<script>
addEventListener("message", async (e) => {
  if (e.data.code === undefined) {
    return;
  }
  let result;
  try {
    result = await (0, eval)(e.data.code);
  } catch (err) {
    result = "error: " + err.name;
  }
  parent.postMessage({ id: e.data.id, result: JSON.stringify(result ?? null) }, "*");
});
</script>
`

// htmlDoc returns an HTML document with the body, long enough to scroll.
func htmlDoc(body string) string {
	return "<!DOCTYPE html>\n" + frameHook + body +
		"\n<div style=\"height: 3000px\"></div>\n<h2 id=\"end\">End</h2>\n<div style=\"height: 3000px\"></div>\n"
}

// frame evaluates the expression in the HTML document shown, and stores the result in v. It
// reports false when the document doesn't answer, such as while it's loading.
func (p *panelPage) frame(expression string, v any) bool {
	p.t.Helper()
	got, err := chromedp.Run(p.ctx, chromedp.Evaluate[string](fmt.Sprintf(`new Promise((resolve) => {
  const frame = document.querySelector("#doc-body iframe");
  if (frame === null) {
    resolve("");
    return;
  }
  const id = Math.random();
  const listener = (e) => {
    if (e.source === frame.contentWindow && e.data.id === id) {
      done(e.data.result);
    }
  };
  const done = (result) => {
    removeEventListener("message", listener);
    resolve(result);
  };
  addEventListener("message", listener);
  setTimeout(() => done(""), 1000);
  frame.contentWindow.postMessage({ id, code: %s }, "*");
})`, jsString(expression)), chromedp.EvalAwaitPromise))
	if err != nil {
		p.t.Fatal(err)
	}
	if got == "" {
		return false
	}
	if err := json.Unmarshal([]byte(got), v); err != nil {
		p.t.Fatal(err)
	}
	return true
}

// waitFrame waits until the expression is want in the HTML document shown.
func (p *panelPage) waitFrame(label, expression, want string) {
	p.t.Helper()
	// The page waits before it replaces an iframe which doesn't answer.
	deadline := time.Now().Add(3 * waitTimeout)
	for {
		var got string
		if p.frame("(async () => String("+expression+"))()", &got) && got == want {
			return
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: %s is %q, want %q", label, expression, got, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

const frameHeading = `document.querySelector("h1")?.textContent`

// openHTML opens the panel on page.html of the task alpha.
func openHTML(t, top *testing.T, b *testBrowser, content string) *panelPage {
	t.Helper()
	p := openPanel(t, top, b, "")
	writePanelDoc(t, p.tasksDir, "alpha", "page.html", content)
	p.navigate(p.base + "/?task=alpha&doc=page.html")
	return p
}

func TestBrowserPanelHTML(t *testing.T) { //nolint:funlen,cyclop,maintidx // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)

	t.Run("documents of any name", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		writePanelDoc(t, p.tasksDir, "alpha", "notes.md", "# Alpha notes\n")
		writePanelDoc(t, p.tasksDir, "alpha", "page.html", htmlDoc("<h1>Page</h1>"))
		s := p.waitPanel("added", func(s *panelState) bool { return len(s.Docs) == 5 })
		if got := strings.Join(s.Docs, ","); got != "README.md,details.md,pr-explanation.md,notes.md,page.html" || s.Shown != "README.md" {
			t.Errorf("unexpected documents: %+v", s)
		}
		p.chooseDoc("page.html")
		p.waitFrame("HTML", frameHeading, "Page")
		if s := p.panel(); s.URLDoc == nil || *s.URLDoc != "page.html" || s.WindowScrolls {
			t.Errorf("unexpected panel: %+v", s)
		}
		p.chooseDoc("notes.md")
		p.waitPanel("Markdown after HTML", shows("Alpha notes"))
	})

	t.Run("a document in a sub directory", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "")
		writePanelDoc(t, p.tasksDir, "alpha/sub", "a #1.html", htmlDoc("<h1>Sub</h1>"))
		p.navigate(p.base + "/?task=alpha&doc=sub%2Fa+%231.html")
		p.waitFrame("restored", frameHeading, "Sub")
		if s := p.panel(); s.Shown != "sub/a #1.html" {
			t.Errorf("unexpected panel: %+v", s)
		}
	})

	t.Run("the document can't use saki serve", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc("<h1>Page</h1>"))
		p.waitFrame("opened", frameHeading, "Page")
		p.waitFrame("the page", `(() => { try { return parent.document.title; } catch (err) { return err.name; } })()`, "SecurityError")
		p.waitFrame("reading saki serve", `await fetch("/tasks/alpha/docs").then((r) => r.text()).then(() => "read", (err) => err.name)`, "TypeError")
		p.waitFrame("sending to saki serve", `await fetch("/open", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }).then(() => "sent", (err) => err.name)`, "TypeError")
	})

	t.Run("a change keeps the scroll position", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc("<h1>Page</h1><a href=\"#end\">end</a>"))
		p.waitFrame("opened", frameHeading, "Page")
		// The browser alone would go back to the fragment.
		p.waitFrame("link", `(document.querySelector("a").click(), location.hash)`, "#end")
		p.waitFrame("scrolled", `(scrollTo(0, 1234), scrollY)`, "1234")
		p.markBody()
		writePanelDoc(t, p.tasksDir, "alpha", "page.html", htmlDoc("<h1>Page 2</h1>"))
		p.waitFrame("updated", frameHeading, "Page 2")
		p.waitFrame("position", `scrollY`, "1234")
		if s := p.panel(); !s.SameBody {
			t.Error("the iframe was replaced")
		}
		// The next change is shown too.
		writePanelDoc(t, p.tasksDir, "alpha", "page.html", htmlDoc("<h1>Page 3</h1>"))
		p.waitFrame("updated again", frameHeading, "Page 3")
		p.waitFrame("position again", `scrollY`, "1234")
	})

	t.Run("a change keeps the scroll position of an element", func(t *testing.T) {
		t.Parallel()
		doc := func(title string) string {
			return htmlDoc("<main style=\"height: 300px; overflow: auto\"><h1>" + title + "</h1><div style=\"height: 3000px\"></div></main>")
		}
		p := openHTML(t, t, b, doc("Page"))
		p.waitFrame("opened", frameHeading, "Page")
		p.waitFrame("scrolled", `(document.querySelector("main").scrollTop = 1000, document.querySelector("main").scrollTop)`, "1000")
		writePanelDoc(t, p.tasksDir, "alpha", "page.html", doc("Page 2"))
		p.waitFrame("updated", frameHeading, "Page 2")
		p.waitFrame("position", `document.querySelector("main").scrollTop`, "1000")
	})

	t.Run("a document slow to load keeps the scroll position", func(t *testing.T) {
		t.Parallel()
		// The image is served after the page would replace an iframe which doesn't answer.
		slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(4 * time.Second)
			w.WriteHeader(http.StatusNotFound)
		}))
		t.Cleanup(slow.Close)
		p := openHTML(t, t, b, htmlDoc("<h1>Page</h1>"))
		p.waitFrame("opened", frameHeading, "Page")
		p.waitFrame("scrolled", `(scrollTo(0, 1234), scrollY)`, "1234")
		p.markBody()
		writePanelDoc(t, p.tasksDir, "alpha", "page.html", htmlDoc("<h1>Page 2</h1><img src=\""+slow.URL+"/x.png\">"))
		p.waitFrame("updated", frameHeading, "Page 2")
		p.waitFrame("position", `scrollY`, "1234")
		if s := p.panel(); !s.SameBody {
			t.Error("the iframe was replaced")
		}
	})

	t.Run("a document which left the iframe is updated", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc("<h1>Page</h1>"))
		p.waitFrame("opened", frameHeading, "Page")
		p.waitFrame("left", `(setTimeout(() => location.replace("details.md")), "leaving")`, "leaving")
		time.Sleep(500 * time.Millisecond)
		writePanelDoc(t, p.tasksDir, "alpha", "page.html", htmlDoc("<h1>Page 2</h1>"))
		p.waitFrame("updated", frameHeading, "Page 2")
	})

	t.Run("a document written halfway is updated", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc("<h1>Half</h1>")+"<!-- ")
		p.waitFrame("opened", frameHeading, "Half")
		writePanelDoc(t, p.tasksDir, "alpha", "page.html", htmlDoc("<h1>Whole</h1>"))
		p.waitFrame("updated", frameHeading, "Whole")
	})

	t.Run("the update waits while text in the document is selected", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc("<h1>Page</h1>"))
		p.waitFrame("opened", frameHeading, "Page")
		p.eval(`document.querySelector("#doc-body iframe").focus()`)
		p.waitFrame("selected", `(getSelection().selectAllChildren(document.querySelector("h1")), getSelection().isCollapsed)`, "false")
		writePanelDoc(t, p.tasksDir, "alpha", "page.html", htmlDoc("<h1>Page 2</h1>"))
		time.Sleep(5 * panelInterval)
		p.waitFrame("not updated", frameHeading, "Page")
		p.waitFrame("unselected", `(getSelection().removeAllRanges(), getSelection().isCollapsed)`, "true")
		p.waitFrame("updated", frameHeading, "Page 2")
	})

	t.Run("links", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc(`<h1>Page</h1><a id="hash" href="#end">end</a> <a id="web" href="https://example.com/">web</a> <a id="rel" href="details.md">rel</a>`))
		p.waitFrame("opened", frameHeading, "Page")
		p.clickDocs("beta")
		p.waitPanel("beta", shows("Beta main"))
		p.clickDocs("alpha")
		p.waitPanel("alpha", shows("Alpha main"))
		p.chooseDoc("page.html")
		p.waitFrame("chosen", frameHeading, "Page")
		p.waitFrame("hash", `(document.getElementById("hash").click(), location.hash)`, "#end")
		p.waitFrame("hash scrolled", `scrollY > 1000`, "true")
		p.waitFrame("relative", `(document.getElementById("rel").click(), location.pathname)`, "/tasks/alpha/docs/page.html")
		// The click is stopped after the script of saki serve has handled it, so that the test
		// doesn't open the site.
		p.waitFrame("web", `(() => {
  const a = document.getElementById("web");
  let prevented;
  addEventListener("click", (e) => { prevented = e.defaultPrevented; e.preventDefault(); }, { once: true });
  a.click();
  return [prevented, a.target, a.rel].join(" ");
})()`, "false _blank noopener noreferrer")
		p.waitFrame("still shown", frameHeading, "Page")
		// Moving in the document isn't in the history: going back shows the task before.
		p.eval(`history.back()`)
		p.waitPanel("back", shows("Beta main"))
	})

	t.Run("links of SVG, the middle button, and base", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc(`<base href="https://example.invalid/"><h1>Page</h1><a id="hash" href="#end">end</a> <a id="rel" href="details.md">rel</a>
<svg xmlns:xlink="http://www.w3.org/1999/xlink"><a id="svg-rel" xlink:href="details.md"><text>rel</text></a><a id="svg-web" xlink:href="https://example.com/"><text>web</text></a></svg>`))
		p.waitFrame("opened", frameHeading, "Page")
		// click returns whether the default of the click was prevented.
		click := func(id, event string, button int) string {
			return fmt.Sprintf(`!document.getElementById(%s).dispatchEvent(new MouseEvent(%s, { bubbles: true, cancelable: true, button: %d }))`,
				jsString(id), jsString(event), button)
		}
		p.waitFrame("SVG relative", click("svg-rel", "click", 0), "true")
		p.waitFrame("SVG web", `(() => {
  const opened = [];
  window.open = (...args) => { opened.push(...args); };
  const prevented = `+click("svg-web", "click", 0)+`;
  return [prevented, ...opened].join(" ");
})()`, "true https://example.com/ _blank noopener,noreferrer")
		p.waitFrame("middle", click("rel", "auxclick", 1), "true")
		p.waitFrame("hash", `(document.getElementById("hash").click(), location.hash)`, "#end")
		p.waitFrame("still shown", frameHeading, "Page")
	})

	t.Run("Escape", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc("<h1>Page</h1>"))
		p.waitFrame("opened", frameHeading, "Page")
		p.waitFrame("handled by the document", `(() => {
  addEventListener("keydown", (e) => e.preventDefault(), { once: true, capture: true });
  document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true, bubbles: true }));
  return "sent";
})()`, "sent")
		time.Sleep(200 * time.Millisecond)
		if !p.panel().Open {
			t.Fatal("Escape handled by the document closed the panel")
		}
		p.eval(`document.querySelector("#doc-body iframe").focus()`)
		// Closing the panel removes the iframe the key is sent to, and Chrome may then never
		// answer that the key was handled. Whether it was is told by the panel.
		ctx, cancel := context.WithTimeout(p.ctx, time.Second)
		defer cancel()
		if err := chromedp.Do(ctx, chromedp.KeyEvent("\x1b")); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		p.waitPanel("closed", func(s *panelState) bool { return !s.Open })
	})

	t.Run("Escape in the selectbox", func(t *testing.T) {
		t.Parallel()
		p := openPanel(t, t, b, "?task=alpha")
		p.waitPanel("opened", shows("Alpha main"))
		p.eval(`document.getElementById("doc-select").focus()`)
		p.do(chromedp.KeyEvent("\x1b"))
		p.waitPanel("closed from the selectbox", func(s *panelState) bool { return !s.Open })
	})

	t.Run("the theme and the size", func(t *testing.T) {
		t.Parallel()
		p := openHTML(t, t, b, htmlDoc("<h1>Page</h1>"))
		p.waitFrame("opened", frameHeading, "Page")
		for _, theme := range []string{"dark", "light"} {
			p.eval(`document.documentElement.dataset.theme = ` + jsString(theme))
			p.waitFrame(theme, `matchMedia("(prefers-color-scheme: dark)").matches`, strconv.FormatBool(theme == "dark"))
		}
		p.waitFrame("width", `innerWidth`, "599")
		// The panel follows a drag over the document.
		p.drag(400)
		p.checkPanelWidth("dragged", 800)
		p.waitFrame("dragged width", `innerWidth`, "799")
	})
}
