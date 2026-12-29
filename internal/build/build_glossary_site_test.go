package build

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/toc"
)

func TestWorkingNotesDoNotEnterSiteMetadataOrSearch(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	t.Setenv("MDPRESS_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	const note = "---\ngenerated_by: mdpress-assistant\n---\n"
	writeTestFile(t, filepath.Join(root, "SUMMARY.md"), "* [Intro](intro.md)\n")
	writeTestFile(t, filepath.Join(root, "intro.md"), "# Intro\n\nThe public term is API.\n")
	writeTestFile(t, filepath.Join(root, "README.md"), note+"# PrivateBookTitle\nAuthor: PrivateAuthor\n")
	writeTestFile(t, filepath.Join(root, "GLOSSARY.md"), note+"## API\n\nPrivateGlossaryDefinition\n")
	if err := Build(t.Context(), Options{Source: root, Formats: "site", Output: out, Run: RunSettings{Quiet: true}}, discardLogger()); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"index.html", "site.json", "search-index.json"} {
		if data := readProjectFile(t, out, file); strings.Contains(data, "PrivateBookTitle") ||
			strings.Contains(data, "PrivateAuthor") || strings.Contains(data, "PrivateGlossaryDefinition") {
			t.Errorf("working note leaked into %s", file)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "glossary.html")); !os.IsNotExist(err) {
		t.Fatalf("unexpected glossary page: %v", err)
	}
}

func TestAuthoredGlossaryLinksRemainDistinctFromTerms(t *testing.T) {
	cfg := writeGlossaryBook(t)
	cfg.Chapters = append(cfg.Chapters, config.ChapterDef{Title: "Glossary", File: "notes.md"})
	writeTestFile(t, filepath.Join(cfg.BaseDir(), "intro.md"), "# Intro\n\n[Local](#glossary-api) [Notes](notes.md) [Title](notes.md#glossary)\n\n## Glossary API\n\nAPI.\n")
	writeTestFile(t, filepath.Join(cfg.BaseDir(), "notes.md"), "# Glossary\n\nWritten by the author.\n")
	dir := t.TempDir()
	if err := executeBuildForConfig(t.Context(), cfg, localResources(), []string{"html", "site"}, filepath.Join(dir, "manual"), "", discardLogger()); err != nil {
		t.Fatal(err)
	}
	for file, links := range map[string][]string{
		"manual.html":            {`href="#glossary-2">Notes`, `href="#glossary-2">Title`, `href="#glossary--glossary-api" class="glossary-term"`},
		"manual_site/index.html": {`href="notes.html#glossary">Title`, `href="glossary.html#glossary-api" class="glossary-term"`},
	} {
		html := readProjectFile(t, dir, file)
		for _, link := range append(links, `href="#glossary-api">Local`) {
			if !strings.Contains(html, link) {
				t.Errorf("%s must distinguish the author's own targets from the glossary appendix, missing %s", file, link)
			}
		}
	}
}

// TestBuildSiteChapterTreeKeepsSynthesizedGlossary pins the fix for the dead
// glossary links on every published site: buildSiteChapterTree walked
// cfg.Chapters, and the glossary appendix has no ChapterDef, so it was dropped
// — the build injected "#glossary-term" links into every chapter and then
// never published the page they point at.
func TestBuildSiteChapterTreeKeepsSynthesizedGlossary(t *testing.T) {
	defs := []config.ChapterDef{{Title: "One", File: "one.md"}}
	chapters := []renderer.ChapterHTML{
		{Title: "One", ID: "one", Content: "<p>body</p>"},
		{Title: glossaryChapterTitle, ID: glossaryChapterID, Content: `<dt id="glossary-api">API</dt>`},
	}
	chapterFiles := []string{"one.md", ""}
	pages := []string{"one.html", siteGlossaryPageName}

	tree := buildSiteChapterTree(defs, chapters, chapterFiles, pages, nil)
	if len(tree) != 2 {
		t.Fatalf("expected the glossary to be published as a page, got %d chapters: %+v", len(tree), tree)
	}
	if tree[1].ID != glossaryChapterID {
		t.Errorf("trailing site chapter = %q, want %q", tree[1].ID, glossaryChapterID)
	}
	if tree[1].Filename != siteGlossaryPageName {
		t.Errorf("glossary page filename = %q, want %q", tree[1].Filename, siteGlossaryPageName)
	}
}

