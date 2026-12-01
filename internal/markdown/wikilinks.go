package markdown

import (
	"bytes"
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// WithWikiLinks recognizes Obsidian-style links in the local folder reader.
func WithWikiLinks() ParserOption {
	return func(p *Parser) { p.wikiLinks = true }
}

type wikiLink struct {
	ast.BaseInline
	destination string
	label       string
	literal     string
	embed       bool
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
	line, _ := reader.PeekLine()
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
	return &wikiLink{destination: link, label: label, literal: string(line[:end+2]), embed: embed}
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
	if n.embed {
		return true
	}
	for parent := n.Parent(); parent != nil; parent = parent.Parent() {
		if parent.Kind() == ast.KindLink || parent.Kind() == ast.KindImage {
			return true
		}
	}
	return false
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
