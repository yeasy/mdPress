// Package typst provides a Markdown-to-Typst converter and Typst PDF generator.
package typst

import (
	"errors"
	"html"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"github.com/yeasy/mdpress/internal/markdown"
)

// MarkdownToTypstConverter converts CommonMark + GFM Markdown to Typst markup.
//
// The Markdown is parsed with goldmark — the same parser, with the same GFM
// extensions, that produces mdpress's HTML — and the resulting syntax tree is
// rendered to Typst. Rendering from the tree rather than rewriting the source
// text line by line is what makes the output trustworthy: every character of
// prose reaches Typst as escaped literal text, and only the converter itself
// emits Typst syntax. Markdown and Typst disagree about which characters are
// special (Typst reads "//" as a comment, "~" as a non-breaking space, "-1" as a
// minus sign, a lone "]" as a syntax error, "= " at a line start as a heading),
// so any source text passed through unescaped either silently loses content
// or aborts the whole PDF.
//
// The mapping:
//   - headings → `= Heading <label>` (function form inside containers), the
//     label carrying the heading's HTML id, namespaced by chapter
//   - emphasis/strong/strikethrough → #emph[…], #strong[…], #strike[…]
//   - code spans → `code` (or #raw("…") when the code contains a backtick)
//   - fenced/indented code → ```lang … ``` raw blocks
//   - links → #link("url")[text], or #link(<label>)[text] inside the book;
//     images → #image("path", alt: "…")
//   - lists/blockquotes/tables → #list, #enum, #quote, #table
//   - footnotes → #footnote[…]
//   - $…$ and $$…$$ math → Typst math (latexmath.go)
//   - raw HTML → the few elements with a typographic meaning (html.go)
type MarkdownToTypstConverter struct {
	// ResolveImage maps an image destination, as written in the Markdown, to
	// the path Typst should load. Returning ok=false renders the image's alt
	// text instead. When nil, local paths are used as written (percent-decoded,
	// with '\' separators normalized) and remote or data: URLs — which Typst
	// cannot load — fall back to the alt text.
	ResolveImage func(dest string) (path string, ok bool)
	// References numbers the figures and tables marked with "{#id}" and
	// resolves {{ref:id}} placeholders exactly as the HTML output does. When
	// nil, placeholders stay literal and a figure's caption is its alt text.
	References References
	// Logger receives warnings about content the PDF cannot reproduce, such
	// as a link to a heading that does not exist. Each distinct warning is
	// logged once per conversion. When nil, slog.Default() is used.
	Logger *slog.Logger
}

// References is the book's cross-reference index, built from the HTML
// output (crossref.Resolver), so the Typst PDF prints the same numbers.
type References interface {
	// ReferenceText returns the text of a {{ref:id}} placeholder written in
	// the chapter file chapter ("Figure 1", "§1.2").
	ReferenceText(chapter, id string) (string, bool)
	// CaptionText returns the numbered caption of the figure or table id
	// ("Figure 1: Architecture").
	CaptionText(id string) (string, bool)
}

// newMarkdownParser returns a goldmark instance configured with the same
// syntax extensions mdpress's HTML pipeline enables, so a document means the
// same thing in every output format.
func newMarkdownParser() goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(
			extension.NewTable(),
			extension.Strikethrough,
			extension.TaskList,
			extension.Linkify,
			extension.Footnote,
		),
		// "## Heading {#custom-id}" sets the heading id instead of printing
		// the braces, exactly as in the HTML output.
		goldmark.WithParserOptions(parser.WithAttribute(), markdown.CrossRefTargets()),
	)
}

// parseMarkdown parses src into a goldmark document.
func parseMarkdown(src []byte) ast.Node {
	return newMarkdownParser().Parser().Parse(text.NewReader(src))
}

// Convert converts one Markdown document to Typst markup.
func (c *MarkdownToTypstConverter) Convert(markdown string) string {
	return c.ConvertBook([]Chapter{{Markdown: markdown}})
}

// ConvertBook converts the chapters of a book to the body of one Typst
// document. Every heading gets a label, namespaced by chapter so that two
// chapters' "Overview" headings stay distinct, and links between chapters
// ("other.md", "other.md#id", "#id") become links to those labels.
func (c *MarkdownToTypstConverter) ConvertBook(chapters []Chapter) string {
	w := &warner{logger: c.Logger}
	r := &typstRenderer{
		book:         newBook(chapters, c.References, w.warn),
		resolveImage: c.ResolveImage,
		warn:         w.warn,
	}
	if r.resolveImage == nil {
		r.resolveImage = defaultImagePath
	}
	bodies := make([]string, len(r.book.chapters))
	for i, ch := range r.book.chapters {
		r.ch = ch
		r.w = typstWriter{}
		r.renderChapter(ch)
		bodies[i] = strings.TrimSpace(r.w.String())
	}
	parts := make([]string, 0, len(bodies))
	for i, body := range bodies {
		if ch := r.book.chapters[i]; ch.anchorElement && ch.anchorLinked {
			// Nothing else carries the label a link to this chapter file
			// jumps to, so an invisible element is placed for it. Links may
			// point forward, which is why this happens after rendering.
			body = strings.TrimSpace("#metadata(none)" + typstLabelMarkup(ch.anchor) + "\n" + body)
		}
		if body != "" {
			parts = append(parts, body)
		}
	}
	return strings.Join(parts, "\n\n")
}

