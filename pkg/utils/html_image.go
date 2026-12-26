package utils

import (
	"html"
	"iter"
	"regexp"
	"strings"

	nethtml "golang.org/x/net/html"
)

// HTMLAttribute locates an attribute (including its leading whitespace) in
// the original tag. Value is the decoded attribute value.
type HTMLAttribute struct {
	Start, End   int
	Value, Quote string
}

// Match whole attributes so a quoted title containing src= or href= cannot
// be mistaken for an attribute. The caller supplies one tokenized start tag.
var tagAttributePattern = regexp.MustCompile(`\s+([^\s="'<>/]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'<>]+)))?`)

// FindHTMLAttribute retains the exact range to replace so other attributes
// keep their original spelling and quoting.
func FindHTMLAttribute(tag, name string) (HTMLAttribute, bool) {
	for _, m := range tagAttributePattern.FindAllStringSubmatchIndex(tag, -1) {
		if !strings.EqualFold(tag[m[2]:m[3]], name) {
			continue
		}
		attr := HTMLAttribute{Start: m[0], End: m[1], Quote: `"`}
		switch {
		case m[4] >= 0:
			attr.Value = tag[m[4]:m[5]]
		case m[6] >= 0:
			attr.Quote = "'"
			attr.Value = tag[m[6]:m[7]]
		case m[8] >= 0:
			attr.Value = tag[m[8]:m[9]]
		}
		if strings.Contains(attr.Value, "&") {
			// Attribute entities follow different rules from HTML text.
			// For example, a literal "&copybook" must stay intact.
			z := nethtml.NewTokenizer(strings.NewReader(tag))
			z.Next()
			for _, more := z.TagName(); more; {
				key, value, next := z.TagAttr()
				if strings.EqualFold(string(key), name) {
					attr.Value = string(value)
					break
				}
				more = next
			}
		}
		return attr, true
	}
	return HTMLAttribute{}, false
}

// HTMLImage is a real image element and the URL its src attribute names.
type HTMLImage struct {
	Tag, Src string
	start    int
	src      HTMLAttribute
}

// WithSource writes a URL back into the image tag, escaping it exactly once.
func (img HTMLImage) WithSource(url string) string {
	return "<img" + img.Tag[4:img.src.Start] + ` src="` + html.EscapeString(url) + `"` + img.Tag[img.src.End:]
}

// HTMLImages yields the image references in document order, skipping code
// examples, comments, scripts and text that merely resembles an image tag.
func HTMLImages(content string) iter.Seq[HTMLImage] {
	return func(yield func(HTMLImage) bool) {
		// Most chapters have few images or none, and parsing takes long.
		last := lastImageTag(content)
		z := nethtml.NewTokenizer(strings.NewReader(content))
		offset, codeDepth := 0, 0
		for offset <= last {
			kind := z.Next()
			if kind == nethtml.ErrorToken {
				return
			}
			start := offset
			offset += len(z.Raw())
			if kind != nethtml.StartTagToken && kind != nethtml.SelfClosingTagToken && kind != nethtml.EndTagToken {
				continue
			}
			name, _ := z.TagName()
			switch string(name) {
			case "code", "pre":
				if kind == nethtml.StartTagToken {
					codeDepth++
				} else if kind == nethtml.EndTagToken && codeDepth > 0 {
					codeDepth--
				}
			case "img":
				if codeDepth > 0 || kind == nethtml.EndTagToken {
					continue
				}
				tag := content[start:offset]
				attr, ok := FindHTMLAttribute(tag, "src")
				src := strings.TrimSpace(attr.Value)
				if ok && src != "" && !yield(HTMLImage{Tag: tag, Src: src, start: start, src: attr}) {
					return
				}
			}
		}
	}
}

// lastImageTag returns where the last thing that looks like an image tag
// starts, -1 when there is none.
func lastImageTag(content string) int {
	const tag = "<img"
	for end := len(content); ; {
		at := strings.LastIndexByte(content[:end], '<')
		if at < 0 || len(content)-at >= len(tag) && strings.EqualFold(content[at:at+len(tag)], tag) {
			return at
		}
		end = at
	}
}

// RewriteHTMLImages replaces only the image tags changed by rewrite.
func RewriteHTMLImages(content string, rewrite func(HTMLImage) string) string {
	var out strings.Builder
	last := 0
	for img := range HTMLImages(content) {
		tag := rewrite(img)
		if tag == img.Tag {
			continue
		}
		out.WriteString(content[last:img.start])
		out.WriteString(tag)
		last = img.start + len(img.Tag)
	}
	if last == 0 {
		return content
	}
	out.WriteString(content[last:])
	return out.String()
}
