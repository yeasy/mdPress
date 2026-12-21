package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/pdfimport/testpdf"
)

// A real PDF with one text line per page. An empty string makes a blank page.
func writeImportTestPDF(t *testing.T, file string, lines ...string) {
	t.Helper()
	streams := make([]string, len(lines))
	for i, line := range lines {
		if line != "" {
			streams[i] = fmt.Sprintf("BT /F1 12 Tf 72 700 Td <%x> Tj ET", line)
		}
	}
	if err := os.WriteFile(file, testpdf.Document(streams...), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportPDFCommand(t *testing.T) {
	restoreGlobalFlags(t)
	t.Setenv("PATH", t.TempDir()) // no OCR for this test
	dir := t.TempDir()
	source := filepath.Join(dir, "课堂笔记.PdF")
	writeImportTestPDF(t, source, "First page", "", "Last page ![x](private.png) {{secret}}")
	out := filepath.Join(dir, "notes")
	var output bytes.Buffer
	rootCmd.SetOut(&output)
	rootCmd.SetArgs([]string{"import", source, "--output", out, "--json"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var result importResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Title != "课堂笔记" || result.Chapters != 2 || result.Images != 0 || len(result.Warnings) != 1 ||
		!strings.Contains(result.Warnings[0], "2") {
		t.Fatalf("unexpected import: %+v", result)
	}
	summary := readImported(t, filepath.Join(out, "SUMMARY.md"))
	if summary != "# Summary\n\n* [Page 1](01-page-1.md)\n* [Page 3](03-page-3.md)\n" {
		t.Errorf("page order: %q", summary)
	}
	body := readImported(t, filepath.Join(out, "03-page-3.md"))
	if !strings.Contains(body, "Last page") || strings.Contains(body, "![x]") || strings.Contains(body, "{{") {
		t.Errorf("unsafe or missing text: %q", body)
	}
	if config := readImported(t, filepath.Join(out, "book.yaml")); !strings.Contains(config, "allow_html: false") {
		t.Errorf("unsafe config: %s", config)
	}
}

func TestImportPDFCollection(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "Test Novel.pdf")
	writeImportTestPDF(t, pdf, "PDF text")
	epub := filepath.Join(dir, "novel.epub")
	writeImportTestEPUB(t, epub)
	html := filepath.Join(dir, "preface.html")
	if err := os.WriteFile(html, []byte("<title>Preface</title><p>Introduction.</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	sources := []string{pdf, html, epub, pdf}
	result, err := runImport(t.Context(), sources, importOptions{output: filepath.Join(dir, "out"), images: true, title: "Reading"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Chapters != 5 || result.Images != 1 || result.Title != "Reading" || len(result.Warnings) != 0 {
		t.Fatalf("import: %+v", result)
	}
	summary := readImported(t, filepath.Join(result.Output, "SUMMARY.md"))
	for _, file := range []string{"test-novel/01-page-1.md", "01-preface.md", "test-novel-2/01-第一章.md",
		"test-novel-2/02-第二章.md", "test-novel-3/01-page-1.md"} {
		var found bool
		if _, summary, found = strings.Cut(summary, "("+file+")"); !found {
			t.Fatalf("missing or misplaced chapter %q in %q", file, summary)
		}
		_ = readImported(t, filepath.Join(result.Output, file))
	}
	body := readImported(t, filepath.Join(result.Output, "test-novel-2", "01-第一章.md"))
	if !strings.Contains(body, "![插图](../images/") {
		t.Errorf("EPUB image lost: %s", body)
	}
}

func TestImportPDFErrorCleanup(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	file := filepath.Join(dir, "source.pdf")
	epub := filepath.Join(dir, "novel.epub")
	writeImportTestEPUB(t, epub)
	for _, kind := range []string{"invalid", "blank"} {
		if kind == "blank" {
			writeImportTestPDF(t, file, "")
		} else if err := os.WriteFile(file, []byte("not a PDF"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := runImport(t.Context(), []string{epub, file}, importOptions{output: filepath.Join(dir, "out")})
		if err == nil || !strings.Contains(err.Error(), "source.pdf") || (kind == "blank" && !strings.Contains(err.Error(), "Tesseract")) {
			t.Fatalf("%s PDF: %v", kind, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 2 {
			t.Fatalf("failed import left files: %v, %v", entries, err)
		}
	}
}
