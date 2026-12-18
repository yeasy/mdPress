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
