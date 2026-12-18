package cmd

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/server"
)

// The project can publish the book beside LANGS.md in a folder of its own, so
// every language has one, and point the site root at it.
const zhFolder = "  language_paths:\n    .: zh/\n  default_language: zh-CN\n"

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
	// LANGS.md only lists the languages; where they go is the project's call.
	writeTestFile(t, filepath.Join(root, "LANGS.md"), "* [中文](.) → zh/ (default)\n* [English](en/)\n")
	if err := executeMultilingualBuildQuietly(t, cfg, []string{"site"}); !errors.Is(err, i18n.ErrPublishingInLangs) {
		t.Fatalf("a publish path in LANGS.md should be refused, got %v", err)
	}
	writeTestFile(t, filepath.Join(root, "LANGS.md"), "* [中文](.)\n* [English](en/)\n")
	yaml := "book:\n  title: 手册\noutput:\n  site_url: https://example.com/book/zh/\n" + zhFolder + "chapters:\n  - file: README.md\n  - file: guide/setup.md\n"
	writeTestFile(t, filepath.Join(root, "book.yaml"), yaml)
	if cfg, err = config.Discover(t.Context(), root); err != nil {
		t.Fatal(err)
	}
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
	built, err := buildServeOutput(t.Context(), cfg, localTrust(), preview, slog.New(slog.DiscardHandler), &server.SourceEditor{})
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
		"LANGS.md":      "* [中文](.)\n* [English](en/)\n",
		"README.md":     "# 简介\n\n你好。\n",
		"SUMMARY.md":    "* [简介](README.md)\n",
		"en/README.md":  "# Intro\n\nHello.\n",
		"en/SUMMARY.md": "* [Intro](README.md)\n",
		"hosting.yaml": "output:\n  site_url: https://example.com/court/\n" + zhFolder +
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
	// As build does: the overlay settles the project's layout too.
	cfg, err := config.Discover(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := overlay.Apply(cfg, i18n.RootDir); err != nil {
		t.Fatal(err)
	}
	langs, langErr, err := projectLanguages(cfg)
	if langErr != nil || err != nil {
		t.Fatal(langErr, err)
	}
	restoreGlobalFlags(t)
	quiet = true
	out := t.TempDir()
	if err := executeMultilingualBuild(t.Context(), dir, localTrust(), langs, cfg.Output.DefaultLanguage, []string{"site"}, out, overlay, slog.New(slog.DiscardHandler)); err != nil {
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

func TestDefaultLanguageNamesOneLanguageInAFolder(t *testing.T) {
	variants := []languageBuild{{summary: languageBuildSummary{Language: "zh-CN"}}, {summary: languageBuildSummary{Language: "en-US"}}}
	for tag, want := range map[string]int{"zh-CN": 0, "ZH-cn": 0, "zh": 0, "en_GB": 1, "fr": -1, "": -1} {
		if got := defaultLanguageVariant(variants, tag); got != want {
			t.Errorf("defaultLanguageVariant(%q) = %d, want %d", tag, got, want)
		}
	}
	twoChinese := []languageBuild{{summary: languageBuildSummary{Language: "zh-CN"}}, {summary: languageBuildSummary{Language: "zh-TW"}}}
	if got := defaultLanguageVariant(twoChinese, "zh"); got != -1 {
		t.Errorf("zh is ambiguous between zh-CN and zh-TW, got %d", got)
	}

	root := t.TempDir()
	for name, content := range map[string]string{
		"LANGS.md":     "* [中文](.)\n* [English](en/)\n",
		"README.md":    "# 简介\n",
		"en/README.md": "# Intro\n",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, file, content)
	}
	for yaml, want := range map[string]string{
		"output:\n  default_language: zh-CN\n":                             "already published at the site root",
		"output:\n  language_paths:\n    .: zh/\n  default_language: fr\n": "no language in LANGS.md is fr",
		"output:\n  language_paths:\n    fr: fr/\n":                        "LANGS.md lists no language",
		"output:\n  language_paths:\n    .: en/\n":                         "both published at en/",
	} {
		writeTestFile(t, filepath.Join(root, "book.yaml"), yaml)
		cfg, err := config.Discover(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		if err := executeMultilingualBuildQuietly(t, cfg, []string{"site"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want an error with %q, got %v", yaml, want, err)
		}
	}
}
