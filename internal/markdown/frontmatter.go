// frontmatter.go strips the leading bytes that are not part of a document's
// prose: a UTF-8 byte order mark, and a YAML front matter block.
//
// Neither was handled, and both are common in Markdown that came from another
// tool. A BOM stopped the first "# Heading" from being recognized as a heading
// at all — the line rendered as literal text and the chapter lost its title.
// Front matter was rendered verbatim, so "title: …" and "description: …"
// appeared in the page body, the search index and the PDF.
package markdown

import (
	"bytes"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// utf8BOM is the byte order mark some editors and exporters prepend.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// FrontMatter holds the fields mdpress understands from a front matter block.
// Unrecognized keys are ignored rather than rejected: front matter is a shared
// convention, and a file carrying fields for another tool must still build.
type FrontMatter struct {
	Title       string
	Description string
	Tags        []string
}

// StripLeadingMetadata removes a UTF-8 BOM and a leading YAML front matter
// block, returning the remaining source and whatever metadata was recognized.
//
// Only a block that starts on the document's very first line counts, per the
// usual convention — a "---" later in the file is a thematic break. Even
// then, "---" on the first line is just as often a thematic break that opens
// a chapter, so the block counts as front matter only when it is one: its
// first line is not blank and its content is a YAML mapping (or it is empty,
// "---" immediately closed). Otherwise everything up to the next "---" was
// silently dropped from the chapter.
func StripLeadingMetadata(source []byte) ([]byte, FrontMatter) {
	source = bytes.TrimPrefix(source, utf8BOM)

	body, block, found := splitFrontMatter(source)
	if !found {
		return source, FrontMatter{}
	}
	mapping, ok := frontMatterMapping(block)
	if !ok {
		return source, FrontMatter{}
	}
	return body, parseFrontMatter(mapping)
}

// IsAssistantNote recognizes the provenance fields written by the Mac app,
// including notes saved before local results were distinguished from answers.
// A folder name or a field quoted in the body is not evidence of provenance.
func IsAssistantNote(source []byte) bool {
	_, block, found := splitFrontMatter(bytes.TrimPrefix(source, utf8BOM))
	if !found {
		return false
	}
	mapping, ok := frontMatterMapping(block)
	if !ok || mapping == nil {
		return false
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key, value := mapping.Content[i], mapping.Content[i+1]
		if key.Kind != yaml.ScalarNode || value.Kind != yaml.ScalarNode {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key.Value)) {
		case "source":
			if strings.EqualFold(strings.TrimSpace(value.Value), "ai-answer") {
				return true
			}
		case "generated_by":
			if strings.EqualFold(strings.TrimSpace(value.Value), "mdpress-assistant") {
				return true
			}
		}
	}
	return false
}

