// Package typst provides a Markdown-to-Typst converter and Typst PDF generator.
package typst

import (
	"html"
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
//   - headings → `= Heading` (function form inside containers)
//   - emphasis/strong/strikethrough → #emph[…], #strong[…], #strike[…]
//   - code spans → `code` (or #raw("…") when the code contains a backtick)
//   - fenced/indented code → ```lang … ``` raw blocks
//   - links → #link("url")[text]; images → #image("path", alt: "…")
//   - lists/blockquotes/tables → #list, #enum, #quote, #table
//   - footnotes → #footnote[…]
type MarkdownToTypstConverter struct {
	// ResolveImage maps an image destination, as written in the Markdown, to
	// the path Typst should load. Returning ok=false renders the image's alt
	// text instead. When nil, local paths are used as written (percent-decoded,
	// with '\' separators normalized) and remote or data: URLs — which Typst
	// cannot load — fall back to the alt text.
	ResolveImage func(dest string) (path string, ok bool)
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
		goldmark.WithParserOptions(parser.WithAttribute()),
	)
}

// parseMarkdown parses src into a goldmark document.
func parseMarkdown(src []byte) ast.Node {
	return newMarkdownParser().Parser().Parse(text.NewReader(src))
}

// Convert takes Markdown text and converts it to Typst markup.
func (c *MarkdownToTypstConverter) Convert(markdown string) string {
	src := []byte(strings.ReplaceAll(markdown, "\r\n", "\n"))
	doc := parseMarkdown(src)

	r := &typstRenderer{
		src:          src,
		resolveImage: c.ResolveImage,
		footnotes:    map[int]*extast.Footnote{},
		footnoteUsed: map[int]bool{},
		labels:       map[string]bool{},
	}
	if r.resolveImage == nil {
		r.resolveImage = defaultImagePath
	}
	r.collect(doc)
	r.renderBlockChildren(doc, false, true)
	return strings.TrimSpace(r.w.String())
}

// typstRenderer walks a goldmark syntax tree and writes Typst markup.
type typstRenderer struct {
	src          []byte
	w            typstWriter
	resolveImage func(string) (string, bool)

	// footnotes maps a footnote's index to its definition; footnoteUsed
	// records which ones have already been placed, so later references point
	// at the first one instead of duplicating it.
	footnotes    map[int]*extast.Footnote
	footnoteUsed map[int]bool
	// labels holds the heading ids that are emitted as Typst labels, so that
	// a link to "#id" can become a working internal link. A link to an id
	// that has no label is rendered as plain text: Typst refuses to compile a
	// reference to a label that does not exist.
	labels map[string]bool
}

// collect records footnote definitions and heading labels before rendering,
// since references may precede the definitions they point at.
func (r *typstRenderer) collect(doc ast.Node) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *extast.Footnote:
			r.footnotes[n.Index] = n
		case *ast.Heading:
			if id, ok := headingLabel(n); ok {
				if r.labels[id] {
					// A duplicate label makes every reference to it a compile
					// error, so only the first heading keeps it.
					n.RemoveAttributes()
				} else {
					r.labels[id] = true
				}
			}
		}
		return ast.WalkContinue, nil
	})
}

// headingLabel returns the author-assigned id of a heading ("{#id}") when it
// is usable as a Typst label.
func headingLabel(n *ast.Heading) (string, bool) {
	v, ok := n.AttributeString("id")
	if !ok {
		return "", false
	}
	b, ok := v.([]byte)
	if !ok {
		return "", false
	}
	id := string(b)
	return id, isTypstLabel(id)
}

// isTypstLabel reports whether s can be written as a Typst label "<s>": label
// names consist of identifier characters plus '-', '.', and ':'.
func isTypstLabel(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '.' && r != ':' {
			return false
		}
	}
	return true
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
		return htmlBlockText(n, r.src) != ""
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
		r.w.raw(convertCodeBlock(blockLines(n, r.src), lang))
		r.w.afterCall = false
	case *ast.CodeBlock:
		r.w.raw(convertCodeBlock(blockLines(n, r.src), ""))
	case *ast.Blockquote:
		r.w.raw("#quote(block: true)[")
		r.renderBlockChildren(n, false, false)
		r.w.raw("]")
		r.w.afterCall = true
	case *ast.List:
		r.renderList(n)
	case *ast.HTMLBlock:
		// Raw HTML has no Typst equivalent; keep its text, drop the tags.
		r.w.text(htmlBlockText(n, r.src))
	case *extast.Table:
		r.renderTable(n)
	default:
		r.renderBlockChildren(n, false, false)
	}
}

