package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// simulateRunningBinaryLock makes upgradeRemoveFile behave like Windows, which
// refuses to delete the executable image of a running process, for as long as
// *locked is true.
func simulateRunningBinaryLock(t *testing.T, running string, locked *bool) {
	t.Helper()
	orig := upgradeRemoveFile
	t.Cleanup(func() { upgradeRemoveFile = orig })
	upgradeRemoveFile = func(p string) error {
		if *locked && p == running {
			return &os.PathError{Op: "remove", Path: p, Err: os.ErrPermission}
		}
		return os.Remove(p)
	}
}

// TestUpgradeWindowsLeavesOldBinaryForNextRun: on Windows the old binary is
// still running when the upgrade finishes, so deleting it always failed and
// mdpress.backup was left behind forever. The old binary is now moved to
// <name>.old, and the next `mdpress upgrade` (by then running the new binary)
// deletes it, along with any .backup an older release abandoned.
func TestUpgradeWindowsLeavesOldBinaryForNextRun(t *testing.T) {
	f := newUpgradeFixture(t)

	// Resolved: the upgrade works on the symlink-free path (macOS's temp dir
	// sits behind /var -> /private/var), and the simulated lock matches on it.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "mdpress.exe")
	writeCacheFixtureFile(t, exe, "old mdpress")
	legacyBackup := exe + ".backup"
	writeCacheFixtureFile(t, legacyBackup, "abandoned by v0.8.5")
	upgradeExecutable = func() (string, error) { return exe, nil }

	locked := true
	simulateRunningBinaryLock(t, exe+".old", &locked)

	if err := f.install(t); err != nil {
		t.Fatalf("an undeletable previous binary must not fail the upgrade: %v", err)
	}
	if got := readFileString(t, exe); got != string(f.payload) {
		t.Errorf("binary not replaced, got %q", got)
	}
	if got := readFileString(t, exe+".old"); got != "old mdpress" {
		t.Errorf("the running binary should have been moved to .old, got %q", got)
	}

	// Next run: the process is the new binary, so the .old is no longer
	// locked. Even a run that finds nothing to install cleans up.
	locked = false
	latest, err := json.Marshal(map[string]any{
		"tag_name": "v" + Version,
		"assets":   []map[string]string{{"name": "checksums.txt", "browser_download_url": "https://github.com/x/checksums.txt"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.assets["latest"] = latest
	out, err := captureThemesStdout(t, func() error { return executeUpgrade(context.Background(), true) })
	if err != nil {
		t.Fatalf("upgrade check: %v", err)
	}
	if !strings.Contains(out, "latest version") {
		t.Fatalf("expected the already-latest path, got:\n%s", out)
	}
	assertGone(t, exe+".old")
	assertGone(t, legacyBackup)
	assertExists(t, exe)
}

// TestUpgradeReplacesOverStaleOld: a .old left by an interrupted upgrade must
// not block the next one (os.Rename onto an existing file fails on Windows).
func TestUpgradeReplacesOverStaleOld(t *testing.T) {
	f := newUpgradeFixture(t)

	dir := t.TempDir()
	exe := filepath.Join(dir, "mdpress")
	writeCacheFixtureFile(t, exe, "old mdpress")
	writeCacheFixtureFile(t, exe+".old", "older mdpress")
	upgradeExecutable = func() (string, error) { return exe, nil }

	if err := f.install(t); err != nil {
		t.Fatalf("install: %v", err)
	}
	if got := readFileString(t, exe); got != string(f.payload) {
		t.Errorf("binary not replaced, got %q", got)
	}
	assertGone(t, exe+".old")
}

// TestCleanupStaleUpgradeFilesOnlyTouchesRegularFiles keeps the cleanup from
// following a symlink or deleting a directory that happens to share the name.
func TestCleanupStaleUpgradeFilesOnlyTouchesRegularFiles(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "mdpress")
	if err := os.MkdirAll(exe+".old", 0o755); err != nil {
		t.Fatal(err)
	}
	cleanupStaleUpgradeFiles(exe)
	assertExists(t, exe+".old")
}
