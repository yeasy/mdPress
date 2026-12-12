package pdf

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveTOCPagesUnwritableDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("relies on a regular file standing in for a directory")
	}
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The cache directory cannot be created under a regular file; saving
	// must give up quietly rather than fail the build.
	saveTOCPages(filepath.Join(blocker, "sub", "toc.json"), map[string]int{"a": 1})
	saveTOCPages(filepath.Join(t.TempDir(), "toc.json"), nil)
}

// A document whose rewrite fails keeps the original HTML for the first pass.
func TestPrefillTOCPagesRewriteFailure(t *testing.T) {
	g := NewGenerator()
	cachePath := filepath.Join(t.TempDir(), "toc.json")
	saveTOCPages(cachePath, map[string]int{"introduction": 2})
	src, _ := tocTestSource(t)
	src.rewrite = func(string) error { return errors.New("read-only") }
	if got := g.prefillTOCPages(src, cachePath); got != src.html {
		t.Error("a failed rewrite must leave the served document unchanged")
	}
	// Remembered anchors that no longer exist prefill nothing.
	saveTOCPages(cachePath, map[string]int{"gone": 4})
	src, fd := tocTestSource(t)
	if got := g.prefillTOCPages(src, cachePath); got != src.html || len(fd.rewrites) != 0 {
		t.Error("stale anchors should not trigger a rewrite")
	}
}

// An unnumbered first pass remains safe when the reprint fails.
func TestPrintWithTOCPageNumbersReprintFailure(t *testing.T) {
	g := NewGenerator()
	src, _ := tocTestSource(t)
	first := tocTestPDF(2, 3)
	out, err := g.printWithTOCPageNumbers(src, first, src.html, "", namedDestinationPages, func() ([]byte, error) {
		return nil, errors.New("chrome went away")
	})
	if err != nil || string(out) != string(first) {
		t.Error("a failed reprint should fall back to the first pass")
	}
}

func TestUnverifiableTOCRejectsFailedRewrite(t *testing.T) {
	g := NewGenerator()
	src, _ := tocTestSource(t)
	prefilled, _ := fillTOCPageNumbers(src.html, map[string]int{"introduction": 3})
	failure := errors.New("could not rewrite document")
	src.rewrite = func(string) error { return failure }
	out, err := g.printWithTOCPageNumbers(src, []byte("unreadable"), prefilled, "", namedDestinationPages, func() ([]byte, error) {
		t.Fatal("must not print after the rewrite failed")
		return nil, nil
	})
	if !errors.Is(err, failure) || out != nil {
		t.Errorf("got PDF %q and error %v, want no PDF and rewrite error", out, err)
	}
}
