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
	HTML     string
	Blocks   int
	Depth    int
	Cols     int
	Chars    int
	Features richFeatures
}

// richFeatures records the structures that justify a rich message (design decision 9).
type richFeatures struct{ Table, Heading, Task, Details, Fenced bool }

func (f richFeatures) any() bool { return f.Table || f.Heading || f.Task || f.Details || f.Fenced }

// richDisclosureTag is the only raw HTML the model may use: details (optionally open) and summary.
var richDisclosureTag = regexp.MustCompile(`</?details( open)?>|</?summary>`)

var richCodeLanguage = regexp.MustCompile(`^[A-Za-z0-9+#.-]{1,32}$`)

// richDisclosure is one open details element. Its summary may come only first, once, and no block
// may sit inside the summary.
type richDisclosure struct {
	content   bool // block or visible text other than the summary has been written
	summaries int
	inSummary bool
}

// richMarkdownToHTML renders markdown as rich HTML from a tag allowlist. ok is false when the
// document cannot be expressed within Telegram's bounds or its raw details markup is invalid; the
// caller then uses the classic path. NUL and invalid UTF-8 are normalised first.
func richMarkdownToHTML(markdown string) (richDocument, bool) {
	markdown = normalizeRichText(markdown)
	if markdown == "" {
		return richDocument{}, false
	}
	r := &richRenderer{}
	var buf bytes.Buffer
	if err := newMarkdownWith(r).Convert([]byte(markdown), &buf); err != nil {
		return richDocument{}, false
	}
	if !r.wellFormed() {
		return richDocument{}, false
	}
	doc := richDocument{HTML: buf.String(), Blocks: r.blocks, Depth: r.maxDepth, Cols: r.maxCols, Features: r.feat}
	doc.Chars = utf8.RuneCountInString(doc.HTML)
	if doc.Chars > richMaxChars || doc.Blocks > richMaxBlocks || doc.Depth > richMaxDepth || doc.Cols > richMaxColumns {
		return richDocument{}, false
	}
	return doc, true
}

// normalizeRichText replaces NUL and invalid UTF-8 bytes with U+FFFD. Valid text is unchanged.
func normalizeRichText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
}

// richRenderer emits only allowlisted tags and counts what Telegram bounds.
type richRenderer struct {
	anchors                          int // open links and images; an inner one shows only its text
	blocks, depth, maxDepth, maxCols int
	inside                           int // open list, quote, table, link, image, emphasis, strikethrough or heading
	invalid                          bool
	disc                             []richDisclosure
	feat                             richFeatures
}

func (r *richRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, r.renderHeading)
	reg.Register(ast.KindParagraph, r.renderParagraph)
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

// nest tracks the containers Telegram counts toward its 16 levels: lists, quotes, tables,
// details, links and inline formatting.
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

// container marks the span of a Markdown container; raw details and summary may not cross it.
func (r *richRenderer) container(entering bool) {
	if entering {
		r.inside++
	} else {
		r.inside--
	}
}

// mark records block content in the innermost open details.
func (r *richRenderer) mark() {
	n := len(r.disc)
	if n == 0 {
		return
	}
	if r.disc[n-1].inSummary {
		r.invalid = true
	}
	r.disc[n-1].content = true
}

// wellFormed reports whether every details and summary opened was closed in place.
func (r *richRenderer) wellFormed() bool {
	return !r.invalid && len(r.disc) == 0
}

// emptyNode is true for an element with no content. Such elements are dropped, never sent as empty tags.
func emptyNode(n ast.Node) bool { return !n.HasChildren() }

func codeIsEmpty(n ast.Node, src []byte) bool {
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		if strings.TrimSpace(string(segmentValue(lines.At(i), src))) != "" {
			return false
		}
	}
	return true
}

func listHasItems(list ast.Node) bool {
	for c := list.FirstChild(); c != nil; c = c.NextSibling() {
		if !emptyNode(c) {
			return true
		}
	}
	return false
}

// richHeadingTag maps Markdown heading levels onto Telegram's smaller set: levels 1 and 2 are h3,
// 3 is h4, 4 is h5, and 5 and 6 are h6 (decision 15 in the design).
func richHeadingTag(level int) string {
	return "h" + strconv.Itoa(min(max(level+1, 3), 6))
}

