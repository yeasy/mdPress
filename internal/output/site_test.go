package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// TestSiteGeneratorIndexPage verifies that index.html renders the first chapter
// directly (no HTTP redirect) so the SPA loads instantly at the site root.
func TestSiteGeneratorIndexPage(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	// Add a chapter with explicit filename.
	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.html",
		Content:  "<h1>Chapter 1</h1>",
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Verify index.html exists.
	indexPath := filepath.Join(dir, "index.html")
	data, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("index.html not created: %v", err)
	}

	indexHTML := string(data)

	if !strings.Contains(indexHTML, "<!DOCTYPE html>") {
		t.Error("index.html should be valid HTML")
	}
	// The page should embed the first chapter's content, not a redirect.
	if !strings.Contains(indexHTML, "Chapter 1") {
		t.Error("index.html should contain the first chapter content")
	}
	// The SPA router should recognize ch1.html as the active file.
	if !strings.Contains(indexHTML, `class="sidebar-home-link" href="index.html"`) {
		t.Error("index.html should point the sidebar title to index.html")
	}
	if strings.Contains(indexHTML, `<span class="bc-sep">›</span>`) {
		t.Error("index.html should not render an extra breadcrumb segment for the first chapter")
	}
	if strings.Contains(indexHTML, `href="../index.html"`) {
		t.Error("index.html should not use parent-directory home links")
	}
	// No meta-refresh redirect.
	if strings.Contains(indexHTML, "meta http-equiv=\"refresh\"") {
		t.Error("index.html must not use a meta-refresh redirect")
	}
}

func TestReaderContentsManifest(t *testing.T) {
	meta := SiteMeta{Title: "Test Book", Subtitle: "A guide", Author: "Author", Language: "en-US"}
	chapters := []SiteChapter{
		{Title: "Introduction", Filename: "README.html"},
		{
			Title: "1. Getting started", Filename: "part1/index.html", Section: "Basics",
			Headings: []SiteNavHeading{{Title: "In this chapter", ID: "section"}},
			Children: []SiteChapter{
				{Title: "1.1 Setup & tools", Filename: "part1/setup.html"},
				{Title: "1.2 First steps", Filename: "part1/first.html"},
			},
		},
		{Title: "2. Going further", Filename: "further.html"},
	}
	const expected = `{
		"title": "Test Book",
		"subtitle": "A guide",
		"author": "Author",
		"chapters": [
			{"title": "Basics", "children": [
				{
					"title": "1. Getting started", "chapter": "part1/index.html",
					"children": [
						{"title": "1.1 Setup & tools", "chapter": "part1/setup.html"},
						{"title": "1.2 First steps", "chapter": "part1/first.html"}
					]
				},
				{"title": "2. Going further", "chapter": "further.html"}
			]}
		]
	}`
	for _, tc := range []struct {
		name        string
		preview     bool
		native      bool
		singleFile  bool
		wantOutline bool
	}{
		{name: "desktop", preview: true, native: true, wantOutline: true},
		{name: "book preview", preview: true, wantOutline: true},
		{name: "single file preview", preview: true, singleFile: true},
		{name: "published site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gen := NewSiteGenerator(meta)
			gen.Chapters = chapters
			gen.ReadingPreview = tc.preview
			gen.NativeSidebar = tc.native
			gen.ReadingFile = tc.singleFile
			dir := t.TempDir()
			if err := gen.Generate(dir); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"index.html", "part1/setup.html"} {
				page, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				for _, element := range []string{`class="sidebar"`, `class="sidebar-toggle"`} {
					if strings.Contains(string(page), element) == tc.native {
						t.Fatalf("%s: unexpected sidebar state for %s", name, element)
					}
				}
			}
			data, err := os.ReadFile(filepath.Join(dir, "reader-contents.json"))
			if !tc.wantOutline {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("unexpected reader contents file: %s (%v)", data, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(expected), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("reader contents = %s\nwant %s", data, expected)
			}
		})
	}
}

