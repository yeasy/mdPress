package config

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/yeasy/mdpress/pkg/utils"
)

// Overlay holds settings from outside a book that win over its own. A site
// that hosts a book gives it an address, links and other publishing settings
// this way, without changing the book.
//
// It is written like book.yaml, limited to the sections in overlaySections.
// `languages:` repeats those sections for single languages of a LANGS.md
// project, by the directory LANGS.md names.
type Overlay struct {
	path      string
	base      *yaml.Node
	languages map[string]*yaml.Node
}

// overlaySections are the parts of book.yaml an overlay can set. Chapters and
// plugins stay the book's own business.
var overlaySections = []string{"book", "output"}

const overlayLanguages = "languages"

// LoadOverlay reads an overlay. A key it does not know is an error: whoever
// hosts the book also writes the overlay, and would publish without the
// setting otherwise.
func LoadOverlay(file string) (*Overlay, error) {
	data, err := utils.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read overlay: %w", err)
	}
	doc, err := parseYAMLDocument(data)
	if err != nil {
		return nil, fmt.Errorf("parse overlay %s: %w", file, err)
	}
	overlay := &Overlay{path: file, languages: map[string]*yaml.Node{}}
	base := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	forEachMappingKey(doc, func(key, value *yaml.Node) {
		if key.Value != overlayLanguages {
			base.Content = append(base.Content, key, value)
			return
		}
		forEachMappingKey(value, func(dir, settings *yaml.Node) {
			overlay.languages[path.Clean(dir.Value)] = settings
		})
	})
	overlay.base = base
	if err := checkOverlay(base, ""); err != nil {
		return nil, fmt.Errorf("overlay %s: %w", file, err)
	}
	for _, dir := range slices.Sorted(maps.Keys(overlay.languages)) {
		if err := checkOverlay(overlay.languages[dir], overlayLanguages+"."+dir+"."); err != nil {
			return nil, fmt.Errorf("overlay %s: %w", file, err)
		}
	}
	return overlay, nil
}

func checkOverlay(node *yaml.Node, prefix string) error {
	var err error
	forEachMappingPair(node, func(key string, _ *yaml.Node) {
		if err == nil && !slices.Contains(overlaySections, key) {
			err = fmt.Errorf("%s%s cannot be set here (use %s)", prefix, key, strings.Join(overlaySections, ", "))
		}
	})
	if err != nil {
		return err
	}
	if unknown := findUnknownKeys(node); len(unknown) > 0 {
		return fmt.Errorf("unknown key %s%s %s", prefix, unknown[0].Path, unknown[0].Hint())
	}
	return nil
}

// Apply lays the overlay over cfg, the book in dir below LANGS.md, or "." for
// a book of one language and the language beside LANGS.md. An output.site_url
// given for the whole project is the address of its root, so each other
// language gets its directory below it.
func (o *Overlay) Apply(cfg *BookConfig, dir string) error {
	return o.ApplyLanguage(cfg, dir, dir)
}

// ApplyLanguage is Apply for a language LANGS.md publishes at published, a
// folder of the output that may differ from its directory: the address
// follows where the language is published, the settings its directory.
func (o *Overlay) ApplyLanguage(cfg *BookConfig, dir, published string) error {
	if o == nil {
		return nil
	}
	dir, published = path.Clean(dir), path.Clean(published)
	if err := o.decode(o.base, cfg); err != nil {
		return err
	}
	if published != "." && cfg.Output.SiteURL != "" && collectSetKeys(o.base)["output.site_url"] {
		cfg.Output.SiteURL = strings.TrimRight(cfg.Output.SiteURL, "/") + "/" + published + "/"
	}
	if err := o.decode(o.languages[dir], cfg); err != nil {
		return err
	}
	// The loader already validated the outline. In a review its missing
	// entries must stay available for per-file diagnostics.
	if err := errors.Join(cfg.settingErrors()...); err != nil {
		return fmt.Errorf("overlay %s: %w", o.path, err)
	}
	return nil
}

func (o *Overlay) decode(node *yaml.Node, cfg *BookConfig) error {
	if node == nil || len(node.Content) == 0 {
		return nil
	}
	if err := node.Decode(cfg); err != nil {
		return fmt.Errorf("overlay %s: %w", o.path, err)
	}
	cfg.markSet(slices.Collect(maps.Keys(collectSetKeys(node)))...)
	return nil
}
