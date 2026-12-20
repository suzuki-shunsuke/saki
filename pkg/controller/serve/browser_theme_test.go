package serve_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/google/go-cmp/cmp"
)

// The browser tests of the theme: light, dark, or following the OS setting.

const (
	themeKey = "saki.tasks.theme"
	// lightBg and darkBg are the background of the page in each theme.
	lightBg = "rgb(255, 255, 255)"
	darkBg  = "rgb(13, 17, 23)"
	// defaultLink is the browser's default color of a link, which the light theme keeps.
	defaultLink = "rgb(0, 0, 238)"
)

// themeState is what the tests check of the theme.
type themeState struct {
	// Selected is the value chosen in the dropdown of the theme.
	Selected string `json:"selected"`
	// Scheme is the color-scheme of the page, which makes the controls of the browser dark.
	Scheme string `json:"scheme"`
	// Bg is the background of the page.
	Bg string `json:"bg"`
	// Stored is the theme saved in localStorage, or nil if none is.
	Stored *string `json:"stored"`
}

const themeStateJS = `(() => {
  let stored = null;
  try {
    stored = localStorage.getItem(` + "`" + themeKey + "`" + `);
  } catch {
    stored = "(blocked)";
  }
  return {
    selected: document.getElementById("theme").value,
    scheme: getComputedStyle(document.documentElement).colorScheme,
    bg: getComputedStyle(document.body).backgroundColor,
    stored: stored,
  };
})()`

func (p *browserPage) theme() *themeState {
	p.t.Helper()
	s, err := chromedp.Run(p.ctx, chromedp.Evaluate[*themeState](themeStateJS))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

// waitTheme waits until the theme shows the background, and returns the theme.
func (p *browserPage) waitTheme(bg string) *themeState {
	p.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		s := p.theme()
		if s.Bg == bg || time.Now().After(deadline) {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// emulateOS sets the color scheme of the OS the tab sees: "light" or "dark".
func (p *browserPage) emulateOS(scheme string) {
	p.t.Helper()
	if _, err := chromedp.Call(p.ctx, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
		Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}},
	}); err != nil {
		p.t.Fatal(err)
	}
}

// chooseTheme chooses the theme in the dropdown, as the user does.
func (p *browserPage) chooseTheme(value string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`(() => {
  const s = document.getElementById("theme");
  s.value = %s;
  s.dispatchEvent(new Event("change"));
})()`, jsString(value)))
}

func lightTheme(selected string, stored *string) *themeState {
	return &themeState{Selected: selected, Scheme: "light", Bg: lightBg, Stored: stored}
}

func darkTheme(selected string, stored *string) *themeState {
	return &themeState{Selected: selected, Scheme: "dark", Bg: darkBg, Stored: stored}
}

func checkTheme(t *testing.T, label string, got, want *themeState) {
	t.Helper()
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s: theme (-want +got):\n%s", label, diff)
	}
}

func TestBrowserTheme(t *testing.T) { //nolint:funlen // the subtests share the browser
	t.Parallel()
	b := startBrowser(t)
	top := t
	tasksDir := browserTasks(t)

	t.Run("system follows the OS", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.emulateOS("light")
		checkTheme(t, "light OS", p.waitTheme(lightBg), lightTheme("system", nil))
		p.emulateOS("dark")
		checkTheme(t, "dark OS", p.waitTheme(darkBg), darkTheme("system", nil))
		p.emulateOS("light")
		checkTheme(t, "light OS again", p.waitTheme(lightBg), lightTheme("system", nil))
	})

	t.Run("dark is kept over a light OS", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.emulateOS("light")
		p.chooseTheme("dark")
		checkTheme(t, "chosen", p.theme(), darkTheme("dark", new("dark")))
		p.do(chromedp.Reload())
		checkTheme(t, "reloaded", p.theme(), darkTheme("dark", new("dark")))
	})

	t.Run("light is kept over a dark OS, and system removes the saved theme", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.emulateOS("dark")
		checkTheme(t, "opened", p.waitTheme(darkBg), darkTheme("system", nil))
		p.chooseTheme("light")
		checkTheme(t, "light", p.theme(), lightTheme("light", new("light")))
		p.do(chromedp.Reload())
		checkTheme(t, "reloaded", p.theme(), lightTheme("light", new("light")))
		p.chooseTheme("system")
		checkTheme(t, "system", p.theme(), darkTheme("system", nil))
	})

	t.Run("an unknown saved theme is system", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.emulateOS("dark")
		for _, v := range []string{"", "Dark", "system", "blue"} {
			p.eval(fmt.Sprintf("localStorage.setItem(%s, %s)", jsString(themeKey), jsString(v)))
			p.do(chromedp.Reload())
			checkTheme(t, "saved "+v, p.theme(), darkTheme("system", new(v)))
		}
	})

	t.Run("the saved theme applies from the first paint", func(t *testing.T) {
		t.Parallel()
		base := serveTasks(top, tasksDir)
		p := b.openTab(t)
		p.emulateOS("light")
		// Record the color scheme when the body is inserted, before the scripts at the end of
		// the body run.
		p.addScript(`new MutationObserver((records, observer) => {
  if (document.body) {
    window.sakiFirstScheme = getComputedStyle(document.documentElement).colorScheme;
    observer.disconnect();
  }
}).observe(document, {childList: true, subtree: true});`)
		p.navigate(base)
		p.chooseTheme("dark")
		p.do(chromedp.Reload())
		first, err := chromedp.Run(p.ctx, chromedp.Evaluate[string]("window.sakiFirstScheme"))
		if err != nil {
			t.Fatal(err)
		}
		if first != "dark" {
			t.Errorf("the color scheme when the body was inserted: want dark, got %q", first)
		}
	})

	t.Run("another tab", func(t *testing.T) {
		t.Parallel()
		a, base := b.openOn(t, top, tasksDir)
		a.emulateOS("light")
		c := b.openTab(t)
		c.emulateOS("light")
		c.navigate(base)
		c.chooseTheme("dark")
		checkTheme(t, "dark in another tab", a.waitTheme(darkBg), darkTheme("dark", new("dark")))
		c.chooseTheme("system")
		checkTheme(t, "system in another tab", a.waitTheme(lightBg), lightTheme("system", nil))
	})

	t.Run("storage refused", func(t *testing.T) {
		t.Parallel()
		base := serveTasks(top, tasksDir)
		p := b.openTab(t)
		p.emulateOS("light")
		p.addScript(blockStorage)
		p.navigate(base)
		blocked := new("(blocked)")
		checkTheme(t, "opened", p.theme(), lightTheme("system", blocked))
		p.chooseTheme("dark")
		checkTheme(t, "chosen", p.theme(), darkTheme("dark", blocked))
		toast, err := chromedp.Run(p.ctx, chromedp.Evaluate[bool](`document.getElementById("toast").hidden`))
		if err != nil {
			t.Fatal(err)
		}
		if !toast {
			t.Error("a message is shown")
		}
	})

	t.Run("light keeps the default colors of links", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.emulateOS("light")
		color, err := chromedp.Run(p.ctx, chromedp.Evaluate[string](`getComputedStyle(document.getElementById("repo-link")).color`))
		if err != nil {
			t.Fatal(err)
		}
		if color != defaultLink {
			t.Errorf("the color of a link: want %s, got %s", defaultLink, color)
		}
	})
}
