package build

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/output"
)

// Look at the published sites, including former language paths. The current
// LANGS.md cannot tell us where someone saved a download in an earlier build.
// Only count files beside a site's pages, not its generated assets/downloads.
func siteExports(dir string) ([]string, error) {
	dir = filepath.Clean(dir)
	var exports []string
	sites := map[string]bool{dir: true}
	copies := make(map[string]map[string]bool)
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			if file == dir && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		name := entry.Name()
		switch strings.ToLower(filepath.Ext(name)) {
		case ".html":
			// Sample just the start of a standalone export, before the
			// description. The three reserved pages belong to the site.
			if name == "index.html" || name == "404.html" || name == "standalone.html" ||
				!strings.Contains(sitePagePrefix(file, 512), `  <meta name="author" content="`) {
				return nil
			}
		case ".epub", ".pdf":
		default:
			return nil
		}
		parent := filepath.Dir(file)
		if _, known := sites[parent]; !known {
			sites[parent] = previousSite(parent)
		}
		if !sites[parent] {
			return nil
		}
		// Both static/en/file.pdf and en/static/file.pdf can end up in en/.
		// Check the record of the site that actually wrote this file.
		for owner := parent; ; owner = filepath.Dir(owner) {
			if _, known := copies[owner]; !known {
				copies[owner] = output.SiteCopies(owner)
			}
			if list := copies[owner]; len(list) > 0 {
				rel, err := filepath.Rel(owner, file)
				if err != nil {
					return err
				}
				if output.IsSiteCopy(list, file, rel, "") {
					return nil
				}
			}
			if owner == dir || owner == filepath.Dir(owner) {
				break
			}
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		exports = append(exports, rel)
		return nil
	})
	return exports, err
}

// Check both previously exported books and the files a sibling format is
// about to write. A chapter page or a new static file can take either name.
func checkSiteExportPaths(dir string, cfg *config.BookConfig, paths map[string]string) error {
	exports, err := siteExports(dir)
	if err != nil {
		return err
	}
	previous := len(exports)
	for format, path := range paths {
		if format != "site" && filepath.Dir(path) == dir {
			exports = append(exports, filepath.Base(path))
		}
	}
	if len(exports) == 0 {
		return nil
	}
	key := func(s string) string {
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			return strings.ToLower(s)
		}
		return s
	}
	var sources []string
	for _, chapter := range config.FlattenChapters(cfg.Chapters) {
		sources = append(sources, chapter.File)
	}
	pages := make(map[string]bool)
	for _, name := range append(sitePageFilenames(sources), "index.html", "404.html") {
		pages[key(filepath.FromSlash(name))] = true
	}
	for i, name := range exports {
		file := filepath.Join(dir, name)
		if pages[key(name)] {
			return fmt.Errorf("html and site both target %s; choose a different output.filename or --output directory", file)
		}
		if cfg.BaseDir() != "" {
			if _, err := os.Lstat(cfg.ResolvePath(filepath.Join("static", name))); err == nil {
				// Earlier releases did not record these files. The first
				// rebuild can adopt a copy if its bytes still match.
				if i < previous && output.IsSiteCopy(nil, file, name, cfg.ResolvePath("static")) {
					continue
				}
				return fmt.Errorf("static file conflicts with book export %s; choose a separate --output directory", file)
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
