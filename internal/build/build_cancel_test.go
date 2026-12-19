package build

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/config"
)

// writeCancelTestBook writes a small book and returns its directory.
func writeCancelTestBook(t *testing.T, formats string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("book.yaml", `book:
  title: "Cancel Me"
  language: "en"
chapters:
  - title: "One"
    file: "one.md"
  - title: "Two"
    file: "two.md"
output:
  formats: [`+formats+`]
`)
	body := strings.Repeat("Filler paragraph for pagination.\n\n", 120)
	write("one.md", "# One\n\n"+body)
	write("two.md", "# Two\n\n"+body)
	return dir
}

// TestCanceledBuildFailsWithoutWritingOutput checks that a build whose context
// is already done stops instead of running to completion. Ctrl+C used to be
// swallowed entirely: the signal handler canceled the context, no build stage
// looked at it, and the build finished, printed its summary and exited 0.
func TestCanceledBuildFailsWithoutWritingOutput(t *testing.T) {
	dir := writeCancelTestBook(t, `"html"`)
	cfg, err := config.Discover(context.Background(), dir)
	if err != nil {
		t.Fatalf("discover book: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	err = executeBuildForConfig(ctx, cfg, localResources(), []string{"html"}, "", "", logger)
	if !errors.Is(err, errBuildCanceled) {
		t.Fatalf("executeBuildForConfig() error = %v, want it to wrap %v", err, errBuildCanceled)
	}

	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatalf("read book dir: %v", readErr)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".html") {
			t.Errorf("canceled build wrote %s", entry.Name())
		}
	}
}

// TestCleanUpCanceledBuild checks what an interrupted output stage leaves on
// disk. A format that finished wrote its file atomically before the interrupt,
// so it is complete and must be kept — it used to be deleted along with
// everything else. A format that did not finish is removed only if this build
// wrote to its path (a partial file looks current to make, to a deploy step
// and to the reader); an older file it never touched stays. A directory output
// is reported, never deleted.
func TestCleanUpCanceledBuild(t *testing.T) {
	dir := t.TempDir()
	baseOutput := filepath.Join(dir, "Book.pdf")
	siteDir := filepath.Join(dir, "_book")
	write := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	pdfPath := filepath.Join(dir, "Book.pdf")
	epubPath := filepath.Join(dir, "Book.epub")
	htmlPath := filepath.Join(dir, "Book.html")
	typstPath := filepath.Join(dir, "Book-typst.pdf")
	sitePage := filepath.Join(siteDir, "index.html")
	if err := os.MkdirAll(siteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A previous build's outputs.
	write(htmlPath)
	write(typstPath)
	write(sitePage)

	formats := []string{"pdf", "site", "epub", "typst"}
	before := snapshotBuildOutputs(baseOutput, siteDir, formats)

	// This build finished the PDF, rewrote part of the site and part of the
	// ePub, and never got to Typst.
	write(pdfPath)
	if err := os.WriteFile(sitePage, []byte("partial page"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(epubPath)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	completed := cleanUpCanceledBuild(baseOutput, siteDir, []formatOutcome{
		{Format: "pdf"},
		{Format: "site", Err: errors.New("build canceled")},
		{Format: "epub", Err: errors.New("build canceled")},
		{Format: "typst", Err: errors.New("build canceled")},
	}, before, logger)

	if len(completed) != 1 || completed[0] != "pdf" {
		t.Errorf("completed formats = %v, want [pdf]", completed)
	}
	if _, err := os.Stat(pdfPath); err != nil {
		t.Error("the PDF finished before the interrupt and must be kept")
	}
	if _, err := os.Stat(epubPath); !os.IsNotExist(err) {
		t.Error("the partial ePub the canceled build wrote was left behind")
	}
	if _, err := os.Stat(typstPath); err != nil {
		t.Error("a previous build's file that this build never touched must be kept")
	}
	if _, err := os.Stat(htmlPath); err != nil {
		t.Error("a format that was not part of this build must not be touched")
	}
	if _, err := os.Stat(sitePage); err != nil {
		t.Error("the site directory is not owned by the generator and must not be deleted")
	}
}

// TestCanceledBuildKeepsFinishedFormats interrupts `--format html,pdf` after
// the standalone HTML has been written and before the PDF is rendered. The
// finished HTML used to be deleted together with the unfinished PDF, so an
// interrupt threw away work that was complete.
func TestCanceledBuildKeepsFinishedFormats(t *testing.T) {
	dir := writeCancelTestBook(t, `"html", "pdf"`)
	cfg, err := config.Discover(context.Background(), dir)
	if err != nil {
		t.Fatalf("discover book: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := &recordingHandler{counts: map[string]int{}, onMessage: func(msg string) {
		if msg == "Generating PDF" {
			cancel()
		}
	}}
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	err = executeBuildForConfig(ctx, cfg, localResources(), []string{"html", "pdf"}, out, "", slog.New(handler))
	if !errors.Is(err, errBuildCanceled) {
		t.Fatalf("executeBuildForConfig() error = %v, want it to wrap %v", err, errBuildCanceled)
	}

	htmlFiles, _ := filepath.Glob(filepath.Join(dir, "out", "*.html"))
	if len(htmlFiles) != 1 {
		t.Errorf("the finished HTML was not kept: %v", htmlFiles)
	}
	pdfFiles, _ := filepath.Glob(filepath.Join(dir, "out", "*.pdf"))
	if len(pdfFiles) != 0 {
		t.Errorf("the unfinished PDF was left behind: %v", pdfFiles)
	}
}

func TestBuildCanceled(t *testing.T) {
	if err := buildCanceled(context.Background()); err != nil {
		t.Errorf("buildCanceled() on a live context = %v, want nil", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := buildCanceled(canceledCtx); !errors.Is(err, errBuildCanceled) {
		t.Errorf("buildCanceled() on a canceled context = %v, want %v", err, errBuildCanceled)
	}

	expiredCtx, expireCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer expireCancel()
	err := buildCanceled(expiredCtx)
	if !errors.Is(err, errBuildCanceled) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("buildCanceled() on an expired context = %v, want both %v and %v",
			err, errBuildCanceled, context.DeadlineExceeded)
	}
}