// TestReaderContentsGroupsByFolder pins that a book with no group labels
// whose chapters live in folders folds by folder in the desktop sidebar,
// while chapters at the book root stay at the top level.
func TestReaderContentsGroupsByFolder(t *testing.T) {
	chapters := []SiteChapter{
		{Title: "Intro", Filename: "intro.html", SourcePath: "intro.md"},
		{Title: "A", Filename: "2023/a.html", SourcePath: "2023/a.md"},
		{Title: "B", Filename: "2023/b.html", SourcePath: "2023/b.md"},
		{Title: "C", Filename: "2024/c.html", SourcePath: "2024/c.md"},
		{Title: "Outro", Filename: "outro.html", SourcePath: "outro.md"},
	}
	got, err := json.Marshal(readerContentsEntries(chapters, 0))
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"title":"Intro","chapter":"intro.html"},` +
		`{"title":"2023","children":[{"title":"A","chapter":"2023/a.html"},{"title":"B","chapter":"2023/b.html"}]},` +
		`{"title":"2024","children":[{"title":"C","chapter":"2024/c.html"}]},` +
		`{"title":"Outro","chapter":"outro.html"}]`
	if string(got) != want {
		t.Errorf("reader contents = %s\nwant %s", got, want)
	}

	// One folder is not worth a group.
	single := []SiteChapter{
		{Title: "A", Filename: "docs/a.html", SourcePath: "docs/a.md"},
		{Title: "B", Filename: "docs/b.html", SourcePath: "docs/b.md"},
	}
	if entries := readerContentsEntries(single, 0); len(entries) != 2 || len(entries[0].Children) != 0 {
		t.Errorf("single-folder book grouped: %+v", entries)
	}

	// A nested list keeps the shape its author gave it.
	nested := []SiteChapter{
		{Title: "Part 1", Filename: "part1/index.html", SourcePath: "part1/README.md",
			Children: []SiteChapter{{Title: "1.1", Filename: "part1/a.html", SourcePath: "part1/a.md"}}},
		{Title: "Part 2", Filename: "part2/index.html", SourcePath: "part2/README.md"},
	}
	if entries := readerContentsEntries(nested, 0); len(entries) != 2 || entries[0].Chapter != "part1/index.html" {
		t.Errorf("nested book regrouped by folder: %+v", entries)
	}
}

// TestSiteAccessibilityStringsAreLocalized pins that the accessibility layer —
// the skip link and the aria-labels a screen reader announces for the first
// controls a keyboard user reaches — tracks book.language like the rest of the
// UI, instead of staying hardcoded English on a translated site.
func TestSiteAccessibilityStringsAreLocalized(t *testing.T) {
	render := func(t *testing.T, lang string) string {
		t.Helper()
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{Title: "手册", Author: "作者", Language: lang})
		gen.AddChapter(SiteChapter{Title: "第一章", ID: "ch1", Filename: "ch1.html", Content: "<h1>第一章</h1>"})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate(%s): %v", lang, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "index.html"))
		if err != nil {
			t.Fatalf("read index.html: %v", err)
		}
		return string(data)
	}

	zh := render(t, "zh-CN")
	for _, want := range []string{"跳到正文", "切换导航菜单"} {
		if !strings.Contains(zh, want) {
			t.Errorf("zh site is missing localized a11y label %q", want)
		}
	}
	if strings.Contains(zh, "Skip to content") {
		t.Error("zh site still contains the hardcoded English skip link")
	}

	// English keeps the original wording.
	en := render(t, "en-US")
	for _, want := range []string{"Skip to content", `aria-label="Toggle navigation menu"`} {
		if !strings.Contains(en, want) {
			t.Errorf("en site is missing a11y label %q", want)
		}
	}
}

// TestSiteGeneratorPrevNextNavigation creates 3 chapters and verifies each page has correct prev/next links.
func TestSiteGeneratorPrevNextNavigation(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	// Add 3 chapters
	for i := 1; i <= 3; i++ {
		gen.AddChapter(SiteChapter{
			Title:    fmt.Sprintf("Chapter %d", i),
			ID:       fmt.Sprintf("ch%d", i),
			Filename: fmt.Sprintf("ch%d.html", i),
			Content:  fmt.Sprintf("<h1>Chapter %d</h1>", i),
		})
	}

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Test first page: no prev, has next
	ch1Data, err := os.ReadFile(filepath.Join(dir, "ch1.html"))
	if err != nil {
		t.Fatalf("read ch1.html failed: %v", err)
	}
	ch1HTML := string(ch1Data)

	// First page should not have a prev link
	if strings.Contains(ch1HTML, `href="ch0.html"`) {
		t.Error("first page should not have a previous link")
	}
	// But should have a next link (relative, so subpath/file:// hosting works)
	if !strings.Contains(ch1HTML, `class="next" href="ch2.html"`) {
		t.Error("first page should link to next page (ch2.html)")
	}
	if !strings.Contains(ch1HTML, "Chapter 2") {
		t.Error("first page should show next page title (Chapter 2)")
	}

	// Test middle page: has both prev and next
	ch2Data, err := os.ReadFile(filepath.Join(dir, "ch2.html"))
	if err != nil {
		t.Fatalf("read ch2.html failed: %v", err)
	}
	ch2HTML := string(ch2Data)

	if !strings.Contains(ch2HTML, `class="prev" href="ch1.html"`) {
		t.Error("middle page should have a previous link to ch1.html")
	}
	if !strings.Contains(ch2HTML, "Chapter 1") {
		t.Error("middle page should show previous page title (Chapter 1)")
	}
	if !strings.Contains(ch2HTML, `class="next" href="ch3.html"`) {
		t.Error("middle page should have a next link to ch3.html")
	}
	if !strings.Contains(ch2HTML, "Chapter 3") {
		t.Error("middle page should show next page title (Chapter 3)")
	}

	// Test last page: has prev, no next
	ch3Data, err := os.ReadFile(filepath.Join(dir, "ch3.html"))
	if err != nil {
		t.Fatalf("read ch3.html failed: %v", err)
	}
	ch3HTML := string(ch3Data)

	if !strings.Contains(ch3HTML, `class="prev" href="ch2.html"`) {
		t.Error("last page should have a previous link to ch2.html")
	}
	if !strings.Contains(ch3HTML, "Chapter 2") {
		t.Error("last page should show previous page title (Chapter 2)")
	}
	// Last page should not have a next link
	if strings.Contains(ch3HTML, `class="next" href="ch4.html"`) {
		t.Error("last page should not have a next link")
	}
}

func TestSiteGeneratorCurrentFileUsesRelativePath(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "chapter-1/index.html",
		Content:  "<h1>Chapter 1</h1>",
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	pageData, err := os.ReadFile(filepath.Join(dir, "chapter-1", "index.html"))
	if err != nil {
		t.Fatalf("read nested page failed: %v", err)
	}

	if !strings.Contains(string(pageData), `activeFile: "chapter-1\/index.html"`) {
		t.Error("page script should keep the full relative path for the active file")
	}
}

// TestSiteGeneratorFlattenNestedChapters creates chapters with children and verifies flattenChapters produces correct order and count.
func TestSiteGeneratorFlattenNestedChapters(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	// Create a chapter hierarchy: Ch1 (with Ch1.1 and Ch1.2), Ch2
	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.html",
		Content:  "<h1>Chapter 1</h1>",
		Children: []SiteChapter{
			{
				Title:    "Chapter 1.1",
				ID:       "ch1.1",
				Filename: "ch1.1.html",
				Content:  "<h1>Chapter 1.1</h1>",
			},
			{
				Title:    "Chapter 1.2",
				ID:       "ch1.2",
				Filename: "ch1.2.html",
				Content:  "<h1>Chapter 1.2</h1>",
			},
		},
	})
	gen.AddChapter(SiteChapter{
		Title:    "Chapter 2",
		ID:       "ch2",
		Filename: "ch2.html",
		Content:  "<h1>Chapter 2</h1>",
	})

	// Call flattenChapters (unexported, but testable since we're in the same package)
	flattened := gen.flattenChapters(gen.Chapters)

	// Should have 4 pages total: ch1, ch1.1, ch1.2, ch2
	if len(flattened) != 4 {
		t.Errorf("flattenChapters should return 4 pages, got %d", len(flattened))
	}

	// Verify order
	expectedTitles := []string{"Chapter 1", "Chapter 1.1", "Chapter 1.2", "Chapter 2"}
	for i, chapter := range flattened {
		if chapter.Title != expectedTitles[i] {
			t.Errorf("page %d: expected title %q, got %q", i, expectedTitles[i], chapter.Title)
		}
	}

	// Verify filenames
	expectedFilenames := []string{"ch1.html", "ch1.1.html", "ch1.2.html", "ch2.html"}
	for i, chapter := range flattened {
		if chapter.Filename != expectedFilenames[i] {
			t.Errorf("page %d: expected filename %q, got %q", i, expectedFilenames[i], chapter.Filename)
		}
	}
}

// TestSiteGeneratorAutoFilenames adds chapters without filenames and verifies they get auto-assigned filenames.
func TestSiteGeneratorAutoFilenames(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	// Add chapters without explicit filenames
	gen.AddChapter(SiteChapter{
		Title:   "Chapter 1",
		ID:      "ch1",
		Content: "<h1>Chapter 1</h1>",
		// Filename intentionally omitted
	})
	gen.AddChapter(SiteChapter{
		Title:   "Chapter 2",
		ID:      "ch2",
		Content: "<h1>Chapter 2</h1>",
		// Filename intentionally omitted
	})
	gen.AddChapter(SiteChapter{
		Title:   "Chapter 3",
		ID:      "ch3",
		Content: "<h1>Chapter 3</h1>",
		// Filename intentionally omitted
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Verify auto-assigned filenames exist
	expectedFiles := []string{"page_0.html", "page_1.html", "page_2.html", "index.html"}
	for _, filename := range expectedFiles {
		filePath := filepath.Join(dir, filename)
		if _, err := os.Stat(filePath); err != nil {
			t.Errorf("expected file %s not created: %v", filename, err)
		}
	}

	// Verify the pages link to each other with auto-assigned filenames
	page0Data, err := os.ReadFile(filepath.Join(dir, "page_0.html"))
	if err != nil {
		t.Fatalf("read page_0.html failed: %v", err)
	}
	page0HTML := string(page0Data)

	if !strings.Contains(page0HTML, `class="next" href="page_1.html"`) {
		t.Error("page_0.html should link to page_1.html")
	}
}

// TestSiteGeneratorBranchActive tests isChapterBranchActive: a chapter that is the active file should return true.
// A chapter whose child is active should also return true. Unrelated chapters should return false.
func TestSiteGeneratorBranchActive(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	// Create a hierarchy for testing
	parent := SiteChapter{
		Title:    "Parent",
		ID:       "parent",
		Filename: "parent.html",
		Children: []SiteChapter{
			{
				Title:    "Child 1",
				ID:       "child1",
				Filename: "child1.html",
			},
			{
				Title:    "Child 2",
				ID:       "child2",
				Filename: "child2.html",
			},
		},
	}

	sibling := SiteChapter{
		Title:    "Sibling",
		ID:       "sibling",
		Filename: "sibling.html",
	}

	gen.AddChapter(parent)
	gen.AddChapter(sibling)

	// Test 1: parent chapter itself is active
	if !gen.isChapterBranchActive(parent, "parent.html") {
		t.Error("parent chapter should be active when its own filename is active")
	}

	// Test 2: parent chapter is active when a child is active
	if !gen.isChapterBranchActive(parent, "child1.html") {
		t.Error("parent chapter should be active when child1.html is active")
	}
	if !gen.isChapterBranchActive(parent, "child2.html") {
		t.Error("parent chapter should be active when child2.html is active")
	}

	// Test 3: sibling chapter is not active when parent or children are active
	if gen.isChapterBranchActive(sibling, "parent.html") {
		t.Error("sibling chapter should not be active when parent is active")
	}
	if gen.isChapterBranchActive(sibling, "child1.html") {
		t.Error("sibling chapter should not be active when child1.html is active")
	}

	// Test 4: unrelated file doesn't make any chapter active
	if gen.isChapterBranchActive(parent, "unrelated.html") {
		t.Error("parent chapter should not be active for unrelated files")
	}
	if gen.isChapterBranchActive(sibling, "unrelated.html") {
		t.Error("sibling chapter should not be active for unrelated files")
	}
}

// TestSiteGeneratorHeadingsInSidebar adds chapters with headings and verifies sidebar contains heading links.
func TestSiteGeneratorHeadingsInSidebar(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	// Add a chapter with nested headings
	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.html",
		Content:  "<h1>Chapter 1</h1><h2 id=\"sec-1\">Section 1</h2><h3 id=\"subsec-1\">Subsection 1</h3><h2 id=\"sec-2\">Section 2</h2>",
		Headings: []SiteNavHeading{
			{
				Title: "Section 1",
				ID:    "sec-1",
				Children: []SiteNavHeading{
					{
						Title: "Subsection 1",
						ID:    "subsec-1",
					},
				},
			},
			{
				Title: "Section 2",
				ID:    "sec-2",
			},
		},
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Read the generated page
	pagePath := filepath.Join(dir, "ch1.html")
	data, err := os.ReadFile(pagePath)
	if err != nil {
		t.Fatalf("read page failed: %v", err)
	}
	html := string(data)

	// With maxSidebarHeadingDepth = 0, NO in-page headings should appear
	// in the sidebar — only chapter titles are shown.
	if strings.Contains(html, `href="ch1.html#sec-1"`) {
		t.Error("sidebar should NOT contain heading links when maxSidebarHeadingDepth is 0")
	}
	if strings.Contains(html, `href="ch1.html#subsec-1"`) {
		t.Error("sidebar should NOT contain sub-heading links when maxSidebarHeadingDepth is 0")
	}

	// Chapter-level content (Section 1, Section 2) still appears in page body
	if !strings.Contains(html, "Section 1") {
		t.Error("page content should contain 'Section 1' text")
	}
	if !strings.Contains(html, "Section 2") {
		t.Error("page content should contain 'Section 2' text")
	}
}

// TestSiteGeneratorLanguageAttribute verifies the generated HTML has the correct lang attribute from SiteMeta.Language.
func TestSiteGeneratorLanguageAttribute(t *testing.T) {
	tests := []struct {
		lang string
		name string
	}{
		{"en-US", "English (US)"},
		{"fr-FR", "French"},
		{"zh-CN", "Chinese (Simplified)"},
		{"ja-JP", "Japanese"},
		{"", "Empty language"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()

			gen := NewSiteGenerator(SiteMeta{
				Title:    "Test Book",
				Author:   "Author",
				Language: tt.lang,
			})
			gen.AddChapter(SiteChapter{
				Title:    "Chapter 1",
				ID:       "ch1",
				Filename: "ch1.html",
				Content:  "<h1>Chapter 1</h1>",
			})

			if err := gen.Generate(dir); err != nil {
				t.Fatalf("Generate failed: %v", err)
			}

			pagePath := filepath.Join(dir, "ch1.html")
			data, err := os.ReadFile(pagePath)
			if err != nil {
				t.Fatalf("read page failed: %v", err)
			}
			html := string(data)

			// Verify lang attribute exists in the html tag
			if tt.lang == "" {
				// If language is empty, it should still have the lang attribute with the value
				if !strings.Contains(html, `<html lang=""`) {
					t.Error("html tag should have lang attribute even if empty")
				}
			} else {
				langAttr := fmt.Sprintf(`<html lang="%s"`, tt.lang)
				if !strings.Contains(html, langAttr) {
					t.Errorf("html tag should have lang=\"%s\"", tt.lang)
				}
			}
		})
	}
}

// TestSiteGeneratorMermaidScript adds chapter content containing mermaid diagrams and verifies the page output contains the mermaid script loading code.
func TestSiteGeneratorMermaidScript(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	// Add a chapter with mermaid diagram
	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.html",
		Content: `<h1>Chapter 1</h1>
