package typst

import (
	"bytes"
	"fmt"
	"html"
	"log/slog"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"

	"github.com/yeasy/mdpress/internal/crossref"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/markdown"
)

// Chapter is one source file of a book. Every chapter of a book is compiled
// into a single Typst document, so the converter gives each chapter its own
// label namespace and resolves links between chapters to labels inside that
// one document.
type Chapter struct {
	// File is the chapter's source path relative to the book root, as the
	// HTML pipeline records it (see linkrewrite.NormalizePath). Links in the
	// chapter are resolved relative to its directory, and links in other
	// chapters reach this one by naming it. Empty for generated content
	// (the title page, a glossary appendix).
	File string
	// Title is printed as a level-2 heading in front of the chapter when its
	// Markdown does not open with a level-1 or level-2 heading of its own.
	Title string
	// Markdown is the chapter source.
	Markdown string
	// Number is the number the book prints before the chapter's title
	// ("3", "1.2", "Chapter 3"), empty when it prints none.
	Number string
	// HeadingNumbers maps the id of a heading below the chapter title to the
	// number the book prints before it ("3.1").
	HeadingNumbers map[string]string
	// Depth is the chapter's nesting in the book's outline, 0 for a
	// top-level chapter. Its headings are set that many levels deeper, so a
	// sub-chapter's title sits below its parent's in the PDF outline.
	Depth int
}

// bookChapter is a chapter parsed and indexed for rendering.
type bookChapter struct {
	Chapter
	index int
	src   []byte
	doc   ast.Node
	// formulas are the chapter's math, which src carries as placeholders.
	formulas []mathFormula

	// anchor is the label of the chapter itself, the target of a link that
	// names the chapter file without a fragment.
	anchor string
	// anchorElement reports that nothing else carries anchor, so the
	// renderer must place an invisible element with that label at the start
	// of the chapter — once anchorLinked says a link needs it.
	anchorElement bool
	anchorLinked  bool
	// title is the parsed Title, printed as a heading when titled is set;
	// titleSrc is the source it was parsed from.
	title    *ast.Heading
	titleSrc []byte
	titled   bool

	// headingLabels maps each heading to its Typst label; ids maps each
	// heading id, decoded as a link fragment is, to the same label.
	headingLabels map[*ast.Heading]string
	ids           map[string]string
	// headingIDs maps each heading to its HTML id; numbers maps a heading
	// to the number printed before it.
	headingIDs map[*ast.Heading]string
	numbers    map[*ast.Heading]string

	// footnotes maps a footnote's index to its definition; footnoteUsed
	// records which ones have already been placed, so later references point
	// at the first one instead of duplicating it.
	footnotes    map[int]*extast.Footnote
	footnoteUsed map[int]bool
}

// book is the set of chapters compiled into one Typst document.
type book struct {
	chapters []*bookChapter
	byFile   map[string]*bookChapter
	// firstID maps a heading id to the label of the first chapter that has
	// it. A bare "#id" link that its own chapter cannot resolve goes there,
	// as it does in the single-file HTML, where the first chapter keeps the
	// un-namespaced id.
	firstID map[string]string
	refs    References
}

// caption returns the numbered caption of the figure or table id.
func (b *book) caption(id string) (string, bool) {
	if b.refs == nil || id == "" {
		return "", false
	}
	return b.refs.CaptionText(id)
}

// Label namespaces. Heading ids never contain ':' unless an author wrote
// one in a custom id, and the four prefixes differ before the first ':',
// so the namespaces cannot collide.
func chapterLabel(chapter int) string { return "mdpress-ch:" + strconv.Itoa(chapter) }

func headingLabelName(chapter int, id string) string {
	return "mdpress:" + strconv.Itoa(chapter) + ":" + id
}

// targetLabel is the label of a figure or table marked "{#id}". Like the
// HTML ids it stands for, it is shared by the whole book.
func targetLabel(id string) string { return "mdpress-ref:" + id }

