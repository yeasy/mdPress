package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeOverlay(t *testing.T, body string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "hosting.yaml")
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestOverlayWinsOverTheBook(t *testing.T) {
	overlay, err := LoadOverlay(writeOverlay(t, `
output:
  site_url: https://example.com/books/court/
  sidebar_html: '<a href="/books/">Books</a>'
languages:
  en/:
    book:
      title: Court
  fr:
    output:
      site_url: https://fr.example.com/
`))
	if err != nil {
		t.Fatal(err)
	}
	load := func(dir string) *BookConfig {
		cfg := DefaultConfig()
		cfg.Book.Title = "Own title"
		cfg.Book.Author = "Own author"
		cfg.Output.SiteURL = "https://example.org/own/"
		cfg.Chapters = []ChapterDef{{Title: "One", File: "one.md"}}
		cfg.baseDir = t.TempDir()
		if err := os.WriteFile(filepath.Join(cfg.baseDir, "one.md"), []byte("# One\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := overlay.Apply(cfg, dir); err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	for _, tt := range []struct{ dir, title, url string }{
		{".", "Own title", "https://example.com/books/court/"},
		{"cn", "Own title", "https://example.com/books/court/cn/"},
		{"en", "Court", "https://example.com/books/court/en/"},
		{"fr", "Own title", "https://fr.example.com/"},
	} {
		cfg := load(tt.dir)
		if cfg.Book.Title != tt.title || cfg.Output.SiteURL != tt.url || cfg.Book.Author != "Own author" {
			t.Errorf("%s: title %q, site_url %q, author %q", tt.dir, cfg.Book.Title, cfg.Output.SiteURL, cfg.Book.Author)
		}
		if !strings.Contains(cfg.Output.SidebarHTML, "/books/") || !cfg.IsSet("output.sidebar_html") {
			t.Errorf("%s: sidebar_html %q was not applied as a setting", tt.dir, cfg.Output.SidebarHTML)
		}
	}
	if err := (*Overlay)(nil).Apply(DefaultConfig(), "."); err != nil {
		t.Errorf("no overlay: %v", err)
	}
}

// A site_url the overlay does not mention stays the book's own, whole.
func TestOverlayKeepsTheBooksAddress(t *testing.T) {
	overlay, err := LoadOverlay(writeOverlay(t, "output:\n  menu_html: x\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Output.SiteURL = "https://example.org/en/"
	cfg.baseDir = t.TempDir()
	_ = overlay.Apply(cfg, "en")
	if cfg.Output.SiteURL != "https://example.org/en/" {
		t.Errorf("site_url = %q", cfg.Output.SiteURL)
	}
}

func TestOverlayRefusesWhatItCannotSet(t *testing.T) {
	for body, want := range map[string]string{
		"chapters: []\n":                               "chapters cannot be set here",
		"languages:\n  en:\n    plugins: []\n":         "languages.en.plugins cannot be set here",
		"output:\n  sidebr_html: x\n":                  "output.sidebr_html",
		"languages:\n  en:\n    book:\n      tit: x\n": "languages.en.book.tit",
		"output: [\n":                                  "parse overlay",
	} {
		if _, err := LoadOverlay(writeOverlay(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", body, err, want)
		}
	}
	if _, err := LoadOverlay(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("a missing overlay must not be ignored")
	}
}
