package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/kb"
	"github.com/yeasy/mdpress/internal/pdf"

	"github.com/yeasy/mdpress/pkg/utils"
)

// writeFile is a small helper for building directory fixtures.
func writeCacheFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func assertExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("%s must survive `cache clear`: %v", path, err)
	}
}

func assertGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s should have been removed, stat err=%v", path, err)
	}
}

// TestCacheClearRefusesProjectDirectory is the `--cache-dir .` case: the cache
// root is a book project. `cache clear` used to os.RemoveAll it, deleting the
// user's manuscript. A project commonly has its own images/ directory, so even
// deleting only mdpress's known subdirectory names would destroy real content.
func TestCacheClearRefusesProjectDirectory(t *testing.T) {
	restoreGlobalFlags(t)

	project := t.TempDir()
	chapter := filepath.Join(project, "chapter1.md")
	figure := filepath.Join(project, "images", "figure-1.png")
	writeCacheFixtureFile(t, chapter, "# Chapter 1\n")
	writeCacheFixtureFile(t, filepath.Join(project, "book.yaml"), "book:\n  title: T\n")
	writeCacheFixtureFile(t, figure, "png")
	writeCacheEntry(t, filepath.Join(project, "parsed-chapters"), "ab", "ab111.json", time.Hour)

	_, err := captureThemesStdout(t, func() error { return executeCacheClear(project) })
	if err == nil {
		t.Fatal("clearing a directory that holds non-mdpress files must be refused")
	}
	if !strings.Contains(err.Error(), "refusing") {
		t.Errorf("the error should say the clear was refused, got: %v", err)
	}
	assertExists(t, project)
	assertExists(t, chapter)
	assertExists(t, figure)
	// Nothing at all is deleted when the root is refused.
	assertExists(t, filepath.Join(project, "parsed-chapters"))
}

// TestCacheClearSharedRootKeepsOtherAppsCaches is the MDPRESS_CACHE_DIR=~/.cache
// case: other applications' caches live beside mdpress's and must survive.
func TestCacheClearSharedRootKeepsOtherAppsCaches(t *testing.T) {
	restoreGlobalFlags(t)

	shared := t.TempDir()
	other := filepath.Join(shared, "pip", "http", "entry")
	writeCacheFixtureFile(t, other, "other app data")
	writeCacheEntry(t, filepath.Join(shared, "parsed-chapters"), "ab", "ab111.json", time.Hour)

	if _, err := captureThemesStdout(t, func() error { return executeCacheClear(shared) }); err == nil {
		t.Fatal("clearing a shared, untagged cache directory must be refused")
	}
	assertExists(t, other)
}

// TestCacheClearRemovesOnlyMdpressEntries covers a dedicated cache root that
// mdpress tagged with CACHEDIR.TAG: its own subdirectories go, anything else
// the user put there stays, and the root survives because it is not empty.
func TestCacheClearRemovesOnlyMdpressEntries(t *testing.T) {
	restoreGlobalFlags(t)

	root := filepath.Join(t.TempDir(), "mdpress-cache")
	writeCacheFixtureFile(t, filepath.Join(root, utils.CacheDirTagName), utils.CacheDirTagContent)
	writeCacheEntry(t, filepath.Join(root, "parsed-chapters"), "ab", "ab111.json", time.Hour)
	writeCacheFixtureFile(t, filepath.Join(root, "images", "logo-1a2b3c.png"), "png")
	writeCacheFixtureFile(t, filepath.Join(root, "chrome-runtime", "run-1", "home", "x"), "x")
	writeCacheFixtureFile(t, filepath.Join(root, kb.IndexCacheDir, "v1-example.sqlite"), "local passages")
	writeCacheFixtureFile(t, filepath.Join(root, readerPreviewCacheSubdir, "book", "Reader", "index.html"), "a saved page")
	writeCacheFixtureFile(t, filepath.Join(root, pdf.TOCPageCacheSubdir, "k.json"), "{}")
	writeCacheFixtureFile(t, filepath.Join(root, build.PlantUMLCacheSubdir, "d.svg"), "<svg/>")
	writeCacheFixtureFile(t, filepath.Join(root, build.MermaidCacheSubdir, "e.svg"), "<svg/>")
	keep := filepath.Join(root, "notes.txt")
	writeCacheFixtureFile(t, keep, "user file")

	if _, err := captureThemesStdout(t, func() error { return executeCacheClear(root) }); err != nil {
		t.Fatalf("clearing a tagged cache root should succeed: %v", err)
	}
	for _, sub := range []string{"parsed-chapters", "images", "chrome-runtime", kb.IndexCacheDir, readerPreviewCacheSubdir, pdf.TOCPageCacheSubdir, build.PlantUMLCacheSubdir, build.MermaidCacheSubdir} {
		assertGone(t, filepath.Join(root, sub))
	}
	assertExists(t, keep)
	assertExists(t, filepath.Join(root, utils.CacheDirTagName))
}

