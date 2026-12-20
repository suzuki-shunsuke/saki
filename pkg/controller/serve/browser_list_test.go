package serve_test

import (
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

// The browser tests of the task list: the columns, the search box, the pager, and the URL.

const (
	hiddenColumnsKey = "saki.tasks.hiddenColumns"
	pageSizeKey      = "saki.tasks.pageSize"
	// blockStorage makes localStorage throw, as a browser blocking it does.
	blockStorage = `Storage.prototype.getItem = () => { throw new Error("blocked"); };
Storage.prototype.setItem = () => { throw new Error("blocked"); };`
)

// searchTasks writes the tasks the search tests show. Each matches a different set of
// conditions:
//
//   - alpha and beta have the same repository, and only alpha has its pull request #1
//   - the values of the fields include upper case letters (Investigation, Frontend, Doing,
//     Owner/Repo), and so does the name of alpha
//   - proj is a project, which beta and gamma belong to
//   - the description of gamma has foo:bar, a word with a key the search doesn't know
//   - every task has the tag all
func searchTasks(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	writeBrowserTask(t, dir, "alpha", `name: Alpha
description: Fix the Login page
type: implementation
status: doing
assignees: [Octocat]
tags: [Frontend, all]
repositories: [https://github.com/Owner/Repo]
issues: [https://github.com/Owner/Repo/issues/2]
pull_requests: [https://github.com/Owner/Repo/pull/1]
`)
	writeBrowserTask(t, dir, "beta", `name: beta
description: Update the docs
type: Investigation
status: in-review
assignees: [octocat, hubot]
project: proj
tags: [docs, all]
repositories: [https://github.com/Owner/Repo]
pull_requests: [https://github.com/Owner/Repo/pull/3]
`)
	writeBrowserTask(t, dir, "delta", `name: delta
status: todo
assignees: [hubot]
tags: [frontend, backend, all]
repositories: [https://github.com/other/thing]
issues: [https://github.com/other/thing/issues/9]
`)
	writeBrowserTask(t, dir, "gamma", `name: gamma
description: see foo:bar for details
type: implementation
status: done
project: proj
tags: [backend, all]
`)
	writeBrowserTask(t, dir, "proj", `name: proj
description: Release v2
type: project
status: Doing
tags: [all]
`)
	return dir
}

// manyTasks writes 35 tasks, m01 to m35, so that a page size of 30 makes two pages. The tasks
// of odd numbers have the tag odd: 18 tasks, two pages of 10.
func manyTasks(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tasks")
	for i := 1; i <= 35; i++ {
		name := fmt.Sprintf("m%02d", i)
		tags := "[all]"
		if i%2 == 1 {
			tags = "[all, odd]"
		}
		writeBrowserTask(t, dir, name, fmt.Sprintf("name: %s\ntags: %s\n", name, tags))
	}
	return dir
}

// names returns the names of the format for the numbers from 1 to n.
func names(format string, n int) []string {
	s := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		s = append(s, fmt.Sprintf(format, i))
	}
	return s
}

// oddNames returns the names of the tasks of manyTasks with odd numbers from to to.
func oddNames(from, to int) []string {
	var s []string
	for i := from; i <= to; i++ {
		if i%2 == 1 {
			s = append(s, fmt.Sprintf("m%02d", i))
		}
	}
	return s
}

// toggleColumn clicks the checkbox of the column, as the user does.
func (p *browserPage) toggleColumn(key string) {
	p.t.Helper()
	p.eval(fmt.Sprintf(`document.querySelector('#columns input[data-col=%s]').click()`, jsString(key)))
}

// setStoredKey writes the value of the key to localStorage, and reloads the page so that it
// reads the value.
func (p *browserPage) setStoredKey(key, value string) {
	p.t.Helper()
	p.eval(fmt.Sprintf("localStorage.setItem(%s, %s)", jsString(key), jsString(value)))
	p.do(chromedp.Reload())
}

// moveCaretToEnd focuses the search box and puts the caret at the end of its text without a
// selection, so that a composition is added to the text rather than replacing it.
func (p *browserPage) moveCaretToEnd() {
	p.t.Helper()
	p.eval(`(() => {
  const i = document.getElementById("search");
  i.focus();
  i.setSelectionRange(i.value.length, i.value.length);
})()`)
}