// TestResolveSiteGlossaryPageRepointsTermLinks covers the other half of the
// dead-link defect: the term links are same-document ("#glossary-api"), which
// is right for the PDF and the single-file HTML but points at the chapter the
// reader is already on once every chapter is its own page.
func TestResolveSiteGlossaryPageRepointsTermLinks(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{Title: "One", ID: "one", Content: `<p><a href="#glossary-api">API</a></p>`},
		{Title: "Deep", ID: "deep", Content: `<p><a href="#glossary-api">API</a></p>`},
		{Title: glossaryChapterTitle, ID: glossaryChapterID, Content: `<dt id="glossary-api">API</dt>`},
	}
	chapterFiles := []string{"one.md", "guide/deep.md", ""}
	pages := []string{"one.html", "guide/deep.html", "ch_002.html"}

	got, gotPages := withGlossaryPage(chapters, chapterFiles, pages)

	if gotPages[2] != siteGlossaryPageName {
		t.Errorf("glossary page = %q, want %q", gotPages[2], siteGlossaryPageName)
	}
	if want := `href="glossary.html#glossary-api"`; !strings.Contains(got[0].Content, want) {
		t.Errorf("top-level chapter should link to %s, got %q", want, got[0].Content)
	}
	if want := `href="../glossary.html#glossary-api"`; !strings.Contains(got[1].Content, want) {
		t.Errorf("nested chapter should link to %s, got %q", want, got[1].Content)
	}
	// The glossary page's own definition anchors must stay where they are.
	if !strings.Contains(got[2].Content, `<dt id="glossary-api">`) {
		t.Errorf("glossary page content was rewritten: %q", got[2].Content)
	}
	// The caller's slices are reused across a two-pass site generation, so
	// rewriting must not mutate them in place.
	if pages[2] != "ch_002.html" || strings.Contains(chapters[0].Content, "glossary.html") {
		t.Error("resolveSiteGlossaryPage mutated its inputs")
	}
}

// TestResolveSiteGlossaryPageAvoidsACaseOnlyClash keeps the generated
// glossary off glossary.html when the book has its own GLOSSARY.html: on a
// Mac's disk the two are one file, so built there the term links pointed at
// a page that a case-sensitive web host would not find.
func TestResolveSiteGlossaryPageAvoidsACaseOnlyClash(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{Title: "One", ID: "one", Content: `<p><a href="#glossary-api">API</a></p>`},
		{Title: "Glossary", ID: "glossary-chapter", Content: `<p>Terms</p>`},
		{Title: glossaryChapterTitle, ID: glossaryChapterID, Content: `<dt id="glossary-api">API</dt>`},
	}
	pages := []string{"one.html", "GLOSSARY.html", "ch_002.html"}
	got, gotPages := withGlossaryPage(chapters, []string{"one.md", "GLOSSARY.md", ""}, pages)
	if gotPages[2] != "ch_002.html" {
		t.Errorf("generated glossary page = %q, want it kept off a name GLOSSARY.html shares", gotPages[2])
	}
	if want := `href="ch_002.html#glossary-api"`; !strings.Contains(got[0].Content, want) {
		t.Errorf("term link should point at %s, got %q", want, got[0].Content)
	}
}

// TestBuildSiteChapterTreeSetsSourcePath covers the "Edit this page" links:
// SourcePath was never populated, so site.go reverse-derived the source from
// the sanitized page filename and any chapter path with a space in it shipped
// a link that 404s on GitHub.
func TestBuildSiteChapterTreeSetsSourcePath(t *testing.T) {
	defs := []config.ChapterDef{{
		Title: "Guide",
		File:  "user guide/README.md",
		Sections: []config.ChapterDef{
			{Title: "Deep", File: "user guide/deep.md"},
		},
	}}
	chapters := []renderer.ChapterHTML{
		{Title: "Guide", ID: "guide"},
		{Title: "Deep", ID: "deep"},
	}
	chapterFiles := []string{"user guide/README.md", "user guide/deep.md"}
	pages := []string{"userguide/index.html", "userguide/deep.html"}

	tree := buildSiteChapterTree(defs, chapters, chapterFiles, pages, nil)
	if len(tree) != 1 || len(tree[0].Children) != 1 {
		t.Fatalf("unexpected tree shape: %+v", tree)
	}
	if tree[0].SourcePath != "user guide/README.md" {
		t.Errorf("SourcePath = %q, want %q", tree[0].SourcePath, "user guide/README.md")
	}
	if tree[0].Children[0].SourcePath != "user guide/deep.md" {
		t.Errorf("nested SourcePath = %q, want %q", tree[0].Children[0].SourcePath, "user guide/deep.md")
	}
}

