// Package htmlmd converts HTML documents into Markdown that mdPress builds
// back into equivalent pages.
//
// The converter writes no raw HTML. Text is escaped so that characters with
// meaning in Markdown, mdPress math or template variables stay literal, which
// keeps imported pages safe to build with markdown.allow_html disabled.
package htmlmd

import (
	"encoding/json"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Options controls how links, images and headings are written.
type Options struct {
	// Link rewrites a link target. It returns the destination to write, or ""
	// to keep only the link text. When nil, links resolve against Base.
	Link func(href string) string
	// Image returns the destination for an image source, or "" to drop it.
	// When nil, image sources resolve against Base.
	Image func(src string) string
	// Base resolves relative URLs when Link or Image is nil.
	Base *url.URL
	// HeadingIDs lists element IDs that other links target. A heading with
	// one of these IDs keeps it as a {#id} attribute.
	HeadingIDs map[string]bool
	// HeadingShift is added to every heading level. Levels stay within 1–6.
	HeadingShift int
}

// Convert renders the children of root as Markdown.
func Convert(root *html.Node, options Options) string {
	c := &converter{options: options}
	blocks := c.blocks(root)
	return strings.Join(blocks, "\n\n")
}

type converter struct {
	options Options
}

var skipped = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true, atom.Head: true,
	atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Canvas: true, atom.Svg: true,
	atom.Button: true, atom.Input: true, atom.Select: true, atom.Textarea: true,
	atom.Dialog: true, atom.Link: true, atom.Meta: true, atom.Title: true, atom.Base: true,
}

var blockElements = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Section: true, atom.Article: true, atom.Main: true,
	atom.Header: true, atom.Footer: true, atom.Aside: true, atom.Nav: true, atom.Address: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Ul: true, atom.Ol: true, atom.Li: true, atom.Blockquote: true, atom.Pre: true,
	atom.Table: true, atom.Hr: true, atom.Figure: true, atom.Figcaption: true, atom.Dl: true,
	atom.Dt: true, atom.Dd: true, atom.Details: true, atom.Summary: true, atom.Center: true,
	atom.Fieldset: true, atom.Form: true, atom.Body: true, atom.Html: true, atom.Video: true, atom.Audio: true,
	atom.Caption: true, atom.Hgroup: true, atom.Menu: true,
}

func isBlock(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if isMath(n) {
		return isDisplayMath(n)
	}
	return blockElements[n.DataAtom]
}

// blocks renders the children of n as a list of Markdown blocks.
func (c *converter) blocks(n *html.Node) []string {
	var out []string
	var inline []*html.Node
	flush := func() {
		if len(inline) == 0 {
			return
		}
		if text := paragraph(c.inlineNodes(inline, false)); text != "" {
			out = append(out, text)
		}
		inline = inline[:0]
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && skipped[child.DataAtom] || child.Type == html.CommentNode {
			continue
		}
		if !isBlock(child) {
			inline = append(inline, child)
			continue
		}
		flush()
		out = append(out, c.block(child)...)
	}
	flush()
	return out
}

func (c *converter) block(n *html.Node) []string {
	if isMath(n) {
		if tex := mathSource(n); tex != "" {
			return []string{"$$\n" + tex + "\n$$"}
		}
		if text := paragraph(escapeText(collapse(textContent(n)))); text != "" {
			return []string{text}
		}
		return nil
	}
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return c.heading(n)
	case atom.Ul, atom.Ol, atom.Menu:
		if list := c.list(n); list != "" {
			return []string{list}
		}
		return nil
	case atom.Blockquote:
		inner := c.blocks(n)
		if len(inner) == 0 {
			return nil
		}
		return []string{prefixLines(strings.Join(inner, "\n\n"), "> ", ">")}
	case atom.Pre:
		return []string{c.codeBlock(n)}
	case atom.Table:
		return c.table(n)
	case atom.Hr:
		return []string{"---"}
	case atom.Figcaption, atom.Caption:
		if text := strings.TrimSpace(c.inlineNodes(children(n), false)); text != "" {
			return []string{"*" + text + "*"}
		}
		return nil
	case atom.Dt, atom.Summary:
		if text := strings.TrimSpace(c.inlineNodes(children(n), false)); text != "" {
			return []string{"**" + text + "**"}
		}
		return nil
	case atom.Video, atom.Audio:
		return c.media(n)
	case atom.P:
		if text := paragraph(c.inlineNodes(children(n), false)); text != "" {
			return []string{text}
		}
		return nil
	case atom.Li:
		// A stray <li> outside a list still reads as a list item.
		return []string{"- " + indent(strings.Join(c.blocks(n), "\n\n"), "  ")}
	}
	return c.blocks(n)
}

