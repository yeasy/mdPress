package pdf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/toc"
)

// tocTestPDF is a first-pass print in which "introduction" landed on page
// intro and "appendix" on page appendix (of three pages).
func tocTestPDF(intro, appendix int) []byte {
	pageObj := map[int]string{1: "3 0 R", 2: "4 0 R", 3: "5 0 R"}
	return buildTestPDFObjects(map[int]string{
		1: "<</Type /Catalog\n/Pages 2 0 R\n/Dests 6 0 R>>",
		2: "<</Type /Pages\n/Kids [3 0 R 4 0 R 5 0 R]\n/Count 3>>",
		3: "<</Type /Page\n/Parent 2 0 R>>",
		4: "<</Type /Page\n/Parent 2 0 R>>",
		5: "<</Type /Page\n/Parent 2 0 R>>",
		6: "<</introduction [" + pageObj[intro] + " /XYZ 0 700 0]\n/appendix [" + pageObj[appendix] + " /XYZ 0 700 0]>>",
	}, 1)
}

type fakeDocument struct {
	current  string
	rewrites []string
}

func (d *fakeDocument) rewrite(s string) error {
	d.current = s
	d.rewrites = append(d.rewrites, s)
	return nil
}

func tocTestSource(t *testing.T) (documentSource, *fakeDocument) {
	t.Helper()
	doc := tocDocument(t, []toc.TOCEntry{
		{Level: 1, Title: "Introduction", ID: "introduction"},
		{Level: 1, Title: "Appendix", ID: "appendix"},
	})
	fd := &fakeDocument{current: doc}
	return documentSource{url: "http://127.0.0.1/", html: doc, rewrite: fd.rewrite}, fd
}

// runTOCPasses drives the TOC logic the way generateFromSource does, with a
// fake printer that "prints" the given layout, and reports how many reprints
// were requested.
func runTOCPasses(t *testing.T, g *Generator, cachePath string, firstPDF, reprintPDF []byte) (out []byte, fd *fakeDocument, reprints int) {
	t.Helper()
	src, fd := tocTestSource(t)
	firstHTML := g.prefillTOCPages(src, cachePath)
	var err error
	out, err = g.printWithTOCPageNumbers(src, firstPDF, firstHTML, cachePath, namedDestinationPages, func() ([]byte, error) {
		reprints++
		return reprintPDF, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, fd, reprints
}

func TestTOCPageNumbersSkipSecondPassWhenUnchanged(t *testing.T) {
	g := NewGenerator()
	cachePath := filepath.Join(t.TempDir(), "toc.json")
	first := tocTestPDF(2, 3)
	second := []byte("%PDF-second")

	// First build: nothing remembered, so the numbers must be printed in a
	// second pass, and they are remembered.
	out, fd, reprints := runTOCPasses(t, g, cachePath, first, second)
	if reprints != 1 || string(out) != string(second) {
		t.Fatalf("first build: reprints=%d, want 1 and the reprinted PDF", reprints)
	}
	if !strings.Contains(fd.current, `data-toc-page="introduction">2</span>`) {
		t.Fatalf("reprint did not carry the page numbers: %s", fd.current)
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("page numbers were not remembered: %v", err)
	}

	// Rebuild with the same layout: the prefilled first pass is already
	// right, so the second pass is skipped.
	out, fd, reprints = runTOCPasses(t, g, cachePath, first, second)
	if reprints != 0 || string(out) != string(first) {
		t.Fatalf("unchanged rebuild: reprints=%d, want 0 and the first pass", reprints)
	}
	if len(fd.rewrites) != 1 || !strings.Contains(fd.rewrites[0], `data-toc-page="appendix">3</span>`) {
		t.Fatalf("the first pass should have been prefilled with the remembered numbers: %v", fd.rewrites)
	}

	// The layout moved: the stale numbers must be replaced in a reprint.
	out, fd, reprints = runTOCPasses(t, g, cachePath, tocTestPDF(2, 2), second)
	if reprints != 1 || string(out) != string(second) {
		t.Fatalf("changed layout: reprints=%d, want 1", reprints)
	}
	if !strings.Contains(fd.current, `data-toc-page="appendix">2</span>`) {
		t.Fatalf("reprint should carry the new number: %s", fd.current)
	}
}

// Remembered numbers that cannot be verified must not ship.
func TestTOCPageNumbersPrefilledButUnverifiable(t *testing.T) {
	g := NewGenerator()
	cachePath := filepath.Join(t.TempDir(), "toc.json")
	saveTOCPages(cachePath, map[string]int{"introduction": 2, "appendix": 3})

	out, fd, reprints := runTOCPasses(t, g, cachePath, []byte("not a pdf"), []byte("%PDF-second"))
	if reprints != 1 || string(out) != "%PDF-second" {
		t.Fatalf("reprints=%d out=%q, want an empty-slot reprint", reprints, out)
	}
	if !hasTOCPageSlots(fd.current) || strings.Contains(fd.current, `">2</span>`) {
		t.Fatalf("reprint should have empty slots: %s", fd.current)
	}
}

func TestTOCPageCacheDisabled(t *testing.T) {
	if p := NewGenerator(WithTOCPageCache(false)).tocPageCachePath("out.pdf"); p != "" {
		t.Errorf("disabled cache returned path %q", p)
	}
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	if p := NewGenerator().tocPageCachePath("out.pdf"); p != "" {
		t.Errorf("MDPRESS_DISABLE_CACHE should disable the TOC page cache, got %q", p)
	}
}

func TestTOCPageCachePathDependsOnGeometry(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	a := NewGenerator().tocPageCachePath("out.pdf")
	b := NewGenerator(WithPageSize(148, 210)).tocPageCachePath("out.pdf")
	c := NewGenerator().tocPageCachePath("other.pdf")
	if a == "" || a == b || a == c {
		t.Errorf("cache paths should differ by geometry and output: %q %q %q", a, b, c)
	}
}

func TestLoadTOCPagesIgnoresBadFiles(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadTOCPages(bad); got != nil {
		t.Errorf("corrupt cache should be ignored, got %v", got)
	}
	if got := loadTOCPages(filepath.Join(dir, "missing.json")); got != nil {
		t.Errorf("missing cache should be ignored, got %v", got)
	}
	if got := loadTOCPages(""); got != nil {
		t.Errorf("empty path should be ignored, got %v", got)
	}
	saveTOCPages("", map[string]int{"a": 1}) // must not panic
}

func TestTOCPageCacheFollowsBookAcrossStagingDirectories(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	root := t.TempDir()
	book := WithTOCSource(root, "en", []string{"one.md", "two.md"})
	g := NewGenerator(book)
	first, second := g.tocPageCachePath("first/book.pdf"), g.tocPageCachePath("second/Book.pdf")
	if first == "" || first != second {
		t.Fatalf("same source should share its verified page hints across destinations: %q, %q", first, second)
	}
	for _, other := range []*Generator{
		NewGenerator(WithTOCSource(root, "fr", []string{"one.md", "two.md"})),
		NewGenerator(WithTOCSource(t.TempDir(), "en", []string{"one.md", "two.md"})),
		NewGenerator(WithTOCSource(root, "en", []string{"one.md"})),
		NewGenerator(book, WithPageSize(148, 210)),
	} {
		if first == other.tocPageCachePath("first/book.pdf") {
			t.Error("unrelated books, languages, selections and page sizes must not share a cache")
		}
	}
	if NewGenerator(book, WithTOCPageCache(false)).tocPageCachePath("first/book.pdf") != "" {
		t.Error("book identity must not bypass a disabled cache")
	}
}
