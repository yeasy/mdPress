package pdf

import (
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/yeasy/mdpress/pkg/utils"
)

// The second print pass exists only to write page numbers into the table of
// contents, and it costs a full Chrome render. For a book that is rebuilt
// after an edit, the numbers rarely move: a typo fixed in chapter 12 does not
// shift any heading by a page. So the numbers last printed for this book
// are remembered, written into the document before the first pass, and
// checked against the page layout that pass produced. When they all still
// hold, the first pass is already the finished document and the reprint is
// skipped. The page-number slots are reserved in the markup either way, so a
// filled slot does not reflow the table.

// maxTOCPageCacheSize bounds what is read back from the cache file.
const maxTOCPageCacheSize = 4 * 1024 * 1024

// TOCPageCacheSubdir is the directory under the mdpress cache root that holds
// remembered TOC page numbers. `mdpress cache clear` deletes it by this name.
const TOCPageCacheSubdir = "pdf-toc-pages"

// WithTOCSource identifies a book independently of the output path. The
// desktop app stages each export in a fresh directory. Chapter paths distinguish
// different selections without invalidating the hints for ordinary text edits.
func WithTOCSource(root, language string, chapters []string) GeneratorOption {
	return func(g *Generator) {
		if abs, err := filepath.Abs(root); err == nil && len(chapters) > 0 {
			g.tocSource = utils.StableHash("book", abs, language, utils.StableHash(chapters...))
		}
	}
}

// Generators without a book identity retain the per-output cache.
func (g *Generator) tocPageCachePath(outputPath string) string {
	if g.disableTOCPageCache || utils.CacheDisabled() {
		return ""
	}
	source := g.tocSource
	if source == "" {
		var err error
		source, err = filepath.Abs(outputPath)
		if err != nil {
			return ""
		}
	}
	key := utils.StableHash("pdf-toc-pages-v1", source, fmt.Sprintf("%g/%g/%g/%g/%g/%g/%t/%t",
		g.pageWidth, g.pageHeight, g.marginLeft, g.marginRight, g.marginTop, g.marginBottom,
		g.displayHeaderFooter, g.coverPage)+g.webKitHelper())
	return filepath.Join(utils.CacheRootDir(), TOCPageCacheSubdir, key+".json")
}

func loadTOCPages(path string) map[string]int {
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxTOCPageCacheSize {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var pages map[string]int
	if err := json.Unmarshal(data, &pages); err != nil {
		slog.Debug("Ignoring unreadable TOC page cache", slog.String("path", path), slog.Any("error", err))
		return nil
	}
	return pages
}

func saveTOCPages(path string, pages map[string]int) {
	if path == "" || len(pages) == 0 {
		return
	}
	data, err := json.Marshal(pages)
	if err != nil {
		return
	}
	if err := utils.EnsureDir(filepath.Dir(path)); err != nil {
		slog.Debug("Failed to create TOC page cache directory", slog.Any("error", err))
		return
	}
	if err := utils.WriteFileAtomic(path, data, 0o600); err != nil {
		slog.Debug("Failed to write TOC page cache", slog.Any("error", err))
	}
}

// tocSlotPages restricts pages to the anchors that have a page-number slot in
// htmlContent, which is all the cache needs to remember.
func tocSlotPages(htmlContent string, pages map[string]int) map[string]int {
	out := make(map[string]int)
	for _, m := range tocPageSlotPattern.FindAllStringSubmatch(htmlContent, -1) {
		id := html.UnescapeString(m[2])
		if p, ok := pages[id]; ok && p > 0 {
			out[id] = p
		}
	}
	return out
}

// prefillTOCPages writes the remembered page numbers into src's document
// before the first print pass, and returns the document actually served.
func (g *Generator) prefillTOCPages(src documentSource, cachePath string) string {
	if src.rewrite == nil || cachePath == "" || !hasTOCPageSlots(src.html) {
		return src.html
	}
	cached := loadTOCPages(cachePath)
	if len(cached) == 0 {
		return src.html
	}
	prefilled, filled := fillTOCPageNumbers(src.html, cached)
	if filled == 0 {
		return src.html
	}
	if err := src.rewrite(prefilled); err != nil {
		return src.html
	}
	return prefilled
}