<div class="mermaid">
graph TD
    A[Start] --> B[Process]
    B --> C[End]
</div>`,
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	html := readSiteBundle(t, dir, "ch1.html")

	// Verify the mermaid script loading code is present
	if !strings.Contains(html, "ensureMermaid") {
		t.Error("page should contain ensureMermaid function")
	}
	if !strings.Contains(html, "window.mermaid") {
		t.Error("page should reference window.mermaid")
	}
	if !strings.Contains(html, `class="mermaid"`) {
		t.Error("page should contain the mermaid diagram element")
	}

	// Verify the mermaid diagram content is preserved
	if !strings.Contains(html, "graph TD") {
		t.Error("page should contain the mermaid diagram content")
	}
	if !strings.Contains(html, "Start") {
		t.Error("page should contain mermaid diagram text 'Start'")
	}
}

func TestSiteGeneratorMarkdownAndLLMSOutputs(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "LLMS Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.html",
		Content: `<h1>Chapter 1</h1>
<p>Visit <a href="https://example.com">Example</a>.</p>
<figure>
  <img src="cover.png" alt="Cover art">
  <figcaption>Figure caption</figcaption>
</figure>
<div class="mermaid">graph TD; A-->B;</div>`,
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	html := readSiteBundle(t, dir, "ch1.html")
	if !strings.Contains(html, `class="sidebar-home-link"`) {
		t.Error("sidebar title should be a home link")
	}
	if !strings.Contains(html, `class="search-status"`) {
		t.Error("search modal should include a result status element")
	}
	if !strings.Contains(html, "mdpress-recent-pages") {
		t.Error("search script should persist recent pages")
	}
	if !strings.Contains(html, "pathMatch") {
		t.Error("search script should rank breadcrumb path matches")
	}
	// The 20-result cap must be applied after ranking, not as a scan cutoff:
	// truncating the scan dropped title matches in favor of the first body
	// hits in document order, and reported the truncated count as the total.
	if strings.Contains(html, "if (matches.length >= 20) break;") {
		t.Error("search script must not truncate the scan before ranking")
	}
	if !strings.Contains(html, "matches = ranked.flat().slice(0, 20)") {
		t.Error("search script should cap the rendered results after ranking")
	}
	if !strings.Contains(html, "updateSearchStatus(pending ? __ui.searchPending : totalMatches)") {
		t.Error("search status should report the true match count, not the capped one")
	}
	if !strings.Contains(html, "Ctrl/⌘ K") {
		t.Error("search shortcut label should show Ctrl/⌘ K")
	}
	if !strings.Contains(html, "figcaption") {
		t.Error("template should center figure captions by default")
	}
	if !strings.Contains(html, ".mermaid") {
		t.Error("template should include Mermaid centering styles")
	}

	for _, path := range []string{"ch1.html.md", "index.html.md", "llms.txt", "llms-full.txt"} {
		if _, err := os.Stat(filepath.Join(dir, path)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s should not be generated anymore", path)
		}
	}
}

func TestSiteGeneratorCDNScriptDedupingAndReplay(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.html",
		Content:  `<div class="mermaid">graph TD; A-->B;</div><div class="math">x</div>`,
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	html := readSiteBundle(t, dir, "ch1.html")

	if !strings.Contains(html, "existing.dataset.mdpressLoaded === 'true'") {
		t.Error("page should replay CDN callbacks after the script has loaded")
	}
	if !strings.Contains(html, "existing.addEventListener('load', onReady, { once: true });") {
		t.Error("page should queue CDN callbacks while the script is still loading")
	}
	if !strings.Contains(html, "tag.replace(/[A-Z]/g") {
		t.Error("page should normalize camelCase tags to data attributes")
	}
}

// TestFlattenChaptersEmpty tests flattenChapters with an empty input slice.
func TestFlattenChaptersEmpty(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	result := gen.flattenChapters([]SiteChapter{})

	if len(result) != 0 {
		t.Errorf("flattenChapters with empty input should return empty slice, got %d items", len(result))
	}
}

// TestFlattenChaptersSingleChapter tests flattenChapters with a single chapter (no children).
func TestFlattenChaptersSingleChapter(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	input := []SiteChapter{
		{
			Title:    "Chapter 1",
			ID:       "ch1",
			Filename: "ch1.html",
			Content:  "<h1>Chapter 1</h1>",
			Depth:    0,
		},
	}

	result := gen.flattenChapters(input)

	if len(result) != 1 {
		t.Errorf("flattenChapters with single chapter should return 1 item, got %d", len(result))
	}

	if result[0].Title != "Chapter 1" {
		t.Errorf("expected title 'Chapter 1', got %q", result[0].Title)
	}
	if result[0].Filename != "ch1.html" {
		t.Errorf("expected filename 'ch1.html', got %q", result[0].Filename)
	}
	if result[0].Depth != 0 {
		t.Errorf("expected Depth 0, got %d", result[0].Depth)
	}
}

// TestFlattenChaptersNestedWithHeadings tests flattenChapters preserves Depth and Headings in nested chapters (T38 fix).
func TestFlattenChaptersNestedWithHeadings(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	input := []SiteChapter{
		{
			Title:    "Chapter 1",
			ID:       "ch1",
			Filename: "ch1.html",
			Content:  "<h1>Chapter 1</h1>",
			Depth:    0,
			Headings: []SiteNavHeading{
				{
					Title: "Section 1.1",
					ID:    "sec-1.1",
				},
			},
			Children: []SiteChapter{
				{
					Title:    "Chapter 1.1",
					ID:       "ch1.1",
					Filename: "ch1.1.html",
					Content:  "<h1>Chapter 1.1</h1>",
					Depth:    1,
					Headings: []SiteNavHeading{
						{
							Title: "Section 1.1.1",
							ID:    "sec-1.1.1",
						},
					},
				},
				{
					Title:    "Chapter 1.2",
					ID:       "ch1.2",
					Filename: "ch1.2.html",
					Content:  "<h1>Chapter 1.2</h1>",
					Depth:    1,
					Headings: []SiteNavHeading{
						{
							Title: "Section 1.2.1",
							ID:    "sec-1.2.1",
						},
					},
				},
			},
		},
	}

	result := gen.flattenChapters(input)

	if len(result) != 3 {
		t.Errorf("flattenChapters should return 3 items, got %d", len(result))
	}

	// Check parent chapter
	if result[0].Title != "Chapter 1" {
		t.Errorf("item 0: expected title 'Chapter 1', got %q", result[0].Title)
	}
	if result[0].Depth != 0 {
		t.Errorf("item 0: expected Depth 0, got %d", result[0].Depth)
	}
	if len(result[0].Headings) != 1 {
		t.Errorf("item 0: expected 1 heading, got %d", len(result[0].Headings))
	}
	if result[0].Headings[0].Title != "Section 1.1" {
		t.Errorf("item 0: expected heading 'Section 1.1', got %q", result[0].Headings[0].Title)
	}

	// Check child 1
	if result[1].Title != "Chapter 1.1" {
		t.Errorf("item 1: expected title 'Chapter 1.1', got %q", result[1].Title)
	}
	if result[1].Depth != 1 {
		t.Errorf("item 1: expected Depth 1, got %d", result[1].Depth)
	}
	if len(result[1].Headings) != 1 {
		t.Errorf("item 1: expected 1 heading, got %d", len(result[1].Headings))
	}

	// Check child 2
	if result[2].Title != "Chapter 1.2" {
		t.Errorf("item 2: expected title 'Chapter 1.2', got %q", result[2].Title)
	}
	if result[2].Depth != 1 {
		t.Errorf("item 2: expected Depth 1, got %d", result[2].Depth)
	}
}

// TestFlattenChaptersDeeplyNested tests flattenChapters with 3+ levels of nesting.
func TestFlattenChaptersDeeplyNested(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})

	input := []SiteChapter{
		{
			Title:    "Chapter 1",
			ID:       "ch1",
			Filename: "ch1.html",
			Depth:    0,
			Children: []SiteChapter{
				{
					Title:    "Chapter 1.1",
					ID:       "ch1.1",
					Filename: "ch1.1.html",
					Depth:    1,
					Children: []SiteChapter{
						{
							Title:    "Chapter 1.1.1",
							ID:       "ch1.1.1",
							Filename: "ch1.1.1.html",
							Depth:    2,
							Children: []SiteChapter{
								{
									Title:    "Chapter 1.1.1.1",
									ID:       "ch1.1.1.1",
									Filename: "ch1.1.1.1.html",
									Depth:    3,
								},
							},
						},
					},
				},
			},
		},
	}

	result := gen.flattenChapters(input)

	if len(result) != 4 {
		t.Errorf("flattenChapters should return 4 items for 4-level nesting, got %d", len(result))
	}

	// Verify depth progression
	expectedDepths := []int{0, 1, 2, 3}
	for i, expectedDepth := range expectedDepths {
		if result[i].Depth != expectedDepth {
			t.Errorf("item %d: expected Depth %d, got %d", i, expectedDepth, result[i].Depth)
		}
	}

	// Verify order
	expectedTitles := []string{"Chapter 1", "Chapter 1.1", "Chapter 1.1.1", "Chapter 1.1.1.1"}
	for i, expectedTitle := range expectedTitles {
		if result[i].Title != expectedTitle {
			t.Errorf("item %d: expected title %q, got %q", i, expectedTitle, result[i].Title)
		}
	}
}

// TestExtractDescription tests the extractDescription function with various inputs.
func TestExtractDescription(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "Empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "Short text (<160 chars)",
			input:    "This is a short description.",
			expected: "This is a short description.",
		},
		{
			name:     "Exactly 160 chars",
			input:    strings.Repeat("a", 160),
			expected: strings.Repeat("a", 160),
		},
		{
			name:     "Text >160 chars with word boundaries",
			input:    "Lorem ipsum dolor sit amet, consectetur adipiscing elit. Sed do eiusmod tempor incididunt ut labore et dolore magna aliqua. Ut enim ad minim veniam, quis nostrud exercitation ullamco laboris nisi ut aliquip.",
			expected: "Lorem ipsum dolor sit amet, consectetur adipiscing elit. Sed do eiusmod tempor incididunt ut labore et dolore magna aliqua. Ut enim ad minim veniam, quis…",
		},
		{
			name:     "HTML tags stripped",
			input:    "<p>This is <strong>HTML</strong> content with <em>tags</em>.</p>",
			expected: "This is HTML content with tags .",
		},
		{
			name:     "Inline SVG style sheet is not text",
			input:    `<div class="mermaid-diagram"><svg><style>#m{font-family:x;fill:#333}</style><text>Start</text></svg></div><p>Body</p>`,
			expected: "Start Body",
		},
		{
			name:     "Multiple whitespace collapsed",
			input:    "This   has    multiple\n\nwhitespace\t\tand\r\nnewlines.",
			expected: "This has multiple whitespace and newlines.",
		},
		{
			name:     "Single very long word >160 chars",
			input:    strings.Repeat("a", 200),
			expected: strings.Repeat("a", 160) + "…",
		},
		{
			name:     "HTML tags with text exceeding 160",
			input:    "<h1>Title</h1><p>Lorem ipsum dolor sit amet, consectetur adipiscing elit. Sed do eiusmod tempor incididunt ut labore et dolore magna aliqua. Ut enim ad minim veniam.</p>",
			expected: "Title Lorem ipsum dolor sit amet, consectetur adipiscing elit. Sed do eiusmod tempor incididunt ut labore et dolore magna aliqua. Ut enim ad minim veniam.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractDescription(tt.input)
			if result != tt.expected {
				t.Errorf("extractDescription(%q)\n  got:      %q\n  expected: %q",
					tt.input, result, tt.expected)
			}
		})
	}
}