// Block elements separate themselves with their tags. Source newlines are never emitted
// outside pre/code, because Telegram does not turn them into line breaks.
func (r *richRenderer) renderHeading(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if emptyNode(n) {
		return ast.WalkSkipChildren, nil
	}
	tag := richHeadingTag(n.(*ast.Heading).Level)
	r.container(entering)
	if entering {
		r.mark()
		r.blocks++
		r.feat.Heading = true
		_, _ = w.WriteString("<" + tag + ">")
	} else {
		_, _ = w.WriteString("</" + tag + ">")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderParagraph(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if emptyNode(n) {
		return ast.WalkSkipChildren, nil
	}
	if entering {
		r.mark()
		r.blocks++
		paragraphGap(w, n.PreviousSibling())
	} else if !isParagraph(n.NextSibling()) {
		_, _ = w.WriteString("</p>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderBlockquote(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if emptyNode(n) {
		return ast.WalkSkipChildren, nil
	}
	r.nest(entering)
	r.container(entering)
	if entering {
		r.mark()
		r.blocks++
		_, _ = w.WriteString("<blockquote>")
	} else {
		_, _ = w.WriteString("</blockquote>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderList(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !listHasItems(n) {
		return ast.WalkSkipChildren, nil
	}
	r.nest(entering)
	r.container(entering)
	if entering {
		r.mark()
	}
	list := n.(*ast.List)
	if entering && isParagraph(list.PreviousSibling()) {
		_, _ = w.WriteString("<br>")
	}
	switch {
	case !entering && list.IsOrdered():
		_, _ = w.WriteString("</ol>")
	case !entering:
		_, _ = w.WriteString("</ul>")
	case list.IsOrdered() && list.Start != 1:
		_, _ = w.WriteString(`<ol start="` + strconv.Itoa(list.Start) + `">`)
	case list.IsOrdered():
		_, _ = w.WriteString("<ol>")
	default:
		_, _ = w.WriteString("<ul>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderListItem(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if emptyNode(n) {
		return ast.WalkSkipChildren, nil
	}
	if entering {
		r.blocks++
		_, _ = w.WriteString("<li>")
	} else {
		_, _ = w.WriteString("</li>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderCode(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if codeIsEmpty(n, src) {
		return ast.WalkSkipChildren, nil
	}
	if !entering {
		_, _ = w.WriteString("</code></pre>")
		return ast.WalkContinue, nil
	}
	r.mark()
	r.blocks++
	open := "<pre><code>"
	if fenced, ok := n.(*ast.FencedCodeBlock); ok {
		r.feat.Fenced = true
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

// renderHTMLBlock joins the block's lines first, so a newline between two lines of raw text
// becomes one <br> instead of a lost break at each line end. A raw block with visible text
// outside any summary is one block.
func (r *richRenderer) renderHTMLBlock(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	block := n.(*ast.HTMLBlock)
	var raw []byte
	for i := 0; i < block.Lines().Len(); i++ {
		raw = append(raw, segmentValue(block.Lines().At(i), src)...)
	}
	if block.HasClosure() {
		raw = append(raw, block.ClosureLine.Value(src)...)
	}
	if r.writeRaw(w, raw) {
		r.blocks++
	}
	return ast.WalkContinue, nil
}

// writeRaw escapes raw HTML except the allowlisted details and summary tags. It reports whether
// the raw text had visible text outside a summary.
func (r *richRenderer) writeRaw(w util.BufWriter, raw []byte) bool {
	s := string(raw)
	last, visible := 0, false
	for _, loc := range richDisclosureTag.FindAllStringIndex(s, -1) {
		visible = r.writeText(w, s[last:loc[0]]) || visible
		tag := s[loc[0]:loc[1]]
		r.disclosure(tag)
		_, _ = w.WriteString(tag)
		last = loc[1]
	}
	return r.writeText(w, s[last:]) || visible
}

// writeText escapes text. Telegram ignores source newlines, so a newline inside text becomes <br>;
// a whitespace run that only separates tags is dropped.
func (r *richRenderer) writeText(w util.BufWriter, s string) bool {
	if strings.TrimSpace(s) == "" && strings.Contains(s, "\n") {
		return false
	}
	s = strings.Trim(s, "\n")
	_, _ = w.WriteString(strings.ReplaceAll(string(util.EscapeHTML([]byte(s))), "\n", "<br>"))
	visible := strings.TrimSpace(s) != "" && (len(r.disc) == 0 || !r.disc[len(r.disc)-1].inSummary)
	if visible && len(r.disc) > 0 {
		r.disc[len(r.disc)-1].content = true
	}
	return visible
}

// disclosure tracks the raw details and summary tags in document order with one stack.
func (r *richRenderer) disclosure(tag string) {
	switch tag {
	case "<summary>":
		r.openSummary()
	case "</summary>":
		r.closeSummary()
	case "</details>":
		r.closeDetails()
	default:
		r.openDetails()
	}
}

func (r *richRenderer) openDetails() {
	if r.inside > 0 {
		r.invalid = true
	}
	r.mark()
	r.nest(true) // details count toward the 16 levels
	r.blocks++   // the page counts details blocks
	r.feat.Details = true
	r.disc = append(r.disc, richDisclosure{})
}

func (r *richRenderer) closeDetails() {
	if r.inside > 0 || len(r.disc) == 0 || r.disc[len(r.disc)-1].inSummary || r.disc[len(r.disc)-1].summaries == 0 {
		r.invalid = true
	}
	if len(r.disc) == 0 {
		return
	}
	r.disc = r.disc[:len(r.disc)-1]
	r.nest(false)
}

func (r *richRenderer) openSummary() {
	n := len(r.disc)
	if r.inside > 0 || n == 0 {
		r.invalid = true
		return
	}
	top := &r.disc[n-1]
	if top.inSummary || top.summaries > 0 || top.content {
		r.invalid = true
	}
	top.summaries++
	top.inSummary = true
}

func (r *richRenderer) closeSummary() {
	n := len(r.disc)
	if n == 0 || !r.disc[n-1].inSummary {
		r.invalid = true
		return
	}
	r.disc[n-1].inSummary = false
}

func (r *richRenderer) renderThematicBreak(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		r.mark()
		r.blocks++
		_, _ = w.WriteString("<hr>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderTable(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	r.nest(entering)
	r.container(entering)
	if entering {
		r.mark()
		r.feat.Table = true
		_, _ = w.WriteString("<table bordered>")
	} else {
		_, _ = w.WriteString("</table>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderTableRow(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		_, _ = w.WriteString("</tr>")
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

// renderText writes a soft or hard line break as <br>, the only way Telegram breaks a line.
// The page does not name <br> as a block; it is counted anyway, conservatively.
func (r *richRenderer) renderText(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	t := n.(*ast.Text)
	_, _ = w.Write(util.EscapeHTML(t.Segment.Value(src)))
	if t.SoftLineBreak() || t.HardLineBreak() {
		r.blocks++
		_, _ = w.WriteString("<br>")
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
	if emptyNode(n) {
		return ast.WalkSkipChildren, nil
	}
	r.nest(entering)
	r.container(entering)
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

func (r *richRenderer) renderStrikethrough(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if emptyNode(n) {
		return ast.WalkSkipChildren, nil
	}
	r.nest(entering)
	r.container(entering)
	if entering {
		_, _ = w.WriteString("<s>")
	} else {
		_, _ = w.WriteString("</s>")
	}
	return ast.WalkContinue, nil
}

func (r *richRenderer) renderTaskCheckBox(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		r.feat.Task = true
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
	return r.renderAnchor(w, n, n.(*ast.Link).Destination, entering), nil
}

// renderImage keeps the alt text as a link when the source is http or https, never embedding media.
func (r *richRenderer) renderImage(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	return r.renderAnchor(w, n, n.(*ast.Image).Destination, entering), nil
}

// renderAnchor drops the anchor when it has no text: the URL then shows as escaped text, the only
// information left. The URL is never a tag; it is escaped like any other text.
func (r *richRenderer) renderAnchor(w util.BufWriter, n ast.Node, dest []byte, entering bool) ast.WalkStatus {
	if emptyNode(n) {
		if entering {
			_, _ = w.Write(util.EscapeHTML(dest))
		}
		return ast.WalkSkipChildren
	}
	r.nest(entering)
	r.container(entering)
	if entering {
		if r.anchors == 0 && safeRichURL(dest) {
			_, _ = w.WriteString(`<a href="` + string(util.EscapeHTML(dest)) + `">`)
		}
		r.anchors++
	} else {
		r.anchors--
		if r.anchors == 0 && safeRichURL(dest) {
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
	if safeRichURL(link.URL(src)) && r.anchors == 0 {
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
		seg := segmentValue(raw.Segments.At(i), src)
		// details and summary are block markup; inline they would cross the paragraph.
		if richDisclosureTag.Match(seg) {
			r.invalid = true
		}
		r.writeRaw(w, seg)
	}
	return ast.WalkSkipChildren, nil
}

// segmentValue reads a segment from a value the caller owns (goldmark's Value has a pointer receiver,
// so the parameter must be addressable; calling Value on lines.At(i) directly does not compile).
func segmentValue(seg text.Segment, src []byte) []byte {
	return seg.Value(src)
}

// safeRichURL accepts absolute http and https URLs only.
func safeRichURL(dest []byte) bool {
	u, err := url.Parse(string(dest))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// paragraphGap opens a paragraph after prev. Two paragraphs in a row share one <p> with two <br>
// between them, the blank line of the classic format; a paragraph after a list gets one <br> first.
// The breaks are inline line breaks: they add no block to the count, which follows the page's list
// of blocks (paragraphs keep their existing count).
func paragraphGap(w util.BufWriter, prev ast.Node) {
	switch {
	case isParagraph(prev):
		_, _ = w.WriteString("<br><br>")
	case isList(prev):
		_, _ = w.WriteString("<br><p>")
	default:
		_, _ = w.WriteString("<p>")
	}
}

// isParagraph and isList report whether a sibling is a non-empty block of that kind.
func isParagraph(n ast.Node) bool { return n != nil && n.Kind() == ast.KindParagraph && !emptyNode(n) }

func isList(n ast.Node) bool { return n != nil && n.Kind() == ast.KindList && listHasItems(n) }
