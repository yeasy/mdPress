package output

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/internal/theme"
)

// TestNewEpubGenerator verifies basic construction of an EpubGenerator.
func TestNewEpubGenerator(t *testing.T) {
	meta := EpubMeta{
		Title:  "Test Book",
		Author: "Test Author",
	}

	gen := NewEpubGenerator(meta)

	if gen.meta.Title != "Test Book" {
		t.Errorf("expected title %q, got %q", "Test Book", gen.meta.Title)
	}
	if gen.meta.Author != "Test Author" {
		t.Errorf("expected author %q, got %q", "Test Author", gen.meta.Author)
	}
	if len(gen.chapters) != 0 {
		t.Errorf("expected 0 chapters initially, got %d", len(gen.chapters))
	}
	if gen.css != "" {
		t.Errorf("expected empty CSS initially, got %q", gen.css)
	}
}

// TestSetCSS verifies that CSS can be set on the generator.
func TestSetCSS(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test"})

	css := "body { font-family: serif; }"
	gen.SetCSS(css)

	if gen.css != css {
		t.Errorf("expected CSS %q, got %q", css, gen.css)
	}
}

// TestAddChapter verifies that chapters can be added to the generator.
func TestAddChapter(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test"})

	ch1 := EpubChapter{
		Title:    "Chapter 1",
		ID:       "ch1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content 1</p>",
	}
	ch2 := EpubChapter{
		Title:    "Chapter 2",
		ID:       "ch2",
		Filename: "ch2.xhtml",
		HTML:     "<p>Content 2</p>",
	}

	gen.AddChapter(ch1)
	gen.AddChapter(ch2)

	if len(gen.chapters) != 2 {
		t.Errorf("expected 2 chapters, got %d", len(gen.chapters))
	}
	if gen.chapters[0].Title != "Chapter 1" {
		t.Errorf("expected first chapter title %q, got %q", "Chapter 1", gen.chapters[0].Title)
	}
	if gen.chapters[1].Title != "Chapter 2" {
		t.Errorf("expected second chapter title %q, got %q", "Chapter 2", gen.chapters[1].Title)
	}
}

// TestGenerateBasicEpub verifies that a minimal EPUB is created with the correct structure.
func TestGenerateBasicEpub(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "test.epub")

	meta := EpubMeta{
		Title:    "Test Book",
		Author:   "Test Author",
		Language: "en",
	}
	gen := NewEpubGenerator(meta)
	gen.SetCSS("body { color: black; }")
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Hello, World!</p>",
	})

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// Verify the EPUB file exists
	if _, err := os.Stat(outputPath); err != nil {
		t.Fatalf("EPUB file not created: %v", err)
	}

	// Open and verify the ZIP structure
	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB as ZIP: %v", err)
	}
	defer r.Close() //nolint:errcheck

	// Map file names for easy lookup
	fileMap := make(map[string]*zip.File)
	for _, f := range r.File {
		fileMap[f.Name] = f
	}

	// Verify required files exist
	requiredFiles := []string{
		"mimetype",
		"META-INF/container.xml",
		"OEBPS/content.opf",
		"OEBPS/nav.xhtml",
		"OEBPS/toc.ncx",
		"OEBPS/style.css",
		"OEBPS/ch1.xhtml",
	}

	for _, filename := range requiredFiles {
		if _, ok := fileMap[filename]; !ok {
			t.Errorf("required file %q not found in EPUB", filename)
		}
	}

	// Verify mimetype content
	if mimeFile, ok := fileMap["mimetype"]; ok {
		rc, err := mimeFile.Open()
		if err != nil {
			t.Fatalf("failed to open mimetype entry: %v", err)
		}
		mimeData, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("failed to read mimetype entry: %v", err)
		}
		if string(mimeData) != "application/epub+zip" {
			t.Errorf("expected mimetype content %q, got %q", "application/epub+zip", string(mimeData))
		}
	}
}

// TestGenerateEmptyChapters verifies that Generate fails when no chapters are added.
func TestGenerateEmptyChapters(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "empty.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Empty Book"})
	// No chapters added

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() should not fail with empty chapters: %v", err)
	}

	// Verify partial file is cleaned up
	if _, err := os.Stat(outputPath); err == nil {
		// File should exist (it's valid to have 0 chapters)
		reader, err := zip.OpenReader(outputPath)
		if err != nil {
			t.Errorf("Generated EPUB with 0 chapters is not a valid ZIP")
		} else {
			defer reader.Close() //nolint:errcheck
		}
	}
}

// TestGenerateInvalidOutputPath verifies that Generate fails and cleans up on invalid path.
func TestGenerateInvalidOutputPath(t *testing.T) {
	tmpDir := t.TempDir()
	// A missing parent directory is no longer invalid — Generate creates it,
	// like every other backend. Use a path whose parent is a regular file, so
	// the directory genuinely cannot be created.
	blocker := filepath.Join(tmpDir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	invalidPath := filepath.Join(blocker, "output.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Test"})
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content</p>",
	})

	err := gen.Generate(invalidPath)
	if err == nil {
		t.Fatal("Generate() should fail with invalid output path")
	}

	// Verify no partial file was left behind
	if _, err := os.Stat(invalidPath); err == nil {
		t.Error("partial EPUB file was not cleaned up after error")
	}
}

// TestWrapXHTMLBasic verifies that wrapXHTML wraps content correctly without math.
func TestWrapXHTMLBasic(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test", Language: "en"})
	gen.SetCSS("body { color: black; }")

	html := `<h1>Hello</h1><p>This is a test.</p>`
	result, _ := gen.wrapXHTML("Test Title", html)

	// Check for required XHTML structure
	if !strings.Contains(result, `<?xml version="1.0" encoding="UTF-8"?>`) {
		t.Error("missing XML declaration")
	}
	if !strings.Contains(result, `<!DOCTYPE html>`) {
		t.Error("missing DOCTYPE")
	}
	if !strings.Contains(result, `<html xmlns="http://www.w3.org/1999/xhtml"`) {
		t.Error("missing HTML namespace")
	}
	if !strings.Contains(result, `<title>Test Title</title>`) {
		t.Error("missing or incorrect title")
	}
	if !strings.Contains(result, `<link rel="stylesheet" type="text/css" href="style.css"/>`) {
		t.Error("missing CSS link when CSS is set")
	}
	if !strings.Contains(result, html) {
		t.Error("original HTML content not found in wrapped output")
	}

	// Should NOT contain KaTeX links without math
	if strings.Contains(result, "katex") {
		t.Error("KaTeX links should not be present without math content")
	}
}

// TestWrapXHTMLWithMath verifies that a body carrying already-rendered KaTeX
// markup links the packaged stylesheet and stays script-free.
func TestWrapXHTMLWithMath(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test", Language: "en"})

	rendered, errs := katex.RenderMathSpans(`<p>This is math: <span class="math math-inline">$E = mc^2$</span></p>`)
	if len(errs) > 0 {
		t.Fatalf("RenderMathSpans: %v", errs)
	}
	result, _ := gen.wrapXHTML("Math Chapter", rendered)

	if !strings.Contains(result, `href="katex/katex.min.css"`) {
		t.Error("packaged KaTeX stylesheet not linked when the body carries math")
	}
	// The formulas are finished markup; a reading system needs no code to show
	// them, and most reading systems would not run any.
	if strings.Contains(result, "<script") {
		t.Errorf("math chapter must be script-free:\n%s", result)
	}
	if !strings.Contains(result, `class="katex"`) {
		t.Errorf("rendered KaTeX markup did not survive wrapping:\n%s", result)
	}

	// Verify structure is still correct
	if !strings.Contains(result, `<title>Math Chapter</title>`) {
		t.Error("title not found in wrapped math document")
	}
}

// TestWrapXHTMLWithoutCSS verifies wrapXHTML without custom CSS set: style.css
// is always packaged (theme-derived or minimal fallback), so the link is
// always emitted.
func TestWrapXHTMLWithoutCSS(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test", Language: "en"})
	// Don't call SetCSS

	html := `<p>Content without CSS</p>`
	result, _ := gen.wrapXHTML("No CSS", html)

	if !strings.Contains(result, `<link rel="stylesheet" type="text/css" href="style.css"/>`) {
		t.Error("style.css link should always be present (stylesheet is always packaged)")
	}
	if !strings.Contains(result, html) {
		t.Error("original HTML content not found")
	}
}

// TestWrapXHTMLLanguageDefault verifies that wrapXHTML uses default language when not specified.
func TestWrapXHTMLLanguageDefault(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test"}) // No Language specified

	result, _ := gen.wrapXHTML("Title", "<p>Content</p>")

	// Should default to "en"
	if !strings.Contains(result, `lang="en"`) {
		t.Error("expected default language 'en', not found")
	}
}

// TestWrapXHTMLLanguageCustom verifies that wrapXHTML uses custom language.
func TestWrapXHTMLLanguageCustom(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test", Language: "fr"})

	result, _ := gen.wrapXHTML("Title", "<p>Content</p>")

	if !strings.Contains(result, `lang="fr"`) {
		t.Error("expected language 'fr', not found")
	}
}

// TestNormalizeHTMLForXHTMLVoidElements verifies normalization of self-closing elements.
func TestNormalizeHTMLForXHTMLVoidElements(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "br tag",
			input:    "<p>Line 1<br>Line 2</p>",
			expected: "<p>Line 1<br />Line 2</p>",
		},
		{
			name:     "img tag",
			input:    `<img src="test.png">`,
			expected: `<img src="test.png" />`,
		},
		{
			name:     "already self-closed",
			input:    "<br />",
			expected: "<br />",
		},
		{
			name:     "hr tag",
			input:    "<hr>",
			expected: "<hr />",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, _ := normalizeHTMLForXHTML(tt.input)
			if !strings.Contains(result, tt.expected) {
				t.Errorf("expected %q to contain %q", result, tt.expected)
			}
		})
	}
}

// TestNormalizeHTMLForXHTMLAmpersands verifies ampersand escaping.
func TestNormalizeHTMLForXHTMLAmpersands(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "bare ampersand",
			input:    "A & B",
			expected: "A &amp; B",
		},
		{
			name:     "existing entity",
			input:    "&lt;tag&gt;",
			expected: "&lt;tag&gt;",
		},
		{
			name:     "mixed",
			input:    "A & B &lt; C",
			expected: "A &amp; B &lt; C",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, _ := normalizeHTMLForXHTML(tt.input)
			if !strings.Contains(result, tt.expected) {
				t.Errorf("expected %q to contain %q", result, tt.expected)
			}
		})
	}
}

