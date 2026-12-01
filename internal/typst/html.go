package typst

import (
	"html"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
)

// html.go renders the raw HTML that Markdown allows. Typst has no HTML, so
// only the elements with a clear typographic meaning are translated — images,
// line breaks, emphasis, sub- and superscripts, keys, code and links — and
// every other element keeps its text while its tags are dropped. Content
// never reaches Typst unescaped, so no HTML can produce invalid Typst.

// ---- Scanning ----

// htmlAttr is one attribute of a tag.
type htmlAttr struct {
	name  string // lower-case
	value string // entity references decoded
	// start and end delimit the value in the scanned text, quotes
	// included; both are -1 for an attribute without a value.
	start, end int
}

// htmlTag is one tag, comment or declaration.
type htmlTag struct {
	name        string // lower-case element name; "" for <!--…-->, <!…>, <?…>
	closing     bool
	selfClosing bool
	attrs       []htmlAttr
	start, end  int // the tag's extent in the scanned text
}

func (t *htmlTag) attr(name string) string {
	for _, a := range t.attrs {
		if a.name == name {
			return a.value
		}
	}
	return ""
}

func (t *htmlTag) attrSpan(name string) (htmlAttr, bool) {
	for _, a := range t.attrs {
		if a.name == name {
			return a, true
		}
	}
	return htmlAttr{}, false
}

// scanHTMLTag scans the tag starting at s[i] == '<'. It reports false when
// the '<' does not start a well-formed tag, which HTML then reads as text.
func scanHTMLTag(s string, i int) (htmlTag, bool) {
	rest := s[i:]
	switch {
	case strings.HasPrefix(rest, "<!--"):
		end := strings.Index(rest[4:], "-->")
		if end < 0 {
			return htmlTag{start: i, end: len(s)}, true
		}
		return htmlTag{start: i, end: i + 4 + end + 3}, true
	case strings.HasPrefix(rest, "<!") || strings.HasPrefix(rest, "<?"):
		end := strings.IndexByte(rest, '>')
		if end < 0 {
			return htmlTag{}, false
		}
		return htmlTag{start: i, end: i + end + 1}, true
	}
	t := htmlTag{start: i}
	j := i + 1
	if j < len(s) && s[j] == '/' {
		t.closing = true
		j++
	}
	nameStart := j
	for j < len(s) && (isASCIILetter(s[j]) || (j > nameStart && (s[j] >= '0' && s[j] <= '9' || s[j] == '-'))) {
		j++
	}
	if j == nameStart {
		return htmlTag{}, false
	}
	t.name = strings.ToLower(s[nameStart:j])
	for {
		for j < len(s) && isHTMLSpace(s[j]) {
			j++
		}
		if j >= len(s) {
			return htmlTag{}, false
		}
		switch {
		case s[j] == '>':
			t.end = j + 1
			return t, true
		case strings.HasPrefix(s[j:], "/>"):
			t.selfClosing = true
			t.end = j + 2
			return t, true
		case s[j] == '/':
			j++
			continue
		}
		nameStart := j
		for j < len(s) && !isHTMLSpace(s[j]) && s[j] != '=' && s[j] != '>' && s[j] != '/' {
			j++
		}
		a := htmlAttr{name: strings.ToLower(s[nameStart:j]), start: -1, end: -1}
		k := j
		for k < len(s) && isHTMLSpace(s[k]) {
			k++
		}
		if k < len(s) && s[k] == '=' {
			k++
			for k < len(s) && isHTMLSpace(s[k]) {
				k++
			}
			if k >= len(s) {
				return htmlTag{}, false
			}
			a.start = k
			if q := s[k]; q == '"' || q == '\'' {
				close := strings.IndexByte(s[k+1:], q)
				if close < 0 {
					return htmlTag{}, false
				}
				a.end = k + 1 + close + 1
				a.value = html.UnescapeString(s[k+1 : a.end-1])
			} else {
				for k < len(s) && !isHTMLSpace(s[k]) && s[k] != '>' {
					k++
				}
				a.end = k
				a.value = html.UnescapeString(s[a.start:a.end])
			}
			j = a.end
		}
		t.attrs = append(t.attrs, a)
	}
}

func isHTMLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

// htmlRawTextElements are the elements whose content is not text to show.
var htmlRawTextElements = map[string]bool{
	"script": true, "style": true, "template": true, "title": true, "head": true,
}

// htmlToken is a run of text or a tag.
type htmlToken struct {
	text string
	tag  *htmlTag
}

// tokenizeHTML splits HTML into text and tags. Comments and the content of
// script, style and similar elements are dropped.
func tokenizeHTML(s string) []htmlToken {
	var toks []htmlToken
	text := func(t string) {
		if t != "" {
			toks = append(toks, htmlToken{text: t})
		}
	}
	last := 0
	for i := 0; i < len(s); {
		lt := strings.IndexByte(s[i:], '<')
		if lt < 0 {
			break
		}
		lt += i
		t, ok := scanHTMLTag(s, lt)
		if !ok {
			i = lt + 1
			continue
		}
		text(s[last:lt])
		i, last = t.end, t.end
		if t.name == "" {
			continue // a comment or declaration
		}
		if htmlRawTextElements[t.name] && !t.closing && !t.selfClosing {
			end := indexClosingTag(s, i, t.name)
			i, last = end, end
			continue
		}
		tag := t
		toks = append(toks, htmlToken{tag: &tag})
	}
	text(s[last:])
	return toks
}

// indexClosingTag returns the index just past the "</name…>" that ends the
// element whose content starts at from, or len(s).
func indexClosingTag(s string, from int, name string) int {
	for i := from; i < len(s); {
		k := strings.Index(s[i:], "</")
		if k < 0 {
			break
		}
		k += i
		if e := k + 2 + len(name); e <= len(s) && strings.EqualFold(s[k+2:e], name) {
			if gt := strings.IndexByte(s[e:], '>'); gt >= 0 {
				return e + gt + 1
			}
			break
		}
		i = k + 2
	}
	return len(s)
}

// ---- What each element becomes ----

// htmlInlineWrappers map the formatting elements to the Typst function that
// wraps their content.
var htmlInlineWrappers = map[string]string{
	"b": "#strong[", "strong": "#strong[",
	"i": "#emph[", "em": "#emph[", "cite": "#emph[", "dfn": "#emph[", "var": "#emph[",
	"sub": "#sub[", "sup": "#super[",
	"s": "#strike[", "del": "#strike[", "strike": "#strike[",
	"u": "#underline[", "ins": "#underline[",
	"mark":  "#highlight[",
	"small": "#text(size: 0.85em)[",
	"kbd":   "#box(stroke: 0.5pt + luma(150), inset: (x: 0.25em), outset: (y: 0.2em), radius: 0.2em)[",
}

// htmlCodeElements are written as inline raw text.
var htmlCodeElements = map[string]bool{"code": true, "tt": true, "samp": true}

// htmlBlockElements start and end a paragraph.
var htmlBlockElements = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true, "center": true,
	"dd": true, "details": true, "dialog": true, "div": true, "dl": true, "dt": true,
	"fieldset": true, "figcaption": true, "figure": true, "footer": true, "form": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "header": true,
	"hgroup": true, "li": true, "main": true, "nav": true, "ol": true, "p": true,
	"section": true, "summary": true, "table": true, "tbody": true, "thead": true,
	"tfoot": true, "tr": true, "ul": true, "caption": true,
}

// htmlVoidElements have no content and no closing tag.
var htmlVoidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true,
	"img": true, "input": true, "link": true, "meta": true, "source": true, "track": true,
	"wbr": true,
}

