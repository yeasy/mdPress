package markdown

import (
	"regexp"
	"strings"

	"github.com/yeasy/mdpress/internal/i18n"
)

// AlertMarker matches the marker that makes a blockquote a GitHub-style alert
// ("> [!NOTE]"), at the start of its text, in either case as in Obsidian. The
// HTML and Typst outputs share it.
var AlertMarker = regexp.MustCompile(`^\[!(` + alertKinds + `)\]`)

const alertKinds = `(?i:NOTE|TIP|IMPORTANT|WARNING|CAUTION)`

// alertPattern matches the marker in a rendered blockquote: goldmark renders
// "> [!NOTE]" as "<blockquote>\n<p>[!NOTE]...". In an editable preview the
// paragraph says where the text of the alert is in the source.
var alertPattern = regexp.MustCompile(`<blockquote>\s*<p( data-mdpress-inline="[a-f0-9:]+")?>\[!(` + alertKinds + `)\]`)

// alertIcons are drawn in the color of the title they stand before, on a
// 16-unit square. Unlike emoji they look the same on every system.
//
// Other colors live in the stylesheets, by .alert-<type>, where a dark rule
// can override them.
var alertIcons = map[string]string{
	"NOTE":      "M8 1.5a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13M8 7.2v4M8 4.7v.1",
	"TIP":       "M5.6 11.2c0-1.3-2.1-2.3-2.1-4.9a4.5 4.5 0 0 1 9 0c0 2.6-2.1 3.6-2.1 4.9zM6 14h4",
	"IMPORTANT": "M2 2.5h12v8.5H8.5L5.5 14v-3H2zM8 4.8v2.6M8 9v.1",
	"WARNING":   "M8 2 14.7 13.8H1.3zM8 6.5v3.2M8 11.6v.1",
	"CAUTION":   "M5.3 1.5h5.4l3.8 3.8v5.4l-3.8 3.8H5.3l-3.8-3.8V5.3zM8 4.8v3.7M8 11v.1",
}

// AlertIcon returns the inline SVG shown before the title of an alert of the
// given type ("NOTE").
func AlertIcon(kind string) string {
	return `<svg class="alert-icon" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="` +
		alertIcons[kind] + `"/></svg>`
}

// processAlerts converts GitHub-style alerts to styled HTML divs, titled in the
// book's language.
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
//	<p class="alert-title"><svg .../>Note</p>
//	<p>This is a note.</p>
//	</div>
//
// The page is scanned once: each alert is converted in place and the scan
// resumes after it, and an alert's own content is converted recursively, so
// alerts nested in alerts are handled without rescanning from the start.
func processAlerts(html, language string) string {
	locs := alertPattern.FindAllStringSubmatchIndex(html, -1)
	if locs == nil {
		return html
	}
	var b strings.Builder
	b.Grow(len(html) + 256*len(locs))
	const openTag, closeTag = "<blockquote", "</blockquote>"
	pos := 0
	for _, loc := range locs {
		// loc[0]:loc[1] = full match, loc[2]:loc[3] = the paragraph's place in
		// the source, if given, loc[4]:loc[5] = alert type name.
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
		kind := strings.ToUpper(html[loc[4]:loc[5]])
		place := ""
		if loc[2] >= 0 {
			place = html[loc[2]:loc[3]]
		}
		b.WriteString(html[pos:loc[0]])
		writeAlert(&b, kind, language, place, processAlerts(html[loc[1]:closeIdx], language))
		pos = closeIdx + len(closeTag)
	}
	b.WriteString(html[pos:])
	return b.String()
}

// writeAlert writes one converted alert. inner is the blockquote's content
// after the marker, and place the attribute of its first paragraph.
func writeAlert(b *strings.Builder, kind, language, place, inner string) {
	title, inner := cutAlertTitle(inner, "<p"+place+">")
	if title == "" {
		title = i18n.AlertLabel(language, kind)
	}
	b.WriteString("<div class=\"alert alert-" + strings.ToLower(kind) + "\">\n<p class=\"alert-title\">")
	b.WriteString(AlertIcon(kind))
	b.WriteString(title)
	b.WriteString("</p>\n")
	b.WriteString(inner)
	b.WriteString("\n</div>")
}

// cutAlertTitle splits the content after an alert's marker into the title the
// author wrote on the marker's line ("> [!TIP] Title"), if any, and the body.
// A line with nothing below it is the body.
//
// The marker was cut off with the <p> before it, which the body gets back as
// open, unless the marker had a paragraph to itself ("> [!TIP]" and an empty line).
func cutAlertTitle(inner, open string) (title, body string) {
	line, rest, closed := cutFirstLine(inner)
	title = strings.TrimSpace(line)
	for _, br := range []string{"<br />", "<br>"} {
		title = strings.TrimSpace(strings.TrimSuffix(title, br))
	}
	switch {
	case closed && strings.TrimSpace(rest) != "":
		return title, strings.TrimPrefix(rest, "\n")
	case closed && title == "":
		return "", strings.TrimPrefix(rest, "\n")
	case closed, line == inner:
		return "", open + strings.TrimLeft(inner, " \t")
	case strings.Contains(title, "\n"):
		return title, "<p>" + rest // An HTML tag spans two lines: the place is not that of rest.
	default:
		return title, open + rest
	}
}

// cutFirstLine cuts the content of a paragraph at the end of its first line:
// at a line break outside every element, or at </p>, when closed is true. When
// it finds neither, the line is all of html.
func cutFirstLine(html string) (line, rest string, closed bool) {
	depth := 0
	for i := 0; i < len(html); i++ {
		switch html[i] {
		case '\n':
			if depth == 0 {
				return html[:i], html[i+1:], false
			}
		case '<':
			end := strings.IndexByte(html[i:], '>')
			if end == -1 {
				return html, "", false
			}
			tag := html[i : i+end+1]
			switch {
			case tag == "</p>" && depth == 0:
				return html[:i], html[i+len(tag):], true
			case strings.HasPrefix(tag, "</"):
				depth--
			case !strings.HasSuffix(tag, "/>") && !voidTagPattern.MatchString(tag):
				depth++
			}
			i += end
		}
	}
	return html, "", false
}

// voidTagPattern matches the tags in running text that nothing closes.
var voidTagPattern = regexp.MustCompile(`^<(?:!|(?i:br|img|input|wbr)\b)`)
