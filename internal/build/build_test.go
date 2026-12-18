package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/renderer"
)

// TestFlattenChapters_EmptyList tests flattening of empty chapter list
func TestFlattenChapters_EmptyList(t *testing.T) {
	result := config.FlattenChapters(nil)
	if len(result) != 0 {
		t.Errorf("flattening empty list should return empty, got %d", len(result))
	}
}

// TestFlattenChapters_SingleLevel tests flattening of single-level chapters
func TestFlattenChapters_SingleLevel(t *testing.T) {
	chapters := []config.ChapterDef{
		{Title: "Chapter 1", File: "ch1.md"},
		{Title: "Chapter 2", File: "ch2.md"},
	}

	result := config.FlattenChapters(chapters)
	if len(result) != 2 {
		t.Errorf("flattening 2 chapters should return 2, got %d", len(result))
	}
}

// TestFlattenChapters_WithSections tests flattening with nested sections
func TestFlattenChapters_WithSections(t *testing.T) {
	chapters := []config.ChapterDef{
		{
			Title: "Part 1",
			File:  "part1.md",
			Sections: []config.ChapterDef{
				{Title: "Section 1.1", File: "sec1_1.md"},
				{Title: "Section 1.2", File: "sec1_2.md"},
			},
		},
		{Title: "Part 2", File: "part2.md"},
	}

	result := config.FlattenChapters(chapters)
	if len(result) < 4 {
		t.Errorf("flattening with sections should return at least 4 items, got %d", len(result))
	}
}

// TestRewriteChapterLinks_EmptyChapters tests rewriting with empty chapter list
func TestRewriteChapterLinks_EmptyChapters(t *testing.T) {
	chapters := []renderer.ChapterHTML{}
	files := []string{}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 0 {
		t.Errorf("rewriting empty chapters should return empty, got %d", len(result))
	}
}

// TestRewriteChapterLinks_MismatchedLengths tests rewriting with mismatched lengths
func TestRewriteChapterLinks_MismatchedLengths(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "ch1", Content: "<p>Chapter 1</p>"},
		{ID: "ch2", Content: "<p>Chapter 2</p>"},
	}
	files := []string{"ch1.md"}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 2 {
		t.Errorf("mismatched lengths should return original chapters, got %d", len(result))
	}
}

// TestRewriteChapterLinks_ValidChapters tests rewriting with valid chapters
func TestRewriteChapterLinks_ValidChapters(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "ch1", Content: "<p>Chapter 1</p>"},
		{ID: "ch2", Content: "<p>Chapter 2</p>"},
	}
	files := []string{"ch1.md", "ch2.md"}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 2 {
		t.Errorf("should process 2 chapters, got %d", len(result))
	}

	if result[0].ID != "ch1" {
		t.Errorf("first chapter ID should be ch1, got %q", result[0].ID)
	}

	if result[1].ID != "ch2" {
		t.Errorf("second chapter ID should be ch2, got %q", result[1].ID)
	}
}

// TestRewriteChapterLinks_EmptyChapterID tests rewriting with empty chapter ID
func TestRewriteChapterLinks_EmptyChapterID(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "", Content: "<p>Chapter 1</p>"},
	}
	files := []string{"ch1.md"}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 1 {
		t.Errorf("should return 1 chapter, got %d", len(result))
	}
}

// TestRewriteChapterLinks_EmptyFileName tests rewriting with empty file name
func TestRewriteChapterLinks_EmptyFileName(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "ch1", Content: "<p>Chapter 1</p>"},
	}
	files := []string{""}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 1 {
		t.Errorf("should return 1 chapter, got %d", len(result))
	}
}

// TestRewriteMarkdownLinksInHTML_EmptyContent tests link rewriting with empty content
func TestRewriteMarkdownLinksInHTML_EmptyContent(t *testing.T) {
	targets := map[string]string{
		"chapter1.md": "ch1",
	}

	result := rewriteMarkdownLinksInHTML("", "current.md", targets)
	if result != "" {
		t.Errorf("empty content should return empty, got %q", result)
	}
}

// TestRewriteMarkdownLinksInHTML_NoTargets tests link rewriting with no targets
func TestRewriteMarkdownLinksInHTML_NoTargets(t *testing.T) {
	html := "<p>Some content</p>"
	targets := map[string]string{}

	result := rewriteMarkdownLinksInHTML(html, "current.md", targets)
	if result != html {
		t.Errorf("with no targets, content should be unchanged, got %q", result)
	}
}