// typstRenderer walks a goldmark syntax tree and writes Typst markup.
type typstRenderer struct {
	book *book
	ch   *bookChapter // the chapter being rendered
	src  []byte       // its source

	w            typstWriter
	resolveImage func(string) (string, bool)
	warn         func(key, msg string, args ...any)
	// htmlBlocks caches rendered HTML blocks; see renderHTMLBlock.
	htmlBlocks map[*ast.HTMLBlock]htmlBlockOutput
}

// renderChapter renders one chapter, preceded by its title when it has no
// heading of its own to open with.
func (r *typstRenderer) renderChapter(ch *bookChapter) {
	r.src = ch.src
	if ch.titled {
		r.src = ch.titleSrc
		r.writeHeading(ch.title, true, ch.anchor)
		r.src = ch.src
		if r.emitsAnyBlock(ch.doc) {
			r.w.raw("\n\n")
		}
	}
	r.renderBlockChildren(ch.doc, false, true)
}

// emitsAnyBlock reports whether any block child of n produces output.
func (r *typstRenderer) emitsAnyBlock(n ast.Node) bool {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if r.emitsBlock(c) {
			return true
		}
	}
	return false
}

// ---- Blocks ----

// renderBlockChildren renders the block children of n. Tight containers (the
// items of a tight list) separate their blocks with a line break; everything
// else separates blocks with a paragraph break.
func (r *typstRenderer) renderBlockChildren(n ast.Node, tight, topLevel bool) {
	first := true
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if !r.emitsBlock(c) {
			continue
		}
		if !first {
			if tight {
				r.w.raw("\n")
			} else {
				r.w.raw("\n\n")
			}
		}
		first = false
		r.renderBlock(c, topLevel)
	}
}

// emitsBlock reports whether a block node produces output.
func (r *typstRenderer) emitsBlock(n ast.Node) bool {
	switch n := n.(type) {
	case *extast.FootnoteList, *ast.LinkReferenceDefinition:
		return false
	case *ast.HTMLBlock:
		return r.renderHTMLBlock(n).text != ""
	}
	return true
}

func (r *typstRenderer) renderBlock(n ast.Node, topLevel bool) {
	switch n := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		r.renderInlineChildren(n)
	case *ast.Heading:
		r.renderHeading(n, topLevel)
	case *ast.ThematicBreak:
		// The literal "---" would be smart-punctuated into an em dash.
		r.w.call("#line(length: 100%)")
	case *ast.FencedCodeBlock:
		lang := ""
		if n.Info != nil {
			lang = string(n.Info.Segment.Value(r.src))
		}
		code := r.source(blockLines(n, r.src))
		if name, _, _ := strings.Cut(strings.TrimSpace(lang), " "); name == "math" && strings.TrimSpace(code) != "" {
			// A ```math block is display math, as in the HTML output.
			r.renderMath(mathFormula{src: code, display: true})
			break
		}
		r.w.raw(convertCodeBlock(code, lang))
		r.w.afterCall = false
	case *ast.CodeBlock:
		r.w.raw(convertCodeBlock(r.source(blockLines(n, r.src)), ""))
	case *ast.Blockquote:
		if kind, end, offset := r.alertMarker(n); kind != "" {
			r.renderAlert(n, kind, end, offset)
			break
		}
		r.w.raw("#quote(block: true)[")
		r.renderBlockChildren(n, false, false)
		r.w.raw("]")
		r.w.afterCall = true
	case *ast.List:
		r.renderList(n)
	case *ast.HTMLBlock:
		out := r.renderHTMLBlock(n)
		r.w.raw(out.text)
		r.w.afterCall = out.afterCall
	case *extast.Table:
		r.renderTable(n)
	case *markdown.Figure:
		r.renderFigure(n)
	default:
		r.renderBlockChildren(n, false, false)
	}
}

func (r *typstRenderer) renderHeading(n *ast.Heading, topLevel bool) {
	r.writeHeading(n, topLevel, r.ch.headingLabels[n])
}

