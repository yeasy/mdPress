package pdfimport

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/yeasy/mdpress/internal/pdfimport/testpdf"
)

func TestExtractPages(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	doc := testpdf.Document(
		"BT /F1 26 Tf 30 720 Td (My title) Tj /F1 12 Tf 0 -42 Td (Sample body) Tj 0 -14 Td (second line) Tj ET",
		"",
		"BT /F1 16 Tf 30 700 Td <8081> Tj ET",
	)
	got, err := Extract(t.Context(), doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1].Text != "" || got[2].Number != 3 || got[2].Text != "中文" || got[2].OCR {
		t.Fatalf("wrong text or numbering: %#v", got)
	}
	if got[0].Markdown != "## My title\n\nSample body second line" {
		t.Errorf("Markdown: %q", got[0].Markdown)
	}
}

func TestExtractHyphenatedIdentifier(t *testing.T) {
	doc := testpdf.Document(
		"BT /F1 12 Tf 38 490 Td (Batch: ALPHA-) Tj 0 -16 Td (BETA-205) Tj ET",
		"BT /F1 12 Tf 38 490 Td (Batch: ALPHA-BETA-205) Tj ET",
	)
	pages, err := Extract(t.Context(), doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 {
		t.Fatalf("got %d pages, want 2", len(pages))
	}
	for _, page := range pages {
		const want = "Batch: ALPHA-BETA-205"
		if page.Text != want || page.Markdown != want {
			t.Errorf("page %d: text %q, Markdown %q, want %q", page.Number, page.Text, page.Markdown, want)
		}
	}
}

func TestWrapWithinParagraph(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"Order ALPHA-\nBETA-205", "Order ALPHA-BETA-205"},
		{"item-\n53", "item-53"},
		{"state-of-\nthe-art", "state-of-the-art"},
		{"v2\u2010\nbeta", "v2\u2010beta"},
		{"A\u2011\nB", "A\u2011B"},
		{"auto\u00ad\nmatic", "automatic"},
		{"x -\ny", "x - y"},
		{"normal\nwords", "normal words"},
		{"中\n文", "中文"},
		{"ALPHA-\n\nBETA", "ALPHA-\n\nBETA"},
	} {
		page := layout(tc.raw, nil, "")
		if page.Text != tc.want || page.Markdown != tc.want {
			t.Errorf("layout(%q) = %q, Markdown %q, want %q", tc.raw, page.Text, page.Markdown, tc.want)
		}
	}
}

func TestConcurrentDocuments(t *testing.T) {
	var group sync.WaitGroup
	for i := range 4 {
		group.Go(func() {
			body := fmt.Sprintf("Body number %d", i)
			doc := testpdf.Document("BT /F1 10 Tf 30 770 Td (Title) Tj /F1 24 Tf 0 -45 Td (Title) Tj /F1 16 Tf 0 -42 Td (" +
				body + ") Tj /F1 9 Tf 0 -600 Td (1) Tj ET")
			pages, err := Extract(t.Context(), doc)
			if err != nil || len(pages) != 1 || pages[0].Markdown != "Title\n\n## Title\n\n"+body+"\n\n1" {
				t.Errorf("document %d: %#v, %v", i, pages, err)
			}
		})
	}
	group.Wait()
}

func TestExtractErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		data []byte
		want error
	}{
		{nil, ErrInvalid}, {[]byte("%PDF-1.7\ninvalid"), ErrInvalid}, {testpdf.Document(""), ErrNoText},
	} {
		if _, err := Extract(t.Context(), tc.data); !errors.Is(err, tc.want) {
			t.Errorf("got %v, want %v", err, tc.want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Extract(ctx, testpdf.Document("")); !errors.Is(err, context.Canceled) {
		t.Errorf("expected cancellation, got %v", err)
	}
}

func TestLayoutEscapesLiteralContent(t *testing.T) {
	p := layout("中\n文，\nPDF\n\n# not a heading\n\n<script> {{title}} ![x](file:///private)", nil, "")
	if !strings.HasPrefix(p.Text, "中文，PDF\n\n# not") || strings.Contains(p.Markdown, "\n# ") ||
		strings.Contains(p.Markdown, "<script>") || strings.Contains(p.Markdown, "{{title}}") || strings.Contains(p.Markdown, "![x](") {
		t.Errorf("%#v", p)
	}
}

// Exercise the actual PDF renderer and local OCR protocol without requiring
// any language packs on the test machine.
func TestOCRFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helper requires a POSIX shell")
	}
	dir := t.TempDir()
	const helper = `#!/bin/sh
test "$*" = "stdin stdout -l chi_sim" || exit 1
/bin/cat >/dev/null || exit 1
echo "原文文字"
`
	if err := os.WriteFile(filepath.Join(dir, "tesseract"), []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("MDPRESS_OCR_LANG", "chi_sim")
	const text = "BT /F1 12 Tf 50 700 Td (Hello) Tj ET"
	const scan = "20 100 100 40 re f"
	got, err := Extract(t.Context(), testpdf.Document(text, scan, "", "1 g 20 100 100 40 re f"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].OCR || got[0].Text != "Hello" || !got[1].OCR || got[1].Text != "原文文字" ||
		got[2].Text != "" || got[3].Text != "" {
		t.Fatalf("wrong OCR fallback: %#v", got)
	}
	t.Setenv("MDPRESS_OCR_LANG", "missing")
	got, err = Extract(t.Context(), testpdf.Document(scan, text))
	if err != nil || len(got) != 2 || got[0].Text != "" || got[1].Text != "Hello" {
		t.Fatalf("expected text after failed OCR: %#v, %v", got, err)
	}
	if _, err = Extract(t.Context(), testpdf.Document(scan)); !errors.Is(err, ErrNoText) || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected OCR language diagnostic, got %v", err)
	}
}
