package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
	"gopkg.in/yaml.v3"
)

// discoverMkDocs imports the local page list. Unsupported navigation must not
// silently fall back to filename order and publish a different book.
func discoverMkDocs(ctx context.Context, dir string) (*BookConfig, error) {
	for _, name := range []string{"mkdocs.yml", "mkdocs.yaml"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		const maxSize = 1 << 20
		if !info.Mode().IsRegular() || info.Size() > maxSize {
			return nil, fmt.Errorf("%s must be a regular file no larger than 1 MiB", name)
		}
		f, err := os.OpenInRoot(dir, name)
		if err != nil {
			return nil, err
		}
		defer f.Close() //nolint:errcheck
		data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
		if err != nil || len(data) > maxSize {
			return nil, fmt.Errorf("cannot read %s within the 1 MiB limit", name)
		}
		cfg, err := loadMkDocs(ctx, dir, data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w; to set your own navigation, create SUMMARY.md beside %s with local pages in order, e.g. '* [Home](docs/index.md)'", name, err, name)
		}
		cfg.OutlineFile = filepath.Join(dir, name)
		cfg.mkdocsFile = cfg.OutlineFile
		return cfg, nil
	}
	return nil, nil
}

type mkDocsSpec struct {
	Title       string    `yaml:"site_name"`
	Author      string    `yaml:"site_author"`
	Description string    `yaml:"site_description"`
	Copyright   string    `yaml:"copyright"`
	DocsDir     string    `yaml:"docs_dir"`
	Nav         yaml.Node `yaml:"nav"`
	Inherit     yaml.Node `yaml:"INHERIT"`
	Exclude     yaml.Node `yaml:"exclude_docs"`
	Drafts      yaml.Node `yaml:"draft_docs"`
}

func (spec mkDocsSpec) validateNavigation() error {
	if spec.Inherit.Kind != 0 {
		return errors.New("inherited MkDocs navigation requires an explicit outline")
	}
	if spec.Exclude.Kind != 0 || spec.Drafts.Kind != 0 {
		return errors.New("exclude_docs and draft_docs require an explicit publication outline")
	}
	return nil
}

func loadMkDocs(ctx context.Context, dir string, data []byte) (*BookConfig, error) {
	var spec mkDocsSpec
	if err := yaml.Unmarshal(data, &spec); err != nil {
		return nil, err
	}
	if err := spec.validateNavigation(); err != nil {
		return nil, err
	}
	root, err := localContentPath(dir, spec.DocsDir, "docs")
	if err != nil {
		return nil, fmt.Errorf("invalid docs_dir: %w", err)
	}
	cfg := DefaultConfig()
	cfg.baseDir = root
	if spec.Nav.Kind == 0 {
		cfg, err = autoDiscover(ctx, root)
		if err != nil {
			return nil, err
		}
		for i, ch := range cfg.Chapters {
			if strings.EqualFold(ch.File, "index.md") {
				copy(cfg.Chapters[1:i+1], cfg.Chapters[:i])
				cfg.Chapters[0] = ch
				break
			}
		}
	} else {
		var previousGroup string
		if err := appendMkDocsNav(cfg, &spec.Nav, "", &previousGroup, nil); err != nil {
			return nil, err
		}
		cfg.Book.Language = DetectContentLanguage(sampleChapterText(root, cfg.Chapters))
		cfg.detectAuxFiles()
	}
	seen := make(map[string]bool, len(cfg.Chapters))
	for _, chapter := range cfg.Chapters {
		if seen[chapter.File] {
			return nil, fmt.Errorf("nav lists %q more than once", chapter.File)
		}
		seen[chapter.File] = true
	}
	if spec.Title != "" {
		cfg.Book.Title = spec.Title
	} else {
		cfg.Book.Title = TitleFromDirName(dir)
	}
	if spec.Author != "" {
		cfg.Book.Author = spec.Author
		cfg.markSet("book.author")
	}
	cfg.Book.Description = spec.Description
	cfg.Book.Copyright = spec.Copyright
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Section labels have no source page in MkDocs. Keep the full group path on
// the first page after a transition, using mdPress's existing section labels.
func appendMkDocsNav(cfg *BookConfig, nav *yaml.Node, group string, previousGroup *string, visit func(*yaml.Node, int, string)) error {
	return readMkDocsNav(cfg, nav, group, previousGroup, visit, false)
}

func readMkDocsNav(cfg *BookConfig, nav *yaml.Node, group string, previousGroup *string, visit func(*yaml.Node, int, string), outlineOnly bool) error {
	if nav.Kind != yaml.SequenceNode || len(nav.Content) == 0 {
		return fmt.Errorf("expected a nonempty page list at line %d", nav.Line)
	}
	for i, item := range nav.Content {
		var title string
		if item.Kind == yaml.MappingNode && len(item.Content) == 2 && item.Content[0].ShortTag() == "!!str" {
			title, item = item.Content[0].Value, item.Content[1]
		}
		if item.Kind == yaml.SequenceNode && title != "" {
			label := title
			if group != "" {
				label = group + " / " + title
			}
			if err := readMkDocsNav(cfg, item, label, previousGroup, visit, outlineOnly); err != nil {
				return err
			}
			continue
		}
		if item.Kind != yaml.ScalarNode || item.ShortTag() != "!!str" || !isChapterMarkdown(item.Value) || uriSchemePattern.MatchString(item.Value) {
			return fmt.Errorf("nav entry at line %d must refer to a local .md page", item.Line)
		}
		file := filepath.Clean(filepath.FromSlash(item.Value))
		if !filepath.IsLocal(file) {
			return fmt.Errorf("nav path %q must stay inside docs_dir", item.Value)
		}
		if !outlineOnly {
			full, err := utils.SafeJoin(cfg.baseDir, file)
			if err != nil {
				return fmt.Errorf("nav path %q must stay inside docs_dir", item.Value)
			}
			info, err := os.Stat(full)
			if err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("nav page %q is missing or unreadable", item.Value)
			}
			if title == "" {
				title = utils.ExtractTitleFromFile(full)
				if title == "" {
					title = fileNameToTitle(file)
				}
			}
		}
		ch := ChapterDef{Title: title, File: filepath.ToSlash(file)}
		if group != *previousGroup {
			ch.Section, *previousGroup = group, group
		}
		cfg.Chapters = append(cfg.Chapters, ch)
		if visit != nil {
			visit(nav, i, group)
		}
	}
	return nil
}
