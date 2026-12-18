package cmd

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// A missing image is reported once per build, by the chapter pipeline. The
// embedding pass for the standalone HTML walks the same <img> tags again and
// must not repeat the warning.
func TestBuildReportsMissingImageOnce(t *testing.T) {
	dir := writeImageBook(t)
	writeTestFile(t, filepath.Join(dir, "one.md"), "# One\n\n![pic](assets/pic.png)\n\n![gone](assets/missing.png)\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	quiet = true
	handler := &recordingHandler{counts: map[string]int{}}
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	if err := executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"html"}, out, "", slog.New(handler)); err != nil {
		t.Fatalf("build: %v", err)
	}
	const msg = "Image reference could not be resolved; it will be broken in the output"
	if got := handler.count(msg); got != 1 {
		t.Errorf("missing image reported %d times, want once", got)
	}
}
