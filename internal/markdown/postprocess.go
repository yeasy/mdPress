// postprocess.go performs post-processing on HTML emitted by goldmark.
// Includes: GFM Alert conversion ([!NOTE] etc.) and Mermaid code block conversion.
package markdown

import (
	htmlpkg "html"
	"regexp"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
)

// alertTypes maps GFM Alert type names to their label and icon.
//
// Colors deliberately live in the stylesheets, not here. They used to be
// written as inline style= attributes, which no rule could override, so
// callouts kept their light background in dark mode and became unreadable.
// Each output format now styles .alert-<type> in its own CSS, where a dark
// override can win.
var alertTypes = map[string]alertStyle{
	"NOTE":      {icon: "ℹ️", label: "Note"},
	"TIP":       {icon: "💡", label: "Tip"},
	"IMPORTANT": {icon: "🔔", label: "Important"},
	"WARNING":   {icon: "⚠️", label: "Warning"},
	"CAUTION":   {icon: "🔴", label: "Caution"},
}

type alertStyle struct {
	icon, label string
}

// alertPattern matches the [!TYPE] marker inside a blockquote.
// goldmark renders "> [!NOTE]" as "<blockquote>\n<p>[!NOTE]...".
var alertPattern = regexp.MustCompile(
	`<blockquote>\s*<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]`)

// postProcess applies all post-processing transforms to goldmark-rendered HTML.
func postProcess(html string) string {
	return postProcessWithDiagrams(html, true)
}

func postProcessWithDiagrams(html string, renderDiagrams bool) string {
	html = processAlerts(html)
	if renderDiagrams {
		html = processMermaid(html)
	}
	html = processMathFences(html)
	html = stripChromaPreStyle(html)
	html = addLazyLoading(html)
	html = processCaptions(html)
	return html
}

// captionPattern matches <p> tags whose text starts with common figure/table
// caption patterns: "图 X", "表 X", "Figure X", "Table X". A caption is often
// written in italics or bold, so the label may sit inside that markup.
var captionPattern = regexp.MustCompile(
	`<p( data-mdpress-inline="[a-f0-9:]+")?>((?:<(?:em|strong)>){0,2}(?:图|表|Figure|Table)\s*[\d]+)`)

// processCaptions adds class="caption" to paragraphs that look like figure or
// table captions (e.g. "图 2-5：..."), so CSS can center them.
func processCaptions(html string) string {
	return captionPattern.ReplaceAllString(html, `<p class="caption"$1>$2`)
}

// imgTagPattern matches any <img ...> tag so we can inspect it in a callback.
var imgTagPattern = regexp.MustCompile(`<img\b[^>]*>`)

// addLazyLoading inserts loading="lazy" on <img> tags that lack it.
func addLazyLoading(html string) string {
	return imgTagPattern.ReplaceAllStringFunc(html, func(tag string) string {
		if strings.Contains(tag, "loading=") {
			return tag
		}
		// Insert loading="lazy" right after "<img"
		return "<img loading=\"lazy\"" + tag[len("<img"):]
	})
}

// chromaPreStylePattern matches the inline style attribute that chroma adds to
// <pre> elements (e.g. style="background-color:#fff;"). Removing it lets each
// output format's CSS control code block appearance without specificity fights.
var chromaPreStylePattern = regexp.MustCompile(`(<pre)\s+style="[^"]*"`)

// stripChromaPreStyle removes inline style attributes from <pre> tags. The
// parser now renders chroma output with CSS classes (no inline styles), but
// this guard is kept for raw HTML embedded in Markdown and any legacy content:
// an inline background on <pre> overrides the site/standalone/PDF CSS and can
// cause invisible text when it conflicts with the CSS text color.
func stripChromaPreStyle(html string) string {
	return chromaPreStylePattern.ReplaceAllString(html, "$1")
}

