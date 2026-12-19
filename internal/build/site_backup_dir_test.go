package build

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
