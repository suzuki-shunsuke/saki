package serve

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// docRendererPriority places docRenderer before goldmark's HTML renderer (1000), so that
// its functions replace the HTML renderer's for the kinds it registers.
const docRendererPriority = 100

// renderMarkdown renders a document of the task in the directory dir as an HTML fragment.
// It supports CommonMark and GFM. Raw HTML is shown as the text written, rather than
// interpreted or dropped, except HTML comments, which aren't shown. Links and images are
// rewritten as docRenderer says.
func renderMarkdown(dir string, source []byte) ([]byte, error) {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(
			renderer.WithNodeRenderers(util.Prioritized(&docRenderer{dir: dir}, docRendererPriority)),
		),
	)
	buf := &bytes.Buffer{}
	if err := md.Convert(source, buf); err != nil {
		return nil, fmt.Errorf("render the markdown: %w", err)
	}
	return buf.Bytes(), nil
}

// docRenderer renders raw HTML, links, and images of a task's document.
//
//   - Raw HTML is escaped, so that it's shown as written. An HTML block keeps its line breaks.
//   - HTML comments aren't shown. An HTML block is shown without its comments, and not at
//     all if only whitespace is left. An inline comment is dropped.
//   - http, https, and mailto links open in a new tab. This includes autolinks.
//   - Links to a document of a task open the document in the panel: their href is the URL
//     of the task list showing it, and data-task and data-doc tell the page's script which.
//   - Other links are shown as text, with the destination as the title.
//   - Only http and https images are shown. Other images are replaced with their alt text.
type docRenderer struct {
	// dir is the directory name of the task whose document is rendered.
	dir string
}

func (r *docRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindRawHTML, r.renderRawHTML)
	reg.Register(ast.KindHTMLBlock, r.renderHTMLBlock)
	reg.Register(ast.KindLink, r.renderLink)
	reg.Register(ast.KindAutoLink, r.renderAutoLink)
	reg.Register(ast.KindImage, r.renderImage)
}

func (r *docRenderer) renderRawHTML(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	n := node.(*ast.RawHTML) //nolint:forcetypeassert // registered for KindRawHTML
	if isHTMLComment(n, source) {
		return ast.WalkSkipChildren, nil
	}
	for i := range n.Segments.Len() {
		seg := n.Segments.At(i)
		_, _ = w.Write(util.EscapeHTML(seg.Value(source)))
	}
	return ast.WalkSkipChildren, nil
}

// renderHTMLBlock writes the whole block when entering, and nothing when exiting: the walk
// calls it on exiting even if entering returns WalkSkipChildren.
func (r *docRenderer) renderHTMLBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.HTMLBlock) //nolint:forcetypeassert // registered for KindHTMLBlock
	buf := &bytes.Buffer{}
	for i := range n.Lines().Len() {
		line := n.Lines().At(i)
		buf.Write(line.Value(source))
	}
	if n.HasClosure() {
		buf.Write(n.ClosureLine.Value(source))
	}
	text := stripHTMLComments(buf.Bytes())
	if len(bytes.TrimSpace(text)) == 0 {
		return ast.WalkSkipChildren, nil
	}
	_, _ = w.WriteString(`<div class="raw-html">`)
	_, _ = w.Write(util.EscapeHTML(text))
	_, _ = w.WriteString("</div>\n")
	return ast.WalkSkipChildren, nil
}

// isHTMLComment reports whether the inline raw HTML n is an HTML comment. The parser makes
// a RawHTML node of a comment only when the comment is closed.
func isHTMLComment(n *ast.RawHTML, source []byte) bool {
	if n.Segments.Len() == 0 {
		return false
	}
	seg := n.Segments.At(0)
	return bytes.HasPrefix(seg.Value(source), []byte("<!--"))
}

// stripHTMLComments returns b without its HTML comments: each "<!--" up to the next "-->".
// As in CommonMark, "<!-->" and "<!--->" are empty comments. A "<!--" without a "-->" after
// it is kept with the rest of b.
func stripHTMLComments(b []byte) []byte {
	const (
		start = "<!--"
		end   = "-->"
	)
	var out []byte
	for {
		i := bytes.Index(b, []byte(start))
		if i < 0 {
			return append(out, b...)
		}
		rest := b[i+len(start):]
		var j int
		switch {
		case bytes.HasPrefix(rest, []byte(">")):
			j = len(">")
		case bytes.HasPrefix(rest, []byte("->")):
			j = len("->")
		default:
			k := bytes.Index(rest, []byte(end))
			if k < 0 {
				return append(out, b...)
			}
			j = k + len(end)
		}
		out = append(out, b[:i]...)
		b = rest[j:]
	}
}

func (r *docRenderer) renderLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Link) //nolint:forcetypeassert // registered for KindLink
	dest := string(n.Destination)
	kind := r.classify(dest)
	if !entering {
		if kind.text {
			_, _ = w.WriteString("</span>")
		} else {
			_, _ = w.WriteString("</a>")
		}
		return ast.WalkContinue, nil
	}
	if kind.text {
		writeTextLinkStart(w, dest)
		return ast.WalkContinue, nil
	}
	writeLinkStart(w, kind)
	return ast.WalkContinue, nil
}

func (r *docRenderer) renderAutoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink) //nolint:forcetypeassert // registered for KindAutoLink
	dest := string(n.URL(source))
	if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
		dest = "mailto:" + dest
	}
	label := util.EscapeHTML(n.Label(source))
	kind := r.classify(dest)
	if kind.text {
		writeTextLinkStart(w, dest)
		_, _ = w.Write(label)
		_, _ = w.WriteString("</span>")
		return ast.WalkContinue, nil
	}
	writeLinkStart(w, kind)
	_, _ = w.Write(label)
	_, _ = w.WriteString("</a>")
	return ast.WalkContinue, nil
}

