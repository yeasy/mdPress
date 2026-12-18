package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
)

// TestValidateAnchorsMatchTheBuild pins validate to the chapter preprocessing
// the build does. validate used to parse the raw file with a default parser,
// so a chapter saved with classic-Mac CR line endings came out as one giant
// heading and a heading containing {{ book.version }} slugged to the variable
// name — and every link to either was reported as a dead anchor although the
// published page carried it.
func TestValidateAnchorsMatchTheBuild(t *testing.T) {
	dir := t.TempDir()
	// The id the build publishes for the expanded heading.
	_, headings, err := markdown.NewParser().Parse([]byte("## Release 1.2.0\n"))
	if err != nil || len(headings) != 1 {
		t.Fatalf("parse reference heading: %v %v", headings, err)
	}
	releaseID := headings[0].ID

	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// CR-only line endings: the same-page #setup link must find its heading.
	write("one.md", "# One\r\rSee [setup](#setup) and [notes](two.md#"+releaseID+").\r\r## Setup\r\rBody.\r")
	write("two.md", "# Two\n\n## Release {{ book.version }}\n\nNotes.\n")

	cfg := &config.BookConfig{}
	cfg.SetBaseDir(dir)
	cfg.Book.Title = "Test"
	cfg.Book.Version = "1.2.0"
	cfg.Chapters = []config.ChapterDef{
		{Title: "One", File: "one.md"},
		{Title: "Two", File: "two.md"},
	}

	_, _, anchors, err := validateChapterContentAndSequence(cfg)
	if err != nil {
		t.Fatalf("validateChapterContentAndSequence: %v", err)
	}
	unresolved, dead, err := build.FindMarkdownLinkIssues(cfg, anchors)
	if err != nil {
		t.Fatalf("findMarkdownLinkIssues: %v", err)
	}
	if len(unresolved) != 0 {
		t.Errorf("unexpected unresolved links: %+v", unresolved)
	}
	if len(dead) != 0 {
		t.Errorf("validate reported anchors the build publishes as dead: %+v", dead)
	}
}
