package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/pkg/utils"
)

// TestCacheInfoIsReadOnly: `cache info` called utils.CacheDisabled(), which
// creates the cache root as a side effect, so its "does not exist yet" branch
// was unreachable and merely looking at the cache created it.
func TestCacheInfoIsReadOnly(t *testing.T) {
	restoreGlobalFlags(t)

	root := filepath.Join(t.TempDir(), "never-built")
	t.Setenv("MDPRESS_CACHE_DIR", root)
	t.Setenv("MDPRESS_DISABLE_CACHE", "")

	out, err := captureThemesStdout(t, func() error { return executeCacheInfo(root) })
	if err != nil {
		t.Fatalf("cache info: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("cache info must not create the cache directory, stat err=%v", err)
	}
	if !strings.Contains(out, "does not exist yet") {
		t.Errorf("cache info should report a missing cache directory, got:\n%s", out)
	}
	if strings.Contains(out, "disabled") {
		t.Errorf("a missing cache directory is not a disabled cache, got:\n%s", out)
	}
}

// TestCacheInfoReportsOptOut keeps the --no-cache / MDPRESS_DISABLE_CACHE
// notice working, including before the directory exists.
func TestCacheInfoReportsOptOut(t *testing.T) {
	restoreGlobalFlags(t)

	root := filepath.Join(t.TempDir(), "never-built")
	t.Setenv("MDPRESS_CACHE_DIR", root)
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")

	out, err := captureThemesStdout(t, func() error { return executeCacheInfo(root) })
	if err != nil {
		t.Fatalf("cache info: %v", err)
	}
	if !strings.Contains(out, "disabled") {
		t.Errorf("cache info should report the opt-out, got:\n%s", out)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("cache info must not create the cache directory, stat err=%v", err)
	}
}

func TestCacheOptOutParsing(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"", false}, {"0", false}, {"false", false}, {"1", true}, {"true", true}, {" YES ", true}, {"on", true},
	} {
		value, want := tc.value, tc.want
		t.Setenv("MDPRESS_DISABLE_CACHE", value)
		if got := utils.CacheOptedOut(); got != want {
			t.Errorf("utils.CacheOptedOut() with MDPRESS_DISABLE_CACHE=%q = %v, want %v", value, got, want)
		}
	}
}
