package serve

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/suzuki-shunsuke/saki/pkg/task"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	east "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer"
	"github.com/yuin/goldmark/v2/renderer/html"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// urlRegexp and wwwURLRegexp are goldmark v1's patterns of a bare URL, made only of ASCII
// characters, so that a URL ends before the text written right after it, such as
// full-width punctuation. goldmark v2's default, as GFM, takes it up to the next space.
var (
	urlRegexp    = regexp.MustCompile(`^(?:http|https|ftp)://[-a-zA-Z0-9@:%._\+~#=]{1,256}\.[a-z]+(?::\d+)?(?:[/#?][-a-zA-Z0-9@:%_+.~#$!?&/=\(\);,'">\^{}\[\]` + "`" + `]*)?`)
	wwwURLRegexp = regexp.MustCompile(`^www\.[-a-zA-Z0-9@:%._\+~#=]{1,256}\.[a-z]+(?:[/#?][-a-zA-Z0-9@:%_\+.~#!?&/=\(\);,'">\^{}\[\]` + "`" + `]*)?`)
)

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
	p := parser.New(parser.WithExtensions(
		extension.NewLinkifyParser(extension.WithURLRegexp(urlRegexp), extension.WithWWWRegexp(wwwURLRegexp)),
		extension.NewTableParser(),
		extension.NewStrikethroughParser(),
		extension.NewTaskListItemParser(),
	))
	r := html.New(
		html.WithExtensions(extension.NewGFMHTMLRenderer()),
		html.WithNodeRenderers((&docRenderer{current: current, exists: exists}).nodeRenderers()),
	)
	doc := p.Parse(source)
	if cl != nil {
		markChecklist(doc, source, cl)
	}
	buf := &bytes.Buffer{}
	if err := r.Render(buf, source, doc); err != nil {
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
		setAttribute(table, "data-checklist-stale", cl.project)
		return
	}
	var rows []*east.TableRow
	for c := table.FirstChild(); c != nil; c = c.NextSibling() {
		body, ok := c.(*east.TableBody)
		if !ok {
			continue
		}
		for rc := body.FirstChild(); rc != nil; rc = rc.NextSibling() {
			if r, ok := rc.(*east.TableRow); ok {
				rows = append(rows, r)
			}
		}
	}
	if len(rows) != len(cl.rows) {
		return
	}
	setAttribute(table, "data-checklist", cl.project)
	for i, r := range rows {
		setAttribute(r, "data-task", cl.rows[i].ID)
		setAttribute(r, "data-due-date", cl.rows[i].DueDate)
	}
}

// setAttribute sets the attribute name of n to value, written as it is.
func setAttribute(n ast.Node, name, value string) {
	n.SetAttribute(name, text.NewMultiLineValueFromString(value, text.IdentityDecoder))
}

