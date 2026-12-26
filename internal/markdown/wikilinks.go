package markdown

import (
	"bytes"
	"cmp"
	"fmt"
	"html"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// WithWikiLinks recognizes Obsidian-style links in project Markdown.
func WithWikiLinks() ParserOption {
	return func(p *Parser) { p.wikiLinks = true }
}

type wikiLink struct {
	ast.BaseInline
	destination string
	label       string
	literal     string
	embed       bool
	offset      int
}

var kindWikiLink = ast.NewNodeKind("WikiLink")

func (n *wikiLink) Kind() ast.NodeKind { return kindWikiLink }

func (n *wikiLink) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"target": n.destination}, nil)
}

type wikiLinkExtension struct{}

func (e wikiLinkExtension) Extend(md goldmark.Markdown) {
	md.Parser().AddOptions(parser.WithInlineParsers(util.Prioritized(e, 190)))
	md.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(e, 190)))
}

func (wikiLinkExtension) Trigger() []byte { return []byte{'[', '!'} }

func (wikiLinkExtension) Parse(_ ast.Node, reader text.Reader, _ parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	embed := bytes.HasPrefix(line, []byte("![["))
	open := 2
	if embed {
		open++
	} else if !bytes.HasPrefix(line, []byte("[[")) {
		return nil
	}
	right := bytes.IndexAny(line[open:], "[]")
	if right < 0 {
		return nil
	}
	end := open + right
	if !bytes.HasPrefix(line[end:], []byte("]]")) {
		return nil
	}
	// A bracketed label is legal inside an ordinary Markdown link.
	if !embed && len(line) > end+2 && (line[end+2] == '(' || line[end+2] == '[') {
		return nil
	}
	link, label, hasLabel := strings.Cut(string(line[open:end]), "|")
	if hasLabel {
		link = strings.TrimSuffix(link, "\\")
	}
	link = strings.TrimSpace(link)
	label = strings.TrimSpace(label)
	if link == "" {
		return nil
	}
	if label == "" {
		label = link
	}
	reader.Advance(end + 2)
	return &wikiLink{destination: link, label: label, literal: string(line[:end+2]), embed: embed, offset: segment.Start}
}

const wikiPlaceholder = `<span data-mdpress-wikilink="`

func (wikiLinkExtension) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindWikiLink, renderWikiLink)
}

func renderWikiLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*wikiLink)
	if spec := n.imageSpec(); spec != "" {
		_, err := w.WriteString(wikiImageMarker(spec))
		return ast.WalkContinue, err
	}
	if n.isLiteral() {
		_, err := w.WriteString(html.EscapeString(n.literal))
		return ast.WalkContinue, err
	}
	// Resolve after parsing so the content cache never keeps a stale answer
	// when another note is renamed or its headings change.
	_, err := w.WriteString(wikiPlaceholder + html.EscapeString(n.destination) + `">` +
		html.EscapeString(n.label) + "</span>")
	return ast.WalkContinue, err
}

func (n *wikiLink) isLiteral() bool {
	return n.embed || n.inLinkLabel()
}

func (n *wikiLink) inLinkLabel() bool {
	for parent := n.Parent(); parent != nil; parent = parent.Parent() {
		if parent.Kind() == ast.KindLink || parent.Kind() == ast.KindImage {
			return true
		}
	}
	return false
}

func (n *wikiLink) imageSpec() string {
	if !n.embed || n.inLinkLabel() {
		return ""
	}
	spec := n.literal[3 : len(n.literal)-2]
	if name, _ := wikiImageAttributes(spec); name == "" {
		return ""
	}
	return spec
}

var wikiImageSize = regexp.MustCompile(`^([1-9][0-9]*)(?:x([1-9][0-9]*))?$`)

// Obsidian accepts width or width x height in pixels. Only numeric captures
// become attributes. Other modifiers stay visible with their source diagnostic.
func wikiImageAttributes(spec string) (name, dimensions string) {
	name, size, sized := strings.Cut(spec, "|")
	if sized {
		name = strings.TrimSuffix(name, "\\") // escaped table separator
	}
	if name != strings.TrimSpace(name) || strings.ContainsAny(name, "#?:\\") {
		return "", ""
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
	default:
		return "", ""
	}
	if sized {
		match := wikiImageSize.FindStringSubmatch(size)
		if match == nil {
			return "", ""
		}
		dimensions = ` width="` + match[1] + `"`
		if match[2] != "" {
			// Reader themes use height:auto to fit small screens. Retain
			// the requested proportions when their available width shrinks.
			dimensions += ` height="` + match[2] + `" style="aspect-ratio:` + match[1] + "/" + match[2] + `"`
		}
	}
	return name, dimensions
}

func wikiImageMarker(spec string) string {
	return `<span data-mdpress-wiki-image="` + html.EscapeString(spec) + `"></span>`
}

