package plantuml

import (
	"errors"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/yeasy/mdpress/pkg/utils"
)

// finishSVG turns renderer output into markup that is safe and well-behaved
// when inlined into a page next to other diagrams:
//
//   - it is sanitized with the shared allowlist sanitizer, so script, event
//     handlers and external references from a compromised renderer, server or
//     cache entry never reach the book;
//   - every id (and every #fragment reference to one) is prefixed with a
//     per-diagram namespace, because a PDF or single-page HTML book inlines
//     all diagrams into one document, where PlantUML's filter, gradient and
//     marker ids from different diagrams would otherwise collide and one
//     diagram would draw with another's definitions;
//   - the root keeps its natural width but may shrink to fit the page
//     (max-width:100%; height:auto), and is centered.
func finishSVG(raw, key string) (string, error) {
	clean, err := utils.SanitizeSVG(raw)
	if err != nil {
		if errors.Is(err, utils.ErrNoSVGElement) {
			return "", errors.New("renderer output is not an SVG image")
		}
		return "", err
	}
	ctx := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(clean), ctx)
	if err != nil || len(nodes) == 0 {
		return "", errors.New("renderer output is not an SVG image")
	}
	var root *html.Node
	for _, n := range nodes {
		if n.Type == html.ElementNode && n.Namespace == "svg" && n.Data == "svg" {
			root = n
			break
		}
	}
	if root == nil {
		return "", errors.New("renderer output is not an SVG image")
	}
	prefix := "pu" + key[:10] + "-"
	namespaceIDs(root, prefix)
	makeResponsive(root)

	var b strings.Builder
	if err := html.Render(&b, root); err != nil {
		return "", err
	}
	return b.String(), nil
}

// namespaceIDs prefixes id attributes and the local references to them
// (href="#x", xlink:href="#x", url(#x) in attributes and <style> text).
func namespaceIDs(n *html.Node, prefix string) {
	if n.Type == html.TextNode && n.Parent != nil && n.Parent.Data == "style" {
		n.Data = prefixURLRefs(n.Data, prefix)
		return
	}
	if n.Type == html.ElementNode {
		for i := range n.Attr {
			a := &n.Attr[i]
			switch {
			case a.Key == "id" && a.Namespace == "":
				a.Val = prefix + a.Val
			case a.Key == "href" && strings.HasPrefix(a.Val, "#"):
				a.Val = "#" + prefix + a.Val[1:]
			default:
				if strings.Contains(a.Val, "url(#") {
					a.Val = prefixURLRefs(a.Val, prefix)
				}
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		namespaceIDs(c, prefix)
	}
}

func prefixURLRefs(s, prefix string) string {
	return strings.ReplaceAll(s, "url(#", "url(#"+prefix)
}

// makeResponsive rewrites the root element's inline style: PlantUML pins it
// to a fixed width and height, which overflows a PDF page or a phone screen.
// The width attribute still gives the natural size; the viewBox keeps the
// aspect ratio when the width shrinks.
func makeResponsive(root *html.Node) {
	decls := []string{"display:block", "margin:0 auto", "max-width:100%", "height:auto"}
	styleIdx := -1
	for i, a := range root.Attr {
		if a.Key == "style" && a.Namespace == "" {
			styleIdx = i
			for d := range strings.SplitSeq(a.Val, ";") {
				name, _, _ := strings.Cut(d, ":")
				switch strings.ToLower(strings.TrimSpace(name)) {
				case "", "width", "height", "max-width", "display", "margin":
					continue
				}
				decls = append(decls, strings.TrimSpace(d))
			}
		}
	}
	style := strings.Join(decls, ";") + ";"
	if styleIdx >= 0 {
		root.Attr[styleIdx].Val = style
	} else {
		root.Attr = append(root.Attr, html.Attribute{Key: "style", Val: style})
	}
}
