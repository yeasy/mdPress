package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/server"
)

func loadFixProject(t *testing.T, dir string) (*config.BookConfig, string) {
	t.Helper()
	configPath := filepath.Join(dir, "book.yaml")
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, configPath
}

func fixesByKind(t *testing.T, cfg *config.BookConfig, configPath string) map[string][]server.PublishFix {
	t.Helper()
	issues, err := collectPublishIssues(context.Background(), cfg, configPath)
	if err != nil {
		t.Fatal(err)
	}
	fixes := map[string][]server.PublishFix{}
	for _, issue := range issues {
		fixes[issue.Kind] = append(fixes[issue.Kind], issue.Fixes...)
	}
	return fixes
}

func TestPublishFixesProposeAndApply(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"book.yaml": "book:\r\n  title: Fixes\r\nstyle:\r\n  them: minimal\r\nchapters:\r\n  - {title: Intro, file: intro.md}\r\n  - {title: Guide, file: docs/guide.md}\r\n",
		// The alt text repeats the image path; only the destination changes.
		"intro.md":         "# Intro\n\n![img/foo.png](img/foo.png \"Foo\")\n\nSee [the guide](docs/guid.md) and [install](docs/guide.md#instll).\n",
		"docs/guide.md":    "# Guide\n\n## Install\n",
		"assets/foo.png":   "png",
		"_book/foo.png":    "built copy",
		"_book/index.html": "",
	})
	cfg, configPath := loadFixProject(t, dir)
	fixes := fixesByKind(t, cfg, configPath)

	want := map[string]server.PublishFix{
		"missing-image":      {File: "intro.md", Line: 3, From: "img/foo.png", To: "assets/foo.png"},
		"link-target":        {File: "intro.md", Line: 5, From: "docs/guid.md", To: "docs/guide.md"},
		"link-anchor":        {File: "intro.md", Line: 5, From: "docs/guide.md#instll", To: "docs/guide.md#install"},
		"unknown-config-key": {File: "book.yaml", Line: 4, From: "them", To: "theme"},
		"missing-author":     {File: "book.yaml", Input: "author"},
	}
	for kind, expected := range want {
		got := fixes[kind]
		if len(got) != 1 {
			t.Fatalf("%s: fixes = %+v, want one", kind, got)
		}
		fix := got[0]
		if fix.ID == "" {
			t.Fatalf("%s: fix has no id", kind)
		}
		fix.ID = ""
		if fix != expected {
			t.Fatalf("%s: fix = %+v, want %+v", kind, fix, expected)
		}
	}

	ctx := context.Background()
	for _, kind := range []string{"missing-image", "link-target", "link-anchor", "unknown-config-key"} {
		cfg, configPath = loadFixProject(t, dir)
		fix := fixesByKind(t, cfg, configPath)[kind][0]
		if err := applyPublishFix(ctx, cfg, configPath, fix.ID, ""); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	cfg, configPath = loadFixProject(t, dir)
	author := fixesByKind(t, cfg, configPath)["missing-author"][0]
	if err := applyPublishFix(ctx, cfg, configPath, author.ID, "  "); !errors.Is(err, server.ErrPublishFixValue) {
		t.Fatalf("blank author: err = %v", err)
	}
	if err := applyPublishFix(ctx, cfg, configPath, author.ID, "Ada: #1"); err != nil {
		t.Fatal(err)
	}

	intro, _ := os.ReadFile(filepath.Join(dir, "intro.md"))
	if want := "![img/foo.png](assets/foo.png \"Foo\")\n\nSee [the guide](docs/guide.md) and [install](docs/guide.md#install).\n"; !strings.HasSuffix(string(intro), want) {
		t.Fatalf("intro.md = %q", intro)
	}
	book, _ := os.ReadFile(filepath.Join(dir, "book.yaml"))
	if want := "book:\r\n  author: 'Ada: #1'\r\n  title: Fixes\r\nstyle:\r\n  theme: minimal\r\n"; !strings.HasPrefix(string(book), want) {
		t.Fatalf("book.yaml = %q", book)
	}
	cfg, configPath = loadFixProject(t, dir)
	if cfg.Book.Author != "Ada: #1" || cfg.Style.Theme != "minimal" {
		t.Fatalf("config after fixes: author %q, theme %q", cfg.Book.Author, cfg.Style.Theme)
	}
	if issues, _ := collectPublishIssues(ctx, cfg, configPath); len(issues) != 0 {
		t.Fatalf("issues after fixes: %+v", issues)
	}
}

func TestPublishFixRefusesStaleAndUnsafeEdits(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		// The misspelled key's value is not a theme, so naming it correctly
		// would stop the book from loading.
		"book.yaml": "book:\n  title: Fixes\n  author: A\nstyle:\n  them: no-such-theme\nchapters:\n  - {title: Intro, file: intro.md}\n  - {title: One, file: a/one.md}\n  - {title: Two, file: b/one.md}\n",
		// Two references on one line, and a link whose name matches two chapters.
		"intro.md":    "# Intro\n\n![x](pic.png) ![y](pic.png)\n\n[one](one.md) [anchor](#nowhere-near)\n",
		"a/one.md":    "# One\n",
		"b/one.md":    "# One again\n",
		"pic/pic.png": "",
	})
	cfg, configPath := loadFixProject(t, dir)
	fixes := fixesByKind(t, cfg, configPath)
	if got := fixes["unknown-config-key"]; len(got) != 0 {
		t.Fatalf("rename to an invalid theme offered: %+v", got)
	}
	if got := fixes["missing-image"]; len(got) != 0 {
		t.Fatalf("ambiguous line offered a fix: %+v", got)
	}
	if got := fixes["link-anchor"]; len(got) != 0 {
		t.Fatalf("distant anchor offered a fix: %+v", got)
	}
	choices := fixes["link-target"]
	if len(choices) != 2 || choices[0].To != "a/one.md" || choices[1].To != "b/one.md" {
		t.Fatalf("link-target choices = %+v, want both chapters", choices)
	}

	// A fix planned before the file changed no longer applies.
	if err := os.WriteFile(filepath.Join(dir, "intro.md"), []byte("# Intro\n\n[one](one.md) edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := applyPublishFix(context.Background(), cfg, configPath, choices[0].ID, ""); !errors.Is(err, server.ErrPublishFixStale) {
		t.Fatalf("stale fix: err = %v", err)
	}
	if err := applyPublishFix(context.Background(), cfg, configPath, "unknown", ""); !errors.Is(err, server.ErrPublishFixStale) {
		t.Fatalf("unknown fix: err = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 5 {
		t.Fatalf("project files after checks: %v", entries)
	}
}

func TestInsertBookAuthorNeedsABlockBookSection(t *testing.T) {
	for _, source := range []string{
		"book: {title: T}\n",
		"title: T\n",
		"book:\n  title: T\n  author: B\n",
	} {
		if _, err := insertBookAuthor([]byte(source), "A"); err == nil {
			t.Fatalf("insertBookAuthor(%q) succeeded", source)
		}
	}
	got, err := insertBookAuthor([]byte("# Book\nbook:\n    title: T # name\n"), "A")
	if err != nil || string(got) != "# Book\nbook:\n    author: A\n    title: T # name\n" {
		t.Fatalf("insertBookAuthor = %q, %v", got, err)
	}
	if _, err := insertBookAuthor([]byte("book:\n  title: T\n"), "A\nB"); !errors.Is(err, server.ErrPublishFixValue) {
		t.Fatalf("multi-line author: err = %v", err)
	}
}
