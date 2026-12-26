package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

func writeMigrateFixture(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// GitBook's `root` moves the content into a subdirectory and
// `structure.summary` renames the table of contents. The migrated book.yaml
// sits in the project directory, where neither SUMMARY.md nor the chapters
// are, so it must list the chapters itself — the same ones `mdpress build`
// read from book.json before the migration.
func TestExecuteMigrate_HonorsRootAndStructureSummary(t *testing.T) {
	dir := t.TempDir()
	writeMigrateFixture(t, dir, map[string]string{
		"book.json":           `{"title": "Rooted", "root": "./docs", "version": "v2.1.0", "structure": {"summary": "TOC.md"}}`,
		"docs/TOC.md":         "# Summary\n\n* [Intro](intro.md)\n* [Part](part/README.md)\n  * [Deep](part/deep.md)\n",
		"docs/intro.md":       "# Intro\n",
		"docs/part/README.md": "# Part\n",
		"docs/part/deep.md":   "# Deep\n",
		// Not the configured summary: must be ignored.
		"docs/SUMMARY.md": "* [Wrong](wrong.md)\n",
	})

	if err := executeMigrate(dir, false, false); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}

	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatalf("migrated book.yaml does not load: %v", err)
	}
	var got []string
	for _, ch := range config.FlattenChapters(cfg.Chapters) {
		got = append(got, ch.File)
		if _, err := os.Stat(cfg.ResolvePath(ch.File)); err != nil {
			t.Errorf("chapter %q does not resolve to a file: %v", ch.File, err)
		}
	}
	want := []string{"docs/intro.md", "docs/part/README.md", "docs/part/deep.md"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("chapters = %v, want %v", got, want)
	}
	if cfg.Book.Version != "2.1.0" {
		t.Errorf("version = %q, want 2.1.0 from book.json", cfg.Book.Version)
	}

	// The migrated config must list the same chapters the build read from
	// book.json before the migration.
	before, err := config.LoadBookJSON(t.Context(), filepath.Join(dir, "book.json"))
	if err != nil {
		t.Fatalf("LoadBookJSON: %v", err)
	}
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if rel, _ := filepath.Rel(resolvedDir, before.BaseDir()); rel != "docs" {
		t.Errorf("book.json content root = %q, want docs", rel)
	}
}

// A summary renamed without a root still has to be found.
func TestExecuteMigrate_HonorsRenamedSummary(t *testing.T) {
	dir := t.TempDir()
	writeMigrateFixture(t, dir, map[string]string{
		"book.json":   `{"title": "Renamed", "structure": {"summary": "CONTENTS.md"}}`,
		"CONTENTS.md": "* [One](one.md)\n",
		"one.md":      "# One\n",
	})
	if err := executeMigrate(dir, false, false); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatalf("migrated book.yaml does not load: %v", err)
	}
	if len(cfg.Chapters) != 1 || cfg.Chapters[0].File != "one.md" {
		t.Errorf("chapters = %+v, want [one.md]", cfg.Chapters)
	}
}

// The default layout keeps book.yaml free of a chapter list: it finds
// SUMMARY.md by itself and stays in sync with later edits to it.
func TestExecuteMigrate_DefaultLayoutWritesNoChapters(t *testing.T) {
	dir := t.TempDir()
	writeMigrateFixture(t, dir, map[string]string{
		"book.json":  `{"title": "Plain"}`,
		"SUMMARY.md": "* [One](one.md)\n",
		"one.md":     "# One\n",
	})
	if err := executeMigrate(dir, false, false); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "chapters:") {
		t.Errorf("default layout should not pin chapters in book.yaml:\n%s", data)
	}
}

