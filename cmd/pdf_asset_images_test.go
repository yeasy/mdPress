package cmd

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/renderer"
)

// writePDFImageBook writes a book with a PNG shared by two chapters (one of
// them reaching it through ../), a JPEG, a plain SVG and an SVG with CJK
// text.
func writePDFImageBook(t *testing.T) string {
	t.Helper()
	dir := writeImageBook(t)
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for x := range 32 {
		for y := range 24 {
			img.Set(x, y, color.RGBA{R: uint8(x * 8), G: uint8(y * 10), B: 200, A: 255})
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "assets", "photo.jpg"), jpg.String())
	writeTestFile(t, filepath.Join(dir, "assets", "shape.svg"),
		`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="#36c"/></svg>`)
	writeTestFile(t, filepath.Join(dir, "assets", "zh.svg"),
		`<svg xmlns="http://www.w3.org/2000/svg" width="80" height="20"><text x="2" y="15">中文标签</text></svg>`)
	writeTestFile(t, filepath.Join(dir, "one.md"),
		"# One\n\n![pic](assets/pic.png)\n\n![photo](assets/photo.jpg)\n\n![shape](assets/shape.svg)\n\n![zh](assets/zh.svg)\n")
	return dir
}

// The PDF's chapters refer to local images through the PDF generator's asset
// server instead of carrying a base64 copy per reference; the standalone HTML,
// which has no server, still embeds them.
func TestPDFDocumentChaptersServeLocalImages(t *testing.T) {
	dir := writePDFImageBook(t)
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer orchestrator.cleanupPlugins()
	book, err := assembleBook(context.Background(), orchestrator)
	if err != nil {
		t.Fatal(err)
	}

	book.Chapters[0].Content += `<a href="part/two.md">Next</a>`
	htmlParts, pdfParts, err := book.documentParts(t.Context(), cfg, nil, []string{"html", "pdf"}, renderer.RenderParts{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(book.Chapters[0].Content, `href="part/two.md"`) {
		t.Error("document assembly modified the source chapters")
	}
	for _, parts := range []*renderer.RenderParts{htmlParts, pdfParts} {
		if !strings.Contains(parts.ChaptersHTML[0].Content, `href="#`+book.Chapters[1].ID+`"`) {
			t.Error("both formats must resolve links within the book")
		}
	}
	var pdfHTML strings.Builder
	for _, ch := range pdfParts.ChaptersHTML {
		pdfHTML.WriteString(ch.Content)
	}
	got := pdfHTML.String()
	for _, want := range []string{
		`src="` + pdf.AssetURLPrefix + `assets/pic.png"`,
		`src="` + pdf.AssetURLPrefix + `assets/photo.jpg"`,
		`src="` + pdf.AssetURLPrefix + `assets/shape.svg"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("PDF chapters lack %s", want)
		}
	}
	// The second chapter reaches the same file through ../; it is served from
	// the same URL, so Chrome loads it once.
	if n := strings.Count(got, pdf.AssetURLPrefix+"assets/pic.png"); n != 2 {
		t.Errorf("shared image referenced %d times via the asset server, want 2", n)
	}
	if strings.Contains(got, ";base64,") {
		t.Errorf("PDF chapters still embed local images:\n%s", got)
	}
	// A CJK SVG is inlined so its text uses the PDF's CJK font.
	if !strings.Contains(got, "<svg") || !strings.Contains(got, "中文标签") {
		t.Errorf("CJK SVG should be inlined into the PDF chapters:\n%s", got)
	}

	var standalone strings.Builder
	for _, ch := range htmlParts.ChaptersHTML {
		standalone.WriteString(ch.Content)
	}
	if strings.Contains(standalone.String(), pdf.AssetURLPrefix) {
		t.Error("the standalone HTML must not refer to the PDF generator's server")
	}
	if n := strings.Count(standalone.String(), "data:image/"); n < 4 {
		t.Errorf("standalone HTML embeds %d images, want at least 4", n)
	}
}

// End to end: a PDF built with local PNG, JPEG and SVG images actually
// contains them. Chrome would print an empty box for an image URL the
// generator did not serve.
func TestBuildPDFRendersLocalImages(t *testing.T) {
	if testing.Short() {
		t.Skip("renders a PDF with Chromium; skipped in -short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}
	dir := writePDFImageBook(t)
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	quiet = true
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"pdf"}, out, "", logger); err != nil {
		if strings.Contains(err.Error(), "Chrome") || strings.Contains(err.Error(), "Chromium") {
			t.Skipf("Chrome could not start: %v", err)
		}
		t.Fatalf("build: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "out", "Pictures.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	// The PNG (2x2) and the JPEG (32x24) are raster images, so each must be
	// an image XObject of its own size. An image Chrome could not load is
	// printed as a 14x16 "broken image" icon, which is an image too, so the
	// sizes are what tell the two apart.
	sizes := map[string]bool{}
	for _, m := range pdfImageSizePattern.FindAllSubmatch(data, -1) {
		sizes[string(m[1])+"x"+string(m[2])] = true
	}
	for _, want := range []string{"2x2", "32x24"} {
		if !sizes[want] {
			t.Errorf("PDF has no %s image (images found: %v)", want, sizes)
		}
	}
}

// pdfImageSizePattern matches the size of an image XObject in the PDFs
// Chrome writes (uncompressed object dictionaries).
var pdfImageSizePattern = regexp.MustCompile(`/Subtype /Image\s*/Width (\d+)\s*/Height (\d+)`)

func TestPDFReadmeCoverPrecedence(t *testing.T) {
	dir := writeImageBook(t)
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const original = `<p><a href="https://example.org/"><img src="assets/pic.png" alt="Pictures cover"></a></p>`
	book := builtBook{
		ChapterFiles: []string{"README.md"},
		Chapters:     []renderer.ChapterHTML{{Content: original}},
	}
	const fallback = "Generated cover"
	for _, tc := range []struct {
		name     string
		cover    config.CoverMeta
		disabled bool
		rendered string
	}{
		{"default", config.CoverMeta{}, false, fallback},
		{"background", config.CoverMeta{Background: "#fff"}, false, fallback},
		{"artwork", config.CoverMeta{Image: "assets/custom.jpg"}, false, fallback},
		{"disabled", config.CoverMeta{}, true, ""},
		{"plugin", config.CoverMeta{}, false, "Custom cover"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.Output.Cover = !tc.disabled
			cfg.Book.Cover = tc.cover
			html, print, err := book.documentParts(t.Context(), cfg, nil, []string{"html", "pdf"}, renderer.RenderParts{CoverHTML: tc.rendered})
			if err != nil {
				t.Fatal(err)
			}
			before := print.ChaptersHTML[0].Content
			book.applyPDFCover(cfg, print, fallback)
			if html.CoverHTML != tc.rendered || !strings.Contains(html.ChaptersHTML[0].Content, "data:image/png") || book.Chapters[0].Content != original {
				t.Fatal("cover promotion modified the shared chapters or standalone HTML")
			}
			if tc.name == "default" {
				if !strings.Contains(print.CoverHTML, pdf.AssetURLPrefix+"assets/pic.png") || print.ChaptersHTML[0].Content != "" {
					t.Errorf("missing cover or duplicate image: %+v", print)
				}
			} else if print.CoverHTML != tc.rendered || print.ChaptersHTML[0].Content != before {
				t.Error("explicit presentation was overwritten")
			}
		})
	}
}
