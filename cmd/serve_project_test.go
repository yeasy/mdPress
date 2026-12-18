package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/build"
)

// waitForFile polls until path exists or the deadline passes.
func waitForFile(t *testing.T, path string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// startServe runs executeServe in the background on an ephemeral port and
// returns a function that stops it.
func startServe(t *testing.T, source string) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- executeServe(ctx, source, serveOptions{Host: "127.0.0.1", Port: 0, PortChanged: true})
	}()
	var once func() error
	var stopped bool
	var result error
	once = func() error {
		if !stopped {
			stopped = true
			cancel()
			select {
			case result = <-done:
			case <-time.After(10 * time.Second):
				t.Error("serve did not stop after its context was canceled")
			}
		}
		return result
	}
	t.Cleanup(func() { _ = once() })
	return once
}

// TestServeHonorsSubdirForLocalProject pins `serve --subdir` for the current
// directory. serve used to resolve the local project as filepath.Abs("."),
// dropping --subdir: it previewed the parent directory as an auto-discovered
// book while `build --subdir` built the right one.
func TestServeHonorsSubdirForLocalProject(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()

	workspace := t.TempDir()
	bookDir := filepath.Join(workspace, "mybook")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(workspace, "README.md"), "# Parent\n\nNot the book.\n")
	writeTestFile(t, filepath.Join(bookDir, "ch1.md"), "# Chapter One\n\nBody.\n")
	writeTestFile(t, filepath.Join(bookDir, "book.yaml"), "book:\n  title: \"Sub Book\"\nchapters:\n  - title: \"Chapter One\"\n    file: \"ch1.md\"\n")

	t.Chdir(workspace)
	cfgFile = build.DefaultConfigName
	buildSubDir = "mybook"
	buildBranch = ""
	buildSummary = ""
	quiet = true

	stop := startServe(t, "")
	if !waitForFile(t, filepath.Join(bookDir, "_book", "index.html"), 15*time.Second) {
		_ = stop()
		if _, err := os.Stat(filepath.Join(workspace, "_book")); err == nil {
			t.Fatal("serve --subdir previewed the parent directory instead of the subdirectory")
		}
		t.Fatal("serve --subdir never built the subdirectory's book")
	}
	_ = stop()
	if _, err := os.Stat(filepath.Join(workspace, "_book")); err == nil {
		t.Error("serve --subdir also wrote a site for the parent directory")
	}
}

// TestServeRejectsBranchWithoutSource mirrors the build check: --branch only
// means something for a cloned source.
func TestServeRejectsBranchWithoutSource(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()

	t.Chdir(t.TempDir())
	cfgFile = build.DefaultConfigName
	buildSubDir = ""
	buildBranch = "main"
	quiet = true

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := executeServe(ctx, "", serveOptions{Host: "127.0.0.1", Port: 0, PortChanged: true})
	if err == nil || !strings.Contains(err.Error(), "--branch") {
		t.Fatalf("serve --branch without a source: error = %v, want one naming --branch", err)
	}
}