// htmlImage writes an <img> as a Typst image, or its alt text when the image
// cannot be loaded.
func (r *typstRenderer) htmlImage(t *htmlTag) {
	alt := strings.Join(strings.Fields(r.source(t.attr("alt"))), " ")
	path, ok := r.resolveImage(r.source(strings.TrimSpace(t.attr("src"))))
	if !ok || path == "" {
		r.w.text(alt)
		return
	}
	call := "#image(" + typstString(path)
	if w := htmlImageWidth(t.attr("width")); w != "" {
		call += ", width: " + w
	}
	if alt != "" {
		call += ", alt: " + typstString(alt)
	}
	r.w.call(call + ")")
}

// htmlImageWidth converts an <img width> ("50%", "200", "200px") to a Typst
// width, or "" to keep the image's natural size. A pixel width is a CSS
// pixel (0.75pt); one wider than a page's text block is fitted to it.
func htmlImageWidth(v string) string {
	v = strings.TrimSpace(strings.ToLower(v))
	if p, ok := strings.CutSuffix(v, "%"); ok {
		if n, err := strconv.ParseFloat(p, 64); err == nil && n > 0 && n <= 100 {
			return strconv.FormatFloat(n, 'f', -1, 64) + "%"
		}
		return ""
	}
	v = strings.TrimSuffix(v, "px")
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n <= 0 {
		return ""
	}
	if pt := n * 0.75; pt < 450 {
		return strconv.FormatFloat(pt, 'f', -1, 64) + "pt"
	}
	return "100%"
}

// htmlLinkOpen returns the Typst that opens a link for <a href>, or "" when
// the destination means nothing in the PDF.
func (r *typstRenderer) htmlLinkOpen(t *htmlTag) string {
	href := strings.TrimSpace(t.attr("href"))
	if href == "" {
		return ""
	}
	target := r.linkTarget(r.source(href))
	if target == "" {
		return ""
	}
	return "#link(" + target + ")["
}

// ---- Inline HTML ----

// inlineHTMLTag parses the tag an inline raw HTML node holds (goldmark gives
// each tag its own node).
func (r *typstRenderer) inlineHTMLTag(n *ast.RawHTML) (*htmlTag, bool) {
	var b strings.Builder
	for i := 0; i < n.Segments.Len(); i++ {
		seg := n.Segments.At(i)
		b.Write(seg.Value(r.src))
	}
	s := b.String()
	if !strings.HasPrefix(s, "<") {
		return nil, false
	}
	t, ok := scanHTMLTag(s, 0)
	if !ok || t.name == "" {
		return nil, false
	}
	return &t, true
}

// renderRawHTML renders the inline HTML tag n, together with the nodes up to
// its closing tag when it is an element with content, and returns the node
// to continue with.
func (r *typstRenderer) renderRawHTML(n *ast.RawHTML) ast.Node {
	next := n.NextSibling()
	t, ok := r.inlineHTMLTag(n)
	if !ok || t.closing {
		return next // a comment, or a closing tag without its opening tag
	}
	switch t.name {
	case "br":
		r.w.call("#linebreak()")
		return next
	case "img":
		r.htmlImage(t)
		return next
	}
	if t.selfClosing || htmlVoidElements[t.name] {
		return next
	}
	end := r.closingRawHTML(n, t.name)
	if end == nil {
		return next // never closed: drop the tag, keep what follows
	}
	switch {
	case htmlCodeElements[t.name]:
		var b strings.Builder
		for c := next; c != end; c = c.NextSibling() {
			b.WriteString(plainText(c, r.src))
		}
		r.writeInlineCode(r.source(b.String()))
	case htmlInlineWrappers[t.name] != "":
		r.w.raw(htmlInlineWrappers[t.name])
		r.renderInlineRange(next, end)
		r.w.raw("]")
		r.w.afterCall = true
	case t.name == "a":
		if open := r.htmlLinkOpen(t); open != "" {
			r.w.raw(open)
			r.renderInlineRange(next, end)
			r.w.raw("]")
			r.w.afterCall = true
		} else {
			r.renderInlineRange(next, end)
		}
	default:
		// Any other element keeps its content.
		r.renderInlineRange(next, end)
	}
	return end.NextSibling()
}

