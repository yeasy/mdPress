package cmd

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestCacheDirFlagParsing tests that --cache-dir flag is properly parsed
func TestCacheDirFlagParsing(t *testing.T) {
	cacheDir1 := t.TempDir()
	cacheDir2 := t.TempDir()
	tests := []struct {
		name     string
		args     []string
		wantErr  bool
		checkEnv func(t *testing.T, expectedCacheDir string)
	}{
		{
			name: "no cache flags",
			args: []string{},
			checkEnv: func(t *testing.T, expectedCacheDir string) {
				// Cache should be enabled by default
				if os.Getenv("MDPRESS_DISABLE_CACHE") == "1" {
					t.Error("cache should be enabled by default")
				}
			},
		},
		{
			name: "custom cache directory",
			args: []string{"--cache-dir", cacheDir1},
			checkEnv: func(t *testing.T, expectedCacheDir string) {
				// Environment will be set by configureRuntimeCacheEnv
				if os.Getenv("MDPRESS_CACHE_DIR") != expectedCacheDir {
					t.Errorf("MDPRESS_CACHE_DIR not set correctly, got %q", os.Getenv("MDPRESS_CACHE_DIR"))
				}
			},
		},
		{
			name: "no-cache flag",
			args: []string{"--no-cache"},
			checkEnv: func(t *testing.T, expectedCacheDir string) {
				// Environment will be set by configureRuntimeCacheEnv
				if os.Getenv("MDPRESS_DISABLE_CACHE") != "1" {
					t.Error("MDPRESS_DISABLE_CACHE should be set")
				}
			},
		},
		{
			name: "both cache flags",
			args: []string{"--cache-dir", cacheDir2, "--no-cache"},
			checkEnv: func(t *testing.T, expectedCacheDir string) {
				// no-cache takes precedence logically
				if os.Getenv("MDPRESS_DISABLE_CACHE") != "1" {
					t.Error("MDPRESS_DISABLE_CACHE should be set")
				}
				if os.Getenv("MDPRESS_CACHE_DIR") != expectedCacheDir {
					t.Error("MDPRESS_CACHE_DIR should also be set")
				}
			},
		},
	}

	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Reset environment before each test (t.Setenv auto-restores)
			t.Setenv("MDPRESS_CACHE_DIR", "")
			t.Setenv("MDPRESS_DISABLE_CACHE", "")

			// Create a test command to verify flag parsing
			testCmd := &cobra.Command{Use: "test", RunE: func(cmd *cobra.Command, args []string) error {
				return nil
			}}

			// Copy flags from root command
			testCmd.PersistentFlags().StringVar(&cacheDir, "cache-dir", "", "Override mdpress runtime cache directory")
			testCmd.PersistentFlags().BoolVar(&noCache, "no-cache", false, "Disable mdpress runtime caches for this command")

			// Set up the pre-run to configure cache
			testCmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
				configureRuntimeCacheEnv()
			}

			// Parse flags
			testCmd.SetArgs(tt.args)
			err := testCmd.Execute()

			if (err != nil) != tt.wantErr {
				t.Errorf("expected error=%v, got %v", tt.wantErr, err)
			}

			// Determine expected cache dir for this test
			var expectedCacheDir string
			switch i {
			case 1:
				expectedCacheDir = cacheDir1
			case 3:
				expectedCacheDir = cacheDir2
			}

			// Check environment
			tt.checkEnv(t, expectedCacheDir)
		})
	}
}

// TestNoCacheDisablesBothFlags tests that --no-cache properly disables caching
func TestNoCacheDisablesFlagCaching(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", "")
	t.Setenv("MDPRESS_DISABLE_CACHE", "")

	// Simulate flag parsing and configuration
	noCache = true
	cacheDir = ""

	configureRuntimeCacheEnv()

	if os.Getenv("MDPRESS_DISABLE_CACHE") != "1" {
		t.Error("--no-cache should set MDPRESS_DISABLE_CACHE=1")
	}
}

// TestCacheDirOverrideWorks tests that --cache-dir properly overrides default
func TestCacheDirOverrideWorks(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", "")
	t.Setenv("MDPRESS_DISABLE_CACHE", "")

	customPath := "/custom/cache/path"
	cacheDir = customPath
	noCache = false

	configureRuntimeCacheEnv()

	if got := os.Getenv("MDPRESS_CACHE_DIR"); got != customPath {
		t.Errorf("expected MDPRESS_CACHE_DIR=%q, got %q", customPath, got)
	}

	if os.Getenv("MDPRESS_DISABLE_CACHE") != "" {
		t.Error("MDPRESS_DISABLE_CACHE should not be set when only --cache-dir is used")
	}
}

// TestConfigureRuntimeCacheEnvRobustness tests that empty flags do not set env vars
func TestConfigureRuntimeCacheEnvRobustness(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", "")
	t.Setenv("MDPRESS_DISABLE_CACHE", "")

	cacheDir = ""
	noCache = false

	configureRuntimeCacheEnv()

	if v := os.Getenv("MDPRESS_CACHE_DIR"); v != "" {
		t.Errorf("MDPRESS_CACHE_DIR should remain empty, got %q", v)
	}
	if v := os.Getenv("MDPRESS_DISABLE_CACHE"); v != "" {
		t.Errorf("MDPRESS_DISABLE_CACHE should remain empty, got %q", v)
	}
}

func TestIsUsageError(t *testing.T) {
	// Usage mistakes get a pointer to --help; failures from a command that
	// actually ran must not, or every build error grows a misleading footer.
	usage := []string{
		"unknown flag: --bogus",
		"unknown command \"buld\" for \"mdpress\"",
		"accepts at most 1 arg(s), received 3",
		"flag needs an argument: --output",
	}
	for _, msg := range usage {
		if !isUsageError(errors.New(msg)) {
			t.Errorf("%q should be treated as a usage error", msg)
		}
	}

	notUsage := []string{
		"failed to load config: chapter 1 references a missing file",
		"build output formats: build typst: compile failed",
		"config file not found: nope.yaml",
	}
	for _, msg := range notUsage {
		if isUsageError(errors.New(msg)) {
			t.Errorf("%q should NOT be treated as a usage error", msg)
		}
	}
}

func TestUsageHintNamesTheCommand(t *testing.T) {
	hint := usageHint(importCmd)
	if !strings.Contains(hint, "Usage: mdpress import <") || !strings.Contains(hint, "mdpress import --help") {
		t.Errorf("hint does not show how to call import: %q", hint)
	}
	if hint = usageHint(rootCmd); !strings.Contains(hint, "'mdpress --help'") || strings.Contains(hint, "Usage:") {
		t.Errorf("unexpected hint for an unknown command: %q", hint)
	}
	if isUsageError(errors.New("read book.yaml: invalid argument")) {
		t.Error("a system error is not a usage error")
	}
}

func TestExecuteShowsUsageForWrongArguments(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = write
	t.Cleanup(func() {
		os.Stderr = old
		rootCmd.SetArgs(nil)
	})
	rootCmd.SetArgs([]string{"kb", "path", "one"})
	runErr := Execute()
	_ = write.Close()
	text, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	if runErr == nil || !strings.Contains(string(text), "Usage: mdpress kb path") || !strings.Contains(string(text), "mdpress kb path --help") {
		t.Errorf("Execute: %v, printed %q", runErr, text)
	}
}