// TestRewriteMarkdownLinksInHTML_ValidTargets tests link rewriting with valid targets
func TestRewriteMarkdownLinksInHTML_ValidTargets(t *testing.T) {
	html := `<p>See <a href="chapter1.md">Chapter 1</a></p>`
	targets := map[string]string{
		"chapter1.md": "ch1",
	}

	result := rewriteMarkdownLinksInHTML(html, "current.md", targets)
	if !strings.Contains(result, `href="#ch1"`) {
		t.Errorf("chapter1.md should be rewritten to #ch1, got %q", result)
	}
	if strings.Contains(result, `href="chapter1.md"`) {
		t.Error("original chapter1.md link should no longer appear")
	}
}

// TestResolveSiteOutputDir verifies the single-language "site" output directory:
// default "_book" under the project; an existing directory (or trailing
// separator) is used verbatim; a file-ish base becomes "<base>_site" so the
// other formats can share the same base path.
func TestResolveSiteOutputDir(t *testing.T) {
	existingDir := t.TempDir()
	missing := filepath.Join(existingDir, "missing")
	sep := string(os.PathSeparator)

	mixed := []string{"site", "html"}
	siteOnly := []string{"site"}

	tests := []struct {
		name     string
		baseDir  string
		override string
		formats  []string
		want     string
	}{
		{"default is _book under project", "/proj", "", siteOnly, filepath.Join("/proj", "_book")},
		{"existing directory used verbatim", "/proj", existingDir, mixed, existingDir},
		{"trailing separator forces directory", "/proj", missing + sep, mixed, missing},
		{"file path with extension becomes <base>_site", "/proj", filepath.Join(missing, "manual.html"), mixed, filepath.Join(missing, "manual_site")},
		{"pdf file path becomes <base>_site", "/proj", filepath.Join(missing, "manual.pdf"), mixed, filepath.Join(missing, "manual_site")},
		{"extension-less base becomes <base>_site", "/proj", filepath.Join(missing, "book"), mixed, filepath.Join(missing, "book_site")},
		// The site is the whole output, so the named path is the directory the
		// user wants. This used to depend on whether the path already existed,
		// so a clean CI checkout got "dist_site" while a developer's second
		// local run got "dist".
		{"site-only uses --output verbatim even when missing", "/proj", filepath.Join(missing, "dist"), siteOnly, filepath.Join(missing, "dist")},
		{"site-only with an extension-less base is still verbatim", "/proj", filepath.Join(missing, "book"), siteOnly, filepath.Join(missing, "book")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveSiteOutputDir(tt.baseDir, tt.override, tt.formats, nil); got != tt.want {
				t.Errorf("resolveSiteOutputDir(%q, %q, %v) = %q, want %q", tt.baseDir, tt.override, tt.formats, got, tt.want)
			}
		})
	}
}

// A site build links mentions of a numbered figure to its caption, across
// pages too. A single document is left alone.
func TestSiteLinksFigureReferences(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "one", Content: `<p>See Figure 2-1.</p>`},
		{ID: "two", Content: `<p>Figure 2-1 shows it.</p><p class="caption">Figure 2-1 Pipeline</p>`},
	}
	files := []string{"a/one.md", "b/two.md"}
	site := rewriteChapterLinksForMode(chapters, files, []string{"a/one.html", "b/two.html"}, linkrewrite.ModeSite)
	if want := `<a class="figure-ref" href="../b/two.html#fig-2-1">Figure 2-1</a>`; !strings.Contains(site[0].Content, want) {
		t.Errorf("first page = %s, want %s", site[0].Content, want)
	}
	if want := `<p><a class="figure-ref" href="#fig-2-1">Figure 2-1</a> shows it.</p><p class="caption" id="fig-2-1">`; !strings.Contains(site[1].Content, want) {
		t.Errorf("second page = %s, want %s", site[1].Content, want)
	}
	single := rewriteChapterLinksForMode(chapters, files, nil, linkrewrite.ModeSingle)
	if strings.Contains(single[0].Content+single[1].Content, "figure-ref") {
		t.Errorf("single document was linked: %v", single)
	}
}
