package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverMkDocsKeepsNavigationAndContentRoot(t *testing.T) {
	for _, custom := range []bool{false, true} {
		dir := t.TempDir()
		root, docsDir := "docs", ""
		if custom {
			root, docsDir = "manual", "docs_dir: manual\n"
		}
		writeFiles(t, dir, map[string]string{
			"mkdocs.yml":       "site_name: Demo\n" + docsDir + "nav:\n  - Home: index.md\n  - Guide:\n    - Start: z-start.md\n    - Topics:\n      - api.md\n",
			root + "/index.md": "# Project\n", root + "/z-start.md": "# Start\n", root + "/api.md": "# API reference\n",
			"unrelated.md": "# Unrelated\n",
		})
		cfg, err := Discover(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		resolvedDir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.BaseDir() != filepath.Join(resolvedDir, root) || cfg.Book.Title != "Demo" || len(cfg.Chapters) != 3 {
			t.Fatalf("wrong MkDocs project: root=%s title=%s pages=%+v", cfg.BaseDir(), cfg.Book.Title, cfg.Chapters)
		}
		for i, want := range []ChapterDef{{Title: "Home", File: "index.md"}, {Title: "Start", File: "z-start.md", Section: "Guide"}, {Title: "API reference", File: "api.md", Section: "Guide / Topics"}} {
			if got := cfg.Chapters[i]; got.Title != want.Title || got.File != want.File || got.Section != want.Section {
				t.Errorf("chapter %d = %+v, want %+v", i, got, want)
			}
		}
	}
}

func TestDiscoverUnsupportedMkDocsNavExplainsOutline(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"mkdocs.yml": "nav: [https://example.org/help]\n", "docs/index.md": "# Home\n"})
	if _, err := Discover(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "SUMMARY.md") {
		t.Fatalf("missing migration guidance: %v", err)
	}
	writeFiles(t, dir, map[string]string{"SUMMARY.md": "* [Home](docs/index.md)\n"})
	cfg, err := Discover(t.Context(), dir)
	if err != nil || len(cfg.Chapters) != 1 || cfg.Chapters[0].Title != "Home" {
		t.Fatalf("suggested workaround failed: %+v, %v", cfg, err)
	}
}