func (c *converter) heading(n *html.Node) []string {
	level := int(n.Data[1]-'0') + c.options.HeadingShift
	level = max(1, min(6, level))
	text := strings.Join(strings.Fields(c.inlineNodes(children(n), true)), " ")
	if text == "" {
		return nil
	}
	// A trailing run of # would close the ATX heading early.
	if strings.HasSuffix(text, "#") {
		text = text[:len(text)-1] + `\#`
	}
	line := strings.Repeat("#", level) + " " + text
	if id := attr(n, "id"); id != "" && c.options.HeadingIDs[id] && validAttributeID(id) {
		line += " {#" + id + "}"
	}
	return []string{line}
}

func validAttributeID(id string) bool {
	for _, r := range id {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_:.", r) {
			return false
		}
	}
	return id != ""
}

func (c *converter) list(n *html.Node) string {
	ordered := n.DataAtom == atom.Ol
	reversed := ordered && hasAttr(n, "reversed")
	type item struct {
		value, ordinal string
		blocks         []string
	}
	var items []item
	tight := true
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			if child.Type == html.TextNode && strings.TrimSpace(child.Data) != "" {
				items = append(items, item{blocks: []string{paragraph(escapeText(child.Data))}})
			}
			continue
		}
		var blocks []string
		var value string
		switch child.DataAtom {
		case atom.Li:
			blocks = c.listItem(child)
			value = attr(child, "value")
		case atom.Ul, atom.Ol:
			// Some pages nest a list directly inside a list; attach it to the previous item.
			if nested := c.list(child); nested != "" && len(items) > 0 {
				items[len(items)-1].blocks = append(items[len(items)-1].blocks, nested)
				continue
			}
			blocks = c.block(child)
		default:
			if skipped[child.DataAtom] {
				continue
			}
			// Convert just this child: a borrowed wrapper would let blocks()
			// follow NextSibling into the rest of the list.
			if isBlock(child) {
				blocks = c.block(child)
			} else if text := paragraph(c.inlineNodes([]*html.Node{child}, false)); text != "" {
				blocks = []string{text}
			}
		}
		items = append(items, item{blocks: blocks, value: value})
	}
	number, step := int64(1), int64(1)
	if reversed {
		number, step = int64(len(items)), -1
	}
	if start, err := strconv.ParseInt(strings.TrimSpace(attr(n, "start")), 10, 32); ordered && err == nil {
		number = start
	}
	// Markdown derives each ordinal from the first marker. Keep the ordinal
	// as editable list-item text when counting down or skipping a number.
	explicit := reversed
	for index, it := range items {
		if ordered {
			if value, err := strconv.ParseInt(strings.TrimSpace(it.value), 10, 32); err == nil {
				explicit = explicit || index > 0 && value != number
				number = value
			}
			explicit = explicit || number < 0 || number >= 1_000_000_000
			items[index].ordinal = strconv.FormatInt(number, 10)
			number += step
		}
		var paragraphs int
		for _, block := range it.blocks {
			if !isListBlock(block) {
				paragraphs++
			}
		}
		if paragraphs > 1 {
			tight = false
		}
	}
	var lines []string
	for index, it := range items {
		var body strings.Builder
		for i, block := range it.blocks {
			if i > 0 {
				if tight && isListBlock(block) {
					body.WriteString("\n")
				} else {
					body.WriteString("\n\n")
				}
			}
			body.WriteString(block)
		}
		text := body.String()
		marker := "-"
		if explicit {
			text = strings.TrimSuffix(it.ordinal+`\. `+text, " ")
		} else if ordered {
			marker = it.ordinal + "."
		}
		width := len(marker) + 1
		entry := marker + " " + indent(text, strings.Repeat(" ", width))
		if text == "" {
			entry = marker
		}
		if index > 0 && !tight {
			lines = append(lines, "")
		}
		lines = append(lines, entry)
	}
	return strings.Join(lines, "\n")
}

