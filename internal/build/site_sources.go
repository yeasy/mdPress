package build

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/pkg/utils"
)

// A site may replace whole folders on the next build. An old index.html
// never grants permission to remove a manuscript or its source assets.
func checkSiteLocation(dir string, cfg *config.BookConfig) error {
	if cfg.BaseDir() == "" {
		return nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	out, err := os.Lstat(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("stat site output directory: %w", err)
	}
	if out != nil && !out.IsDir() {
		return fmt.Errorf("site output path %s is a file or symbolic link; choose a different --output directory", dir)
	}
	dir = utils.EvalSymlinksAncestor(dir)
	unsafe := func(path string) error {
		return fmt.Errorf("refusing to write a site to %s: it overlaps book sources at %s; choose a separate --output directory such as _book", dir, path)
	}
	base, err := filepath.Abs(cfg.BaseDir())
	if err != nil {
		return err
	}
	// static/ is copied recursively. The output must never be inside it,
	// including a destination that does not exist yet.
	static := filepath.Join(base, "static")
	if path, err := filepath.EvalSymlinks(static); err == nil {
		static = path
	} else {
		static = utils.EvalSymlinksAncestor(static)
	}
	for path := dir; ; path = filepath.Dir(path) {
		if strings.EqualFold(path, static) {
			return unsafe(static)
		}
		if path == filepath.Dir(path) {
			break
		}
	}
	if out == nil {
		return nil
	}

	// Check declared sources before considering any generated-file markers.
	seen := make(map[string]bool)
	check := func(folder string) error {
		if seen[folder] {
			return nil
		}
		seen[folder] = true
		path, err := filepath.EvalSymlinks(folder)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for {
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			if os.SameFile(out, info) {
				return unsafe(folder)
			}
			parent := filepath.Dir(path)
			if parent == path || seen[parent] {
				return nil
			}
			seen[parent] = true
			path = parent
		}
	}
	if err := check(base); err != nil {
		return err
	}
	for _, chapter := range config.FlattenChapters(cfg.Chapters) {
		if chapter.File != "" {
			if err := check(filepath.Dir(cfg.ResolvePath(chapter.File))); err != nil {
				return err
			}
		}
	}
	return nil
}

// A legacy mixed export can have an mdPress generator mark right beside
// the originals. Protect unlisted manuscripts and source images as well.
func checkSiteSources(dir string, cfg *config.BookConfig) error {
	if err := checkSiteLocation(dir, cfg); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Clean(dir)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	dir = filepath.Clean(dir)
	owners := map[string]map[string]bool{}
	return filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !output.PossibleSiteSource(entry.Name()) {
			return err
		}
		if entry.Type().IsRegular() {
			// A language can have a site of its own under the output root.
			for parent := filepath.Dir(file); ; parent = filepath.Dir(parent) {
				copies, ok := owners[parent]
				if !ok {
					if previousSite(parent) {
						copies = output.SiteCopies(parent)
					}
					owners[parent] = copies
				}
				if copies != nil {
					rel, err := filepath.Rel(parent, file)
					if err != nil {
						return err
					}
					if output.IsSiteCopy(copies, file, rel, cfg.ResolvePath("static")) {
						return nil
					}
				}
				if parent == dir || parent == filepath.Dir(parent) {
					break
				}
			}
		}
		return fmt.Errorf("refusing to replace %s: it may be a book source; choose a separate --output directory", file)
	})
}