func footnoteLabel(chapter, index int) string {
	return "mdpress-fn:" + strconv.Itoa(chapter) + ":" + strconv.Itoa(index)
}

// typstLabel returns the Typst code expression for the label named s: the
// "<name>" literal when s is spelled with the characters it allows, else the
// label("name") function, which accepts any name — heading ids carry letters
// of every script.
func typstLabel(s string) string {
	if isLabelLiteral(s) {
		return "<" + s + ">"
	}
	return "label(" + typstString(s) + ")"
}

// typstLabelMarkup returns the markup that attaches the label named s to the
// element written just before it.
func typstLabelMarkup(s string) string {
	if isLabelLiteral(s) {
		return "<" + s + ">"
	}
	return "#label(" + typstString(s) + ")"
}

// isLabelLiteral reports whether s can be written as a "<s>" label literal.
// Only ASCII is accepted: Typst allows identifier characters as Unicode
// defines them, which unicode.IsLetter only approximates.
func isLabelLiteral(s string) bool {
	if s == "" || s[len(s)-1] == '.' || s[len(s)-1] == ':' {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '_' || c == '-' || c == '.' || c == ':':
		default:
			return false
		}
	}
	return true
}

// newBook parses and indexes chapters.
func newBook(chapters []Chapter, refs References, warn func(key, msg string, args ...any)) *book {
	b := &book{byFile: map[string]*bookChapter{}, firstID: map[string]string{}, refs: refs}
	ids := markdown.NewParser()
	for i, c := range chapters {
		ch := &bookChapter{
			Chapter:       c,
			index:         i,
			anchor:        chapterLabel(i),
			headingLabels: map[*ast.Heading]string{},
			ids:           map[string]string{},
			headingIDs:    map[*ast.Heading]string{},
			numbers:       map[*ast.Heading]string{},
			footnotes:     map[int]*extast.Footnote{},
			footnoteUsed:  map[int]bool{},
		}
		raw := []byte(strings.ReplaceAll(c.Markdown, "\r\n", "\n"))
		// A BOM or front matter block is not prose; the HTML pipeline
		// strips it before parsing, and so must this one, or the heading
		// list below would not line up with the parsed document.
		src, _ := markdown.StripLeadingMetadata(raw)
		src = resolveReferences(src, c.File, refs)
		// Formulas are taken out before parsing, as the HTML pipeline does,
		// so "_" and "*" inside them are not read as emphasis.
		ch.src, ch.formulas = extractMath(src)
		ch.doc = parseMarkdown(ch.src)
		ch.collect()
		ch.assignHeadingLabels(ids, raw, warn)
		ch.labelTargets()
		ch.placeAnchor()
		ch.assignNumbers()
		if ch.File != "" {
			b.byFile[linkrewrite.NormalizePath(ch.File)] = ch
		}
		for id, label := range ch.ids {
			if _, ok := b.firstID[id]; !ok {
				b.firstID[id] = label
			}
		}
		b.chapters = append(b.chapters, ch)
	}
	return b
}

// collect records footnote definitions before rendering, since references
// may precede the definitions they point at.
func (ch *bookChapter) collect() {
	_ = ast.Walk(ch.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if fn, ok := n.(*extast.Footnote); ok && entering {
			ch.footnotes[fn.Index] = fn
		}
		return ast.WalkContinue, nil
	})
}

