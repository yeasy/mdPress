package config

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"gopkg.in/yaml.v3"
)

func (d *outlineSource) prepareMkDocs(cfg *BookConfig) error {
	doc, err := parseYAMLDocument(d.raw)
	if err != nil {
		return err
	}
	mapping := resolveYAMLNode(doc)
	nav, key := directPair(mapping, "nav")
	if nav == nil {
		return fmt.Errorf("%w: this MkDocs project uses automatic navigation", ErrOutlineUnsupported)
	}
	if hasSharedNavNode(nav) {
		return fmt.Errorf("%w: the navigation in %s uses YAML anchors or aliases; edit nav directly", ErrOutlineUnsupported, d.Source)
	}
	// The same traversal that builds the book locates the editable YAML lists.
	// A MkDocs section groups pages but is not itself a page.
	type position struct {
		list  *yaml.Node
		index int
		group string
	}
	var positions []position
	var group string
	pages := &BookConfig{baseDir: cfg.BaseDir()}
	err = appendMkDocsNav(pages, nav, "", &group, func(list *yaml.Node, index int, group string) {
		positions = append(positions, position{list, index, group})
	})
	if err != nil {
		return err
	}
	original := outlineChapters(pages.Chapters)
	if !slices.Equal(d.Chapters, original) {
		return ErrOutlineConflict
	}
	d.FlatPagesOnly = true
	for i, pos := range positions {
		d.Chapters[i].Group = pos.group
	}
	d.insert = func(req AddOutlineChapterRequest, anchor, insertion int) ([]byte, error) {
		if req.AsChild {
			return nil, fmt.Errorf("choose a position before or after a MkDocs page")
		}
		var entry yaml.Node
		if err := entry.Encode(map[string]string{req.Title: req.File}); err != nil {
			return nil, err
		}
		list, at := nav, 0
		if req.AtEnd {
			at = len(nav.Content)
		} else if anchor >= 0 {
			list, at = positions[anchor].list, positions[anchor].index
			if req.Before == "" {
				at++
			}
		}
		itemText := "- " + strconv.Quote(req.Title) + ": " + strconv.Quote(req.File)
		updated, ok := insertYAMLBlockItem(d.raw, list, at, itemText)
		if !ok {
			list.Content = slices.Insert(list.Content, at, &entry)
			var err error
			updated, err = replaceChapterBlock(d.raw, mapping, key)
			if err != nil {
				return nil, err
			}
		}
		if len(updated) > 1<<20 {
			return nil, fmt.Errorf("the resulting MkDocs file exceeds 1 MiB")
		}
		next, err := loadMkDocs(context.Background(), filepath.Dir(cfg.mkdocsFile), updated, "")
		if err != nil {
			return nil, err
		}
		added := OutlineChapter{File: req.File, Title: req.Title}
		if next.BaseDir() != cfg.BaseDir() || !matchesOutlineInsert(outlineChapters(next.Chapters), original, added, insertion) {
			return nil, ErrOutlineConflict
		}
		return updated, nil
	}
	return nil
}

func hasSharedNavNode(node *yaml.Node) bool {
	if node.Anchor != "" || node.Kind == yaml.AliasNode {
		return true
	}
	for _, child := range node.Content {
		if hasSharedNavNode(child) {
			return true
		}
	}
	return false
}
