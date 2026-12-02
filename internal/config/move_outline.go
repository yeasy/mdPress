package config

import (
	"bytes"
	"io"
	"path"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// RewriteOutlinePath updates the active YAML chapter path while retaining other
// configuration and comments. Markdown outlines are rewritten as links.
func RewriteOutlinePath(cfg *BookConfig, raw []byte, from, to string) ([]byte, error) {
	if cfg.OutlineFile == "" || !filepath.IsLocal(filepath.FromSlash(to)) {
		return nil, ErrOutlineUnsupported
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc, extra yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		return nil, err
	}
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, ErrOutlineUnsupported
	}
	root := resolveYAMLNode(&doc)
	key := "chapters"
	if cfg.OutlineFile == cfg.mkdocsFile {
		key = "nav"
	}
	section, index := directPair(root, key)
	if section == nil || hasSharedNavNode(section) {
		return nil, ErrOutlineUnsupported
	}
	var touched bool
	rewrite := func(node *yaml.Node) {
		if node != nil && node.Kind == yaml.ScalarNode && path.Clean(strings.ReplaceAll(node.Value, "\\", "/")) == from {
			node.Value = to
			touched = true
		}
	}
	var visit func(*yaml.Node)
	visit = func(node *yaml.Node) {
		switch node.Kind {
		case yaml.ScalarNode:
			rewrite(node)
		case yaml.SequenceNode:
			for _, child := range node.Content {
				visit(child)
			}
		case yaml.MappingNode:
			if key == "nav" {
				for i := 1; i < len(node.Content); i += 2 {
					visit(node.Content[i])
				}
			} else {
				file, _ := directPair(node, "file")
				rewrite(file)
				if children, _ := directPair(node, "sections"); children != nil {
					visit(children)
				}
			}
		}
	}
	visit(section)
	if !touched {
		return nil, ErrOutlineConflict
	}
	updated, err := replaceChapterBlock(raw, root, index)
	if err != nil {
		return nil, err
	}
	return updated, nil
}