func isListBlock(block string) bool {
	if strings.HasPrefix(block, "- ") || block == "-" {
		return true
	}
	digits := 0
	for digits < len(block) && block[digits] >= '0' && block[digits] <= '9' {
		digits++
	}
	return digits > 0 && digits < len(block) && block[digits] == '.' &&
		(digits+1 == len(block) || block[digits+1] == ' ')
}

func (c *converter) listItem(li *html.Node) []string {
	blocks := c.blocks(li)
	// A task-list checkbox is dropped with other form controls; restore it.
	for child := li.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode && strings.TrimSpace(child.Data) == "" {
			continue
		}
		if child.Type == html.ElementNode && child.DataAtom == atom.P {
			child = child.FirstChild
			for child != nil && child.Type == html.TextNode && strings.TrimSpace(child.Data) == "" {
				child = child.NextSibling
			}
		}
		if child != nil && child.Type == html.ElementNode && child.DataAtom == atom.Input &&
			strings.EqualFold(attr(child, "type"), "checkbox") {
			box := "[ ] "
			if hasAttr(child, "checked") {
				box = "[x] "
			}
			if len(blocks) > 0 {
				blocks[0] = box + blocks[0]
			}
		}
		break
	}
	return blocks
}

func (c *converter) codeBlock(pre *html.Node) string {
	language := codeLanguage(pre)
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			text.WriteString(n.Data)
		case html.ElementNode:
			if n.DataAtom == atom.Br {
				text.WriteString("\n")
				return
			}
			if language == "" && n.DataAtom == atom.Code {
				language = codeLanguage(n)
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(pre)
	code := strings.TrimRight(strings.TrimPrefix(text.String(), "\n"), "\n ")
	code = strings.ReplaceAll(code, " ", " ")
	fence := strings.Repeat("`", max(3, longestRun(code, '`')+1))
	return fence + language + "\n" + code + "\n" + fence
}

func codeLanguage(n *html.Node) string {
	for _, source := range []string{attr(n, "class"), attr(n, "data-lang"), attr(n, "data-language")} {
		for _, class := range strings.Fields(source) {
			for _, prefix := range []string{"language-", "lang-", "highlight-source-", "highlight-"} {
				if name, ok := strings.CutPrefix(class, prefix); ok {
					return cleanLanguage(name)
				}
			}
		}
	}
	if language := attr(n, "data-lang"); language != "" {
		return cleanLanguage(language)
	}
	if parent := n.Parent; parent != nil && parent.Type == html.ElementNode && parent.DataAtom == atom.Div {
		for _, class := range strings.Fields(attr(parent, "class")) {
			if name, ok := strings.CutPrefix(class, "highlight-"); ok {
				return cleanLanguage(name)
			}
		}
	}
	return ""
}

func cleanLanguage(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("+-#_.", r) {
			return ""
		}
	}
	if len(name) > 32 {
		return ""
	}
	return name
}

func (c *converter) media(n *html.Node) []string {
	source := attr(n, "src")
	if source == "" {
		for child := n.FirstChild; child != nil && source == ""; child = child.NextSibling {
			if child.Type == html.ElementNode && child.DataAtom == atom.Source {
				source = attr(child, "src")
			}
		}
	}
	destination := c.link(source)
	if destination == "" {
		return nil
	}
	label := "Video"
	if n.DataAtom == atom.Audio {
		label = "Audio"
	}
	return []string{"[" + label + "](" + linkDestination(destination) + ")"}
}