// processAlerts converts GFM Alert syntax to styled HTML divs.
//
// Input (goldmark-rendered HTML):
//
//	<blockquote>
//	<p>[!NOTE]
//	This is a note.</p>
//	</blockquote>
//
// Output:
//
//	<div class="alert alert-note">
//	<p class="alert-title">ℹ️ Note</p>
//	<p>This is a note.</p>
//	</div>
//
// The page is scanned once: each alert is converted in place and the scan
// resumes after it, and an alert's own content is converted recursively, so
// alerts nested in alerts are handled without rescanning from the start.
func processAlerts(html string) string {
	locs := alertPattern.FindAllStringSubmatchIndex(html, -1)
	if locs == nil {
		return html
	}
	var b strings.Builder
	b.Grow(len(html) + 64*len(locs))
	const openTag, closeTag = "<blockquote", "</blockquote>"
	pos := 0
	for _, loc := range locs {
		// loc[0]:loc[1] = full match, loc[2]:loc[3] = alert type name.
		// A match that lies inside an alert already converted was handled by
		// the recursive call for that alert's content.
		if loc[0] < pos {
			continue
		}
		closeIdx := findMatchingClose(html[loc[0]:], openTag, closeTag)
		if closeIdx == -1 {
			break
		}
		closeIdx += loc[0]
		alertType := html[loc[2]:loc[3]]
		b.WriteString(html[pos:loc[0]])
		writeAlert(&b, alertType, processAlerts(html[loc[1]:closeIdx]))
		pos = closeIdx + len(closeTag)
	}
	b.WriteString(html[pos:])
	return b.String()
}

// writeAlert writes one converted alert. inner is the blockquote's content
// after the [!TYPE] marker.
func writeAlert(b *strings.Builder, alertType, inner string) {
	style := alertTypes[alertType]

	// Strip any leading newline/whitespace after the [!TYPE] marker.
	inner = strings.TrimPrefix(inner, "\n")

	// The pattern consumed the first paragraph's opening <p> along with the
	// marker, so it must be restored — otherwise the first body paragraph
	// ships as bare text with an orphaned </p>. When the marker had a
	// paragraph to itself ("> [!TIP]" followed by a blank quote line), what
	// remains starts with that paragraph's own </p>; dropping it is the
	// counterpart move, since its <p> is gone the same way.
	if rest, ok := strings.CutPrefix(inner, "</p>"); ok {
		inner = strings.TrimPrefix(rest, "\n")
	} else if inner != "" {
		inner = "<p>" + inner
	}

	// Styling is by class only — see alertTypes.
	b.WriteString("<div class=\"alert alert-")
	b.WriteString(strings.ToLower(alertType))
	b.WriteString("\">\n<p class=\"alert-title\">")
	b.WriteString(style.icon)
	b.WriteString(" ")
	b.WriteString(style.label)
	b.WriteString("</p>\n")
	b.WriteString(inner)
	b.WriteString("\n</div>")
}

// mermaidPattern matches <pre><code class="language-mermaid">...</code></pre>
// as well as the chroma-highlighted variant produced by goldmark-highlighting.
var mermaidPattern = regexp.MustCompile(
	`<pre[^>]*><code[^>]*class="[^"]*language-mermaid[^"]*"[^>]*>([\s\S]*?)</code></pre>`)

// htmlTagPattern matches one HTML tag. Inside rendered code every literal '<'
// is escaped, so any tag there is highlighting markup, not diagram text.
var htmlTagPattern = regexp.MustCompile(`<[^>]*>`)