// compose sets the text being composed by an input method.
func (p *browserPage) compose(text string) {
	p.t.Helper()
	if _, err := chromedp.Call(p.ctx, input.ImeSetComposition, input.ImeSetCompositionParams{
		Text: text, SelectionStart: int64(len(text)), SelectionEnd: int64(len(text)),
	}); err != nil {
		p.t.Fatal(err)
	}
}

// commit commits the composition with the text.
func (p *browserPage) commit(text string) {
	p.t.Helper()
	if _, err := chromedp.Call(p.ctx, input.InsertText, input.InsertTextParams{Text: text}); err != nil {
		p.t.Fatal(err)
	}
}

// nextPage clicks Next.
func (p *browserPage) nextPage() {
	p.t.Helper()
	p.click("page-next")
}

func allColumnsShown() map[string]any {
	return map[string]any{"hiddenColumns": []string{}, "mixedColumns": []string{}, "unchecked": []string{}}
}

func TestBrowserColumns(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)
	tasksDir := browserTasks(t)
	top := t

	t.Run("hide and show", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		checkState(t, "initial", p.state(), allColumnsShown())

		p.toggleColumn("status")
		p.toggleColumn("tags")
		checkState(t, "hidden", p.state(), map[string]any{
			"hiddenColumns": []string{"status", "tags"}, "mixedColumns": []string{},
			"unchecked": []string{"status", "tags"}, "storedHidden": `["status","tags"]`,
		})

		p.do(chromedp.Reload())
		checkState(t, "reloaded", p.state(), map[string]any{
			"hiddenColumns": []string{"status", "tags"}, "mixedColumns": []string{},
			"unchecked": []string{"status", "tags"},
		})

		p.toggleColumn("status")
		checkState(t, "shown again", p.state(), map[string]any{
			"hiddenColumns": []string{"tags"}, "mixedColumns": []string{},
			"unchecked": []string{"tags"}, "storedHidden": `["tags"]`,
		})
	})

	t.Run("hidden columns of rows on other pages", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.setPageSize("10")
		p.toggleColumn("name")
		// task11, on the second page, has the column hidden too.
		checkState(t, "paged out", p.state(), map[string]any{
			"hiddenColumns": []string{"name"}, "mixedColumns": []string{}, "rows": names("task%02d", 10),
		})
		p.toggleColumn("name")
		p.typeQuery("status:doing")
		p.toggleColumn("name")
		// The rows filtered out have the column hidden too.
		checkState(t, "filtered out", p.state(), map[string]any{
			"hiddenColumns": []string{"name"}, "mixedColumns": []string{}, "rows": doingRows,
		})
	})

	t.Run("broken values", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		for _, v := range []string{"{bad", `{"status":true}`, `"status"`} {
			p.setStoredKey(hiddenColumnsKey, v)
			checkState(t, "broken value "+v, p.state(), allColumnsShown())
		}
		p.setStoredKey(hiddenColumnsKey, `["no-such-column","status"]`)
		checkState(t, "unknown column", p.state(), map[string]any{
			"hiddenColumns": []string{"status"}, "mixedColumns": []string{}, "unchecked": []string{"status"},
		})
	})

	t.Run("storage refused", func(t *testing.T) {
		t.Parallel()
		base := serveTasks(top, tasksDir)
		p := b.openTab(t)
		p.addScript(blockStorage)
		p.navigate(base)
		checkState(t, "opened", p.state(), allColumnsShown())
		p.toggleColumn("status")
		checkState(t, "hidden", p.state(), map[string]any{
			"hiddenColumns": []string{"status"}, "mixedColumns": []string{}, "unchecked": []string{"status"},
		})
		p.toggleColumn("status")
		checkState(t, "shown", p.state(), allColumnsShown())
	})
}