// closingRawHTML returns the sibling holding the tag that closes the element
// opened by n, or nil.
func (r *typstRenderer) closingRawHTML(n *ast.RawHTML, name string) ast.Node {
	depth := 0
	for c := n.NextSibling(); c != nil; c = c.NextSibling() {
		raw, ok := c.(*ast.RawHTML)
		if !ok {
			continue
		}
		t, ok := r.inlineHTMLTag(raw)
		if !ok || t.name != name {
			continue
		}
		switch {
		case t.closing && depth == 0:
			return c
		case t.closing:
			depth--
		case !t.selfClosing:
			depth++
		}
	}
	return nil
}

// writeInlineCode writes code as inline raw text.
func (r *typstRenderer) writeInlineCode(code string) {
	code = strings.ReplaceAll(code, "\n", " ")
	if code != "" && !strings.Contains(code, "`") {
		r.w.raw("`" + code + "`")
		r.w.afterCall = false
		return
	}
	r.w.call("#raw(" + typstString(code) + ")")
}

// ---- HTML blocks ----

// htmlBlockSource returns the source of an HTML block.
func htmlBlockSource(n *ast.HTMLBlock, src []byte) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(src))
	}
	if n.HasClosure() {
		b.Write(n.ClosureLine.Value(src))
	}
	return b.String()
}

// renderHTMLBlock renders an HTML block, caching the result: whether the
// block produces any output decides the separators around it, so it is
// rendered before its turn.
func (r *typstRenderer) renderHTMLBlock(n *ast.HTMLBlock) htmlBlockOutput {
	if out, ok := r.htmlBlocks[n]; ok {
		return out
	}
	saved := r.w
	r.w = typstWriter{}
	hr := &htmlBlockRenderer{r: r}
	hr.render(tokenizeHTML(htmlBlockSource(n, r.src)))
	out := htmlBlockOutput{text: strings.TrimSpace(r.w.String()), afterCall: r.w.afterCall}
	r.w = saved
	if r.htmlBlocks == nil {
		r.htmlBlocks = map[*ast.HTMLBlock]htmlBlockOutput{}
	}
	r.htmlBlocks[n] = out
	return out
}

// htmlBlockOutput is a rendered HTML block.
type htmlBlockOutput struct {
	text      string
	afterCall bool
}

// htmlBlockRenderer renders the tokens of one HTML block.
type htmlBlockRenderer struct {
	r *typstRenderer
	// open holds the elements open at this point, innermost last, with the
	// Typst that closes each.
	open []openHTMLElement
	// inParagraph reports that text has been written since the last
	// paragraph break; space reports white space waiting to be written.
	inParagraph, space bool
}

type openHTMLElement struct {
	name   string
	closer string
}