// processMermaid converts mermaid code blocks to <div class="mermaid"> elements
// for client-side rendering by the Mermaid JS library.
//
// The diagram source is recovered as plain text (highlighting markup removed,
// entities decoded) and written back HTML-escaped. Mermaid reads the
// element's textContent, which the browser has already decoded, so escaped
// markup parses correctly; emitting raw text instead corrupts the DOM — a
// class diagram's `<<interface>>` is parsed as an HTML tag and swallowed.
//
// Escaping is also the whole of the safety story, and it is complete: escaped
// text is inert, so if Mermaid fails to load the reader sees the diagram
// source, never markup. When Mermaid does load, every initialization in
// mdpress uses securityLevel:'strict', which sanitizes labels and disables
// click handlers. The regex "sanitizer" that used to run here protected
// nothing beyond that and corrupted diagrams: its event-handler pattern read
// "Note over A: set online = true" as an onfoo= attribute and cut it to
// "set".
func processMermaid(html string) string {
	locs := mermaidPattern.FindAllStringSubmatchIndex(html, -1)
	if locs == nil {
		return html
	}
	var b strings.Builder
	b.Grow(len(html))
	last := 0
	for _, loc := range locs {
		b.WriteString(html[last:loc[0]])
		code := htmlTagPattern.ReplaceAllString(html[loc[2]:loc[3]], "")
		code = strings.TrimSpace(htmlpkg.UnescapeString(code))
		b.WriteString("<div class=\"mermaid\">\n")
		b.WriteString(htmlpkg.EscapeString(code))
		b.WriteString("\n</div>")
		last = loc[1]
	}
	b.WriteString(html[last:])
	return b.String()
}

// mathFencePattern matches a ```math code block, plain or highlighted.
var mathFencePattern = regexp.MustCompile(
	`<pre[^>]*><code[^>]*class="[^"]*language-math[^"]*"[^>]*>([\s\S]*?)</code></pre>`)

// processMathFences turns ```math code blocks (GitHub and GitLab's fenced
// display math) into the same markup as a $$ … $$ formula on its own lines,
// so KaTeX and every output format typeset them as display math.
func processMathFences(html string) string {
	if !strings.Contains(html, "language-math") {
		return html
	}
	return mathFencePattern.ReplaceAllStringFunc(html, func(block string) string {
		code := mathFencePattern.FindStringSubmatch(block)[1]
		code = htmlTagPattern.ReplaceAllString(code, "")
		code = strings.TrimSpace(htmlpkg.UnescapeString(code))
		if code == "" {
			return block
		}
		return `<p><span class="math math-display">$$` + "\n" + htmlpkg.EscapeString(code) + "\n" + `$$</span></p>`
	})
}

// mermaidScript returns the <script> tags needed to load and initialize Mermaid.
// Only include this when the HTML contains .mermaid elements.
func mermaidScript() string {
	return `<script src="` + utils.MermaidCDNURL + `"></script>
<script>mermaid.initialize({startOnLoad:true,theme:'default',securityLevel:'strict',themeVariables:{fontFamily:'"PingFang SC","Hiragino Sans GB","Microsoft YaHei","Noto Sans SC","Noto Sans CJK SC","Source Han Sans SC",sans-serif,-apple-system'}});</script>`
}

// NeedsMermaid reports whether the HTML contains any Mermaid diagram elements.
func NeedsMermaid(html string) bool {
	return strings.Contains(html, `class="mermaid"`)
}

// findMatchingClose finds the position of the closing tag that matches the
// first opening tag in s, correctly handling nested tags of the same type.
// s is expected to start at or before the first opening tag.
// Returns -1 if no matching close tag is found. Each tag is located once, so
// the cost is linear in the length of the matched element.
func findMatchingClose(s, openTag, closeTag string) int {
	depth := 0
	i := 0
	nextOpen := -2 // absolute index of the next opening tag; -2 = not searched
	for i < len(s) {
		closeIdx := strings.Index(s[i:], closeTag)
		if closeIdx == -1 {
			return -1
		}
		closeIdx += i
		if nextOpen == -2 || (nextOpen >= 0 && nextOpen < i) {
			nextOpen = strings.Index(s[i:], openTag)
			if nextOpen >= 0 {
				nextOpen += i
			}
		}

		// If there's no more open tags, or close comes first.
		if nextOpen == -1 || closeIdx < nextOpen {
			depth--
			if depth <= 0 {
				return closeIdx
			}
			i = closeIdx + len(closeTag)
		} else {
			depth++
			i = nextOpen + len(openTag)
		}
	}
	return -1
}