// frontMatterMapping parses a candidate front matter block and returns its
// top-level mapping, or ok=false when the block is not front matter. An empty
// block is front matter with no fields.
func frontMatterMapping(block []byte) (*yaml.Node, bool) {
	if len(block) == 0 {
		return nil, true
	}
	firstLine, _, _ := bytes.Cut(block, []byte("\n"))
	if len(bytes.TrimSpace(firstLine)) == 0 {
		return nil, false
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(block, &doc); err != nil || len(doc.Content) == 0 {
		return nil, false
	}
	mapping := doc.Content[0]
	if mapping.Kind != yaml.MappingNode {
		return nil, false
	}
	return mapping, true
}

// splitFrontMatter separates a leading "---" delimited block from the body.
func splitFrontMatter(source []byte) (body, block []byte, found bool) {
	const delimiter = "---"

	// The opening delimiter must be the first line, alone on that line.
	rest := source
	line, remainder, hasMore := bytes.Cut(rest, []byte("\n"))
	if !hasMore || strings.TrimRight(string(line), "\r") != delimiter {
		return source, nil, false
	}

	// Scan for the closing delimiter.
	var collected []byte
	for {
		line, remainder, hasMore = bytes.Cut(remainder, []byte("\n"))
		trimmed := strings.TrimRight(string(line), "\r")
		if trimmed == delimiter || trimmed == "..." {
			return remainder, collected, true
		}
		if !hasMore {
			// Unterminated: treat the whole thing as content rather than
			// swallowing the document.
			return source, nil, false
		}
		collected = append(collected, line...)
		collected = append(collected, '\n')
	}
}

// parseFrontMatter reads the metadata keys mdpress uses from the
// block's mapping. Every other key is ignored: the block belongs to the wider
// ecosystem, and failing on a key meant for another tool would be wrong.
func parseFrontMatter(mapping *yaml.Node) FrontMatter {
	var fm FrontMatter
	if mapping == nil {
		return fm
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key, value := mapping.Content[i], mapping.Content[i+1]
		switch strings.ToLower(strings.TrimSpace(key.Value)) {
		case "title":
			if value.Kind == yaml.ScalarNode {
				fm.Title = strings.TrimSpace(value.Value)
			}
		case "description":
			if value.Kind == yaml.ScalarNode {
				fm.Description = strings.TrimSpace(value.Value)
			}
		case "tags":
			if value.Kind != yaml.SequenceNode {
				continue
			}
			for _, item := range value.Content {
				tag := strings.TrimPrefix(strings.TrimSpace(item.Value), "#")
				if item.Kind == yaml.ScalarNode && item.Tag == "!!str" && tag != "" &&
					strings.IndexFunc(tag, unicode.IsSpace) == -1 {
					fm.Tags = append(fm.Tags, tag)
				}
			}
		}
	}
	return fm
}

// Property is one front matter field as the desktop reader shows it.
type Property struct {
	Key    string
	Values []string
	// List marks a YAML sequence, shown as separate chips.
	List bool
	// Date marks a field whose value is a calendar date or a timestamp.
	Date bool
}

// maxProperties and maxPropertyRunes keep a pathological block from
// turning the card into the page.
const (
	maxProperties    = 32
	maxPropertyRunes = 600
)

// ReadProperties returns a document's front matter fields in the order the
// author wrote them, for display. Unlike StripLeadingMetadata it keeps every
// key, since a reader wants to see what the author recorded, not only what
// mdpress uses. The title is left out: the page already shows it as its
// heading. Values that are not text (nested mappings, aliases) are skipped.
func ReadProperties(source []byte) []Property {
	source = bytes.TrimPrefix(source, utf8BOM)
	_, block, found := splitFrontMatter(source)
	if !found {
		return nil
	}
	mapping, ok := frontMatterMapping(block)
	if !ok || mapping == nil {
		return nil
	}
	var properties []Property
	for i := 0; i+1 < len(mapping.Content) && len(properties) < maxProperties; i += 2 {
		key, value := mapping.Content[i], mapping.Content[i+1]
		name := strings.TrimSpace(key.Value)
		if key.Kind != yaml.ScalarNode || name == "" || strings.EqualFold(name, "title") {
			continue
		}
		property := Property{Key: name}
		switch value.Kind {
		case yaml.ScalarNode:
			text := propertyText(value.Value)
			if text == "" || value.Tag == "!!null" {
				continue
			}
			property.Values = []string{text}
			property.Date = isDateProperty(name, value)
		case yaml.SequenceNode:
			property.List = true
			isTags := strings.EqualFold(name, "tags")
			for _, item := range value.Content {
				if item.Kind != yaml.ScalarNode {
					continue
				}
				text := propertyText(item.Value)
				if isTags {
					text = strings.TrimPrefix(text, "#")
				}
				if text != "" {
					property.Values = append(property.Values, text)
				}
			}
			if len(property.Values) == 0 {
				continue
			}
		default:
			continue
		}
		properties = append(properties, property)
	}
	return properties
}

func propertyText(value string) string {
	text := strings.Join(strings.Fields(value), " ")
	if runes := []rune(text); len(runes) > maxPropertyRunes {
		text = string(runes[:maxPropertyRunes]) + "…"
	}
	return text
}

// isDateProperty reports whether a scalar is a date: YAML says so (an
// unquoted 2026-12-06), or a date-named key holds a value shaped like one.
func isDateProperty(key string, value *yaml.Node) bool {
	if value.Tag == "!!timestamp" {
		return true
	}
	switch strings.ToLower(key) {
	case "date", "created", "updated", "modified", "published", "lastmod":
	default:
		return false
	}
	text := strings.TrimSpace(value.Value)
	return len(text) >= 8 && text[0] >= '0' && text[0] <= '9' && strings.ContainsAny(text, "-/.")
}
