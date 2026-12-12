package output

import (
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// This file holds the ePub-only rewrites that keep a book valid against
// epubcheck, which bookstores run on submission: Markdown and raw HTML that
// browsers accept without complaint are not all valid EPUB 3 content
// documents.

// ---- MathML token elements wrapping markup --------------------------------

// mathTokenElements are the MathML token elements. Their content model is
// character data plus <mglyph> and <malignmark>; any other child element is a
// schema error.
var mathTokenElements = map[string]bool{"mi": true, "mn": true, "mo": true, "ms": true, "mtext": true}

// mrowAttrs are the attributes the MathML schema accepts on <mrow>. A token
// element turned into an <mrow> keeps only these; operator attributes such as
// stretchy or lspace are not allowed on it.
var mrowAttrs = map[string]bool{
	"id": true, "class": true, "style": true, "xref": true, "href": true,
	"mathcolor": true, "mathbackground": true, "dir": true,
}

// mathMLElements are the MathML presentation element names, used to tell a
// MathML child the HTML parser misfiled as HTML from real HTML content.
var mathMLElements = map[string]bool{
	"mi": true, "mn": true, "mo": true, "ms": true, "mtext": true, "mspace": true,
	"mglyph": true, "malignmark": true, "mrow": true, "mfrac": true, "msqrt": true,
	"mroot": true, "mstyle": true, "merror": true, "mpadded": true, "mphantom": true,
	"mfenced": true, "menclose": true, "msub": true, "msup": true, "msubsup": true,
	"munder": true, "mover": true, "munderover": true, "mmultiscripts": true,
	"mprescripts": true, "none": true, "mtable": true, "mtr": true, "mlabeledtr": true,
	"mtd": true, "mstack": true, "mlongdiv": true, "msgroup": true, "msrow": true,
	"mscarries": true, "mscarry": true, "msline": true, "maction": true,
	"semantics": true, "annotation": true, "annotation-xml": true,
}

// rewriteNestedMathTokens turns a MathML token element that wraps other MathML
// elements into an <mrow>.
//
// KaTeX's \mathrel, \mathbin and friends wrap a compound body in the token
// element of the target class, so \overset{d}{=} comes out as
// <mo><mover><mo><mo>=</mo></mo><mi>d</mi></mover></mo>. Browsers render it,
// but the EPUB schema rejects every such formula (RSC-005) and the book cannot
// be fixed from the Markdown side. An <mrow> groups the same children the way
// the token was meant to.
//
// A token element is an HTML integration point, so the HTML parser files the
// elements inside it as HTML; they are moved back into MathML first, or the
// nested tokens would go unseen.
func rewriteNestedMathTokens(n *html.Node) {
	if isMathToken(n) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			adoptIntoMathML(c)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		rewriteNestedMathTokens(c)
	}
	if !isMathToken(n) || !wrapsMathElement(n) {
		return
	}
	n.Data = "mrow"
	kept := n.Attr[:0]
	for _, a := range n.Attr {
		if a.Namespace == "" && mrowAttrs[strings.ToLower(a.Key)] {
			kept = append(kept, a)
		}
	}
	n.Attr = kept
}

func isMathToken(n *html.Node) bool {
	return n.Type == html.ElementNode && n.Namespace == "math" && mathTokenElements[n.Data]
}

// adoptIntoMathML moves a misfiled MathML element and its MathML descendants
// back into the MathML namespace. Real HTML content is left where it is.
func adoptIntoMathML(n *html.Node) {
	if n.Type != html.ElementNode || n.Namespace != "" || !mathMLElements[n.Data] {
		return
	}
	n.Namespace = "math"
	n.DataAtom = 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		adoptIntoMathML(c)
	}
}

// wrapsMathElement reports whether n has a MathML child element other than
// the <mglyph> and <malignmark> a token element may hold.
func wrapsMathElement(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Namespace == "math" && c.Data != "mglyph" && c.Data != "malignmark" {
			return true
		}
	}
	return false
}

// ---- Obsolete presentational HTML ----------------------------------------

