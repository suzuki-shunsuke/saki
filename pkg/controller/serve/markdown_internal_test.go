package serve

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestRenderMarkdown(t *testing.T) { //nolint:funlen // one case per row
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "table",
			src:  "| a | b |\n|---|---|\n| 1 | 2 |\n",
			want: "<table>\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>1</td>\n<td>2</td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			name: "task list and strikethrough",
			src:  "- [x] done ~~old~~\n",
			want: "<ul>\n<li><input checked=\"\" disabled=\"\" type=\"checkbox\"> done <del>old</del></li>\n</ul>\n",
		},
		{
			name: "inline raw HTML is shown as text",
			src:  "Write `x` in <task id>.md and <b>bold</b>\n",
			want: "<p>Write <code>x</code> in &lt;task id&gt;.md and &lt;b&gt;bold&lt;/b&gt;</p>\n",
		},
		{
			name: "an HTML block keeps its lines",
			src:  "<details>\n<summary>x</summary>\n\n<script>alert(1)</script>\n",
			want: "<div class=\"raw-html\">&lt;details&gt;\n&lt;summary&gt;x&lt;/summary&gt;\n</div>\n" +
				"<div class=\"raw-html\">&lt;script&gt;alert(1)&lt;/script&gt;\n</div>\n",
		},
		{
			name: "web links open in a new tab",
			src:  "[a](https://example.com/?q=1&r=2) [m](mailto:x@example.com)\n",
			want: "<p><a href=\"https://example.com/?q=1&amp;r=2\" target=\"_blank\" rel=\"noopener noreferrer\">a</a> " +
				"<a href=\"mailto:x@example.com\" target=\"_blank\" rel=\"noopener noreferrer\">m</a></p>\n",
		},
		{
			name: "autolinks open in a new tab",
			src:  "See https://example.com and <x@example.com>.\n",
			want: "<p>See <a href=\"https://example.com\" target=\"_blank\" rel=\"noopener noreferrer\">https://example.com</a> and " +
				"<a href=\"mailto:x@example.com\" target=\"_blank\" rel=\"noopener noreferrer\">x@example.com</a>.</p>\n",
		},
		{
			name: "autolinks of other schemes are text",
			src:  "<ftp://example.com/x>\n",
			want: "<p><span class=\"text-link\" title=\"ftp://example.com/x\">ftp://example.com/x</span></p>\n",
		},
		{
			name: "links to the documents of this task",
			src:  "[d](details.md) [p](./pr-explanation.md#x) [m](README.md?a=b) [c](details.md#a:b)\n",
			want: "<p><a href=\"/?doc=details.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"details.md\">d</a> " +
				"<a href=\"/?doc=pr-explanation.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"pr-explanation.md\">p</a> " +
				"<a href=\"/?doc=README.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"README.md\">m</a> " +
				"<a href=\"/?doc=details.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"details.md\">c</a></p>\n",
		},
		{
			name: "links to the documents of another task",
			src:  "[o](../other/README.md) [d](../other/details.md)\n",
			want: "<p><a href=\"/?doc=README.md&amp;task=other\" data-task=\"other\" data-doc=\"README.md\">o</a> " +
				"<a href=\"/?doc=details.md&amp;task=other\" data-task=\"other\" data-doc=\"details.md\">d</a></p>\n",
		},
		{
			name: "other links are text",
			src: "[n](notes.md) [o](../other/my-task.md) [x](../../x.md) [d](../../x/details.md) [h](#top) " +
				"[c](../../pkg/a.go) [j](javascript:alert(1))\n",
			want: "<p><span class=\"text-link\" title=\"notes.md\">n</span> " +
				"<span class=\"text-link\" title=\"../other/my-task.md\">o</span> " +
				"<span class=\"text-link\" title=\"../../x.md\">x</span> " +
				"<span class=\"text-link\" title=\"../../x/details.md\">d</span> " +
				"<span class=\"text-link\" title=\"#top\">h</span> " +
				"<span class=\"text-link\" title=\"../../pkg/a.go\">c</span> " +
				"<span class=\"text-link\" title=\"javascript:alert(1)\">j</span></p>\n",
		},
		{
			name: "images",
			src:  "![web](https://example.com/a.png \"t\") ![local *x*](img/a.png)\n",
			want: "<p><img src=\"https://example.com/a.png\" alt=\"web\" title=\"t\"> local x</p>\n",
		},
		{
			name: "a quote in a link title is escaped",
			src:  "[a](https://example.com/\"onmouseover=x)\n",
			want: "<p><a href=\"https://example.com/%22onmouseover=x\" target=\"_blank\" rel=\"noopener noreferrer\">a</a></p>\n",
		},
		{
			name: "HTML comment blocks around a table aren't shown",
			src:  "## S\n\n<!-- saki:checklist:start lang=ja -->\n| a |\n|---|\n| 1 |\n<!-- saki:checklist:end -->\n",
			want: "<h2>S</h2>\n<table>\n<thead>\n<tr>\n<th>a</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>1</td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			name: "an HTML comment block over lines isn't shown",
			src:  "<!-- a\nb -->\n",
			want: "",
		},
		{
			name: "an HTML comment block in a list item isn't shown",
			src:  "- x\n\n  <!-- c -->\n",
			want: "<ul>\n<li>\n<p>x</p>\n</li>\n</ul>\n",
		},
		{
			name: "an HTML comment block with a blank line isn't shown",
			src:  "<!-- a\n\nb -->\n\nc\n",
			want: "<p>c</p>\n",
		},
		{
			name: "empty HTML comments aren't shown",
			src:  "<!-->\n\n<!--->\n\nx <!--> y <!---> z\n",
			want: "<p>x  y  z</p>\n",
		},
		{
			name: "the rest of an HTML block without comments is shown",
			src:  "<!-- a --> text\n\n<div><!-- c --></div>\n\n<div>\n<!-- x -->\n</div>\n",
			want: "<div class=\"raw-html\"> text\n</div>\n<div class=\"raw-html\">&lt;div&gt;&lt;/div&gt;\n</div>\n<div class=\"raw-html\">&lt;div&gt;\n\n&lt;/div&gt;\n</div>\n",
		},
		{
			name: "an HTML comment in an attribute of an HTML block isn't shown",
			src:  "<div title=\"<!-- x -->\">\n",
			want: "<div class=\"raw-html\">&lt;div title=&quot;&quot;&gt;\n</div>\n",
		},
		{
			name: "inline HTML comments aren't shown",
			src:  "foo <!-- x --> bar\n\nfoo <!-- m\nl --> bar\n\n| a |\n|---|\n| x <!-- c --> y |\n",
			want: "<p>foo  bar</p>\n<p>foo  bar</p>\n<table>\n<thead>\n<tr>\n<th>a</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>x  y</td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			name: "an unclosed HTML comment block is shown",
			src:  "<!-- unclosed\n\npara\n",
			want: "<div class=\"raw-html\">&lt;!-- unclosed\n\npara\n</div>\n",
		},
		{
			name: "an unclosed HTML comment block in a list item ends with the item",
			src:  "- <!-- a\n\n  x\n- y\n",
			want: "<ul>\n<li>\n<div class=\"raw-html\">&lt;!-- a\n\nx\n</div>\n</li>\n<li>y</li>\n</ul>\n",
		},
		{
			name: "an HTML comment cut by a blank line is shown",
			src:  "<div>\n<!-- x\n\n--> y</div>\n\nfoo <!-- a\n\nb --> bar\n",
			want: "<div class=\"raw-html\">&lt;div&gt;\n&lt;!-- x\n</div>\n<p>--&gt; y&lt;/div&gt;</p>\n<p>foo &lt;!-- a</p>\n<p>b --&gt; bar</p>\n",
		},
		{
			name: "HTML comments in code and escaped ones are shown",
			src:  "`<!-- x -->`\n\n```\n<!-- y -->\n```\n\nfoo \\<!-- x --> bar\n",
			want: "<p><code>&lt;!-- x --&gt;</code></p>\n<pre><code>&lt;!-- y --&gt;\n</code></pre>\n<p>foo &lt;!-- x --&gt; bar</p>\n",
		},
		{
			name: "an HTML comment in an attribute of inline raw HTML is shown",
			src:  "foo <a title=\"<!-- x -->\">y</a> bar\n",
			want: "<p>foo &lt;a title=&quot;&lt;!-- x --&gt;&quot;&gt;y&lt;/a&gt; bar</p>\n",
		},
		{
			name: "HTML comments in alt text aren't shown",
			src:  "![a <!-- c --> b](https://example.com/a.png) ![l <!-- c --> m](img/a.png)\n",
			want: "<p><img src=\"https://example.com/a.png\" alt=\"a  b\"> l  m</p>\n",
		},
		{
			name: "a bare URL ends before the full-width text right after it",
			src:  "PR: https://github.com/o/r/pull/1（draft）\n\nhttps://example.com、done\n",
			want: "<p>PR: <a href=\"https://github.com/o/r/pull/1\" target=\"_blank\" rel=\"noopener noreferrer\">https://github.com/o/r/pull/1</a>（draft）</p>\n" +
				"<p><a href=\"https://example.com\" target=\"_blank\" rel=\"noopener noreferrer\">https://example.com</a>、done</p>\n",
		},
		{
			name: "a quote right after a bare URL isn't in the link",
			src:  "a https://e.com/x' b https://e.com/y\" c\n",
			want: "<p>a <a href=\"https://e.com/x\" target=\"_blank\" rel=\"noopener noreferrer\">https://e.com/x</a>' b " +
				"<a href=\"https://e.com/y\" target=\"_blank\" rel=\"noopener noreferrer\">https://e.com/y</a>&quot; c</p>\n",
		},
		{
			name: "escapes and references in the destination of an autolink are resolved",
			src:  "<https://e.com/a\\_b> <https://e.com/a&#65;b> https://e.com/a&amp;b <ftp://e.com/x\\_y>\n",
			want: "<p><a href=\"https://e.com/a_b\" target=\"_blank\" rel=\"noopener noreferrer\">https://e.com/a\\_b</a> " +
				"<a href=\"https://e.com/aAb\" target=\"_blank\" rel=\"noopener noreferrer\">https://e.com/a&amp;#65;b</a> " +
				"<a href=\"https://e.com/a&amp;b\" target=\"_blank\" rel=\"noopener noreferrer\">https://e.com/a&amp;amp;b</a> " +
				"<span class=\"text-link\" title=\"ftp://e.com/x_y\">ftp://e.com/x\\_y</span></p>\n",
		},
		{
			name: "escapes in the destination of a link are resolved",
			src:  "[d](details\\.md) [a](foo\\_bar.txt)\n",
			want: "<p><a href=\"/?doc=details.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"details.md\">d</a> " +
				"<span class=\"text-link\" title=\"foo_bar.txt\">a</span></p>\n",
		},
		{
			name: "code spans in alt text",
			src:  "![a `` x `` b `c` d](https://example.com/a.png) ![e `f` g](img/a.png)\n",
			want: "<p><img src=\"https://example.com/a.png\" alt=\"a x b c d\"> e f g</p>\n",
		},
		{
			name: "references and escapes in alt text are kept as written",
			src:  "![a &#65;\\_ b](https://example.com/a.png)\n",
			want: "<p><img src=\"https://example.com/a.png\" alt=\"a &amp;#65;\\_ b\"></p>\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := renderMarkdown(&documentPath{dir: "my-task", file: "README.md"}, []byte(tt.src), noDocument, nil)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, string(got)); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}

func TestStripHTMLComments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{name: "no comment", src: "<div>\n", want: "<div>\n"},
		{name: "comments", src: "a<!-- x -->b<!-- y\nz -->c", want: "abc"},
		{name: "empty comments", src: "a<!-->b<!--->c<!---->d", want: "abcd"},
		{name: "a comment containing --", src: "a<!-- x -- y -->b", want: "ab"},
		{name: "unclosed", src: "a<!-- x -->b<!-- y", want: "ab<!-- y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, string(stripHTMLComments([]byte(tt.src)))); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}

func noDocument(*documentPath) bool { return false }

func TestDocumentLink(t *testing.T) {
	t.Parallel()
	docs := map[documentPath]bool{
		{dir: "my-task", file: "notes.md"}:              true,
		{dir: "my-task", file: "page.html"}:             true,
		{dir: "my-task", file: "sub/a.md"}:              true,
		{dir: "my-task", file: "été 1.md"}:              true,
		{dir: "other", file: "sub/pr-explanation.html"}: true,
		{dir: "..", file: "x.md"}:                       true,
		{dir: ".hidden", file: "x.md"}:                  true,
	}
	tests := []struct {
		name string
		file string
		dest string
		want *documentPath
	}{
		{name: "another name", file: "README.md", dest: "notes.md#x", want: &documentPath{dir: "my-task", file: "notes.md"}},
		{name: "HTML", file: "README.md", dest: "./page.html", want: &documentPath{dir: "my-task", file: "page.html"}},
		{name: "in a sub directory", file: "README.md", dest: "sub/a.md", want: &documentPath{dir: "my-task", file: "sub/a.md"}},
		{name: "escaped", file: "README.md", dest: "%C3%A9t%C3%A9%201.md", want: &documentPath{dir: "my-task", file: "été 1.md"}},
		{name: "not escaped", file: "README.md", dest: "été 1.md", want: &documentPath{dir: "my-task", file: "été 1.md"}},
		{name: "in a sub directory of another task", file: "README.md", dest: "../other/sub/pr-explanation.html", want: &documentPath{dir: "other", file: "sub/pr-explanation.html"}},
		{name: "from a sub directory to its parent", file: "sub/a.md", dest: "../notes.md", want: &documentPath{dir: "my-task", file: "notes.md"}},
		{name: "from a sub directory to another task", file: "sub/a.md", dest: "../../other/details.md", want: &documentPath{dir: "other", file: "details.md"}},
		{name: "a known name which doesn't exist", file: "README.md", dest: "details.md", want: &documentPath{dir: "my-task", file: "details.md"}},
		{name: "a known name in a sub directory which doesn't exist", file: "sub/a.md", dest: "details.md"},
		{name: "another name which doesn't exist", file: "README.md", dest: "docs/install.md"},
		{name: "a document named after the task which doesn't exist", file: "README.md", dest: "../other/other.md"},
		{name: "review.md which doesn't exist", file: "README.md", dest: "../other/review.md"},
		{name: "out of the tasks directory", file: "README.md", dest: "../../x.md"},
		{name: "out of the tasks directory, escaped", file: "README.md", dest: "%2E%2E/%2E%2E/x.md"},
		{name: "a hidden directory", file: "README.md", dest: "../.hidden/x.md"},
		{name: "a task", file: "README.md", dest: "../other"},
		{name: "an absolute path", file: "README.md", dest: "/notes.md"},
		{name: "a broken escape", file: "README.md", dest: "%zz.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := &docRenderer{
				current: &documentPath{dir: "my-task", file: tt.file},
				exists:  func(p *documentPath) bool { return docs[*p] },
			}
			if diff := cmp.Diff(tt.want, r.documentLink(tt.dest), cmp.AllowUnexported(documentPath{})); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}
