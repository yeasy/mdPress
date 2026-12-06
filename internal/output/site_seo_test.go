package output

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// seoTestSite builds a two-chapter site whose first chapter is not README, so
// index.html and the first chapter page are duplicates of each other.
func seoTestSite(t *testing.T, meta SiteMeta) string {
	t.Helper()
	dir := t.TempDir()
	gen := NewSiteGenerator(meta)
	gen.AddChapter(SiteChapter{Title: "Preface", Filename: "preface.html", Content: "<p>Welcome.</p>"})
	gen.AddChapter(SiteChapter{Title: "Chapter One", Filename: "chapter01/section1.html", Content: "<p>Body.</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	return dir
}

func readSiteFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read %s failed: %v", name, err)
	}
	return string(data)
}

func TestSiteCanonicalAndHomeTitle(t *testing.T) {
	dir := seoTestSite(t, SiteMeta{Title: "Test Book", Language: "en-US", SiteURL: "https://example.com/docs"})

	index := readSiteFile(t, dir, "index.html")
	if !strings.Contains(index, "<title>Test Book</title>") {
		t.Error("the site root should be titled with the book, not with the first chapter")
	}
	if !strings.Contains(index, `<meta property="og:title" content="Test Book">`) {
		t.Error("og:title on the site root should be the book title")
	}
	if !strings.Contains(index, `<link rel="canonical" href="https://example.com/docs/">`) {
		t.Error("index.html should declare the site root as canonical")
	}
	if !strings.Contains(index, `<meta property="og:url" content="https://example.com/docs/">`) {
		t.Error("index.html should declare og:url")
	}

	// The first chapter's own page is byte-identical to the site root, so it
	// must point crawlers at the root instead of competing with it.
	preface := readSiteFile(t, dir, "preface.html")
	if !strings.Contains(preface, `<link rel="canonical" href="https://example.com/docs/">`) {
		t.Error("the duplicated first chapter should canonicalize to the site root")
	}

	inner := readSiteFile(t, dir, "chapter01/section1.html")
	want := `<link rel="canonical" href="https://example.com/docs/chapter01/section1.html">`
	if !strings.Contains(inner, want) {
		t.Errorf("nested page should declare its own canonical URL, want %s", want)
	}
	if !strings.Contains(inner, "<title>Chapter One - Test Book</title>") {
		t.Error("content pages should keep the chapter-prefixed title")
	}
}

func TestSiteCanonicalOmittedWithoutSiteURL(t *testing.T) {
	dir := seoTestSite(t, SiteMeta{Title: "Test Book", Language: "en-US"})
	index := readSiteFile(t, dir, "index.html")
	if strings.Contains(index, `rel="canonical"`) || strings.Contains(index, "og:url") {
		t.Error("without output.site_url there is no absolute URL to declare, so no canonical/og:url should be emitted")
	}
}

func TestSiteSitemapHasNoDuplicateEntries(t *testing.T) {
	dir := seoTestSite(t, SiteMeta{Title: "Test Book", Language: "en-US", SiteURL: "https://example.com/docs"})
	sitemap := readSiteFile(t, dir, "sitemap.xml")
	if got := strings.Count(sitemap, "<loc>"); got != 2 {
		t.Errorf("sitemap should list one URL per distinct page, got %d entries in:\n%s", got, sitemap)
	}
	if strings.Contains(sitemap, "<loc>https://example.com/docs/preface.html</loc>") {
		t.Error("sitemap should not list the first chapter, which the site root already serves")
	}
	if !strings.Contains(sitemap, "<loc>https://example.com/docs/chapter01/section1.html</loc>") {
		t.Error("sitemap should list the remaining pages")
	}
}