func TestBrowserSearch(t *testing.T) { //nolint:funlen // one table of queries
	t.Parallel()
	b := startBrowser(t)
	tasksDir := searchTasks(t)
	top := t

	all := []string{"Alpha", "beta", "delta", "gamma", "proj"}
	tests := []struct {
		query string
		rows  []string
		count string
	}{
		{query: "", rows: all, count: "1-5 of 5 tasks"},
		{query: "   ", rows: all, count: "1-5 of 5 tasks"},
		{query: "login", rows: []string{"Alpha"}, count: "1-1 of 1 tasks (filtered from 5)"},
		{query: "ALPHA", rows: []string{"Alpha"}},
		{query: "fix\u3000page", rows: []string{"Alpha"}},
		{query: "fix docs", rows: []string{}, count: "0 tasks (filtered from 5)"},
		{query: "status:doing", rows: []string{"Alpha", "proj"}, count: "1-2 of 2 tasks (filtered from 5)"},
		{query: "STATUS:DOING", rows: []string{"Alpha", "proj"}},
		{query: "status:doing,done", rows: []string{"Alpha", "gamma", "proj"}},
		{query: "-status:done", rows: []string{"Alpha", "beta", "delta", "proj"}},
		{query: "-status:doing,todo", rows: []string{"beta", "gamma"}},
		{query: "status:in-review", rows: []string{"beta"}},
		// A value ending with "*" matches by prefix.
		{query: "status:do*", rows: []string{"Alpha", "gamma", "proj"}},
		{query: "-status:do*", rows: []string{"beta", "delta"}},
		{query: "type:investigation", rows: []string{"beta"}},
		{query: "type:project", rows: []string{"proj"}},
		{query: "project:proj", rows: []string{"beta", "gamma", "proj"}},
		{query: "project:PROJ", rows: []string{"beta", "gamma", "proj"}},
		{query: "tag:frontend", rows: []string{"Alpha", "delta"}},
		{query: "tag:FRONTEND", rows: []string{"Alpha", "delta"}},
		{query: "tag:backend,docs", rows: []string{"beta", "delta", "gamma"}},
		{query: "tag:", rows: all, count: "1-5 of 5 tasks"},
		{query: "-tag:", rows: all, count: "1-5 of 5 tasks"},
		{query: "tag:all", rows: all, count: "1-5 of 5 tasks (filtered from 5)"},
		{query: "assignee:octocat", rows: []string{"Alpha", "beta"}, count: "1-2 of 2 tasks (filtered from 5)"},
		{query: "assignee:OCTOCAT", rows: []string{"Alpha", "beta"}},
		{query: "assignee:octocat,hubot", rows: []string{"Alpha", "beta", "delta"}},
		// An exclusion keeps the tasks without assignees.
		{query: "-assignee:octocat", rows: []string{"delta", "gamma", "proj"}},
		// A login matches only as a whole.
		{query: "assignee:octo", rows: []string{}},
		{query: "assignee:", rows: all, count: "1-5 of 5 tasks"},
		{query: "assignee:hubot status:todo", rows: []string{"delta"}},
		// The plural isn't a key, so it's a word looked for in the name and the description.
		{query: "assignees:octocat", rows: []string{}},
		{query: "foo:bar", rows: []string{"gamma"}},
		{query: "tag:frontend delta", rows: []string{"delta"}},
		{query: "status:doing type:project", rows: []string{"proj"}},
		{query: "repo:owner/repo", rows: []string{"Alpha", "beta"}},
		{query: "repo:https://github.com/owner/repo", rows: []string{"Alpha", "beta"}},
		{query: "issue:other/thing#9", rows: []string{"delta"}},
		{query: "pr:owner/repo#1", rows: []string{"Alpha"}},
		{query: "pr:https://github.com/owner/repo/pull/3", rows: []string{"beta"}},
		// A pull request or issue URL matches the tasks with it, not those that only have its
		// repository.
		{query: "https://github.com/Owner/Repo/pull/1", rows: []string{"Alpha"}},
		{query: "https://github.com/owner/repo/issues/1", rows: []string{"Alpha"}},
		{query: "https://github.com/owner/repo/pull/2", rows: []string{"Alpha"}},
		{query: "https://github.com/owner/repo/pull/1/files", rows: []string{"Alpha"}},
		{query: "https://github.com/owner/repo/pull/1#issuecomment-2", rows: []string{"Alpha"}},
		{query: "https://github.com/owner/repo/pull/4", rows: []string{}},
		// The URL of another page in a repository matches the tasks with the repository.
		{query: "https://github.com/owner/repo/tree/main", rows: []string{"Alpha", "beta"}},
		{query: "https://github.com/other/thing", rows: []string{"delta"}},
	}

	t.Run("queries", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		for _, tt := range tests {
			p.typeQuery(tt.query)
			want := map[string]any{"rows": tt.rows, "noMatch": len(tt.rows) == 0}
			if tt.count != "" {
				want["count"] = tt.count
			}
			checkState(t, fmt.Sprintf("query %q", tt.query), p.state(), want)
		}
	})

	t.Run("input method", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, browserTasks(t))
		p.setPageSize("10")
		p.typeQuery("task")
		p.nextPage()
		page2 := map[string]any{
			"query": "task", "pageInfo": "Page 2 of 2", "rows": []string{"task11"},
			"count": "11-11 of 11 tasks (filtered from 11)", "urlQuery": "task",
		}
		checkState(t, "page 2", p.state(), page2)

		// task1 would match only task10 and task11, on one page.
		p.moveCaretToEnd()
		p.compose("1")
		// The search runs after a delay: wait longer, so that a search while composing is caught.
		time.Sleep(quietPeriod)
		composing := maps.Clone(page2)
		composing["query"] = "task1"
		checkState(t, "composing", p.state(), composing)

		p.commit("1")
		p.waitSearched()
		checkState(t, "committed", p.state(), map[string]any{
			"query": "task1", "pageInfo": "Page 1 of 1", "rows": []string{"task10", "task11"},
			"count": "1-2 of 2 tasks (filtered from 11)", "urlQuery": "task1",
		})

		p.typeQuery("task")
		p.nextPage()
		p.moveCaretToEnd()
		p.compose("1")
		p.compose("")
		time.Sleep(quietPeriod)
		checkState(t, "canceled", p.state(), page2)
	})
}

