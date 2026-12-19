package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCacheInfoAndClear covers the other half of finding 1007: there was no
// CLI entry point at all for inspecting or reclaiming the cache.
func TestCacheInfoAndClear(t *testing.T) {
	restoreGlobalFlags(t)

	root := filepath.Join(t.TempDir(), "mdpress-cache")
	writeCacheEntry(t, filepath.Join(root, "parsed-chapters"), "ab", "ab111.json", time.Hour)
	writeCacheEntry(t, filepath.Join(root, "parsed-chapters"), "cd", "cd222.json", time.Hour)

	out, err := captureThemesStdout(t, func() error { return executeCacheInfo(root) })
	if err != nil {
		t.Fatalf("cache info returned error: %v", err)
	}
	if !strings.Contains(out, root) {
		t.Errorf("cache info should report the cache location, got:\n%s", out)
	}
	if !strings.Contains(out, "Entries:  2") {
		t.Errorf("cache info should report 2 entries, got:\n%s", out)
	}
	if !strings.Contains(out, "parsed-chapters") {
		t.Errorf("cache info should break the usage down per cache, got:\n%s", out)
	}

	if _, err := captureThemesStdout(t, func() error { return executeCacheClear(root) }); err != nil {
		t.Fatalf("cache clear returned error: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("cache clear should remove the cache directory, stat err=%v", err)
	}

	// Clearing an already-empty cache must stay a success.
	if _, err := captureThemesStdout(t, func() error { return executeCacheClear(root) }); err != nil {
		t.Fatalf("clearing an empty cache should succeed, got: %v", err)
	}
}

// TestCacheCommandRegistered makes sure the command is reachable from the CLI.
func TestCacheCommandRegistered(t *testing.T) {
	var found bool
	for _, c := range rootCmd.Commands() {
		if c.Name() == "cache" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("mdpress cache should be registered on the root command")
	}
	for _, sub := range []string{"info", "clear"} {
		var ok bool
		for _, c := range cacheCmd.Commands() {
			if c.Name() == sub {
				ok = true
				break
			}
		}
		if !ok {
			t.Errorf("mdpress cache should have a %q sub-command", sub)
		}
	}
}

func TestFormatCacheSize(t *testing.T) {
	tests := []struct {
		bytes int64
		want  string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{2048, "2.0 KB"},
		{5 * 1024 * 1024, "5.0 MB"},
		{3 * 1024 * 1024 * 1024, "3.0 GB"},
	}
	for _, tt := range tests {
		if got := formatCacheSize(tt.bytes); got != tt.want {
			t.Errorf("formatCacheSize(%d) = %q, want %q", tt.bytes, got, tt.want)
		}
	}
}