func (h *htmlBlockRenderer) render(toks []htmlToken) {
	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		if tok.tag == nil {
			h.text(html.UnescapeString(tok.text))
			continue
		}
		t := tok.tag
		if t.closing {
			h.close(t.name)
			continue
		}
		switch {
		case t.name == "br":
			h.r.w.call("#linebreak()")
			h.space = false
		case t.name == "img":
			h.flushSpace()
			h.r.htmlImage(t)
			h.inParagraph = true
		case t.name == "hr":
			h.paragraphBreak()
			h.r.w.call("#line(length: 100%)")
			h.inParagraph = true
			h.paragraphBreak()
		case t.name == "pre":
			code, skip := collectHTMLText(toks[i+1:], "pre")
			i += skip
			h.paragraphBreak()
			code = strings.TrimPrefix(strings.TrimRight(code, " \t\n"), "\n")
			h.r.w.raw(convertCodeBlock(h.r.source(code), ""))
			h.r.w.afterCall = false
			h.inParagraph = true
			h.paragraphBreak()
		case htmlCodeElements[t.name] && !t.selfClosing:
			code, skip := collectHTMLText(toks[i+1:], t.name)
			i += skip
			h.flushSpace()
			h.r.writeInlineCode(h.r.source(strings.Join(strings.Fields(code), " ")))
			h.inParagraph = true
		case t.selfClosing || htmlVoidElements[t.name]:
		case htmlBlockElements[t.name]:
			h.paragraphBreak()
			closer := ""
			if align := strings.ToLower(strings.TrimSpace(t.attr("align"))); t.name == "center" || align == "center" || align == "right" {
				if t.name == "center" {
					align = "center"
				}
				h.r.w.raw("#align(" + align + ")[")
				closer = "]"
			}
			h.open = append(h.open, openHTMLElement{name: t.name, closer: closer})
		case htmlInlineWrappers[t.name] != "":
			h.flushSpace()
			h.r.w.raw(htmlInlineWrappers[t.name])
			h.open = append(h.open, openHTMLElement{name: t.name, closer: "]"})
		case t.name == "a":
			h.flushSpace()
			closer := ""
			if open := h.r.htmlLinkOpen(t); open != "" {
				h.r.w.raw(open)
				closer = "]"
			}
			h.open = append(h.open, openHTMLElement{name: t.name, closer: closer})
		case t.name == "td" || t.name == "th":
			h.space = h.inParagraph
			h.open = append(h.open, openHTMLElement{name: t.name})
		default:
			h.open = append(h.open, openHTMLElement{name: t.name})
		}
	}
	for len(h.open) > 0 {
		h.close(h.open[len(h.open)-1].name)
	}
}

// text writes a run of text as HTML displays it: white space collapsed.
func (h *htmlBlockRenderer) text(s string) {
	if s == "" {
		return
	}
	if strings.TrimSpace(s) == "" {
		h.space = h.space || h.inParagraph
		return
	}
	if isHTMLSpace(s[0]) {
		h.space = h.space || h.inParagraph
	}
	h.flushSpace()
	h.r.prose(strings.Join(strings.Fields(s), " "))
	h.inParagraph = true
	h.space = isHTMLSpace(s[len(s)-1])
}

func (h *htmlBlockRenderer) flushSpace() {
	if h.space && h.inParagraph {
		h.r.w.text(" ")
	}
	h.space = false
}

// paragraphBreak ends the current paragraph, if one has begun.
func (h *htmlBlockRenderer) paragraphBreak() {
	if h.inParagraph {
		h.r.w.raw("\n\n")
	}
	h.inParagraph, h.space = false, false
}

// close handles the closing tag of name: the innermost open element of that
// name is closed, with any left open inside it. A closing tag that matches
// nothing is ignored, as browsers do.
func (h *htmlBlockRenderer) close(name string) {
	i := len(h.open) - 1
	for i >= 0 && h.open[i].name != name {
		i--
	}
	if i < 0 {
		return
	}
	for j := len(h.open) - 1; j >= i; j-- {
		e := h.open[j]
		if htmlBlockElements[e.name] {
			h.paragraphBreakInside(e.closer)
			continue
		}
		if e.closer != "" {
			h.r.w.raw(e.closer)
			h.r.w.afterCall = true
		}
	}
	h.open = h.open[:i]
}

// paragraphBreakInside ends a block element: its closer goes right after its
// content, then the paragraph ends.
func (h *htmlBlockRenderer) paragraphBreakInside(closer string) {
	h.space = false
	if closer != "" {
		h.r.w.raw(closer)
		h.r.w.afterCall = true
		h.inParagraph = true
	}
	h.paragraphBreak()
}

// collectHTMLText returns the text up to the closing tag of name, tags
// dropped and entities decoded, and how many tokens that consumed.
func collectHTMLText(toks []htmlToken, name string) (string, int) {
	var b strings.Builder
	for i, tok := range toks {
		if tok.tag == nil {
			b.WriteString(html.UnescapeString(tok.text))
			continue
		}
		if tok.tag.closing && tok.tag.name == name {
			return b.String(), i + 1
		}
		if tok.tag.name == "br" {
			b.WriteByte('\n')
		}
	}
	return b.String(), len(toks)
}
