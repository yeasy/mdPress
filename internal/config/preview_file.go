package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
)

// IsChapterMarkdown reports whether a source can be opened as a Markdown chapter.
func IsChapterMarkdown(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".markdown"
}

// PreviewFile builds a read-only configuration for a single Markdown file.
// Paths stay relative to the original folder so nested notes can use their
// authored image and attachment references without moving any files.
func PreviewFile(dir, relativeFile string) (*BookConfig, error) {
	file := filepath.FromSlash(relativeFile)
	if !IsChapterMarkdown(file) {
		return nil, fmt.Errorf("expected a Markdown file: %q", relativeFile)
	}
	if !filepath.IsLocal(file) {
		return nil, fmt.Errorf("expected a file inside the project: %q", relativeFile)
	}
	selected, err := utils.SafeJoin(dir, file)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(selected)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular Markdown file: %q", relativeFile)
	}

	cfg := DefaultConfig()
	cfg.filePreview = true
	cfg.SetBaseDir(dir)
	cfg.Book.Title = TitleFromDirName(dir)
	cfg.Chapters = []ChapterDef{{Title: utils.ExtractTitleFromFile(selected), File: filepath.ToSlash(filepath.Clean(file))}}
	if cfg.Chapters[0].Title == "" {
		cfg.Chapters[0].Title = fileNameToTitle(file)
	}
	source, err := os.OpenInRoot(dir, filepath.Clean(file))
	if err != nil {
		return nil, err
	}
	defer source.Close() //nolint:errcheck
	sample, err := io.ReadAll(io.LimitReader(source, languageSampleBytes))
	if err != nil {
		return nil, err
	}
	cfg.Book.Language = DetectContentLanguage(string(sample))
	cfg.Output.Formats = []string{"site"}
	cfg.Output.Cover = false
	cfg.Output.TOCChapterNumbers = false
	return cfg, nil
}

// IsFilePreview reports whether the current configuration was created to read
// a single Markdown file in the desktop folder browser.
func (c *BookConfig) IsFilePreview() bool { return c.filePreview }

// ExportFile builds only the selected manuscript and its referenced assets.
// Publishing uses normal links and page templates rather than native reader controls.
func ExportFile(dir, relativeFile string) (*BookConfig, error) {
	cfg, err := PreviewFile(dir, relativeFile)
	if err != nil {
		return nil, err
	}
	cfg.filePreview = false
	cfg.singleFileExport = true
	cfg.Book.Title = cfg.Chapters[0].Title
	cfg.Output.TOC = false
	cfg.Output.Formats = []string{"pdf"}
	return cfg, nil
}

// IsSingleFileExport limits publishing to the explicitly selected manuscript and its assets.
func (c *BookConfig) IsSingleFileExport() bool { return c.singleFileExport }

// IsPartialEdition limits assets to those the author selected. A non-nil
// empty exclusion list means every chapter was explicitly selected.
func (c *BookConfig) IsPartialEdition() bool {
	return c.IsSingleFileExport() || c.ExcludedChapters != nil
}