// table writes a GFM table, or the cell contents as blocks when the table
// is used for layout.
func (c *converter) table(n *html.Node) []string {
	type tableCell struct {
		node   *html.Node
		column int
	}
	var rows [][]tableCell
	var columns, cellCount int
	var caption *html.Node
	layout := false
	var collect func(*html.Node)
	collect = func(node *html.Node) {
		// Each thead, tbody and tfoot starts a new row group. A rowspan
		// reserves its columns until the given row or the end of this group.
		reserved := make(map[int]int)
		row := 0
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != html.ElementNode {
				continue
			}
			switch child.DataAtom {
			case atom.Caption:
				caption = child
			case atom.Thead, atom.Tbody, atom.Tfoot:
				collect(child)
			case atom.Tr:
				var cells []tableCell
				column := 0
				for cell := child.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.Type != html.ElementNode || (cell.DataAtom != atom.Td && cell.DataAtom != atom.Th) {
						continue
					}
					for reserved[column] > row {
						column++
					}
					cells = append(cells, tableCell{cell, column})
					width := columnSpan(cell)
					if until := rowSpanEnd(cell, row); until > row+1 {
						for offset := range width {
							reserved[column+offset] = until
						}
					}
					column += width
					if hasDescendant(cell, atom.Table) || countBlocks(cell) > 3 {
						layout = true
					}
				}
				row++
				if len(cells) > 0 {
					rows = append(rows, cells)
					cellCount += len(cells)
					columns = max(columns, column)
				}
			}
		}
	}
	collect(n)
	if len(rows) == 0 {
		return nil
	}
	// Expanding staggered spans into a rectangular table can otherwise
	// produce quadratically many empty cells.
	if layout || columns < 2 || columns > maxColumnSpan*cellCount/len(rows) {
		var out []string
		if caption != nil {
			out = append(out, c.block(caption)...)
		}
		for _, row := range rows {
			for _, cell := range row {
				out = append(out, c.blocks(cell.node)...)
			}
		}
		return out
	}
	render := func(row []tableCell) string {
		cells := make([]string, columns)
		for _, cell := range row {
			text := strings.Join(strings.Fields(c.inlineNodes(children(cell.node), true)), " ")
			cells[cell.column] = escapePipes(text)
		}
		return "| " + strings.Join(cells, " | ") + " |"
	}
	lines := []string{render(rows[0])}
	separator := make([]string, columns)
	for i := range separator {
		separator[i] = "---"
	}
	for _, cell := range rows[0] {
		switch strings.ToLower(attr(cell.node, "align") + styleAlign(attr(cell.node, "style"))) {
		case "center":
			separator[cell.column] = ":---:"
		case "right":
			separator[cell.column] = "---:"
		}
	}
	lines = append(lines, "| "+strings.Join(separator, " | ")+" |")
	for _, row := range rows[1:] {
		lines = append(lines, render(row))
	}
	out := []string{strings.Join(lines, "\n")}
	if caption != nil {
		out = append(c.block(caption), out...)
	}
	return out
}