// labelTargets makes the figures and tables marked "{#id}" reachable by
// "#id" links, as their ids are in the HTML. Like a {{ref:id}}, the id names
// the figure or table before a heading with the same id.
func (ch *bookChapter) labelTargets() {
	_ = ast.Walk(ch.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n.(type) {
		case *markdown.Figure, *extast.Table:
			if id := attributeString(n, "id"); id != "" {
				ch.ids[anchorKey(id)] = targetLabel(id)
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
}

// resolveReferences replaces each {{ref:id}} placeholder outside code with a
// Markdown link to its target, labeled as the HTML output labels it; the
// link then resolves like any "#id" link. A placeholder refs cannot resolve
// stays literal, as it does in the HTML, where the build reports it.
func resolveReferences(src []byte, chapter string, refs References) []byte {
	if refs == nil || !bytes.Contains(src, []byte("{{ref:")) {
		return src
	}
	replace := func(text string) string {
		return crossref.PlaceholderPattern.ReplaceAllStringFunc(text, func(placeholder string) string {
			id := crossref.PlaceholderPattern.FindStringSubmatch(placeholder)[1]
			label, ok := refs.ReferenceText(chapter, id)
			if !ok {
				return placeholder
			}
			return "[" + escapeMarkdownText(label) + "](<#" + angleDestinationReplacer.Replace(id) + ">)"
		})
	}
	return []byte(markdown.ProcessOutsideCode(string(src), func(chunk string) string {
		return markdown.ProcessOutsideCodeSpans(chunk, replace)
	}))
}

// headings returns the headings of the chapter in document order.
func (ch *bookChapter) headings() []*ast.Heading {
	var hs []*ast.Heading
	_ = ast.Walk(ch.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering {
			hs = append(hs, h)
		}
		return ast.WalkContinue, nil
	})
	return hs
}

// assignHeadingLabels gives every heading the id the HTML pipeline gives it —
// GitHub's slug, an author's {#custom-id} taken verbatim, "-2" on a repeat —
// by asking that pipeline's parser rather than re-deriving the rules, so a
// "#id" link means the same heading in the PDF as on the site.
func (ch *bookChapter) assignHeadingLabels(p *markdown.Parser, raw []byte, warn func(key, msg string, args ...any)) {
	hs := ch.headings()
	if len(hs) == 0 {
		return
	}
	var ids []string
	// Headings runs the same parse and id assignment as Parse without
	// rendering HTML, highlighting code or post-processing the result.
	if infos := p.Headings(raw); len(infos) == len(hs) {
		ids = make([]string, len(infos))
		for i, info := range infos {
			ids[i] = info.ID
		}
	} else {
		// The two parses disagree about which lines are headings; only the
		// ids an author spelled out can still be trusted.
		warn("heading-ids:"+ch.File, "Typst: could not match heading ids with the HTML output; only custom {#id} anchors are linkable",
			slog.String("chapter", ch.File))
		ids = make([]string, len(hs))
		seen := map[string]bool{}
		for i, h := range hs {
			if id := customHeadingID(h); id != "" && !seen[id] {
				seen[id] = true
				ids[i] = id
			}
		}
	}
	for i, h := range hs {
		if ids[i] == "" || !h.HasChildren() {
			continue
		}
		label := headingLabelName(ch.index, ids[i])
		ch.headingIDs[h] = ids[i]
		ch.headingLabels[h] = label
		ch.ids[anchorKey(ids[i])] = label
	}
}

// assignNumbers gives the chapter's title the chapter number and every other
// heading the number the book shows for its id.
func (ch *bookChapter) assignNumbers() {
	title := ch.title
	if !ch.titled {
		if first, ok := ch.doc.FirstChild().(*ast.Heading); ok {
			title = first
		}
	}
	if title != nil && ch.Number != "" {
		ch.numbers[title] = ch.Number
	}
	for h, id := range ch.headingIDs {
		if h == title {
			continue
		}
		if number := ch.HeadingNumbers[id]; number != "" {
			ch.numbers[h] = number
		}
	}
}

// customHeadingID returns the id an author assigned with "{#id}".
func customHeadingID(n *ast.Heading) string {
	v, ok := n.AttributeString("id")
	if !ok {
		return ""
	}
	b, ok := v.([]byte)
	if !ok {
		return ""
	}
	return string(b)
}

// placeAnchor decides what carries the chapter's own label: the printed
// title, else a heading the chapter opens with, else an invisible element.
func (ch *bookChapter) placeAnchor() {
	first, _ := ch.doc.FirstChild().(*ast.Heading)
	if strings.TrimSpace(ch.Title) != "" && (first == nil || first.Level > 2) {
		// The title is Markdown too ("`mdpress` commands"), parsed from its
		// own source.
		src := []byte("## " + strings.Join(strings.Fields(ch.Title), " "))
		if h, ok := parseMarkdown(src).FirstChild().(*ast.Heading); ok && h.HasChildren() {
			ch.title, ch.titleSrc, ch.titled = h, src, true
			return
		}
	}
	if first != nil {
		if label, ok := ch.headingLabels[first]; ok {
			ch.anchor = label
			return
		}
	}
	ch.anchorElement = true
}

// anchorKey decodes a heading id or link fragment for comparison, as the
// single-file HTML renderer does: entity references and percent-escapes in
// either spelling name the same id.
func anchorKey(s string) string {
	s = html.UnescapeString(s)
	if decoded, err := url.PathUnescape(s); err == nil {
		return decoded
	}
	return s
}

// linkTarget is the outcome of resolving a link destination.
type linkTarget struct {
	label string // the Typst label to link to; empty when there is none
	// internal reports that the destination names a place in the book (a
	// fragment or a chapter file), so failing to resolve it is worth a
	// warning; a link to any other relative file is simply not a link in a
	// PDF.
	internal bool
	// partial reports that the link names a heading its chapter lacks and
	// was pointed at the chapter instead.
	partial bool
}

// resolveLink resolves a relative link destination written in chapter from.
func (b *book) resolveLink(from *bookChapter, dest string) linkTarget {
	if strings.HasPrefix(dest, "#") {
		frag := anchorKey(dest[1:])
		if frag == "" {
			from.anchorLinked = true
			return linkTarget{label: from.anchor, internal: true}
		}
		if label, ok := from.ids[frag]; ok {
			return linkTarget{label: label, internal: true}
		}
		if label, ok := b.firstID[frag]; ok {
			return linkTarget{label: label, internal: true}
		}
		return linkTarget{internal: true}
	}
	if dest == "" || strings.HasPrefix(dest, "/") {
		return linkTarget{}
	}
	pathPart, frag, hasFrag := strings.Cut(dest, "#")
	pathPart, _, _ = strings.Cut(pathPart, "?")
	if decoded, err := url.PathUnescape(pathPart); err == nil {
		pathPart = decoded
	}
	if pathPart == "" || !strings.EqualFold(filepath.Ext(pathPart), ".md") {
		return linkTarget{}
	}
	dir := filepath.Dir(filepath.FromSlash(from.File))
	target, ok := b.byFile[linkrewrite.NormalizePath(filepath.Join(dir, filepath.FromSlash(pathPart)))]
	if !ok {
		return linkTarget{internal: true}
	}
	if hasFrag && anchorKey(frag) != "" {
		if label, ok := target.ids[anchorKey(frag)]; ok {
			return linkTarget{label: label, internal: true}
		}
		target.anchorLinked = true
		return linkTarget{label: target.anchor, internal: true, partial: true}
	}
	target.anchorLinked = true
	return linkTarget{label: target.anchor, internal: true}
}

// warner logs each distinct warning once per conversion.
type warner struct {
	logger *slog.Logger
	seen   map[string]bool
}

func (w *warner) warn(key, msg string, args ...any) {
	if w.seen[key] {
		return
	}
	if w.seen == nil {
		w.seen = map[string]bool{}
	}
	w.seen[key] = true
	logger := w.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn(msg, args...)
}

// describeChapter names a chapter in a warning.
func describeChapter(ch *bookChapter) string {
	if ch.File != "" {
		return ch.File
	}
	return fmt.Sprintf("chapter %d", ch.index+1)
}
