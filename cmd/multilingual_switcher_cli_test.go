package cmd

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/server"
)

// A book gains a language without moving: it stays beside LANGS.md, at its
// own address, with the other language in a folder below.
func TestLanguageBesideLangsFile(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"LANGS.md":          "* [English](en/)\n* [中文](.)\n",
		"README.md":         "# 简介\n\n你好。\n",
		"guide/setup.md":    "# 安装\n\n正文。\n",
		"en/README.md":      "# Intro\n\nHello.\n",
		"en/guide/setup.md": "# Setup\n\nWords.\n",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, file, content)
	}
	out := filepath.Join(root, "_book")
	logger := slog.New(slog.DiscardHandler)
	cfg, err := config.Discover(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if files := config.FlattenChapters(cfg.Chapters); len(files) != 2 {
		t.Fatalf("the book beside LANGS.md should have its own two chapters, got %v", files)
	}
	if needsLanguageFolder(cfg) {
		t.Error("the book beside LANGS.md can be checked and edited itself")
	}
	check := func() {
		t.Helper()
		for page, want := range map[string]string{
			"index.html":          "en/index.html",
			"guide/setup.html":    "../en/guide/setup.html",
			"en/index.html":       "../index.html",
			"en/guide/setup.html": "../../guide/setup.html",
		} {
			if got := languageHref(t, filepath.Join(out, filepath.FromSlash(page)), "header-language"); got != want {
				t.Errorf("%s leads to %q, want %q", page, got, want)
			}
		}
		index, err := os.ReadFile(filepath.Join(out, "search-index.json"))
		if err != nil || strings.Contains(string(index), "Hello") {
			t.Errorf("the search of one language should not find the other: %v", err)
		}
	}
	if err := executeMultilingualBuildQuietly(t, cfg, []string{"site"}); err != nil {
		t.Fatal(err)
	}
	check()

	// A second site build keeps an export saved in another language's folder.
	export := filepath.Join(out, "en", "Manual.pdf")
	writeTestFile(t, export, "%PDF-")
	if err := executeMultilingualBuildQuietly(t, cfg, []string{"site"}); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err := os.Stat(export); err != nil {
		t.Errorf("the export should survive: %v", err)
	}

	// The preview edits the book beside LANGS.md.
	preview := filepath.Join(t.TempDir(), "preview")
	built, err := buildServeOutput(t.Context(), cfg, localTrust(), preview, logger, &server.SourceEditor{})
	if err != nil {
		t.Fatal(err)
	}
	if len(built.editablePages) != 2 || built.editablePages["guide/setup.html"] == "" {
		t.Errorf("editable pages = %v", built.editablePages)
	}
	out = preview
	check()
}