func TestSiteWritesHostingFiles(t *testing.T) {
	dir := seoTestSite(t, SiteMeta{Title: "Test Book", Language: "en-US", SiteURL: "https://example.com/docs"})

	if _, err := os.Stat(filepath.Join(dir, ".nojekyll")); err != nil {
		t.Errorf(".nojekyll should be generated so GitHub Pages does not run Jekyll: %v", err)
	}
	robots := readSiteFile(t, dir, "robots.txt")
	if !strings.Contains(robots, "User-agent: *") {
		t.Errorf("robots.txt should allow crawling, got:\n%s", robots)
	}
	if !strings.Contains(robots, "Sitemap: https://example.com/docs/sitemap.xml") {
		t.Errorf("robots.txt should point at the generated sitemap, got:\n%s", robots)
	}
}

func TestSiteHostingFilesOmitSitemapLineWithoutSiteURL(t *testing.T) {
	dir := seoTestSite(t, SiteMeta{Title: "Test Book", Language: "en-US"})
	robots := readSiteFile(t, dir, "robots.txt")
	if strings.Contains(robots, "Sitemap:") {
		t.Errorf("robots.txt must not advertise a sitemap that was never written, got:\n%s", robots)
	}
}

func TestSiteHostingFilesYieldToStaticDir(t *testing.T) {
	root := t.TempDir()
	staticDir := filepath.Join(root, "static")
	if err := os.MkdirAll(staticDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "robots.txt"), []byte("User-agent: *\nDisallow: /\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Test Book", Language: "en-US"})
	gen.BookRoot = root
	gen.AddChapter(SiteChapter{Title: "Preface", Filename: "preface.html", Content: "<p>Welcome.</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	robots := readSiteFile(t, dir, "robots.txt")
	if !strings.Contains(robots, "Disallow: /") {
		t.Errorf("a robots.txt shipped in static/ must win over the generated one, got:\n%s", robots)
	}
}

func TestSiteIndexHighlightsFirstChapterInSidebar(t *testing.T) {
	dir := seoTestSite(t, SiteMeta{Title: "Test Book", Language: "en-US"})
	index := readSiteFile(t, dir, "index.html")
	if !strings.Contains(index, `navFile: "preface.html"`) {
		t.Error("index.html should highlight the first chapter it re-serves, not a non-existent index.html nav entry")
	}
	preface := readSiteFile(t, dir, "preface.html")
	if !strings.Contains(preface, `navFile: ""`) {
		t.Error("content pages should fall back to their own file for nav highlighting")
	}
}

func TestSite404UsesThemeAccentAndAbsoluteHome(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Test Book", Language: "en-US"})
	gen.SetCSS(":root {\n  --color-accent: #b5651d;\n  --color-link: #1c5a9e;\n}\nbody { color: #333; }")
	gen.AddChapter(SiteChapter{Title: "Preface", Filename: "preface.html", Content: "<p>Welcome.</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	page := readSiteFile(t, dir, "404.html")
	if !strings.Contains(page, "--color-accent: #b5651d;") {
		t.Errorf("404.html should define the book's accent color, not fall back to the default blue:\n%s", page)
	}
	if !strings.Contains(page, "mdpress-theme") {
		t.Error("404.html should honor the reader's stored theme choice")
	}
	if !strings.Contains(page, `href="/"`) {
		t.Error("404.html home link should be absolute so it works at any served depth")
	}
}

// TestSiteSocialCardMeta pins the social-share head tags. Link previews on
// chat apps and X show a bare text card without og:image, and og:image must be
// an ABSOLUTE URL — so it is emitted only when the logo already is one, or when
// output.site_url makes the copied asset addressable; a relative value would
// only look like it works. og:site_name and twitter:card cost nothing and are
// always present.
func TestSiteSocialCardMeta(t *testing.T) {
	logoPNG := []byte("\x89PNG\r\n\x1a\nnot-a-real-png-but-a-regular-file")

	build := func(t *testing.T, meta SiteMeta, withLogoFile bool) string {
		t.Helper()
		root := t.TempDir()
		if withLogoFile {
			if err := os.WriteFile(filepath.Join(root, "logo.png"), logoPNG, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		gen := NewSiteGenerator(meta)
		gen.BookRoot = root
		gen.AddChapter(SiteChapter{Title: "One", Filename: "one.html", Content: "<p>x</p>"})
		out := t.TempDir()
		if err := gen.Generate(out); err != nil {
			t.Fatalf("Generate: %v", err)
		}
		return readSiteFile(t, out, "one.html")
	}

	t.Run("always emits site_name and twitter card", func(t *testing.T) {
		page := build(t, SiteMeta{Title: "My Book", Language: "en-US"}, false)
		if !strings.Contains(page, `<meta property="og:site_name" content="My Book">`) {
			t.Error("og:site_name missing")
		}
		if !strings.Contains(page, `<meta name="twitter:card" content="summary">`) {
			t.Error("twitter:card missing")
		}
	})

	t.Run("local logo without site_url emits no og:image", func(t *testing.T) {
		page := build(t, SiteMeta{Title: "B", Language: "en-US", Logo: "logo.png"}, true)
		if strings.Contains(page, "og:image") {
			t.Errorf("og:image must be omitted when it cannot be absolute:\n%s", page)
		}
	})

	t.Run("local logo with site_url emits an absolute og:image", func(t *testing.T) {
		page := build(t, SiteMeta{Title: "B", Language: "en-US", Logo: "logo.png", SiteURL: "https://ex.com/book"}, true)
		m := regexp.MustCompile(`<meta property="og:image" content="(https://ex\.com/book/assets/logo-[0-9a-f]+\.png)">`).FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("expected an absolute og:image under the site URL, got page:\n%s", page)
		}
	})

	t.Run("external logo URL is used as-is", func(t *testing.T) {
		page := build(t, SiteMeta{Title: "B", Language: "en-US", Logo: "https://cdn.ex.com/l.png"}, false)
		if !strings.Contains(page, `<meta property="og:image" content="https://cdn.ex.com/l.png">`) {
			t.Errorf("external logo should pass through to og:image:\n%s", page)
		}
	})
}

func TestSiteDuplicatePageTitlesNameTheirChapter(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "发布工程指南", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "前言", Filename: "preface.html", Content: "<p>Hi.</p>"})
	gen.AddChapter(SiteChapter{Title: "第一章 版本", Filename: "ch01/index.html", Content: "<p>A.</p>", Children: []SiteChapter{
		{Title: "语义化版本", Filename: "ch01/semver.html", Content: "<p>B.</p>", Depth: 1},
		{Title: "本章小结", Filename: "ch01/summary.html", Content: "<p>C.</p>", Depth: 1},
	}})
	gen.AddChapter(SiteChapter{Title: "第二章 发布", Filename: "ch02/index.html", Content: "<p>D.</p>", Children: []SiteChapter{
		{Title: "本章小结", Filename: "ch02/summary.html", Content: "<p>E.</p>", Depth: 1},
	}})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	for file, want := range map[string]string{
		"ch01/summary.html": "本章小结 - 第一章 版本 - 发布工程指南",
		"ch02/summary.html": "本章小结 - 第二章 发布 - 发布工程指南",
		"ch01/semver.html":  "语义化版本 - 发布工程指南",
	} {
		page := readSiteFile(t, dir, file)
		if !strings.Contains(page, "<title>"+want+"</title>") {
			t.Errorf("%s: want <title>%s</title>", file, want)
		}
		if !strings.Contains(page, `<meta property="og:title" content="`+want+`">`) {
			t.Errorf("%s: og:title should be %q", file, want)
		}
	}
}

func TestPageHeadTitlesKeepsTopLevelDuplicates(t *testing.T) {
	got := pageHeadTitles([]SiteChapter{
		{Title: "Notes", Filename: "a.html"},
		{Title: "Notes", Filename: "b.html"},
		{Title: "Notes", Filename: "c.html", Children: []SiteChapter{{Title: "Notes", Filename: "c/notes.html"}}},
	})
	for file, want := range map[string]string{"a.html": "Notes", "b.html": "Notes", "c/notes.html": "Notes"} {
		if got[file] != want {
			t.Errorf("%s: got %q, want %q", file, got[file], want)
		}
	}
}
