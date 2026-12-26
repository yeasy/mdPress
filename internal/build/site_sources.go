package build

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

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
	type site struct{ copies map[string]bool }
	owners := map[string]*site{}
	readsHere := sync.OnceValue(func() bool { return bookUsesPictureIn(dir, cfg) })
	// The sites a file may have been copied into, and its path in each.
	type place struct {
		site *site
		rel  string
	}
	type candidate struct {
		file   string
		places []place
	}
	var candidates []candidate
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !output.PossibleSiteSource(entry.Name()) {
			return err
		}
		found := candidate{file: file}
		if entry.Type().IsRegular() {
			// A language can have a site of its own under the output root.
			for parent := filepath.Dir(file); ; parent = filepath.Dir(parent) {
				owner, ok := owners[parent]
				if !ok {
					if previousSite(parent) {
						owner = &site{output.SiteCopies(parent)}
					}
					owners[parent] = owner
				}
				if owner != nil {
					rel, err := filepath.Rel(parent, file)
					if err != nil {
						return err
					}
					found.places = append(found.places, place{owner, rel})
				}
				if parent == dir || parent == filepath.Dir(parent) {
					break
				}
			}
		}
		candidates = append(candidates, found)
		return nil
	})
	if err != nil {
		return err
	}
	isCopy := func(c candidate) bool {
		return slices.ContainsFunc(c.places, func(p place) bool {
			if output.IsSiteCopy(p.site.copies, c.file, p.rel, cfg.ResolvePath("static")) {
				return true
			}
			// An earlier version left no record, and the original has
			// changed since. Nothing in _book is read as a source. In
			// any other folder static/ must still have the file, and
			// the book must not use a picture from there.
			return p.site.copies == nil && utils.IsImageFilename(c.file) && (filepath.Base(dir) == "_book" ||
				utils.FileExists(cfg.ResolvePath(filepath.Join("static", p.rel))) && !readsHere())
		})
	}
	copied := make([]bool, len(candidates))
	utils.ForEach(len(candidates), func(i int) { copied[i] = isCopy(candidates[i]) })
	if i := slices.Index(copied, false); i >= 0 {
		return fmt.Errorf("refusing to replace %s: it may be a book source; choose a separate --output directory, or remove the file if an earlier site left it there", candidates[i].file)
	}
	return nil
}

// bookUsesPictureIn reports whether dir holds a picture the book shows, or
// may hold one because a chapter cannot be read.
func bookUsesPictureIn(dir string, cfg *config.BookConfig) bool {
	dir = utils.EvalSymlinksAncestor(dir)
	inside := func(path string) bool {
		path, err := filepath.EvalSymlinks(path)
		if err != nil {
			return false
		}
		rel, err := filepath.Rel(dir, path)
		return err == nil && filepath.IsLocal(rel)
	}
	for _, path := range []string{cfg.Book.Cover.Image, cfg.Book.Logo, cfg.Book.Favicon} {
		if path != "" && inside(cfg.ResolvePath(path)) {
			return true
		}
	}
	parser := NewChapterParser(cfg, nil, nil)
	for _, chapter := range config.FlattenChapters(cfg.Chapters) {
		if chapter.File == "" {
			continue
		}
		file := cfg.ResolvePath(chapter.File)
		images, err := parser.LocalImages(file)
		if err != nil {
			return true
		}
		// ![[name]] finds a picture anywhere in the project.
		if source, err := os.ReadFile(file); err != nil || bytes.Contains(source, []byte("![[")) {
			return true
		}
		for _, image := range images {
			if inside(filepath.Join(filepath.Dir(file), image.Path)) || inside(cfg.ResolvePath(image.Path)) {
				return true
			}
		}
	}
	return false
}
