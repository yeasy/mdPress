package config

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDiscoverGitBookDirectory(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".gitbook.yaml":            "root: ./docs/\nstructure:\n  readme: product/Overview.md\n  summary: product/NAV.md\nredirects:\n  old: product/last.md\n",
		"SUMMARY.md":               "# Summary\n* [Wrong](wrong.md)\n",
		"wrong.md":                 "# Wrong\n",
		"docs/product/NAV.md":      "# Summary\n## Guide\n* [Last](last.md)\n  * [Nested](../details.md)\n* [First](product/first.md)\n",
		"docs/product/SUMMARY.md":  "# Stale title\n",
		"docs/product/Overview.md": "# Project manual\n",
		"docs/product/last.md":     "# Last\n",
		"docs/details.md":          "# Details\n",
		"docs/product/first.md":    "# First\n",
	})

	cfg, err := Discover(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	absDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseDir() != filepath.Join(absDir, "docs") ||
		cfg.SummaryFile != filepath.Join(absDir, "docs", "product", "NAV.md") ||
		cfg.ReadmeFile != filepath.Join(absDir, "docs", "product", "Overview.md") {
		t.Fatalf("unexpected GitBook paths: base = %q, summary = %q, readme = %q", cfg.BaseDir(), cfg.SummaryFile, cfg.ReadmeFile)
	}
	var paths []string
	for _, chapter := range FlattenChapters(cfg.Chapters) {
		paths = append(paths, chapter.File)
	}
	if want := []string{"product/Overview.md", "product/last.md", "details.md", "product/first.md"}; !slices.Equal(paths, want) {
		t.Fatalf("chapter order = %v, want %v", paths, want)
	}
	if cfg.Book.Title != "Project manual" || cfg.Chapters[1].Section != "Guide" || len(cfg.Chapters[1].Sections) != 1 {
		t.Fatalf("book title = %q, chapters = %+v", cfg.Book.Title, cfg.Chapters)
	}
}

func TestDiscoverGitBookPreservesListedReadmeAndExistingConfig(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".gitbook.yml":    "root: ./docs\n",
		"docs/SUMMARY.md": "# Summary\n* [First](first.md)\n* [Start](README.md)\n",
		"docs/first.md":   "# First\n",
		"docs/README.md":  "# Start\n",
	})
	cfg, err := Discover(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Chapters) != 2 || cfg.Chapters[0].File != "first.md" || cfg.Chapters[1].File != "README.md" {
		t.Fatalf("explicit outline was changed: %+v", cfg.Chapters)
	}

	writeFiles(t, dir, map[string]string{
		"book.yaml": "book:\n  title: Local config\nchapters:\n  - file: local.md\n    title: Local chapter\n",
		"local.md":  "# Local chapter\n",
	})
	cfg, err = Discover(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Chapters) != 1 || cfg.Chapters[0].File != "local.md" {
		t.Fatalf("book.yaml should have priority over GitBook configuration: %+v", cfg.Chapters)
	}
}

func TestDiscoverRejectsMalformedGitBookDirectory(t *testing.T) {
	for _, tc := range []struct {
		name     string
		manifest string
		summary  string
		want     string
	}{
		{"malformed YAML", "root: [\n", "", "failed to parse .gitbook.yaml"},
		{"missing root", "root: other/\n", "", "not a directory"},
		{"outside root", "root: ../\n", "", "invalid root"},
		{"outside summary", "root: docs\nstructure: {summary: ../NAV.md}\n", "", "invalid structure.summary"},
		{"outside README", "root: docs\nstructure: {readme: ../README.md}\n", "* [Page](page.md)\n", "invalid structure.readme"},
		{"missing navigation", "root: docs\nstructure: {summary: NAV.md}\n", "", "NAV.md"},
		{"invalid navigation", "root: docs\n", "Not a table of contents\n", "no chapter definitions"},
		{"outside chapter", "root: docs\n", "* [Page](../private.md)\n", "outside the content root"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{
				".gitbook.yaml": tc.manifest,
				"docs/page.md":  "# Page\n",
				"private.md":    "# Not part of the space\n",
			}
			if tc.summary != "" {
				files["docs/SUMMARY.md"] = tc.summary
			}
			writeFiles(t, dir, files)
			if _, err := Discover(context.Background(), dir); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("discover error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestGitBookChapterSymlinkCannotEscapeContentRoot(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".gitbook.yaml":   "root: docs\n",
		"docs/SUMMARY.md": "* [Private](page.md)\n",
		"private.md":      "# Not part of the space\n",
	})
	if err := os.Symlink(filepath.Join(dir, "private.md"), filepath.Join(dir, "docs", "page.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := Discover(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "escapes base directory") {
		t.Fatalf("discover error = %v, want chapter path error", err)
	}
}
