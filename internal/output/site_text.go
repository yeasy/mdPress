package output

import (
	stdhtml "html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"

	dom "golang.org/x/net/html"

	"github.com/yeasy/mdpress/pkg/utils"
)

// searchText records non-overlapping section ranges while extracting the page
// text. A title can appear in prose or name several sections; the rendered ID
// identifies the heading. JavaScript slices the text in UTF-16 code units.
func searchText(body string, headings []searchEntry) string {
	byID := make(map[string]*searchEntry, len(headings))
	for i := range headings {
		byID[headings[i].Fragment] = &headings[i]
	}
	var text strings.Builder
	text.Grow(min(len(body), maxSearchTextLength))
	var section *searchEntry
	var runes, units int
	var separator byte
	tokens := dom.NewTokenizer(strings.NewReader(utils.StripNonTextElements(body)))
	for {
		kind := tokens.Next()
		switch kind {
		case dom.ErrorToken:
			return text.String()
		case dom.StartTagToken, dom.SelfClosingTagToken, dom.EndTagToken:
			tag, more := tokens.TagName()
			// As in textRuns, inline formatting adds no space. Keep a real
			// block boundary distinct so a quoted phrase cannot span paragraphs.
			switch string(tag) {
			case "a", "abbr", "b", "bdi", "bdo", "big", "cite", "code", "data", "del", "dfn", "em", "font",
				"i", "ins", "kbd", "label", "mark", "q", "rp", "rt", "ruby", "s", "samp", "small", "span",
				"strike", "strong", "sub", "sup", "time", "tt", "u", "var", "wbr":
				continue
			case "br":
				if separator == 0 {
					separator = ' '
				}
				continue
			default:
				separator = '\n'
			}
			if kind != dom.StartTagToken || len(tag) != 2 || tag[0] != 'h' || tag[1] < '1' || tag[1] > '6' {
				continue
			}
			section = nil
			for more {
				key, value, next := tokens.TagAttr()
				if string(key) == "id" {
					section = byID[string(value)]
					break
				}
				more = next
			}
		case dom.TextToken:
			for _, r := range string(tokens.Text()) {
				if unicode.IsSpace(r) {
					if separator == 0 {
						separator = ' '
					}
					continue
				}
				if runes == maxSearchTextLength || (separator != 0 && runes == maxSearchTextLength-1) {
					return text.String()
				}
				if runes > 0 && separator != 0 {
					text.WriteByte(separator)
					runes++
					units++
				}
				separator = 0
				if section != nil && section.End == 0 {
					section.Start = units
				}
				text.WriteRune(r)
				units += utf16.RuneLen(r)
				runes++
				if section != nil {
					section.End = units
				}
			}
		}
	}
}

// htmlTagPattern strips HTML tags for plain-text extraction.
// Uses the shared pattern from pkg/utils to avoid duplication.
var htmlTagPattern = utils.HTMLTagPattern

// Meta description length limits (in runes).
const (
	maxMetaDescriptionRunes   = 160
	minMetaDescriptionTruncAt = 80
)

// extractDescription returns the first ~160 characters of plain text from HTML
// content, suitable for use as a meta description.
func extractDescription(htmlContent string) string {
	text := utils.ReplaceHTMLTags(utils.StripNonTextElements(htmlContent), " ")
	text = stdhtml.UnescapeString(text)
	text = strings.Join(strings.Fields(text), " ")
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) > maxMetaDescriptionRunes {
		// Truncate at word boundary.
		truncated := string(runes[:maxMetaDescriptionRunes])
		if idx := strings.LastIndex(truncated, " "); idx > minMetaDescriptionTruncAt {
			text = truncated[:idx] + "…"
		} else {
			text = truncated + "…"
		}
	}
	return text
}

// contentLeadingHeadingPattern matches an opening heading tag (h1–h6) at the
// very start of the HTML content (ignoring leading whitespace).
var contentLeadingHeadingPattern = regexp.MustCompile(`(?i)^\s*<h[1-6]\b[^>]*>(.*?)</h[1-6]>`)

// contentStartsWithTitle reports whether the HTML content already begins with
// a heading (any level h1–h6) whose text matches pageTitle.  This prevents the
// template from inserting a duplicate title above the content.
func contentStartsWithTitle(html, pageTitle string) bool {
	// The check must be anchored to the *start* of the content. It used to
	// return true for an <h1> anywhere in the document, so a chapter with a
	// second <h1> further down (an appendix, say) had its page title
	// suppressed entirely — leaving that inner heading as the page's only H1
	// and the chapter's real title nowhere on the page.
	m := contentLeadingHeadingPattern.FindStringSubmatch(html)
	if m == nil {
		return false
	}
	// A leading <h1> is the content's own title regardless of its wording, so
	// the template must not add a second one above it. (The pipeline normally
	// strips it first, but only when the chapter has a nav title.)
	if leading := strings.ToLower(strings.TrimSpace(m[0])); strings.HasPrefix(leading, "<h1") {
		return true
	}
	// Strip any inner tags (e.g. <a>, <code>) from the matched heading text
	// and compare with pageTitle after normalising whitespace.
	headingText := htmlTagPattern.ReplaceAllString(m[1], "")
	headingText = stdhtml.UnescapeString(headingText)
	headingText = strings.TrimSpace(strings.Join(strings.Fields(headingText), " "))
	return headingText == strings.TrimSpace(pageTitle)
}
