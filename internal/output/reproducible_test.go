package output

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestEpubHonorsSourceDateEpoch: dcterms:modified came from the clock, so two
// builds of the same sources never produced the same .epub.
func TestEpubHonorsSourceDateEpoch(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	build := func() []byte {
		out := filepath.Join(t.TempDir(), "b.epub")
		gen := NewEpubGenerator(EpubMeta{Title: "Repro", Language: "en"})
		gen.AddChapter(EpubChapter{Title: "One", ID: "one", Filename: "one.xhtml", HTML: "<p>x</p>"})
		if err := gen.Generate(out); err != nil {
			t.Fatalf("Generate: %v", err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	first := build()
	opf := readEpubFile(t, writeTemp(t, first), "OEBPS/content.opf")
	if !strings.Contains(opf, `<meta property="dcterms:modified">2023-11-14T22:13:20Z</meta>`) {
		t.Errorf("dcterms:modified should come from SOURCE_DATE_EPOCH:\n%s", opf)
	}
	time.Sleep(1100 * time.Millisecond)
	if !bytes.Equal(first, build()) {
		t.Error("two builds with the same SOURCE_DATE_EPOCH must be byte-identical")
	}
}

func writeTemp(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.epub")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestSitemapLastModFromSource: <lastmod> was the build date for every page,
// telling crawlers the whole site changed on every rebuild.
func TestSitemapLastModFromSource(t *testing.T) {
	root := t.TempDir()
	write := func(name string, mod time.Time) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC))
	write("guide/setup.md", time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC))

	generate := func() string {
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{Title: "B", Language: "en", SiteURL: "https://example.com"})
		gen.BookRoot = root
		gen.AddChapter(SiteChapter{Title: "Intro", Filename: "index.html", SourcePath: "README.md", Content: "<p>a</p>"})
		gen.AddChapter(SiteChapter{Title: "Setup", Filename: "guide/setup.html", SourcePath: "guide/setup.md", Content: "<p>b</p>"})
		gen.AddChapter(SiteChapter{Title: "Glossary", Filename: "glossary.html", Content: "<p>c</p>"})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate: %v", err)
		}
		return readSiteFile(t, dir, "sitemap.xml")
	}

	sitemap := generate()
	for _, want := range []string{
		"<loc>https://example.com/</loc><lastmod>2024-03-01</lastmod>",
		"<loc>https://example.com/guide/setup.html</loc><lastmod>2025-06-15</lastmod>",
		"<loc>https://example.com/glossary.html</loc></url>",
	} {
		if !strings.Contains(sitemap, want) {
			t.Errorf("sitemap missing %s:\n%s", want, sitemap)
		}
	}

	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	sitemap = generate()
	if strings.Count(sitemap, "<lastmod>2023-11-14</lastmod>") != 3 {
		t.Errorf("SOURCE_DATE_EPOCH should date every page:\n%s", sitemap)
	}
}
