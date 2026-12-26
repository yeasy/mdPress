package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/plugin"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/internal/toc"
)

// TestChapterPipelineBasic tests basic chapter processing with a simple markdown file.
func TestChapterPipelineBasic(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a simple markdown file with a heading
	chapterContent := `# Chapter One

This is the first chapter with some content.

## Section 1.1

Some subsection text.
`
	chapterFile := filepath.Join(tmpDir, "chapter1.md")
	if err := os.WriteFile(chapterFile, []byte(chapterContent), 0o644); err != nil {
		t.Fatalf("Failed to write chapter file: %v", err)
	}

	// Create config pointing to the temp directory
	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title:  "Test Book",
			Author: "Test Author",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Chapter One",
				File:  "chapter1.md",
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	// Create parser and theme
	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("Failed to get theme: %v", err)
	}

	// Create logger
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Create and run pipeline
	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())

	if err != nil {
		t.Fatalf("Pipeline process failed: %v", err)
	}

	// Verify chapters were returned
	if result == nil {
		t.Fatal("Pipeline result is nil")
		return
	}

	// Verify chapter count
	if len(result.Chapters) != 1 {
		t.Errorf("Expected 1 chapter, got %d", len(result.Chapters))
	}

	// Verify chapter content
	if len(result.Chapters) > 0 {
		chapter := result.Chapters[0]

		// Check title
		if chapter.Title != "Chapter One" {
			t.Errorf("Expected chapter title 'Chapter One', got %q", chapter.Title)
		}

		// The duplicate leading h1 matching the SUMMARY title should be stripped
		// (the template renders it as <h1 class="chapter-title"> separately).
		// Content should still contain the subsection heading.
		if !strings.Contains(chapter.Content, "Section 1.1") {
			t.Errorf("Chapter content does not contain expected subsection heading")
		}

		// Check that content contains section text
		if !strings.Contains(chapter.Content, "first chapter") {
			t.Errorf("Chapter content does not contain expected body text")
		}

		// Verify ID is set (either from heading or fallback)
		if chapter.ID == "" {
			t.Error("Chapter ID is empty")
		}
	}

	// Verify chapter files list
	if len(result.ChapterFiles) != 1 {
		t.Errorf("Expected 1 chapter file, got %d", len(result.ChapterFiles))
	}
}

// TestChapterPipelineNoChapters tests that an error is returned when no chapters are processed.
func TestChapterPipelineNoChapters(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a chapter file that doesn't exist
	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title:  "Test Book",
			Author: "Test Author",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Missing Chapter",
				File:  "nonexistent.md",
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())

	// Should return an error about no chapters processed
	if err == nil {
		t.Fatal("Expected an error when no chapters are processed")
	}

	if result != nil {
		t.Error("Expected nil result when no chapters are processed")
	}

	// Check error message — now fails with a read error for the missing file.
	if !strings.Contains(err.Error(), "failed to read chapter") && !strings.Contains(err.Error(), "no chapters were processed") {
		t.Errorf("Expected error about missing chapter or no chapters processed, got: %v", err)
	}
}

