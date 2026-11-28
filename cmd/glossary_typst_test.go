package cmd

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// writeGlossaryBook writes a one-chapter book with a GLOSSARY.md.
func writeGlossaryBook(t *testing.T) *config.BookConfig {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"intro.md":    "# Intro\n\nAn API is used here.\n",
		"GLOSSARY.md": "# Glossary\n\n## API\n\nApplication programming interface.\n\n## Cache\n\nA store of reusable results.\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.BookConfig{}
	cfg.SetBaseDir(dir)
	cfg.Book.Title = "Glossary Book"
	cfg.Chapters = []config.ChapterDef{{Title: "Intro", File: "intro.md"}}
	cfg.GlossaryFile = filepath.Join(dir, "GLOSSARY.md")
	return cfg
}

// TestGlossaryAppendixHasMarkdownForTypst pins the glossary appendix's
// Markdown. The Typst backend builds its document from ChapterMarkdown, and
// the appendix used to get a ChapterFiles entry but no Markdown, so the Typst
// PDF ended with an empty "Glossary" heading.
func TestGlossaryAppendixHasMarkdownForTypst(t *testing.T) {
	cfg := writeGlossaryBook(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	orchestrator, err := newBuildOrchestrator(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	book, err := assembleBook(context.Background(), orchestrator, []string{"typst"})
	if err != nil {
		t.Fatalf("assemble book: %v", err)
	}

	if len(book.ChapterMarkdown) != len(book.Chapters) || len(book.ChapterFiles) != len(book.Chapters) {
		t.Fatalf("chapter slices are misaligned: %d chapters, %d files, %d markdown",
			len(book.Chapters), len(book.ChapterFiles), len(book.ChapterMarkdown))
	}
	last := len(book.Chapters) - 1
	if book.Chapters[last].ID != glossaryChapterID {
		t.Fatalf("last chapter = %q, want the glossary appendix", book.Chapters[last].ID)
	}
	md := book.ChapterMarkdown[last]
	for _, want := range []string{"**API**: Application programming interface.", "**Cache**: A store of reusable results."} {
		if !strings.Contains(md, want) {
			t.Errorf("glossary Markdown %q is missing %q", md, want)
		}
	}
	if strings.Index(md, "API") > strings.Index(md, "Cache") {
		t.Errorf("glossary Markdown is not alphabetical: %q", md)
	}
}
