package build

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// TestDuplicateChapterTitlesKeepTheirOwnNavigation pins the in-page
// navigation of a chapter whose title repeats an earlier chapter's. Its
// chapter id is de-duplicated to "overview-2" while its heading id stays
// "overview", and the root heading used to be matched against the former: the
// second chapter's sidebar then listed an extra "Overview" that linked to the
// first chapter.
func TestDuplicateChapterTitlesKeepTheirOwnNavigation(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"a.md": "# Overview\n\n## Alpha details\n",
		"b.md": "# Overview\n\n## Beta details\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.BookConfig{}
	cfg.SetBaseDir(dir)
	cfg.Chapters = []config.ChapterDef{
		{Title: "Overview", File: "a.md"},
		{Title: "Overview", File: "b.md"},
	}

	orchestrator, err := newBuildOrchestrator(cfg, LocalTrust(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	result, err := orchestrator.ProcessChapters(context.Background())
	if err != nil {
		t.Fatalf("process chapters: %v", err)
	}
	if len(result.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2", len(result.Chapters))
	}
	second := result.Chapters[1]
	if second.ID != "overview-2" {
		t.Fatalf("second chapter id = %q, want overview-2", second.ID)
	}
	if len(second.Headings) != 1 || second.Headings[0].Title != "Beta details" {
		t.Errorf("second chapter navigation = %+v, want only its own \"Beta details\" section", second.Headings)
	}
}