// escapePipes escapes the pipes that escapeText left alone, such as those
// in code spans, which GFM tables also split on.
func escapePipes(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) {
			b.WriteString(text[i : i+2])
			i++
			continue
		}
		if text[i] == '|' {
			b.WriteByte('\\')
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

func styleAlign(style string) string {
	for declaration := range strings.SplitSeq(style, ";") {
		name, value, ok := strings.Cut(declaration, ":")
		if ok && strings.EqualFold(strings.TrimSpace(name), "text-align") {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

const maxColumnSpan = 64

func columnSpan(cell *html.Node) int {
	if value, err := strconv.Atoi(strings.TrimSpace(attr(cell, "colspan"))); err == nil && value > 1 && value <= maxColumnSpan {
		return value
	}
	return 1
}

func rowSpanEnd(cell *html.Node, row int) int {
	height, err := strconv.Atoi(strings.TrimSpace(attr(cell, "rowspan")))
	switch {
	case err != nil || height < 0:
		return row + 1
	case height == 0:
		return math.MaxInt // through the end of the row group
	default:
		return row + min(height, 65534)
	}
}

func countBlocks(n *html.Node) int {
	count := 0
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if isBlock(child) {
			count++
		}
	}
	return count
}

func hasDescendant(n *html.Node, element atom.Atom) bool {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && (child.DataAtom == element || hasDescendant(child, element)) {
			return true
		}
	}
	return false
}

// inlineNodes renders inline content. Whitespace collapses as in HTML.
func (c *converter) inlineNodes(nodes []*html.Node, singleLine bool) string {
	var b strings.Builder
	for _, n := range nodes {
		c.inline(&b, n, singleLine)
	}
	return b.String()
}

func (c *converter) inline(b *strings.Builder, n *html.Node, singleLine bool) {
	switch n.Type {
	case html.TextNode:
		b.WriteString(escapeText(collapse(n.Data)))
		return
	case html.ElementNode:
	default:
		return
	}
	if skipped[n.DataAtom] && n.DataAtom != atom.Input {
		return
	}
	if isMath(n) {
		if tex := mathSource(n); tex != "" {
			if isDisplayMath(n) && !singleLine {
				b.WriteString("\n\n$$\n" + tex + "\n$$\n\n")
			} else {
				b.WriteString("$" + strings.Join(strings.Fields(tex), " ") + "$")
			}
		} else {
			b.WriteString(escapeText(collapse(textContent(n))))
		}
		return
	}
	switch n.DataAtom {
	case atom.Br:
		if singleLine {
			b.WriteString(" ")
		} else {
			b.WriteString("\\\n")
		}
	case atom.Strong, atom.B:
		wrap(b, c.inlineNodes(children(n), singleLine), "**")
	case atom.Em, atom.I, atom.Cite, atom.Dfn, atom.Var:
		wrap(b, c.inlineNodes(children(n), singleLine), "*")
	case atom.Del, atom.S, atom.Strike:
		wrap(b, c.inlineNodes(children(n), singleLine), "~~")
	case atom.Code, atom.Kbd, atom.Samp, atom.Tt:
		b.WriteString(codeSpan(textContent(n)))
	case atom.Q:
		b.WriteString("“" + c.inlineNodes(children(n), singleLine) + "”")
	case atom.A:
		c.anchor(b, n, singleLine)
	case atom.Img:
		b.WriteString(c.image(n))
	case atom.Picture:
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && child.DataAtom == atom.Img {
				b.WriteString(c.image(child))
			}
		}
	case atom.Input:
		// Task-list checkboxes are restored by listItem.
	default:
		if isBlock(n) {
			// Block content inside inline context, such as a <div> inside a
			// link or a table cell, joins the surrounding text.
			b.WriteString(" " + c.inlineNodes(children(n), singleLine) + " ")
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			c.inline(b, child, singleLine)
		}
	}
}

// wrap surrounds text with an emphasis marker, keeping outer spaces outside
// so the delimiters stay flanking.
func wrap(b *strings.Builder, text, marker string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		b.WriteString(text)
		return
	}
	if strings.HasPrefix(text, " ") || strings.HasPrefix(text, "\n") {
		b.WriteString(" ")
	}
	b.WriteString(marker + trimmed + marker)
	if strings.HasSuffix(text, " ") || strings.HasSuffix(text, "\n") {
		b.WriteString(" ")
	}
}

