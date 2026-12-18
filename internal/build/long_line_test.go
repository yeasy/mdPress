package build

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

// writeLongLineBook writes a two-chapter book whose first chapter carries a
// single 70 KB line (a minified HTML block, a long table row) ahead of an
// image and a link to a chapter that is not in the book.
func writeLongLineBook(t *testing.T) *config.BookConfig {
	t.Helper()
	dir := t.TempDir()
	longLine := "<div>" + strings.Repeat("x", 70*1024) + "</div>"
	one := "# One\n\n" + longLine + "\n\n![pic](missing.png)\n\nSee [ghost](ghost.md).\n"
	if err := os.WriteFile(filepath.Join(dir, "one.md"), []byte(one), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "two.md"), []byte("# Two\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.BookConfig{}
	cfg.SetBaseDir(dir)
	cfg.Book.Title = "Long Lines"
	cfg.Chapters = []config.ChapterDef{
		{Title: "One", File: "one.md"},
		{Title: "Two", File: "two.md"},
	}
	return cfg
}

// TestBuildReportsUnresolvedLinksAfterLongLines checks the build side of the
// same bug: the pipeline dropped the scan error, so one long line silently
// switched off the unresolved-link warning for the whole book.
func TestBuildReportsUnresolvedLinksAfterLongLines(t *testing.T) {
	cfg := writeLongLineBook(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	orchestrator, err := newBuildOrchestrator(cfg, LocalTrust(), logger)
	if err != nil {
		t.Fatal(err)
	}
	opts := fileRefChapterImageOptions()
	result, err := orchestrator.ProcessChaptersWithOptions(context.Background(), chapterPipelineOptions{ImageOptions: &opts})
	if err != nil {
		t.Fatalf("process chapters: %v", err)
	}
	for _, issue := range result.Issues {
		if issue.Rule == "unresolved-markdown-link" && strings.Contains(issue.Message, "ghost.md") {
			return
		}
	}
	t.Errorf("no unresolved-markdown-link issue for ghost.md; issues: %+v", result.Issues)
}
