package build

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// discardLogger returns a logger that swallows output, for tests that only
// care about filesystem effects.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// TestSwapSiteDir_KeepsUnrelatedDotOldSibling pins the fix for the swap
// scratch name. swapSiteDir used to stage the previous site at
// "<outputDir>.old" and RemoveAll it first, so `build --format site -o
// ~/Sites/book` silently destroyed the user's own ~/Sites/book.old backup.
func TestSwapSiteDir_KeepsUnrelatedDotOldSibling(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "site")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	// A hand-made backup of the previous release, sitting where people put it.
	userBackup := target + ".old"
	if err := os.MkdirAll(userBackup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userBackup, "index.html"), []byte("last release"), 0o644); err != nil {
		t.Fatal(err)
	}

	staging, err := NewSiteStaging(root, "mdpress-site-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging.Site, "index.html"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := swapSiteDir(staging, target, false, discardLogger()); err != nil {
		t.Fatalf("swapSiteDir() error: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(userBackup, "index.html"))
	if err != nil {
		t.Fatalf("the user's %s backup was destroyed by the swap: %v", filepath.Base(userBackup), err)
	}
	if string(content) != "last release" {
		t.Errorf("the user's backup was overwritten: got %q", content)
	}

	// The swap itself must still have happened, and must not leave scratch behind.
	if got, err := os.ReadFile(filepath.Join(target, "index.html")); err != nil || string(got) != "new" {
		t.Errorf("fresh build not swapped in: %q, %v", got, err)
	}
	assertNoSwapScratchLeftBehind(t, root)
}

// assertNoSwapScratchLeftBehind fails when the swap leaves any mdpress-owned
// scratch directory in parent.
func assertNoSwapScratchLeftBehind(t *testing.T, parent string) {
	t.Helper()
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "mdpress-") && strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("scratch directory %s left behind after the swap", e.Name())
		}
	}
}

// Windows refuses to move a directory while the preview sends a file from it.
func TestInstallWaitsForOpenPage(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "_book")
	stage, err := NewSiteStaging(parent, "mdpress-site-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	for dir, text := range map[string]string{target: "old", stage.Site: "new"} {
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(target)
	if err != nil {
		t.Fatal(err)
	}
	page, err := root.Open("index.html")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	time.AfterFunc(200*time.Millisecond, func() { closed <- page.Close() })
	installed := stage.Install(target)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if installed != nil {
		t.Fatal(installed)
	}
	if got, err := os.ReadFile(filepath.Join(target, "index.html")); err != nil || string(got) != "new" {
		t.Fatalf("published %q (%v)", got, err)
	}
}

func TestSiteRollbackRetainsBlockedRecovery(t *testing.T) {
	for _, occupied := range []bool{false, true} {
		name := "restored"
		if occupied {
			name = "concurrent publication"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			stage, err := NewSiteStaging(root, "mdpress-site-*.tmp")
			if err != nil {
				t.Fatal(err)
			}
			write := func(path, text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(path, text string) {
				t.Helper()
				if got, err := os.ReadFile(path); err != nil || string(got) != text {
					t.Fatalf("wanted %q in %s, got %q (%v)", text, path, got, err)
				}
			}
			first := filepath.Join(root, "first.html")
			second := filepath.Join(root, "second.html")
			prev := filepath.Join(stage.Root, "prev")
			src := filepath.Join(stage.Site, "first.html")
			write(first, "old first")
			write(second, "old second")
			write(src, "new first")
			if err := stage.replace(src, first, filepath.Join(stage.Root, "first")); err != nil {
				t.Fatal(err)
			}
			failure := stage.replace(filepath.Join(stage.Site, "absent.html"), second, prev)
			if failure == nil {
				t.Fatal("published missing file")
			}
			if occupied {
				write(second, "concurrent")
			}
			result := stage.rollback(failure)
			stage.Discard(discardLogger())
			check(first, "old first")
			if occupied {
				check(second, "concurrent")
				check(prev, "old second")
				if !strings.Contains(result.Error(), prev) {
					t.Fatalf("recovery path missing: %v", result)
				}
			} else {
				check(second, "old second")
				assertNoSwapScratchLeftBehind(t, root)
			}
		})
	}
}

func TestSiteRollbackLeavesConcurrentSaveInPlace(t *testing.T) {
	root := t.TempDir()
	stage, err := NewSiteStaging(root, "mdpress-site-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	dst, src, prev := filepath.Join(root, "a.html"), filepath.Join(stage.Site, "a.html"), filepath.Join(stage.Root, "prev")
	for path, body := range map[string]string{dst: "old", src: "new"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := stage.replace(src, dst, prev); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("updated separately"), 0600); err != nil {
		t.Fatal(err)
	}
	result := stage.rollback(os.ErrInvalid)
	stage.Discard(discardLogger())
	for path, body := range map[string]string{dst: "updated separately", prev: "old"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != body {
			t.Fatalf("lost %s after %v", path, result)
		}
	}
}
