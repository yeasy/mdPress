package cmd

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/pdf"
)

// writeTwoLanguageProject writes a LANGS.md project with an English and a
// Chinese book of one chapter each.
func writeTwoLanguageProject(t *testing.T) (string, []i18n.LangDef) {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "LANGS.md"), "# Languages\n\n* [English](en/)\n* [中文](zh/)\n")
	for _, lang := range []struct{ dir, title string }{{"en", "English Book"}, {"zh", "Chinese Book"}} {
		if err := os.MkdirAll(filepath.Join(root, lang.dir), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(root, lang.dir, "book.yaml"),
			"book:\n  title: \""+lang.title+"\"\nchapters:\n  - title: Intro\n    file: README.md\noutput:\n  cover: false\n  toc: false\n")
		writeTestFile(t, filepath.Join(root, lang.dir, "README.md"), "# Intro\n\nHello.\n")
	}
	langs, err := i18n.ParseLangsFile(filepath.Join(root, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	return root, langs
}

// stubStartPDFBrowser replaces startPDFBrowser for one test and counts calls.
func stubStartPDFBrowser(t *testing.T, start func(context.Context, time.Duration) (*pdf.Browser, error)) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	orig := startPDFBrowser
	startPDFBrowser = func(ctx context.Context, timeout time.Duration) (*pdf.Browser, error) {
		calls.Add(1)
		return start(ctx, timeout)
	}
	t.Cleanup(func() { startPDFBrowser = orig })
	return &calls
}

func TestStartSharedPDFBrowserOnlyForSeveralPDFs(t *testing.T) {
	calls := stubStartPDFBrowser(t, func(context.Context, time.Duration) (*pdf.Browser, error) {
		return nil, errors.New("no Chrome here")
	})
	logger := slog.New(slog.DiscardHandler)
	if b := startSharedPDFBrowser(context.Background(), 1, logger); b != nil || calls.Load() != 0 {
		t.Errorf("one PDF must not start a shared browser (calls=%d)", calls.Load())
	}
	// A failure to start is not an error: each PDF starts its own Chrome and
	// reports a missing one itself.
	if b := startSharedPDFBrowser(context.Background(), 2, logger); b != nil || calls.Load() != 1 {
		t.Errorf("startSharedPDFBrowser(2) = %v after %d calls, want nil after 1", b, calls.Load())
	}
}

// A multi-language PDF build starts Chrome once and prints every language's
// PDF in it.
func TestMultilingualPDFBuildSharesOneChrome(t *testing.T) {
	if testing.Short() {
		t.Skip("renders PDFs with Chromium; skipped in -short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}
	calls := stubStartPDFBrowser(t, pdf.StartBrowser)
	root, langs := writeTwoLanguageProject(t)

	quiet = true
	handler := &recordingHandler{counts: map[string]int{}}
	out := filepath.Join(root, "_book")
	if err := buildMultilingualTree(context.Background(), root, localTrust(), langs, "", []string{"pdf"}, out, slog.New(handler), nil); err != nil {
		t.Fatalf("build: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("started a shared Chrome %d times, want once", got)
	}
	if got := handler.count("printing PDF in the shared Chrome"); got != len(langs) {
		t.Errorf("%d of %d PDFs were printed in the shared Chrome", got, len(langs))
	}
	for _, pdfPath := range []string{
		filepath.Join(out, "en", "English-Book.pdf"),
		filepath.Join(out, "zh", "Chinese-Book.pdf"),
	} {
		if info, err := os.Stat(pdfPath); err != nil || info.Size() == 0 {
			t.Errorf("missing PDF %s: %v", pdfPath, err)
		}
	}
}

// When the shared Chrome cannot be started the build still succeeds, each
// PDF starting its own browser.
func TestMultilingualPDFBuildFallsBackWithoutSharedChrome(t *testing.T) {
	if testing.Short() {
		t.Skip("renders PDFs with Chromium; skipped in -short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}
	stubStartPDFBrowser(t, func(context.Context, time.Duration) (*pdf.Browser, error) {
		return nil, errors.New("simulated start failure")
	})
	root, langs := writeTwoLanguageProject(t)

	quiet = true
	handler := &recordingHandler{counts: map[string]int{}}
	out := filepath.Join(root, "_book")
	if err := buildMultilingualTree(context.Background(), root, localTrust(), langs, "", []string{"pdf"}, out, slog.New(handler), nil); err != nil {
		t.Fatalf("build without a shared Chrome: %v", err)
	}
	if got := handler.count("printing PDF in the shared Chrome"); got != 0 {
		t.Errorf("%d PDFs claimed the shared Chrome that never started", got)
	}
	if _, err := os.Stat(filepath.Join(out, "zh", "Chinese-Book.pdf")); err != nil {
		t.Errorf("missing PDF: %v", err)
	}
}