func (c *converter) anchor(b *strings.Builder, n *html.Node, singleLine bool) {
	text := strings.TrimSpace(c.inlineNodes(children(n), true))
	destination := c.link(attr(n, "href"))
	if destination == "" || text == "" {
		if text == "" && destination == "" {
			return
		}
		if text == "" {
			return
		}
		b.WriteString(c.inlineNodes(children(n), singleLine))
		return
	}
	title := attr(n, "title")
	b.WriteString("[" + text + "](" + linkDestination(destination))
	if title != "" && title != text {
		b.WriteString(` "` + strings.ReplaceAll(strings.ReplaceAll(collapse(title), `\`, `\\`), `"`, `\"`) + `"`)
	}
	b.WriteString(")")
}

func (c *converter) link(href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	if c.options.Link != nil {
		return c.options.Link(href)
	}
	return resolve(c.options.Base, href)
}

func (c *converter) image(n *html.Node) string {
	source := imageSource(n)
	if source == "" {
		return ""
	}
	var destination string
	if c.options.Image != nil {
		destination = c.options.Image(source)
	} else {
		destination = resolve(c.options.Base, source)
	}
	if destination == "" {
		return ""
	}
	alt := strings.Join(strings.Fields(attr(n, "alt")), " ")
	alt = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`).Replace(alt)
	return "![" + alt + "](" + linkDestination(destination) + ")"
}

// imageSource picks the real image behind lazy-loading placeholders.
func imageSource(n *html.Node) string {
	for _, name := range []string{"data-src", "data-original", "data-lazy-src", "data-actualsrc"} {
		if value := strings.TrimSpace(attr(n, name)); value != "" {
			return value
		}
	}
	source := strings.TrimSpace(attr(n, "src"))
	if source == "" || strings.HasPrefix(source, "data:image/gif") || strings.HasPrefix(source, "data:image/svg+xml") {
		if best := largestSrcset(attr(n, "srcset")); best != "" {
			return best
		}
		if best := largestSrcset(attr(n, "data-srcset")); best != "" {
			return best
		}
	}
	return source
}

func largestSrcset(srcset string) string {
	best, bestWidth := "", -1.0
	for candidate := range strings.SplitSeq(srcset, ",") {
		fields := strings.Fields(candidate)
		if len(fields) == 0 {
			continue
		}
		width := 0.0
		if len(fields) > 1 {
			descriptor := fields[1]
			if value, err := strconv.ParseFloat(strings.TrimRight(descriptor, "wx"), 64); err == nil {
				width = value
			}
		}
		if width > bestWidth {
			best, bestWidth = fields[0], width
		}
	}
	return best
}

func resolve(base *url.URL, reference string) string {
	parsed, err := url.Parse(reference)
	if err != nil {
		return ""
	}
	if base != nil {
		parsed = base.ResolveReference(parsed)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "mailto":
		return parsed.String()
	case "":
		if parsed.Fragment != "" && parsed.Path == "" && parsed.Host == "" {
			return "#" + parsed.Fragment
		}
		return parsed.String()
	}
	return ""
}

// linkDestination writes a destination that cannot end the link early.
// LinkDestination writes a link or image destination so Markdown reads it
// whole, even when it holds spaces or parentheses.
func LinkDestination(destination string) string {
	return linkDestination(destination)
}

func linkDestination(destination string) string {
	if strings.ContainsAny(destination, " ()<>\n") {
		return "<" + strings.NewReplacer("<", "%3C", ">", "%3E", "\n", "%0A").Replace(destination) + ">"
	}
	return destination
}

func codeSpan(text string) string {
	text = strings.ReplaceAll(collapse(text), " ", " ")
	if strings.TrimSpace(text) == "" {
		return ""
	}
	fence := strings.Repeat("`", longestRun(text, '`')+1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		return fence + " " + text + " " + fence
	}
	return fence + text + fence
}

func longestRun(text string, r byte) int {
	longest, current := 0, 0
	for i := 0; i < len(text); i++ {
		if text[i] == r {
			current++
			longest = max(longest, current)
		} else {
			current = 0
		}
	}
	return longest
}

// collapse applies HTML whitespace collapsing to a text node.
func collapse(text string) string {
	var b strings.Builder
	space := false
	for _, r := range text {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

// escapeText escapes characters that Markdown, mdPress math or template
// variables would otherwise interpret.
func escapeText(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch r {
		case '\\', '*', '`', '[', ']', '<', '>', '$', '~', '|':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '_':
			// Intraword underscores, as in snake_case, never start emphasis.
			before, _ := utf8.DecodeLastRuneInString(text[:i])
			after, _ := utf8.DecodeRuneInString(text[i+size:])
			if isWordRune(before) && isWordRune(after) {
				b.WriteRune(r)
			} else {
				b.WriteString(`\_`)
			}
		case '{':
			// Both braces of "{{": escaping only the first would still leave "{{" for template variables.
			if strings.HasPrefix(text[i+size:], "{") || strings.HasSuffix(text[:i], "{") {
				b.WriteString(`\{`)
			} else {
				b.WriteRune(r)
			}
		case '&':
			if entityAt(text[i:]) {
				b.WriteString(`\&`)
			} else {
				b.WriteRune(r)
			}
		case '!':
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

func isWordRune(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

func entityAt(text string) bool {
	end := strings.IndexByte(text, ';')
	if end < 2 || end > 32 {
		return false
	}
	name := text[1:end]
	if strings.HasPrefix(name, "#") {
		name = strings.TrimPrefix(strings.TrimPrefix(name[1:], "x"), "X")
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return name != ""
}

// paragraph trims a rendered paragraph and escapes characters that would
// start a different block at the beginning of a line.
func paragraph(text string) string {
	lines := strings.Split(text, "\n")
	out := lines[:0]
	// Display math sits between "$$" lines; its TeX is kept as written, as
	// escaping a line that starts with "-" would change the formula.
	inMath := false
	for _, line := range lines {
		if inMath {
			if strings.TrimSpace(line) == "$$" {
				inMath = false
				out = append(out, "$$")
			} else if strings.TrimSpace(line) != "" {
				// A blank line would end the math block early.
				out = append(out, line)
			}
			continue
		}
		line = strings.TrimSpace(strings.Join(strings.FieldsFunc(line, func(r rune) bool { return r == ' ' }), " "))
		if line == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		if line == "$$" {
			inMath = true
			out = append(out, line)
			continue
		}
		out = append(out, escapeLineStart(line))
	}
	for len(out) > 0 && (out[len(out)-1] == "" || out[len(out)-1] == `\`) {
		out = out[:len(out)-1]
	}
	if len(out) > 0 {
		last := out[len(out)-1]
		if strings.HasSuffix(last, `\`) && !strings.HasSuffix(last, `\\`) {
			out[len(out)-1] = strings.TrimSpace(strings.TrimSuffix(last, `\`))
		}
	}
	return strings.Join(out, "\n")
}

func escapeLineStart(line string) string {
	if line == "" || line == "$$" || strings.HasPrefix(line, "$$") {
		return line
	}
	switch line[0] {
	case '#', '+', '-', '=', '>':
		return `\` + line
	}
	digits := 0
	for digits < len(line) && line[digits] >= '0' && line[digits] <= '9' {
		digits++
	}
	if digits > 0 && digits < 10 && digits < len(line) && (line[digits] == '.' || line[digits] == ')') &&
		(digits+1 == len(line) || line[digits+1] == ' ') {
		return line[:digits] + `\` + line[digits:]
	}
	return line
}

func prefixLines(text, prefix, blank string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line == "" {
			lines[i] = blank
		} else {
			lines[i] = prefix + line
		}
	}
	return strings.Join(lines, "\n")
}

func indent(text, prefix string) string {
	lines := strings.Split(text, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = prefix + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func children(n *html.Node) []*html.Node {
	var out []*html.Node
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		out = append(out, child)
	}
	return out
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
}

func textContent(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && skipped[child.DataAtom] {
			continue
		}
		b.WriteString(textContent(child))
	}
	return b.String()
}

// isMath reports KaTeX or MathML elements that carry their TeX source.
func isMath(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if n.Data == "math" {
		return true
	}
	for _, class := range strings.Fields(attr(n, "class")) {
		if class == "katex" || class == "katex-display" || class == "mwe-math-element" {
			return true
		}
	}
	return false
}

func isDisplayMath(n *html.Node) bool {
	if strings.EqualFold(attr(n, "display"), "block") {
		return true
	}
	for _, class := range strings.Fields(attr(n, "class")) {
		if class == "katex-display" {
			return true
		}
	}
	return false
}

func mathSource(n *html.Node) string {
	var source string
	// MediaWiki keeps the TeX source in data-mw.
	if data := attr(n, "data-mw"); data != "" {
		var mw struct {
			Body struct {
				Source string `json:"extsrc"`
			} `json:"body"`
		}
		if json.Unmarshal([]byte(data), &mw) == nil {
			source = mw.Body.Source
		}
	}
	var find func(*html.Node)
	find = func(node *html.Node) {
		if source != "" || node.Type != html.ElementNode {
			return
		}
		if node.Data == "annotation" && strings.EqualFold(attr(node, "encoding"), "application/x-tex") {
			source = textContent(node)
			return
		}
		if node.Data == "math" && attr(node, "alttext") != "" {
			source = attr(node, "alttext")
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			find(child)
		}
	}
	find(n)
	source = strings.TrimSpace(source)
	if inner, ok := strings.CutPrefix(source, `{\displaystyle`); ok && strings.HasSuffix(inner, "}") {
		source = strings.TrimSpace(strings.TrimSuffix(inner, "}"))
	}
	if strings.Contains(source, "$") {
		return ""
	}
	return source
}