func (r *docRenderer) renderImage(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.Image) //nolint:forcetypeassert // registered for KindImage
	alt := util.EscapeHTML(plainText(source, n))
	dest := string(n.Destination)
	if !isWebURL(dest) {
		_, _ = w.Write(alt)
		return ast.WalkSkipChildren, nil
	}
	_, _ = w.WriteString(`<img src="`)
	_, _ = w.Write(util.EscapeHTML(util.URLEscape(n.Destination, true)))
	_, _ = w.WriteString(`" alt="`)
	_, _ = w.Write(alt)
	_ = w.WriteByte('"')
	if n.Title != nil {
		_, _ = w.WriteString(` title="`)
		_, _ = w.Write(util.EscapeHTML(n.Title))
		_ = w.WriteByte('"')
	}
	_ = w.WriteByte('>')
	return ast.WalkSkipChildren, nil
}

// linkKind is how a link is rendered.
type linkKind struct {
	// text is true when the link is shown as text.
	text bool
	// href is the destination of the link.
	href string
	// task and doc are set for a link to a document of a task.
	task string
	doc  string
}

// classify decides how a link to dest is rendered.
func (r *docRenderer) classify(dest string) linkKind {
	if isWebURL(dest) || hasScheme(dest, "mailto:") {
		return linkKind{href: dest}
	}
	if dir, doc, ok := r.documentLink(dest); ok {
		q := url.Values{}
		q.Set("task", dir)
		q.Set("doc", doc)
		return linkKind{href: "/?" + q.Encode(), task: dir, doc: doc}
	}
	return linkKind{text: true}
}

// documentLink returns the task and the document a relative link points to, judged by the
// shape of its path alone: "<file>" or "./<file>" for a document of this task, and
// "../<dir>/<file>" for a document of another task. The fragment and the query are ignored.
// Whether the task and the document exist is checked when the link is clicked.
func (r *docRenderer) documentLink(dest string) (string, string, bool) {
	p, ok := relativePath(dest)
	if !ok {
		return "", "", false
	}
	if rest, ok := strings.CutPrefix(p, "../"); ok {
		dir, file, ok := strings.Cut(rest, "/")
		if !ok || dir == "" || dir == "." || dir == ".." || !isDocumentName(dir, file) {
			return "", "", false
		}
		return dir, file, true
	}
	if !isDocumentName(r.dir, p) {
		return "", "", false
	}
	return r.dir, p, true
}

// relativePath returns the path of a relative link without its fragment, its query, and a
// leading "./", and false if the link isn't a relative path, such as one with a scheme or
// only a fragment.
func relativePath(dest string) (string, bool) {
	p := dest
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	// A colon in the fragment or the query, such as of a heading, doesn't make a scheme.
	if p == "" || strings.Contains(p, ":") {
		return "", false
	}
	return strings.TrimPrefix(p, "./"), true
}

// isDocumentName reports whether file is the name of a document of the task in the
// directory dir.
func isDocumentName(dir, file string) bool {
	switch file {
	case dir + ".md", "README.md", "review.md", "details.md", "pr-explanation.md":
		return true
	}
	return false
}

func isWebURL(dest string) bool {
	return hasScheme(dest, "http://") || hasScheme(dest, "https://")
}

func hasScheme(dest, scheme string) bool {
	return len(dest) >= len(scheme) && strings.EqualFold(dest[:len(scheme)], scheme)
}

// writeLinkStart writes the start tag of a link.
func writeLinkStart(w util.BufWriter, kind linkKind) {
	_, _ = w.WriteString(`<a href="`)
	_, _ = w.Write(util.EscapeHTML(util.URLEscape([]byte(kind.href), true)))
	_ = w.WriteByte('"')
	if kind.task == "" {
		_, _ = w.WriteString(` target="_blank" rel="noopener noreferrer"`)
	} else {
		_, _ = w.WriteString(` data-task="`)
		_, _ = w.Write(util.EscapeHTML([]byte(kind.task)))
		_, _ = w.WriteString(`" data-doc="`)
		_, _ = w.Write(util.EscapeHTML([]byte(kind.doc)))
		_ = w.WriteByte('"')
	}
	_ = w.WriteByte('>')
}

// writeTextLinkStart writes the start tag of a link shown as text, with the destination as
// its title.
func writeTextLinkStart(w util.BufWriter, dest string) {
	_, _ = w.WriteString(`<span class="text-link" title="`)
	_, _ = w.Write(util.EscapeHTML([]byte(dest)))
	_, _ = w.WriteString(`">`)
}

// plainText returns the text of the node's descendants, such as the alt text of an image.
func plainText(source []byte, n ast.Node) []byte {
	buf := &bytes.Buffer{}
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := c.(type) {
		case *ast.Text:
			buf.Write(v.Segment.Value(source))
			if v.SoftLineBreak() || v.HardLineBreak() {
				buf.WriteByte(' ')
			}
		case *ast.String:
			buf.Write(v.Value)
		case *ast.RawHTML:
			if isHTMLComment(v, source) {
				break
			}
			for i := range v.Segments.Len() {
				seg := v.Segments.At(i)
				buf.Write(seg.Value(source))
			}
		}
		return ast.WalkContinue, nil
	})
	return buf.Bytes()
}

var _ renderer.NodeRenderer = (*docRenderer)(nil)
