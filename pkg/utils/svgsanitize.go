package utils

import (
	"errors"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ErrNoSVGElement is returned by SanitizeSVG when the markup contains no <svg>
// element to keep.
var ErrNoSVGElement = errors.New("no <svg> element found")

// svgAllowedElements is the allowlist of SVG elements that survive
// sanitization, keyed by lower-cased local name. Anything else — <script>,
// <foreignObject>, <iframe>, animation elements that can rewrite attributes
// after the fact (<animate>, <set>), unknown or HTML-namespace elements — is
// dropped together with its whole subtree.
var svgAllowedElements = map[string]bool{
	"svg": true, "g": true, "defs": true, "symbol": true, "use": true,
	"title": true, "desc": true, "switch": true, "view": true, "a": true,
	"path": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true, "image": true,
	"text": true, "tspan": true, "textpath": true,
	"lineargradient": true, "radialgradient": true, "stop": true,
	"pattern": true, "clippath": true, "mask": true, "marker": true,
	"style":  true,
	"filter": true, "feblend": true, "fecolormatrix": true,
	"fecomponenttransfer": true, "fecomposite": true, "feconvolvematrix": true,
	"fediffuselighting": true, "fedisplacementmap": true, "fedistantlight": true,
	"fedropshadow": true, "feflood": true, "fefunca": true, "fefuncb": true,
	"fefuncg": true, "fefuncr": true, "fegaussianblur": true, "feimage": true,
	"femerge": true, "femergenode": true, "femorphology": true, "feoffset": true,
	"fepointlight": true, "fespecularlighting": true, "fespotlight": true,
	"fetile": true, "feturbulence": true,
}

// svgAttrNamePattern restricts attribute names to the XML name characters SVG
// actually uses. The HTML tokenizer accepts names containing quotes or '<',
// and html.Render writes keys verbatim, so a name outside this set could break
// out of the tag on output.
var svgAttrNamePattern = regexp.MustCompile(`^[A-Za-z_][-A-Za-z0-9_.]*(:[A-Za-z_][-A-Za-z0-9_.]*)?$`)

// svgCSSDangerPatterns are CSS constructs that either execute script in some
// engine or pull in external resources from inlined markup.
var svgCSSDangerPatterns = []string{
	"@import", "javascript:", "vbscript:", "expression(", "-moz-binding",
	"behavior:", "data:text/html",
	// These take a URL as a plain string, so the url() rule below never sees it.
	"image-set(", "src(",
}

// SanitizeSVG returns the first <svg> element of markup with everything that
// can execute script or load third-party content removed. It is intended for
// SVG that will be inlined into an HTML document, where — unlike an SVG loaded
// through <img> — any script, event handler or javascript: link runs with the
// page's privileges.
//
// The markup is parsed with the same HTML5 parser rules a browser applies to
// inline SVG, so the sanitizer sees exactly the tree the browser would build
// (no regex/parser differential). Elements are filtered against an allowlist;
// attributes lose event handlers (on*), script-bearing values, external <use>
// references and non-fragment URL references; <style> blocks containing
// @import or script URLs are dropped.
func SanitizeSVG(markup string) (string, error) {
	root, err := SanitizeSVGTree(markup)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := html.Render(&b, root); err != nil {
		return "", err
	}
	return b.String(), nil
}

// SanitizeSVGTree parses markup and returns the sanitized, detached root <svg>
// node.
func SanitizeSVGTree(markup string) (*html.Node, error) {
	context := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(markup), context)
	if err != nil {
		return nil, err
	}
	var root *html.Node
	for _, n := range nodes {
		if root = findSVGRoot(n); root != nil {
			break
		}
	}
	if root == nil {
		return nil, ErrNoSVGElement
	}
	if root.Parent != nil {
		root.Parent.RemoveChild(root)
	}
	sanitizeSVGElement(root)
	return root, nil
}

