package cmd

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/yeasy/mdpress/internal/i18n"
)

// switcherLinkPattern captures the href of the switcher's link to a language.
func switcherLink(t *testing.T, page, language string) string {
	t.Helper()
	body, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`<nav class="mdpress-lang-switcher".*?<a href="([^"]*)">` + regexp.QuoteMeta(language) + `</a>`).FindSubmatch(body)
	if m == nil {
		t.Fatalf("%s has no switcher link to %s", page, language)
	}
	return string(m[1])
}

// TestLanguageSwitcherStaysWithinTheOutputKind builds a two-language project
// as both a site and a single-file HTML into the same output root. The zh
// site's switcher used to link to the English single-file HTML
// (../en/<Book>.html), throwing the reader out of the site, because the
// single-file HTML was preferred everywhere once it existed.
func TestLanguageSwitcherStaysWithinTheOutputKind(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "LANGS.md"), "# Languages\n\n* [English](en/)\n* [中文](zh/)\n")
	for _, lang := range []struct{ dir, title string }{{"en", "English Book"}, {"zh", "Chinese Book"}} {
		if err := os.MkdirAll(filepath.Join(root, lang.dir, "guide"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(root, lang.dir, "book.yaml"),
			"book:\n  title: \""+lang.title+"\"\nchapters:\n  - title: Intro\n    file: README.md\n  - title: Guide\n    file: guide/setup.md\n")
		writeTestFile(t, filepath.Join(root, lang.dir, "README.md"), "# Intro\n\nHello.\n")
		writeTestFile(t, filepath.Join(root, lang.dir, "guide", "setup.md"), "# Guide\n\nSetup.\n")
	}
	langs, err := i18n.ParseLangsFile(filepath.Join(root, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}

	quiet = true
	out := filepath.Join(root, "_book")
	if err := buildMultilingualTree(context.Background(), root, langs, []string{"site", "html"}, out, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("build: %v", err)
	}

	if got := switcherLink(t, filepath.Join(out, "zh", "index.html"), "English"); got != "../en/index.html" {
		t.Errorf("zh site index links English to %q, want the English site ../en/index.html", got)
	}
	if got := switcherLink(t, filepath.Join(out, "zh", "guide", "setup.html"), "English"); got != "../../en/index.html" {
		t.Errorf("nested zh site page links English to %q, want ../../en/index.html", got)
	}
	if got := switcherLink(t, filepath.Join(out, "zh", "Chinese-Book.html"), "English"); got != "../en/English-Book.html" {
		t.Errorf("zh single-file HTML links English to %q, want the English single-file HTML", got)
	}
}