// TestNormalizeHTMLForXHTMLBooleanAttributes verifies expansion of boolean attributes.
func TestNormalizeHTMLForXHTMLBooleanAttributes(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "disabled attribute",
			input:    `<input disabled>`,
			expected: `disabled="disabled"`,
		},
		{
			name:     "checked attribute",
			input:    `<input checked type="checkbox">`,
			expected: `checked="checked"`,
		},
		{
			name:     "multiple boolean attributes",
			input:    `<input disabled readonly>`,
			expected: `disabled="disabled"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, _ := normalizeHTMLForXHTML(tt.input)
			if !strings.Contains(result, tt.expected) {
				t.Errorf("expected %q to contain %q", result, tt.expected)
			}
		})
	}
}

// TestGenerateWithCoverImage verifies that a cover image is included when configured.
func TestGenerateWithCoverImage(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a simple PNG image for testing
	coverPath := filepath.Join(tmpDir, "cover.png")
	// Minimal valid PNG: 1x1 transparent pixel
	pngData := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, // PNG signature
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52, // IHDR chunk
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
		0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41, // IDAT chunk
		0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE, // IEND chunk
		0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(coverPath, pngData, 0o644); err != nil {
		t.Fatalf("failed to create test cover image: %v", err)
	}

	outputPath := filepath.Join(tmpDir, "with_cover.epub")

	meta := EpubMeta{
		Title:          "Book with Cover",
		Author:         "Test",
		IncludeCover:   true,
		CoverImagePath: coverPath,
	}
	gen := NewEpubGenerator(meta)
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content</p>",
	})

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// Verify cover files in EPUB
	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB: %v", err)
	}
	defer r.Close() //nolint:errcheck

	fileMap := make(map[string]*zip.File)
	for _, f := range r.File {
		fileMap[f.Name] = f
	}

	if _, ok := fileMap["OEBPS/cover.xhtml"]; !ok {
		t.Error("cover.xhtml not found in EPUB")
	}

	// Check for cover image asset
	hasAsset := false
	for name := range fileMap {
		if strings.Contains(name, "assets") && strings.Contains(name, "cover") {
			hasAsset = true
			break
		}
	}
	if !hasAsset {
		t.Error("cover image asset not found in EPUB")
	}
}

// TestGenerateWithMetadata verifies that metadata is correctly included in OPF.
func TestGenerateWithMetadata(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "with_metadata.epub")

	meta := EpubMeta{
		Title:       "Test Book",
		Subtitle:    "A Subtitle",
		Author:      "Test Author",
		Language:    "en",
		Version:     "1.0.0",
		Description: "A test book description",
	}
	gen := NewEpubGenerator(meta)
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content</p>",
	})

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// Read and verify OPF content
	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB: %v", err)
	}
	defer r.Close() //nolint:errcheck

	opfFile, err := r.Open("OEBPS/content.opf")
	if err != nil {
		t.Fatalf("content.opf not found: %v", err)
	}
	defer opfFile.Close() //nolint:errcheck

	opfData, err := io.ReadAll(opfFile)
	if err != nil {
		t.Fatalf("failed to read content.opf: %v", err)
	}
	opfContent := string(opfData)

	// Verify metadata in OPF
	if !strings.Contains(opfContent, "Test Book") {
		t.Error("title not found in OPF")
	}
	if !strings.Contains(opfContent, "A Subtitle") {
		t.Error("subtitle not found in OPF")
	}
	if !strings.Contains(opfContent, "Test Author") {
		t.Error("author not found in OPF")
	}
	if !strings.Contains(opfContent, "1.0.0") {
		t.Error("version not found in OPF")
	}
	if !strings.Contains(opfContent, "A test book description") {
		t.Error("description not found in OPF")
	}
}

// TestGenerateNavDocument verifies that the navigation document is created correctly.
func TestGenerateNavDocument(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "with_nav.epub")

	meta := EpubMeta{
		Title:        "Nav Test",
		Language:     "en",
		IncludeCover: true,
	}
	gen := NewEpubGenerator(meta)
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content 1</p>",
	})
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 2",
		Filename: "ch2.xhtml",
		HTML:     "<p>Content 2</p>",
	})

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// Read and verify nav.xhtml content
	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB: %v", err)
	}
	defer r.Close() //nolint:errcheck

	navFile, err := r.Open("OEBPS/nav.xhtml")
	if err != nil {
		t.Fatalf("nav.xhtml not found: %v", err)
	}
	defer navFile.Close() //nolint:errcheck

	navData, err := io.ReadAll(navFile)
	if err != nil {
		t.Fatalf("failed to read nav.xhtml: %v", err)
	}
	navContent := string(navData)

	// Verify navigation structure
	if !strings.Contains(navContent, `<nav epub:type="toc"`) {
		t.Error("navigation with epub:type=\"toc\" not found")
	}
	if !strings.Contains(navContent, `<a href="cover.xhtml">Book cover</a>`) {
		t.Error("cover link not found in nav")
	}
	if !strings.Contains(navContent, "Chapter 1") {
		t.Error("Chapter 1 not found in nav")
	}
	if !strings.Contains(navContent, "Chapter 2") {
		t.Error("Chapter 2 not found in nav")
	}
}

func TestEpubLocalizesNavigationAndCoverLabels(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "localized.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "示例书", Language: "zh-Hans", IncludeCover: true})
	gen.AddChapter(EpubChapter{Title: "第一章", Filename: "chapter.xhtml", HTML: "<p>正文</p>"})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	for name, expected := range map[string][]string{
		"nav.xhtml":   {"<title>目录</title>", "<h1>目录</h1>", `<a href="cover.xhtml">封面</a>`},
		"toc.ncx":     {"<navLabel><text>封面</text></navLabel>"},
		"cover.xhtml": {"<title>封面</title>"},
	} {
		content := readEpubFile(t, outputPath, "OEBPS/"+name)
		for _, label := range expected {
			if !strings.Contains(content, label) {
				t.Errorf("%s missing %q", name, label)
			}
		}
	}
}

// TestGenerateNCXDocument verifies that the NCX (toc.ncx) file is created correctly.
func TestGenerateNCXDocument(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "with_ncx.epub")

	meta := EpubMeta{
		Title:        "NCX Test",
		IncludeCover: true,
	}
	gen := NewEpubGenerator(meta)
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content 1</p>",
	})
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 2",
		Filename: "ch2.xhtml",
		HTML:     "<p>Content 2</p>",
	})

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// Read and verify toc.ncx content
	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB: %v", err)
	}
	defer r.Close() //nolint:errcheck

	ncxFile, err := r.Open("OEBPS/toc.ncx")
	if err != nil {
		t.Fatalf("toc.ncx not found: %v", err)
	}
	defer ncxFile.Close() //nolint:errcheck

	ncxData, err := io.ReadAll(ncxFile)
	if err != nil {
		t.Fatalf("failed to read toc.ncx: %v", err)
	}
	ncxContent := string(ncxData)

	// Verify NCX structure
	if !strings.Contains(ncxContent, `<?xml version="1.0"`) {
		t.Error("XML declaration not found in NCX")
	}
	if !strings.Contains(ncxContent, `<navMap>`) {
		t.Error("navMap not found in NCX")
	}
	if !strings.Contains(ncxContent, "NCX Test") {
		t.Error("title not found in NCX")
	}
	if !strings.Contains(ncxContent, `<navPoint id="nav-cover"`) {
		t.Error("cover navPoint not found in NCX")
	}
	if !strings.Contains(ncxContent, "Chapter 1") {
		t.Error("Chapter 1 not found in NCX")
	}
}

// TestGeneratePreservesPartialFileOnZipError simulates a write error to verify cleanup.
// Note: This test verifies the behavior by checking that the file is cleaned up.
func TestGeneratePartialFileCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file-permission semantics required; skipping on Windows")
	}
	if os.Geteuid() == 0 {
		// root bypasses directory permissions, so the 0o444 directory below
		// stays writable and Generate succeeds (e.g. in a container).
		t.Skip("running as root: a read-only directory is still writable")
	}

	tmpDir := t.TempDir()

	// Make tmpDir read-only to cause write failure
	gen := NewEpubGenerator(EpubMeta{Title: "Test"})
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content</p>",
	})

	// Change to a directory we can't write to
	readOnlyDir := filepath.Join(tmpDir, "readonly")
	if err := os.Mkdir(readOnlyDir, 0o444); err != nil {
		t.Fatalf("failed to create readonly directory: %v", err)
	}
	defer os.Chmod(readOnlyDir, 0o755) //nolint:errcheck // Restore permissions for cleanup

	readOnlyPath := filepath.Join(readOnlyDir, "test.epub")

	// This should fail due to permissions
	err := gen.Generate(readOnlyPath)
	if err == nil {
		t.Fatal("expected Generate() to fail with read-only directory")
	}

	// Verify partial file doesn't exist or is cleaned up
	if _, err := os.Stat(readOnlyPath); err == nil {
		t.Error("partial file should have been cleaned up after error")
	}
}

// TestEpubXMLEscaping verifies that special characters in titles and content are properly escaped.
func TestEpubXMLEscaping(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "xml_escape.epub")

	meta := EpubMeta{
		Title:       "Test < & > \"Book\"",
		Author:      "Author & Company",
		Subtitle:    "A 'subtitle' with <tags>",
		Description: "Description with & and < and >",
	}
	gen := NewEpubGenerator(meta)
	gen.AddChapter(EpubChapter{
		Title:    "Chapter & Title",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content with & and <tag></p>",
	})

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// Verify file was created
	if _, err := os.Stat(outputPath); err != nil {
		t.Fatalf("EPUB file not created: %v", err)
	}

	// Open and verify the EPUB is still a valid ZIP
	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB as ZIP: %v", err)
	}
	r.Close()
}

// TestGenerateMultipleChapters verifies correct structure with multiple chapters.
func TestGenerateMultipleChapters(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "multi_chapter.epub")

	meta := EpubMeta{
		Title:  "Multi Chapter Book",
		Author: "Test",
	}
	gen := NewEpubGenerator(meta)

	// Add multiple chapters
	for i := 1; i <= 5; i++ {
		ch := EpubChapter{
			Title:    "Chapter " + string(rune('0'+i)),
			Filename: "ch" + string(rune('0'+i)) + ".xhtml",
			HTML:     "<p>Content of chapter " + string(rune('0'+i)) + "</p>",
		}
		gen.AddChapter(ch)
	}

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// Verify all chapter files exist in EPUB
	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB: %v", err)
	}
	defer r.Close() //nolint:errcheck

	fileMap := make(map[string]*zip.File)
	for _, f := range r.File {
		fileMap[f.Name] = f
	}

	for i := 1; i <= 5; i++ {
		filename := "OEBPS/ch" + string(rune('0'+i)) + ".xhtml"
		if _, ok := fileMap[filename]; !ok {
			t.Errorf("chapter file %q not found in EPUB", filename)
		}
	}

	// Verify OPF manifest and spine
	opfFile, err := r.Open("OEBPS/content.opf")
	if err != nil {
		t.Fatalf("content.opf not found: %v", err)
	}
	opfData, err := io.ReadAll(opfFile)
	if err != nil {
		t.Fatalf("failed to read content.opf: %v", err)
	}
	opfFile.Close()
	opfContent := string(opfData)

	for i := 1; i <= 5; i++ {
		if !strings.Contains(opfContent, "ch"+string(rune('0'+i))+".xhtml") {
			t.Errorf("chapter %d reference not found in OPF manifest", i)
		}
	}
}

// TestGenerateWithoutCSS verifies EPUB generation without custom CSS still
// ships the reader-friendly fallback stylesheet.
func TestGenerateWithoutCSS(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "no_css.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "No CSS Book"})
	gen.AddChapter(EpubChapter{
		Title:    "Chapter 1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Content</p>",
	})

	// Don't call SetCSS

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	// style.css is always packaged; without a theme it is the minimal fallback.
	css := readEpubFile(t, outputPath, "OEBPS/style.css")
	if !strings.Contains(css, "text-decoration: underline") {
		t.Error("fallback stylesheet should underline links")
	}
	if strings.Contains(css, "var(") {
		t.Error("fallback stylesheet must not use CSS custom properties")
	}

	// The OPF manifest declares the stylesheet.
	opf := readEpubFile(t, outputPath, "OEBPS/content.opf")
	if !strings.Contains(opf, `<item id="css" href="style.css" media-type="text/css"/>`) {
		t.Error("style.css manifest item not found in OPF")
	}
}

// TestContainerXMLContent verifies the container.xml has correct content.
func TestContainerXMLContent(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "container.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Test"})
	gen.AddChapter(EpubChapter{
		Title:    "Ch1",
		Filename: "ch1.xhtml",
		HTML:     "<p>Test</p>",
	})

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB: %v", err)
	}
	defer r.Close() //nolint:errcheck

	containerFile, err := r.Open("META-INF/container.xml")
	if err != nil {
		t.Fatalf("container.xml not found: %v", err)
	}
	defer containerFile.Close() //nolint:errcheck

	containerData, err := io.ReadAll(containerFile)
	if err != nil {
		t.Fatalf("failed to read container.xml: %v", err)
	}
	containerContent := string(containerData)

	// Verify container structure
	if !strings.Contains(containerContent, `<rootfile full-path="OEBPS/content.opf"`) {
		t.Error("rootfile path not correct in container.xml")
	}
	if !strings.Contains(containerContent, `media-type="application/oebps-package+xml"`) {
		t.Error("media-type not correct in container.xml")
	}
}

// TestGenerateChapterContentInclusion verifies that chapter HTML content is correctly included.
func TestGenerateChapterContentInclusion(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "content.epub")

	expectedContent := `<h1>Chapter Title</h1><p>This is a test paragraph with <strong>bold</strong> and <em>italic</em> text.</p>`

	gen := NewEpubGenerator(EpubMeta{Title: "Test"})
	gen.AddChapter(EpubChapter{
		Title:    "Test Chapter",
		Filename: "chapter.xhtml",
		HTML:     expectedContent,
	})

	err := gen.Generate(outputPath)
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("failed to open EPUB: %v", err)
	}
	defer r.Close() //nolint:errcheck

	chapterFile, err := r.Open("OEBPS/chapter.xhtml")
	if err != nil {
		t.Fatalf("chapter.xhtml not found: %v", err)
	}
	defer chapterFile.Close() //nolint:errcheck

	chapterData, err := io.ReadAll(chapterFile)
	if err != nil {
		t.Fatalf("failed to read chapter.xhtml: %v", err)
	}
	chapterContent := string(chapterData)

	if !strings.Contains(chapterContent, expectedContent) {
		t.Error("chapter content not found in generated file")
	}
}

// BenchmarkGenerateSimpleEpub measures performance of EPUB generation.
func BenchmarkGenerateSimpleEpub(b *testing.B) {
	tmpDir := b.TempDir()

	meta := EpubMeta{
		Title:  "Benchmark Book",
		Author: "Test",
	}

	for i := 0; i < b.N; i++ {
		outputPath := filepath.Join(tmpDir, "bench"+string(rune('0'+(i%10)))+".epub")
		gen := NewEpubGenerator(meta)
		gen.SetCSS("body { color: black; }")

		for j := 0; j < 10; j++ {
			gen.AddChapter(EpubChapter{
				Title:    "Chapter",
				Filename: "ch.xhtml",
				HTML:     "<p>Content</p>",
			})
		}

		if err := gen.Generate(outputPath); err != nil {
			b.Fatalf("epub generation failed: %v", err)
		}
	}
}

// readEpubFileNames returns the list of file entry names inside an EPUB zip.
func readEpubFileNames(t *testing.T, path string) []string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open epub: %v", err)
	}
	defer r.Close()
	names := make([]string, 0, len(r.File))
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	return names
}

// readEpubFile returns the content of a named entry inside an EPUB zip.
func readEpubFile(t *testing.T, path, name string) string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open epub: %v", err)
	}
	defer r.Close()
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open entry %s: %v", name, err)
		}
		defer rc.Close()
		data, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("read entry %s: %v", name, err)
		}
		return string(data)
	}
	t.Fatalf("entry %s not found in epub", name)
	return ""
}

// TestEpubPackagesSharedImageAboveChapterDir verifies that an image referenced
// above the chapter's own directory (e.g. a shared ../images/pic.png from a
// chapter in docs/) is packaged rather than silently dropped. This exercises
// the book-root containment logic.
func TestEpubPackagesSharedImageAboveChapterDir(t *testing.T) {
	root := t.TempDir()
	docsDir := filepath.Join(root, "docs")
	imagesDir := filepath.Join(root, "images")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Minimal valid 1x1 PNG.
	png := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
		0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
		0x42, 0x60, 0x82,
	}
	imgPath := filepath.Join(imagesDir, "pic.png")
	if err := os.WriteFile(imgPath, png, 0o644); err != nil {
		t.Fatal(err)
	}

	gen := NewEpubGenerator(EpubMeta{Title: "T", Author: "A", Language: "en"})
	gen.SetBookRoot(root)
	gen.AddChapter(EpubChapter{
		Title:     "Ch1",
		ID:        "ch1",
		Filename:  "ch1.xhtml",
		HTML:      `<p><img src="../images/pic.png" alt="pic"></p>`,
		SourceDir: docsDir,
	})

	out := filepath.Join(t.TempDir(), "book.epub")
	if err := gen.Generate(out); err != nil {
		t.Fatalf("generate: %v", err)
	}

	names := readEpubFileNames(t, out)
	var hasAsset bool
	for _, n := range names {
		if strings.HasPrefix(n, "OEBPS/assets/") {
			hasAsset = true
		}
	}
	if !hasAsset {
		t.Fatalf("expected shared image to be packaged, got entries: %v", names)
	}

	chapter := readEpubFile(t, out, "OEBPS/ch1.xhtml")
	if strings.Contains(chapter, "../images/pic.png") {
		t.Errorf("chapter XHTML still references original ../images src: %s", chapter)
	}
}

// TestEpubCommonAncestorPackagesSharedImage verifies the fallback containment
// base (common ancestor of chapter source dirs) also packages shared images
// even without an explicit book root.
func TestEpubCommonAncestorPackagesSharedImage(t *testing.T) {
	root := t.TempDir()
	docsDir := filepath.Join(root, "docs")
	imagesDir := filepath.Join(root, "images")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	png := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
		0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
		0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(filepath.Join(imagesDir, "pic.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}

	gen := NewEpubGenerator(EpubMeta{Title: "T", Author: "A", Language: "en"})
	// No SetBookRoot; two chapters both under docs/ so the common ancestor is
	// docs/, which does NOT contain ../images. Add a second chapter one level
	// up so the common ancestor becomes root and ../images is contained.
	gen.AddChapter(EpubChapter{
		Title:     "Ch1",
		ID:        "ch1",
		Filename:  "ch1.xhtml",
		HTML:      `<p><img src="../images/pic.png" alt="pic"></p>`,
		SourceDir: docsDir,
	})
	gen.AddChapter(EpubChapter{
		Title:     "Ch2",
		ID:        "ch2",
		Filename:  "ch2.xhtml",
		HTML:      `<p>no image</p>`,
		SourceDir: root,
	})

	out := filepath.Join(t.TempDir(), "book.epub")
	if err := gen.Generate(out); err != nil {
		t.Fatalf("generate: %v", err)
	}
	chapter := readEpubFile(t, out, "OEBPS/ch1.xhtml")
	if strings.Contains(chapter, "../images/pic.png") {
		t.Errorf("expected shared image packaged via common ancestor, chapter still has original src: %s", chapter)
	}
}

// TestEpubMalformedDataURIDoesNotFailBuild verifies that an unsupported /
// malformed data URI no longer aborts the whole EPUB build. The original src is
// preserved and generation succeeds.
func TestEpubMalformedDataURIDoesNotFailBuild(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "T", Author: "A", Language: "en"})
	gen.AddChapter(EpubChapter{
		Title:    "Ch1",
		ID:       "ch1",
		Filename: "ch1.xhtml",
		HTML:     `<p><img src="data:image/png;notbase64!!!" alt="broken"></p>`,
	})
	out := filepath.Join(t.TempDir(), "book.epub")
	if err := gen.Generate(out); err != nil {
		t.Fatalf("malformed data URI should not fail build, got: %v", err)
	}
	chapter := readEpubFile(t, out, "OEBPS/ch1.xhtml")
	if !strings.Contains(chapter, "data:image/png;notbase64") {
		t.Errorf("expected original malformed data URI src preserved, got: %s", chapter)
	}
}

// TestEpubNonBase64SVGDataURIPackaged verifies that a non-base64 (utf8 or
// URL-encoded) SVG data URI is decoded and packaged as an asset.
func TestEpubNonBase64SVGDataURIPackaged(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "T", Author: "A", Language: "en"})
	gen.AddChapter(EpubChapter{
		Title:    "Ch1",
		ID:       "ch1",
		Filename: "ch1.xhtml",
		HTML:     `<p><img src="data:image/svg+xml;utf8,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%2F%3E" alt="svg"></p>`,
	})
	out := filepath.Join(t.TempDir(), "book.epub")
	if err := gen.Generate(out); err != nil {
		t.Fatalf("generate: %v", err)
	}
	names := readEpubFileNames(t, out)
	var found bool
	for _, n := range names {
		if strings.HasPrefix(n, "OEBPS/assets/img-") && strings.HasSuffix(n, ".svg") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected non-base64 SVG data URI packaged as .svg asset, entries: %v", names)
	}
}

// TestBuildNonBase64DataURIImageAsset unit-tests the non-base64 decoder.
func TestBuildNonBase64DataURIImageAsset(t *testing.T) {
	// URL-encoded payload.
	asset, ok := buildNonBase64DataURIImageAsset(`data:image/svg+xml,%3Csvg%2F%3E`, 1)
	if !ok || asset == nil {
		t.Fatalf("expected asset for url-encoded svg, ok=%v asset=%v", ok, asset)
	}
	if string(asset.Data) != "<svg/>" {
		t.Errorf("expected decoded <svg/>, got %q", string(asset.Data))
	}
	if asset.MediaType != "image/svg+xml" {
		t.Errorf("unexpected media type %q", asset.MediaType)
	}

	// A base64 data URI is not a non-base64 form.
	if _, ok := buildNonBase64DataURIImageAsset(`data:image/png;base64,AAAA`, 2); ok {
		t.Errorf("base64 data URI should not be handled as non-base64")
	}
}

// TestWrapXHTMLInjectsChapterTitleHeading verifies that the chapter title is
// re-emitted as an <h1> when the body does not already start with one (the
// chapter pipeline strips the leading h1 for the PDF/HTML templates).
func TestWrapXHTMLInjectsChapterTitleHeading(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test", Language: "en"})

	result, _ := gen.wrapXHTML("Chapter & One", `<p>Body text.</p>`)

	if !strings.Contains(result, "<h1>Chapter &amp; One</h1>") {
		t.Errorf("expected injected escaped chapter title h1, got: %s", result)
	}
	if strings.Index(result, "<h1>Chapter &amp; One</h1>") > strings.Index(result, "<p>Body text.</p>") {
		t.Error("injected h1 should precede the chapter body content")
	}
}

// TestWrapXHTMLKeepsExistingHeading verifies that no duplicate h1 is injected
// when the chapter body already starts with a heading.
func TestWrapXHTMLKeepsExistingHeading(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Test", Language: "en"})

	result, _ := gen.wrapXHTML("Chapter One", `<h1 id="x">Custom Heading</h1><p>Body</p>`)

	if got := strings.Count(result, "<h1"); got != 1 {
		t.Errorf("expected exactly 1 h1, got %d in: %s", got, result)
	}
	if strings.Contains(result, "<h1>Chapter One</h1>") {
		t.Error("chapter title should not be injected when body already starts with h1")
	}
}

// TestEpubMathChapterManifestProperties verifies that a math chapter declares
// only "mathml". It used to declare "scripted", because KaTeX
// ran in the reader; the formulas are rendered during the build now, so no
// document in the book is scripted — but KaTeX output carries a MathML twin,
// which epubcheck (OPF-014) requires the manifest to declare.
func TestEpubMathChapterManifestProperties(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "math.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Math Book", Language: "en"})
	gen.AddChapter(EpubChapter{
		Title:    "Math",
		Filename: "math.xhtml",
		HTML:     `<p><span class="math math-inline">$E = mc^2$</span></p>`,
	})
	gen.AddChapter(EpubChapter{
		Title:    "Plain",
		Filename: "plain.xhtml",
		HTML:     `<p>No math here.</p>`,
	})

	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	opf := readEpubFile(t, outputPath, "OEBPS/content.opf")
	if !strings.Contains(opf, `<item id="ch0" href="math.xhtml" media-type="application/xhtml+xml" properties="mathml"/>`) {
		t.Errorf("math chapter manifest item should declare exactly mathml: %s", opf)
	}
	if !strings.Contains(opf, `<item id="ch1" href="plain.xhtml" media-type="application/xhtml+xml"/>`) {
		t.Errorf("non-math chapter manifest item should have no properties: %s", opf)
	}

	// The non-math chapter must not embed any scripts.
	plain := readEpubFile(t, outputPath, "OEBPS/plain.xhtml")
	if strings.Contains(plain, "<script") {
		t.Errorf("non-math chapter should contain no scripts: %s", plain)
	}
	// Neither must the math chapter: that is the whole point of pre-rendering.
	math := readEpubFile(t, outputPath, "OEBPS/math.xhtml")
	if strings.Contains(math, "<script") {
		t.Errorf("math chapter should contain no scripts: %s", math)
	}
	if !strings.Contains(math, `class="katex"`) {
		t.Errorf("math chapter should carry rendered KaTeX markup: %s", math)
	}
}

// TestEpubCoverPageDefaultNavy verifies the generated cover page uses the
// premium deep-navy default background with light text.
func TestEpubCoverPageDefaultNavy(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Navy Book"})

	page := gen.generateCoverPage(nil)
	_, cover, _ := strings.Cut(page, ".cover {")
	coverStyle, _, _ := strings.Cut(cover, "}")

	// Readers can override the page colors. Keep both declarations on the
	// same cover element so the two colors do not get separated.
	if !strings.Contains(coverStyle, "background-color: #102a43") ||
		!strings.Contains(coverStyle, "color: #f6f8fc") {
		t.Errorf("expected the cover panel to pair light text and a navy background, got: %s", coverStyle)
	}
}

// TestEpubCoverPageHonorsConfiguredBackground verifies book.cover.background
// is applied and text adapts to a light background.
func TestEpubCoverPageHonorsConfiguredBackground(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Light Book", CoverBackground: "#ffffff"})

	page := gen.generateCoverPage(nil)

	if !strings.Contains(page, "background-color: #ffffff") {
		t.Errorf("expected configured cover background, got: %s", page)
	}
	if !strings.Contains(page, "color: #14304a") {
		t.Errorf("expected dark text on light configured background, got: %s", page)
	}
}

// TestEpubCoverPageLightNamedAndRGBBackgrounds pins the fix for the ePub cover
// luminance check: it used to understand only #hex and classify every other
// value as dark, so a light named or rgb() background (which the cover
// accepts) rendered near-white ink on a near-white cover. The shared
// colorutil.IsLight now classifies these correctly.
func TestEpubCoverPageLightNamedAndRGBBackgrounds(t *testing.T) {
	for _, bg := range []string{"white", "ivory", "rgb(255, 255, 255)"} {
		t.Run(bg, func(t *testing.T) {
			gen := NewEpubGenerator(EpubMeta{Title: "Light Book", CoverBackground: bg})
			page := gen.generateCoverPage(nil)
			if !strings.Contains(page, "color: #14304a") {
				t.Errorf("background %q: expected dark ink #14304a on a light background, got: %s", bg, page)
			}
			if strings.Contains(page, "color: #f6f8fc") {
				t.Errorf("background %q: near-white ink #f6f8fc rendered on a light background (illegible)", bg)
			}
		})
	}
}

// TestEpubCoverPageRejectsUnsafeBackground verifies that a background value
// failing CSS color validation falls back to the navy default.
func TestEpubCoverPageRejectsUnsafeBackground(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{
		Title:           "Unsafe",
		CoverBackground: "red; } body { background: url(evil)",
	})

	page := gen.generateCoverPage(nil)

	if !strings.Contains(page, "background-color: #102a43") {
		t.Errorf("expected fallback to navy for unsafe background, got: %s", page)
	}
	if strings.Contains(page, "evil") {
		t.Errorf("unsafe background value must not be emitted: %s", page)
	}
}

// TestEpubCoverBackgroundValidation unit-tests the background validator.
func TestEpubCoverBackgroundValidation(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"empty falls back to navy", "", "#102a43"},
		{"hex color accepted", "#ABCDEF", "#ABCDEF"},
		{"named color accepted", "navy", "navy"},
		{"rgb accepted", "rgb(16, 42, 67)", "rgb(16, 42, 67)"},
		{"injection rejected", "#fff; } * { color: red", "#102a43"},
		{"url rejected", "url(http://evil)", "#102a43"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewEpubGenerator(EpubMeta{CoverBackground: tt.input})
			if !strings.Contains(g.generateCoverPage(nil), "background-color: "+tt.expected+";") ||
				!strings.Contains(g.renderCoverSVG(), `fill="`+tt.expected+`"`) {
				t.Errorf("both covers must resolve %q to %q", tt.input, tt.expected)
			}
		})
	}
}

// TestEpubStylesheetFromTheme verifies the theme-derived stylesheet is
// reader-friendly: paired code colors, reader-controlled page colors, no page
// margins, relative font sizes, underlined links, and custom CSS appended last.
func TestEpubStylesheetFromTheme(t *testing.T) {
	thm := &theme.Theme{
		Name:       "test",
		FontFamily: "serif",
		FontSize:   11,
		LineHeight: 1.7,
		Colors: theme.ColorScheme{
			Text:       "#111111",
			Background: "#fafafa",
			Heading:    "#222222",
			Link:       "#123456",
			CodeBg:     "#eeeeee",
			CodeText:   "#333333",
			Accent:     "#445566",
			Border:     "#dddddd",
		},
		Margins: theme.MarginSettings{Top: 20, Bottom: 20, Left: 20, Right: 20},
	}
	gen := NewEpubGenerator(EpubMeta{Title: "Styled"})
	gen.SetTheme(thm)
	gen.SetCSS("p { color: pink; }")

	css := gen.stylesheet()

	if strings.Contains(css, "var(") {
		t.Error("EPUB stylesheet must not use CSS custom properties")
	}
	if strings.Contains(css, "mm;") || strings.Contains(css, "mm ") {
		t.Error("EPUB stylesheet must not carry print margins in mm")
	}
	if strings.Contains(css, "pt;") {
		t.Error("EPUB stylesheet must not use absolute pt font sizes")
	}
	if !strings.Contains(css, "a {\n  color: inherit;\n  text-decoration: underline;") {
		t.Error("links must remain distinguishable without forcing the reader's foreground color")
	}
	for _, unwanted := range []string{"#111111", "#fafafa", "#222222", "#123456", "table tbody tr:nth-child(even) td"} {
		if strings.Contains(css, unwanted) {
			t.Errorf("reader-controlled page or table colors must not contain %q", unwanted)
		}
	}
	if !strings.Contains(css, "color: #333333;\n  background-color: #eeeeee;") {
		t.Error("explicit code colors must include both a foreground and a background")
	}
	if !strings.Contains(css, "border-bottom: 2px solid #445566;") {
		t.Error("table header must retain a distinct border")
	}
	themeIdx := strings.Index(css, "#445566")
	customIdx := strings.Index(css, "pink")
	if customIdx < themeIdx {
		t.Error("custom CSS should be appended after the theme-derived stylesheet")
	}
}

// TestEpubStylesheetNilThemeFallback verifies the minimal fallback stylesheet
// is used when no theme is set.
func TestEpubStylesheetNilThemeFallback(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Plain"})

	css := gen.stylesheet()

	if css == "" {
		t.Fatal("stylesheet should never be empty")
	}
	if !strings.Contains(css, "text-decoration: underline") {
		t.Error("fallback stylesheet should underline links")
	}
	if strings.Contains(css, "var(") {
		t.Error("fallback stylesheet must not use CSS custom properties")
	}
}

// TestEpubGeneratedChapterContainsTitleHeading is an end-to-end check that a
// generated chapter document contains its title as an h1 when the source body
// has none (regression test for chapters shipping without their heading).
func TestEpubGeneratedChapterContainsTitleHeading(t *testing.T) {
	tmpDir := t.TempDir()
	outputPath := filepath.Join(tmpDir, "headings.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Headings", Language: "en"})
	gen.AddChapter(EpubChapter{
		Title:    "Chapter One",
		Filename: "ch1.xhtml",
		HTML:     `<p>Stripped body without heading.</p>`,
	})

	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	chapter := readEpubFile(t, outputPath, "OEBPS/ch1.xhtml")
	if !strings.Contains(chapter, "<h1>Chapter One</h1>") {
		t.Errorf("generated chapter should contain its title heading: %s", chapter)
	}
}

// TestEpubGeneratorCreatesOutputDirectory guards parity with the other
// backends: `mdpress build --format epub -o release/book.epub` must create
// release/ rather than failing with a bare "no such file or directory".
func TestEpubGeneratorCreatesOutputDirectory(t *testing.T) {
	root := t.TempDir()
	gen := NewEpubGenerator(EpubMeta{Title: "Dir Test", Author: "Author"})
	gen.AddChapter(EpubChapter{Title: "One", ID: "one", Filename: "one.xhtml", HTML: "<p>hello</p>"})

	outputPath := filepath.Join(root, "release", "nested", "book.epub")
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() into a missing directory failed: %v", err)
	}
	if _, err := os.Stat(outputPath); err != nil {
		t.Errorf("epub not written: %v", err)
	}
}

// rawHTMLChapter is markup of the kind Goldmark passes through untouched when
// an author writes HTML directly in Markdown. Every construct here used to end
// up verbatim in the packaged XHTML.
const rawHTMLChapter = `<p>Intro</p>
<img width=300 alt="x" src="a.png">
<p>text<hr>
<ul><li>one<li>two</ul>
<p>caf&eacute; &nbsp; A&B <span class=note data-x='1'>note</span></p>
<div class="mermaid">
graph TD;
  A--&gt;B;
</div>`

// TestEpubChaptersAreWellFormedXML is the guard for the whole EPUB: strict
// reading systems parse chapter documents as XML and refuse the entire book
// when one of them is malformed, so a build that "succeeded" on raw HTML used
// to produce a file that would not open.
func TestEpubChaptersAreWellFormedXML(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "raw-html.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Raw HTML", Author: "A", Language: "en"})
	gen.AddChapter(EpubChapter{Title: "One", ID: "one", Filename: "one.xhtml", HTML: rawHTMLChapter})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("open epub: %v", err)
	}
	defer r.Close() //nolint:errcheck

	checked := 0
	for _, f := range r.File {
		if !strings.HasSuffix(f.Name, ".xhtml") && !strings.HasSuffix(f.Name, ".opf") && !strings.HasSuffix(f.Name, ".ncx") {
			continue
		}
		checked++
		doc := readZipEntry(t, r.File, f.Name)
		var parsed any
		if err := xml.Unmarshal([]byte(doc), &parsed); err != nil {
			t.Errorf("%s is not well-formed XML: %v\n%s", f.Name, err, doc)
		}
	}
	if checked < 3 {
		t.Fatalf("expected the epub to contain XML documents to check, got %d", checked)
	}

	chapter := readZipEntry(t, r.File, "OEBPS/one.xhtml")
	if !strings.Contains(chapter, `width="300"`) {
		t.Errorf("unquoted attribute value should be quoted, got:\n%s", chapter)
	}
	if strings.Contains(chapter, "&nbsp;") {
		t.Errorf("XML defines no &nbsp; entity; it must be resolved, got:\n%s", chapter)
	}
	if !strings.Contains(chapter, "<p>text</p>") {
		t.Errorf("unclosed <p> should be balanced, got:\n%s", chapter)
	}
}

// TestEpubDropsScriptFromChapters documents that scripting is stripped: EPUB
// readers are not required to run scripts, and an undeclared scripted document
// is an epubcheck error.
func TestEpubDropsScriptFromChapters(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "T", Language: "en"})
	got, _ := gen.wrapXHTML("One", `<p>a</p><script>if (1 < 2) alert("x")</script><p>b</p>`)

	if strings.Contains(got, "alert(") {
		t.Errorf("author script should be removed, got:\n%s", got)
	}
	if !strings.Contains(got, "<p>a</p>") || !strings.Contains(got, "<p>b</p>") {
		t.Errorf("surrounding content must be kept, got:\n%s", got)
	}
	if err := validateXHTML("chapter", got); err != nil {
		t.Errorf("chapter should stay well-formed: %v", err)
	}
}

// TestEpubLaTeXTypoWarnsWithoutFailing covers what an author gets for a typo.
// KaTeX prints its own error text where the equation should be, which is easy
// to miss in a 300-page book and impossible to miss in a review — so the build
// warns, naming the chapter and the formula. It does not fail: one bad formula
// is not a reason to withhold the whole book, and that has always been the
// behavior of the browser-side renderer.
func TestEpubLaTeXTypoWarnsWithoutFailing(t *testing.T) {
	var logged strings.Builder
	restore := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(restore)

	outputPath := filepath.Join(t.TempDir(), "typo.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "Typo", Language: "en"})
	gen.AddChapter(EpubChapter{
		Title: "Broken", ID: "broken", Filename: "broken.xhtml",
		HTML: `<p><span class="math math-inline">$\fracc{1}{2}$</span></p>` +
			`<p><span class="math math-inline">$x + y$</span></p>`,
	})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("a LaTeX typo must not fail the build: %v", err)
	}

	warnings := logged.String()
	if !strings.Contains(warnings, "broken.xhtml") {
		t.Errorf("the warning must name the chapter, got:\n%s", warnings)
	}
	if !strings.Contains(warnings, `\fracc`) {
		t.Errorf("the warning must quote the offending formula, got:\n%s", warnings)
	}
	if strings.Contains(warnings, "x + y") {
		t.Errorf("the healthy formula must not be warned about, got:\n%s", warnings)
	}

	// The good formula still renders, and the bad one leaves KaTeX's own error
	// markup rather than a hole in the page.
	chapter := readEpubFile(t, outputPath, "OEBPS/broken.xhtml")
	if !strings.Contains(chapter, `class="katex"`) {
		t.Errorf("the valid formula should still be rendered:\n%s", chapter)
	}
	// KaTeX's lenient pass prints the offending source in its error red
	// (#cc0000) instead of dropping the formula and leaving a hole.
	if !strings.Contains(chapter, "#cc0000") {
		t.Errorf("the invalid formula should leave KaTeX error markup:\n%s", chapter)
	}
}

// TestEpubMermaidIsReadableAndWarns covers the Mermaid degradation: EPUB has no
// Mermaid runtime, so the diagram source is all the reader gets. Inside the
// <div> the site output uses, its line breaks collapse into a single unreadable
// paragraph — and unlike math, nothing warned about it.
func TestEpubMermaidIsReadableAndWarns(t *testing.T) {
	var logged strings.Builder
	restore := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(restore)
	epubMermaidWarningOnce = sync.Once{}
	defer func() { epubMermaidWarningOnce = sync.Once{} }()

	outputPath := filepath.Join(t.TempDir(), "mermaid.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "Diagrams", Language: "en"})
	gen.AddChapter(EpubChapter{
		Title: "One", ID: "one", Filename: "one.xhtml",
		HTML: "<p>See:</p>\n<div class=\"mermaid\">\ngraph TD;\n  A--&gt;B;\n</div>",
	})
	gen.AddChapter(EpubChapter{
		Title: "Two", ID: "two", Filename: "two.xhtml",
		HTML: "<div class=\"mermaid\">\nsequenceDiagram\n</div>",
	})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	if n := strings.Count(logged.String(), "Mermaid"); n != 1 {
		t.Errorf("expected exactly one Mermaid warning, got %d:\n%s", n, logged.String())
	}

	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("open epub: %v", err)
	}
	defer r.Close() //nolint:errcheck

	chapter := readZipEntry(t, r.File, "OEBPS/one.xhtml")
	if !strings.Contains(chapter, `<pre class="mermaid">`) {
		t.Errorf("mermaid block should be preformatted so its line breaks survive, got:\n%s", chapter)
	}
	if strings.Contains(chapter, `<div class="mermaid">`) {
		t.Errorf("mermaid <div> collapses whitespace in readers, got:\n%s", chapter)
	}
	if css := readZipEntry(t, r.File, "OEBPS/style.css"); !strings.Contains(css, ".mermaid") {
		t.Errorf("style.css should style mermaid source blocks, got:\n%s", css)
	}
}

// TestEpubShipsCoverImageByDefault covers the blank-tile problem: a book with
// no configured cover image declared no cover-image item and packaged no image
// at all, so Apple Books, Kobo and Kindle showed it as an empty rectangle.
func TestEpubShipsCoverImageByDefault(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "cover.epub")

	gen := NewEpubGenerator(EpubMeta{
		Title: "Default Cover", Subtitle: "A Subtitle", Author: "Author",
		Language: "en", IncludeCover: true,
	})
	gen.AddChapter(EpubChapter{Title: "One", ID: "one", Filename: "one.xhtml", HTML: "<p>hi</p>"})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("open epub: %v", err)
	}
	defer r.Close() //nolint:errcheck

	opf := readZipEntry(t, r.File, "OEBPS/content.opf")
	if !strings.Contains(opf, `properties="cover-image"`) {
		t.Errorf("package should declare a cover image, got:\n%s", opf)
	}
	if !strings.Contains(opf, `<meta name="cover" content="cover-image"/>`) {
		t.Errorf("package should carry the legacy cover meta for EPUB 2 readers, got:\n%s", opf)
	}

	svg := readZipEntry(t, r.File, "OEBPS/assets/cover.svg")
	if !strings.Contains(svg, "Default Cover") || !strings.Contains(svg, "Author") {
		t.Errorf("generated cover should show the book metadata, got:\n%s", svg)
	}
	var parsed any
	if err := xml.Unmarshal([]byte(svg), &parsed); err != nil {
		t.Errorf("generated cover is not well-formed SVG: %v", err)
	}

	// The title page renders the same text, so it must not also embed the image.
	if page := readZipEntry(t, r.File, "OEBPS/cover.xhtml"); strings.Contains(page, "<img") {
		t.Errorf("title page should not repeat the generated cover image, got:\n%s", page)
	}
}

// TestEpubNCXHeadIsComplete verifies the NCX head block. dtb:uid used to be a
// constant that never matched the package identifier (epubcheck NCX-001), and
// the three other required fields were missing entirely.
func TestEpubNCXHeadIsComplete(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "ncx.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "深入浅出", Author: "杨保华", Language: "zh-CN"})
	gen.AddChapter(EpubChapter{Title: "One", ID: "one", Filename: "one.xhtml", HTML: "<p>a</p>"})
	gen.AddChapter(EpubChapter{Title: "One.One", ID: "one-one", Filename: "one-one.xhtml", HTML: "<p>b</p>", Depth: 1})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	r, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("open epub: %v", err)
	}
	defer r.Close() //nolint:errcheck

	ncx := readZipEntry(t, r.File, "OEBPS/toc.ncx")
	opf := readZipEntry(t, r.File, "OEBPS/content.opf")

	identifier := between(t, opf, `<dc:identifier id="bookid">`, "</dc:identifier>")
	if uid := between(t, ncx, `<meta name="dtb:uid" content="`, `"`); uid != identifier {
		t.Errorf("dtb:uid %q must match the package identifier %q", uid, identifier)
	}
	// A URN is ASCII-only; a CJK title used to produce one no reading system
	// could compare.
	for _, r := range identifier {
		if r > 127 {
			t.Errorf("identifier must be ASCII, got %q", identifier)
			break
		}
	}
	if depth := between(t, ncx, `<meta name="dtb:depth" content="`, `"`); depth != "2" {
		t.Errorf("dtb:depth should reflect the two navigation levels, got %q", depth)
	}
	for _, want := range []string{`name="dtb:totalPageCount"`, `name="dtb:maxPageNumber"`, "<docAuthor><text>杨保华</text></docAuthor>"} {
		if !strings.Contains(ncx, want) {
			t.Errorf("toc.ncx should contain %q, got:\n%s", want, ncx)
		}
	}
}

// TestEpubPublishingMetadata verifies the Dublin Core elements catalogs index.
func TestEpubPublishingMetadata(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{
		Title: "Metadata", Author: "Author", Language: "en",
		Publisher: "Example Press", ISBN: "978-3-16-148410-0",
		Date: "2026-01-15", Rights: "CC BY 4.0",
		Subjects: []string{"Computers", "Documentation"},
	})
	opf := gen.generateOPF([]EpubChapter{{Title: "One", ID: "one", Filename: "one.xhtml"}}, nil, nil, nil)

	for _, want := range []string{
		"<dc:publisher>Example Press</dc:publisher>",
		"<dc:date>2026-01-15</dc:date>",
		"<dc:rights>CC BY 4.0</dc:rights>",
		"<dc:subject>Computers</dc:subject>",
		"<dc:subject>Documentation</dc:subject>",
		// A real ISBN outranks the synthetic urn:mdpress identifier.
		`<dc:identifier id="bookid">urn:isbn:9783161484100</dc:identifier>`,
		`property="identifier-type"`,
	} {
		if !strings.Contains(opf, want) {
			t.Errorf("content.opf should contain %q, got:\n%s", want, opf)
		}
	}
}

// TestNormalizeISBNRejectsTypos keeps a mistyped ISBN from becoming the book's
// permanent identifier.
func TestNormalizeISBNRejectsTypos(t *testing.T) {
	cases := map[string]string{
		"978-3-16-148410-0": "9783161484100",
		"0 306 40615 2":     "0306406152",
		"030640615X":        "030640615X",
		"978-3-16":          "",
		"not-an-isbn":       "",
		"":                  "",
	}
	for in, want := range cases {
		if got := normalizeISBN(in); got != want {
			t.Errorf("normalizeISBN(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCoverFontSize(t *testing.T) {
	if got := coverFontSize(132, "潮汐手记", "A Short Title"); got != 132 {
		t.Errorf("short titles should retain the display size, got %d", got)
	}
	wide := strings.Repeat("W", 15)
	if got := coverFontSize(132, wide, "Part II"); got*len(wide) > coverWidth-2*coverPadding {
		t.Errorf("the widest line must fit between the cover margins, got %d", got)
	}
}

// TestWrapCoverText covers the line breaking the SVG cover has to do itself.
func TestWrapCoverText(t *testing.T) {
	got := wrapCoverText("The Extraordinarily Comprehensive Handbook", 15, 4)
	want := []string{"The", "Extraordinarily", "Comprehensive", "Handbook"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("wrapCoverText() = %v, want %v", got, want)
	}
	// CJK has no spaces and renders twice as wide, so it breaks by width.
	if got := wrapCoverText("深入浅出容器与编排", 8, 3); len(got) != 3 {
		t.Errorf("expected three CJK lines, got %v", got)
	}
	if got := wrapCoverText("one two three four five six", 9, 2); !strings.HasSuffix(strings.Join(got, " "), "…") {
		t.Errorf("overflowing text should be elided, got %v", got)
	}
}

func between(t *testing.T, s, open, close string) string {
	t.Helper()
	start := strings.Index(s, open)
	if start < 0 {
		t.Fatalf("%q not found in:\n%s", open, s)
	}
	rest := s[start+len(open):]
	end := strings.Index(rest, close)
	if end < 0 {
		t.Fatalf("%q not found after %q", close, open)
	}
	return rest[:end]
}

// TestValidateXHTMLRejectsMalformedDocument guards the safety net itself: if a
// future change reintroduces broken markup, the build must fail loudly instead
// of shipping an unopenable book.
func TestValidateXHTMLRejectsMalformedDocument(t *testing.T) {
	if err := validateXHTML("OEBPS/bad.xhtml", `<p>text<hr></p>`); err == nil {
		t.Error("expected malformed XHTML to be rejected")
	}
	if err := validateXHTML("OEBPS/ok.xhtml", `<p>text<hr /></p>`); err != nil {
		t.Errorf("well-formed XHTML should be accepted: %v", err)
	}
}

// TestEpubChapterNamedNavDoesNotOverwriteGeneratedDocuments guards the archive
// against chapters whose title slug lands on one of the packager's own entry
// names. A book with a front-matter chapter called "Cover" or "Nav" used to
// write a second OEBPS/cover.xhtml and OEBPS/nav.xhtml, and because readers
// take the last entry the navigation document became a chapter body: the book
// opened with no table of contents at all.
func TestEpubChapterNamedNavDoesNotOverwriteGeneratedDocuments(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "collide.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Collide", Language: "en", IncludeCover: true})
	gen.AddChapter(EpubChapter{Title: "Cover", ID: "cover", Filename: "cover.xhtml", HTML: "<p>Author cover</p>"})
	gen.AddChapter(EpubChapter{Title: "Nav", ID: "nav", Filename: "nav.xhtml", HTML: "<p>Author nav</p>"})
	gen.AddChapter(EpubChapter{Title: "Real", ID: "real", Filename: "real.xhtml", HTML: "<p>Real</p>"})

	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	names := readEpubFileNames(t, outputPath)
	seen := make(map[string]int, len(names))
	for _, name := range names {
		seen[name]++
	}
	for name, count := range seen {
		if count > 1 {
			t.Errorf("duplicate archive entry %s (%d times); OCF forbids it", name, count)
		}
	}

	nav := readEpubFile(t, outputPath, "OEBPS/nav.xhtml")
	if !strings.Contains(nav, `<nav epub:type="toc"`) {
		t.Errorf("nav.xhtml was overwritten by a chapter body:\n%s", nav)
	}
	if strings.Contains(nav, "Author nav") {
		t.Errorf("nav.xhtml still holds the chapter body:\n%s", nav)
	}
	cover := readEpubFile(t, outputPath, "OEBPS/cover.xhtml")
	if strings.Contains(cover, "Author cover") {
		t.Errorf("cover.xhtml was overwritten by a chapter body:\n%s", cover)
	}

	// Every chapter must still be packaged and reachable from the manifest.
	opf := readEpubFile(t, outputPath, "OEBPS/content.opf")
	for _, want := range []string{"cover-2.xhtml", "nav-2.xhtml", "real.xhtml"} {
		if !strings.Contains(opf, `href="`+want+`"`) {
			t.Errorf("manifest is missing %s:\n%s", want, opf)
		}
		if !slices.Contains(names, "OEBPS/"+want) {
			t.Errorf("archive is missing OEBPS/%s (entries: %v)", want, names)
		}
	}
}

// TestEpubDuplicateChapterIDsGetDistinctNavPoints covers the second way the
// collision showed up: the auto-appended glossary chapter carries the fixed id
// "glossary", so a hand-written Glossary chapter produced two NCX navPoints
// with the same id, which is invalid XML.
func TestEpubDuplicateChapterIDsGetDistinctNavPoints(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "glossary.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Glossary Clash", Language: "en"})
	gen.AddChapter(EpubChapter{Title: "Glossary", ID: "glossary", Filename: "glossary.xhtml", HTML: "<p>Hand written</p>"})
	gen.AddChapter(EpubChapter{Title: "Glossary", ID: "glossary", Filename: "glossary.xhtml", HTML: "<p>Generated</p>"})

	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	ncx := readEpubFile(t, outputPath, "OEBPS/toc.ncx")
	if strings.Count(ncx, `id="nav-glossary"`) != 1 {
		t.Errorf("expected a single nav-glossary navPoint:\n%s", ncx)
	}
	if !strings.Contains(ncx, `id="nav-glossary-2"`) {
		t.Errorf("second glossary chapter did not get a distinct navPoint id:\n%s", ncx)
	}
	if err := validateXHTML("OEBPS/toc.ncx", ncx); err != nil {
		t.Errorf("toc.ncx is not well-formed: %v", err)
	}
}

func TestEpubGlossaryLinksKeepAuthoredAnchors(t *testing.T) {
	out := filepath.Join(t.TempDir(), "terms.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "Terms"})
	const links = `<a href="#glossary-api">Top</a><a href="#glossary-api" class="glossary-term">API</a><a href="#glossary-doc">Doc</a>`
	gen.AddChapter(EpubChapter{Title: "Intro", TitleAnchor: "glossary-api", Filename: "intro.xhtml", HTML: links})
	rewriteEpubLinks(gen.chapters)
	if gen.chapters[0].HTML != links {
		t.Fatal("a book without a glossary must keep its local links")
	}
	gen.AddChapter(EpubChapter{Title: "Glossary", Filename: "terms.xhtml", Glossary: true,
		HTML: `<p id="glossary-api">API</p><p id="glossary-doc">Doc</p><a href="#glossary-api">See API</a>`})
	if err := gen.Generate(out); err != nil {
		t.Fatal(err)
	}
	intro := readEpubFile(t, out, "OEBPS/intro.xhtml")
	for _, want := range []string{`href="#glossary-api">Top`, `href="terms.xhtml#glossary-api"`, `href="terms.xhtml#glossary-doc"`} {
		if !strings.Contains(intro, want) {
			t.Errorf("missing %s:\n%s", want, intro)
		}
	}
	if !strings.Contains(readEpubFile(t, out, "OEBPS/terms.xhtml"), `href="#glossary-api"`) || gen.chapters[0].HTML != links {
		t.Error("rewriting changed the glossary's local links or the input chapter")
	}
}

// TestEpubNavKeepsChaptersWhoseParentWasDropped covers a book whose
// part-introduction file is still empty: the pipeline drops the parent but
// keeps its children at depth 1, and both nav writers used to skip every entry
// that did not match the level they were walking. Those chapters were packaged
// and in the spine but listed nowhere, and a one-part book lost its whole table
// of contents.
func TestEpubNavKeepsChaptersWhoseParentWasDropped(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "orphan.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Two Parts", Language: "en"})
	// "Part One" was dropped as empty; Chapter A keeps its original depth.
	gen.AddChapter(EpubChapter{Title: "Chapter A", ID: "a", Filename: "a.xhtml", HTML: "<p>A</p>", Depth: 1})
	gen.AddChapter(EpubChapter{Title: "Part Two", ID: "p2", Filename: "p2.xhtml", HTML: "<p>P2</p>", Depth: 0})
	gen.AddChapter(EpubChapter{Title: "Chapter B", ID: "b", Filename: "b.xhtml", HTML: "<p>B</p>", Depth: 1})

	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	nav := readEpubFile(t, outputPath, "OEBPS/nav.xhtml")
	ncx := readEpubFile(t, outputPath, "OEBPS/toc.ncx")
	for _, want := range []string{"a.xhtml", "p2.xhtml", "b.xhtml"} {
		if !strings.Contains(nav, `href="`+want+`"`) {
			t.Errorf("nav.xhtml does not list %s:\n%s", want, nav)
		}
		if !strings.Contains(ncx, `src="`+want+`"`) {
			t.Errorf("toc.ncx does not list %s:\n%s", want, ncx)
		}
	}
	// Chapter B is still nested under Part Two; only the orphan was promoted.
	if !strings.Contains(nav, "<ol>\n") || !strings.Contains(nav, `<li><a href="b.xhtml">`) {
		t.Errorf("nav.xhtml lost its hierarchy:\n%s", nav)
	}
	if err := validateXHTML("OEBPS/nav.xhtml", nav); err != nil {
		t.Errorf("nav.xhtml is not well-formed: %v", err)
	}
}

// TestEpubSingleEmptyPartStillProducesNavigation is the one-part variant, where
// the table of contents came out as an empty <ol>/<navMap> — invalid on top of
// leaving the reader with no way to reach any chapter.
func TestEpubSingleEmptyPartStillProducesNavigation(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "one-part.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "One Part", Language: "en"})
	gen.AddChapter(EpubChapter{Title: "Chapter A", ID: "a", Filename: "a.xhtml", HTML: "<p>A</p>", Depth: 1})
	gen.AddChapter(EpubChapter{Title: "Chapter B", ID: "b", Filename: "b.xhtml", HTML: "<p>B</p>", Depth: 1})

	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	nav := readEpubFile(t, outputPath, "OEBPS/nav.xhtml")
	if strings.Contains(strings.Join(strings.Fields(nav), " "), "<ol> </ol>") {
		t.Errorf("nav.xhtml has an empty table of contents:\n%s", nav)
	}
	ncx := readEpubFile(t, outputPath, "OEBPS/toc.ncx")
	if !strings.Contains(ncx, "<navPoint") {
		t.Errorf("toc.ncx has an empty navMap:\n%s", ncx)
	}
}

// TestEpubUnreachableRemoteImageDoesNotFailBuild covers the one backend that
// turned a network problem into a red build: pdf, html and site warn and keep
// the original URL for an image they cannot fetch, while the ePub packager
// aborted and wrote no file at all. The URL below is refused by the SSRF guard,
// which is the same failure path as an unreachable host without needing one.
func TestEpubUnreachableRemoteImageDoesNotFailBuild(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "remote.epub")

	gen := NewEpubGenerator(EpubMeta{Title: "Remote", Language: "en"})
	gen.AddChapter(EpubChapter{
		Title:    "Images",
		ID:       "images",
		Filename: "images.xhtml",
		HTML:     `<p><img src="http://127.0.0.1:9/pic.png" alt="badge"></p><p>Body text.</p>`,
	})

	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("an unfetchable remote image must not fail the ePub build: %v", err)
	}
	if _, err := os.Stat(outputPath); err != nil {
		t.Fatalf("no .epub was written: %v", err)
	}
	chapter := readEpubFile(t, outputPath, "OEBPS/images.xhtml")
	if !strings.Contains(chapter, "http://127.0.0.1:9/pic.png") {
		t.Errorf("original image URL was not kept:\n%s", chapter)
	}
	if !strings.Contains(chapter, "Body text.") {
		t.Errorf("chapter content was lost:\n%s", chapter)
	}
}

// TestEpubSanitizesInvalidXMLIDs covers the ids two everyday constructs produce
// — goldmark footnotes ("fn:1") and a heading written "## 1. Install" — both of
// which are rejected by the xsd:ID type the XHTML content-document schema gives
// @id, so a store running epubcheck refuses the book.
func TestEpubSanitizesInvalidXMLIDs(t *testing.T) {
	got, _ := normalizeHTMLForXHTML(
		`<h3 id="1-install">1. Install</h3>` +
			`<p>text<sup id="fnref:1"><a href="#fn:1">1</a></sup></p>` +
			`<li id="fn:1"><a href="#fnref:1" class="footnote-backref">back</a></li>`)

	for _, bad := range []string{`id="fn:1"`, `id="fnref:1"`, `id="1-install"`, `href="#fn:1"`, `href="#fnref:1"`} {
		if strings.Contains(got, bad) {
			t.Errorf("invalid id/fragment %s survived normalization:\n%s", bad, got)
		}
	}
	for _, want := range []string{`id="id-1-install"`, `id="fnref-1"`, `id="fn-1"`, `href="#fn-1"`, `href="#fnref-1"`} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %s in normalized chapter:\n%s", want, got)
		}
	}
}

func TestEpubCrossChapterLinksToRenamedIDs(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "links.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "Manual"})
	gen.AddChapter(EpubChapter{Title: "Intro", ID: "intro", Filename: "intro.xhtml",
		HTML: `<a href="install.xhtml#1-start">Start</a><a href="https://example.org/#1-start">Remote</a>`})
	gen.AddChapter(EpubChapter{Title: "Install", ID: "install", Filename: "install.xhtml",
		HTML: `<h2 id="id-1-start">Other</h2><h2 id="1-start">Start</h2><a href="#1-start">Here</a>`})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatal(err)
	}
	intro := readEpubFile(t, outputPath, "OEBPS/intro.xhtml")
	install := readEpubFile(t, outputPath, "OEBPS/install.xhtml")
	if !strings.Contains(intro, `href="install.xhtml#id-1-start-2"`) || !strings.Contains(install, `id="id-1-start-2"`) ||
		!strings.Contains(install, `href="#id-1-start-2"`) || !strings.Contains(intro, `href="https://example.org/#1-start"`) {
		t.Fatalf("misdirected section link:\n%s\n%s", intro, install)
	}
}

// TestEpubKeepsValidUnicodeIDsAndFragments guards the sanitizer against
// over-reach: a CJK heading id is a perfectly valid XML name, and the links to
// it arrive percent-encoded, so neither may be rewritten.
func TestEpubKeepsValidUnicodeIDsAndFragments(t *testing.T) {
	got, _ := normalizeHTMLForXHTML(
		`<h2 id="信任模型">信任模型</h2>` +
			`<h2 id="1-安装">1. 安装</h2>` +
			`<p><a href="#%E4%BF%A1%E4%BB%BB%E6%A8%A1%E5%9E%8B">jump</a></p>`)

	if !strings.Contains(got, `id="信任模型"`) {
		t.Errorf("valid CJK id was rewritten:\n%s", got)
	}
	if !strings.Contains(got, `href="#%E4%BF%A1%E4%BB%BB%E6%A8%A1%E5%9E%8B"`) {
		t.Errorf("percent-encoded fragment to a valid id was rewritten:\n%s", got)
	}
	if !strings.Contains(got, `id="id-1-安装"`) {
		t.Errorf("digit-initial CJK id was not sanitized:\n%s", got)
	}
}

// TestEpubLanguageIsWellFormedBCP47 covers "zh_CN", a common way to spell the
// tag: written verbatim it matches nothing, so a reading system falls back to
// its default font and line breaking for a Chinese book, and the package fails
// EPUB validation on the dc:language pattern.
func TestEpubLanguageIsWellFormedBCP47(t *testing.T) {
	cases := map[string]string{
		"zh_CN":              "zh-CN",
		"en-us":              "en-US",
		"Simplified Chinese": "en",
		"":                   "en",
		"zh-Hans-CN":         "zh-Hans-CN",
		"en":                 "en",
	}
	for in, want := range cases {
		if got := languageOrDefault(in); got != want {
			t.Errorf("languageOrDefault(%q) = %q, want %q", in, got, want)
		}
	}

	outputPath := filepath.Join(t.TempDir(), "lang.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "Meta", Language: "zh_CN"})
	gen.AddChapter(EpubChapter{Title: "One", ID: "one", Filename: "one.xhtml", HTML: "<p>T</p>"})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}
	opf := readEpubFile(t, outputPath, "OEBPS/content.opf")
	if !strings.Contains(opf, "<dc:language>zh-CN</dc:language>") {
		t.Errorf("dc:language was not normalized:\n%s", opf)
	}
	if !strings.Contains(readEpubFile(t, outputPath, "OEBPS/one.xhtml"), `lang="zh-CN"`) {
		t.Error("chapter lang attribute was not normalized")
	}
}

// TestEpubOmitsEmptyCreator: a book with no author shipped
// <dc:creator></dc:creator>, which catalogs index as a book by someone with a
// blank name.
func TestEpubOmitsEmptyCreator(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "anon.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "Anon", Language: "en"})
	gen.AddChapter(EpubChapter{Title: "One", ID: "one", Filename: "one.xhtml", HTML: "<p>T</p>"})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}
	if opf := readEpubFile(t, outputPath, "OEBPS/content.opf"); strings.Contains(opf, "<dc:creator") {
		t.Errorf("an unset author should omit dc:creator entirely:\n%s", opf)
	}
}

// TestEpubRemoteResourcePropertyOnDegradedImage pins that a chapter which kept
// a remote <img> — the documented fallback when the download fails — declares
// properties="remote-resources" in the OPF manifest. Without it epubcheck
// reports OPF-014 on a book mdpress just reported as built.
func TestEpubRemoteResourceManifestProperty(t *testing.T) {
	if got := epubChapterHasRemoteResource(`<p><img src="https://example.com/x.png"></p>`); !got {
		t.Error("a remote img src should be detected as a remote resource")
	}
	if got := epubChapterHasRemoteResource(`<p><a href='http://example.com'>x</a></p>`); got {
		t.Error("a hyperlink is not a resource; declaring remote-resources for it is OPF-018")
	}
	if got := epubChapterHasRemoteResource(`<p><img src="images/local.png"> and text</p>`); got {
		t.Error("a purely local chapter must not be marked as carrying remote resources")
	}

	gen := NewEpubGenerator(EpubMeta{Title: "Remote"})
	chapters := []EpubChapter{
		{Title: "R", ID: "r", Filename: "r.xhtml",
			HTML: `<p><img src="https://unreachable.invalid/x.png" alt="b"></p>`},
		{Title: "L", ID: "l", Filename: "l.xhtml", HTML: `<p>purely local</p>`},
	}
	opf := gen.generateOPF(chapters, nil, nil, nil)
	if !strings.Contains(opf, `href="r.xhtml" media-type="application/xhtml+xml" properties="remote-resources"`) {
		t.Errorf("chapter with a remote image is missing remote-resources:\n%s", opf)
	}
	if strings.Contains(opf, `href="l.xhtml" media-type="application/xhtml+xml" properties=`) {
		t.Errorf("local-only chapter must not declare remote-resources:\n%s", opf)
	}
}

// TestEpubNavKeepsSummaryPartHeadings pins the navigation document's grouping.
// SUMMARY.md "## Part" headings reach every chapter as its Section label, and
// the site sidebar has always rendered them — but nav.xhtml flattened a
// grouped book into one undifferentiated list (dtb:depth 1, thirty siblings).
// A part renders as a li whose heading is a non-linking span over a nested ol,
// which EPUB 3 nav permits; chapters before the first label stay ungrouped.
func TestEpubNavKeepsSummaryPartHeadings(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Grouped", Language: "en-US"})
	add := func(id, title, section string, depth int) {
		gen.AddChapter(EpubChapter{
			Title: title, ID: id, Filename: id + ".xhtml",
			HTML: "<p>x</p>", Section: section, Depth: depth,
		})
	}
	add("intro", "Introduction", "", 0) // before any part: ungrouped
	add("install", "Installation", "Getting Started", 0)
	add("quick", "Quick Start", "", 0)    // same part as install
	add("deep", "Details", "", 1)         // nested under quick
	add("themes", "Theming", "Guides", 0) // next part

	nav := gen.generateNavDocument(gen.chapters)

	for _, part := range []string{"<li><span>Getting Started</span>", "<li><span>Guides</span>"} {
		if !strings.Contains(nav, part) {
			t.Errorf("nav.xhtml missing part heading %q:\n%s", part, nav)
		}
	}
	// The pre-part chapter is a plain link, not swallowed into a group.
	introIdx := strings.Index(nav, `href="intro.xhtml"`)
	firstPart := strings.Index(nav, "<li><span>Getting Started</span>")
	if introIdx == -1 || firstPart == -1 || introIdx > firstPart {
		t.Errorf("ungrouped chapter should precede the first part heading:\n%s", nav)
	}
	// Grouping keeps membership: quick (and its nested child) inside the
	// Getting Started group, themes inside Guides.
	gs := nav[firstPart:strings.Index(nav, "<li><span>Guides</span>")]
	for _, want := range []string{`href="install.xhtml"`, `href="quick.xhtml"`, `href="deep.xhtml"`} {
		if !strings.Contains(gs, want) {
			t.Errorf("Getting Started group missing %s:\n%s", want, gs)
		}
	}
}

// A failed build must leave the previous .epub in place: it used to be
// truncated on open and deleted on the error path.
func TestGenerateFailureKeepsPreviousEpub(t *testing.T) {
	dir := t.TempDir()
	outputPath := filepath.Join(dir, "book.epub")
	if err := os.WriteFile(outputPath, []byte("previous build"), 0o644); err != nil {
		t.Fatal(err)
	}
	gen := NewEpubGenerator(EpubMeta{Title: "Test"})
	gen.AddChapter(EpubChapter{Title: "Bad", Filename: "../escape.xhtml", HTML: "<p>x</p>"})
	if err := gen.Generate(outputPath); err == nil {
		t.Fatal("Generate() should reject a chapter filename outside OEBPS")
	}
	got, err := os.ReadFile(outputPath)
	if err != nil || string(got) != "previous build" {
		t.Fatalf("previous EPUB = %q, %v; want it untouched", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("temp file left behind: %v", entries)
	}

	// A good build then replaces it with a readable archive.
	gen = NewEpubGenerator(EpubMeta{Title: "Test"})
	gen.AddChapter(EpubChapter{Title: "Good", Filename: "ch1.xhtml", HTML: "<p>x</p>"})
	if err := gen.Generate(outputPath); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatalf("rebuilt EPUB is not a ZIP: %v", err)
	}
	reader.Close() //nolint:errcheck
	info, err := os.Stat(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no Unix permission bits; it reports 0666 for any writable file.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Errorf("rebuilt EPUB mode = %v, want 0644", info.Mode().Perm())
	}
}

// The collector checks its cache with imageAssetKey before building an asset,
// so the key has to match the one the build would have produced.
func TestImageAssetKeyMatchesBuiltKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "img"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "img", "my pic.png"), crossDepthProbePNG, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{
		"img/my%20pic.png",
		"./img/../img/my pic.png",
		"data:image/png;base64,iVBORw0KGgo=",
	} {
		key, asset, err := buildImageAssetFromSource(t.Context(), src, dir, "", dir, "", 0)
		if err != nil || asset == nil {
			t.Fatalf("%s: build gave %v, %v", src, asset, err)
		}
		if got := imageAssetKey(src, dir); got != key {
			t.Errorf("%s: imageAssetKey = %q, build key = %q", src, got, key)
		}
	}
}

// A repeated image reuses the first asset rather than being built again.
func TestAssetForSourceReusesCachedAsset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(path, crossDepthProbePNG, 0o644); err != nil {
		t.Fatal(err)
	}
	c := &epubAssetCollector{ctx: t.Context(), cache: map[string]*epubAsset{}, failedRemote: map[string]bool{}}
	first, created, err := c.assetForSource("pic.png", dir, "", dir, "")
	if err != nil || first == nil || !created {
		t.Fatalf("first reference: %v, %v, %v", first, created, err)
	}
	// With the file gone, only the cache can answer.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	again, created, err := c.assetForSource("./pic.png", dir, "", dir, "")
	if err != nil || again != first || created {
		t.Fatalf("repeat reference: %v, %v, %v; want the cached asset", again, created, err)
	}
}

func TestEpubThemeCover(t *testing.T) {
	for _, tt := range []struct{ name, background, paper, ink string }{
		{"elegant", "", "#33261D", "#F5EDDF"},
		{"minimal", "", "#FAFAFA", "#111111"},
		{"elegant", "white", "white", "#3E2723"},
	} {
		thm, err := theme.NewThemeManager().Get(tt.name)
		if err != nil {
			t.Fatal(err)
		}
		g := NewEpubGenerator(EpubMeta{Title: "春江", Language: "zh-Hans", Version: "2", CoverBackground: tt.background})
		g.SetTheme(thm)
		for kind, doc := range map[string]string{"library": g.renderCoverSVG(), "page": g.generateCoverPage(nil)} {
			for _, want := range []string{tt.paper, tt.ink, "版本 2", strings.Trim(strings.Split(thm.FontFamily, ",")[0], "'")} {
				if !strings.Contains(doc, want) {
					t.Errorf("%s %s cover with background %q lacks %q", tt.name, kind, tt.background, want)
				}
			}
		}
	}
}

// A link to a Markdown file outside the book has no document to point at in
// the package; it keeps its text instead of shipping a dead href (RSC-007).
func TestEpubUnlinksUnresolvedMarkdownLinks(t *testing.T) {
	out := filepath.Join(t.TempDir(), "links.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "Links"})
	gen.AddChapter(EpubChapter{Title: "One", Filename: "ch001.xhtml", SourceFile: "one.md",
		HTML: `<p><a href="two.md#top">Two</a> and <a href="missing.md">Missing</a></p>`})
	gen.AddChapter(EpubChapter{Title: "Two", Filename: "ch002.xhtml", SourceFile: "two.md", HTML: `<p id="top">Two</p>`})
	if err := gen.Generate(out); err != nil {
		t.Fatal(err)
	}
	one := readEpubFile(t, out, "OEBPS/ch001.xhtml")
	if !strings.Contains(one, `<a href="ch002.xhtml#top">Two</a>`) || !strings.Contains(one, `<span>Missing</span>`) ||
		strings.Contains(one, "missing.md") {
		t.Errorf("unexpected links:\n%s", one)
	}
}
