package telegram

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Telegram rich message bounds (Bot API, Rich Message Limits, read 2026-12-29).
const (
	richMaxChars   = 32768
	richMaxBlocks  = 500
	richMaxDepth   = 16
	richMaxColumns = 20
)

// richDocument is one rich message body and the counts Telegram bounds.
type richDocument struct {
	HTML   string
	Blocks int
	Depth  int
	Cols   int
	Chars  int
}

// richDetailsTag is the only raw HTML the model may use: the collapsible section tags.
var richDetailsTag = regexp.MustCompile(`</?(details|summary)( open)?>`)

var richCodeLanguage = regexp.MustCompile(`^[A-Za-z0-9+#.-]{1,32}$`)

// richMarkdownToHTML renders markdown as rich HTML from a tag allowlist. ok is false when the
// document cannot be expressed within Telegram's bounds; the caller then uses the classic path.
func richMarkdownToHTML(markdown string) (richDocument, bool) {
	if markdown == "" {
		return richDocument{}, false
	}
	r := &richRenderer{}
	var buf bytes.Buffer
	if err := newMarkdownWith(r).Convert([]byte(markdown), &buf); err != nil {
		return richDocument{}, false
	}
	if r.unbalanced || r.details != 0 || r.summary != 0 {
		return richDocument{}, false
	}
	doc := richDocument{HTML: buf.String(), Blocks: r.blocks, Depth: r.maxDepth, Cols: r.maxCols}
	doc.Chars = utf8.RuneCountInString(doc.HTML)
	if doc.Chars > richMaxChars || doc.Blocks > richMaxBlocks || doc.Depth > richMaxDepth || doc.Cols > richMaxColumns {
		return richDocument{}, false
	}
	return doc, true
}

// richRenderer emits only allowlisted tags and counts what Telegram bounds.
type richRenderer struct {
	blocks, depth, maxDepth, maxCols int
	details, summary                 int
	unbalanced                       bool
}

func (r *richRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, r.renderHeading)
	reg.Register(ast.KindParagraph, r.renderParagraph)
	reg.Register(ast.KindTextBlock, r.renderTextBlock)
	reg.Register(ast.KindBlockquote, r.renderBlockquote)
	reg.Register(ast.KindList, r.renderList)
	reg.Register(ast.KindListItem, r.renderListItem)
	reg.Register(ast.KindCodeBlock, r.renderCode)
	reg.Register(ast.KindFencedCodeBlock, r.renderCode)
	reg.Register(ast.KindHTMLBlock, r.renderHTMLBlock)
	reg.Register(ast.KindThematicBreak, r.renderThematicBreak)
	reg.Register(extast.KindTable, r.renderTable)
	reg.Register(extast.KindTableHeader, r.renderTableRow)
	reg.Register(extast.KindTableRow, r.renderTableRow)
	reg.Register(extast.KindTableCell, r.renderTableCell)
	reg.Register(ast.KindText, r.renderText)
	reg.Register(ast.KindString, r.renderString)
	reg.Register(ast.KindCodeSpan, r.renderCodeSpan)
	reg.Register(ast.KindEmphasis, r.renderEmphasis)
	reg.Register(ast.KindLink, r.renderLink)
	reg.Register(ast.KindImage, r.renderImage)
	reg.Register(ast.KindAutoLink, r.renderAutoLink)
	reg.Register(ast.KindRawHTML, r.renderRawHTML)
	reg.Register(extast.KindStrikethrough, r.renderStrikethrough)
	reg.Register(extast.KindTaskCheckBox, r.renderTaskCheckBox)
}

// nest tracks quotes and lists, the containers Telegram counts toward its depth limit.
func (r *richRenderer) nest(entering bool) {
	if !entering {
		r.depth--
		return
	}
	r.depth++
	if r.depth > r.maxDepth {
		r.maxDepth = r.depth
	}
}

