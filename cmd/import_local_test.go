package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractLocalDocument(t *testing.T) {
	html := []byte("<title>My notes</title><article><p>Readable text</p><script>hidden</script></article>")
	for _, ext := range []string{".HTM", ".html", ".xhtml"} {
		got, err := extractLocalDocument(t.Context(), ext, html)
		if err != nil || !strings.Contains(got, "My notes") || !strings.Contains(got, "Readable text") || strings.Contains(got, "hidden") {
			t.Errorf("%s: text = %q, err = %v", ext, got, err)
		}
	}
	file := filepath.Join(t.TempDir(), "book.epub")
	writeImportTestEPUB(t, file)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := extractLocalDocument(t.Context(), ".epub", data)
	if err != nil || !strings.Contains(got, "第一章") || !strings.Contains(got, "第二章的正文") {
		t.Errorf("EPUB: text = %q, err = %v", got, err)
	}
	if _, err := extractLocalDocument(t.Context(), ".epub", html); err == nil {
		t.Error("accepted invalid EPUB")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := extractLocalDocument(ctx, ".html", html); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled extraction: %v", err)
	}
}
