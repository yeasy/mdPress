package config

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

func directPair(n *yaml.Node, name string) (*yaml.Node, int) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, -1
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i+1], i
		}
	}
	return nil, -1
}

type yamlOutlineEntry struct {
	sequence *yaml.Node
	item     *yaml.Node
	index    int
}

func (d *outlineSource) prepareYAML() error {
	// Positions in a YAML stream apply to its first document. Refuse to
	// rewrite a list if the surrounding file contains further documents.
	decoder := yaml.NewDecoder(bytes.NewReader(d.raw))
	var first, nextDoc yaml.Node
	if err := decoder.Decode(&first); err != nil {
		return err
	}
	if err := decoder.Decode(&nextDoc); err != io.EOF {
		return fmt.Errorf("%w: %s contains multiple YAML documents", ErrOutlineUnsupported, d.Source)
	}
	mapping := resolveYAMLNode(&first)
	if mapping != nil && mapping.Style&yaml.FlowStyle != 0 {
		return fmt.Errorf("%w: expand the root YAML mapping in %s", ErrOutlineUnsupported, d.Source)
	}
	chapters, keyIndex := directPair(mapping, "chapters")
	if chapters == nil || chapters.Kind != yaml.SequenceNode || chapters.Anchor != "" {
		return fmt.Errorf("%w: edit the chapter list in %s directly", ErrOutlineUnsupported, d.Source)
	}
	var entries []yamlOutlineEntry
	var walk func(*yaml.Node) error
	walk = func(sequence *yaml.Node) error {
		if sequence.Kind != yaml.SequenceNode || sequence.Anchor != "" {
			return ErrOutlineUnsupported
		}
		for i, node := range sequence.Content {
			if node.Anchor != "" || (node.Kind != yaml.MappingNode && node.Kind != yaml.ScalarNode) {
				return ErrOutlineUnsupported
			}
			if _, merged := directPair(node, "<<"); merged >= 0 {
				return ErrOutlineUnsupported
			}
			entries = append(entries, yamlOutlineEntry{sequence, node, i})
			if children, _ := directPair(node, "sections"); children != nil {
				if err := walk(children); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(chapters); err != nil {
		return fmt.Errorf("%w: the chapter list in %s uses shared YAML nodes; edit the source directly", err, d.Source)
	}
	var defs []ChapterDef
	if err := chapters.Decode(&defs); err != nil {
		return err
	}
	if !slices.Equal(outlineChapters(defs), d.Chapters) {
		return ErrOutlineConflict
	}

	d.insert = func(req AddOutlineChapterRequest, anchor, insertion int) ([]byte, error) {
		if req.AsChild && anchor >= 0 {
			if updated, ok := insertFirstYAMLChild(d.raw, entries[anchor].item, req); ok {
				return d.verifyBookInsert(updated, req, anchor, insertion)
			}
		}
		var added yaml.Node
		if err := added.Encode(map[string]string{"title": req.Title, "file": req.File}); err != nil {
			return nil, err
		}
		sequence, at := chapters, 0
		if anchor >= 0 {
			target := entries[anchor]
			sequence, at = target.sequence, target.index
			if req.AsChild {
				item := target.item
				if item.Kind == yaml.ScalarNode {
					// Promote the shorthand filename while retaining its comments.
					scalar := *item
					*item = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", FootComment: scalar.FootComment}
					key := &yaml.Node{Kind: yaml.ScalarNode, Value: "file", HeadComment: scalar.HeadComment}
					scalar.HeadComment, scalar.FootComment = "", ""
					item.Content = []*yaml.Node{key, &scalar}
				}
				children, _ := directPair(item, "sections")
				if children == nil {
					children = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
					item.Content = append(item.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "sections"}, children)
				}
				sequence, at = children, len(children.Content)
			} else if req.Before == "" {
				at++
			}
		}
		// Most edits only insert two lines into an existing block list.
		// Keep the author's exact spelling and spacing on every other line.
		itemText := "- title: " + strconv.Quote(req.Title) + "\n  file: " + strconv.Quote(req.File)
		updated, ok := insertYAMLBlockItem(d.raw, sequence, at, itemText)
		if !ok {
			sequence.Content = slices.Insert(sequence.Content, at, &added)
			var err error
			updated, err = replaceChapterBlock(d.raw, mapping, keyIndex)
			if err != nil {
				return nil, err
			}
		}
		return d.verifyBookInsert(updated, req, anchor, insertion)
	}
	return nil
}

func (d *outlineSource) verifyBookInsert(updated []byte, req AddOutlineChapterRequest, anchor, insertion int) ([]byte, error) {
	next, _, err := decodeConfig(updated)
	if err != nil {
		return nil, err
	}
	entry := OutlineChapter{File: filepath.ToSlash(filepath.Clean(req.File)), Title: req.Title}
	if anchor >= 0 {
		entry.Depth = d.Chapters[anchor].Depth
	}
	if req.AsChild {
		entry.Depth++
	}
	if !matchesOutlineInsert(outlineChapters(next.Chapters), d.Chapters, entry, insertion) {
		return nil, ErrOutlineConflict
	}
	return updated, nil
}

// For a new subsection, keep the original page line (including its comments)
// and add the sections key to the same mapping.
func insertFirstYAMLChild(raw []byte, item *yaml.Node, req AddOutlineChapterRequest) ([]byte, bool) {
	if children, _ := directPair(item, "sections"); children != nil || item.Style&(yaml.FlowStyle|yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return nil, false
	}
	lines := strings.SplitAfter(string(raw), "\n")
	index := item.Line - 1
	if index < 0 || index >= len(lines) {
		return nil, false
	}
	first := lines[index]
	trimmed := strings.TrimLeft(first, " ")
	if !strings.HasPrefix(trimmed, "- ") {
		return nil, false
	}
	indent := first[:len(first)-len(trimmed)]
	ending := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		ending = "\r\n"
	}
	if item.Kind == yaml.ScalarNode {
		lines[index] = indent + "- file: " + trimmed[2:]
	}
	end := index + 1
	for end < len(lines) {
		line := lines[end]
		if strings.TrimSpace(line) == "" || len(line)-len(strings.TrimLeft(line, " ")) <= len(indent) {
			break
		}
		end++
	}
	prefix := strings.Join(lines[:end], "")
	if !strings.HasSuffix(prefix, "\n") {
		prefix += ending
	}
	block := indent + "  sections:" + ending + indent + "    - title: " + strconv.Quote(req.Title) + ending + indent + "      file: " + strconv.Quote(req.File)
	suffix := strings.Join(lines[end:], "")
	if suffix != "" || bytes.HasSuffix(raw, []byte("\n")) {
		block += ending
	}
	return []byte(prefix + block + suffix), true
}

func insertYAMLBlockItem(raw []byte, sequence *yaml.Node, at int, itemText string) ([]byte, bool) {
	if sequence.Style&yaml.FlowStyle != 0 || len(sequence.Content) == 0 {
		return nil, false
	}
	lines := strings.SplitAfter(string(raw), "\n")
	index := sequence.Content[min(at, len(sequence.Content)-1)].Line - 1
	if index < 0 || index >= len(lines) {
		return nil, false
	}
	line := lines[index]
	trimmed := strings.TrimLeft(line, " ")
	if !strings.HasPrefix(trimmed, "- ") {
		return nil, false
	}
	indent := line[:len(line)-len(trimmed)]
	if at == len(sequence.Content) {
		index++
		for index < len(lines) {
			next := strings.TrimSpace(lines[index])
			if next != "" && !strings.HasPrefix(next, "#") && len(lines[index])-len(strings.TrimLeft(lines[index], " ")) <= len(indent) {
				break
			}
			index++
		}
	}
	// Leave preceding blank lines and full-line comments with the next entry.
	for index > 0 {
		previous := strings.TrimSpace(lines[index-1])
		if previous != "" && !strings.HasPrefix(previous, "#") {
			break
		}
		index--
	}
	ending := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		ending = "\r\n"
	}
	prefix := strings.Join(lines[:index], "")
	if prefix != "" && !strings.HasSuffix(prefix, "\n") {
		prefix += ending
	}
	block := indent + strings.ReplaceAll(itemText, "\n", ending+indent)
	suffix := strings.Join(lines[index:], "")
	if suffix != "" || bytes.HasSuffix(raw, []byte("\n")) {
		block += ending
	}
	return []byte(prefix + block + suffix), true
}