func (r *typstRenderer) renderHeading(n *ast.Heading, topLevel bool) {
	if topLevel {
		r.w.raw(strings.Repeat("=", n.Level) + " ")
		r.renderInlineChildren(n)
	} else {
		// Heading markup is only recognized at the start of a line, which a
		// heading nested in a list item or quote is not guaranteed to be.
		r.w.raw("#heading(level: " + strconv.Itoa(n.Level) + ")[")
		r.renderInlineChildren(n)
		r.w.raw("]")
		r.w.afterCall = true
	}
	if id, ok := headingLabel(n); ok {
		r.w.raw(" <" + id + ">")
		r.w.afterCall = false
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

func (r *typstRenderer) renderTable(n *extast.Table) {
	columns := len(n.Alignments)
	if columns == 0 {
		return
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

// htmlBlockText returns the visible text of a raw HTML block: comments are
// dropped entirely, other tags are stripped and entities decoded.
func htmlBlockText(n *ast.HTMLBlock, src []byte) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(src))
	}
	if n.HasClosure() {
		b.Write(n.ClosureLine.Value(src))
	}
	s := htmlCommentPattern.ReplaceAllString(b.String(), "")
	s = htmlTagPattern.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}

var (
	htmlCommentPattern = regexp.MustCompile(`(?s)<!--.*?(-->|$)`)
	htmlTagPattern     = regexp.MustCompile(`<(?:[^>"']|"[^"]*"|'[^']*')*>`)
	htmlBreakPattern   = regexp.MustCompile(`(?i)^<br\s*/?>$`)
)

// ---- Inlines ----

func (r *typstRenderer) renderInlineChildren(n ast.Node) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		r.renderInline(c)
	}
}

func (r *typstRenderer) renderInline(n ast.Node) {
	switch n := n.(type) {
	case *ast.Text:
		v := n.Segment.Value(r.src)
		if n.IsRaw() {
			r.w.text(string(v))
		} else {
			r.w.text(unescapeMarkdownText(v))
		}
		switch {
		case n.HardLineBreak():
			r.w.call("#linebreak()")
		case n.SoftLineBreak():
			r.softBreak(n)
		}
	case *ast.String:
		if n.IsCode() || n.IsRaw() {
			r.w.text(string(n.Value))
		} else {
			r.w.text(unescapeMarkdownText(n.Value))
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
		u := string(n.URL(r.src))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(u), "mailto:") {
			u = "mailto:" + u
		}
		r.w.raw("#link(" + typstString(u) + ")[")
		r.w.text(string(n.Label(r.src)))
		r.w.raw("]")
		r.w.afterCall = true
	case *ast.RawHTML:
		// Inline HTML has no Typst equivalent. A line break tag keeps its
		// meaning; every other tag is dropped while the text around it stays.
		var b strings.Builder
		for i := 0; i < n.Segments.Len(); i++ {
			seg := n.Segments.At(i)
			b.Write(seg.Value(r.src))
		}
		if htmlBreakPattern.MatchString(strings.TrimSpace(b.String())) {
			r.w.call("#linebreak()")
		}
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
	code := strings.ReplaceAll(b.String(), "\n", " ")
	if code != "" && !strings.Contains(code, "`") {
		// Typst inline raw text is verbatim up to the next backtick.
		r.w.raw("`" + code + "`")
		r.w.afterCall = false
		return
	}
	r.w.call("#raw(" + typstString(code) + ")")
}

func (r *typstRenderer) renderLink(n *ast.Link) {
	dest := linkDestination(n.Destination)
	target := ""
	switch {
	case hasURLScheme(dest):
		target = typstString(dest)
	default:
		// "#id" or "chapter.md#id": every chapter is part of this one
		// document, so a fragment naming a labeled heading becomes an
		// internal link. Anything else (a relative file path) means nothing
		// inside a PDF, so only the link text is kept.
		if _, frag, ok := strings.Cut(dest, "#"); ok {
			if decoded, err := url.PathUnescape(frag); err == nil {
				frag = decoded
			}
			if r.labels[frag] {
				target = "<" + frag + ">"
			}
		}
	}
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

func (r *typstRenderer) renderImage(n *ast.Image) {
	alt := plainText(n, r.src)
	path, ok := r.resolveImage(linkDestination(n.Destination))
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
	label := "<mdpress-fn-" + strconv.Itoa(index) + ">"
	if r.footnoteUsed[index] {
		// A second reference to the same note shares its number.
		r.w.call("#footnote(" + label + ")")
		return
	}
	def, ok := r.footnotes[index]
	if !ok {
		return
	}
	r.footnoteUsed[index] = true
	r.w.raw("#footnote[")
	r.renderBlockChildren(def, false, false)
	r.w.raw("]" + label)
	r.w.afterCall = false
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
	}
	return b.String()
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
