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
			src:  "[d](details.md) [p](./pr-explanation.md#x) [m](my-task.md?a=b) [c](details.md#a:b)\n",
			want: "<p><a href=\"/?doc=details.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"details.md\">d</a> " +
				"<a href=\"/?doc=pr-explanation.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"pr-explanation.md\">p</a> " +
				"<a href=\"/?doc=my-task.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"my-task.md\">m</a> " +
				"<a href=\"/?doc=details.md&amp;task=my-task\" data-task=\"my-task\" data-doc=\"details.md\">c</a></p>\n",
		},
		{
			name: "links to the documents of another task",
			src:  "[o](../other/other.md) [r](../other/review.md)\n",
			want: "<p><a href=\"/?doc=other.md&amp;task=other\" data-task=\"other\" data-doc=\"other.md\">o</a> " +
				"<a href=\"/?doc=review.md&amp;task=other\" data-task=\"other\" data-doc=\"review.md\">r</a></p>\n",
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := renderMarkdown("my-task", []byte(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, string(got)); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}