// Encode only the chapter list. Other settings, document markers, comments
// and whitespace around it keep their original bytes.
func replaceChapterBlock(raw []byte, mapping *yaml.Node, keyIndex int) ([]byte, error) {
	if mapping.Style&yaml.FlowStyle != 0 {
		return nil, fmt.Errorf("%w: expand the root YAML mapping before editing", ErrOutlineUnsupported)
	}
	key := *mapping.Content[keyIndex]
	sequence := mapping.Content[keyIndex+1]
	key.HeadComment = ""
	part := yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{&key, sequence}}
	var buffer bytes.Buffer
	enc := yaml.NewEncoder(&buffer)
	indent := 2
	if sequence.Style&yaml.FlowStyle == 0 && sequence.Column > key.Column {
		indent = sequence.Column - key.Column
	}
	enc.SetIndent(indent)
	if err := enc.Encode(&part); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	lines := strings.SplitAfter(string(raw), "\n")
	start, end := key.Line-1, len(lines)
	if keyIndex+2 < len(mapping.Content) {
		end = mapping.Content[keyIndex+2].Line - 1
	}
	// Trailing blank lines and standalone comments remain untouched; yaml.v3
	// sometimes attaches these to the neighboring mapping entry.
	for end > start+1 {
		line := strings.TrimSpace(lines[end-1])
		if line != "" && !strings.HasPrefix(line, "#") && line != "..." {
			break
		}
		end--
	}
	block := strings.TrimRight(buffer.String(), "\n")
	for len(block) > 0 {
		i := strings.LastIndexByte(block, '\n')
		if i < 0 || !strings.HasPrefix(strings.TrimSpace(block[i+1:]), "#") {
			break
		}
		block = block[:i]
	}
	ending := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		ending = "\r\n"
	}
	prefix := strings.Join(lines[:start], "")
	pad := strings.Repeat(" ", key.Column-1)
	block = pad + strings.ReplaceAll(block, "\n", ending+pad)
	if end < len(lines) || bytes.HasSuffix(raw, []byte("\n")) {
		block += ending
	}
	updated := []byte(prefix + block + strings.Join(lines[end:], ""))
	if bytes.HasPrefix(raw, []byte{0xef, 0xbb, 0xbf}) && !bytes.HasPrefix(updated, []byte{0xef, 0xbb, 0xbf}) {
		updated = append([]byte{0xef, 0xbb, 0xbf}, updated...)
	}
	originalComments, err := outlineComments(raw)
	if err != nil {
		return nil, err
	}
	newComments, err := outlineComments(updated)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(originalComments, newComments) {
		return nil, fmt.Errorf("%w: this YAML layout requires editing the %s list directly to keep its comments", ErrOutlineUnsupported, key.Value)
	}
	return updated, nil
}

func outlineComments(raw []byte) (map[string]int, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc, extra yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("%w: multiple YAML documents", ErrOutlineUnsupported)
	}
	counts := map[string]int{}
	var visit func(*yaml.Node)
	visit = func(n *yaml.Node) {
		for _, comment := range []string{n.HeadComment, n.LineComment, n.FootComment} {
			for _, line := range strings.Split(comment, "\n") {
				if text := strings.TrimSpace(line); text != "" {
					counts[text]++
				}
			}
		}
		for _, child := range n.Content {
			visit(child)
		}
	}
	visit(&doc)
	return counts, nil
}