func TestBrowserPaging(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)
	tasksDir := browserTasks(t)
	top := t

	t.Run("default", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		checkState(t, "initial", p.state(), map[string]any{
			"pageSize": "30", "pageInfo": "Page 1 of 1", "prevDisabled": true, "nextDisabled": true,
			"count": "1-11 of 11 tasks", "rows": allRows(), "storedPageSize": nil,
		})
	})

	t.Run("prev and next", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.setPageSize("10")
		page1 := map[string]any{
			"pageInfo": "Page 1 of 2", "rows": names("task%02d", 10), "prevDisabled": true, "nextDisabled": false,
			"count": "1-10 of 11 tasks",
		}
		checkState(t, "page 1", p.state(), page1)
		p.nextPage()
		checkState(t, "page 2", p.state(), map[string]any{
			"pageInfo": "Page 2 of 2", "rows": []string{"task11"}, "prevDisabled": false, "nextDisabled": true,
			"count": "11-11 of 11 tasks",
		})
		p.click("page-prev")
		checkState(t, "back to page 1", p.state(), page1)
	})

	t.Run("page size is saved", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.setPageSize("10")
		checkState(t, "chosen", p.state(), map[string]any{"pageSize": "10", "storedPageSize": "10"})
		p.do(chromedp.Reload())
		checkState(t, "reloaded", p.state(), map[string]any{"pageSize": "10", "pageInfo": "Page 1 of 2"})
		p.setPageSize("all")
		checkState(t, "all", p.state(), map[string]any{
			"pageSize": "all", "storedPageSize": "all", "pageInfo": "Page 1 of 1", "rows": allRows(),
			"count": "1-11 of 11 tasks",
		})
	})

	t.Run("unknown page size", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.setStoredKey(pageSizeKey, "7")
		checkState(t, "unknown", p.state(), map[string]any{"pageSize": "30", "pageInfo": "Page 1 of 1"})
	})

	t.Run("storage refused", func(t *testing.T) {
		t.Parallel()
		base := serveTasks(top, tasksDir)
		p := b.openTab(t)
		p.addScript(blockStorage)
		p.navigate(base)
		checkState(t, "opened", p.state(), map[string]any{"pageSize": "30", "pageInfo": "Page 1 of 1"})
		p.setPageSize("10")
		checkState(t, "chosen", p.state(), map[string]any{"pageSize": "10", "pageInfo": "Page 1 of 2"})
	})

	t.Run("a new page size starts from page 1", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, manyTasks(t))
		p.setPageSize("10")
		p.nextPage()
		checkState(t, "page 2", p.state(), map[string]any{"pageInfo": "Page 2 of 4"})
		// 30 still makes two pages, so going back to page 1 isn't the page being clamped.
		p.setPageSize("30")
		checkState(t, "page size 30", p.state(), map[string]any{
			"pageInfo": "Page 1 of 2", "rows": names("m%02d", 30), "count": "1-30 of 35 tasks",
		})
	})

	t.Run("a new query starts from page 1", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.setPageSize("10")
		p.typeQuery("tag:all")
		p.nextPage()
		checkState(t, "page 2", p.state(), map[string]any{"pageInfo": "Page 2 of 2"})
		// task matches 11 tasks too, so going back to page 1 isn't the page being clamped.
		p.typeQuery("task")
		checkState(t, "new query", p.state(), map[string]any{
			"pageInfo": "Page 1 of 2", "rows": names("task%02d", 10),
		})
	})
}