// writeHeading writes a heading carrying label (none when empty). A heading
// of a sub-chapter is set as many levels deeper as the chapter is nested,
// and the number the book shows for it, if any, is written before its text.
func (r *typstRenderer) writeHeading(n *ast.Heading, topLevel bool, label string) {
	level := min(n.Level+r.ch.Depth, 6)
	number := r.ch.numbers[n]
	if topLevel {
		r.w.raw(strings.Repeat("=", level) + " ")
		if number != "" {
			r.w.text(number + " ")
		}
		r.renderInlineChildren(n)
		if label != "" {
			markup := typstLabelMarkup(label)
			if strings.HasPrefix(markup, "<") {
				// A "<label>" literal ends the heading and attaches to it.
				r.w.raw(" " + markup)
				return
			}
			// "#label(…)" on the heading's line would label its text; on
			// the next line it attaches to the heading.
			r.w.raw("\n")
		}
	} else {
		// Heading markup is only recognized at the start of a line, which a
		// heading nested in a list item or quote is not guaranteed to be.
		r.w.raw("#heading(level: " + strconv.Itoa(level) + ")[")
		if number != "" {
			r.w.text(number + " ")
		}
		r.renderInlineChildren(n)
		r.w.raw("]")
		r.w.afterCall = true
	}
	if label != "" {
		r.w.call(typstLabelMarkup(label))
	}
}

func (r *typstRenderer) renderList(n *ast.List) {
	if n.IsOrdered() {
		r.w.raw("#enum(")
		if n.Start != 1 {
			r.w.raw("start: " + strconv.Itoa(n.Start) + ", ")
		}
	} else {
		r.w.raw("#list(")
	}
	r.w.raw("tight: " + strconv.FormatBool(n.IsTight) + ",\n")
	for item := n.FirstChild(); item != nil; item = item.NextSibling() {
		r.w.raw("  [")
		r.renderBlockChildren(item, n.IsTight, false)
		r.w.raw("],\n")
	}
	r.w.raw(")")
	r.w.afterCall = true
}

// alertMarkerPattern matches the GitHub alert marker that opens a
// blockquote ("> [!NOTE]"), the types the HTML output styles.
var alertMarkerPattern = regexp.MustCompile(`^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]`)

// alertStyles are the HTML output's alert titles and colors.
var alertStyles = map[string]struct{ title, fill, accent, text string }{
	"NOTE":      {"Note", "#ddf4ff", "#54aeff", "#0969da"},
	"TIP":       {"Tip", "#dafbe1", "#4ac26b", "#1a7f37"},
	"IMPORTANT": {"Important", "#fbefff", "#c297ff", "#8250df"},
	"WARNING":   {"Warning", "#fff8c5", "#d4a72c", "#9a6700"},
	"CAUTION":   {"Caution", "#ffebe9", "#ff8182", "#cf222e"},
}

// alertMarker reports whether blockquote n is a GitHub alert. It returns the
// alert type, the text node in which the marker ends and the offset in that
// node's text just past the marker; kind is "" for an ordinary quote.
func (r *typstRenderer) alertMarker(n *ast.Blockquote) (kind string, end *ast.Text, offset int) {
	p, ok := n.FirstChild().(*ast.Paragraph)
	if !ok {
		return "", nil, 0
	}
	var text []byte
	for c := p.FirstChild(); c != nil; c = c.NextSibling() {
		t, ok := c.(*ast.Text)
		if !ok {
			return "", nil, 0
		}
		start := len(text)
		text = append(text, t.Segment.Value(r.src)...)
		if m := alertMarkerPattern.FindSubmatch(text); m != nil {
			return string(m[1]), t, len(m[0]) - start
		}
		if len(text) >= len("[!IMPORTANT]") || t.SoftLineBreak() || t.HardLineBreak() {
			return "", nil, 0
		}
	}
	return "", nil, 0
}

// renderAlert writes a GitHub alert as a tinted box with its title, as the
// HTML output shows it, instead of a quote that starts with "[!NOTE]".
func (r *typstRenderer) renderAlert(n *ast.Blockquote, kind string, end *ast.Text, offset int) {
	style := alertStyles[kind]
	r.w.raw(`#block(width: 100%, fill: rgb("` + style.fill + `"), stroke: (left: 4pt + rgb("` + style.accent +
		`")), inset: (x: 12pt, y: 8pt), radius: (right: 6pt))[`)
	r.w.call(`#text(fill: rgb("` + style.text + `"), weight: "bold")[` + style.title + `]`)
	// The rest of the marker's paragraph is the first paragraph of the body.
	rest := strings.TrimLeft(string(end.Segment.Value(r.src))[offset:], " \t")
	for next, ok := end.NextSibling().(*ast.Text); rest == "" && ok && !end.SoftLineBreak() && !end.HardLineBreak(); next, ok = end.NextSibling().(*ast.Text) {
		// "[!TIP] Text" on one line: the text may start in the next node.
		end = next
		rest = strings.TrimLeft(string(end.Segment.Value(r.src)), " \t")
	}
	if rest != "" || end.NextSibling() != nil {
		r.w.raw("\n\n")
		if rest != "" {
			r.prose(unescapeMarkdownText([]byte(rest)))
			switch {
			case end.HardLineBreak():
				r.w.call("#linebreak()")
			case end.SoftLineBreak():
				r.softBreak(end)
			}
		}
		r.renderInlineRange(end.NextSibling(), nil)
	}
	for c := n.FirstChild().NextSibling(); c != nil; c = c.NextSibling() {
		if r.emitsBlock(c) {
			r.w.raw("\n\n")
			r.renderBlock(c, false)
		}
	}
	r.w.raw("]")
	r.w.afterCall = true
}

