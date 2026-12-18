package cmd

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
)

// `mdpress init` and a zero-config build of the same directory must agree on
// the artifact name; they used to differ (underscores vs. spaces).
func TestInitAndZeroConfigAgreeOnOutputName(t *testing.T) {
	defer suppressOutput(t)()
	dir := writeMiniProject(t, filepath.Join(t.TempDir(), "my project"), "")

	zeroCfg, err := config.Discover(context.Background(), dir)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	zeroName := build.DeriveOutputFilename(zeroCfg)

	if err := executeInit(context.Background(), dir); err != nil {
		t.Fatalf("init: %v", err)
	}
	initCfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatalf("load generated book.yaml: %v", err)
	}
	if got := build.DeriveOutputFilename(initCfg); got != zeroName {
		t.Errorf("init produces %q but zero-config produces %q", got, zeroName)
	}
}