// TestChapterPipelineFallbackID tests that fallback chapter IDs are generated correctly.
func TestChapterPipelineFallbackID(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a markdown file WITHOUT a heading
	chapterContent := `This is a chapter without a heading.

Just some regular paragraph text.
`
	chapterFile := filepath.Join(tmpDir, "chapter1.md")
	if err := os.WriteFile(chapterFile, []byte(chapterContent), 0o644); err != nil {
		t.Fatalf("Failed to write chapter file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Chapter One",
				File:  "chapter1.md",
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())

	if err != nil {
		t.Fatalf("Pipeline process failed: %v", err)
	}

	if len(result.Chapters) != 1 {
		t.Fatalf("Expected 1 chapter, got %d", len(result.Chapters))
	}

	// Verify fallback ID is 1-based (chapter-1)
	expectedID := "chapter-1"
	if result.Chapters[0].ID != expectedID {
		t.Errorf("Expected fallback ID %q, got %q", expectedID, result.Chapters[0].ID)
	}
}

// TestChapterPipelineMissingFile tests that missing chapter files are skipped.
func TestChapterPipelineMissingFile(t *testing.T) {
	tmpDir := t.TempDir()

	// Create one valid chapter file
	chapterContent := `# Chapter Two

This is the second chapter.
`
	chapterFile := filepath.Join(tmpDir, "chapter2.md")
	if err := os.WriteFile(chapterFile, []byte(chapterContent), 0o644); err != nil {
		t.Fatalf("Failed to write chapter file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Missing Chapter",
				File:  "nonexistent.md",
			},
			{
				Title: "Chapter Two",
				File:  "chapter2.md",
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	_, err = pipeline.Process(context.Background())

	// Should fail because one chapter file is missing.
	if err == nil {
		t.Fatal("Expected error when a chapter file is missing")
	}
	if !strings.Contains(err.Error(), "failed to read chapter") {
		t.Errorf("Expected error about failed chapter read, got: %v", err)
	}
}

// TestChapterPipelineGlossaryIntegration tests glossary integration.
// Note: This is a simplified test that verifies the glossary parameter is accepted.
// Full glossary functionality would require setting up actual glossary terms.
func TestChapterPipelineGlossaryIntegration(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a chapter with a word that could be highlighted
	chapterContent := `# Chapter One

This chapter mentions a term that should be glossarized.
`
	chapterFile := filepath.Join(tmpDir, "chapter1.md")
	if err := os.WriteFile(chapterFile, []byte(chapterContent), 0o644); err != nil {
		t.Fatalf("Failed to write chapter file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Chapter One",
				File:  "chapter1.md",
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Run pipeline with nil glossary (most tests will use nil)
	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())

	if err != nil {
		t.Fatalf("Pipeline process with nil glossary failed: %v", err)
	}

	if len(result.Chapters) != 1 {
		t.Fatalf("Expected 1 chapter, got %d", len(result.Chapters))
	}

	// Just verify the chapter was processed successfully
	chapter := result.Chapters[0]
	if chapter.Title != "Chapter One" {
		t.Errorf("Expected chapter title 'Chapter One', got %q", chapter.Title)
	}

	// Verify content is present
	if chapter.Content == "" {
		t.Error("Chapter content is empty")
	}
}

// TestChapterPipelineMultipleChapters tests processing multiple chapters.
func TestChapterPipelineMultipleChapters(t *testing.T) {
	tmpDir := t.TempDir()

	// Create multiple chapter files
	chapters := []struct {
		filename string
		content  string
		title    string
	}{
		{
			filename: "intro.md",
			content:  "# Introduction\n\nThis is the introduction.",
			title:    "Introduction",
		},
		{
			filename: "chapter1.md",
			content:  "# Chapter 1\n\nFirst chapter content.",
			title:    "Chapter 1",
		},
		{
			filename: "chapter2.md",
			content:  "# Chapter 2\n\nSecond chapter content.",
			title:    "Chapter 2",
		},
	}

	var chapterDefs []config.ChapterDef
	for _, ch := range chapters {
		filePath := filepath.Join(tmpDir, ch.filename)
		if err := os.WriteFile(filePath, []byte(ch.content), 0o644); err != nil {
			t.Fatalf("Failed to write chapter file: %v", err)
		}
		chapterDefs = append(chapterDefs, config.ChapterDef{
			Title: ch.title,
			File:  ch.filename,
		})
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: chapterDefs,
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())

	if err != nil {
		t.Fatalf("Pipeline process failed: %v", err)
	}

	// Verify all chapters were processed
	if len(result.Chapters) != 3 {
		t.Errorf("Expected 3 chapters, got %d", len(result.Chapters))
	}

	// Verify order and content
	expectedTitles := []string{"Introduction", "Chapter 1", "Chapter 2"}
	for i, expectedTitle := range expectedTitles {
		if i >= len(result.Chapters) {
			break
		}
		if result.Chapters[i].Title != expectedTitle {
			t.Errorf("Chapter %d: expected title %q, got %q", i, expectedTitle, result.Chapters[i].Title)
		}
	}

	// Verify chapter files list
	if len(result.ChapterFiles) != 3 {
		t.Errorf("Expected 3 chapter files, got %d", len(result.ChapterFiles))
	}
}

// TestChapterPipelineHeadings tests that headings are collected properly.
func TestChapterPipelineHeadings(t *testing.T) {
	tmpDir := t.TempDir()

	chapterContent := `# Main Heading

## Subheading 1

Some content here.

### Sub-subheading 1.1

More content.

## Subheading 2

Final section.
`
	chapterFile := filepath.Join(tmpDir, "chapter.md")
	if err := os.WriteFile(chapterFile, []byte(chapterContent), 0o644); err != nil {
		t.Fatalf("Failed to write chapter file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Chapter",
				File:  "chapter.md",
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())

	if err != nil {
		t.Fatalf("Pipeline process failed: %v", err)
	}

	// Verify headings were collected
	if len(result.AllHeadings) == 0 {
		t.Error("Expected headings to be collected, got none")
	}

	// The chapter's top-level entry is named after book.yaml, not after the
	// file's own h1: that h1 is stripped from the rendered page in favor of the
	// configured title, so a TOC built from it named the chapter something the
	// reader never sees.
	foundChapterHeading := false
	for _, heading := range result.AllHeadings {
		if strings.Contains(heading.Text, "Main Heading") {
			t.Errorf("file h1 %q should not appear in the collected headings", heading.Text)
		}
		if heading.Text == "Chapter" {
			foundChapterHeading = true
			if heading.Level != 1 {
				t.Errorf("Chapter heading should be level 1, got %d", heading.Level)
			}
		}
	}

	if !foundChapterHeading {
		t.Error("Expected to find the configured chapter title in collected headings")
	}
}

// TestChapterPipelineResolverIntegration tests that the cross-reference resolver is initialized.
func TestChapterPipelineResolverIntegration(t *testing.T) {
	tmpDir := t.TempDir()

	chapterContent := `# Chapter One

See [Section below](#section-reference) for details.

## Section Reference

Details here.
`
	chapterFile := filepath.Join(tmpDir, "chapter.md")
	if err := os.WriteFile(chapterFile, []byte(chapterContent), 0o644); err != nil {
		t.Fatalf("Failed to write chapter file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Chapter One",
				File:  "chapter.md",
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())

	if err != nil {
		t.Fatalf("Pipeline process failed: %v", err)
	}

	// Verify resolver is present and initialized
	if result.Resolver == nil {
		t.Error("Expected resolver to be initialized")
	}
}

// A cross-reference must work in both directions, and a figure declared in
// the Markdown must be numbered without the author registering anything.
func TestChapterPipelineCrossReferences(t *testing.T) {
	tmpDir := t.TempDir()

	chapters := map[string]string{
		"ch1.md": "# Chapter One\n\nForward to {{ref:deep-dive}}, figure {{ref:fig_arch}}, and {{ref:nope}}.\n\n" +
			`<figure id="fig_arch"><img src="a.png" alt="System architecture"></figure>` + "\n",
		"ch2.md": "# Chapter Two\n\nNothing here.\n",
		"ch3.md": "# Chapter Three\n\n## Deep Dive\n\nBack to {{ref:chapter-one}}.\n",
	}
	for name, body := range chapters {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{Title: "Test Book", Language: "en-US"},
		Chapters: []config.ChapterDef{
			{Title: "Chapter One", File: "ch1.md"},
			{Title: "Chapter Two", File: "ch2.md"},
			{Title: "Chapter Three", File: "ch3.md"},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())
	if err != nil {
		t.Fatalf("pipeline process failed: %v", err)
	}

	first := result.Chapters[0].Content
	// Forward reference into a later chapter.
	if !strings.Contains(first, `<a href="#deep-dive" class="ref-section">`) {
		t.Errorf("forward section reference was not resolved:\n%s", first)
	}
	// Figure declared in the same chapter, numbered and captioned.
	if !strings.Contains(first, `<a href="#fig_arch" class="ref-figure">Figure 1</a>`) {
		t.Errorf("figure reference was not resolved:\n%s", first)
	}
	if !strings.Contains(first, "<figcaption>Figure 1: System architecture</figcaption>") {
		t.Errorf("figure caption was not added:\n%s", first)
	}
	// Backward reference from the last chapter.
	last := result.Chapters[len(result.Chapters)-1].Content
	if !strings.Contains(last, `<a href="#chapter-one" class="ref-section">`) {
		t.Errorf("backward section reference was not resolved:\n%s", last)
	}

	// The one genuinely unknown ID stays literal and is reported exactly once.
	if !strings.Contains(first, "{{ref:nope}}") {
		t.Errorf("unknown reference should stay literal:\n%s", first)
	}
	var reported []projectIssue
	for _, issue := range result.Issues {
		if issue.Rule == "unresolved-cross-reference" {
			reported = append(reported, issue)
		}
	}
	if len(reported) != 1 || !strings.Contains(reported[0].Message, "{{ref:nope}}") {
		t.Errorf("expected exactly one unresolved-cross-reference issue, got %+v", reported)
	}
}

// A book written in Chinese keeps the Chinese labels.
func TestChapterPipelineCrossReferenceLanguage(t *testing.T) {
	tmpDir := t.TempDir()

	body := "# 第一章\n\n见 {{ref:fig_arch}}。\n\n" +
		`<figure id="fig_arch"><img src="a.png" alt="架构"></figure>` + "\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "ch1.md"), []byte(body), 0o644); err != nil {
		t.Fatalf("failed to write chapter: %v", err)
	}

	cfg := &config.BookConfig{
		Book:     config.BookMeta{Title: "测试", Language: "zh-CN"},
		Chapters: []config.ChapterDef{{Title: "第一章", File: "ch1.md"}},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())
	if err != nil {
		t.Fatalf("pipeline process failed: %v", err)
	}

	if !strings.Contains(result.Chapters[0].Content, `class="ref-figure">图1</a>`) {
		t.Errorf("Chinese book should keep Chinese labels:\n%s", result.Chapters[0].Content)
	}
}

// TestChapterPipelineNestedChapters tests processing nested chapter sections.
func TestChapterPipelineNestedChapters(t *testing.T) {
	tmpDir := t.TempDir()

	// Create chapter files
	chapterContent := `# Part One

Introductory content.
`
	part1File := filepath.Join(tmpDir, "part1.md")
	if err := os.WriteFile(part1File, []byte(chapterContent), 0o644); err != nil {
		t.Fatalf("Failed to write part1 file: %v", err)
	}

	sectionContent := `# Section One

Section content.
`
	section1File := filepath.Join(tmpDir, "section1.md")
	if err := os.WriteFile(section1File, []byte(sectionContent), 0o644); err != nil {
		t.Fatalf("Failed to write section1 file: %v", err)
	}

	// Create nested chapter structure
	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Part One",
				File:  "part1.md",
				Sections: []config.ChapterDef{
					{
						Title: "Section One",
						File:  "section1.md",
					},
				},
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())

	if err != nil {
		t.Fatalf("Pipeline process failed: %v", err)
	}

	// Should process both parent and child sections (flattened)
	if len(result.Chapters) != 2 {
		t.Errorf("Expected 2 chapters (parent + child), got %d", len(result.Chapters))
	}

	// Verify depth is set correctly
	if len(result.Chapters) >= 2 {
		if result.Chapters[0].Depth != 0 {
			t.Errorf("First chapter depth should be 0, got %d", result.Chapters[0].Depth)
		}
		if result.Chapters[1].Depth != 1 {
			t.Errorf("Second chapter depth should be 1, got %d", result.Chapters[1].Depth)
		}
	}
}

func TestChapterPipelineCanceledContext(t *testing.T) {
	tmpDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(tmpDir, "chapter.md"), []byte("# Title\n\ncontent"), 0o644); err != nil {
		t.Fatalf("Failed to write chapter file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: []config.ChapterDef{
			{
				Title: "Chapter 1",
				File:  "chapter.md",
			},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = pipeline.Process(ctx)
	if err == nil {
		t.Fatal("Expected context cancellation error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Expected context.Canceled, got %v", err)
	}
}

// TestParallelChapterParsingProducesSameResults verifies that parallel parsing
// produces identical results to sequential parsing.
func TestParallelChapterParsingProducesSameResults(t *testing.T) {
	tmpDir := t.TempDir()

	// Create multiple chapter files
	chapters := []struct {
		filename string
		content  string
		title    string
	}{
		{
			filename: "ch1.md",
			content:  "# Chapter 1\n\n## Section 1.1\n\nContent for section 1.1",
			title:    "Chapter 1",
		},
		{
			filename: "ch2.md",
			content:  "# Chapter 2\n\n## Section 2.1\n\nContent for section 2.1",
			title:    "Chapter 2",
		},
		{
			filename: "ch3.md",
			content:  "# Chapter 3\n\n## Section 3.1\n\nContent for section 3.1",
			title:    "Chapter 3",
		},
		{
			filename: "ch4.md",
			content:  "# Chapter 4\n\n## Section 4.1\n\nContent for section 4.1",
			title:    "Chapter 4",
		},
	}

	var chapterDefs []config.ChapterDef
	for _, ch := range chapters {
		filePath := filepath.Join(tmpDir, ch.filename)
		if err := os.WriteFile(filePath, []byte(ch.content), 0o644); err != nil {
			t.Fatalf("Failed to write chapter file: %v", err)
		}
		chapterDefs = append(chapterDefs, config.ChapterDef{
			Title: ch.title,
			File:  ch.filename,
		})
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: chapterDefs,
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Run sequential parsing
	seqPipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	seqResult, err := seqPipeline.ProcessWithOptions(context.Background(), chapterPipelineOptions{MaxConcurrency: 1})
	if err != nil {
		t.Fatalf("Sequential pipeline failed: %v", err)
	}

	// Run parallel parsing with max concurrency
	parPipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	parResult, err := parPipeline.ProcessWithOptions(context.Background(), chapterPipelineOptions{MaxConcurrency: 4})
	if err != nil {
		t.Fatalf("Parallel pipeline failed: %v", err)
	}

	// Compare results
	if len(seqResult.Chapters) != len(parResult.Chapters) {
		t.Errorf("Chapter count mismatch: seq=%d, par=%d", len(seqResult.Chapters), len(parResult.Chapters))
	}

	for i := 0; i < len(seqResult.Chapters) && i < len(parResult.Chapters); i++ {
		seqCh := seqResult.Chapters[i]
		parCh := parResult.Chapters[i]

		if seqCh.Title != parCh.Title {
			t.Errorf("Chapter %d title mismatch: seq=%q, par=%q", i, seqCh.Title, parCh.Title)
		}

		if seqCh.ID != parCh.ID {
			t.Errorf("Chapter %d ID mismatch: seq=%q, par=%q", i, seqCh.ID, parCh.ID)
		}

		if seqCh.Content != parCh.Content {
			t.Errorf("Chapter %d content mismatch", i)
		}

		if len(seqCh.Headings) != len(parCh.Headings) {
			t.Errorf("Chapter %d heading count mismatch: seq=%d, par=%d", i, len(seqCh.Headings), len(parCh.Headings))
		}
	}
}

// TestParallelChapterParsingErrorHandling verifies that an error in one chapter
// causes the entire pipeline to abort.
func TestParallelChapterParsingErrorHandling(t *testing.T) {
	tmpDir := t.TempDir()

	// Create valid chapters
	chapters := []struct {
		filename string
		content  string
		title    string
	}{
		{
			filename: "ch1.md",
			content:  "# Chapter 1\n\nContent",
			title:    "Chapter 1",
		},
		{
			filename: "ch2.md",
			content:  "# Chapter 2\n\nContent",
			title:    "Chapter 2",
		},
	}

	var chapterDefs []config.ChapterDef
	for _, ch := range chapters {
		filePath := filepath.Join(tmpDir, ch.filename)
		if err := os.WriteFile(filePath, []byte(ch.content), 0o644); err != nil {
			t.Fatalf("Failed to write chapter file: %v", err)
		}
		chapterDefs = append(chapterDefs, config.ChapterDef{
			Title: ch.title,
			File:  ch.filename,
		})
	}

	// Add a reference to a non-existent chapter
	chapterDefs = append(chapterDefs, config.ChapterDef{
		Title: "Missing Chapter",
		File:  "missing.md",
	})

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: chapterDefs,
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	_, err = pipeline.ProcessWithOptions(context.Background(), chapterPipelineOptions{MaxConcurrency: 4})

	// The missing chapter should now cause the pipeline to fail.
	if err == nil {
		t.Fatal("Expected error when a chapter file is missing")
	}
	if !strings.Contains(err.Error(), "failed to read chapter") {
		t.Errorf("Expected error about failed chapter read, got: %v", err)
	}
}

// TestParallelChapterParsingWithDifferentConcurrency tests parsing with various concurrency levels.
func TestParallelChapterParsingWithDifferentConcurrency(t *testing.T) {
	tmpDir := t.TempDir()

	// Create 10 chapters
	for i := 1; i <= 10; i++ {
		filename := filepath.Join(tmpDir, fmt.Sprintf("ch%d.md", i))
		content := fmt.Sprintf("# Chapter %d\n\nContent for chapter %d", i, i)
		if err := os.WriteFile(filename, []byte(content), 0o644); err != nil {
			t.Fatalf("Failed to write chapter: %v", err)
		}
	}

	// Create config with 10 chapters
	chapters := make([]config.ChapterDef, 10)
	for i := 0; i < 10; i++ {
		chapters[i] = config.ChapterDef{
			Title: fmt.Sprintf("Chapter %d", i+1),
			File:  fmt.Sprintf("ch%d.md", i+1),
		}
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Chapters: chapters,
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Test different concurrency levels
	concurrencyLevels := []int{0, 1, 2, 4, 8, 16} // 0 = default, negative = sequential

	for _, conc := range concurrencyLevels {
		pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
		result, err := pipeline.ProcessWithOptions(context.Background(), chapterPipelineOptions{MaxConcurrency: conc})

		if err != nil {
			t.Errorf("Concurrency level %d failed: %v", conc, err)
			continue
		}

		if len(result.Chapters) != 10 {
			t.Errorf("Concurrency level %d: expected 10 chapters, got %d", conc, len(result.Chapters))
		}

		// Verify all chapters are in order
		for i, ch := range result.Chapters {
			expectedTitle := fmt.Sprintf("Chapter %d", i+1)
			if ch.Title != expectedTitle {
				t.Errorf("Concurrency level %d, chapter %d: expected title %q, got %q", conc, i, expectedTitle, ch.Title)
			}
		}
	}
}

func TestFirstHeadingMatch(t *testing.T) {
	tests := []struct {
		name      string
		html      string
		wantFound bool
		wantLevel int
		wantInner string
	}{
		{
			name:      "simple h1",
			html:      `<h1>Title</h1>`,
			wantFound: true,
			wantLevel: 1,
			wantInner: "Title",
		},
		{
			name:      "h2 before h1",
			html:      `<h2>Sub</h2><h1>Main</h1>`,
			wantFound: true,
			wantLevel: 2,
			wantInner: "Sub",
		},
		{
			name:      "h1 with attributes",
			html:      `<h1 class="title" id="top">Hello</h1>`,
			wantFound: true,
			wantLevel: 1,
			wantInner: "Hello",
		},
		{
			name:      "no headings",
			html:      `<p>Just a paragraph</p>`,
			wantFound: false,
		},
		{
			name:      "heading with inner HTML",
			html:      `<h3><a href="#">Link Title</a></h3>`,
			wantFound: true,
			wantLevel: 3,
			wantInner: `<a href="#">Link Title</a>`,
		},
		{
			name:      "mismatched tags not matched",
			html:      `<h2>Content</h3><h1>Real</h1>`,
			wantFound: true,
			wantLevel: 1,
			wantInner: "Real",
		},
		{
			name:      "div before heading",
			html:      `<div align="center"><img src="logo.png"></div><h1>Project</h1>`,
			wantFound: true,
			wantLevel: 1,
			wantInner: "Project",
		},
		{
			name:      "closing tag case differs",
			html:      `<H2 id="x">Mixed</h2>`,
			wantFound: true,
			wantLevel: 2,
			wantInner: "Mixed",
		},
		{
			name:      "header element is not a heading",
			html:      `<header>Site</header><h3>Real</h3>`,
			wantFound: true,
			wantLevel: 3,
			wantInner: "Real",
		},
		{
			name:      "case insensitive",
			html:      `<H1>UPPER</H1>`,
			wantFound: true,
			wantLevel: 1,
			wantInner: "UPPER",
		},
		{
			name:      "multiline heading content",
			html:      "<h1>Multi\nLine\nTitle</h1>",
			wantFound: true,
			wantLevel: 1,
			wantInner: "Multi\nLine\nTitle",
		},
		{
			name:      "multiple h1 returns first",
			html:      `<h1>First</h1><h1>Second</h1>`,
			wantFound: true,
			wantLevel: 1,
			wantInner: "First",
		},
		{
			name:      "CJK heading text",
			html:      `<h1>区块链技术指南</h1>`,
			wantFound: true,
			wantLevel: 1,
			wantInner: "区块链技术指南",
		},
		{
			name:      "empty heading",
			html:      `<h1></h1><p>text</p>`,
			wantFound: true,
			wantLevel: 1,
			wantInner: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, level, inner, found := firstHeadingMatch(tt.html)
			if found != tt.wantFound {
				t.Fatalf("found = %v, want %v", found, tt.wantFound)
			}
			if !found {
				return
			}
			if level != tt.wantLevel {
				t.Errorf("level = %d, want %d", level, tt.wantLevel)
			}
			if inner != tt.wantInner {
				t.Errorf("inner = %q, want %q", inner, tt.wantInner)
			}
		})
	}
}

func TestStripDuplicateLeadingH1(t *testing.T) {
	tests := []struct {
		name         string
		html         string
		summaryTitle string
		want         string
	}{
		{
			name:         "empty summary title",
			html:         `<h1>Title</h1><p>content</p>`,
			summaryTitle: "",
			want:         `<h1>Title</h1><p>content</p>`,
		},
		{
			name:         "matching h1 stripped",
			html:         `<h1>Chapter One</h1><p>content</p>`,
			summaryTitle: "Chapter One",
			want:         `<p>content</p>`,
		},
		{
			name:         "non-matching h1 also stripped",
			html:         `<h1>Different Title</h1><p>content</p>`,
			summaryTitle: "Chapter One",
			want:         `<p>content</p>`,
		},
		{
			name:         "matching h2 stripped",
			html:         `<h2>Section</h2><p>content</p>`,
			summaryTitle: "Section",
			want:         `<p>content</p>`,
		},
		{
			name:         "non-matching h2 kept",
			html:         `<h2>Different</h2><p>content</p>`,
			summaryTitle: "Section",
			want:         `<h2>Different</h2><p>content</p>`,
		},
		{
			name:         "div before h1",
			html:         `<div align="center"><img src="badge.svg"></div><h1>Project</h1><p>content</p>`,
			summaryTitle: "Project",
			want:         `<div align="center"><img src="badge.svg"></div><p>content</p>`,
		},
		{
			name:         "no headings",
			html:         `<p>Just paragraphs</p>`,
			summaryTitle: "Title",
			want:         `<p>Just paragraphs</p>`,
		},
		{
			name:         "h1 with inline code matches stripped summary",
			html:         `<h1><code>Project</code></h1><p>content</p>`,
			summaryTitle: "Project",
			want:         `<p>content</p>`,
		},
		{
			// Only a heading that opens the chapter echoes its title; one
			// further down is content and must survive.
			name:         "matching h2 after prose kept",
			html:         `<p>Intro paragraph.</p><h2>Section</h2><p>content</p>`,
			summaryTitle: "Section",
			want:         `<p>Intro paragraph.</p><h2>Section</h2><p>content</p>`,
		},
		{
			name:         "matching h2 after text-free badges stripped",
			html:         `<p><a href="ci"><img src="badge.svg" alt="ci"></a></p><h2>Section</h2><p>content</p>`,
			summaryTitle: "Section",
			want:         `<p><a href="ci"><img src="badge.svg" alt="ci"></a></p><p>content</p>`,
		},
		{
			name:         "whitespace-padded summary title matches",
			html:         `<h1>Chapter One</h1><p>content</p>`,
			summaryTitle: "  Chapter One  ",
			want:         `<p>content</p>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripDuplicateLeadingH1(tt.html, tt.summaryTitle)
			if got != tt.want {
				t.Errorf("stripDuplicateLeadingH1() = %q, want %q", got, tt.want)
			}
		})
	}
}

func BenchmarkStripDuplicateLeadingH1(b *testing.B) {
	body := `<div align="center"><img src="logo.png"></div><h1 id="t">Title</h1>` +
		strings.Repeat("<p>Paragraph text with <code>code</code> and <a href=\"#x\">links</a>.</p>\n<h2 id=\"s\">Section</h2>\n", 400)
	for b.Loop() {
		stripDuplicateLeadingH1(body, "Title")
	}
}

// TestChapterPipelineTOCHeadingsMatchTheRenderedPages checks that the headings
// the table of contents is built from name each chapter the way the reader sees
// it, and anchor the entry at the id the chapter <div> actually carries.
//
// Both used to be taken straight from the Markdown file: the TOC listed the
// file's own h1 (which the renderer strips in favor of the book.yaml title),
// and linked to that h1's id — which breaks as soon as two chapters share a
// title and the second chapter's id gets de-duplicated.
func TestChapterPipelineTOCHeadingsMatchTheRenderedPages(t *testing.T) {
	tmpDir := t.TempDir()

	for _, f := range []struct{ name, body string }{
		{"first.md", "# File Heading\n\nFirst.\n\n## Shared Section\n\nMore.\n"},
		{"second.md", "# File Heading\n\nSecond.\n"},
		{"third.md", "Some context.\n\n## First\n\n## Second\n"},
	} {
		if err := os.WriteFile(filepath.Join(tmpDir, f.name), []byte(f.body), 0o644); err != nil {
			t.Fatalf("write %s: %v", f.name, err)
		}
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{Title: "Test Book"},
		Chapters: []config.ChapterDef{
			{Title: "Getting Started", File: "first.md"},
			{Title: "Going Further", File: "second.md"},
			{Title: "Details", File: "third.md"},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)

	result, err := pipeline.Process(context.Background())
	if err != nil {
		t.Fatalf("Pipeline process failed: %v", err)
	}

	if nav := result.Chapters[2].Headings; len(nav) != 2 || nav[0].Title != "First" || nav[1].Title != "Second" {
		t.Fatalf("the first subsection must remain in navigation when the chapter has no h1: %+v", nav)
	}
	titles := make([]string, 0, len(result.AllHeadings))
	idByTitle := make(map[string]string, len(result.AllHeadings))
	for _, h := range result.AllHeadings {
		titles = append(titles, h.Text)
		idByTitle[h.Text] = h.ID
	}

	for _, want := range []string{"Getting Started", "Going Further"} {
		if !strings.Contains(strings.Join(titles, "|"), want) {
			t.Errorf("configured chapter title %q missing from TOC headings %v", want, titles)
		}
	}
	if strings.Contains(strings.Join(titles, "|"), "File Heading") {
		t.Errorf("TOC headings still use the file h1 instead of the configured title: %v", titles)
	}

	// The two chapters share a file heading, so their ids collide and the
	// second one is de-duplicated. The TOC must follow that, or its link
	// jumps to the wrong chapter.
	chapterIDs := make(map[string]bool, len(result.Chapters))
	for _, ch := range result.Chapters {
		chapterIDs[ch.ID] = true
	}
	for _, title := range []string{"Getting Started", "Going Further"} {
		if !chapterIDs[idByTitle[title]] {
			t.Errorf("TOC entry %q links to #%s, which is not the id of any chapter (%v)",
				title, idByTitle[title], chapterIDs)
		}
	}
	if idByTitle["Getting Started"] == idByTitle["Going Further"] {
		t.Errorf("both chapters share the TOC anchor #%s", idByTitle["Getting Started"])
	}
}

func TestSingleDocumentLinksToRepeatedSourceTitles(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "one.md"), "# 概述\n\n[Forward](two.md#概述) [Details](two.md#summary) First[^1].\n\n## Summary\n\n[^1]: First note.\n")
	writeTestFile(t, filepath.Join(dir, "two.md"), "# 概述\n\n[Local](#概述) [Section](#summary) Second[^1].\n\n## Summary\n\n[^1]: Second note.\n")
	writeTestFile(t, filepath.Join(dir, "three.md"), "## 概述\n\n[Back](two.md#概述) [Kept](#概述)\n")
	cfg := config.DefaultConfig()
	cfg.SetBaseDir(dir)
	cfg.Chapters = []config.ChapterDef{
		{Title: "First", File: "one.md"},
		{Title: "Second", File: "two.md"},
		{Title: "Third", File: "three.md"},
	}
	thm, err := theme.NewThemeManager().Get("technical")
	if err != nil {
		t.Fatal(err)
	}
	book, err := newChapterPipeline(cfg, thm, nil, discardLogger(), nil).Process(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"概述", "概述", ""} {
		if got := book.Chapters[i].TitleAnchor; got != want {
			t.Errorf("chapter %d title anchor = %q, want %q", i+1, got, want)
		}
	}
	parts := &renderer.RenderParts{ChaptersHTML: rewriteChapterLinks(book.Chapters, book.ChapterFiles)}
	standalone, err := renderer.NewStandaloneHTMLRenderer(cfg, thm)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := renderer.NewHTMLRenderer(cfg, thm)
	if err != nil {
		t.Fatal(err)
	}
	for format, render := range map[string]func(*renderer.RenderParts) (string, error){"HTML": standalone.Render, "PDF": pdf.Render} {
		doc, err := render(parts)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`href="#概述-2">Forward`, `href="#概述-2">Local`, `href="#概述-2">Back`,
			`href="#概述-2--summary">Details`, `href="#概述-2--summary">Section`,
			`href="#概述-3--概述">Kept`, `id="概述-3--概述"`,
			`href="#概述-2--fn:1"`, `href="#概述-2--fnref:1"`,
		} {
			if !strings.Contains(doc, want) {
				t.Errorf("%s missing %s", format, want)
			}
		}
	}
}

func TestPrintedTOCUsesChapterStructureEvenWhenSourceHasNoH1(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "parent.md"), "# Start\n\n## Details\n\nParent prose.\n")
	writeTestFile(t, filepath.Join(dir, "nested.md"), "## First Section\n\nNested prose.\n\n###### Deep Detail\n\n# Another Heading\n")
	writeTestFile(t, filepath.Join(dir, "end.md"), "A chapter with prose and no heading.\n")
	writeTestFile(t, filepath.Join(dir, "source-title.md"), "# Source Title\n\nA chapter without a configured title.\n")
	writeTestFile(t, filepath.Join(dir, "finale.md"), "A file with neither configured nor source title.\n")

	cfg := config.DefaultConfig()
	cfg.SetBaseDir(dir)
	cfg.Chapters = []config.ChapterDef{
		{Title: "Parent", File: "parent.md", Section: "Part One", Sections: []config.ChapterDef{
			{Title: "Child", File: "nested.md"},
		}},
		{Title: "End", File: "end.md"},
		{File: "source-title.md"},
		{File: "finale.md"},
	}
	thm, err := theme.NewThemeManager().Get("technical")
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	// A source H2 and the chapter containing it can share the same raw ID.
	// Preserving the owner and kind lets the PDF renderer resolve both anchors.
	want := []toc.HeadingInfo{
		{Level: 1, Text: "Parent", ID: "start", Section: "Part One", Chapter: true, SourceChapter: "start", SourceFile: "parent.md"},
		{Level: 2, Text: "Details", ID: "details", Subheading: true, SourceChapter: "start"},
		{Level: 2, Text: "Child", ID: "first-section", SourceChapter: "first-section", SourceFile: "nested.md"},
		{Level: 3, Text: "First Section", ID: "first-section", Subheading: true, SourceChapter: "first-section"},
		{Level: 7, Text: "Deep Detail", ID: "deep-detail", Subheading: true, SourceChapter: "first-section"},
		{Level: 3, Text: "Another Heading", ID: "another-heading", Subheading: true, SourceChapter: "first-section"},
		{Level: 1, Text: "End", ID: "chapter-3", Chapter: true, SourceChapter: "chapter-3", SourceFile: "end.md"},
		{Level: 1, Text: "Source Title", ID: "source-title", Chapter: true, SourceChapter: "source-title", SourceFile: "source-title.md"},
		{Level: 1, Text: "Finale", ID: "chapter-5", Chapter: true, SourceChapter: "chapter-5", SourceFile: "finale.md"},
	}
	if !slices.Equal(result.AllHeadings, want) {
		t.Fatalf("TOC headings = %+v, want %+v", result.AllHeadings, want)
	}
	if got := tocHeadingsForBook(result.AllHeadings, false, 6); len(got) != len(want)-1 {
		t.Errorf("toc_max_depth 6 retained a nested H6 at level 7: %+v", got)
	}
	if got := tocHeadingsForBook(result.AllHeadings, false, 1); !slices.Equal(got, append([]toc.HeadingInfo{want[0]}, want[6:]...)) {
		t.Errorf("toc_max_depth 1 should retain both configured top-level chapters: %+v", got)
	}
}

func TestNumberTOCChaptersKeepsAuthoredPrefixes(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: " Preface ", Chapter: true},
		{Level: 1, Text: "Foreword", Chapter: true},
		{Level: 1, Text: "前言", Chapter: true},
		{Level: 1, Text: "序言", Chapter: true},
		{Level: 1, Text: "序", Chapter: true},
		{Level: 1, Text: "Introduction", Chapter: true},
		{Level: 2, Text: "A body heading", Subheading: true},
		{Level: 2, Text: "A nested chapter"},
		{Level: 1, Text: "Chapter 7: Basics", Chapter: true, Section: "Part One"},
		{Level: 1, Text: "Basics continued", Chapter: true},
		{Level: 1, Text: "第九章进阶", Chapter: true},
		{Level: 1, Text: "Chapter Ten", Chapter: true},
		{Level: 1, Text: "Chapter XI. Advanced", Chapter: true},
		{Level: 1, Text: "Conclusion", Chapter: true},
		{Level: 1, Text: "Glossary", Ungrouped: true},
	}
	numbered := numberTOCChapters(headings)
	want := []int{0, 0, 0, 0, 0, 1, 0, 0, 0, 8, 0, 0, 0, 12, 0}
	for i := range numbered {
		if numbered[i].Number != want[i] {
			t.Errorf("%q number = %d, want %d", numbered[i].Text, numbered[i].Number, want[i])
		}
		if numbered[i].Text != headings[i].Text || headings[i].Number != 0 {
			t.Errorf("chapter numbering modified the original heading or title: %+v vs %+v", numbered[i], headings[i])
		}
	}
}

// A GitBook-style book opens with its root README, titled after the book, and
// numbers its own chapters; appendices, an epilogue, a change log and a
// contributing page sit around them. None of those is a chapter: numbering
// them printed "第一章 <book title>" above the real chapter one and
// "第十五章 附录" at the end of the contents.
func TestNumberTOCChaptersSkipsTitlePagesAndBackMatter(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "区块链技术指南", Chapter: true, SourceFile: "README.md"},
		{Level: 1, Text: "OpenClaw: Beginner to Expert", Chapter: true, SourceFile: "README_en.md"},
		{Level: 1, Text: "Version History", Chapter: true, SourceFile: "revision.md"},
		{Level: 1, Text: "如何贡献", Chapter: true, SourceFile: "CONTRIBUTING.md"},
		{Level: 1, Text: "区块链的诞生", Chapter: true, SourceFile: "01_history/README.md"},
		{Level: 2, Text: "A section", SourceFile: "01_history/1.1.md"},
		{Level: 1, Text: "核心技术概览", Chapter: true, SourceFile: "02_overview/README.md"},
		{Level: 1, Text: "结语：从工具到伙伴", Chapter: true, SourceFile: "epilogue.md"},
		{Level: 1, Text: "附录", Chapter: true, SourceFile: "appendix/README.md"},
		{Level: 1, Text: "附录 A：术语表", Chapter: true, SourceFile: "appendix/a.md"},
		{Level: 1, Text: "Appendix B: Tools", Chapter: true, SourceFile: "appendix/b.md"},
		{Level: 1, Text: "References", Chapter: true, SourceFile: "references.md"},
		{Level: 1, Text: "Appendicitis in fiction", Chapter: true, SourceFile: "03_story/README.md"},
	}
	numbered := numberTOCChapters(headings)
	want := []int{0, 0, 0, 0, 1, 0, 2, 0, 0, 0, 0, 0, 3}
	for i := range numbered {
		if numbered[i].Number != want[i] {
			t.Errorf("%q number = %d, want %d", numbered[i].Text, numbered[i].Number, want[i])
		}
	}

	// A book that numbers its own chapters keeps its numbers, and the
	// appendix after chapter 14 is not chapter 15.
	authored := numberTOCChapters([]toc.HeadingInfo{
		{Level: 1, Text: "发布工程指南", Chapter: true, SourceFile: "README.md"},
		{Level: 1, Text: "第十四章：发布平台", Chapter: true, SourceFile: "14_platform/README.md"},
		{Level: 1, Text: "附录", Chapter: true, SourceFile: "appendix/README.md"},
	})
	for _, h := range authored {
		if h.Number != 0 {
			t.Errorf("%q number = %d, want 0", h.Text, h.Number)
		}
	}
}

// TestNormalizeLineEndings covers the byte-level normalization directly.
func TestNormalizeLineEndings(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"lf is untouched", "# A\n\nbody\n", "# A\n\nbody\n"},
		{"crlf becomes lf", "# A\r\n\r\nbody\r\n", "# A\n\nbody\n"},
		{"lone cr becomes lf", "# A\r\rbody\r", "# A\n\nbody\n"},
		{"mixed cr and crlf", "# A\r\n\rbody\r\n", "# A\n\nbody\n"},
		{"no line endings at all", "abc", "abc"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(NormalizeLineEndings([]byte(tt.input)))
			if got != tt.want {
				t.Errorf("normalizeLineEndings(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// TestChapterPipelineLoneCRLineEndings guards against the silent data loss a
// classic-Mac (CR-only) chapter used to cause: goldmark saw one long line, so
// the whole body was swallowed into the leading heading and the page shipped
// blank apart from its title, with no warning and a successful build.
func TestChapterPipelineLoneCRLineEndings(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("MDPRESS_CACHE_DIR", filepath.Join(tmpDir, "cache"))

	chapterFile := filepath.Join(tmpDir, "chapter1.md")
	crContent := "# Chapter One\r\rSome text here.\r\r## Section Two\r\rMore text.\r"
	if err := os.WriteFile(chapterFile, []byte(crContent), 0o644); err != nil {
		t.Fatalf("Failed to write chapter file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{Title: "Test Book", Author: "Test Author"},
		Chapters: []config.ChapterDef{
			{Title: "Chapter One", File: "chapter1.md"},
		},
	}
	cfg.SetBaseDir(tmpDir)

	themeManager := theme.NewThemeManager()
	thm, err := themeManager.Get("technical")
	if err != nil {
		t.Fatalf("Failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())
	if err != nil {
		t.Fatalf("Pipeline process failed: %v", err)
	}
	if len(result.Chapters) != 1 {
		t.Fatalf("Expected 1 chapter, got %d", len(result.Chapters))
	}

	content := result.Chapters[0].Content
	for _, want := range []string{"Some text here.", "More text."} {
		if !strings.Contains(content, want) {
			t.Errorf("Chapter body lost %q; CR-only line endings collapsed the file.\ngot: %q", want, content)
		}
	}
	if !strings.Contains(content, "<h2") {
		t.Errorf("Expected '## Section Two' to render as an h2, got: %q", content)
	}
	if strings.Contains(content, "\r") {
		t.Errorf("Chapter HTML still carries a raw CR: %q", content)
	}
	if len(result.Chapters[0].Headings) == 0 {
		t.Error("Expected at least one heading; the TOC and search index would be empty")
	}
}

// Heading ids are unique only within a chapter. When two chapters both have a
// "Setup" section, a {{ref:setup}} written in the second chapter means the
// second chapter's section, not the first one the book happened to register.
func TestChapterPipelineCrossReferenceScopedToChapter(t *testing.T) {
	tmpDir := t.TempDir()

	chapters := map[string]string{
		"ch1.md": "# Chapter One\n\n## Setup\n\nFirst setup.\n",
		"ch2.md": "# Chapter Two\n\n## Intro\n\nText.\n\n## Setup\n\nSee {{ref:setup}}.\n",
	}
	for name, body := range chapters {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{Title: "Test Book", Language: "en-US"},
		Chapters: []config.ChapterDef{
			{Title: "Chapter One", File: "ch1.md"},
			{Title: "Chapter Two", File: "ch2.md"},
		},
	}
	cfg.SetBaseDir(tmpDir)

	thm, err := theme.NewThemeManager().Get("technical")
	if err != nil {
		t.Fatalf("failed to get theme: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	pipeline := newChapterPipeline(cfg, thm, nil, logger, nil)
	result, err := pipeline.Process(context.Background())
	if err != nil {
		t.Fatalf("pipeline process failed: %v", err)
	}

	// Numbering: ch1 = 1, its Setup = 1.1; ch2 = 2, Intro = 2.1, Setup = 2.2.
	second := result.Chapters[1].Content
	if !strings.Contains(second, `class="ref-section">§2.2</a>`) {
		t.Errorf("{{ref:setup}} in chapter 2 should resolve to chapter 2's Setup (§2.2):\n%s", second)
	}
	if strings.Contains(second, "§1.1") {
		t.Errorf("{{ref:setup}} in chapter 2 resolved to chapter 1's Setup:\n%s", second)
	}
	for _, issue := range result.Issues {
		if issue.Rule == "unresolved-cross-reference" {
			t.Errorf("unexpected unresolved reference: %+v", issue)
		}
	}
}

// afterParseMarker is an after_parse plugin that stamps each chapter with its
// file and index, and records how many chapters it was handed at once.
type afterParseMarker struct {
	mu            sync.Mutex
	inside, calls int
	overlapped    bool
}

func (m *afterParseMarker) Name() string                  { return "marker" }
func (m *afterParseMarker) Version() string               { return "1.0.0" }
func (m *afterParseMarker) Description() string           { return "" }
func (m *afterParseMarker) Init(*config.BookConfig) error { return nil }
func (m *afterParseMarker) Hooks() []plugin.Phase         { return []plugin.Phase{plugin.PhaseAfterParse} }
func (m *afterParseMarker) Cleanup() error                { return nil }
func (m *afterParseMarker) Execute(ctx *plugin.HookContext) (*plugin.HookResult, error) {
	m.mu.Lock()
	m.inside++
	m.calls++
	m.overlapped = m.overlapped || m.inside > 1
	m.mu.Unlock()
	time.Sleep(time.Millisecond)
	m.mu.Lock()
	m.inside--
	m.mu.Unlock()
	return &plugin.HookResult{Content: ctx.Content + fmt.Sprintf("<p>after:%s:%d</p>", ctx.ChapterFile, ctx.ChapterIndex)}, nil
}

// TestAfterParseRunsInParseWorkers pins that the after_parse hook, now run by
// the parallel parse workers, still gives every chapter its own result in
// chapter order, calls each plugin once per chapter, and never hands one
// plugin two chapters at once.
func TestAfterParseRunsInParseWorkers(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.BookConfig{Book: config.BookMeta{Title: "Hooks"}}
	for i := range 12 {
		file := fmt.Sprintf("ch%02d.md", i)
		writeTestFile(t, filepath.Join(dir, file), fmt.Sprintf("# Chapter %d\n\nText %d.\n", i, i))
		cfg.Chapters = append(cfg.Chapters, config.ChapterDef{Title: fmt.Sprintf("Chapter %d", i), File: file})
	}
	cfg.SetBaseDir(dir)
	marker := &afterParseMarker{}
	mgr := plugin.NewManager()
	mgr.Register(marker)

	pipeline := newChapterPipeline(cfg, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), mgr)
	result, err := pipeline.ProcessWithOptions(context.Background(), chapterPipelineOptions{MaxConcurrency: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Chapters) != 12 || marker.calls != 12 {
		t.Fatalf("chapters %d, plugin calls %d; want 12 of each", len(result.Chapters), marker.calls)
	}
	for i, ch := range result.Chapters {
		if want := fmt.Sprintf("<p>after:ch%02d.md:%d</p>", i, i); !strings.Contains(ch.Content, want) || strings.Count(ch.Content, "after:") != 1 {
			t.Errorf("chapter %d content = %q, want its own %q", i, ch.Content, want)
		}
	}
	if marker.overlapped {
		t.Error("the plugin was handed two chapters at once")
	}
}

// TestInferTitleFromPath tests inferring title from path
func TestInferTitleFromPath(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{"simple file", "preface.md", "Preface"},
		{"subdirectory README", "chapter01/README.md", "Chapter01"},
		{"nested path", "part1/intro.md", "Part1 - intro"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := InferTitleFromPath(tt.path)
			if got != tt.want {
				t.Errorf("inferTitleFromPath(%q) = %q, expected %q", tt.path, got, tt.want)
			}
		})
	}
}

// TestInferTitleFromPathBasic tests basic title inference from file paths.
func TestInferTitleFromPathBasic(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "chapter01/README.md",
			expected: "Chapter01",
		},
		{
			input:    "preface.md",
			expected: "Preface",
		},
		{
			input:    "part1/intro.md",
			expected: "Part1 - intro",
		},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := InferTitleFromPath(tt.input)
			if result != tt.expected {
				t.Errorf("inferTitleFromPath(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestInferTitleFromPathWithMultipleDirectories tests paths with nested directories.
func TestInferTitleFromPathWithMultipleDirectories(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "part1/chapter1/section1.md",
			expected: "Part1 - chapter1 - section1",
		},
		{
			input:    "docs/advanced/networking.md",
			expected: "Docs - advanced - networking",
		},
		{
			input:    "a/b/c/d.md",
			expected: "A - b - c - d",
		},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := InferTitleFromPath(tt.input)
			if result != tt.expected {
				t.Errorf("inferTitleFromPath(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestInferTitleFromPathREADMEHandling tests README file naming special cases.
func TestInferTitleFromPathREADMEHandling(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "README.md",
			expected: "README",
		},
		{
			input:    "section/README.md",
			expected: "Section",
		},
		{
			input:    "part1/chapter2/README.MD",
			expected: "Part1 - chapter2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := InferTitleFromPath(tt.input)
			if result != tt.expected {
				t.Errorf("inferTitleFromPath(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestInferTitleFromPathMixedCase tests case handling.
func TestInferTitleFromPathMixedCase(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "MyProject.md",
			expected: "MyProject",
		},
		{
			input:    "mYfILE.md",
			expected: "MYfILE",
		},
		{
			input:    "chapter/INTRO.md",
			expected: "Chapter - INTRO",
		},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := InferTitleFromPath(tt.input)
			if result != tt.expected {
				t.Errorf("inferTitleFromPath(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestInferTitleFromPathEdgeCases tests edge cases in title inference.
func TestInferTitleFromPathEdgeCases(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    ".md",
			expected: "",
		},
		{
			input:    "a.md",
			expected: "A",
		},
		{
			input:    "README.MD",
			expected: "README",
		},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := InferTitleFromPath(tt.input)
			if result != tt.expected {
				t.Errorf("inferTitleFromPath(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}