// renderFigure writes an image marked "{#id}" as a figure with the caption
// the HTML output gives it, carrying the label {{ref:id}} links to.
func (r *typstRenderer) renderFigure(n *markdown.Figure) {
	id := attributeString(n, "id")
	caption, ok := r.book.caption(id)
	if !ok {
		if img := figureImage(n); img != nil {
			caption = r.source(plainText(img, r.src))
		}
	}
	r.w.raw("#figure([")
	r.renderInlineChildren(n)
	r.w.raw("]")
	if caption != "" {
		r.w.raw(", caption: [" + escapeTypstText(caption) + "]")
	}
	r.w.raw(", numbering: none)")
	r.w.afterCall = true
	r.w.call(typstLabelMarkup(targetLabel(id)))
}

// figureImage returns the image a Figure shows.
func figureImage(n *markdown.Figure) *ast.Image {
	c := n.FirstChild()
	if link, ok := c.(*ast.Link); ok {
		c = link.FirstChild()
	}
	img, _ := c.(*ast.Image)
	return img
}

// attributeString returns a node attribute set from Markdown, or "".
func attributeString(n ast.Node, name string) string {
	v, ok := n.AttributeString(name)
	if !ok {
		return ""
	}
	b, _ := v.([]byte)
	return string(b)
}

func (r *typstRenderer) renderTable(n *extast.Table) {
	columns := len(n.Alignments)
	if columns == 0 {
		return
	}
	if id := attributeString(n, "id"); id != "" {
		// A table marked "{#id}" is a cross-reference target: its caption,
		// above it as in the HTML output, carries the label.
		if caption, ok := r.book.caption(id); ok {
			r.w.raw("#align(center)[" + escapeTypstText(caption) + "]")
		} else {
			r.w.raw("#metadata(none)")
		}
		r.w.afterCall = true
		r.w.call(typstLabelMarkup(targetLabel(id)))
		r.w.raw("\n")
	}
	aligns := make([]string, columns)
	for i, a := range n.Alignments {
		switch a {
		case extast.AlignLeft:
			aligns[i] = "left"
		case extast.AlignRight:
			aligns[i] = "right"
		case extast.AlignCenter:
			aligns[i] = "center"
		default:
			aligns[i] = "auto"
		}
	}
	r.w.raw("#table(\n  columns: " + strconv.Itoa(columns) + ",\n")
	r.w.raw("  align: (" + strings.Join(aligns, ", ") + ",),\n")
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		_, header := row.(*extast.TableHeader)
		if header {
			r.w.raw("  table.header(")
		} else {
			r.w.raw("  ")
		}
		cells := 0
		for cell := row.FirstChild(); cell != nil && cells < columns; cell = cell.NextSibling() {
			r.w.raw("[")
			r.renderInlineChildren(cell)
			r.w.raw("], ")
			cells++
		}
		// A short row is padded so the following rows stay in their columns.
		for ; cells < columns; cells++ {
			r.w.raw("[], ")
		}
		if header {
			r.w.raw("),")
		}
		r.w.raw("\n")
	}
	r.w.raw(")")
	r.w.afterCall = true
}

// blockLines returns the raw source lines of a code block.
func blockLines(n ast.Node, src []byte) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(src))
	}
	return b.String()
}

// ---- Inlines ----

func (r *typstRenderer) renderInlineChildren(n ast.Node) {
	r.renderInlineRange(n.FirstChild(), nil)
}

// renderInlineRange renders the inline nodes from first up to, not
// including, stop (nil: to the last sibling). Inline HTML is handled here
// because an element spans several sibling nodes: its opening tag, its
// content and its closing tag.
func (r *typstRenderer) renderInlineRange(first, stop ast.Node) {
	for c := first; c != nil && c != stop; {
		if raw, ok := c.(*ast.RawHTML); ok {
			next := r.renderRawHTML(raw)
			// An element's closing tag lies before stop, so next never
			// skips past it.
			c = next
			continue
		}
		r.renderInline(c)
		c = c.NextSibling()
	}
}

