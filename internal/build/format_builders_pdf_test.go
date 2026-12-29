package build

import (
	"bytes"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/theme"
)

func TestUseDefaultPDFTypography(t *testing.T) {
	for _, tt := range []struct {
		name  string
		style config.StyleConfig
		want  bool
	}{
		{"implicit default", config.StyleConfig{}, true},
		{"technical", config.StyleConfig{Theme: "technical"}, true},
		{"elegant", config.StyleConfig{Theme: "elegant"}, true},
		{"minimal", config.StyleConfig{Theme: "minimal"}, false},
		{"custom elegant font", config.StyleConfig{Theme: "elegant", FontFamily: "Georgia, serif"}, false},
		{"custom theme", config.StyleConfig{Theme: "custom.yml"}, false},
		{"custom font", config.StyleConfig{FontFamily: "Georgia, serif"}, false},
		{"custom CSS", config.StyleConfig{CustomCSS: "print.css"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.DefaultConfig()
			cfg.SetBaseDir(t.TempDir())
			cfg.Style = tt.style
			if got := useDefaultPDFTypography(cfg); got != tt.want {
				t.Errorf("useDefaultPDFTypography = %v, want %v", got, tt.want)
			}
		})
	}
	t.Run("project technical override", func(t *testing.T) {
		cfg := config.DefaultConfig()
		cfg.SetBaseDir(t.TempDir())
		dir := filepath.Join(cfg.BaseDir(), "themes")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "technical.yaml"), []byte("name: technical\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if useDefaultPDFTypography(cfg) {
			t.Error("bundled print fonts would override a project theme")
		}
	})
}

// A valid font route and stylesheet are insufficient: Chromium can silently
// print with a fallback when it cannot load or embed a face.
func TestBuildPDFEmbedsDefaultTypography(t *testing.T) {
	if testing.Short() {
		t.Skip("renders a PDF with Chromium; skipped in -short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}
	if _, err := exec.LookPath("pdffonts"); err != nil {
		t.Skip("pdffonts (poppler) is not installed")
	}
	cfg := config.DefaultConfig()
	cfg.Book.Title = "Typography"
	cfg.Book.Language = "zh-Hans"
	cfg.SetBaseDir(t.TempDir())
	thm, err := theme.NewThemeManager().Get(DefaultThemeName)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(cfg.BaseDir(), "typography")
	bc := &buildContext{
		Config: cfg,
		Theme:  thm,
		Logger: slog.Default(),
		PDFParts: &renderer.RenderParts{
			ChaptersHTML: []renderer.ChapterHTML{{
				ID: "test", Title: "第一章 Documentation",
				Content: "<p>中文正文 and <em>English emphasis</em>, <strong>粗体 bold</strong>.</p>" +
					"<table><tr><th>参数 Option</th><td>123</td></tr></table>" +
					"<pre><code>status = 123 // 注释</code></pre>",
			}},
		},
	}
	if err := (&pdfBuilder{}).Build(t.Context(), bc, base); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "pdffonts", base+".pdf").Output() //nolint:gosec // G204: test output path
	if err != nil {
		t.Fatalf("pdffonts: %v", err)
	}
	for _, want := range []string{"MDPressSerifRoman", "MDPressSerifRoman-Bold", "MDPressSerifItalic", "MDPressSans",
		"MDPressSerifSC", "MDPressSerifSC-Bold", "MDPressSansSC"} {
		embedded := false
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 6 {
				continue
			}
			_, name, ok := strings.Cut(fields[0], "+")
			if !ok || !strings.HasPrefix(name, want+"-") && name != want {
				continue
			}
			// The bundled fonts are static, so Chromium embeds them as
			// TrueType; a variable font would print as Type 3 glyphs.
			if kind := strings.Join(fields[1:len(fields)-6], " "); kind != "CID TrueType" {
				t.Errorf("%s is embedded as %q, want CID TrueType", name, kind)
			}
			if fields[len(fields)-5] == "yes" {
				embedded = true
				break
			}
		}
		if !embedded {
			t.Errorf("%s was not embedded in the PDF:\n%s", want, out)
		}
	}
}