// findChecklistTable returns the table right after the start marker of the Checklist, both at
// the top level of the document, or nil if there is none.
func findChecklistTable(doc ast.Node, source []byte) *east.Table {
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		block, ok := n.(*ast.HTMLBlock)
		if !ok {
			continue
		}
		segs := block.Value.Segments()
		if len(segs) == 0 {
			continue
		}
		if !task.IsChecklistStartMarker(segs[0].Str(source)) {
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

// nodeRenderers returns the renderers of the kinds docRenderer renders, which replace those
// of goldmark's HTML renderer.
func (r *docRenderer) nodeRenderers() map[ast.NodeKind]html.NodeRenderer {
	return map[ast.NodeKind]html.NodeRenderer{
		ast.KindRawHTML:   html.NodeRendererFunc(r.renderRawHTML),
		ast.KindHTMLBlock: html.NodeRendererFunc(r.renderHTMLBlock),
		ast.KindLink:      html.NodeRendererFunc(r.renderLink),
		ast.KindAutoLink:  html.NodeRendererFunc(r.renderAutoLink),
		ast.KindImage:     html.NodeRendererFunc(r.renderImage),
	}
}

func (r *docRenderer) renderRawHTML(writer io.Writer, source []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	w := writer.(util.BufWriter) //nolint:forcetypeassert // the HTML renderer writes to a util.BufWriter
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	n := node.(*ast.RawHTML) //nolint:forcetypeassert // registered for KindRawHTML
	if isHTMLComment(n, source) {
		return ast.WalkSkipChildren, nil
	}
	_, _ = w.Write(util.EscapeHTML(n.Value.Bytes(source)))
	return ast.WalkSkipChildren, nil
}

// renderHTMLBlock writes the whole block when entering, and nothing when exiting: the walk
// calls it on exiting even if entering returns WalkSkipChildren.
func (r *docRenderer) renderHTMLBlock(writer io.Writer, source []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	w := writer.(util.BufWriter) //nolint:forcetypeassert // the HTML renderer writes to a util.BufWriter
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.HTMLBlock) //nolint:forcetypeassert // registered for KindHTMLBlock
	text := stripHTMLComments(n.Value.Bytes(source))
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
	return bytes.HasPrefix(n.Value.Bytes(source), []byte("<!--"))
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

func (r *docRenderer) renderLink(writer io.Writer, source []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	w := writer.(util.BufWriter) //nolint:forcetypeassert // the HTML renderer writes to a util.BufWriter
	n := node.(*ast.Link)        //nolint:forcetypeassert // registered for KindLink
	dest := n.Destination.Value(source)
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

func (r *docRenderer) renderAutoLink(writer io.Writer, source []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	w := writer.(util.BufWriter) //nolint:forcetypeassert // the HTML renderer writes to a util.BufWriter
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink) //nolint:forcetypeassert // registered for KindAutoLink
	// goldmark v2 keeps the destination of an autolink as written. Resolve its backslash
	// escapes and entity and numeric references as goldmark v1 did.
	dest := string(text.NewDecoder().Decode(n.Destination.Bytes(source)))
	label := util.EscapeHTML(n.Label.Bytes(source))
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

func (r *docRenderer) renderImage(writer io.Writer, source []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	w := writer.(util.BufWriter) //nolint:forcetypeassert // the HTML renderer writes to a util.BufWriter
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.Image) //nolint:forcetypeassert // registered for KindImage
	alt := util.EscapeHTML(plainText(source, n))
	dest := n.Destination.Value(source)
	if !isWebURL(dest) {
		_, _ = w.Write(alt)
		return ast.WalkSkipChildren, nil
	}
	_, _ = w.WriteString(`<img src="`)
	_, _ = w.Write(util.URLEscape([]byte(dest)))
	_, _ = w.WriteString(`" alt="`)
	_, _ = w.Write(alt)
	_ = w.WriteByte('"')
	if !n.Title.IsEmpty() {
		_, _ = w.WriteString(` title="`)
		_, _ = w.Write(util.EscapeHTML(n.Title.Bytes(source)))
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
// ignored. A link to one of the names task.IsDocumentName tells is taken without checking that the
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
	if task.IsDocumentName(file) || r.exists(doc) {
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

func isWebURL(dest string) bool {
	return hasScheme(dest, "http://") || hasScheme(dest, "https://")
}

func hasScheme(dest, scheme string) bool {
	return len(dest) >= len(scheme) && strings.EqualFold(dest[:len(scheme)], scheme)
}

// writeLinkStart writes the start tag of a link.
func writeLinkStart(w util.BufWriter, kind linkKind) {
	_, _ = w.WriteString(`<a href="`)
	_, _ = w.Write(util.URLEscape([]byte(kind.href)))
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
			buf.Write(v.Value.Bytes(source))
			if v.SoftLineBreak() || v.HardLineBreak() {
				buf.WriteByte(' ')
			}
		case *ast.CodeSpan:
			// Value is the content without the space stripped at each end, as it's shown.
			buf.WriteString(v.Value.Value(source))
		case *ast.RawHTML:
			if isHTMLComment(v, source) {
				break
			}
			buf.Write(v.Value.Bytes(source))
		}
		return ast.WalkContinue, nil
	})
	return buf.Bytes()
}