func (r *typstRenderer) renderInline(n ast.Node) {
	switch n := n.(type) {
	case *ast.Text:
		v := n.Segment.Value(r.src)
		if n.IsRaw() {
			r.prose(string(v))
		} else {
			r.prose(unescapeMarkdownText(v))
		}
		switch {
		case n.HardLineBreak():
			r.w.call("#linebreak()")
		case n.SoftLineBreak():
			r.softBreak(n)
		}
	case *ast.String:
		if n.IsCode() || n.IsRaw() {
			r.prose(string(n.Value))
		} else {
			r.prose(unescapeMarkdownText(n.Value))
		}
	case *ast.CodeSpan:
		r.renderCodeSpan(n)
	case *ast.Emphasis:
		if n.Level >= 2 {
			r.w.raw("#strong[")
		} else {
			r.w.raw("#emph[")
		}
		r.renderInlineChildren(n)
		r.w.raw("]")
		r.w.afterCall = true
	case *extast.Strikethrough:
		r.w.raw("#strike[")
		r.renderInlineChildren(n)
		r.w.raw("]")
		r.w.afterCall = true
	case *ast.Link:
		r.renderLink(n)
	case *ast.Image:
		r.renderImage(n)
	case *ast.AutoLink:
		u := r.source(string(n.URL(r.src)))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(u), "mailto:") {
			u = "mailto:" + u
		}
		r.w.raw("#link(" + typstString(u) + ")[")
		r.w.text(r.source(string(n.Label(r.src))))
		r.w.raw("]")
		r.w.afterCall = true
	case *extast.TaskCheckBox:
		if n.IsChecked {
			r.w.text("☑ ")
		} else {
			r.w.text("☐ ")
		}
	case *extast.FootnoteLink:
		r.renderFootnote(n.Index)
	case *extast.FootnoteBacklink:
		// The PDF footnote already links back to its reference.
	default:
		r.renderInlineChildren(n)
	}
}

// softBreak renders a soft line break. Markdown treats it as a space, but a
// space between two CJK characters is a visible gap in the typeset text:
// Chinese and Japanese prose is written without inter-word spaces, and a
// paragraph hard-wrapped in the source must not grow a gap at every wrap.
func (r *typstRenderer) softBreak(n ast.Node) {
	if isWideRune(prevLeafRune(n, r.src)) && isWideRune(nextLeafRune(n, r.src)) {
		return
	}
	r.w.text(" ")
}

func (r *typstRenderer) renderCodeSpan(n *ast.CodeSpan) {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			b.Write(c.Segment.Value(r.src))
		case *ast.String:
			b.Write(c.Value)
		}
	}
	// Typst inline raw text is verbatim up to the next backtick.
	r.writeInlineCode(r.source(b.String()))
}

func (r *typstRenderer) renderLink(n *ast.Link) {
	target := r.linkTarget(r.source(linkDestination(n.Destination)))
	if target == "" {
		r.renderInlineChildren(n)
		return
	}
	r.w.raw("#link(" + target + ")")
	if n.FirstChild() != nil {
		r.w.raw("[")
		r.renderInlineChildren(n)
		r.w.raw("]")
	}
	r.w.afterCall = true
}

// linkTarget returns the Typst expression a link destination points to, or
// "" when the destination means nothing inside the PDF and only the link
// text should be kept.
//
// Every chapter is part of this one document, so "#id", "chapter.md" and
// "chapter.md#id" become links to the labels of that heading or chapter. A
// reference to a label that does not exist would stop Typst from compiling
// the book, so a destination that cannot be resolved keeps only its text and
// is reported. Any other relative path (an image, a PDF next to the book)
// names nothing inside the PDF either, and keeps its text silently.
func (r *typstRenderer) linkTarget(dest string) string {
	if hasURLScheme(dest) {
		return typstString(dest)
	}
	t := r.book.resolveLink(r.ch, dest)
	switch {
	case t.label == "" && t.internal:
		r.warn("link:"+r.ch.File+"\x00"+dest, "Typst: link target not found in the book; keeping the link text",
			slog.String("chapter", describeChapter(r.ch)), slog.String("link", dest))
		return ""
	case t.label == "":
		return ""
	case t.partial:
		r.warn("link:"+r.ch.File+"\x00"+dest, "Typst: linked heading not found; linking to the start of its chapter",
			slog.String("chapter", describeChapter(r.ch)), slog.String("link", dest))
	}
	return typstLabel(t.label)
}

func (r *typstRenderer) renderImage(n *ast.Image) {
	alt := r.source(plainText(n, r.src))
	path, ok := r.resolveImage(r.source(linkDestination(n.Destination)))
	if !ok || path == "" {
		r.w.text(alt)
		return
	}
	call := "#image(" + typstString(path)
	if alt != "" {
		call += ", alt: " + typstString(alt)
	}
	r.w.call(call + ")")
}

