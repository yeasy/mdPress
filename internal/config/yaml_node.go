// yaml_node.go holds the helpers that let Load read a book.yaml document from
// one parsed node tree: the struct decode, key-presence tracking (set_keys.go)
// and unknown-key detection (unknown_keys.go) all walk the same tree instead of
// each parsing the bytes again.
package config

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// parseYAMLDocument parses data into a node tree. A document whose aliases
// form a cycle is rejected here: every walker below (and ChapterDef's own
// UnmarshalYAML, which starts a fresh decoder that forgets yaml.v3's alias
// bookkeeping) would otherwise recurse forever on it.
func parseYAMLDocument(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if err := checkYAMLAliasCycles(&doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// checkYAMLAliasCycles reports an alias that refers to a node containing it,
// such as `extra: &a {b: *a}`. Each node is explored once, so a document that
// reuses an anchor many times is still checked in linear time.
func checkYAMLAliasCycles(root *yaml.Node) error {
	onPath := make(map[*yaml.Node]bool)
	done := make(map[*yaml.Node]bool)
	var visit func(n *yaml.Node) error
	visit = func(n *yaml.Node) error {
		if n == nil || done[n] {
			return nil
		}
		if onPath[n] {
			return fmt.Errorf("line %d: anchor %q refers to itself through an alias", n.Line, n.Anchor)
		}
		onPath[n] = true
		if n.Kind == yaml.AliasNode {
			if err := visit(n.Alias); err != nil {
				return err
			}
		}
		for _, child := range n.Content {
			if err := visit(child); err != nil {
				return err
			}
		}
		delete(onPath, n)
		done[n] = true
		return nil
	}
	return visit(root)
}

// resolveYAMLNode unwraps document nodes and follows aliases to the node that
// carries content. It returns nil for an empty document.
func resolveYAMLNode(n *yaml.Node) *yaml.Node {
	for n != nil {
		switch n.Kind {
		case yaml.DocumentNode:
			if len(n.Content) == 0 {
				return nil
			}
			n = n.Content[0]
		case yaml.AliasNode:
			n = n.Alias
		case 0:
			return nil
		default:
			return n
		}
	}
	return nil
}

// forEachMappingPair calls fn for every key of the mapping n (after
// resolving aliases), in document order. Merge keys ("<<: *base") are expanded
// the way decoding expands them: a key written in the mapping itself wins over
// a merged one, and among merged sources the earlier one wins. Nodes that are
// not mappings have no pairs.
func forEachMappingPair(n *yaml.Node, fn func(key string, value *yaml.Node)) {
	forEachMappingPairSeen(n, map[string]bool{}, func(k, v *yaml.Node) { fn(k.Value, v) })
}

// forEachMappingKey is forEachMappingPair with the key's node, for callers
// that report where a key is written.
func forEachMappingKey(n *yaml.Node, fn func(key, value *yaml.Node)) {
	forEachMappingPairSeen(n, map[string]bool{}, fn)
}

func forEachMappingPairSeen(n *yaml.Node, seen map[string]bool, fn func(key, value *yaml.Node)) {
	n = resolveYAMLNode(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return
	}
	var merged []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
			merged = append(merged, v)
			continue
		}
		if seen[k.Value] {
			continue
		}
		seen[k.Value] = true
		fn(k, v)
	}
	for _, m := range merged {
		m = resolveYAMLNode(m)
		if m == nil {
			continue
		}
		sources := []*yaml.Node{m}
		if m.Kind == yaml.SequenceNode {
			sources = m.Content
		}
		for _, src := range sources {
			forEachMappingPairSeen(src, seen, fn)
		}
	}
}