// TestBuildBreadcrumbs tests the buildBreadcrumbs method with various chapter structures.
func TestBuildBreadcrumbs(t *testing.T) {
	tests := []struct {
		name              string
		chapters          []SiteChapter
		targetFilename    string
		expectedTitles    []string
		expectedFilenames []string
	}{
		{
			name: "Root-level page",
			chapters: []SiteChapter{
				{
					Title:    "Chapter 1",
					ID:       "ch1",
					Filename: "ch1.html",
				},
			},
			targetFilename:    "ch1.html",
			expectedTitles:    []string{"Chapter 1"},
			expectedFilenames: []string{"ch1.html"},
		},
		{
			name: "Nested page - full breadcrumb chain",
			chapters: []SiteChapter{
				{
					Title:    "Part 1",
					ID:       "part1",
					Filename: "part1.html",
					Children: []SiteChapter{
						{
							Title:    "Chapter 1.1",
							ID:       "ch1.1",
							Filename: "ch1.1.html",
							Children: []SiteChapter{
								{
									Title:    "Section 1.1.1",
									ID:       "sec1.1.1",
									Filename: "sec1.1.1.html",
								},
							},
						},
					},
				},
			},
			targetFilename:    "sec1.1.1.html",
			expectedTitles:    []string{"Part 1", "Chapter 1.1", "Section 1.1.1"},
			expectedFilenames: []string{"part1.html", "ch1.1.html", "sec1.1.1.html"},
		},
		{
			name: "Page not found",
			chapters: []SiteChapter{
				{
					Title:    "Chapter 1",
					ID:       "ch1",
					Filename: "ch1.html",
				},
			},
			targetFilename:    "nonexistent.html",
			expectedTitles:    nil,
			expectedFilenames: nil,
		},
		{
			name:              "Empty chapter list",
			chapters:          []SiteChapter{},
			targetFilename:    "any.html",
			expectedTitles:    nil,
			expectedFilenames: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gen := NewSiteGenerator(SiteMeta{
				Title:    "Test Book",
				Author:   "Author",
				Language: "en-US",
			})
			gen.Chapters = tt.chapters

			result := gen.buildBreadcrumbs(tt.chapters, tt.targetFilename)

			if tt.expectedTitles == nil {
				if result != nil {
					t.Errorf("buildBreadcrumbs expected nil, got %v", result)
				}
				return
			}

			if result == nil {
				t.Errorf("buildBreadcrumbs expected non-nil result, got nil")
				return
			}

			if len(result) != len(tt.expectedTitles) {
				t.Errorf("breadcrumb length mismatch: got %d, expected %d", len(result), len(tt.expectedTitles))
				return
			}

			for i, expected := range tt.expectedTitles {
				if result[i].Title != expected {
					t.Errorf("breadcrumb[%d].Title: got %q, expected %q", i, result[i].Title, expected)
				}
				if result[i].Filename != tt.expectedFilenames[i] {
					t.Errorf("breadcrumb[%d].Filename: got %q, expected %q", i, result[i].Filename, tt.expectedFilenames[i])
				}
			}
		})
	}
}

