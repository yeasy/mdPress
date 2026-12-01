package output

import (
	stdhtml "html"
	"regexp"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
)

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
	text := htmlTagPattern.ReplaceAllString(utils.StripNonTextElements(htmlContent), " ")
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
