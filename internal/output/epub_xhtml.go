// epub_xhtml.go turns chapter HTML into well-formed XHTML for EPUB packaging.
//
// EPUB reading systems parse chapter documents with a strict XML parser: a
// single unquoted attribute value or unbalanced tag makes the whole book
// unopenable. Chapter HTML can contain arbitrary author-written raw HTML, so
// the conversion is done by parsing the fragment into a DOM and re-serializing
// it under XHTML rules, rather than by patching the markup with regexes.
package output

import (
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// epubScriptWarningOnce ensures the dropped-script warning is logged only once.
var epubScriptWarningOnce sync.Once

// epubElements are the HTML elements an EPUB content document may contain.
// Anything else an author writes as raw HTML (a misspelled tag, a custom
// element, a word in angle brackets) fails epubcheck, so it is unwrapped and
// only its content kept. Obsolete presentational elements are rewritten
// before this check (see rewriteObsoleteHTML) and <script> is dropped.
var epubElements = map[string]bool{
	"a": true, "abbr": true, "address": true, "area": true, "article": true,
	"aside": true, "audio": true, "b": true, "bdi": true, "bdo": true,
	"blockquote": true, "br": true, "button": true, "canvas": true,
	"caption": true, "cite": true, "code": true, "col": true, "colgroup": true,
	"data": true, "datalist": true, "dd": true, "del": true, "details": true,
	"dfn": true, "dialog": true, "div": true, "dl": true, "dt": true, "em": true,
	"embed": true, "fieldset": true, "figcaption": true, "figure": true,
	"footer": true, "form": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "header": true, "hgroup": true, "hr": true, "i": true,
	"iframe": true, "img": true, "input": true, "ins": true, "kbd": true,
	"label": true, "legend": true, "li": true, "link": true, "main": true,
	"map": true, "mark": true, "menu": true, "meta": true, "meter": true,
	"nav": true, "object": true, "ol": true, "optgroup": true, "option": true,
	"output": true, "p": true, "param": true, "picture": true, "pre": true,
	"progress": true, "q": true, "rp": true, "rt": true, "ruby": true, "s": true,
	"samp": true, "section": true, "select": true, "slot": true, "small": true,
	"source": true, "span": true, "strong": true, "style": true, "sub": true,
	"summary": true, "sup": true, "table": true, "tbody": true, "td": true,
	"template": true, "textarea": true, "tfoot": true, "th": true, "thead": true,
	"time": true, "tr": true, "track": true, "u": true, "ul": true, "var": true,
	"video": true, "wbr": true,
}

// epubUnwrappedWarned records the element names already reported as
// unwrapped, so a book that uses one throughout warns once.
var epubUnwrappedWarned sync.Map

// epubVoidElements are HTML elements that never have content and must be
// written as self-closing tags in XHTML.
var epubVoidElements = map[string]bool{
	"area": true, "base": true, "basefont": true, "br": true, "col": true,
	"embed": true, "frame": true, "hr": true, "img": true, "input": true,
	"isindex": true, "keygen": true, "link": true, "meta": true, "param": true,
	"source": true, "track": true, "wbr": true,
}

// epubBooleanAttrs are HTML attributes that may be written without a value.
// XHTML requires attr="attr" instead.
var epubBooleanAttrs = map[string]bool{
	"checked": true, "disabled": true, "selected": true, "readonly": true,
	"multiple": true, "autofocus": true, "autoplay": true, "controls": true,
	"loop": true, "muted": true, "open": true, "required": true,
	"reversed": true, "hidden": true, "defer": true, "async": true,
	"novalidate": true, "ismap": true, "nomodule": true, "default": true,
}

// xmlNamePattern matches names XML accepts for elements and attributes. Markup
// carrying framework syntax (`@click`, `:class`, `{{x}}`) is not representable
// in XML and is dropped rather than shipped in a broken document.
var xmlNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9._-]*(?::[A-Za-z_][A-Za-z0-9._-]*)?$`)

// normalizeHTMLForXHTML converts chapter HTML into well-formed XHTML.
//
// The fragment is parsed with a real HTML parser and re-serialized, which
// quotes attribute values, balances tags, self-closes void elements, resolves
// named entities that XML does not define (&nbsp; and friends), and drops
// markup XML cannot represent. Mermaid blocks are also switched to <pre> here
// because EPUB has no Mermaid runtime and readers collapse the whitespace of
// the <div> the site output uses.
func normalizeHTMLForXHTML(fragment string) (string, map[string]string) {
	if strings.TrimSpace(fragment) == "" {
		return fragment, nil
	}

	context := &html.Node{Type: html.ElementNode, DataAtom: atom.Body, Data: "body"}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), context)
	if err != nil {
		// Parsing an in-memory fragment has no failure mode in practice; if it
		// ever does, keep the original markup so no content is lost. The
		// well-formedness guard in Generate reports the resulting document.
		slog.Warn("Failed to parse chapter HTML for EPUB; writing it unchanged", slog.Any("error", err))
		return fragment, nil
	}

	var b strings.Builder
	for _, n := range nodes {
		rewriteMermaidBlocks(n)
		rewriteObsoleteHTML(n)
		rewriteNestedMathTokens(n)
	}
	renames := rewriteInvalidIDs(nodes)
	for _, n := range nodes {
		writeXHTMLNode(&b, n)
	}
	return b.String(), renames
}

// rewriteInvalidIDs replaces id values that XML cannot accept and repoints the
// fragments that referenced them.
//
// The XHTML content-document schema types @id as xsd:ID, i.e. an XML NCName, so
// the ids two everyday constructs produce are invalid: goldmark's footnotes
// ("fn:1", "fnref:1" — a colon is not allowed in an NCName) and any heading
// written "## 1. Install" (an id may not start with a digit). mdPress reported a
// clean build and the store that runs epubcheck on submission rejected the file.
func rewriteInvalidIDs(nodes []*html.Node) map[string]string {
	renamed := make(map[string]string)
	taken := make(map[string]bool)
	for _, n := range nodes {
		forEachElement(n, func(el *html.Node) {
			if id, ok := attrValue(el, "id"); ok {
				taken[id] = true
			}
		})
	}
	for _, n := range nodes {
		forEachElement(n, func(el *html.Node) {
			id, ok := attrValue(el, "id")
			if !ok || isValidXMLID(id) {
				return
			}
			replacement, seen := renamed[id]
			if !seen {
				replacement = uniqueXMLID(sanitizeXMLID(id), taken)
				renamed[id] = replacement
				taken[replacement] = true
			}
			setAttrValue(el, "id", replacement)
		})
	}
	if len(renamed) == 0 {
		return nil
	}
	for _, n := range nodes {
		forEachElement(n, func(el *html.Node) {
			href, ok := attrValue(el, "href")
			if !ok {
				return
			}
			fragment, local := strings.CutPrefix(href, "#")
			if !local {
				return
			}
			decoded, err := url.PathUnescape(fragment)
			if replacement, ok := renamed[decoded]; err == nil && ok {
				setAttrValue(el, "href", "#"+(&url.URL{Fragment: replacement}).EscapedFragment())
			}
		})
	}
	// Other chapters resolve their links against this document's actual IDs.
	return renamed
}

// sanitizeXMLID turns an arbitrary id into a valid XML NCName: characters XML
// does not accept in a name become "-", and a value that cannot start a name
// (a digit, a hyphen) gains an "id-" prefix.
func sanitizeXMLID(id string) string {
	var b strings.Builder
	for _, r := range id {
		if isXMLNameRune(r) {
			b.WriteRune(r)
			continue
		}
		b.WriteRune('-')
	}
	sanitized := b.String()
	if sanitized == "" {
		return "id"
	}
	if first := []rune(sanitized)[0]; !isXMLNameStartRune(first) {
		return "id-" + sanitized
	}
	return sanitized
}

// uniqueXMLID keeps a sanitized id from landing on an id the document already
// uses, which would swap one invalid document for a document with two elements
// sharing an ID.
func uniqueXMLID(id string, taken map[string]bool) string {
	if !taken[id] {
		return id
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d", id, n)
		if !taken[candidate] {
			return candidate
		}
	}
}

// isValidXMLID reports whether s is an XML NCName, the type the XHTML schema
// gives @id.
func isValidXMLID(s string) bool {
	for i, r := range s {
		if i == 0 {
			if !isXMLNameStartRune(r) {
				return false
			}
			continue
		}
		if !isXMLNameRune(r) {
			return false
		}
	}
	return s != ""
}

// isXMLNameStartRune implements XML 1.0 NameStartChar minus ":", which NCName
// excludes.
func isXMLNameStartRune(r rune) bool {
	switch {
	case r == '_':
		return true
	case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		return true
	case r >= 0xC0 && r <= 0xD6, r >= 0xD8 && r <= 0xF6, r >= 0xF8 && r <= 0x2FF:
		return true
	case r >= 0x370 && r <= 0x37D, r >= 0x37F && r <= 0x1FFF:
		return true
	case r >= 0x200C && r <= 0x200D, r >= 0x2070 && r <= 0x218F:
		return true
	case r >= 0x2C00 && r <= 0x2FEF, r >= 0x3001 && r <= 0xD7FF:
		return true
	case r >= 0xF900 && r <= 0xFDCF, r >= 0xFDF0 && r <= 0xFFFD:
		return true
	case r >= 0x10000 && r <= 0xEFFFF:
		return true
	default:
		return false
	}
}

// isXMLNameRune implements XML 1.0 NameChar minus ":".
func isXMLNameRune(r rune) bool {
	switch {
	case isXMLNameStartRune(r):
		return true
	case r == '-' || r == '.' || (r >= '0' && r <= '9'):
		return true
	case r == 0xB7, r >= 0x300 && r <= 0x36F, r >= 0x203F && r <= 0x2040:
		return true
	default:
		return false
	}
}

// forEachElement visits n and every element below it.
func forEachElement(n *html.Node, visit func(*html.Node)) {
	if n.Type == html.ElementNode {
		visit(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		forEachElement(c, visit)
	}
}

func attrValue(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func setAttrValue(n *html.Node, key, value string) {
	for i, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			n.Attr[i].Val = value
			return
		}
	}
}

// rewriteMermaidBlocks converts Mermaid containers into <pre> elements.
// Mermaid diagrams are rendered by a browser script that EPUB readers do not
// run, so the diagram source is what the reader sees; inside a <div> its line
// breaks collapse and it arrives as one unreadable paragraph.
func rewriteMermaidBlocks(n *html.Node) {
	if n.Type == html.ElementNode && n.Namespace == "" && n.Data == "div" && hasClass(n, "mermaid") {
		n.Data = "pre"
		n.DataAtom = atom.Pre
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		rewriteMermaidBlocks(c)
	}
}

// hasClass reports whether the element carries the given class name.
func hasClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Namespace != "" || !strings.EqualFold(a.Key, "class") {
			continue
		}
		for _, f := range strings.Fields(a.Val) {
			if f == class {
				return true
			}
		}
	}
	return false
}

func writeXHTMLNode(b *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		if parent := n.Parent; parent != nil && parent.Type == html.ElementNode &&
			parent.Namespace == "" && parent.Data == "style" {
			// CSS is wrapped in a CDATA section marked with CSS comments so it
			// survives both XML and HTML parsing intact.
			b.WriteString("/*<![CDATA[*/")
			b.WriteString(stripXMLInvalidChars(strings.ReplaceAll(n.Data, "]]>", "]] >")))
			b.WriteString("/*]]>*/")
			return
		}
		b.WriteString(escapeXHTMLText(n.Data))
	case html.CommentNode:
		// "--" cannot appear inside an XML comment.
		comment := strings.ReplaceAll(stripXMLInvalidChars(n.Data), "--", "- -")
		b.WriteString("<!--" + strings.TrimSuffix(comment, "-") + "-->")
	case html.ElementNode:
		writeXHTMLElement(b, n)
	case html.DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeXHTMLNode(b, c)
		}
	}
	// Doctype and raw nodes are dropped: wrapXHTML emits the document prolog.
}

func writeXHTMLElement(b *strings.Builder, n *html.Node) {
	name := n.Data
	if n.Namespace == "" {
		name = strings.ToLower(name)
	}

	// EPUB manifests must declare scripted documents, and no reading system is
	// required to run scripts, so an author's <script> is dead weight that only
	// risks rejection. Its content is never displayed either way.
	if n.Namespace == "" && name == "script" {
		epubScriptWarningOnce.Do(func() {
			slog.Warn("Removed <script> from ePub chapter: EPUB readers are not required to run scripts.")
		})
		return
	}

	if !xmlNamePattern.MatchString(name) {
		// Unrepresentable element: keep the children, drop the wrapper.
		writeXHTMLChildren(b, n)
		return
	}
	if n.Namespace == "" && !strings.Contains(name, ":") && !epubElements[name] {
		if _, warned := epubUnwrappedWarned.LoadOrStore(name, true); !warned {
			slog.Warn("Removed <"+name+"> tags from ePub chapter: not an XHTML element. Its content is kept.",
				slog.String("element", name))
		}
		writeXHTMLChildren(b, n)
		return
	}

	b.WriteString("<" + name)
	writeXHTMLAttrs(b, n)
	// Foreign content only validates with its namespace declared, and the HTML
	// parser records the namespace out-of-band rather than as an attribute.
	if n.Namespace != "" && n.Parent != nil && n.Parent.Namespace != n.Namespace && !hasAttr(n, "xmlns") {
		switch n.Namespace {
		case "svg":
			b.WriteString(` xmlns="http://www.w3.org/2000/svg"`)
		case "math":
			b.WriteString(` xmlns="http://www.w3.org/1998/Math/MathML"`)
		}
	}

	if n.FirstChild == nil && (epubVoidElements[name] || n.Namespace != "") {
		b.WriteString(" />")
		return
	}
	b.WriteString(">")
	writeXHTMLChildren(b, n)
	b.WriteString("</" + name + ">")
}

func writeXHTMLChildren(b *strings.Builder, n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeXHTMLNode(b, c)
	}
}

func writeXHTMLAttrs(b *strings.Builder, n *html.Node) {
	seen := make(map[string]bool, len(n.Attr))
	for _, a := range n.Attr {
		name := a.Key
		if a.Namespace != "" {
			name = a.Namespace + ":" + a.Key
		}
		if !xmlNamePattern.MatchString(name) {
			continue
		}
		// XML forbids repeating an attribute; HTML tolerates it.
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true

		value := a.Val
		if value == "" && epubBooleanAttrs[strings.ToLower(a.Key)] {
			value = strings.ToLower(a.Key)
		}
		fmt.Fprintf(b, " %s=\"%s\"", name, escapeXHTMLAttr(value))
	}
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return true
		}
	}
	return false
}

var (
	xhtmlTextEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	xhtmlAttrEscaper = strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;",
		"\n", "&#10;", "\r", "&#13;", "\t", "&#9;",
	)
)

func escapeXHTMLText(s string) string {
	return xhtmlTextEscaper.Replace(stripXMLInvalidChars(s))
}

func escapeXHTMLAttr(s string) string {
	return xhtmlAttrEscaper.Replace(stripXMLInvalidChars(s))
}

// stripXMLInvalidChars removes control characters that XML 1.0 does not allow
// in character data. They can reach here from a stray byte in a source file and
// would make the whole document unparseable.
func stripXMLInvalidChars(s string) string {
	if strings.IndexFunc(s, isXMLInvalidRune) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isXMLInvalidRune(r) {
			return -1
		}
		return r
	}, s)
}

func isXMLInvalidRune(r rune) bool {
	switch {
	case r == '\t' || r == '\n' || r == '\r':
		return false
	case r < 0x20:
		return true
	case r >= 0x7F && r <= 0x9F:
		// C1 controls; only valid in XML 1.1, which EPUB does not use.
		return true
	case r >= 0xD800 && r <= 0xDFFF:
		return true
	case r == 0xFFFE || r == 0xFFFF:
		return true
	default:
		return false
	}
}

// validateXHTML reports whether a generated document parses as XML. Strict
// reading systems refuse a book outright when one chapter is malformed, and a
// build that "succeeded" only to produce an unopenable file is worse than a
// build that fails, so this runs before the document is written to the archive.
func validateXHTML(name, document string) error {
	decoder := xml.NewDecoder(strings.NewReader(document))
	// Chapter documents legitimately reference no external DTD; entities other
	// than the five XML built-ins are already resolved by the serializer.
	decoder.Strict = true
	for {
		_, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s is not well-formed XML: %w", name, err)
		}
	}
}