// TestSiteGeneratorSitemapAndSearchIndex verifies that Generate() creates sitemap.xml and search-index.json with correct structure.
func TestSiteGeneratorSitemapAndSearchIndex(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Test Author",
		Language: "en-US",
		SiteURL:  "https://example.com/book/",
	})

	// Add multiple chapters for search index
	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.html",
		Content:  "<h1>Chapter 1</h1><p>This is the content of chapter one.</p>",
	})
	gen.AddChapter(SiteChapter{
		Title:    "Chapter 2",
		ID:       "ch2",
		Filename: "ch2.html",
		Content:  "<h1>Chapter 2</h1><p>This is the content of chapter two.</p>",
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Test sitemap.xml
	sitemapPath := filepath.Join(dir, "sitemap.xml")
	sitemapData, err := os.ReadFile(sitemapPath)
	if err != nil {
		t.Fatalf("sitemap.xml not created: %v", err)
	}

	sitemapContent := string(sitemapData)

	// Verify XML structure
	if !strings.Contains(sitemapContent, `<?xml version="1.0" encoding="UTF-8"?>`) {
		t.Error("sitemap.xml should contain XML declaration")
	}
	if !strings.Contains(sitemapContent, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`) {
		t.Error("sitemap.xml should contain urlset element with correct namespace")
	}
	// The sitemap protocol requires fully-qualified URLs.
	if !strings.Contains(sitemapContent, `<loc>https://example.com/book/</loc>`) {
		t.Error("sitemap.xml should contain the absolute site root URL")
	}
	// index.html serves chapter one byte for byte, so submitting ch1.html as a
	// second URL would just ask crawlers to index the same page twice.
	if strings.Contains(sitemapContent, `<loc>https://example.com/book/ch1.html</loc>`) {
		t.Error("sitemap.xml should not duplicate the first chapter, which the site root already serves")
	}
	if !strings.Contains(sitemapContent, `<loc>https://example.com/book/ch2.html</loc>`) {
		t.Error("sitemap.xml should contain the absolute ch2.html URL")
	}
	if strings.Contains(sitemapContent, `<loc>ch1.html</loc>`) {
		t.Error("sitemap.xml must not contain relative <loc> entries")
	}
	// No chapter has a source file on disk, so no page has a true
	// modification date to report; the build date is not one.
	if strings.Contains(sitemapContent, "<lastmod>") {
		t.Errorf("sitemap.xml must not invent a <lastmod> for pages without a source:\n%s", sitemapContent)
	}
	if !strings.Contains(sitemapContent, `</urlset>`) {
		t.Error("sitemap.xml should close with </urlset>")
	}

	// Pages should reference the sitemap when it is generated.
	pageHTML, err := os.ReadFile(filepath.Join(dir, "ch1.html"))
	if err != nil {
		t.Fatalf("read ch1.html failed: %v", err)
	}
	if !strings.Contains(string(pageHTML), `<link rel="sitemap" type="application/xml" href="sitemap.xml">`) {
		t.Error("pages should link to sitemap.xml when the sitemap is generated")
	}

	// Test search-index.json
	searchIndexPath := filepath.Join(dir, "search-index.json")
	searchIndexData, err := os.ReadFile(searchIndexPath)
	if err != nil {
		t.Fatalf("search-index.json not created: %v", err)
	}

	// Verify it is valid JSON
	var searchEntries []any
	if err := json.Unmarshal(searchIndexData, &searchEntries); err != nil {
		t.Fatalf("search-index.json is not valid JSON: %v", err)
	}

	if len(searchEntries) != 2 {
		t.Errorf("search-index.json should have 2 entries, got %d", len(searchEntries))
	}

	// Verify each entry has expected fields (t, f, x)
	for i, entry := range searchEntries {
		entryMap, ok := entry.(map[string]any)
		if !ok {
			t.Errorf("entry %d is not a JSON object", i)
			continue
		}

		if _, hasTitle := entryMap["t"]; !hasTitle {
			t.Errorf("entry %d missing field 't' (title)", i)
		}
		if _, hasFilename := entryMap["f"]; !hasFilename {
			t.Errorf("entry %d missing field 'f' (filename)", i)
		}
		if _, hasText := entryMap["x"]; !hasText {
			t.Errorf("entry %d missing field 'x' (text)", i)
		}
	}

	// Verify content
	searchIndexContent := string(searchIndexData)
	if !strings.Contains(searchIndexContent, "Chapter 1") {
		t.Error("search-index.json should contain Chapter 1 title")
	}
	if !strings.Contains(searchIndexContent, "Chapter 2") {
		t.Error("search-index.json should contain Chapter 2 title")
	}
	if !strings.Contains(searchIndexContent, "ch1.html") {
		t.Error("search-index.json should contain ch1.html filename")
	}
	if !strings.Contains(searchIndexContent, "ch2.html") {
		t.Error("search-index.json should contain ch2.html filename")
	}
}

// TestContentStartsWithTitle verifies the duplicate-title detection logic.
func TestContentStartsWithTitle(t *testing.T) {
	tests := []struct {
		name      string
		html      string
		pageTitle string
		expected  bool
	}{
		{
			name:      "leading h1 — the content owns the title regardless of wording",
			html:      "<h1>Different</h1><p>body</p>",
			pageTitle: "My Page",
			expected:  true,
		},
		{
			// A second h1 further down (an appendix) must not suppress the
			// page title: doing so left the chapter's real title off the page.
			name:      "non-leading h1 does not suppress the page title",
			html:      "<p>intro</p><h1 id=\"appendix\">Appendix</h1>",
			pageTitle: "My Page",
			expected:  false,
		},
		{
			name:      "leading h2 matches page title",
			html:      "<h2>2.4 守护进程与可用性验收</h2><p>body</p>",
			pageTitle: "2.4 守护进程与可用性验收",
			expected:  true,
		},
		{
			name:      "leading h2 does NOT match page title",
			html:      "<h2>Something Else</h2><p>body</p>",
			pageTitle: "My Page",
			expected:  false,
		},
		{
			name:      "leading h3 matches page title",
			html:      "<h3>Chapter 5</h3><p>text</p>",
			pageTitle: "Chapter 5",
			expected:  true,
		},
		{
			name:      "heading with inner tags matches page title",
			html:      "<h2><a href=\"#\">Section 1</a></h2><p>text</p>",
			pageTitle: "Section 1",
			expected:  true,
		},
		{
			name:      "leading whitespace before heading",
			html:      "  \n <h2>My Title</h2><p>text</p>",
			pageTitle: "My Title",
			expected:  true,
		},
		{
			name:      "no heading at all",
			html:      "<p>Just a paragraph</p>",
			pageTitle: "My Page",
			expected:  false,
		},
		{
			name:      "empty content",
			html:      "",
			pageTitle: "Title",
			expected:  false,
		},
		{
			name:      "h2 NOT at start — should not match",
			html:      "<p>Intro</p><h2>My Page</h2>",
			pageTitle: "My Page",
			expected:  false,
		},
		{
			name:      "heading with attributes matches",
			html:      "<h2 id=\"sec\" class=\"chapter\">Overview</h2>",
			pageTitle: "Overview",
			expected:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := contentStartsWithTitle(tt.html, tt.pageTitle)
			if result != tt.expected {
				t.Errorf("contentStartsWithTitle(%q, %q) = %v, want %v",
					tt.html, tt.pageTitle, result, tt.expected)
			}
		})
	}
}