// TestCacheClearRemovesEmptiedRoot: a root holding nothing but mdpress's own
// entries (tag and OS metadata included) is removed entirely, tagged or not, so
// a dedicated cache directory created before tagging existed still clears.
func TestCacheClearRemovesEmptiedRoot(t *testing.T) {
	for _, tagged := range []bool{true, false} {
		name := "untagged"
		if tagged {
			name = "tagged"
		}
		t.Run(name, func(t *testing.T) {
			restoreGlobalFlags(t)

			root := filepath.Join(t.TempDir(), "mdpress-cache")
			writeCacheEntry(t, filepath.Join(root, "parsed-chapters"), "ab", "ab111.json", time.Hour)
			writeCacheFixtureFile(t, filepath.Join(root, "images", "a-1.png"), "png")
			writeCacheFixtureFile(t, filepath.Join(root, ".DS_Store"), "")
			if tagged {
				writeCacheFixtureFile(t, filepath.Join(root, utils.CacheDirTagName), utils.CacheDirTagContent)
			}

			out, err := captureThemesStdout(t, func() error { return executeCacheClear(root) })
			if err != nil {
				t.Fatalf("cache clear: %v", err)
			}
			assertGone(t, root)
			if !strings.Contains(out, "2 cache entries") {
				t.Errorf("only mdpress entries should be counted, got:\n%s", out)
			}
		})
	}
}

// TestCacheClearIgnoresForeignTag: a CACHEDIR.TAG written by another tool does
// not make a directory mdpress's to clear.
func TestCacheClearIgnoresForeignTag(t *testing.T) {
	restoreGlobalFlags(t)

	root := t.TempDir()
	writeCacheFixtureFile(t, filepath.Join(root, utils.CacheDirTagName), utils.CacheDirTagSignature+"\n# This file is a cache directory tag created by someothertool.\n")
	other := filepath.Join(root, "someothertool", "blob")
	writeCacheFixtureFile(t, other, "x")
	writeCacheFixtureFile(t, filepath.Join(root, "images", "a-1.png"), "png")

	if _, err := captureThemesStdout(t, func() error { return executeCacheClear(root) }); err == nil {
		t.Fatal("a directory tagged by another tool must not be cleared")
	}
	assertExists(t, other)
	assertExists(t, filepath.Join(root, "images", "a-1.png"))
}

// TestCacheClearMissingRoot keeps clearing a never-created cache a success.
func TestCacheClearMissingRoot(t *testing.T) {
	restoreGlobalFlags(t)

	root := filepath.Join(t.TempDir(), "never-created")
	out, err := captureThemesStdout(t, func() error { return executeCacheClear(root) })
	if err != nil {
		t.Fatalf("clearing a missing cache should succeed: %v", err)
	}
	if !strings.Contains(out, "already empty") {
		t.Errorf("expected an 'already empty' message, got:\n%s", out)
	}
	assertGone(t, root)
}
