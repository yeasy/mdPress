package utils

import (
	"os"
	"path/filepath"
	"testing"
)

// A cache root mdpress creates must carry an mdpress CACHEDIR.TAG, so backup
// tools skip it and `mdpress cache clear` can recognize it as mdpress's own.
func TestCacheRootUsableTagsCreatedRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "mdpress-cache")
	if !cacheRootUsable(root) {
		t.Fatal("cacheRootUsable rejected a fresh private root")
	}
	data, err := os.ReadFile(filepath.Join(root, CacheDirTagName))
	if err != nil {
		t.Fatalf("CACHEDIR.TAG not written: %v", err)
	}
	if string(data) != CacheDirTagContent {
		t.Errorf("CACHEDIR.TAG = %q, want %q", data, CacheDirTagContent)
	}
}

// A directory that already exists was not created by mdpress, so it must not
// be tagged: the tag is what lets `cache clear` delete things in it.
func TestCacheRootUsableDoesNotTagExistingDir(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if !cacheRootUsable(root) {
		t.Fatal("cacheRootUsable rejected an existing private root")
	}
	if _, err := os.Stat(filepath.Join(root, CacheDirTagName)); !os.IsNotExist(err) {
		t.Errorf("existing directory was tagged (stat err = %v)", err)
	}
}

func TestCacheOptedOut(t *testing.T) {
	for value, want := range map[string]bool{"1": true, "TRUE": true, "on": true, "0": false, "": false, "no": false} {
		t.Setenv("MDPRESS_DISABLE_CACHE", value)
		if got := CacheOptedOut(); got != want {
			t.Errorf("CacheOptedOut() with %q = %v, want %v", value, got, want)
		}
	}
}