// rewriteObsoleteHTML replaces presentational elements and attributes that the
// HTML standard marks obsolete with the equivalent CSS. Authors use them all
// the time in Markdown — <div align="center">, <img align="right">,
// <td valign="top">, <font color> — and the site and PDF render them, but the
// XHTML content-document schema rejects them (RSC-005), so a book that builds
// cleanly was refused by every store that validates on upload.
func rewriteObsoleteHTML(n *html.Node) {
	if n.Type == html.ElementNode && n.Namespace == "" {
		rewriteObsoleteElement(n)
		rewriteObsoleteAttrs(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		rewriteObsoleteHTML(c)
	}
}

// obsoleteElementStyles maps obsolete elements to a conforming element and
// the style that reproduces their rendering.
var obsoleteElementStyles = map[string]struct {
	tag   string
	style string
}{
	"center":  {"div", "text-align: center"},
	"big":     {"span", "font-size: larger"},
	"tt":      {"code", ""},
	"strike":  {"s", ""},
	"acronym": {"abbr", ""},
	"blink":   {"span", ""},
	"marquee": {"span", ""},
	"nobr":    {"span", "white-space: nowrap"},
	"font":    {"span", ""}, // color/face/size become styles below
}

func rewriteObsoleteElement(n *html.Node) {
	repl, ok := obsoleteElementStyles[strings.ToLower(n.Data)]
	if !ok {
		return
	}
	if strings.EqualFold(n.Data, "font") {
		var styles []string
		if v, ok := attrValue(n, "color"); ok && cssSafe(v) {
			styles = append(styles, "color: "+v)
		}
		if v, ok := attrValue(n, "face"); ok && cssSafe(v) {
			styles = append(styles, "font-family: "+v)
		}
		if v, ok := attrValue(n, "size"); ok {
			if size := fontSizeCSS(v); size != "" {
				styles = append(styles, "font-size: "+size)
			}
		}
		removeAttrs(n, "color", "face", "size")
		prependStyle(n, strings.Join(styles, "; "))
	}
	n.Data = repl.tag
	n.DataAtom = atom.Lookup([]byte(repl.tag))
	prependStyle(n, repl.style)
}

// fontSizeCSS maps <font size> (1–7, or relative +n/-n against the default 3)
// to the CSS keywords browsers use for it.
func fontSizeCSS(v string) string {
	v = strings.TrimSpace(v)
	n, err := strconv.Atoi(strings.TrimPrefix(v, "+"))
	if err != nil {
		return ""
	}
	if strings.HasPrefix(v, "+") || strings.HasPrefix(v, "-") {
		n += 3
	}
	keywords := []string{"x-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large"}
	if n < 1 {
		n = 1
	}
	if n > 7 {
		n = 7
	}
	return keywords[n]
}

// alignedBoxElements float or center as a box when aligned, rather than
// aligning their text.
var alignedBoxElements = map[string]bool{"img": true, "table": true, "iframe": true, "object": true, "embed": true}

// sizeAttrElements may not carry width/height at all (the attribute is
// obsolete there), so any value becomes CSS.
var sizeAttrElements = map[string]bool{"table": true, "td": true, "th": true, "col": true, "colgroup": true, "hr": true, "pre": true, "div": true, "p": true, "tr": true}

// integerSizeElements accept width/height only as a non-negative integer
// (pixels); "50%" or "20px" is invalid there and becomes CSS.
var integerSizeElements = map[string]bool{"img": true, "video": true, "canvas": true, "iframe": true, "embed": true, "object": true, "source": true, "input": true}

// droppedObsoleteAttrs have no useful CSS equivalent in a reflowable book, or
// only duplicate information the reader never sees.
var droppedObsoleteAttrs = map[string]map[string]bool{
	"*":     {"background": true, "clear": true, "char": true, "charoff": true, "rev": true, "charset": true, "longdesc": true, "frameborder": true, "scrolling": true, "marginheight": true, "marginwidth": true, "noshade": true, "compact": true, "summary": true, "axis": true, "language": true, "datapagesize": true},
	"td":    {"abbr": true, "scope": true},
	"img":   {"name": true},
	"hr":    {"size": true, "color": true},
	"table": {"cellpadding": true, "frame": true, "rules": true},
}

func rewriteObsoleteAttrs(n *html.Node) {
	tag := strings.ToLower(n.Data)
	var styles []string
	var drop []string

	for _, a := range n.Attr {
		if a.Namespace != "" {
			continue
		}
		key := strings.ToLower(a.Key)
		val := strings.TrimSpace(a.Val)
		switch {
		case key == "align" && tag != "svg":
			drop = append(drop, a.Key)
			switch v := strings.ToLower(val); {
			case alignedBoxElements[tag] && (v == "left" || v == "right"):
				styles = append(styles, "float: "+v)
			case alignedBoxElements[tag] && (v == "center" || v == "middle"):
				if tag == "img" {
					styles = append(styles, "vertical-align: middle")
				} else {
					styles = append(styles, "margin-left: auto; margin-right: auto")
				}
			case alignedBoxElements[tag] && (v == "top" || v == "bottom"):
				styles = append(styles, "vertical-align: "+v)
			case v == "left" || v == "right" || v == "center" || v == "justify":
				styles = append(styles, "text-align: "+v)
			}
		case key == "valign":
			drop = append(drop, a.Key)
			if v := strings.ToLower(val); v == "top" || v == "middle" || v == "bottom" || v == "baseline" {
				styles = append(styles, "vertical-align: "+v)
			}
		case key == "bgcolor":
			drop = append(drop, a.Key)
			if cssSafe(val) {
				styles = append(styles, "background-color: "+val)
			}
		case key == "nowrap":
			drop = append(drop, a.Key)
			styles = append(styles, "white-space: nowrap")
		case key == "hspace" || key == "vspace":
			drop = append(drop, a.Key)
			if px, err := strconv.Atoi(val); err == nil && px >= 0 {
				if key == "hspace" {
					styles = append(styles, fmt.Sprintf("margin-left: %dpx; margin-right: %dpx", px, px))
				} else {
					styles = append(styles, fmt.Sprintf("margin-top: %dpx; margin-bottom: %dpx", px, px))
				}
			}
		case key == "border" && (tag == "img" || tag == "table" || tag == "object"):
			drop = append(drop, a.Key)
			if px, err := strconv.Atoi(strings.TrimSuffix(val, "px")); err == nil && px > 0 {
				styles = append(styles, fmt.Sprintf("border: %dpx solid", px))
			} else if val != "" && err != nil {
				styles = append(styles, "border: 1px solid")
			}
		case key == "cellspacing" && tag == "table":
			drop = append(drop, a.Key)
			if val == "0" {
				styles = append(styles, "border-collapse: collapse")
			}
		case (key == "width" || key == "height") && sizeAttrElements[tag]:
			drop = append(drop, a.Key)
			if css := cssLength(val); css != "" {
				styles = append(styles, key+": "+css)
			}
		case (key == "width" || key == "height") && integerSizeElements[tag] && !isNonNegativeInt(val):
			drop = append(drop, a.Key)
			if css := cssLength(val); css != "" {
				styles = append(styles, key+": "+css)
			}
		case key == "type" && tag == "ul":
			drop = append(drop, a.Key)
			if v := strings.ToLower(val); v == "disc" || v == "circle" || v == "square" || v == "none" {
				styles = append(styles, "list-style-type: "+v)
			}
		case key == "name" && tag == "a":
			// <a name> was the pre-HTML5 anchor. Keep the target alive as an id.
			drop = append(drop, a.Key)
			if _, hasID := attrValue(n, "id"); !hasID && val != "" {
				putAttr(n, "id", val)
			}
		case droppedObsoleteAttrs["*"][key] || droppedObsoleteAttrs[tag][key]:
			drop = append(drop, a.Key)
		}
	}
	if len(drop) == 0 {
		return
	}
	removeAttrs(n, drop...)
	prependStyle(n, strings.Join(styles, "; "))
}

// cssSafe reports whether an attribute value can be pasted into a declaration
// without ending it or opening a new one.
func cssSafe(v string) bool {
	return v != "" && !strings.ContainsAny(v, ";{}<>\\\"") && !strings.Contains(strings.ToLower(v), "url(")
}

// cssLength turns an HTML length ("40", "40px", "50%") into CSS.
func cssLength(v string) string {
	v = strings.TrimSpace(v)
	if isNonNegativeInt(v) {
		return v + "px"
	}
	if strings.HasSuffix(v, "%") || strings.HasSuffix(v, "px") || strings.HasSuffix(v, "em") {
		if _, err := strconv.ParseFloat(strings.TrimRight(v, "%pxem"), 64); err == nil {
			return v
		}
	}
	return ""
}

func isNonNegativeInt(v string) bool {
	if v == "" {
		return false
	}
	for _, r := range v {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func removeAttrs(n *html.Node, keys ...string) {
	kept := n.Attr[:0]
	for _, a := range n.Attr {
		remove := false
		for _, k := range keys {
			if a.Namespace == "" && strings.EqualFold(a.Key, k) {
				remove = true
				break
			}
		}
		if !remove {
			kept = append(kept, a)
		}
	}
	n.Attr = kept
}

// prependStyle puts declarations ahead of any author style, so the author's
// own inline CSS still wins where the two overlap.
func prependStyle(n *html.Node, decls string) {
	decls = strings.TrimSpace(decls)
	if decls == "" {
		return
	}
	if existing, ok := attrValue(n, "style"); ok && strings.TrimSpace(existing) != "" {
		putAttr(n, "style", decls+"; "+existing)
		return
	}
	putAttr(n, "style", decls)
}

// putAttr sets key on n, adding the attribute when it is missing
// (setAttrValue only updates an attribute that already exists).
func putAttr(n *html.Node, key, value string) {
	if _, ok := attrValue(n, key); ok {
		setAttrValue(n, key, value)
		return
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: value})
}

// ---- Remote images that could not be packaged ----------------------------

var epubImgTagPattern = regexp.MustCompile(`(?is)<img\b[^>]*>`)
var epubImgAttrPattern = regexp.MustCompile(`(?is)\s(src|alt)\s*=\s*(?:"([^"]*)"|'([^']*)')`)

// degradeFailedRemoteImages replaces each <img> whose remote source could not
// be downloaded with a link to it. EPUB 3 requires images to live inside the
// container — a remote <img> is an epubcheck error (RSC-006) even when the
// manifest declares remote-resources — so keeping the original tag made the
// whole book unpublishable over one dead hotlink. A link keeps the reference
// and its description, and is allowed to point off the network.
func degradeFailedRemoteImages(htmlContent string, failed map[string]bool) string {
	if len(failed) == 0 {
		return htmlContent
	}
	return epubImgTagPattern.ReplaceAllStringFunc(htmlContent, func(tag string) string {
		var src, alt string
		for _, m := range epubImgAttrPattern.FindAllStringSubmatch(tag, -1) {
			val := m[2] + m[3]
			switch strings.ToLower(m[1]) {
			case "src":
				src = val
			case "alt":
				alt = val
			}
		}
		if !failed[html.UnescapeString(src)] && !failed[src] {
			return tag
		}
		text := strings.TrimSpace(alt)
		if text == "" {
			text = src
		}
		return `<a class="missing-image" href="` + src + `">` + text + `</a>`
	})
}

// ---- Fragments that point at nothing -------------------------------------

var epubIDPattern = regexp.MustCompile(`id="([^"]*)"`)
var epubFragmentHrefPattern = regexp.MustCompile(`href="([^"#:]*)#([^"]*)"`)

// Check the boundary separately so the regex engine can jump straight to
// literal id=" and href=" prefixes without accepting data-id or xlink:href.
func isEPUBAttribute(doc string, start int) bool {
	return start > 0 && strings.IndexByte(" \t\n\r\f", doc[start-1]) >= 0
}

// repairDanglingFragments rewrites links whose #fragment does not exist in
// the target document to point at the document itself. A chapter's leading
// heading is replaced by the book's own chapter title, so a link written as
// [intro](README.md#introduction) names an id the ePub does not carry, and
// epubcheck rejects the book (RSC-012). Landing at the top of the right
// chapter is what the reader wanted in almost every such case.
//
// docs maps each document's archive name (relative to OEBPS) to its XHTML.
func repairDanglingFragments(docs map[string]string, renamedIDs map[string]map[string]string) map[string]string {
	ids := make(map[string]map[string]bool, len(docs))
	for name, doc := range docs {
		set := make(map[string]bool)
		for _, m := range epubIDPattern.FindAllStringSubmatchIndex(doc, -1) {
			if isEPUBAttribute(doc, m[0]) {
				set[html.UnescapeString(doc[m[2]:m[3]])] = true
			}
		}
		ids[name] = set
	}
	out := make(map[string]string, len(docs))
	for name, doc := range docs {
		var buf strings.Builder
		last := 0
		for _, m := range epubFragmentHrefPattern.FindAllStringSubmatchIndex(doc, -1) {
			if !isEPUBAttribute(doc, m[0]) {
				continue
			}
			path, frag := doc[m[2]:m[3]], doc[m[4]:m[5]]
			target := name
			if path != "" {
				unescaped, err := url.PathUnescape(html.UnescapeString(path))
				if err != nil {
					continue
				}
				target = unescaped
			}
			set, known := ids[target]
			if !known {
				continue // not a chapter document (an asset, say): leave it
			}
			fragment := html.UnescapeString(frag)
			if unescaped, err := url.PathUnescape(fragment); err == nil {
				fragment = unescaped
			}
			var replacement string
			if id, ok := renamedIDs[target][fragment]; ok {
				replacement = path + "#" + (&url.URL{Fragment: id}).EscapedFragment()
			} else if fragment == "" || set[fragment] {
				continue
			} else {
				slog.Debug("ePub link target not found; linking to the chapter instead",
					slog.String("from", name), slog.String("to", target), slog.String("fragment", fragment))
				replacement = epubHref(target)
			}
			buf.WriteString(doc[last : m[0]-1])
			buf.WriteString(` href="` + replacement + `"`)
			last = m[1]
		}
		if last != 0 {
			buf.WriteString(doc[last:])
			doc = buf.String()
		}
		out[name] = doc
	}
	return out
}

// ---- Remote embeds and media ---------------------------------------------

// epubRemoteMediaTypes are the core media types EPUB 3 lets a book reference
// remotely (audio and video only; every other resource must be packaged).
var epubRemoteMediaTypes = map[string]string{
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/mp4", ".oga": "audio/ogg", ".ogg": "audio/ogg", ".opus": "audio/opus",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".ogv": "video/ogg",
}

var (
	epubRemoteFramePattern = regexp.MustCompile(`(?is)<(iframe|embed|object)\b([^>]*)>(?:(.*?)</(?:iframe|object)>)?`)
	epubRemoteMediaPattern = regexp.MustCompile(`(?is)<(video|audio)\b[^>]*>.*?</(?:video|audio)>|<(video|audio)\b[^>]*/>`)
	epubRemoteSrcAttr      = regexp.MustCompile(`(?is)\s(?:src|data)\s*=\s*["'](https?://[^"']+)["']`)
	epubTitleAttr          = regexp.MustCompile(`(?is)\stitle\s*=\s*["']([^"']*)["']`)
)

// remoteMediaType returns the EPUB core media type of a remote audio/video
// URL, or "" when it is not one a book may reference remotely.
func remoteMediaType(rawURL string) string {
	u, err := url.Parse(html.UnescapeString(rawURL))
	if err != nil {
		return ""
	}
	return epubRemoteMediaTypes[strings.ToLower(pathExt(u.Path))]
}

func pathExt(p string) string {
	if i := strings.LastIndexByte(p, '.'); i >= 0 && !strings.Contains(p[i:], "/") {
		return p[i:]
	}
	return ""
}

// degradeRemoteEmbeds replaces what EPUB cannot reference over the network
// with a link to it: a remote <iframe>, <embed> or <object> (a video player
// page, a map, a sandbox) and remote <audio>/<video> in a format that is not
// an EPUB core media type. Remote audio and video in a core format stay, and
// are declared in the manifest by remoteMediaItems.
func degradeRemoteEmbeds(htmlContent string) string {
	htmlContent = epubRemoteFramePattern.ReplaceAllStringFunc(htmlContent, func(tag string) string {
		m := epubRemoteSrcAttr.FindStringSubmatch(tag)
		if m == nil {
			return tag
		}
		return remoteLink(m[1], firstSubmatch(epubTitleAttr, tag))
	})
	return epubRemoteMediaPattern.ReplaceAllStringFunc(htmlContent, func(block string) string {
		srcs := epubRemoteSrcAttr.FindAllStringSubmatch(block, -1)
		if len(srcs) == 0 {
			return block
		}
		for _, s := range srcs {
			if remoteMediaType(s[1]) == "" {
				return remoteLink(srcs[0][1], firstSubmatch(epubTitleAttr, block))
			}
		}
		return block
	})
}

func remoteLink(href, title string) string {
	text := strings.TrimSpace(title)
	if text == "" {
		text = href
	}
	return `<a class="remote-media" href="` + href + `">` + text + `</a>`
}

func firstSubmatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// remoteMediaItem is one remote audio/video resource the manifest declares.
type remoteMediaItem struct {
	href      string // as written in the chapter (HTML-escaped)
	mediaType string
}

// remoteMediaItems lists the remote audio and video the chapters reference.
// EPUB 3 allows them, but only as manifest items with their absolute URL;
// an undeclared one is an epubcheck error (RSC-008).
func remoteMediaItems(chapters []EpubChapter) []remoteMediaItem {
	seen := make(map[string]bool)
	var items []remoteMediaItem
	for _, ch := range chapters {
		for _, block := range epubRemoteMediaPattern.FindAllString(ch.HTML, -1) {
			for _, m := range epubRemoteSrcAttr.FindAllStringSubmatch(block, -1) {
				href := html.UnescapeString(m[1])
				if seen[href] {
					continue
				}
				if mt := remoteMediaType(href); mt != "" {
					seen[href] = true
					items = append(items, remoteMediaItem{href: href, mediaType: mt})
				}
			}
		}
	}
	return items
}