func (r *typstRenderer) renderFootnote(index int) {
	// Footnote numbers restart in every chapter, so the label is namespaced
	// by chapter like heading labels are.
	label := typstLabel(footnoteLabel(r.ch.index, index))
	if r.ch.footnoteUsed[index] {
		// A second reference to the same note shares its number.
		r.w.call("#footnote(" + label + ")")
		return
	}
	def, ok := r.ch.footnotes[index]
	if !ok {
		return
	}
	r.ch.footnoteUsed[index] = true
	r.w.raw("#footnote[")
	r.renderBlockChildren(def, false, false)
	r.w.raw("]")
	r.w.call(typstLabelMarkup(footnoteLabel(r.ch.index, index)))
}

// source restores the formulas in s to their LaTeX source: in code, link
// destinations and alt text a formula is not typeset.
func (r *typstRenderer) source(s string) string {
	return restoreMathSource(s, r.ch.formulas)
}

// prose writes literal text, typesetting the formulas in it.
func (r *typstRenderer) prose(s string) {
	if len(r.ch.formulas) == 0 {
		r.w.text(s)
		return
	}
	for {
		k := strings.Index(s, mathPlaceholderPrefix)
		if k < 0 {
			r.w.text(s)
			return
		}
		idx, ok := mathPlaceholderAt(s[k:], len(r.ch.formulas))
		if !ok {
			r.w.text(s[:k+len(mathPlaceholderPrefix)])
			s = s[k+len(mathPlaceholderPrefix):]
			continue
		}
		r.w.text(s[:k])
		r.renderMath(r.ch.formulas[idx])
		s = s[k+mathPlaceholderLen:]
	}
}

// renderMath typesets one formula as Typst math. A formula outside the
// supported LaTeX subset is shown as its source, in a raw block, with a
// warning naming what is not supported — never as Typst that might not
// compile.
func (r *typstRenderer) renderMath(f mathFormula) {
	body, err := convertLaTeXMath(f.src, f.display)
	if err != nil {
		var u *errMathUnsupported
		key, reason := "math-syntax", err.Error()
		if errors.As(err, &u) {
			key = "math:" + u.construct
		}
		r.warn(key, "Typst: formula not converted to Typst math; showing its LaTeX source",
			slog.String("chapter", describeChapter(r.ch)), slog.String("reason", reason),
			slog.String("formula", truncateFormula(f.src)))
		if f.display {
			r.w.call("#raw(block: true, lang: \"latex\", " + typstString(strings.TrimSpace(f.src)) + ")")
		} else {
			r.w.call("#raw(lang: \"latex\", " + typstString(f.src) + ")")
		}
		return
	}
	if strings.TrimSpace(body) == "" {
		return
	}
	if f.display {
		// Spaces inside the dollars make a block equation.
		r.w.raw("$ " + body + " $")
	} else {
		r.w.raw("$" + body + "$")
	}
}

// truncateFormula shortens a formula for a log message.
func truncateFormula(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 80 {
		return string([]rune(s)[:80]) + "…"
	}
	return s
}

// linkDestination returns a link or image destination as the author meant
// it: goldmark keeps the source spelling, backslash escapes and entity
// references included ("a\_b.png" names "a_b.png").
func linkDestination(dest []byte) string {
	return strings.TrimSpace(unescapeMarkdownText(dest))
}

// defaultImagePath is the image resolver used when none is configured.
func defaultImagePath(dest string) (string, bool) {
	if dest == "" || hasURLScheme(dest) {
		// Typst only reads local files; a remote or data: URL would abort
		// the whole compilation.
		return "", false
	}
	return localImagePath(dest), true
}

// localImagePath turns a Markdown image destination naming a local file into
// a Typst path: Markdown destinations are URLs, so percent-escapes are decoded
// ("my%20chart.png" names "my chart.png"), and Typst rejects '\' in paths, so
// Windows-style separators become '/'.
func localImagePath(dest string) string {
	if decoded, err := url.PathUnescape(dest); err == nil {
		dest = decoded
	}
	return strings.ReplaceAll(dest, `\`, "/")
}

// urlSchemePattern matches a URL scheme prefix ("https:", "mailto:", "data:").
// A single letter followed by ':' is a Windows drive, not a scheme.
var urlSchemePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.\-]+:`)

func hasURLScheme(s string) bool {
	return urlSchemePattern.MatchString(s)
}

// plainText returns the text content of n's inline children (an image's alt
// text), with Markdown escapes resolved.
func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *ast.Text:
			if c.IsRaw() {
				b.Write(c.Segment.Value(src))
			} else {
				b.WriteString(unescapeMarkdownText(c.Segment.Value(src)))
			}
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// entityPattern matches an HTML entity or numeric character reference.
var entityPattern = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)

