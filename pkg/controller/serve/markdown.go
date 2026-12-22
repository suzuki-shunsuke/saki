package serve

import (
	"bytes"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/suzuki-shunsuke/saki/pkg/task"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// docRendererPriority places docRenderer before goldmark's HTML renderer (1000), so that
// its functions replace the HTML renderer's for the kinds it registers.
const docRendererPriority = 100

// documentPath is where a document of a task is.
type documentPath struct {
	// dir is the directory name of the task.
	dir string
	// file is the path of the document in the task's directory, separated by slashes.
	file string
}

// renderMarkdown renders the document at current as an HTML fragment.
// It supports CommonMark and GFM. Raw HTML is shown as the text written, rather than
// interpreted or dropped, except HTML comments, which aren't shown. Links and images are
// rewritten as docRenderer says, exists telling whether a document exists. cl, if not nil, marks the table of the Checklist of a
// project's document (see markChecklist).
func renderMarkdown(current *documentPath, source []byte, exists func(*documentPath) bool, cl *checklistView) ([]byte, error) {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(
			renderer.WithNodeRenderers(util.Prioritized(&docRenderer{current: current, exists: exists}, docRendererPriority)),
		),
	)
	doc := md.Parser().Parse(text.NewReader(source))
	if cl != nil {
		markChecklist(doc, source, cl)
	}
	buf := &bytes.Buffer{}
	if err := md.Renderer().Render(buf, source, doc); err != nil {
		return nil, fmt.Errorf("render the markdown: %w", err)
	}
	return buf.Bytes(), nil
}

// checklistView is the Checklist of the project whose document is rendered, for the page to
// edit the due dates of its rows.
type checklistView struct {
	// project is the project id.
	project string
	// rows are the rows generated from the tasks, in the order of the table.
	rows []*task.ChecklistRow
	// inSync tells that the table in the document is the one generated from the tasks, so
	// that its rows are the rows in order.
	inSync bool
}

// markChecklist marks the table of the Checklist: the table right after the start marker,
// both at the top level of the document. When the Checklist is in sync, the table gets
// data-checklist with the project id, and each row of its body gets data-task with the row's
// task id and data-due-date with its due_date, so that the page can edit the due dates.
// Otherwise the table gets data-checklist-stale with the project id, so that the page tells
// why it can't be edited. Nothing is marked when the table isn't found, or when the number
// of its rows isn't that of the rows generated, which doesn't happen for a table in sync.
func markChecklist(doc ast.Node, source []byte, cl *checklistView) {
	table := findChecklistTable(doc, source)
	if table == nil {
		return
	}
	if !cl.inSync {
		table.SetAttributeString("data-checklist-stale", cl.project)
		return
	}
	var rows []*east.TableRow
	for c := table.FirstChild(); c != nil; c = c.NextSibling() {
		if r, ok := c.(*east.TableRow); ok {
			rows = append(rows, r)
		}
	}
	if len(rows) != len(cl.rows) {
		return
	}
	table.SetAttributeString("data-checklist", cl.project)
	for i, r := range rows {
		r.SetAttributeString("data-task", cl.rows[i].ID)
		r.SetAttributeString("data-due-date", cl.rows[i].DueDate)
	}
}

// findChecklistTable returns the table right after the start marker of the Checklist, both at
// the top level of the document, or nil if there is none.
func findChecklistTable(doc ast.Node, source []byte) *east.Table {
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		block, ok := n.(*ast.HTMLBlock)
		if !ok || block.Lines().Len() == 0 {
			continue
		}
		first := block.Lines().At(0)
		if !task.IsChecklistStartMarker(string(first.Value(source))) {
			continue
		}
		table, _ := n.NextSibling().(*east.Table)
		return table
	}
	return nil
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
	// current is the document rendered.
	current *documentPath
	// exists tells whether a document exists.
	exists func(*documentPath) bool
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
	if p := r.documentLink(dest); p != nil {
		q := url.Values{}
		q.Set("task", p.dir)
		q.Set("doc", p.file)
		return linkKind{href: "/?" + q.Encode(), task: p.dir, doc: p.file}
	}
	return linkKind{text: true}
}

// documentLink returns the document a relative link points to from the document rendered, or
// nil if it isn't a document under the directory of a task. The fragment and the query are
// ignored. A link to one of the names isDocumentName tells is taken without checking that the
// file exists, which is checked when the link is clicked. Other files must exist, because
// documents quote links of other repositories, such as docs/install.md.
func (r *docRenderer) documentLink(dest string) *documentPath {
	p, ok := relativePath(dest)
	if !ok || strings.HasPrefix(p, "/") {
		return nil
	}
	p, err := url.PathUnescape(p)
	if err != nil {
		return nil
	}
	// The path in the tasks directory. It starts with ".." when it's out of the directory.
	dir, file, ok := strings.Cut(path.Join(r.current.dir, path.Dir(r.current.file), p), "/")
	if !ok || strings.HasPrefix(dir, ".") {
		return nil
	}
	doc := &documentPath{dir: dir, file: file}
	if isDocumentName(dir, file) || r.exists(doc) {
		return doc
	}
	return nil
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

// isDocumentName reports whether file is one of the names task.Documents returns for the task
// in the directory dir.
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
