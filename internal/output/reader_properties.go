package output

import (
	"html"
	"strings"

	"github.com/yeasy/mdpress/internal/markdown"
)

// readerPropertiesHTML renders a chapter's front matter as the desktop
// reader's properties card: the fields an author keeps in the block (date,
// tags, summary) shown under the title instead of disappearing from the
// page. It is read-only; the Markdown file stays the place to edit them.
func readerPropertiesHTML(source, label string) string {
	properties := markdown.ReadProperties([]byte(source))
	if len(properties) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<details class="page-properties" open contenteditable="false"><summary>`)
	b.WriteString(html.EscapeString(label))
	b.WriteString(`</summary><dl>`)
	for _, property := range properties {
		kind := "text"
		switch {
		case property.Date:
			kind = "date"
		case property.List:
			kind = "list"
		}
		b.WriteString(`<div class="page-property" data-kind="`)
		b.WriteString(kind)
		b.WriteString(`"><dt>`)
		b.WriteString(html.EscapeString(property.Key))
		b.WriteString(`</dt><dd>`)
		for _, value := range property.Values {
			switch {
			case property.Date:
				b.WriteString(`<time>`)
				b.WriteString(html.EscapeString(value))
				b.WriteString(`</time>`)
			case property.List:
				b.WriteString(`<span class="page-property-chip">`)
				b.WriteString(html.EscapeString(value))
				b.WriteString(`</span>`)
			default:
				b.WriteString(html.EscapeString(value))
			}
		}
		b.WriteString(`</dd></div>`)
	}
	b.WriteString(`</dl></details>`)
	return b.String()
}

// withReaderProperties places the properties card right under the page's
// title: after the content's own leading heading when it has one, otherwise
// at the top, under the heading the template adds.
func withReaderProperties(content, properties string, startsWithTitle bool) string {
	if properties == "" {
		return content
	}
	if startsWithTitle {
		if match := contentLeadingHeadingPattern.FindStringIndex(content); match != nil {
			return content[:match[1]] + properties + content[match[1]:]
		}
	}
	return properties + content
}