// TestExtractDescriptionEdgeCases verifies the extractDescription function handles various edge cases.
func TestExtractDescriptionEdgeCases(t *testing.T) {
	tests := []struct {
		name     string
		html     string
		expected string
	}{
		{
			name:     "HTML with HTML entities",
			html:     "Text with &amp; and &lt; entities",
			expected: "Text with & and < entities",
		},
		{
			name:     "Empty string",
			html:     "",
			expected: "",
		},
		{
			name:     "String with only whitespace",
			html:     "   \n\t  \n  ",
			expected: "",
		},
		{
			name:     "Simple HTML with tags",
			html:     "<p>Hello <b>world</b></p>",
			expected: "Hello world",
		},
		{
			name:     "HTML with multiple consecutive spaces",
			html:     "<p>Text    with     spaces</p>",
			expected: "Text with spaces",
		},
		{
			name:     "Text under 160 characters",
			html:     "<p>Short text</p>",
			expected: "Short text",
		},
		{
			name:     "Text exactly at boundary (160 chars)",
			html:     "<p>" + strings.Repeat("word ", 32) + "</p>",
			expected: strings.TrimSpace(strings.Repeat("word ", 32)),
		},
		{
			name: "Long text needing truncation",
			html: "<p>" + strings.Repeat("word ", 50) + "</p>",
			// Will be truncated to around 160 chars with ellipsis
			expected: "", // Will be checked by length and ellipsis below
		},
		{
			name:     "Very long Chinese text with truncation",
			html:     "<p>这是一个很长的中文文本。" + strings.Repeat("这是测试文本。", 30) + "</p>",
			expected: "", // Will be checked by length and ellipsis below
		},
		{
			name:     "HTML with mixed entities and tags",
			html:     "<div>Test &amp; more &lt;stuff&gt;</div>",
			expected: "Test & more <stuff>",
		},
		{
			name:     "Multiple tags and entities combined",
			html:     "<p>Some <span>text</span> with &nbsp; and <b>bold</b> &amp; more</p>",
			expected: "Some text with and bold & more",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractDescription(tt.html)

			// For long text tests, verify truncation and ellipsis instead of exact match.
			// extractDescription truncates by rune count (~160 characters) to avoid
			// splitting multi-byte UTF-8 characters.
			if tt.name == "Long text needing truncation" || tt.name == "Very long Chinese text with truncation" {
				if len(result) > 500 {
					t.Errorf("extractDescription should truncate long text: got length %d", len(result))
				}
				if !strings.HasSuffix(result, "…") {
					t.Errorf("extractDescription should end with ellipsis for truncated text")
				}
				return
			}

			if result != tt.expected {
				t.Errorf("extractDescription(%q) = %q, want %q", tt.html, result, tt.expected)
			}
		})
	}
}

func TestValidateFilename(t *testing.T) {
	outputDir := t.TempDir()

	tests := []struct {
		name      string
		filename  string
		wantError bool
	}{
		{"valid simple", "chapter1/index.html", false},
		{"valid nested", "part1/chapter2/page.html", false},
		{"absolute path unix", "/etc/passwd", runtime.GOOS != "windows"},
		{"dot-dot traversal", "../escape.html", true},
		{"dot-dot in middle", "a/../../escape.html", true},
		{"dot-dot resolves safely", "a/b/..", false},
		{"empty filename", "", false},
		{"single file", "index.html", false},
		{"dot segment only", ".", false},
		{"double dot in filename", "my..file.html", false},
		{"triple dot dir", ".../index.html", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateFilename(outputDir, tt.filename)
			if (err != nil) != tt.wantError {
				t.Errorf("validateFilename(%q, %q) error = %v, wantError %v",
					outputDir, tt.filename, err, tt.wantError)
			}
		})
	}
}

func TestValidateFilenameSymlink(t *testing.T) {
	base := t.TempDir()
	outputDir := filepath.Join(base, "output")
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Create a symlink inside outputDir that points outside
	outsideDir := filepath.Join(base, "outside")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(outputDir, "escape")
	if err := os.Symlink(outsideDir, symlink); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	err := validateFilename(outputDir, "escape/evil.html")
	if err == nil {
		t.Fatal("expected error for symlink escaping output directory, got nil")
	}
	if !strings.Contains(err.Error(), "escapes") {
		t.Errorf("expected 'escapes' in error, got: %v", err)
	}
}

func TestRelativeSiteHref(t *testing.T) {
	tests := []struct {
		name     string
		fromFile string
		target   string
		expected string
	}{
		{"empty target", "ch1.html", "", ""},
		{"root to root", "ch1.html", "ch2.html", "ch2.html"},
		{"root to nested", "index.html", "part1/ch1.html", "part1/ch1.html"},
		{"nested to root", "part1/ch1.html", "index.html", "../index.html"},
		{"nested to sibling", "part1/ch1.html", "part1/ch2.html", "ch2.html"},
		{"nested to self", "part1/ch1.html", "part1/ch1.html", "ch1.html"},
		{"nested to other dir", "part1/sub/ch1.html", "part2/ch2.html", "../../part2/ch2.html"},
		{"shared prefix", "a/b/x.html", "a/c/y.html", "../c/y.html"},
		{"dot segments cleaned", "ch1.html", "a/../b/index.html", "b/index.html"},
		{"leading slash stripped", "part1/ch1.html", "/index.html", "../index.html"},
		{"empty from", "", "ch1.html", "ch1.html"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := relativeSiteHref(tt.fromFile, tt.target)
			if got != tt.expected {
				t.Errorf("relativeSiteHref(%q, %q) = %q, want %q", tt.fromFile, tt.target, got, tt.expected)
			}
		})
	}
}

