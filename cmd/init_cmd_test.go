package cmd

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

// extractTitleFromFile is a test wrapper for utils.ExtractTitleFromFile.
// This allows tests to call the function without the package prefix.
func extractTitleFromFile(path string) string {
	return utils.ExtractTitleFromFile(path)
}

// TestExtractTitleFromFileBasic tests H1 heading extraction.
func TestExtractTitleFromFileBasic(t *testing.T) {
	tmpDir := t.TempDir()

	tests := []struct {
		filename string
		content  string
		expected string
	}{
		{
			filename: "simple.md",
			content:  "# Hello World\nSome content",
			expected: "Hello World",
		},
		{
			filename: "with_spaces.md",
			content:  "#   Padded Title   \nContent",
			expected: "Padded Title",
		},
		{
			filename: "no_heading.md",
			content:  "## Second level\nNo H1 here",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			path := filepath.Join(tmpDir, tt.filename)
			if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
				t.Fatalf("failed to write test file: %v", err)
			}

			result := extractTitleFromFile(path)
			if result != tt.expected {
				t.Errorf("extractTitleFromFile(%q) = %q, want %q", path, result, tt.expected)
			}
		})
	}
}

// TestExtractTitleFromFileWithMultipleHeadings tests that only the first H1 is extracted.
func TestExtractTitleFromFileWithMultipleHeadings(t *testing.T) {
	tmpDir := t.TempDir()

	content := `# First Heading
Some content

# Second Heading
More content`

	path := filepath.Join(tmpDir, "multi.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	result := extractTitleFromFile(path)
	expected := "First Heading"
	if result != expected {
		t.Errorf("extractTitleFromFile() = %q, want %q", result, expected)
	}
}

// TestExtractTitleFromFileEmptyFile tests extraction from empty files.
func TestExtractTitleFromFileEmptyFile(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "empty.md")

	if err := os.WriteFile(path, []byte(""), 0o644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	result := extractTitleFromFile(path)
	if result != "" {
		t.Errorf("extractTitleFromFile() on empty file = %q, want empty string", result)
	}
}

// TestExtractTitleFromFileNonexistent tests error handling for missing files.
func TestExtractTitleFromFileNonexistent(t *testing.T) {
	result := extractTitleFromFile("/nonexistent/path/file.md")
	if result != "" {
		t.Errorf("extractTitleFromFile() on missing file = %q, want empty string", result)
	}
}

// TestExtractTitleFromFileFirstFiftyLines tests the 50-line limit.
func TestExtractTitleFromFileFirstFiftyLines(t *testing.T) {
	tmpDir := t.TempDir()

	// Create content with H1 on line 51 (should not be extracted)
	lines := make([]string, 52)
	for i := 0; i < 50; i++ {
		lines[i] = fmt.Sprintf("Line %d", i+1)
	}
	lines[50] = "# Should Not Extract"
	lines[51] = "Content after line 50"

	content := strings.Join(lines, "\n")
	path := filepath.Join(tmpDir, "fifty.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	result := extractTitleFromFile(path)
	if result != "" {
		t.Errorf("extractTitleFromFile() = %q, want empty (H1 beyond line 50)", result)
	}
}

// TestExtractTitleFromFileAtLineLimit tests H1 exactly at line 50.
func TestExtractTitleFromFileAtLineLimit(t *testing.T) {
	tmpDir := t.TempDir()

	lines := make([]string, 50)
	for i := 0; i < 49; i++ {
		lines[i] = fmt.Sprintf("Line %d", i+1)
	}
	lines[49] = "# At Line 50"

	content := strings.Join(lines, "\n")
	path := filepath.Join(tmpDir, "at_limit.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	result := extractTitleFromFile(path)
	expected := "At Line 50"
	if result != expected {
		t.Errorf("extractTitleFromFile() = %q, want %q", result, expected)
	}
}

// TestScanMarkdownFilesBasic tests directory scanning for Markdown files.
func TestScanMarkdownFilesBasic(t *testing.T) {
	tmpDir := t.TempDir()

	// Create test files
	if err := os.WriteFile(filepath.Join(tmpDir, "file1.md"), []byte("# File 1"), 0o644); err != nil {
		t.Fatalf("failed to create file1.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "file2.md"), []byte("# File 2"), 0o644); err != nil {
		t.Fatalf("failed to create file2.md: %v", err)
	}

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 2 {
		t.Errorf("scanMarkdownFiles() found %d files, want 2", len(files))
	}
}

// TestScanMarkdownFilesIgnoresNonMarkdown tests that non-Markdown files are skipped.
func TestScanMarkdownFilesIgnoresNonMarkdown(t *testing.T) {
	tmpDir := t.TempDir()

	// Create various files
	os.WriteFile(filepath.Join(tmpDir, "file1.md"), []byte("# File 1"), 0o644)   //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "file2.txt"), []byte("Text file"), 0o644) //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "file3.json"), []byte("{}"), 0o644)       //nolint:errcheck

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 1 {
		t.Errorf("scanMarkdownFiles() found %d files, want 1", len(files))
	}
	if len(files) > 0 && files[0].RelPath != "file1.md" {
		t.Errorf("scanMarkdownFiles() found %q, want file1.md", files[0].RelPath)
	}
}

// TestScanMarkdownFilesNestedDirectories tests scanning nested directories.
func TestScanMarkdownFilesNestedDirectories(t *testing.T) {
	tmpDir := t.TempDir()

	// Create nested structure
	if err := os.MkdirAll(filepath.Join(tmpDir, "part1", "chapter1"), 0o755); err != nil {
		t.Fatalf("failed to create directories: %v", err)
	}

	os.WriteFile(filepath.Join(tmpDir, "intro.md"), []byte("# Intro"), 0o644)                          //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "part1", "overview.md"), []byte("# Overview"), 0o644)           //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "part1", "chapter1", "content.md"), []byte("# Content"), 0o644) //nolint:errcheck

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 3 {
		t.Errorf("scanMarkdownFiles() found %d files, want 3", len(files))
	}

	// Check sorting: should be by depth first
	expectedPaths := []string{"intro.md", "part1/overview.md", "part1/chapter1/content.md"}
	for i, expected := range expectedPaths {
		if i < len(files) && files[i].RelPath != expected {
			t.Errorf("files[%d].RelPath = %q, want %q", i, files[i].RelPath, expected)
		}
	}
}

// TestScanMarkdownFilesSkipsHiddenDirs tests that hidden directories are skipped.
func TestScanMarkdownFilesSkipsHiddenDirs(t *testing.T) {
	tmpDir := t.TempDir()

	// Create visible and hidden directories
	os.MkdirAll(filepath.Join(tmpDir, ".git"), 0o755)                                     //nolint:errcheck
	os.MkdirAll(filepath.Join(tmpDir, "visible"), 0o755)                                  //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, ".git", "file.md"), []byte("# Git"), 0o644)        //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "visible", "file.md"), []byte("# Visible"), 0o644) //nolint:errcheck

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 1 {
		t.Errorf("scanMarkdownFiles() found %d files, want 1 (hidden dirs should be skipped)", len(files))
	}
}

// TestScanMarkdownFilesSkipsDependencyDirs tests that vendor and node_modules are skipped.
func TestScanMarkdownFilesSkipsDependencyDirs(t *testing.T) {
	tmpDir := t.TempDir()

	os.MkdirAll(filepath.Join(tmpDir, "vendor"), 0o755)                                            //nolint:errcheck
	os.MkdirAll(filepath.Join(tmpDir, "node_modules"), 0o755)                                      //nolint:errcheck
	os.MkdirAll(filepath.Join(tmpDir, "src"), 0o755)                                               //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "vendor", "file.md"), []byte("# Vendor"), 0o644)            //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "node_modules", "file.md"), []byte("# NodeModules"), 0o644) //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "src", "file.md"), []byte("# Source"), 0o644)               //nolint:errcheck

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 1 {
		t.Errorf("scanMarkdownFiles() found %d files, want 1", len(files))
	}
	if len(files) > 0 && files[0].RelPath != "src/file.md" {
		t.Errorf("scanMarkdownFiles() = %q, want src/file.md", files[0].RelPath)
	}
}

// TestScanMarkdownFilesKeepsTopLevelREADME covers the top-level README.md.
// It used to be dropped, which removed a chapter that zero-config discovery
// includes: running init on a buildable project made content disappear.
func TestScanMarkdownFilesKeepsTopLevelREADME(t *testing.T) {
	tmpDir := t.TempDir()

	os.WriteFile(filepath.Join(tmpDir, "README.md"), []byte("# Top Level"), 0o644)          //nolint:errcheck
	os.MkdirAll(filepath.Join(tmpDir, "chapter"), 0o755)                                    //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "chapter", "README.md"), []byte("# Chapter"), 0o644) //nolint:errcheck

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 2 {
		t.Fatalf("scanMarkdownFiles() found %d files, want 2", len(files))
	}
	if files[0].RelPath != "README.md" {
		t.Errorf("scanMarkdownFiles()[0] = %q, want README.md", files[0].RelPath)
	}
	if files[1].RelPath != "chapter/README.md" {
		t.Errorf("scanMarkdownFiles()[1] = %q, want chapter/README.md", files[1].RelPath)
	}
}

// TestScanMarkdownFilesSkipsDocFiles verifies that top-level documentation files
// (CHANGELOG.md, CONTRIBUTING.md, LICENSE.md) are excluded from scanning.
func TestScanMarkdownFilesSkipsDocFiles(t *testing.T) {
	tmpDir := t.TempDir()

	os.WriteFile(filepath.Join(tmpDir, "CHANGELOG.md"), []byte("# Changelog"), 0o644)       //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "CONTRIBUTING.md"), []byte("# Contributing"), 0o644) //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "LICENSE.md"), []byte("MIT License"), 0o644)         //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "chapter.md"), []byte("# Chapter"), 0o644)           //nolint:errcheck

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 1 {
		t.Errorf("scanMarkdownFiles() found %d files, want 1", len(files))
	}
	if len(files) > 0 && files[0].RelPath != "chapter.md" {
		t.Errorf("scanMarkdownFiles() = %q, want chapter.md", files[0].RelPath)
	}
}

// TestScanMarkdownFilesSortingByDepth tests that files are sorted by depth first.
func TestScanMarkdownFilesSortingByDepth(t *testing.T) {
	tmpDir := t.TempDir()

	// Create files at different depths (intentionally out of order)
	os.MkdirAll(filepath.Join(tmpDir, "a", "b", "c"), 0o755)                               //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "a", "b", "c", "deep.md"), []byte("# Deep"), 0o644) //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "a", "shallow.md"), []byte("# Shallow"), 0o644)     //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "root.md"), []byte("# Root"), 0o644)                //nolint:errcheck

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 3 {
		t.Errorf("scanMarkdownFiles() found %d files, want 3", len(files))
	}

	expectedOrder := []string{"root.md", "a/shallow.md", "a/b/c/deep.md"}
	for i, expected := range expectedOrder {
		if i < len(files) && files[i].RelPath != expected {
			t.Errorf("files[%d].RelPath = %q, want %q", i, files[i].RelPath, expected)
		}
	}
}

// TestDetectCoverImageBasic tests cover image detection.
func TestDetectCoverImageBasic(t *testing.T) {
	tmpDir := t.TempDir()

	// Test that PNG is found
	os.WriteFile(filepath.Join(tmpDir, "cover.png"), []byte{}, 0o644) //nolint:errcheck

	result := detectCoverImage(tmpDir)
	if result != "cover.png" {
		t.Errorf("detectCoverImage() = %q, want cover.png", result)
	}
}

// TestDetectCoverImageMultipleCandidates tests priority when multiple covers exist.
func TestDetectCoverImageMultipleCandidates(t *testing.T) {
	tmpDir := t.TempDir()

	// Create multiple candidates (function should return first found)
	os.WriteFile(filepath.Join(tmpDir, "cover.png"), []byte{}, 0o644) //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "cover.jpg"), []byte{}, 0o644) //nolint:errcheck
	os.WriteFile(filepath.Join(tmpDir, "Cover.png"), []byte{}, 0o644) //nolint:errcheck

	result := detectCoverImage(tmpDir)
	// Should find one of the candidates
	candidates := map[string]bool{"cover.png": true, "cover.jpg": true, "Cover.png": true}
	if !candidates[result] {
		t.Errorf("detectCoverImage() = %q, want one of cover.png, cover.jpg, Cover.png", result)
	}
}

// TestDetectCoverImageNone tests when no cover exists.
func TestDetectCoverImageNone(t *testing.T) {
	tmpDir := t.TempDir()

	// Don't create any cover files
	result := detectCoverImage(tmpDir)
	if result != "" {
		t.Errorf("detectCoverImage() = %q, want empty string when no cover found", result)
	}
}

// TestDetectCoverImageVariants tests different image formats.
func TestDetectCoverImageVariants(t *testing.T) {
	tests := []string{"cover.png", "cover.jpg", "cover.jpeg", "cover.svg", "Cover.png", "Cover.jpg", "Cover.jpeg"}

	for _, filename := range tests {
		t.Run(filename, func(t *testing.T) {
			tmpDir := t.TempDir()
			os.WriteFile(filepath.Join(tmpDir, filename), []byte{}, 0o644) //nolint:errcheck

			result := detectCoverImage(tmpDir)
			if result != filename {
				t.Errorf("detectCoverImage() = %q, want %q", result, filename)
			}
		})
	}
}

// TestGenerateInteractiveBookYAML tests interactive YAML generation.
func TestGenerateInteractiveBookYAML(t *testing.T) {
	answers := initAnswers{
		Title:    "My Interactive Book",
		Author:   "John Doe",
		Language: "zh-CN",
		Theme:    "elegant",
	}

	yaml := generateInteractiveBookYAML(answers)

	requiredStrings := []string{
		"title: \"My Interactive Book\"",
		"author: \"John Doe\"",
		"language: \"zh-CN\"",
		"theme: \"elegant\"",
		"preface.md",
		"chapter01/README.md",
	}

	for _, req := range requiredStrings {
		if !strings.Contains(yaml, req) {
			t.Errorf("generateInteractiveBookYAML() missing %q", req)
		}
	}
}

// TestGenerateBookYAMLWithMetaCoverDefaults verifies that when no cover image
// is detected, the generated config leaves cover overrides commented out so
// the built-in generated cover is used.
func TestGenerateBookYAMLWithMetaCoverDefaults(t *testing.T) {
	answers := initAnswers{
		Title:    "My Book",
		Author:   "Author",
		Language: "en-US",
		Theme:    "technical",
	}

	files := []discoveredFile{{RelPath: "preface.md", Title: "Preface"}}
	yaml := generateBookYAMLWithMeta(answers, "", files)

	if strings.Contains(yaml, `background: "#1a1a2e"`) {
		t.Error("generated config must not hardcode the old cover background #1a1a2e")
	}
	if !strings.Contains(yaml, "# cover:") {
		t.Error("generated config should keep the cover block as a commented example")
	}
	if !strings.Contains(yaml, "#102a43") {
		t.Error("commented cover example should reference the default navy background #102a43")
	}

	// The commented example must not produce active cover settings.
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "book.yaml")
	if err := os.WriteFile(cfgPath, []byte(yaml), 0o644); err != nil {
		t.Fatalf("failed to write book.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "preface.md"), []byte("# Preface\n"), 0o644); err != nil {
		t.Fatalf("failed to write preface.md: %v", err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("config.Load should succeed: %v", err)
	}
	if cfg.Book.Cover.Background != "" {
		t.Errorf("cover background should be unset, got %q", cfg.Book.Cover.Background)
	}
	if cfg.Book.Cover.Image != "" {
		t.Errorf("cover image should be unset, got %q", cfg.Book.Cover.Image)
	}
}

// TestGenerateBookYAMLWithMetaCoverImage verifies a detected cover image is
// still written as an active setting.
func TestGenerateBookYAMLWithMetaCoverImage(t *testing.T) {
	answers := initAnswers{
		Title:    "My Book",
		Author:   "Author",
		Language: "en-US",
		Theme:    "technical",
	}

	yaml := generateBookYAMLWithMeta(answers, "cover.png", nil)

	if !strings.Contains(yaml, "  cover:\n") {
		t.Error("generated config should contain an active cover block")
	}
	if !strings.Contains(yaml, `image: "cover.png"`) {
		t.Error("generated config should reference the detected cover image")
	}
}

// TestCountChapterDefsSimple tests counting flat chapter definitions.
func TestCountChapterDefsSimple(t *testing.T) {
	chapters := []config.ChapterDef{
		{Title: "Chapter 1", Sections: []config.ChapterDef{}},
		{Title: "Chapter 2", Sections: []config.ChapterDef{}},
	}

	count := countChapterDefs(chapters)
	if count != 2 {
		t.Errorf("countChapterDefs() = %d, want 2", count)
	}
}

// TestCountChapterDefsNested tests counting nested chapter definitions.
func TestCountChapterDefsNested(t *testing.T) {
	chapters := []config.ChapterDef{
		{
			Title: "Chapter 1",
			Sections: []config.ChapterDef{
				{Title: "Section 1.1", Sections: []config.ChapterDef{}},
				{Title: "Section 1.2", Sections: []config.ChapterDef{}},
			},
		},
		{Title: "Chapter 2", Sections: []config.ChapterDef{}},
	}

	count := countChapterDefs(chapters)
	// 2 top-level + 2 sections under chapter 1 = 4
	if count != 4 {
		t.Errorf("countChapterDefs() = %d, want 4", count)
	}
}

// TestCountChapterDefsDeepNesting tests deeply nested chapter definitions.
func TestCountChapterDefsDeepNesting(t *testing.T) {
	chapters := []config.ChapterDef{
		{
			Title: "Part 1",
			Sections: []config.ChapterDef{
				{
					Title: "Chapter 1",
					Sections: []config.ChapterDef{
						{Title: "Section 1.1.1", Sections: []config.ChapterDef{}},
					},
				},
			},
		},
	}

	count := countChapterDefs(chapters)
	// 1 part + 1 chapter + 1 section = 3
	if count != 3 {
		t.Errorf("countChapterDefs() = %d, want 3", count)
	}
}

// TestCountChapterDefsEmpty tests counting empty definitions.
func TestCountChapterDefsEmpty(t *testing.T) {
	chapters := []config.ChapterDef{}

	count := countChapterDefs(chapters)
	if count != 0 {
		t.Errorf("countChapterDefs() = %d, want 0", count)
	}
}

// TestCreateStarterTemplateBasic tests basic template creation.
func TestCreateStarterTemplateBasic(t *testing.T) {
	tmpDir := t.TempDir()

	_, err := createStarterTemplate(tmpDir, "book: {}\n")
	if err != nil {
		t.Fatalf("createStarterTemplate() failed: %v", err)
	}

	// Check that required files were created
	prefacePath := filepath.Join(tmpDir, "preface.md")
	if _, err := os.Stat(prefacePath); errors.Is(err, fs.ErrNotExist) {
		t.Error("createStarterTemplate() did not create preface.md")
	}

	ch01ReadmePath := filepath.Join(tmpDir, "chapter01", "README.md")
	if _, err := os.Stat(ch01ReadmePath); errors.Is(err, fs.ErrNotExist) {
		t.Error("createStarterTemplate() did not create chapter01/README.md")
	}

	gitignorePath := filepath.Join(tmpDir, ".gitignore")
	if _, err := os.Stat(gitignorePath); errors.Is(err, fs.ErrNotExist) {
		t.Error("createStarterTemplate() did not create .gitignore")
	}
}

// TestCreateStarterTemplateGitignoreContent verifies the scaffolded .gitignore
// covers the artifacts default builds drop into the project.
func TestCreateStarterTemplateGitignoreContent(t *testing.T) {
	tmpDir := t.TempDir()

	if _, err := createStarterTemplate(tmpDir, "book: {}\n"); err != nil {
		t.Fatalf("createStarterTemplate() failed: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(tmpDir, ".gitignore"))
	if err != nil {
		t.Fatalf("failed to read .gitignore: %v", err)
	}

	contentStr := string(content)
	for _, pattern := range []string{"_book/", "*_site/", "*.pdf", "*.html", "*.epub"} {
		if !strings.Contains(contentStr, pattern) {
			t.Errorf("expected .gitignore to contain %q, got:\n%s", pattern, contentStr)
		}
	}
}

// TestCreateStarterTemplatePreservesGitignore verifies an existing .gitignore
// is never overwritten.
func TestCreateStarterTemplatePreservesGitignore(t *testing.T) {
	tmpDir := t.TempDir()

	existing := "# my rules\nnode_modules/\n"
	gitignorePath := filepath.Join(tmpDir, ".gitignore")
	if err := os.WriteFile(gitignorePath, []byte(existing), 0o644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	if _, err := createStarterTemplate(tmpDir, "book: {}\n"); err != nil {
		t.Fatalf("createStarterTemplate() failed: %v", err)
	}

	content, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Fatalf("failed to read .gitignore: %v", err)
	}
	if string(content) != existing {
		t.Errorf("existing .gitignore should be preserved, got:\n%s", string(content))
	}
}

// TestCreateStarterTemplateContent tests the content of created files.
func TestCreateStarterTemplateContent(t *testing.T) {
	tmpDir := t.TempDir()

	_, err := createStarterTemplate(tmpDir, "book: {}\n")
	if err != nil {
		t.Fatalf("createStarterTemplate() failed: %v", err)
	}

	prefaceContent, err := os.ReadFile(filepath.Join(tmpDir, "preface.md"))
	if err != nil {
		t.Fatalf("failed to read preface.md: %v", err)
	}

	if !strings.Contains(string(prefaceContent), "# Preface") {
		t.Error("preface.md should contain '# Preface' heading")
	}

	ch01Content, err := os.ReadFile(filepath.Join(tmpDir, "chapter01", "README.md"))
	if err != nil {
		t.Fatalf("failed to read chapter01/README.md: %v", err)
	}

	if !strings.Contains(string(ch01Content), "# Chapter 1") {
		t.Error("chapter01/README.md should contain '# Chapter 1' heading")
	}
	if !strings.Contains(string(ch01Content), "Hello, mdpress!") {
		t.Error("chapter01/README.md should contain example code")
	}
}

// TestCreateStarterTemplateDirectoryExists tests template creation in existing directory.
func TestCreateStarterTemplateDirectoryExists(t *testing.T) {
	tmpDir := t.TempDir()

	// Create directory and add a file to it
	if err := os.WriteFile(filepath.Join(tmpDir, "existing.md"), []byte("existing"), 0o644); err != nil {
		t.Fatalf("failed to create existing file: %v", err)
	}

	_, err := createStarterTemplate(tmpDir, "book: {}\n")
	if err != nil {
		t.Fatalf("createStarterTemplate() failed: %v", err)
	}

	// Original file should still exist
	if _, err := os.Stat(filepath.Join(tmpDir, "existing.md")); errors.Is(err, fs.ErrNotExist) {
		t.Error("existing file was removed")
	}

	// New files should be created
	if _, err := os.Stat(filepath.Join(tmpDir, "preface.md")); errors.Is(err, fs.ErrNotExist) {
		t.Error("preface.md was not created")
	}
}

// TestIsTerminalInteractive tests terminal detection does not panic
// and returns a consistent result across calls.
func TestIsTerminalInteractive(t *testing.T) {
	r1 := isTerminalInteractive()
	r2 := isTerminalInteractive()
	if r1 != r2 {
		t.Errorf("isTerminalInteractive() returned inconsistent results: %v then %v", r1, r2)
	}
}

// TestScanMarkdownFilesEmpty tests scanning empty directory.
func TestScanMarkdownFilesEmpty(t *testing.T) {
	tmpDir := t.TempDir()

	files, err := scanMarkdownFiles(tmpDir)
	if err != nil {
		t.Fatalf("scanMarkdownFiles() failed: %v", err)
	}

	if len(files) != 0 {
		t.Errorf("scanMarkdownFiles() on empty dir = %d files, want 0", len(files))
	}
}

// TestExtractTitleFromFileWithSpaces tests title extraction with special spacing.
func TestExtractTitleFromFileWithSpaces(t *testing.T) {
	tmpDir := t.TempDir()

	content := `#  Title With Multiple  Spaces
More content`

	path := filepath.Join(tmpDir, "spaces.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	result := extractTitleFromFile(path)
	expected := "Title With Multiple  Spaces"
	if result != expected {
		t.Errorf("extractTitleFromFile() = %q, want %q", result, expected)
	}
}

// TestPromptUserBasic tests user prompt with default fallback (captured via buffer).
func TestPromptUserBasic(t *testing.T) {
	input := bytes.NewBufferString("\n")
	reader := bufio.NewReader(input)

	// Capture stdout
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = oldStdout }()

	result := promptUser(reader, "Enter something", "defaultValue")

	w.Close()
	os.Stdout = oldStdout
	_, _ = io.ReadAll(r) // drain pipe

	if result != "defaultValue" {
		t.Errorf("promptUser() with empty input = %q, want %q", result, "defaultValue")
	}
}

// TestPromptChoiceBasic tests choice selection with default (captured via buffer).
func TestPromptChoiceBasic(t *testing.T) {
	input := bytes.NewBufferString("\n")
	reader := bufio.NewReader(input)

	// Capture stdout
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = oldStdout }()

	options := []string{"Option1", "Option2", "Option3"}
	result := promptChoice(reader, "Pick one", options, 1)

	w.Close()
	os.Stdout = oldStdout
	_, _ = io.ReadAll(r) // drain pipe

	if result != "Option2" {
		t.Errorf("promptChoice() with empty input = %q, want Option2", result)
	}
}

// TestSanitizeFilenameBasic tests normal titles.
func TestSanitizeFilenameBasic(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"My Book Title", "My-Book-Title"},
		{"simple", "simple"},
		{"hello world", "hello-world"},
		{"Already_Underscore", "Already_Underscore"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := sanitizeFilename(tt.input)
			if result != tt.expected {
				t.Errorf("sanitizeFilename(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestSanitizeFilenamePathTraversal tests that path traversal is neutralized.
func TestSanitizeFilenamePathTraversal(t *testing.T) {
	// On Windows, backslash is a path separator so filepath.Base("foo\\bar")
	// returns "bar". On Unix, it is not a separator so the backslash is
	// stripped as an unsafe character, yielding "foobar".
	wantBackslash := "foobar"
	if filepath.Separator == '\\' {
		wantBackslash = "bar"
	}
	tests := []struct {
		input    string
		expected string
	}{
		{"../../evil", "evil"},
		{"foo/bar", "bar"},
		{"foo\\bar", wantBackslash},
		{"/absolute/path", "path"},
		{"../../../etc/passwd", "passwd"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := sanitizeFilename(tt.input)
			if result != tt.expected {
				t.Errorf("sanitizeFilename(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestSanitizeFilenameUnsafeChars tests removal of filesystem-unsafe characters.
func TestSanitizeFilenameUnsafeChars(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"file:name", "filename"},
		{"file*name", "filename"},
		{"file?name", "filename"},
		{"file<name>", "filename"},
		{"file|name", "filename"},
		{`file"name`, "filename"},
		{"all:*?\"<>|bad", "allbad"},
		{"null\x00byte", "nullbyte"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := sanitizeFilename(tt.input)
			if result != tt.expected {
				t.Errorf("sanitizeFilename(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestSanitizeFilenameTruncation tests that long titles are truncated to 200 bytes.
func TestSanitizeFilenameTruncation(t *testing.T) {
	// ASCII string longer than 200 bytes
	longASCII := strings.Repeat("a", 250)
	result := sanitizeFilename(longASCII)
	if len(result) > 200 {
		t.Errorf("sanitizeFilename(250 ASCII chars) produced %d bytes, want <= 200", len(result))
	}
	if len(result) != 200 {
		t.Errorf("sanitizeFilename(250 ASCII chars) = %d bytes, want 200", len(result))
	}

	// CJK string: each character is 3 bytes in UTF-8.
	// 70 CJK chars = 210 bytes > 200, so truncation must happen.
	longCJK := strings.Repeat("中", 70)
	result = sanitizeFilename(longCJK)
	if len(result) > 200 {
		t.Errorf("sanitizeFilename(70 CJK chars) produced %d bytes, want <= 200", len(result))
	}
	// Should not split a multi-byte character.
	for i := 0; i < len(result); {
		r, size := []rune(result[i:])[0], len(string([]rune(result[i:])[0]))
		if r == 0xFFFD {
			t.Errorf("sanitizeFilename produced invalid UTF-8 at byte %d", i)
		}
		i += size
	}

	// Short CJK string under 200 bytes should be preserved.
	shortCJK := strings.Repeat("中", 10) // 30 bytes
	result = sanitizeFilename(shortCJK)
	if result != shortCJK {
		t.Errorf("sanitizeFilename(10 CJK chars) = %q, want %q", result, shortCJK)
	}
}

// TestSanitizeFilenameEmptyAndDots tests edge cases that should return empty.
func TestSanitizeFilenameEmptyAndDots(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"", ""},
		{".", ""},
		{"..", ""},
		{"...", ""},
		{"/", ""},
		{"///", ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := sanitizeFilename(tt.input)
			if result != tt.expected {
				t.Errorf("sanitizeFilename(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

// TestSanitizeFilenameInGenerateBookYAML verifies that generateBookYAMLWithMeta
// uses sanitized filenames for output.
func TestSanitizeFilenameInGenerateBookYAML(t *testing.T) {
	tests := []struct {
		title    string
		wantFile string
	}{
		{"My Book", "My-Book.pdf"},
		{"../../evil", "evil.pdf"},
		{"foo/bar", "bar.pdf"},
		{"", "output.pdf"},
		{"...", "output.pdf"},
	}

	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			answers := initAnswers{
				Title:    tt.title,
				Author:   "Test Author",
				Language: "en",
				Theme:    "default",
			}
			yaml := generateBookYAMLWithMeta(answers, "", nil)
			expected := fmt.Sprintf("filename: %q", tt.wantFile)
			if !strings.Contains(yaml, expected) {
				t.Errorf("generateBookYAMLWithMeta() with title %q: output missing %q\nGot:\n%s",
					tt.title, expected, yaml)
			}
		})
	}
}

// A folder without a README used to be labeled English whatever it was written
// in, which put English labels on a Chinese book's cover, contents and search.
func TestInitDetectsLanguageFromChapters(t *testing.T) {
	for text, want := range map[string]string{
		"# 春天的花园\n\n这是一篇中文笔记，记录阳台上的植物。\n":       "zh-CN",
		"# 春の庭\n\nこれは植物についての日記です。\n":            "ja-JP",
		"# Spring\n\nNotes about the garden.\n": "en-US",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "1.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := executeInit(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Book.Language != want {
			t.Errorf("init wrote language %q for %q, want %q", cfg.Book.Language, text, want)
		}
	}
}

func TestInCurrentDir(t *testing.T) {
	dir := t.TempDir()
	if inCurrentDir(dir) {
		t.Error("another folder was taken for the current one")
	}
	t.Chdir(dir)
	if !inCurrentDir(dir) {
		t.Error("the current folder was not recognized")
	}
}

// Where questions cannot be asked, --interactive keeps the detected language.
func TestInteractiveInitWithoutTerminal(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldInput, oldFlag := os.Stdin, initInteractive
	os.Stdin, initInteractive = read, true
	t.Cleanup(func() {
		os.Stdin, initInteractive = oldInput, oldFlag
		_ = read.Close()
		_ = write.Close()
	})
	for text, want := range map[string]string{
		"": "en-US",
		"# 春天的花园\n\n这是一篇中文笔记，记录阳台上的植物。\n": "zh-CN",
	} {
		dir := t.TempDir()
		if text != "" {
			if err := os.WriteFile(filepath.Join(dir, "1.md"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := executeInit(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Book.Language != want {
			t.Errorf("language %q for %q, want %q", cfg.Book.Language, text, want)
		}
	}
}

func TestInitPreservesExcludedDrafts(t *testing.T) {
	const answer = "---\nsource: ai-answer\n---\n# USER ORIGINAL\n"
	for _, tc := range []struct{ name, file, marker string }{
		{"filtered preface", "preface.md", ""},
		{"filtered chapter", "chapter01/README.md", ""},
		{"managed chapter", "chapter01/README.md", "chapter01/.mdpress-reading-notes"},
		{"managed project", "preface.md", ".mdpress-reading-notes"},
		{"managed folder", "elsewhere.md", ".mdpress-organized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			body := answer
			if tc.marker != "" {
				if err := os.WriteFile(filepath.Join(dir, tc.marker), nil, 0o644); err != nil {
					t.Fatal(err)
				}
				body = "# My own writing\n"
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := executeInit(t.Context(), dir); err == nil {
				t.Fatal("expected conflict")
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != body {
				t.Fatalf("draft changed: %q, %v", got, err)
			}
			for _, other := range []string{"book.yaml", ".gitignore", "preface.md", "chapter01/README.md"} {
				if other != tc.file {
					if _, err := os.Lstat(filepath.Join(dir, other)); !os.IsNotExist(err) {
						t.Errorf("unexpected partial scaffold at %s: %v", other, err)
					}
				}
			}
		})
	}
}

func TestInitRefusesIndirectTargets(t *testing.T) {
	for _, name := range []string{"chapter01", "book.yaml", "preface.md"} {
		t.Run(name, func(t *testing.T) {
			dir, external := t.TempDir(), t.TempDir()
			target := external
			if name != "chapter01" {
				target = filepath.Join(external, "missing")
			}
			if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
				t.Skip(err)
			}
			if err := executeInit(t.Context(), dir); err == nil {
				t.Fatal("expected conflict")
			}
			for path, want := range map[string]int{dir: 1, external: 0} {
				if entries, err := os.ReadDir(path); err != nil || len(entries) != want {
					t.Fatalf("unexpected files: %v, %v", entries, err)
				}
			}
		})
	}
}

func TestInitExcludesNotesWithReservedNames(t *testing.T) {
	dir := t.TempDir()
	answer := "---\ngenerated_by: mdpress-assistant\n---\n# Hidden question\n\nAuthor: Hidden Person\n\n{% hint style=\"info\" %}\nsecret\n{% endhint %}\n"
	for _, name := range []string{"README.md", "SUMMARY.md", "GLOSSARY.md", "LANGS.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(answer), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "main.md"), []byte("# My chapter\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := executeMigrate(dir, false, false); err == nil {
		t.Fatal("unexpected migration using a working note as SUMMARY.md")
	}
	if err := executeInit(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "book.yaml"))
	if err != nil || bytes.Contains(b, []byte("Hidden")) || !bytes.Contains(b, []byte("main.md")) {
		t.Fatalf("wrong chapter list or metadata: %s %v", b, err)
	}
	if err := migrateMarkdownFiles(dir, false, &migrateReport{}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "README.md")); err != nil || string(got) != answer {
		t.Fatalf("note changed: %q %v", got, err)
	}
}
