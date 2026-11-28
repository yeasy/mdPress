package server

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// startWatchedProject starts the fsnotify watcher on a fresh project and
// waits until it demonstrably picks up edits.
func startWatchedProject(t *testing.T, setup func(dir string)) (string, *atomic.Int32) {
	t.Helper()
	watchDir := t.TempDir()
	mdPath := filepath.Join(watchDir, "README.md")
	if err := os.WriteFile(mdPath, []byte("# Book\n"), 0o644); err != nil {
		t.Fatalf("failed to create source file: %v", err)
	}
	if setup != nil {
		setup(watchDir)
	}
	srv := NewServer("127.0.0.1", 0, watchDir, filepath.Join(watchDir, "_book"), discardLogger())
	var builds atomic.Int32
	srv.BuildFunc = func() error {
		builds.Add(1)
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go srv.watchFilesWithFsnotify(ctx)

	editUntilRebuild(t, mdPath, &builds, 0)
	time.Sleep(2 * debounceInterval)
	return watchDir, &builds
}

// Moving or deleting a chapter directory reports a single Rename/Remove on
// the directory's own name — extensionless, or with a dot in a chapter slug —
// and nothing for the files inside. Those events used to be filtered out by
// the extension check, so the moved chapter kept being served.
func TestWatchFsnotify_DirectoryRenameTriggersRebuild(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"chapters", "02_reasoning-2.4_reflexion"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			watchDir, builds := startWatchedProject(t, func(dir string) {
				if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name, "ch01.md"), []byte("# c\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			})

			// Move the directory outside the watched tree: only the Rename
			// on the old name is reported inside it.
			prev := builds.Load()
			outside := filepath.Join(t.TempDir(), "moved")
			if err := os.Rename(filepath.Join(watchDir, name), outside); err != nil {
				t.Fatalf("rename failed: %v", err)
			}
			waitForCondition(t, 5*time.Second, func() bool { return builds.Load() > prev }, "rebuild after moving a chapter directory")
		})
	}
}

// Removing an unrelated, unwatched file (an editor swap file) does not
// rebuild; a remembered directory does even when its name has a dot.
func TestIsRelevantRemoval(t *testing.T) {
	srv := NewServer("127.0.0.1", 0, t.TempDir(), t.TempDir(), discardLogger())
	srv.watchedDirs.Store("/book/part.one", struct{}{})
	for path, want := range map[string]bool{
		"/book/ch01.md":       true,
		"/book/book.json":     true,
		"/book/chapters":      true,
		"/book/part.one":      true,
		"/book/ch01.md.swp":   false,
		"/book/notes.docx":    false,
		"/book/unknown.thing": false,
	} {
		if got := srv.isRelevantRemoval(path); got != want {
			t.Errorf("isRelevantRemoval(%q) = %v, want %v", path, got, want)
		}
	}
}

// book.json is a configuration file the loader reads; editing it must rebuild.
func TestWatchFsnotify_BookJSONTriggersRebuild(t *testing.T) {
	t.Parallel()

	watchDir, builds := startWatchedProject(t, func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, "book.json"), []byte(`{"title":"a"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	prev := builds.Load()
	if err := os.WriteFile(filepath.Join(watchDir, "book.json"), []byte(`{"title":"b"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 5*time.Second, func() bool { return builds.Load() > prev }, "rebuild after editing book.json")
}
