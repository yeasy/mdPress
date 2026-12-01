package config

import (
	"errors"
	"os"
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

func TestMkDocsPublicationMetadata(t *testing.T) {
	for _, nav := range []string{"", "nav: [index.md]\n"} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			"mkdocs.yml":    "site_name: Handbook\nsite_author: R&D Team\nsite_description: Field guide\ncopyright: © Field Lab\n" + nav,
			"docs/index.md": "# Start\n",
		})
		cfg, err := Discover(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Book.Author != "R&D Team" || cfg.Book.Description != "Field guide" || cfg.Book.Copyright != "© Field Lab" {
			t.Errorf("nav %q lost publication metadata: %+v", nav, cfg.Book)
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

func TestEditMkDocsNavigationPositions(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		end                 bool
		order               []string
		inGroup             bool
	}{
		{"before grouped page", "middle.md", "", false, []string{"home.md", "draft.markdown", "middle.md"}, true},
		{"after grouped page", "", "middle.md", false, []string{"home.md", "middle.md", "draft.markdown"}, true},
		{"end at root", "", "", true, []string{"home.md", "middle.md", "draft.markdown"}, false},
		{"start at root", "", "", false, []string{"draft.markdown", "home.md", "middle.md"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{
				"mkdocs.yml":         "site_name: Example\ndocs_dir: manuscript\nnav:\n  - 'home.md'  # home\n  - Part One:\n      - 'Overview' :  \"middle.md\" # page\n# Theme settings\ntheme: readthedocs\n",
				"manuscript/home.md": "# Home\n", "manuscript/middle.md": "# Overview\n", "manuscript/draft.markdown": "# Field notes\n",
			})
			cfg, err := Discover(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			outline, err := ReadEditableOutline(cfg, cfg.OutlineFile)
			if err != nil {
				t.Fatal(err)
			}
			if !outline.FlatPagesOnly || outline.Source != "mkdocs.yml" || outline.Chapters[1].Group != "Part One" {
				t.Fatalf("wrong choices: %+v", outline)
			}
			err = AddOutlineChapter(cfg, cfg.OutlineFile, AddOutlineChapterRequest{Revision: outline.Revision, File: "draft.markdown", Before: tc.before, After: tc.after, AtEnd: tc.end})
			if err != nil {
				t.Fatal(err)
			}
			next, err := Discover(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			saved, err := ReadEditableOutline(next, next.OutlineFile)
			if err != nil {
				t.Fatal(err)
			}
			if len(saved.Chapters) != 3 || len(saved.Unlisted) != 0 {
				t.Fatalf("incorrect saved outline: %+v", saved)
			}
			for i, want := range tc.order {
				ch := saved.Chapters[i]
				if ch.File != want || ch.File == "draft.markdown" && (ch.Group == "Part One") != tc.inGroup {
					t.Fatalf("wrong position: %+v", saved.Chapters)
				}
			}
			raw, err := os.ReadFile(next.OutlineFile)
			if err != nil || !strings.HasSuffix(string(raw), "# Theme settings\ntheme: readthedocs\n") || !strings.Contains(string(raw), "  - 'home.md'  # home\n") || !strings.Contains(string(raw), "      - 'Overview' :  \"middle.md\" # page\n") {
				t.Fatalf("surrounding source changed: %s, %v", raw, err)
			}
		})
	}
}

func TestMkDocsNavReferencedByAnotherSettingIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	const source = "site_name: Demo\nnav: &published\n  - index.md\nextra:\n  sample: *published\n"
	writeFiles(t, dir, map[string]string{"mkdocs.yml": source, "docs/index.md": "# Home", "docs/new.md": "# Extra"})
	cfg, err := Discover(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadEditableOutline(cfg, cfg.OutlineFile); !errors.Is(err, ErrOutlineUnsupported) {
		t.Fatalf("shared nav is writable: %v", err)
	}
}
