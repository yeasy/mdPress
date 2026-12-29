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

	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/pkg/utils"
)

// Compare folders by identity. A volume may ignore case or normalize Unicode.
// Each caller walks a given ancestor only once.
func containsFolder(root os.FileInfo) func(string) (bool, error) {
	seen := make(map[string]bool)
	return func(path string) (bool, error) {
		for ; !seen[path]; path = filepath.Dir(path) {
			info, err := os.Stat(path)
			if err != nil {
				return false, err
			}
			if os.SameFile(root, info) {
				return true, nil
			}
			seen[path] = true
		}
		return false, nil
	}
}

// Check resolved links before any format writes. A PDF or CSV in the output
// can be a previous export, a copy from static/, or the book's only original.
// A staged preview replaces its published tree, not its scratch directory.
func checkDownloadSources(cfg *config.BookConfig, dir string, book *builtBook, editions ...map[string]string) error {
	if cfg.BaseDir() == "" {
		return nil
	}
	var inside func(string) (bool, error)
	if dir != "" {
		if out, err := os.Stat(dir); err == nil {
			inside = containsFolder(out)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	// A single-file export can only overwrite its exact target, including
	// aliases. A sibling document in the same folder is fine.
	var files []os.FileInfo
	for _, edition := range editions {
		for format, path := range edition {
			if format == "site" {
				continue
			}
			if info, err := os.Stat(path); err == nil {
				files = append(files, info)
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	if inside == nil && len(files) == 0 {
		return nil
	}
	var conflict error
	visit := func(file string, source os.FileInfo) {
		if conflict != nil {
			return
		}
		if slices.ContainsFunc(files, func(target os.FileInfo) bool { return os.SameFile(target, source) }) {
			conflict = fmt.Errorf("refusing to overwrite the linked document %s; choose a different --output file", file)
		} else if inside != nil {
			if found, err := inside(filepath.Dir(file)); err != nil {
				conflict = err
			} else if found {
				conflict = fmt.Errorf("refusing to write a site to %s: it contains the linked document %s; choose a separate --output directory", dir, file)
			}
		}
	}
	check := func(file, content string) error {
		if strings.Contains(content, "<a") || strings.Contains(content, "<A") {
			attachment.VisitSources(content, cfg.BaseDir(), filepath.Dir(file), visit)
		}
		return conflict
	}
	if book != nil {
		for i, chapter := range book.Chapters {
			if err := check(book.ChapterFiles[i], chapter.Content); err != nil {
				return err
			}
		}
	}

	// A later language must be checked before the first starts writing.
	// Its documents are confined to its own source folder, so in the usual
	// layout with the output beside the language this needs no parsing.
	if len(files) == 0 {
		base, err := os.Stat(cfg.BaseDir())
		if err != nil {
			return err
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		if overlap, err := containsFolder(base)(utils.EvalSymlinksAncestor(abs)); err != nil || !overlap {
			return err
		}
	}
	parser := NewChapterParser(cfg, nil, nil)
	listed := make(map[string]bool)
	for _, chapter := range config.FlattenChapters(cfg.Chapters) {
		if chapter.File == "" {
			continue
		}
		listed[filepath.Clean(chapter.File)] = true
		if book != nil {
			continue // Already checked the rendered chapter above.
		}
		doc, err := parser.Load(cfg.ResolvePath(chapter.File), chapter.File)
		if err != nil {
			return err
		}
		if err := check(chapter.File, doc.HTML); err != nil {
			return err
		}
	}
	return parser.checkUnlistedSources(listed, func(href, root, dir string) error {
		attachment.VisitSource(href, root, dir, visit)
		return conflict
	})
}

// Unlisted chapters and private answer notes may be the only references
// to a file named like this export. Inspect links without rendering those
// manuscripts, running their plugins or adding them to the publication.
func (p *ChapterParser) checkUnlistedSources(listed map[string]bool, check func(href, root, dir string) error) error {
	cfg := p.cfg
	root, err := filepath.EvalSymlinks(cfg.BaseDir())
	if err != nil {
		return err
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "_book") {
				return filepath.SkipDir
			}
			return nil
		}
		if !config.IsChapterMarkdown(path) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || listed[rel] {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			path, err = utils.SafeJoin(root, rel)
			if err != nil {
				return nil // Never inspect a link outside the project.
			}
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		source, _, err := readChapterSource(cfg, path)
		if err != nil {
			return err
		}
		for _, link := range p.parser.MoveReferences(source) {
			if err := check(link.Destination, root, filepath.Dir(rel)); err != nil {
				return err
			}
		}
		return nil
	})
}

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
	inside := containsFolder(out)
	checked := make(map[string]bool)
	check := func(folder string) error {
		if checked[folder] {
			return nil
		}
		checked[folder] = true
		path, err := filepath.EvalSymlinks(folder)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if found, err := inside(path); err != nil {
			return err
		} else if found {
			return unsafe(folder)
		}
		return nil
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
	return checkSiteSourcesWithStaticDirs(dir, cfg, nil)
}

// A language can publish at the root and provide static/en/... beside a
// second site's files. Check each possible copy against its own originals.
func checkSiteSourcesWithStaticDirs(dir string, cfg *config.BookConfig, staticDirs map[string]string) error {
	if err := checkSiteLocation(dir, cfg); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Clean(dir)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	dir = filepath.Clean(dir)
	type site struct {
		copies map[string]bool
		static string
	}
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
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		// A mixed build writes assets/ and copies static/ in place. A
		// directory link must not redirect those writes into the manuscript.
		if entry.Type()&os.ModeSymlink != 0 {
			first, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
			if _, err := os.Lstat(cfg.ResolvePath(filepath.Join("static", rel))); err == nil || strings.EqualFold(first, "assets") {
				return fmt.Errorf("refusing to publish files through symbolic link %s; choose a separate --output directory", file)
			}
		}
		if !output.PossibleSiteSource(rel) {
			return nil
		}
		found := candidate{file: file}
		if entry.Type().IsRegular() {
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			// A chapter can itself live in an assets/ folder.
			if ext == ".html" && strings.Contains(sitePagePrefix(file, 64<<10), siteGenerator) {
				return nil
			}
			book := ext == ".pdf" || ext == ".epub"
			// A language can have a site of its own under the output root.
			for parent := filepath.Dir(file); ; parent = filepath.Dir(parent) {
				owner, ok := owners[parent]
				if !ok {
					if previousSite(parent) {
						static := staticDirs[parent]
						if static == "" && len(staticDirs) == 0 {
							static = cfg.ResolvePath("static")
						}
						owner = &site{output.SiteCopies(parent), static}
					}
					owners[parent] = owner
				}
				// siteExports already protects books beside a site's pages.
				// A nested assets/ or documents/ directory has no such guard.
				if book && parent == filepath.Dir(file) && (owner != nil || parent == dir || staticDirs[parent] != "") {
					return nil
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
			if output.IsSiteCopy(p.site.copies, c.file, p.rel, p.site.static) {
				return true
			}
			// An earlier version left no record, and the original has
			// changed since. Nothing in _book is read as a source. In
			// any other folder static/ must still have the file, and
			// the book must not use a picture from there.
			return p.site.copies == nil && utils.IsImageFilename(c.file) && (filepath.Base(dir) == "_book" ||
				p.site.static != "" && utils.FileExists(filepath.Join(p.site.static, p.rel)) && !readsHere())
		})
	}
	copied := make([]bool, len(candidates))
	utils.ForEach(len(candidates), func(i int) { copied[i] = isCopy(candidates[i]) })
	if i := slices.Index(copied, false); i >= 0 {
		return fmt.Errorf("refusing to replace %s: it may be a book source or linked document; choose an empty --output directory", candidates[i].file)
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
