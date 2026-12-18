package cmd

import (
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/theme"
)

// TestBuildPDFPaginatesCode checks both the page-boundary example from the
// bundled sample and a listing that needs to flow across multiple pages.
func TestBuildPDFPaginatesCode(t *testing.T) {
	if testing.Short() {
		t.Skip("renders a PDF with Chromium; skipped in -short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext (poppler) is not installed")
	}

	_, source, _ := strings.Cut(generateQuickstartChapter01(), "\n")
	source += "\n```python\n# ListingStart\n" + strings.Repeat("print(123)\n", 120) + "# ListingEnd\n```\n"
	content, _, err := markdown.NewParser().Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Book.Language = "en-US"
	cfg.Output.Cover = false
	cfg.SetBaseDir(t.TempDir())
	thm, err := theme.NewThemeManager().Get(defaultThemeName)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(cfg.BaseDir(), "code-pagination")
	bc := &buildContext{
		Config: cfg,
		Theme:  thm,
		Logger: slog.Default(),
		PDFParts: &renderer.RenderParts{
			ChaptersHTML: []renderer.ChapterHTML{{
				ID: "sample", Title: "Chapter 1: Getting Started", Content: content,
			}},
		},
	}
	if err := (&pdfBuilder{}).Build(t.Context(), bc, base); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "pdftotext", "-layout", base+".pdf", "-").Output() //nolint:gosec // G204: test output path
	if err != nil {
		t.Fatalf("pdftotext: %v", err)
	}

	var exampleStart, exampleEnd, listingStart, listingEnd int
	for i, page := range strings.Split(string(out), "\f") {
		for line := range strings.SplitSeq(page, "\n") {
			switch strings.TrimSpace(line) {
			case "def hello():":
				exampleStart = i + 1
			case "hello()":
				exampleEnd = i + 1
			case "# ListingStart":
				listingStart = i + 1
			case "# ListingEnd":
				listingEnd = i + 1
			}
		}
	}
	if exampleStart == 0 || exampleStart != exampleEnd {
		t.Errorf("short code example starts on page %d and ends on page %d", exampleStart, exampleEnd)
	}
	if listingStart == 0 || listingEnd <= listingStart {
		t.Errorf("long listing should cross a page boundary, starts on page %d and ends on page %d", listingStart, listingEnd)
	}
}