func findSVGRoot(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && n.Namespace == "svg" && n.Data == "svg" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findSVGRoot(c); found != nil {
			return found
		}
	}
	return nil
}

// sanitizeSVGElement filters n's attributes and recursively removes
// disallowed children.
func sanitizeSVGElement(n *html.Node) {
	name := strings.ToLower(n.Data)
	kept := n.Attr[:0]
	for _, a := range n.Attr {
		if svgAttrAllowed(name, a) {
			kept = append(kept, a)
		}
	}
	n.Attr = kept

	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch {
		case c.Type == html.TextNode:
			// Text is escaped on render; keep it.
		case c.Type == html.ElementNode && svgElementAllowed(c):
			sanitizeSVGElement(c)
		default:
			n.RemoveChild(c)
		}
		c = next
	}
}

func svgElementAllowed(n *html.Node) bool {
	if n.Namespace != "svg" {
		// HTML-namespace elements only appear inside integration points
		// (<title>, <desc>, <foreignObject>) and are never needed for drawing.
		return false
	}
	name := strings.ToLower(n.Data)
	if !svgAllowedElements[name] {
		return false
	}
	if name == "style" {
		return svgCSSSafe(textContent(n))
	}
	return true
}

func svgAttrAllowed(element string, a html.Attribute) bool {
	key := strings.ToLower(a.Key)
	if !svgAttrNamePattern.MatchString(a.Key) || (a.Namespace != "" && !svgAttrNamePattern.MatchString(a.Namespace)) {
		return false
	}
	if strings.HasPrefix(key, "on") {
		return false
	}
	if key == "href" {
		return svgHrefAllowed(element, a.Val)
	}
	// Presentation attributes are CSS too, escapes included: "\75 rl(" is url(.
	if css := normalizeCSS(a.Val); key == "style" || strings.Contains(css, "url(") {
		return svgCSSSafe(a.Val)
	}
	return !hasScriptScheme(normalizeURLish(a.Val))
}

// svgHrefAllowed applies per-element rules to href / xlink:href.
func svgHrefAllowed(element, val string) bool {
	v := normalizeURLish(val)
	if strings.HasPrefix(v, "#") {
		return true
	}
	switch element {
	case "a":
		return !hasScriptScheme(v) && !strings.HasPrefix(v, "data:")
	case "image":
		if strings.HasPrefix(v, "data:") {
			return strings.HasPrefix(v, "data:image/")
		}
		// A relative path stays with the book; anything naming a host or a
		// scheme would make the reader's browser fetch a third-party URL.
		return !strings.HasPrefix(v, "//") && !cssSchemePattern.MatchString(v)
	default:
		// <use>, <textPath>, gradients, patterns, filters and <feImage> may only
		// reference fragments inside this document; an external <use> can pull
		// in a whole foreign document's worth of markup.
		return false
	}
}

// svgCSSURLsSafe reports whether every url(...) reference in an already
// normalized value points at a fragment in this document.
func svgCSSURLsSafe(norm string) bool {
	for rest := norm; ; {
		i := strings.Index(rest, "url(")
		if i < 0 {
			return true
		}
		rest = strings.TrimLeft(rest[i+len("url("):], `"'`)
		if !strings.HasPrefix(rest, "#") {
			return false
		}
	}
}

func svgCSSSafe(css string) bool {
	norm := normalizeCSS(css)
	for _, p := range svgCSSDangerPatterns {
		if strings.Contains(norm, p) {
			return false
		}
	}
	return svgCSSURLsSafe(norm)
}

func hasScriptScheme(norm string) bool {
	return strings.Contains(norm, "javascript:") || strings.Contains(norm, "vbscript:") ||
		strings.Contains(norm, "data:text/html")
}

// normalizeURLish lower-cases s and removes whitespace, control characters and
// backslashes, defeating "java\tscript:" style obfuscation for the substring
// checks above. CSS values go through normalizeCSS, which decodes escapes
// first.
func normalizeURLish(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if r <= ' ' || r == 0x7f || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}