// TestSiteGeneratorRelativeLinksFromNestedPage verifies that all navigation
// links on a nested page are relative, so the site works when served from a
// subdirectory (GitHub Pages project site) or opened via file://.
func TestSiteGeneratorRelativeLinksFromNestedPage(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Author:   "Author",
		Language: "en-US",
	})
	gen.AddChapter(SiteChapter{
		Title:    "Intro",
		ID:       "intro",
		Filename: "intro.html",
		Content:  "<h1>Intro</h1>",
	})
	gen.AddChapter(SiteChapter{
		Title:    "Part 1",
		ID:       "part1",
		Filename: "part1/index.html",
		Content:  "<h1>Part 1</h1>",
		Children: []SiteChapter{
			{
				Title:    "Chapter 1",
				ID:       "ch1",
				Filename: "part1/ch1.html",
				Content:  "<h1>Chapter 1</h1>",
				Depth:    1,
			},
		},
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "part1", "ch1.html"))
	if err != nil {
		t.Fatalf("read nested page failed: %v", err)
	}
	html := string(data)

	// Home link climbs out of the page's directory.
	if !strings.Contains(html, `class="sidebar-home-link" href="../index.html"`) {
		t.Error("nested page should link home via ../index.html")
	}
	// Sidebar links are computed relative to the nested page.
	if !strings.Contains(html, `href="../intro.html"`) {
		t.Error("nested page sidebar should link ../intro.html")
	}
	if !strings.Contains(html, `href="index.html" data-file="part1/index.html"`) {
		t.Error("nested page sidebar should link the sibling index.html relatively")
	}
	if !strings.Contains(html, `href="ch1.html" data-file="part1/ch1.html"`) {
		t.Error("nested page sidebar should link itself relatively")
	}
	// Prev/next navigation is relative too.
	if !strings.Contains(html, `class="prev" href="index.html"`) {
		t.Error("nested page should have a relative previous link")
	}
	// Breadcrumbs are relative.
	if !strings.Contains(html, `<span class="bc-sep">›</span><a href="index.html">Part 1</a>`) {
		t.Error("nested page breadcrumb should link Part 1 relatively")
	}
	// No root-absolute links anywhere: they break subpath and file:// hosting.
	if strings.Contains(html, `href="/`) {
		t.Error("nested page must not contain root-absolute hrefs")
	}

	// The root page links down into the directory without any prefix.
	rootData, err := os.ReadFile(filepath.Join(dir, "intro.html"))
	if err != nil {
		t.Fatalf("read root page failed: %v", err)
	}
	rootHTML := string(rootData)
	if !strings.Contains(rootHTML, `href="part1/ch1.html"`) {
		t.Error("root page sidebar should link part1/ch1.html")
	}
	if strings.Contains(rootHTML, `href="/`) {
		t.Error("root page must not contain root-absolute hrefs")
	}

	// The SPA router resolves relative links against a computed site root and
	// rewrites the static sidebar links to absolute URLs at load time. That
	// code lives in the shared script the page links to.
	script := readSiteBundle(t, dir, "part1/ch1.html")
	if !strings.Contains(script, "var siteRoot") {
		t.Error("page script should compute the site root for the SPA router")
	}
	if !strings.Contains(script, "resolveSiteHref") {
		t.Error("page script should resolve site-relative hrefs against the site root")
	}
}

// TestSiteGeneratorSitemapSkippedWithoutSiteURL verifies that no sitemap (and
// no sitemap link) is emitted when the public site URL is not configured,
// since the sitemap protocol forbids relative <loc> URLs.
func TestSiteGeneratorSitemapSkippedWithoutSiteURL(t *testing.T) {
	dir := t.TempDir()

	gen := NewSiteGenerator(SiteMeta{
		Title:    "Test Book",
		Language: "en-US",
	})
	gen.AddChapter(SiteChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.html",
		Content:  "<h1>Chapter 1</h1>",
	})

	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "sitemap.xml")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("sitemap.xml should not be generated without SiteURL")
	}

	pageHTML, err := os.ReadFile(filepath.Join(dir, "ch1.html"))
	if err != nil {
		t.Fatalf("read ch1.html failed: %v", err)
	}
	if strings.Contains(string(pageHTML), `rel="sitemap"`) {
		t.Error("pages should not reference a sitemap that is not generated")
	}
}

// TestSiteGenerator404Page verifies the generated 404 fallback page.
func TestSiteGenerator404Page(t *testing.T) {
	t.Run("english default", func(t *testing.T) {
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{Title: "Test Book", Language: "en-US"})
		gen.AddChapter(SiteChapter{Title: "Chapter 1", Filename: "ch1.html", Content: "<h1>Chapter 1</h1>"})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate failed: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "404.html"))
		if err != nil {
			t.Fatalf("404.html not created: %v", err)
		}
		html := string(data)
		if !strings.Contains(html, "Page not found") {
			t.Error("404.html should contain the localized title")
		}
		// Hosts serve 404.html for unknown URLs at any depth without changing
		// the address bar, so a relative home link resolves against the path
		// that did not exist and lands on another 404.
		if !strings.Contains(html, `href="/"`) {
			t.Error("404.html should fall back to a root-absolute home link without SiteURL")
		}
		if !strings.Contains(html, "Back to home") {
			t.Error("404.html should contain the home link label")
		}
	})

	t.Run("chinese", func(t *testing.T) {
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{Title: "测试书", Language: "zh-CN"})
		gen.AddChapter(SiteChapter{Title: "第一章", Filename: "ch1.html", Content: "<h1>第一章</h1>"})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate failed: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "404.html"))
		if err != nil {
			t.Fatalf("404.html not created: %v", err)
		}
		html := string(data)
		if !strings.Contains(html, "页面未找到") {
			t.Error("404.html should contain the Chinese title")
		}
		if !strings.Contains(html, "返回首页") {
			t.Error("404.html should contain the Chinese home label")
		}
	})

	t.Run("site url home link", func(t *testing.T) {
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{
			Title:    "Test Book",
			Language: "en-US",
			SiteURL:  "https://example.com/book",
		})
		gen.AddChapter(SiteChapter{Title: "Chapter 1", Filename: "ch1.html", Content: "<h1>Chapter 1</h1>"})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate failed: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "404.html"))
		if err != nil {
			t.Fatalf("404.html not created: %v", err)
		}
		// 404 pages can be served at any URL depth, so the home link must be
		// absolute when the site URL is known.
		if !strings.Contains(string(data), `href="https://example.com/book/"`) {
			t.Error("404.html should use the absolute site URL for the home link")
		}
	})
}

// TestSiteGeneratorEditLink verifies "edit this page" link generation.
func TestSiteGeneratorEditLink(t *testing.T) {
	t.Run("explicit source path", func(t *testing.T) {
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{
			Title:    "Test Book",
			Language: "en-US",
			EditBase: "https://github.com/user/repo/edit/main/",
		})
		gen.AddChapter(SiteChapter{
			Title:      "Chapter 1",
			Filename:   "ch1.html",
			SourcePath: "docs/chapter-one.md",
			Content:    "<h1>Chapter 1</h1>",
		})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate failed: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "ch1.html"))
		if err != nil {
			t.Fatalf("read ch1.html failed: %v", err)
		}
		html := string(data)
		if !strings.Contains(html, `href="https://github.com/user/repo/edit/main/docs/chapter-one.md"`) {
			t.Error("page should contain the edit link built from EditBase and SourcePath")
		}
		if !strings.Contains(html, "Edit this page") {
			t.Error("page should contain the localized edit label")
		}
	})

	t.Run("derived source path", func(t *testing.T) {
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{
			Title:    "Test Book",
			Language: "zh-CN",
			EditBase: "https://github.com/user/repo/edit/main",
		})
		gen.AddChapter(SiteChapter{
			Title:    "第一章",
			Filename: "part1/ch1.html",
			Content:  "<h1>第一章</h1>",
		})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate failed: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "part1", "ch1.html"))
		if err != nil {
			t.Fatalf("read page failed: %v", err)
		}
		html := string(data)
		if !strings.Contains(html, `href="https://github.com/user/repo/edit/main/part1/ch1.md"`) {
			t.Error("page should derive the markdown source path from the filename")
		}
		if !strings.Contains(html, "编辑此页") {
			t.Error("page should contain the Chinese edit label")
		}
	})

	t.Run("disabled without edit base", func(t *testing.T) {
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{Title: "Test Book", Language: "en-US"})
		gen.AddChapter(SiteChapter{
			Title:      "Chapter 1",
			Filename:   "ch1.html",
			SourcePath: "ch1.md",
			Content:    "<h1>Chapter 1</h1>",
		})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate failed: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "ch1.html"))
		if err != nil {
			t.Fatalf("read ch1.html failed: %v", err)
		}
		if strings.Contains(string(data), `class="edit-page-link"`) {
			t.Error("page should not contain an edit link without EditBase")
		}
	})
}

