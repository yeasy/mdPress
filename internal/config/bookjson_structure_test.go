package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDiscoverHonorsStructureSummary pins that book.json's structure.summary
// names the table of contents file; it was decoded and then ignored, with
// SUMMARY.md hard-coded.
func TestDiscoverHonorsStructureSummary(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"book.json":   `{"title": "T", "structure": {"summary": "CONTENTS.md"}}`,
		"CONTENTS.md": "# Summary\n\n* [Intro](intro.md)\n* [Next](next.md)\n",
		"SUMMARY.md":  "# Summary\n\n* [Wrong](wrong.md)\n",
		"intro.md":    "# Intro\n",
		"next.md":     "# Next\n",
		"wrong.md":    "# Wrong\n",
	})
	cfg, err := Discover(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Chapters) != 2 || cfg.Chapters[0].File != "intro.md" || cfg.Chapters[1].File != "next.md" {
		t.Errorf("chapters = %+v, want intro.md, next.md from CONTENTS.md", cfg.Chapters)
	}
}

// TestDiscoverMissingStructureSummary pins that a structure.summary naming a
// file that does not exist is reported as such.
func TestDiscoverMissingStructureSummary(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"book.json": `{"title": "T", "structure": {"summary": "TOC.md"}}`,
		"intro.md":  "# Intro\n",
	})
	_, err := Discover(context.Background(), dir)
	if err == nil || !strings.Contains(err.Error(), "TOC.md") {
		t.Errorf("err = %v, want one naming TOC.md", err)
	}
}

// TestDiscoverHonorsBookJSONRoot pins GitBook's "root": the book's content —
// SUMMARY.md, README.md, GLOSSARY.md and the chapters — lives in that
// directory, not next to book.json.
func TestDiscoverHonorsBookJSONRoot(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"book.json":        `{"title": "T", "root": "./docs"}`,
		"docs/SUMMARY.md":  "# Summary\n\n* [Intro](README.md)\n* [One](one.md)\n",
		"docs/README.md":   "# Intro\n",
		"docs/one.md":      "# One\n",
		"docs/GLOSSARY.md": "## API\nx\n",
	})
	cfg, err := Discover(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Chapters) != 2 {
		t.Fatalf("chapters = %+v", cfg.Chapters)
	}
	wantDir, _ := filepath.EvalSymlinks(filepath.Join(dir, "docs"))
	gotDir, _ := filepath.EvalSymlinks(cfg.BaseDir())
	if gotDir != wantDir {
		t.Errorf("BaseDir = %s, want %s", cfg.BaseDir(), wantDir)
	}
	if got, _ := filepath.EvalSymlinks(cfg.GlossaryFile); got != filepath.Join(wantDir, "GLOSSARY.md") {
		t.Errorf("GlossaryFile = %s", cfg.GlossaryFile)
	}
}

// TestBookJSONRootMustStayInside pins that root cannot point outside the
// project.
func TestBookJSONRootMustStayInside(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"book.json": `{"title": "T", "root": "../elsewhere"}`})
	if _, err := LoadBookJSON(context.Background(), filepath.Join(dir, "book.json")); err == nil {
		t.Error("expected an error for a root outside the project")
	}
}

// TestCustomGlossaryNotOverridden pins that structure.glossary wins over a
// GLOSSARY.md that also exists; detectAuxFiles used to overwrite it.
func TestCustomGlossaryNotOverridden(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"book.json":   `{"title": "T", "structure": {"glossary": "TERMS.md", "languages": "LANGUAGES.md"}}`,
		"SUMMARY.md":  "# Summary\n\n* [Intro](intro.md)\n",
		"intro.md":    "# Intro\n",
		"TERMS.md":    "## API\nx\n",
		"GLOSSARY.md": "## Other\ny\n",
	})
	cfg, err := Discover(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(cfg.GlossaryFile) != "TERMS.md" {
		t.Errorf("GlossaryFile = %s, want TERMS.md", cfg.GlossaryFile)
	}
}
