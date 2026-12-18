package cmd

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
)

// The project can publish the book beside LANGS.md in a folder of its own, so
// every language has one, and point the site root at it.
const zhFolder = "  language_paths:\n    .: zh/\n  default_language: zh-CN\n"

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
	out := t.TempDir()
	if err := executeMultilingualBuild(t.Context(), dir, localResources(), langs, cfg.Output.DefaultLanguage, []string{"site"}, out, overlay, slog.New(slog.DiscardHandler)); err != nil {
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