// Local documents and missing chapters used to become links to the temporary
// Chromium print server. That server is gone by the time someone reads the PDF.
func TestBuildPDFUnlinksUnresolvedMarkdownLinks(t *testing.T) {
	if testing.Short() {
		t.Skip("renders a PDF with Chromium; skipped in -short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Book.Title = "Links"
	cfg.SetBaseDir(t.TempDir())
	thm, err := theme.NewThemeManager().Get(DefaultThemeName)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(cfg.BaseDir(), "links")
	bc := &buildContext{
		Config: cfg,
		Theme:  thm,
		Logger: slog.Default(),
		PDFParts: &renderer.RenderParts{
			ChaptersHTML: []renderer.ChapterHTML{{
				ID: "one", Title: "One",
				Content: `<p><a href="missing.md" data-mdpress-link="unresolved-markdown">Missing</a> ` +
					`<a href="../reports/roster.csv">Roster</a> ` +
					`<a href="/evidence.pdf#page=2" title="mdpress:source">Evidence</a> ` +
					`<a href="file:///private/report.txt">Original</a> ` +
					`<a href="#reading">Read more</a></p><h2 id="reading">Reading</h2><p>` +
					`<a href="https://example.test/kept">kept</a></p>` +
					`<code><a href="example.pdf">CodeExcerpt</a></code>` +
					`<pre><a href="docs/user.pdf">PreExcerpt</a></pre>` +
					`<svg xmlns="http://www.w3.org/2000/svg" width="320" height="65">` +
					`<a href="report.pdf"><text x="2" y="23">SVGEvidence</text></a>` +
					`<a xlink:href="other.pdf"><text x="2" y="54">SVGOther</text></a></svg>`,
			}},
		},
	}
	if err := (&pdfBuilder{}).Build(t.Context(), bc, base); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(base + ".pdf")
	if err != nil {
		t.Fatal(err)
	}
	for _, local := range []string{
		"127.0.0.1", "missing.md", "roster.csv", "evidence.pdf", "report.txt",
		"example.pdf", "user.pdf", "report.pdf", "other.pdf",
	} {
		if bytes.Contains(data, []byte(local)) {
			t.Errorf("the PDF still refers to %s", local)
		}
	}
	if !bytes.Contains(data, []byte("https://example.test/kept")) {
		t.Error("an ordinary link was dropped")
	}
	if _, err := exec.LookPath("pdftotext"); err == nil {
		content, err := exec.CommandContext(t.Context(), "pdftotext", base+".pdf", "-").Output() //nolint:gosec // test output path
		if err != nil {
			t.Fatal(err)
		}
		for _, label := range []string{"Roster", "Evidence", "Original", "CodeExcerpt", "PreExcerpt", "SVGEvidence", "SVGOther"} {
			if !bytes.Contains(content, []byte(label)) {
				t.Errorf("lost the link text %q", label)
			}
		}
	}
}

// The PDF bookmarks follow the book's outline: a nested chapter sits under
// its parent, and a title that starts a page is not spelled twice.
func TestBuildPDFBookmarksFollowTheOutline(t *testing.T) {
	if testing.Short() {
		t.Skip("renders a PDF with Chromium; skipped in -short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Book.Title = "Bookmarks"
	cfg.SetBaseDir(t.TempDir())
	thm, err := theme.NewThemeManager().Get(DefaultThemeName)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(cfg.BaseDir(), "bookmarks")
	bc := &buildContext{
		Config: cfg,
		Theme:  thm,
		Logger: slog.Default(),
		PDFParts: &renderer.RenderParts{
			ChaptersHTML: []renderer.ChapterHTML{
				{ID: "one", Title: "Alpha", Content: "<p>First.</p>"},
				{ID: "two", Title: "Beta", Content: "<p>Second.</p>"},
				{ID: "two-a", Title: "Gamma", Depth: 1, Content: `<h2 id="delta">Delta</h2><p>Nested.</p>`},
			},
		},
	}
	if err := (&pdfBuilder{}).Build(t.Context(), bc, base); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(base + ".pdf")
	if err != nil {
		t.Fatal(err)
	}
	items := map[string]string{}   // title -> parent object number
	objects := map[string]string{} // object number -> title
	for _, m := range regexp.MustCompile(`(?s)(\d+) 0 obj\s*<<(.*?)>>\s*endobj`).FindAllSubmatch(data, -1) {
		title := regexp.MustCompile(`/Title \(([^)]*)\)`).FindSubmatch(m[2])
		if title == nil {
			continue
		}
		parent := regexp.MustCompile(`/Parent (\d+) 0 R`).FindSubmatch(m[2])
		if parent == nil {
			continue
		}
		items[string(title[1])] = string(parent[1])
		objects[string(m[1])] = string(title[1])
	}
	for _, title := range []string{"Alpha", "Beta", "Gamma", "Delta"} {
		if _, ok := items[title]; !ok {
			t.Errorf("no bookmark titled %q; bookmarks: %v", title, items)
		}
	}
	if got := objects[items["Gamma"]]; got != "Beta" {
		t.Errorf("Gamma is nested under %q, want Beta", got)
	}
	if got := objects[items["Delta"]]; got != "Gamma" {
		t.Errorf("Delta is nested under %q, want Gamma", got)
	}
}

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

	// The first chapter of the quickstart sample, kept in step with the
	// sample by cmd's TestQuickstartSampleMatchesPDFTestdata.
	sample, err := os.ReadFile(filepath.Join("testdata", "quickstart_chapter01.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, source, _ := strings.Cut(string(sample), "\n")
	source += "\n```python\n# ListingStart\n" + strings.Repeat("print(123)\n", 120) + "# ListingEnd\n```\n"
	content, _, err := markdown.NewParser().Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Book.Language = "en-US"
	cfg.Output.Cover = false
	cfg.SetBaseDir(t.TempDir())
	thm, err := theme.NewThemeManager().Get(DefaultThemeName)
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