// unescapeMarkdownText resolves CommonMark backslash escapes and entity
// references in a run of Markdown text, yielding the literal characters the
// author meant. They are resolved in one pass because an escape protects an
// entity: "\&amp;" is the literal text "&amp;".
func unescapeMarkdownText(v []byte) string {
	var b strings.Builder
	b.Grow(len(v))
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c == '\\' && i+1 < len(v) && isASCIIPunct(v[i+1]) {
			b.WriteByte(v[i+1])
			i++
			continue
		}
		if c == '&' {
			if m := entityPattern.Find(v[i:]); m != nil {
				b.WriteString(html.UnescapeString(string(m)))
				i += len(m) - 1
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// isASCIIPunct reports whether c is one of CommonMark's ASCII punctuation
// characters, i.e. the set a backslash may legally escape.
func isASCIIPunct(c byte) bool {
	return (c >= '!' && c <= '/') || (c >= ':' && c <= '@') ||
		(c >= '[' && c <= '`') || (c >= '{' && c <= '~')
}

// prevLeafRune returns the last character of text before n's end (n's own
// text included), or 0 at the start of the enclosing block.
func prevLeafRune(n ast.Node, src []byte) rune {
	if r := lastRune(n, src); r != 0 {
		return r
	}
	for cur := n; cur != nil && cur.Type() == ast.TypeInline; cur = cur.Parent() {
		for p := cur.PreviousSibling(); p != nil; p = p.PreviousSibling() {
			if r := lastRune(p, src); r != 0 {
				return r
			}
		}
	}
	return 0
}

// nextLeafRune returns the first character of text after n, or 0 at the end
// of the enclosing block.
func nextLeafRune(n ast.Node, src []byte) rune {
	for cur := n; cur != nil && cur.Type() == ast.TypeInline; cur = cur.Parent() {
		for s := cur.NextSibling(); s != nil; s = s.NextSibling() {
			if r := firstRune(s, src); r != 0 {
				return r
			}
		}
	}
	return 0
}

func leafText(n ast.Node, src []byte) []byte {
	switch n := n.(type) {
	case *ast.Text:
		return n.Segment.Value(src)
	case *ast.String:
		return n.Value
	}
	return nil
}

func firstRune(n ast.Node, src []byte) rune {
	if t := leafText(n, src); len(t) > 0 {
		r, _ := utf8.DecodeRune(t)
		return r
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if r := firstRune(c, src); r != 0 {
			return r
		}
	}
	return 0
}

func lastRune(n ast.Node, src []byte) rune {
	if t := leafText(n, src); len(t) > 0 {
		r, _ := utf8.DecodeLastRune(t)
		return r
	}
	for c := n.LastChild(); c != nil; c = c.PreviousSibling() {
		if r := lastRune(c, src); r != 0 {
			return r
		}
	}
	return 0
}

// isWideRune reports whether r belongs to a script written without spaces
// between words (Chinese, Japanese) or is CJK/full-width punctuation. Hangul
// is excluded: Korean separates words with spaces.
func isWideRune(r rune) bool {
	if r == 0 {
		return false
	}
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Bopomofo) ||
		(r >= 0x3000 && r <= 0x303F) || // CJK symbols and punctuation
		(r >= 0xFF00 && r <= 0xFFEF) // half-width and full-width forms
}

// ---- Output ----

// typstWriter accumulates Typst markup. It tracks the two pieces of context
// that decide whether literal text needs extra escaping where it lands.
type typstWriter struct {
	b strings.Builder
	// afterCall is set right after an embedded code expression (#emph[…],
	// #image(…), …). Typst would read a directly following "(", "[", "." or
	// ";" as part of that expression — "#emph[x](y)" calls the content as a
	// function — so a ";" terminator is written first.
	afterCall bool
}

func (w *typstWriter) String() string { return w.b.String() }

// raw writes Typst syntax verbatim.
func (w *typstWriter) raw(s string) {
	if s == "" {
		return
	}
	w.terminate(s[0])
	w.b.WriteString(s)
	w.afterCall = false
}

// call writes an embedded code expression.
func (w *typstWriter) call(s string) {
	w.raw(s)
	w.afterCall = true
}

// text writes literal text, escaped so Typst reproduces it exactly.
func (w *typstWriter) text(s string) {
	if s == "" {
		return
	}
	escaped := escapeTypstText(s)
	if w.atLineStart() {
		escaped = escapeEnumMarker(escaped)
	}
	w.terminate(escaped[0])
	w.b.WriteString(escaped)
	w.afterCall = false
}

func (w *typstWriter) terminate(next byte) {
	if w.afterCall && strings.IndexByte("([.;", next) >= 0 {
		w.b.WriteByte(';')
	}
	w.afterCall = false
}

// atLineStart reports whether the next text begins a line of markup — the
// start of the document, of a line, or of a content block — where Typst would
// read "1. " as a numbered-list marker.
func (w *typstWriter) atLineStart() bool {
	s := strings.TrimRight(w.b.String(), " \t")
	if s == "" {
		return true
	}
	switch s[len(s)-1] {
	case '\n':
		return true
	case '[':
		return len(s) < 2 || s[len(s)-2] != '\\'
	}
	return false
}

// escapeEnumMarker escapes the '.' of a leading "123." so it is not read as
// an enumeration marker.
func escapeEnumMarker(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i < len(s) && s[i] == '.' {
		return s[:i] + `\` + s[i:]
	}
	return s
}

// typstTextSpecials marks the ASCII characters that have a meaning in Typst
// markup and must be backslash-escaped to appear literally:
//
//	\  escape          #  code           $  math
//	*  strong          _  emphasis       `  raw text
//	<  >  label        @  reference      [  ]  content block
//	~  non-breaking space                /  comment ("//", "/*") and term list
//	-  "--"/"---" dashes, "-?" soft hyphen, "-1" minus sign, list marker
//	=  heading marker  +  enumeration marker
//
// Quotes and "..." are deliberately left alone: Typst typesets them as curly
// quotes and an ellipsis, which changes their look but not their meaning.
var typstTextSpecials = [256]bool{
	'\\': true, '#': true, '$': true, '*': true, '_': true, '`': true,
	'<': true, '>': true, '@': true, '[': true, ']': true, '~': true,
	'/': true, '-': true, '=': true, '+': true,
}

// escapeTypstText escapes literal text for Typst markup so that every
// character is reproduced exactly and none is interpreted as syntax. Line
// breaks become spaces: a newline inside text would let the next line start
// a heading or list.
//
// Hyphens that open a word ("--force", "-v") are joined to it: Typst may
// otherwise break the line after them, leaving "--" at the end of one line
// and "force" on the next, which reads (and copies) as a hyphenated word.
func escapeTypstText(s string) string {
	var b strings.Builder
	b.Grow(len(s) + len(s)/8)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\n' || c == '\r':
			b.WriteByte(' ')
			continue
		case typstTextSpecials[c]:
			b.WriteByte('\\')
		}
		b.WriteByte(c)
		if c == '-' && opensWord(s, i) {
			b.WriteString(`\u{2060}`) // word joiner
		}
	}
	return b.String()
}

// opensWord reports whether s[i] is the last of a run of hyphens that starts
// a word and is followed by more of it (a letter, not a digit: Typst never
// breaks between "-" and "1").
func opensWord(s string, i int) bool {
	if i+1 >= len(s) {
		return false
	}
	if next := s[i+1]; next == '-' || next == ' ' || next == '\t' || next == '\n' || next == '\r' || (next >= '0' && next <= '9') {
		return false
	}
	start := i
	for start > 0 && s[start-1] == '-' {
		start--
	}
	return start == 0 || strings.IndexByte(" \t\n\r", s[start-1]) >= 0
}

// typstStringReplacer escapes a value for a Typst double-quoted string literal.
var typstStringReplacer = strings.NewReplacer(
	`\`, `\\`,
	`"`, `\"`,
	"\n", `\n`,
	"\r", `\r`,
	"\t", `\t`,
)

// typstString quotes s as a Typst string literal.
func typstString(s string) string {
	return `"` + typstStringReplacer.Replace(s) + `"`
}

// ---- Code blocks ----

// typstLangPattern matches a language tag Typst accepts after a raw-block
// fence. Anything else ("c++", `python title="x"`) is split by Typst into a
// shorter tag plus stray text inside the code, so it is passed as a string.
var typstLangPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// convertCodeBlock converts a code block to Typst syntax.
//
// The fence length is chosen dynamically: a book that documents a fenced code
// block (e.g. a ```markdown example whose body contains a ```mermaid fence)
// carries a run of backticks inside the body. A fixed ``` fence would be closed
// early by that inner run, spilling the remainder into Typst markup and failing
// compilation with "unclosed delimiter". Typst allows a longer fence, so
// open/close with a run at least one backtick longer than the longest run
// appearing in the content (never fewer than three).
//
// Only the first word of the info string is the language; the rest (a title,
// attributes) is metadata that must not leak into the code.
func convertCodeBlock(content, info string) string {
	content = strings.TrimRight(content, "\n")
	lang, _, _ := strings.Cut(strings.TrimSpace(info), " ")
	lang = strings.Trim(strings.TrimSpace(strings.SplitN(lang, "\t", 2)[0]), "{}.")
	if lang != "" && !typstLangPattern.MatchString(lang) {
		return "#raw(block: true, lang: " + typstString(lang) + ", " + typstString(content) + ")"
	}
	fenceLen := longestBacktickRun(content) + 1
	if fenceLen < 3 {
		fenceLen = 3
	}
	fence := strings.Repeat("`", fenceLen)
	return fence + lang + "\n" + content + "\n" + fence
}

// longestBacktickRun returns the length of the longest run of consecutive
// backtick characters in s (0 if there are none).
func longestBacktickRun(s string) int {
	longest, run := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	return longest
}