// ResolveWikiImages checks local files after loading the cached parse so adding
// or moving an image takes effect without editing the note.
func ResolveWikiImages(content string, diagnostics []Diagnostic, resolve func(string) string) (string, []Diagnostic) {
	if !strings.Contains(content, `<span data-mdpress-wiki-image="`) {
		return content, diagnostics
	}
	var replacements []string
	warnings := make([]Diagnostic, 0, len(diagnostics))
	for _, diag := range diagnostics {
		spec := diag.WikiImage
		if name, dimensions := wikiImageAttributes(spec); name != "" {
			replacement := html.EscapeString("![[" + spec + "]]")
			if href := resolve(name); href != "" {
				replacement = `<img src="` + html.EscapeString(href) + `" alt="` + html.EscapeString(path.Base(name)) + `"` + dimensions + `>`
				replacements = append(replacements, wikiImageMarker(spec), replacement)
				continue
			}
			replacements = append(replacements, wikiImageMarker(spec), replacement)
		}
		warnings = append(warnings, diag)
	}
	if len(replacements) != 0 {
		content = strings.NewReplacer(replacements...).Replace(content)
	}
	return content, warnings
}

var wikiPlaceholderPattern = regexp.MustCompile(regexp.QuoteMeta(wikiPlaceholder) + `([^"]+)">([^<]*)</span>`)

// ResolveWikiLinks replaces syntax markers with links to the current project
// targets. A resolver returns a user-facing explanation for an unresolved link.
func ResolveWikiLinks(content string, resolve func(string) (address, reason string)) string {
	return wikiPlaceholderPattern.ReplaceAllStringFunc(content, func(marker string) string {
		matches := wikiPlaceholderPattern.FindStringSubmatch(marker)
		address, reason := resolve(html.UnescapeString(matches[1]))
		if address == "" {
			return `<span class="unresolved-wikilink" title="` + html.EscapeString(reason) + `">` + matches[2] + "</span>"
		}
		return `<a href="` + html.EscapeString(address) + `">` + matches[2] + "</a>"
	})
}

// Unsupported embeds remain visible in the output. Locate them through the
// parsed AST so examples inside code, escaped text and link labels stay quiet.
func wikiEmbedDiagnostics(document ast.Node, index *sourceIndex) []Diagnostic {
	var diagnostics []Diagnostic
	_ = ast.Walk(document, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || node.Kind() == ast.KindLink || node.Kind() == ast.KindImage {
			return ast.WalkSkipChildren, nil
		}
		if link, ok := node.(*wikiLink); ok && link.embed {
			line, column := index.lineCol(link.offset)
			diagnostics = append(diagnostics, Diagnostic{Rule: "unsupported-wiki-embed", Line: line, Column: column,
				WikiImage: link.imageSpec(),
				Message:   fmt.Sprintf("Obsidian embed %s is published as text. Use ![description](relative/image.png) for images or [label](relative/file) for other files.", link.literal)})
		}
		return ast.WalkContinue, nil
	})
	return diagnostics
}

// RewriteWikiPaths edits only the file portion of parsed note links. Brackets
// in code, examples, metadata and labels stay byte-for-byte intact.
func (p *Parser) RewriteWikiPaths(raw []byte, move func(line int, name string) (string, error)) ([]byte, error) {
	if !bytes.Contains(raw, []byte("[[")) {
		return raw, nil
	}
	body, _ := StripLeadingMetadata(raw)
	var shifts []readerSourceShift
	mathProc := newMathPreprocessor()
	mathProc.onReplacement = func(from, to, width int) { shifts = appendReaderSourceShift(shifts, from, to, width) }
	doc, _ := p.parseDocument(body, mathProc)
	position := originalPositions(len(raw)-len(body), shifts)
	index := newSourceIndex(raw)
	// Goldmark moves footnotes to the end of the tree. Apply edits in
	// source order even when another reference follows a footnote.
	var links []*wikiLink
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if link, ok := n.(*wikiLink); entering && ok && !link.isLiteral() {
			links = append(links, link)
		}
		return ast.WalkContinue, nil
	})
	slices.SortFunc(links, func(a, b *wikiLink) int { return cmp.Compare(a.offset, b.offset) })
	var buf bytes.Buffer
	last := 0
	for _, link := range links {
		name, _, _ := strings.Cut(link.destination, "#")
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		start, ok := position(link.offset + strings.Index(link.literal, name))
		if !ok || start < last || start > len(raw) || !bytes.HasPrefix(raw[start:], []byte(name)) {
			return nil, fmt.Errorf("cannot locate wiki link %q in source", link.literal)
		}
		line, _ := index.lineCol(start)
		replacement, err := move(line, name)
		if err != nil {
			return nil, err
		}
		if replacement != name {
			buf.Write(raw[last:start])
			buf.WriteString(replacement)
			last = start + len(name)
		}
	}
	if last == 0 {
		return raw, nil
	}
	buf.Write(raw[last:])
	return buf.Bytes(), nil
}