// TestEditSourcePath verifies the markdown source path derivation.
func TestEditSourcePath(t *testing.T) {
	tests := []struct {
		name     string
		chapter  SiteChapter
		expected string
	}{
		{"explicit source path wins", SiteChapter{Filename: "ch1.html", SourcePath: "src/one.md"}, "src/one.md"},
		{"root page", SiteChapter{Filename: "ch1.html"}, "ch1.md"},
		{"nested page", SiteChapter{Filename: "part1/ch1.html"}, "part1/ch1.md"},
		{"root index", SiteChapter{Filename: "index.html"}, "README.md"},
		{"nested index", SiteChapter{Filename: "part1/index.html"}, "part1/README.md"},
		{"empty filename", SiteChapter{}, ""},
		{"non-html filename", SiteChapter{Filename: "asset.png"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := editSourcePath(tt.chapter); got != tt.expected {
				t.Errorf("editSourcePath(%+v) = %q, want %q", tt.chapter, got, tt.expected)
			}
		})
	}
}

// TestSiteGeneratorDarkModeTableOverrides verifies the dark-mode overrides
// that keep tables readable when the theme CSS paints zebra rows and header
// cells with the light --color-code-bg.
func TestSiteGeneratorDarkModeTableOverrides(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Test Book", Language: "en-US"})
	gen.AddChapter(SiteChapter{Title: "Chapter 1", Filename: "ch1.html", Content: "<h1>Chapter 1</h1>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	html := readSiteBundle(t, dir, "ch1.html")
	if !strings.Contains(html, `html:is([data-theme="dark"], [data-theme="warm"]) .content tbody tr:nth-child(even) td`) {
		t.Error("dark mode CSS should override zebra-row TD backgrounds set by theme CSS")
	}
	if !strings.Contains(html, `html:is([data-theme="dark"], [data-theme="warm"]) .content th { background: var(--reader-hover);`) {
		t.Error("dark mode CSS should override table header backgrounds")
	}
}

// TestSiteGeneratorTocCollapse verifies the page-TOC rail collapse works
// without depending on the dead :empty selector: the JS toggles a
// .toc-collapsed class on .main-body, with :has() as progressive enhancement.
func TestSiteGeneratorTocCollapse(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Test Book", Language: "en-US"})
	gen.AddChapter(SiteChapter{Title: "Chapter 1", Filename: "ch1.html", Content: "<h1>Chapter 1</h1>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	html := readSiteBundle(t, dir, "ch1.html")
	if !strings.Contains(html, ".main-body.toc-collapsed") {
		t.Error("CSS should collapse the TOC rail via the JS-managed .toc-collapsed class")
	}
	if !strings.Contains(html, ".main-body:has(> .page-toc.toc-hidden)") {
		t.Error("CSS should keep the :has() collapse as progressive enhancement")
	}
	if strings.Contains(html, ".page-toc:empty") {
		t.Error("dead .page-toc:empty selector should be removed")
	}
	if !strings.Contains(html, "mainBody.classList.add('toc-collapsed')") {
		t.Error("buildPageTOC should add .toc-collapsed when there are no TOC entries")
	}
	if !strings.Contains(html, "mainBody.classList.remove('toc-collapsed')") {
		t.Error("buildPageTOC should remove .toc-collapsed when TOC entries exist")
	}
}

// TestSiteGeneratorCaptionSelector verifies that only explicit caption-shaped
// paragraphs after a standalone image get caption styling, so normal body
// text following an image is never shrunk or grayed.
func TestSiteGeneratorCaptionSelector(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Test Book", Language: "en-US"})
	gen.AddChapter(SiteChapter{Title: "Chapter 1", Filename: "ch1.html", Content: "<h1>Chapter 1</h1>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	html := readSiteBundle(t, dir, "ch1.html")
	if strings.Contains(html, ".content p:has(> img) + p,") ||
		strings.Contains(html, ".content p:has(> img) + p {") {
		t.Error("broad image-caption selector should be removed")
	}
	if !strings.Contains(html, ".content p:has(> img:only-child) + p:has(> em:only-child)") {
		t.Error("caption styling should be restricted to emphasized-only paragraphs after standalone images")
	}
}

func TestSiteGeneratorNestedLandingLinks(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	gen.AddChapter(SiteChapter{
		Title: "Start", Filename: "product/start.html",
		Content: `<p><a href="setup.html?os=one&amp;mode=two#first-task">Setup</a> ` +
			`<a href="../reference.html">Reference</a> <a href="#local">Local</a> ` +
			`<a href="https://example.org/docs.html">External</a></p>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	home := readSiteBundle(t, dir, "index.html")
	chapter := readSiteBundle(t, dir, "product/start.html")
	for _, link := range []string{`href="product/setup.html?os=one&amp;mode=two#first-task"`, `href="reference.html"`, `href="#local"`, `href="https://example.org/docs.html"`} {
		if !strings.Contains(home, link) {
			t.Errorf("home page does not contain %s", link)
		}
	}
	if !strings.Contains(chapter, `href="setup.html?os=one&amp;mode=two#first-task"`) || !strings.Contains(chapter, `href="../reference.html"`) {
		t.Error("nested chapter did not preserve its own relative links")
	}
}

func TestSearchEntriesForHeadingsHTMLEntities(t *testing.T) {
	page := SiteChapter{
		Title:    "Test",
		Filename: "test.html",
		Headings: []SiteNavHeading{
			{Title: "C++ & Go", ID: "cpp-go"},
		},
	}
	body := `<p>Introduction</p><h2 id="cpp-go">C++ &amp; Go</h2><p>are popular languages for systems programming</p>`
	entries := appendSearchEntries(nil, page, body, "", nil)
	if len(entries) != 2 {
		t.Fatalf("expected a page and a section, got %d entries", len(entries))
	}
	if got := jsSnippet(entries[0].Text, entries[1]); !strings.HasPrefix(got, "C++ & Go are popular") {
		t.Errorf("snippet should include the decoded title and its context, got %q", got)
	}
}

func TestNativePreviewRefreshMatchesCleanBuild(t *testing.T) {
	g := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	g.ReadingPreview, g.NativeSidebar = true, true
	g.Chapters = []SiteChapter{
		{Title: "Start", Filename: "index.html", Content: `<p><a href="part/end.html">End</a></p>`},
		{Title: "End", Filename: "part/end.html", Content: `<p>body</p>`},
	}
	old, updated, clean := t.TempDir(), t.TempDir(), t.TempDir()
	if err := g.Generate(old); err != nil {
		t.Fatal(err)
	}
	oldPage := filepath.Join(old, "part", "end.html")
	if err := os.WriteFile(oldPage, []byte("damaged"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.Chapters[0].Content = `<p>Updated introduction</p>`
	g.Chapters[0].Title = "New title"
	g.PreviousPreview = old
	if err := g.Generate(updated); err != nil {
		t.Fatal(err)
	}
	g.PreviousPreview = ""
	if err := g.Generate(clean); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{clean, updated} {
		if err := fs.WalkDir(os.DirFS(dir), ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			a, err := os.ReadFile(filepath.Join(clean, name))
			if err != nil {
				return err
			}
			b, err := os.ReadFile(filepath.Join(updated, name))
			if err != nil {
				return err
			}
			if !bytes.Equal(a, b) {
				t.Errorf("refresh changed %s", name)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if data, err := os.ReadFile(oldPage); err != nil || string(data) != "damaged" {
		t.Fatal("previous preview modified")
	}
}
