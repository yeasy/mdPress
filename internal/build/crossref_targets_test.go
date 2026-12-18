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

// The figure and table syntax the example book documents numbers its targets
// and resolves {{ref:...}} to them, across chapters.
func TestPipelineResolvesFigureAndTableReferences(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"one.md": "# One\n\n![Architecture](arch.png){#fig-arch}\n\nSee {{ref:tab-cmp}}.\n",
		"two.md": "# Two\n\n| A | B |\n|---|---|\n| 1 | 2 |\n{#tab-cmp}\n\nAs {{ref:fig-arch}} shows.\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.BookConfig{
		Book:     config.BookMeta{Title: "Refs"},
		Chapters: []config.ChapterDef{{Title: "One", File: "one.md"}, {Title: "Two", File: "two.md"}},
	}
	cfg.SetBaseDir(dir)
	result, err := newChapterPipeline(cfg, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), nil).Process(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range result.Issues {
		if issue.Rule == "unresolved-cross-reference" {
			t.Errorf("unexpected issue: %+v", issue)
		}
	}
	one, two := result.Chapters[0].Content, result.Chapters[1].Content
	for _, want := range []string{`<figure id="fig-arch">`, `<figcaption>Figure 1: Architecture</figcaption>`, `<a href="#tab-cmp" class="ref-table">Table 1</a>`} {
		if !strings.Contains(one, want) {
			t.Errorf("chapter one lacks %s:\n%s", want, one)
		}
	}
	for _, want := range []string{`<table id="tab-cmp"><caption>Table 1</caption>`, `<a href="#fig-arch" class="ref-figure">Figure 1</a>`} {
		if !strings.Contains(two, want) {
			t.Errorf("chapter two lacks %s:\n%s", want, two)
		}
	}
	if strings.Contains(one+two, "{#") {
		t.Error("an attribute was printed as text")
	}
}