func TestRelativeSitePage(t *testing.T) {
	tests := []struct {
		from, to, want string
	}{
		{"index.html", "glossary.html", "glossary.html"},
		{"one.html", "glossary.html", "glossary.html"},
		{"guide/deep.html", "glossary.html", "../glossary.html"},
		{"a/b/c.html", "glossary.html", "../../glossary.html"},
	}
	for _, tt := range tests {
		if got := relativeSitePage(tt.from, tt.to); got != tt.want {
			t.Errorf("relativeSitePage(%q, %q) = %q, want %q", tt.from, tt.to, got, tt.want)
		}
	}
}

// TestTOCHeadingsForBookIncludesGlossary pins the printed contents: the
// glossary was printed in the PDF and listed in its bookmarks but missing from
// the table of contents, which in a printed book is the only index there is.
func TestTOCHeadingsForBookIncludesGlossary(t *testing.T) {
	all := []toc.HeadingInfo{
		{Level: 1, Text: "One", ID: "one"},
		{Level: 2, Text: "Sub", ID: "sub"},
	}

	got := tocHeadingsForBook(all, true, 0)
	if len(got) != 3 || got[2].Text != glossaryChapterTitle || got[2].ID != glossaryChapterID {
		t.Fatalf("glossary heading missing from the TOC: %+v", got)
	}
	if got[2].Level != 1 {
		t.Errorf("glossary should be a top-level TOC entry, got level %d", got[2].Level)
	}

	// A book without a GLOSSARY.md must not grow a phantom entry, and the
	// depth cap still applies to everything.
	if got := tocHeadingsForBook(all, false, 0); len(got) != 2 {
		t.Errorf("no glossary should mean no extra entry, got %+v", got)
	}
	if got := tocHeadingsForBook(all, true, 1); len(got) != 2 || got[1].ID != glossaryChapterID {
		t.Errorf("toc_max_depth 1 should keep both level-1 entries, got %+v", got)
	}

	// The caller reuses allHeadings for other outputs.
	if len(all) != 2 {
		t.Error("tocHeadingsForBook mutated allHeadings")
	}
}

// withGlossaryPage is what a site does with its chapters' links and names.
func withGlossaryPage(chapters []renderer.ChapterHTML, files, pages []string) ([]renderer.ChapterHTML, []string) {
	links := newSiteLinks(chapters, files, pages)
	pages = resolveSiteGlossaryPage(chapters, files, pages, links, "")
	return linksRewritten(links, chapters), pages
}

func rewriteForSite(chapters []renderer.ChapterHTML, files, pages []string) []renderer.ChapterHTML {
	return linksRewritten(newSiteLinks(chapters, files, pages), chapters)
}

func linksRewritten(links *siteLinks, chapters []renderer.ChapterHTML) []renderer.ChapterHTML {
	out := slices.Clone(chapters)
	for i := range out {
		out[i].Content = links.rewrite(i, out[i].Content)
	}
	return out
}

func TestGlossaryKeepsStandaloneBook(t *testing.T) {
	for _, tc := range []struct{ chapter, book, want string }{
		{"start.html", "Glossary.html", "ch_001.html"},
		{"glossary.html", "ch_001.html", "glossary-2.html"},
	} {
		chapters := []renderer.ChapterHTML{{ID: "start"}, {ID: glossaryChapterID}}
		files, pages := []string{"start.md", ""}, []string{tc.chapter, "ch_001.html"}
		links := newSiteLinks(chapters, files, pages)
		got := resolveSiteGlossaryPage(chapters, files, pages, links, tc.book)
		if got[1] != tc.want || links.glossaryPages[0] != tc.want {
			t.Errorf("standalone %q: pages %v, term links %v", tc.book, got, links.glossaryPages)
		}
	}
}