// A root that escapes the project, or a named summary that does not exist,
// is an error rather than a book.yaml that silently builds nothing.
func TestExecuteMigrate_RejectsBadRootAndMissingSummary(t *testing.T) {
	for name, bookJSON := range map[string]string{
		"escaping root":   `{"root": "../outside"}`,
		"missing root":    `{"root": "nope"}`,
		"missing summary": `{"structure": {"summary": "NOPE.md"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeMigrateFixture(t, dir, map[string]string{"book.json": bookJSON})
			if err := executeMigrate(dir, false, false); err == nil {
				t.Fatal("expected an error")
			}
			if utils.FileExists(filepath.Join(dir, "book.yaml")) {
				t.Error("book.yaml should not be written")
			}
		})
	}
}

func TestMigrateGitSyncSpaceUsesDeclaredContentRoot(t *testing.T) {
	dir := t.TempDir()
	const hint = "# Page\n\n{% hint style=\"info\" %}\nRead this first.\n{% endhint %}\n"
	writeMigrateFixture(t, dir, map[string]string{
		".gitbook.yaml": "root: docs/\nstructure: {readme: start.md, summary: toc.md}\nredirects: {old: start.md}\n",
		"docs/toc.md":   "* [Start](start.md)\n", "docs/start.md": hint, "unrelated.md": hint,
	})
	for _, dryRun := range []bool{true, false} {
		output := captureStdout(t, func() {
			if err := executeMigrate(dir, dryRun, false); err != nil {
				t.Fatal(err)
			}
		})
		if !strings.Contains(output, "toc.md") || !strings.Contains(output, "redirects") {
			t.Fatalf("incomplete migration report: %s", output)
		}
		page, err := os.ReadFile(filepath.Join(dir, "docs/start.md"))
		if err != nil || (dryRun && string(page) != hint) || (!dryRun && !strings.Contains(string(page), "> [!NOTE]")) {
			t.Fatalf("dryRun=%t: page=%s, err=%v", dryRun, page, err)
		}
	}
	for _, name := range []string{"unrelated.md", "docs/start.md.bak"} {
		contents, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(contents) != hint {
			t.Errorf("%s = %s, %v", name, contents, err)
		}
	}
	cfg, err := config.Discover(t.Context(), dir)
	if err != nil || len(cfg.Chapters) != 1 || cfg.Chapters[0].File != "start.md" {
		t.Fatalf("post-migration layout: %+v, %v", cfg, err)
	}
}

func TestMigrateLegacyContentRootPreservesBackups(t *testing.T) {
	dir := t.TempDir()
	const hint = "# Page\n\n{% hint style=\"info\" %}\nA note.\n{% endhint %}\n"
	writeMigrateFixture(t, dir, map[string]string{
		"book.json":   "{\"root\":\"./docs\",\"structure\":{\"summary\":\"toc.md\"}}",
		"docs/toc.md": "* [Start](start.md)\n", "docs/start.md": hint, "other/chapter.md": hint,
		"docs/start.md.bak": "earlier draft", "docs/start.md.bak.1": "another draft",
	})
	for _, dry := range []bool{true, false} {
		out := captureStdout(t, func() {
			if err := executeMigrate(dir, dry, true); err != nil {
				t.Fatal(err)
			}
		})
		if strings.Contains(out, "chapter.md") || !strings.Contains(out, "start.md.bak.2") {
			t.Errorf("dry=%t: expected a new backup for only the selected content root: %s", dry, out)
		}
		want := map[string]string{"other/chapter.md": hint, "docs/start.md.bak": "earlier draft", "docs/start.md.bak.1": "another draft"}
		if dry {
			want["docs/start.md"] = hint
			if _, err := os.Stat(filepath.Join(dir, "docs/start.md.bak.2")); !os.IsNotExist(err) {
				t.Error("dry run created a backup")
			}
		} else {
			want["docs/start.md.bak.2"] = hint
			page, err := os.ReadFile(filepath.Join(dir, "docs/start.md"))
			if err != nil || !strings.Contains(string(page), "> [!NOTE]") {
				t.Errorf("page was not migrated: %s, %v", page, err)
			}
		}
		for path, body := range want {
			if got, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(got) != body {
				t.Errorf("dry=%t: %s = %s, %v", dry, path, got, err)
			}
		}
	}
}
