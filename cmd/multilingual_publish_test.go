package cmd

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/server"
)

// LANGS.md can publish the book beside it in a folder of its own, so every
// language has one, and point the site root at it.
func TestLanguagePublishedInItsOwnFolder(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"LANGS.md":          "* [中文](.)\n* [English](en/)\n",
		"book.yaml":         "book:\n  title: 手册\noutput:\n  site_url: https://example.com/book/zh/\nchapters:\n  - file: README.md\n  - file: guide/setup.md\n",
		"README.md":         "# 简介\n\n你好。\n",
		"guide/setup.md":    "# 安装\n\n正文。\n",
		"en/book.yaml":      "book:\n  title: Handbook\noutput:\n  site_url: https://example.com/book/en/\nchapters:\n  - file: README.md\n  - file: guide/setup.md\n",
		"en/README.md":      "# Intro\n\nHello.\n",
		"en/guide/setup.md": "# Setup\n\nWords.\n",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, file, content)
	}
	cfg, err := config.Discover(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "_book")
	// A site built before the move is replaced, not refused.
	if err := executeMultilingualBuildQuietly(t, cfg, []string{"site"}); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "LANGS.md"), "* [中文](.) → zh/ (default)\n* [English](en/)\n")
	if err := executeMultilingualBuildQuietly(t, cfg, []string{"site"}); err != nil {
		t.Fatal(err)
	}

	read := func(dir, page string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(page)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	check := func(out string) {
		t.Helper()
		landing := read(out, "index.html")
		for _, want := range []string{
			landingGenerator,
			`<noscript><meta http-equiv="refresh" content="0; url=zh/index.html"></noscript>`,
			`var wanted = [];`,
			`var editions = [{"lang":"zh-cn","href":"zh/index.html"}`,
			`hreflang="x-default" href="https://example.com/book/zh/"`,
		} {
			if !strings.Contains(landing, want) {
				t.Errorf("the root should point to the Chinese book with %s:\n%s", want, landing)
			}
		}
		home := read(out, "zh/index.html")
		if !strings.Contains(home, `<html lang="zh-CN"`) {
			t.Error("the language should be guessed from the folder it is published in")
		}
		if !strings.Contains(home, `hreflang="x-default" href="https://example.com/book/zh/"`) {
			t.Error("the default language's home should be the x-default")
		}
		for page, want := range map[string]string{
			"zh/guide/setup.html": "../../en/guide/setup.html",
			"en/guide/setup.html": "../../zh/guide/setup.html",
		} {
			if got := languageHref(t, filepath.Join(out, filepath.FromSlash(page)), "header-language"); got != want {
				t.Errorf("%s leads to %q, want %q", page, got, want)
			}
		}
	}
	check(out)

	// The preview publishes it in the same folder and edits it there.
	preview := filepath.Join(t.TempDir(), "preview")
	built, err := buildServeOutput(t.Context(), cfg, preview, slog.New(slog.DiscardHandler), &server.SourceEditor{})
	if err != nil {
		t.Fatal(err)
	}
	check(preview)
	if built.dir != "zh" || built.pages["guide/setup.md"] != "zh/guide/setup.html" {
		t.Errorf("preview pages should be addressed below zh/: dir %q, pages %v", built.dir, built.pages)
	}
	if built.editablePages["guide/setup.html"] == "" {
		t.Errorf("editable pages = %v", built.editablePages)
	}
	if err := ensureReplaceableSiteDir(preview, cfg); err != nil {
		t.Errorf("the preview should reopen its own site: %v", err)
	}
}

// A host's address for the project gives a language the folder it is
// published in, while its own settings still follow its directory.
func TestOverlayAddressFollowsThePublishedFolder(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"LANGS.md":      "* [中文](.) → zh/ (default)\n* [English](en/)\n",
		"README.md":     "# 简介\n\n你好。\n",
		"SUMMARY.md":    "* [简介](README.md)\n",
		"en/README.md":  "# Intro\n\nHello.\n",
		"en/SUMMARY.md": "* [Intro](README.md)\n",
		"hosting.yaml": "output:\n  site_url: https://example.com/court/\n" +
			"languages:\n  .:\n    output:\n      menu_html: <a href=\"/zh/books/\">书架</a>\n",
	} {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, file, content)
	}
	overlay, err := config.LoadOverlay(filepath.Join(dir, "hosting.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	langs, err := i18n.ParseLangsFile(filepath.Join(dir, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	restoreGlobalFlags(t)
	quiet = true
	out := t.TempDir()
	if err := executeMultilingualBuild(t.Context(), dir, langs, []string{"site"}, out, overlay, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "zh", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	if !strings.Contains(page, `<link rel="canonical" href="https://example.com/court/zh/">`) || !strings.Contains(page, `<a href="/zh/books/">书架</a>`) {
		t.Errorf("the Chinese book should be addressed at zh/ with its own settings")
	}
	if landing, err := os.ReadFile(filepath.Join(out, "index.html")); err != nil || !strings.Contains(string(landing), `hreflang="x-default" href="https://example.com/court/zh/"`) {
		t.Errorf("the root should name the Chinese book as x-default: %v", err)
	}
}
