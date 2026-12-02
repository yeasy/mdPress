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