func (r *richRenderer) renderHeading(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	level := n.(*ast.Heading).Level
	level = min(max(level, 1), 6)
	tag := "h" + strconv.Itoa(level)
	if entering {
		r.blocks++
		_, _ = w.WriteString("<" + tag + ">")
	} else {
		_, _ = w.WriteString("</" + tag + ">\n")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderParagraph(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		r.blocks++
		_, _ = w.WriteString("<p>")
	} else {
		_, _ = w.WriteString("</p>\n")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderTextBlock(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		_, _ = w.WriteString("\n")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderBlockquote(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	r.nest(entering)
	if entering {
		r.blocks++
		_, _ = w.WriteString("<blockquote>")
	} else {
		_, _ = w.WriteString("</blockquote>\n")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderList(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	r.nest(entering)
	list := n.(*ast.List)
	switch {
	case !entering && list.IsOrdered():
		_, _ = w.WriteString("</ol>\n")
	case !entering:
		_, _ = w.WriteString("</ul>\n")
	case list.IsOrdered() && list.Start != 1:
		_, _ = w.WriteString(`<ol start="` + strconv.Itoa(list.Start) + `">`)
	case list.IsOrdered():
		_, _ = w.WriteString("<ol>")
	default:
		_, _ = w.WriteString("<ul>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderListItem(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		r.blocks++
		_, _ = w.WriteString("<li>")
	} else {
		_, _ = w.WriteString("</li>\n")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderCode(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		_, _ = w.WriteString("</code></pre>\n")
		return ast.WalkContinue, nil
	}
	r.blocks++
	open := "<pre><code>"
	if fenced, ok := n.(*ast.FencedCodeBlock); ok {
		if lang := string(fenced.Language(src)); richCodeLanguage.MatchString(lang) {
			open = `<pre><code class="language-` + lang + `">`
		}
	}
	_, _ = w.WriteString(open)
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		_, _ = w.Write(util.EscapeHTML(segmentValue(lines.At(i), src)))
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderHTMLBlock(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	r.blocks++
	block := n.(*ast.HTMLBlock)
	for i := 0; i < block.Lines().Len(); i++ {
		r.writeRaw(w, segmentValue(block.Lines().At(i), src))
	}
	if block.HasClosure() {
		r.writeRaw(w, block.ClosureLine.Value(src))
	}
	return ast.WalkContinue, nil
}

// writeRaw escapes raw HTML except the allowlisted collapsible-section tags.
func (r *richRenderer) writeRaw(w util.BufWriter, raw []byte) {
	s := string(raw)
	last := 0
	for _, loc := range richDetailsTag.FindAllStringIndex(s, -1) {
		_, _ = w.Write(util.EscapeHTML([]byte(s[last:loc[0]])))
		tag := s[loc[0]:loc[1]]
		r.trackTag(tag)
		_, _ = w.WriteString(tag)
		last = loc[1]
	}
	_, _ = w.Write(util.EscapeHTML([]byte(s[last:])))
}

func (r *richRenderer) trackTag(tag string) {
	delta := 1
	if strings.HasPrefix(tag, "</") {
		delta = -1
	}
	counter := &r.details
	if strings.Contains(tag, "summary") {
		counter = &r.summary
	}
	*counter += delta
	if *counter < 0 {
		r.unbalanced = true
	}
}

func (r *richRenderer) renderThematicBreak(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		r.blocks++
		_, _ = w.WriteString("<hr>\n")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderTable(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<table bordered>")
	} else {
		_, _ = w.WriteString("</table>\n")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderTableRow(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		_, _ = w.WriteString("</tr>\n")
		return ast.WalkContinue, nil
	}
	r.blocks++
	if n.Kind() == extast.KindTableHeader {
		cols := 0
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			cols++
		}
		r.maxCols = max(r.maxCols, cols)
	}
	_, _ = w.WriteString("<tr>")
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderTableCell(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	tag := "td"
	if n.Parent().Kind() == extast.KindTableHeader {
		tag = "th"
	}
	if !entering {
		_, _ = w.WriteString("</" + tag + ">")
		return ast.WalkContinue, nil
	}
	align := ""
	switch n.(*extast.TableCell).Alignment {
	case extast.AlignLeft:
		align = ` align="left"`
	case extast.AlignCenter:
		align = ` align="center"`
	case extast.AlignRight:
		align = ` align="right"`
	}
	_, _ = w.WriteString("<" + tag + align + ">")
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderText(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	t := n.(*ast.Text)
	_, _ = w.Write(util.EscapeHTML(t.Segment.Value(src)))
	if t.SoftLineBreak() || t.HardLineBreak() {
		_, _ = w.WriteString("\n")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderString(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.Write(util.EscapeHTML(n.(*ast.String).Value))
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderCodeSpan(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<code>")
	} else {
		_, _ = w.WriteString("</code>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderEmphasis(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	tag := "i"
	if n.(*ast.Emphasis).Level == 2 {
		tag = "b"
	}
	if entering {
		_, _ = w.WriteString("<" + tag + ">")
	} else {
		_, _ = w.WriteString("</" + tag + ">")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderStrikethrough(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<s>")
	} else {
		_, _ = w.WriteString("</s>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderTaskCheckBox(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		if n.(*extast.TaskCheckBox).IsChecked {
			_, _ = w.WriteString(`<input type="checkbox" checked>`)
		} else {
			_, _ = w.WriteString(`<input type="checkbox">`)
		}
	}
	return ast.WalkContinue, nil
}

// renderLink emits an anchor only for http and https destinations; any other link is its text.
func (r *richRenderer) renderLink(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	dest := n.(*ast.Link).Destination
	return r.writeAnchor(w, dest, entering), nil
}

// renderImage keeps the alt text as a link when the source is http or https, never embedding media.
func (r *richRenderer) renderImage(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	dest := n.(*ast.Image).Destination
	return r.writeAnchor(w, dest, entering), nil
}

func (r *richRenderer) writeAnchor(w util.BufWriter, dest []byte, entering bool) ast.WalkStatus {
	if safeRichURL(dest) {
		if entering {
			_, _ = w.WriteString(`<a href="` + string(util.EscapeHTML(dest)) + `">`)
		} else {
			_, _ = w.WriteString("</a>")
		}
	}
	return ast.WalkContinue
}

func (r *richRenderer) renderAutoLink(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	link := n.(*ast.AutoLink)
	label := util.EscapeHTML(link.Label(src))
	if safeRichURL(link.URL(src)) {
		_, _ = w.WriteString(`<a href="` + string(util.EscapeHTML(link.URL(src))) + `">` + string(label) + "</a>")
	} else {
		_, _ = w.Write(label)
	}
	return ast.WalkSkipChildren, nil
}

func (r *richRenderer) renderRawHTML(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	raw := n.(*ast.RawHTML)
	for i := 0; i < raw.Segments.Len(); i++ {
		r.writeRaw(w, segmentValue(raw.Segments.At(i), src))
	}
	return ast.WalkSkipChildren, nil
}

// segmentValue reads a segment from a value the caller owns (goldmark's Value has a pointer receiver).
func segmentValue(seg text.Segment, src []byte) []byte {
	return seg.Value(src)
}

// safeRichURL accepts absolute http and https URLs only.
func safeRichURL(dest []byte) bool {
	u, err := url.Parse(string(dest))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