func TestBrowserURL(t *testing.T) { //nolint:funlen // one scenario per subtest
	t.Parallel()
	b := startBrowser(t)
	tasksDir := browserTasks(t)
	top := t

	t.Run("the query and the page in the URL", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		historyLen := p.state().HistoryLen
		p.setPageSize("10")
		p.typeQuery("tag:all")
		checkState(t, "typed", p.state(), map[string]any{"urlQuery": "tag:all", "urlPage": nil})
		p.nextPage()
		checkState(t, "page 2", p.state(), map[string]any{"urlQuery": "tag:all", "urlPage": "2"})
		p.click("page-prev")
		checkState(t, "page 1", p.state(), map[string]any{"urlQuery": "tag:all", "urlPage": nil})
		p.typeQuery("")
		checkState(t, "cleared", p.state(), map[string]any{
			"urlQuery": nil, "urlPage": nil, "historyLen": historyLen,
		})
	})

	t.Run("open with the query and the page", func(t *testing.T) {
		t.Parallel()
		p, base := b.openOn(t, top, manyTasks(t))
		p.setPageSize("10")
		// tag:odd matches 18 of the 35 tasks, so the rows tell whether the list is filtered.
		p.navigate(base + "?q=" + url.QueryEscape("tag:odd") + "&page=2")
		checkState(t, "opened", p.state(), map[string]any{
			"query": "tag:odd", "pageInfo": "Page 2 of 2", "rows": oddNames(21, 35),
			"count": "11-18 of 18 tasks (filtered from 35)", "urlQuery": "tag:odd", "urlPage": "2",
		})
	})

	t.Run("a page past the last", func(t *testing.T) {
		t.Parallel()
		p, base := b.openOn(t, top, tasksDir)
		p.setPageSize("10")
		p.navigate(base + "?page=5")
		checkState(t, "page 5", p.state(), map[string]any{
			"pageInfo": "Page 2 of 2", "rows": []string{"task11"}, "urlPage": "2",
		})
	})

	t.Run("an invalid page", func(t *testing.T) {
		t.Parallel()
		p, base := b.openOn(t, top, tasksDir)
		p.setPageSize("10")
		for _, v := range []string{"0", "-1", "abc"} {
			p.navigate(base + "?page=" + v)
			checkState(t, "page "+v, p.state(), map[string]any{
				"pageInfo": "Page 1 of 2", "rows": names("task%02d", 10), "urlPage": nil,
			})
		}
	})

	t.Run("reload", func(t *testing.T) {
		t.Parallel()
		p, _ := b.openOn(t, top, tasksDir)
		p.setPageSize("10")
		p.typeQuery("task")
		p.nextPage()
		p.do(chromedp.Reload())
		checkState(t, "reloaded", p.state(), map[string]any{
			"query": "task", "pageInfo": "Page 2 of 2", "rows": []string{"task11"}, "urlPage": "2",
		})
	})
}
