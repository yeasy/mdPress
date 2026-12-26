package build

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/crossref"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/internal/toc"
	"github.com/yeasy/mdpress/internal/typst"
	"github.com/yeasy/mdpress/pkg/utils"
)

const (
	// Default PDF generation timeout when not configured.
	defaultPDFTimeout = 2 * time.Minute
	// Default Typst PDF generation timeout when not configured.
	defaultTypstTimeout = 2 * time.Minute
)

// buildContext carries all data needed by format builders.
type buildContext struct {
	Config *config.BookConfig
	Theme  *theme.Theme
	// SinglePageParts is the single self-contained document the standalone
	// HTML is rendered from, with images embedded. It is nil when html was
	// not requested.
	SinglePageParts *renderer.RenderParts
	// PDFParts is the single document the PDF is rendered from. Its local
	// images are pdf.AssetURLPrefix URLs that the PDF generator serves from
	// the book root rather than embedded copies. It is nil when pdf was not
	// requested.
	PDFParts *renderer.RenderParts
	// ChaptersHTML, ChapterFiles and ChapterMarkdown are aligned by index.
	// Local images in ChaptersHTML are file references.
	ChaptersHTML    []renderer.ChapterHTML
	ChapterFiles    []string
	ChapterMarkdown []string
	// References is the cross-reference index the chapters' HTML was
	// resolved with; nil when there is none.
	References *crossref.Resolver
	CustomCSS  string
	// SiteDir is the directory the "site" format writes into. When empty the
	// site builder falls back to "<baseName>_site" (used for multi-language
	// builds, where each language needs a distinct directory). Single-language
	// builds set this to "_book" (matching `mdpress serve`) or to an explicit
	// --output directory.
	SiteDir string
	// SharesOutputDir reports whether another format writes files into the
	// directory the site is generated in. It decides whether the site may be
	// swapped in as a whole directory (which removes pages deleted since the
	// last build) or has to be written in place (which cannot, but leaves a
	// sibling format's files alone).
	SharesOutputDir bool
	ReadingPreview  bool
	// Provisional marks a reading preview another build may improve on.
	Provisional bool
	// Trust is what the book may run or render; see TrustPolicy.
	Trust  TrustPolicy
	Logger *slog.Logger
	// PDFBrowser, when set, is a running Chrome shared by every PDF of the
	// build (see startSharedPDFBrowser). Nil starts one per PDF.
	PDFBrowser *pdf.Browser
	// pages is what a running preview knows about this site; see PreviewMemory.
	pages *output.PageMemory
	// AfterRender, when set, runs the after_render plugin phase on a
	// single-document format's complete HTML and returns what to write.
	AfterRender func(format, document string) string
}

// formatBuilder generates output in a specific format.
type formatBuilder interface {
	// Name returns the format name (e.g. "pdf", "html", "site", "epub").
	Name() string
	// Build generates the output file(s) at the given base path.
	Build(ctx context.Context, bc *buildContext, baseName string) error
}

// formatBuilderRegistry manages registered format builders.
type formatBuilderRegistry struct {
	builders map[string]formatBuilder
}

// newFormatBuilderRegistry creates a registry pre-populated with all built-in formats.
func newFormatBuilderRegistry() *formatBuilderRegistry {
	r := &formatBuilderRegistry{
		builders: make(map[string]formatBuilder),
	}
	r.Register(&pdfBuilder{})
	r.Register(&typstBuilder{})
	r.Register(&htmlBuilder{})
	r.Register(&siteBuilder{})
	r.Register(&epubBuilder{})
	return r
}

// Register adds a format builder.
func (r *formatBuilderRegistry) Register(b formatBuilder) {
	r.builders[b.Name()] = b
}

// Get returns a builder by format name, or nil if not found.
func (r *formatBuilderRegistry) Get(name string) formatBuilder {
	return r.builders[name]
}

// ---- PDF ----

// pdfBuilder generates PDF output via Chromium.
type pdfBuilder struct{}

func (b *pdfBuilder) Name() string { return "pdf" }

func (b *pdfBuilder) Build(ctx context.Context, bc *buildContext, baseName string) error {
	htmlRenderer, err := renderer.NewHTMLRenderer(bc.Config, bc.Theme)
	if err != nil {
		return fmt.Errorf("failed to create HTML renderer: %w", err)
	}
	parts := bc.PDFParts
	bookFonts := parts != nil && useDefaultPDFTypography(bc.Config)
	if bookFonts {
		// Keep the shared render parts intact for other formats.
		pdfParts := *parts
		pdfParts.CustomCSS = pdf.BookFontCSS() + pdfParts.CustomCSS
		parts = &pdfParts
	}
	fullHTML, err := htmlRenderer.Render(parts)
	if err != nil {
		return fmt.Errorf("failed to assemble HTML: %w", err)
	}
	fullHTML = bc.afterRender(b.Name(), fullHTML)
	// Chrome's PrintToPDF does not trigger lazy loading for off-screen images,
	// so strip loading="lazy" to ensure all images render in the PDF.
	fullHTML = strings.ReplaceAll(fullHTML, " loading=\"lazy\"", "")
	// A link to a Markdown file outside the build has nowhere to go in a PDF;
	// left alone it pointed at the local print server. Keep its text.
	fullHTML = linkrewrite.UnlinkUnresolved(fullHTML)
	outputPath := formatOutputPath(b.Name(), baseName, bc.SiteDir)
	if err := utils.EnsureDir(filepath.Dir(outputPath)); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}
	bc.Logger.Info("Generating PDF", slog.String("output", outputPath))

	if !bookFonts {
		pdf.WarnIfCJKFontsMissing(fullHTML, bc.Logger)
	}

	pageDims := utils.GetPageDimensions(bc.Config.Style.PageSize)
	pageWidth, pageHeight := pageDims.Width, pageDims.Height
	pdfTimeout := time.Duration(bc.Config.Output.PDFTimeout) * time.Second
	if pdfTimeout <= 0 {
		pdfTimeout = defaultPDFTimeout
	}

	headerTmpl, footerTmpl := pdfHeaderFooterTemplates(bc.Config)

	// A printed table of contents may only cite page numbers the reader can
	// actually turn to. With output.footer:false (and no {page} in the header)
	// no sheet carries a folio, yet the contents still read "Deep Dive .... 10"
	// — a number that appears nowhere in the document. Drop the page-number
	// slots so the two halves of the feature agree; internal/pdf then also
	// skips its numbering print pass, which halves the render.
	if !pdfPrintsPageNumbers(headerTmpl, footerTmpl) {
		fullHTML = stripTOCPageSlots(fullHTML)
	}

	// Prepare margin options from config, with fallback defaults
	marginOpts := []pdf.GeneratorOption{
		pdf.WithTimeout(pdfTimeout),
		pdf.WithPageSize(pageWidth, pageHeight),
		pdf.WithPrintBackground(true),
		pdf.WithMetadata(pdfDocumentMetadata(bc.Config)),
		pdf.WithTOCSource(bc.Config.BaseDir(), bc.Config.Book.Language, bc.ChapterFiles),
		// Local images are served from their root (see PDFParts).
		pdf.WithAssetRoot(imageRoot(bc.Config)),
	}
	if bookFonts {
		marginOpts = append(marginOpts, pdf.WithBookFonts())
	}
	// A remote book is not the user's: its HTML must not reach loopback,
	// intranet or cloud-metadata URLs from the print tab.
	if !bc.Trust.Local {
		marginOpts = append(marginOpts, pdf.WithNetworkIsolation())
	}
	if headerTmpl != "" {
		marginOpts = append(marginOpts, pdf.WithHeaderTemplate(headerTmpl))
	}
	if footerTmpl != "" {
		marginOpts = append(marginOpts, pdf.WithFooterTemplate(footerTmpl))
	}
	// A cover bleeds to the edge of the sheet, so a header or footer printed on
	// page one lands on top of the artwork. Chrome cannot be told to skip a
	// page, so the generator removes them from the cover once the file exists.
	marginOpts = append(marginOpts, pdf.WithCoverPage(parts.CoverHTML != ""))

	// Add custom margins if provided in config, otherwise use defaults
	if bc.Config.Output.MarginLeft != "" || bc.Config.Output.MarginRight != "" ||
		bc.Config.Output.MarginTop != "" || bc.Config.Output.MarginBottom != "" {
		marginOpts = append(marginOpts, pdf.WithMarginStrings(
			bc.Config.Output.MarginLeft,
			bc.Config.Output.MarginRight,
			bc.Config.Output.MarginTop,
			bc.Config.Output.MarginBottom,
		))
	} else {
		// Default margins: 0 on the sides, with space reserved at the top and
		// bottom only where a header or footer is actually rendered.
		const headerFooterMarginMM = 10
		topMargin, bottomMargin := 0.0, 0.0
		if headerTmpl != "" {
			topMargin = headerFooterMarginMM
		}
		if footerTmpl != "" {
			bottomMargin = headerFooterMarginMM
		}
		marginOpts = append(marginOpts, pdf.WithMargins(0, 0, topMargin, bottomMargin))
	}

	// Always pass the document outline option so that generate_bookmarks: false
	// actually disables bookmarks (the generator defaults to true).
	marginOpts = append(marginOpts, pdf.WithDocumentOutline(bc.Config.Output.GenerateBookmarks))

	// tagged_pdf: false trades accessibility metadata for noticeably smaller
	// files; unset keeps the accessible default.
	taggedPDF := bc.Config.Output.TaggedPDF == nil || *bc.Config.Output.TaggedPDF
	marginOpts = append(marginOpts, pdf.WithTaggedPDF(taggedPDF))

	if bc.PDFBrowser != nil {
		bc.Logger.Debug("printing PDF in the shared Chrome")
		marginOpts = append(marginOpts, pdf.WithBrowser(bc.PDFBrowser))
	}

	pdfGen := pdf.NewGenerator(marginOpts...)
	if err := pdfGen.Generate(ctx, fullHTML, outputPath); err != nil {
		return fmt.Errorf("failed to generate PDF: %w", err)
	}
	bc.Logger.Info("Output ready", slog.String("format", "PDF"), slog.String("path", outputPath))
	return nil
}

// useDefaultPDFTypography limits bundled type to the two built-in serif
// print designs. Author fonts, stylesheets and project themes take priority.
func useDefaultPDFTypography(cfg *config.BookConfig) bool {
	style := cfg.Style
	return (style.Theme == "" || style.Theme == DefaultThemeName || style.Theme == "elegant") &&
		style.FontFamily == "" && style.CustomCSS == "" && CustomThemePath(cfg) == ""
}

// rasterizeEPUBCover draws the default ePub cover; a variable so tests can
// replace Chrome.
var rasterizeEPUBCover = pdf.RasterizeSVG

// startPDFBrowser starts Chrome; a variable so tests can observe it.
var startPDFBrowser = pdf.StartBrowser

// startSharedPDFBrowser starts one Chrome for a build that prints n PDFs, so
// it is paid for once instead of n times (about a second and a few hundred
// MB each). It returns nil when one PDF or none is printed, or when Chrome
// cannot be started: each PDF then starts its own browser as usual, and that
// is where a missing or broken Chrome is reported. The caller must Close a
// non-nil result.
func startSharedPDFBrowser(ctx context.Context, n int, logger *slog.Logger) *pdf.Browser {
	if n < 2 {
		return nil
	}
	b, err := startPDFBrowser(ctx, defaultPDFTimeout)
	if err != nil {
		logger.Debug("could not start a shared Chrome; each PDF starts its own", slog.Any("error", err))
		return nil
	}
	return b
}

// pdfDocumentMetadata maps book metadata onto the PDF /Info dictionary.
// Chrome fills that dictionary in with the headless browser's user agent and
// nothing else, so a PDF opened in a library or a document manager shows no
// author and claims to have been written by HeadlessChrome.
func pdfDocumentMetadata(cfg *config.BookConfig) pdf.DocumentMetadata {
	title := cfg.Book.Title
	if cfg.Book.Subtitle != "" && title != "" {
		title += ": " + cfg.Book.Subtitle
	}
	return pdf.DocumentMetadata{
		Title:   title,
		Author:  cfg.Book.Author,
		Subject: cfg.Book.Description,
		Creator: "mdPress " + Version,
	}
}

// pdfPageNumberSpan is the markup Chrome replaces with the current page number
// when it renders a print header/footer template.
const pdfPageNumberSpan = `<span class='pageNumber'></span>`

// pdfTotalPagesSpan is the markup Chrome replaces with the page count.
const pdfTotalPagesSpan = `<span class='totalPages'></span>`

// defaultPDFFooterTemplate is the out-of-the-box PDF footer: a centered page
// number in subtle small print.
const defaultPDFFooterTemplate = `<div style='width:100%;text-align:center;font-size:11px;color:#52606d;font-family:-apple-system,Arial,sans-serif;'>` + pdfPageNumberSpan + `</div>`

// pdfHeaderFooterTemplates derives the Chrome print header/footer templates
// from the book configuration. The output.header/output.footer booleans act
// as on/off switches; style.header/style.footer customize the content (with
// {page}/{title} token expansion). The default chapter headers use CSS page
// margins, so Chrome only supplies the centered page number by default.
func pdfHeaderFooterTemplates(cfg *config.BookConfig) (headerTmpl, footerTmpl string) {
	if cfg.Output.Footer {
		if isCustomHeaderFooterStyle(cfg.Style.Footer) {
			footerTmpl = renderPDFHeaderFooter(cfg.Style.Footer, cfg.Book)
		}
		if footerTmpl == "" {
			footerTmpl = defaultPDFFooterTemplate
		}
	}
	if cfg.Output.Header {
		// Leave the header template empty for the renderer’s chapter headers.
		if isCustomHeaderFooterStyle(cfg.Style.Header) {
			headerTmpl = renderPDFHeaderFooter(cfg.Style.Header, cfg.Book)
		}
	}
	return headerTmpl, footerTmpl
}

// pdfPrintsPageNumbers reports whether any sheet of the printed document will
// carry a page number, i.e. whether a rendered header or footer expands
// Chrome's page-number placeholder.
func pdfPrintsPageNumbers(headerTmpl, footerTmpl string) bool {
	return strings.Contains(headerTmpl, pdfPageNumberSpan) ||
		strings.Contains(footerTmpl, pdfPageNumberSpan)
}

// tocPageSlotAttrPattern matches the attribute that marks a table-of-contents
// page-number slot, e.g. ` data-toc-page="deep-dive"`.
var tocPageSlotAttrPattern = regexp.MustCompile(`\s` + regexp.QuoteMeta(toc.PageSlotAttr) + `="[^"]*"`)

// stripTOCPageSlots removes the page-number slot markers from the document.
// internal/pdf keys its second print pass off their presence, so dropping them
// leaves every slot empty — and the TOC stylesheet already renders an entry
// with an empty slot without a dot leader, so it reads as a plain list.
func stripTOCPageSlots(htmlContent string) string {
	return tocPageSlotAttrPattern.ReplaceAllString(htmlContent, "")
}

// isCustomHeaderFooterStyle reports whether the user configured a
// header/footer style.
//
// This used to also require the value to differ from the built-in default —
// and the manual's example was that default, so a reader who copied it got no
// header and nothing to explain why.
func isCustomHeaderFooterStyle(s config.HeaderFooterStyle) bool {
	return s != (config.HeaderFooterStyle{})
}

// renderPDFHeaderFooter builds a Chrome print template with left/center/right
// cells from a configured header/footer style. Returns "" when every cell
// expands to nothing.
func renderPDFHeaderFooter(parts config.HeaderFooterStyle, book config.BookMeta) string {
	left := expandPDFTemplateTokens(parts.Left, book)
	center := expandPDFTemplateTokens(parts.Center, book)
	right := expandPDFTemplateTokens(parts.Right, book)
	if left == "" && center == "" && right == "" {
		return ""
	}
	return "<div style='width:100%;font-size:9px;color:#9aa5b1;font-family:-apple-system,Arial,sans-serif;display:flex;justify-content:space-between;padding:0 10mm;'>" +
		"<span style='flex:1;text-align:left;'>" + left + "</span>" +
		"<span style='flex:1;text-align:center;'>" + center + "</span>" +
		"<span style='flex:1;text-align:right;'>" + right + "</span>" +
		"</div>"
}

// expandPDFTemplateTokens HTML-escapes user text and expands the supported
// placeholder tokens into Chrome print-template markup. Both the documented
// {page}/{pages}/{title} tokens and the legacy Go-template-style tokens used
// by scaffolded configs ({{.PageNum}}, {{.Book.Title}}, ...) are supported.
// {{.Chapter.Title}} has no Chrome equivalent and expands to nothing.
func expandPDFTemplateTokens(text string, book config.BookMeta) string {
	if text == "" {
		return ""
	}
	const pageSpan = pdfPageNumberSpan
	const totalPagesSpan = pdfTotalPagesSpan
	escapedTitle := html.EscapeString(book.Title)
	escapedAuthor := html.EscapeString(book.Author)
	replacer := strings.NewReplacer(
		"{page}", pageSpan,
		"{pages}", totalPagesSpan,
		"{title}", escapedTitle,
		"{author}", escapedAuthor,
		"{{.PageNum}}", pageSpan,
		"{{.TotalPages}}", totalPagesSpan,
		"{{.Book.Title}}", escapedTitle,
		"{{.Book.Author}}", escapedAuthor,
		"{{.Chapter.Title}}", "",
	)
	expanded := replacer.Replace(html.EscapeString(text))
	// A token with no Chrome equivalent must not be printed onto the paper.
	// Chrome escapes nothing here, so an unexpanded "{{.Whatever}}" would
	// appear verbatim in the running head of every page.
	return stripUnexpandedTokens(expanded)
}

// unexpandedTokenPattern matches a leftover Go-template-style token.
var unexpandedTokenPattern = regexp.MustCompile(`\{\{[^}]*\}\}`)

// stripUnexpandedTokens removes tokens mdpress does not understand, warning
// once per token so the author learns which one was dropped.
func stripUnexpandedTokens(s string) string {
	return unexpandedTokenPattern.ReplaceAllStringFunc(s, func(token string) string {
		slog.Warn("unsupported header/footer token removed",
			slog.String("token", token),
			slog.String("supported", "{page} {pages} {title} {author}"))
		return ""
	})
}

// afterRender lets plugins see and replace a single-document format's HTML.
func (bc *buildContext) afterRender(format, document string) string {
	if bc.AfterRender == nil {
		return document
	}
	return bc.AfterRender(format, document)
}

// ---- HTML ----

// htmlBuilder generates a self-contained single-page HTML document.
type htmlBuilder struct{}

func (b *htmlBuilder) Name() string { return "html" }

func (b *htmlBuilder) Build(ctx context.Context, bc *buildContext, baseName string) error {
	outputPath := formatOutputPath(b.Name(), baseName, bc.SiteDir)
	bc.Logger.Info("Generating standalone HTML", slog.String("output", outputPath))

	standaloneHTML, err := renderStandaloneHTML(bc.Config, bc.Theme, bc.SinglePageParts, bc.ChapterFiles)
	if err != nil {
		return fmt.Errorf("failed to generate standalone HTML: %w", err)
	}
	standaloneHTML = bc.afterRender(b.Name(), standaloneHTML)
	if err := utils.EnsureDir(filepath.Dir(outputPath)); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}
	// Atomic write so a failed write never truncates a previously good HTML file.
	if err := utils.WriteFileAtomic(outputPath, []byte(standaloneHTML), 0o644); err != nil {
		return fmt.Errorf("failed to write HTML file: %w", err)
	}
	bc.Logger.Info("Output ready", slog.String("format", "HTML"), slog.String("path", outputPath))
	return nil
}

// Both the CLI and the preview's HTML download embed the same attachments.
// This belongs to the HTML builder: an attachment too large to embed must
// not prevent a concurrently requested site from publishing it.
func renderStandaloneHTML(cfg *config.BookConfig, thm *theme.Theme, parts *renderer.RenderParts, files []string) (string, error) {
	standalone, err := renderer.NewStandaloneHTMLRenderer(cfg, thm)
	if err != nil {
		return "", err
	}
	if parts == nil {
		return standalone.Render(parts)
	}
	out := *parts
	out.ChaptersHTML = slices.Clone(parts.ChaptersHTML)
	for i, file := range files {
		if i >= len(out.ChaptersHTML) || file == "" {
			continue
		}
		ch := &out.ChaptersHTML[i]
		ch.Content, err = attachment.Rewrite(ch.Content, cfg.BaseDir(), filepath.Dir(file), "html", attachment.Inline)
		if err != nil {
			return "", fmt.Errorf("%s: %w", file, err)
		}
	}
	return standalone.Render(&out)
}

// ---- Site ----

// siteBuilder generates a multi-page HTML site.
type siteBuilder struct{}

func (b *siteBuilder) Name() string { return "site" }

func (b *siteBuilder) Build(ctx context.Context, bc *buildContext, baseName string) error {
	outputDir := filepath.Dir(formatOutputPath(b.Name(), baseName, bc.SiteDir))
	bc.Logger.Info("Generating HTML site", slog.String("output", outputDir))

	// Migration hint: the default site directory moved from "<name>_site" to
	// "_book" in v0.7.13. Surface the old location so stale deploys pointing
	// at it do not go unnoticed.
	if filepath.Base(outputDir) == "_book" {
		if info, err := os.Stat(baseName + "_site"); err == nil && info.IsDir() {
			bc.Logger.Info("site output moved to _book/ in v0.7.13; the legacy directory is no longer updated and can be removed",
				slog.String("legacy", baseName+"_site"),
				slog.String("current", outputDir))
		}
	}

	shared := bc.SharesOutputDir && filepath.Clean(outputDir) == filepath.Dir(baseName)
	generate := func(dir string) error {
		_, err := generateBookSite(bc.Config, bc.Theme, bc.CustomCSS, dir, bc.ChaptersHTML, bc.ChapterFiles, bc.ChapterMarkdown,
			siteOutputMode{sharedOutputDir: shared, readingPreview: bc.ReadingPreview, provisional: bc.Provisional, readingFile: bc.Config.IsFilePreview(), pages: bc.pages})
		return err
	}

	// When the site shares its directory with other output files (an explicit
	// "--output <dir>" that a sibling format also writes into), swapping the
	// whole directory would take that format's files with it, so generate in
	// place. Sharing is what makes this necessary, not the explicit --output:
	// applying it whenever the paths coincided meant `build --format site -o
	// dist` -- where nothing else writes to dist -- never replaced the
	// directory, so a chapter deleted from book.yaml kept its published page
	// at the old URL indefinitely.
	if shared {
		if err := generate(outputDir); err != nil {
			return fmt.Errorf("failed to generate HTML site: %w", err)
		}
		bc.Logger.Info("Output ready", slog.String("format", "site"), slog.String("path", outputDir))
		return nil
	}

	// Build into a temp dir next to the target, then swap it in
	// (mirroring `mdpress serve`), so the target never holds a half-written
	// site and stale pages from previous builds are removed.
	if err := utils.EnsureDir(filepath.Dir(outputDir)); err != nil {
		return fmt.Errorf("failed to create site output parent directory: %w", err)
	}
	staging, err := NewSiteStaging(filepath.Dir(outputDir), "mdpress-site-*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temporary site directory: %w", err)
	}
	if err := generate(staging.Site); err != nil {
		staging.Discard(bc.Logger)
		return fmt.Errorf("failed to generate HTML site: %w", err)
	}
	keepOthers, err := PlanSiteOutput(outputDir, bc.Config)
	if err != nil {
		staging.Discard(bc.Logger)
		return err
	}
	if keepOthers {
		bc.Logger.Info("Overwriting the previous site; other files in the directory are kept", slog.String("output", outputDir))
	}
	if err := swapSiteDir(staging, outputDir, keepOthers, bc.Logger); err != nil {
		// Rename can fail across devices; fall back to building in place.
		bc.Logger.Debug("site swap failed, rebuilding in place", slog.Any("error", err))
		if genErr := generate(outputDir); genErr != nil {
			return fmt.Errorf("failed to generate HTML site: %w", genErr)
		}
	}
	bc.Logger.Info("Output ready", slog.String("format", "site"), slog.String("path", outputDir))
	return nil
}

// A directory swap discards every old file. Common names such as index.html
// alone cannot tell us whether the directory belongs exclusively to mdPress.
func ensureReplaceableSiteDir(dir string, cfg *config.BookConfig) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat site output directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("site output path %s is a file or symbolic link; choose a different --output directory", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read site output directory: %w", err)
	}
	if len(entries) == 0 {
		return nil
	}
	home := sitePagePrefix(filepath.Join(dir, "index.html"), 64<<10)
	owned := dedicatedSite(dir, home) || (cfg.LangsFile != "" && dedicatedMultilingualSite(dir, cfg, home))
	if owned && !hasBookExports(dir, cfg.BaseDir(), entries) && !languagesHaveExports(dir, cfg) {
		return nil
	}
	return &siteDirInUseError{dir: dir}
}

// siteDirInUseError refuses a whole-directory swap because dir holds files
// the new site would not write back.
type siteDirInUseError struct{ dir string }

func (e *siteDirInUseError) Error() string {
	return fmt.Sprintf("refusing to replace %s: this directory may contain other files or exports; choose an empty --output directory for the site", e.dir)
}

// PlanSiteOutput says how a new site reaches dir. A directory mdPress wrote a
// site into before is overwritten even when it also holds other files, such
// as a downloaded PDF or an HTML export saved as index.html: each top-level
// entry the new site writes replaces the old one, and every other entry is
// kept (keepOthers). Only a directory with no trace of an mdPress site is
// refused, so a mistyped --output cannot overwrite someone's own index.html.
func PlanSiteOutput(dir string, cfg *config.BookConfig) (keepOthers bool, err error) {
	if err := checkSiteSources(dir, cfg); err != nil {
		return false, err
	}
	err = ensureReplaceableSiteDir(dir, cfg)
	if err == nil {
		return false, nil
	}
	var inUse *siteDirInUseError
	if errors.As(err, &inUse) && previousSite(dir) {
		return true, nil
	}
	return false, err
}

// previousSite reports whether an mdPress site was written into dir: every
// site writes its generator mark into 404.html and index.html, and an export
// saved over index.html leaves 404.html behind.
func previousSite(dir string) bool {
	for _, name := range []string{"404.html", "index.html"} {
		head, _, _ := strings.Cut(sitePagePrefix(filepath.Join(dir, name), 64<<10), "</head>")
		if strings.Contains(head, siteGenerator) {
			return true
		}
	}
	return false
}

const siteGenerator = `<meta name="generator" content="mdPress">`

// In-place builds also write index.html. Check all destinations before the
// first language or a sibling file format can publish anything.
func checkExistingHome(path string, markers ...string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if slices.Contains(markers, siteGenerator) && previousSite(filepath.Dir(path)) {
		return nil
	}
	home := sitePagePrefix(path, 64<<10)
	if !slices.ContainsFunc(markers, func(marker string) bool { return strings.Contains(home, marker) }) {
		return fmt.Errorf("refusing to replace %s: choose a separate --output directory for this site", path)
	}
	return nil
}

func dedicatedSite(dir, home string) bool {
	head, _, _ := strings.Cut(home, "</head>")
	if !strings.Contains(head, siteGenerator) || strings.Contains(head, " data-mdpress-shared>") {
		return false
	}
	index, err := os.Lstat(filepath.Join(dir, "search-index.json"))
	return err == nil && index.Mode().IsRegular()
}

// Other exports can arrive after the site was built or under a different
// book title. Files supplied by static/ are copied back by site generation.
func hasBookExports(dir, source string, entries []os.DirEntry) bool {
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || name == "index.html" || name == "404.html" || name == "standalone.html" {
			continue
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".html":
			// Only sample the header. The standalone template puts the author
			// directly after the viewport, ahead of even a long book description.
			if !strings.Contains(sitePagePrefix(filepath.Join(dir, name), 512), `  <meta name="author" content="`) {
				continue
			}
		case ".epub", ".pdf":
		default:
			continue
		}
		if src, err := os.Lstat(filepath.Join(source, "static", name)); err == nil && src.Mode().IsRegular() {
			continue
		}
		return true
	}
	return false
}

// languagesHaveExports looks for exports in the folders that a language
// published at the root has below its own site.
func languagesHaveExports(dir string, cfg *config.BookConfig) bool {
	if cfg.LangsFile == "" {
		return false
	}
	langs, langErr, err := projectLanguages(cfg)
	if langErr != nil || err != nil || !i18n.PublishesRoot(langs) {
		return false
	}
	return slices.ContainsFunc(langs, func(lang i18n.LangDef) bool {
		if lang.PublishedAt() == i18n.RootDir {
			return false
		}
		site := filepath.Join(dir, filepath.FromSlash(lang.PublishedAt()))
		entries, err := os.ReadDir(site)
		return err == nil && hasBookExports(site, filepath.Join(cfg.BaseDir(), filepath.FromSlash(lang.Dir)), entries)
	})
}

func sitePagePrefix(path string, limit int64) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close() //nolint:errcheck
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return ""
	}
	return string(data)
}

// SiteStaging is the scratch area one site build stages into, created next to
// the target directory. Site holds the freshly generated pages that the swap
// renames into place; Root also ends up holding the previous site while the
// swap runs.
//
// Both live under a single mdpress-owned Root on purpose. The swap used to
// park the previous site at "<outputDir>.old", a sibling name that belongs to
// the user — it is exactly what people call a hand-made backup of the last
// release — and mdpress RemoveAll'd it before every swap, so
// `build --format site -o ~/Sites/book` destroyed ~/Sites/book.old and still
// reported success. Everything the swap deletes it now created itself.
type SiteStaging struct {
	Root string
	Site string
}

// NewSiteStaging creates the staging area for one site build. pattern names
// Root and must stay in sync with the serve file watcher's ignore rules, which
// match on the directory name.
//
// os.MkdirTemp always creates 0700 directories. That is right for Root, which
// is pure scratch, but wrong for Site: after the rename Site *is* the site
// root, and a 0700 site root is unreadable to the web server user
// (nginx/httpd → 403) and is preserved by rsync -a, docker COPY and CI
// artifact upload. Everything generated inside it is already world-readable,
// so make the root match.
func NewSiteStaging(parent, pattern string) (*SiteStaging, error) {
	root, err := os.MkdirTemp(parent, pattern)
	if err != nil {
		return nil, err
	}
	site := filepath.Join(root, "site")
	if err := os.Mkdir(site, 0o755); err != nil { //nolint:gosec // G301: a published site root must be world-readable
		if rmErr := os.RemoveAll(root); rmErr != nil {
			return nil, fmt.Errorf("create staging site dir: %w (cleanup also failed: %v)", err, rmErr)
		}
		return nil, fmt.Errorf("create staging site dir: %w", err)
	}
	// Mkdir applies the process umask, which on many CI images is 0022 but on
	// developer machines can be 0077.
	if err := os.Chmod(site, 0o755); err != nil { //nolint:gosec // G302: a published site root must be world-readable
		if rmErr := os.RemoveAll(root); rmErr != nil {
			return nil, fmt.Errorf("chmod staging site dir: %w (cleanup also failed: %v)", err, rmErr)
		}
		return nil, fmt.Errorf("chmod staging site dir: %w", err)
	}
	return &SiteStaging{Root: root, Site: site}, nil
}

// Discard removes the whole staging area, including any previous site parked
// inside it.
func (s *SiteStaging) Discard(logger *slog.Logger) {
	if err := os.RemoveAll(s.Root); err != nil {
		logger.Debug("failed to remove site staging directory", slog.String("dir", s.Root), slog.Any("error", err))
	}
}

// swapSiteDir replaces outputDir with the freshly staged site: the
// previous output is parked inside the staging area, the fresh build is
// renamed in, and the staging area is removed. On failure the previous output
// is restored and an error is returned.
//
// The staging area is always discarded, so a caller that gets an error back
// must rebuild in place rather than retry the swap.
func swapSiteDir(staging *SiteStaging, outputDir string, keepOthers bool, logger *slog.Logger) error {
	defer staging.Discard(logger)
	if keepOthers {
		return staging.Overlay(outputDir)
	}
	return staging.Install(outputDir, logger)
}

// Overlay moves each top-level entry of the new site into outputDir, parking
// the entry it replaces inside the staging area, and leaves every other entry
// of outputDir alone.
func (staging *SiteStaging) Overlay(outputDir string) error {
	if err := output.KeepSiteCopies(outputDir, staging.Site); err != nil {
		return err
	}
	entries, err := os.ReadDir(staging.Site)
	if err != nil {
		return fmt.Errorf("read staged site: %w", err)
	}
	prevDir := filepath.Join(staging.Root, "prev")
	if err := os.Mkdir(prevDir, 0o700); err != nil {
		return fmt.Errorf("overlay site directory: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		dst, old := filepath.Join(outputDir, name), filepath.Join(prevDir, name)
		if err := os.Rename(dst, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("overlay site directory: %w", err)
		}
		if err := os.Rename(filepath.Join(staging.Site, name), dst); err != nil {
			_ = os.Rename(old, dst)
			return fmt.Errorf("overlay site directory: %w", err)
		}
	}
	return nil
}

// Install leaves cleanup to the caller so preview requests only wait for renames.
func (staging *SiteStaging) Install(outputDir string, logger *slog.Logger) error {
	prevDir := filepath.Join(staging.Root, "prev")
	if err := os.Rename(outputDir, prevDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		logger.Debug("failed to move previous site output aside", slog.Any("error", err))
	}
	if err := os.Rename(staging.Site, outputDir); err != nil {
		if restoreErr := os.Rename(prevDir, outputDir); restoreErr != nil && !errors.Is(restoreErr, fs.ErrNotExist) {
			logger.Debug("failed to restore previous site output", slog.Any("error", restoreErr))
		}
		return fmt.Errorf("swap site directory: %w", err)
	}
	return nil
}

// ---- ePub ----

// epubBuilder generates an EPUB 3 ebook.
type epubBuilder struct{}

func (b *epubBuilder) Name() string { return "epub" }

func (b *epubBuilder) Build(ctx context.Context, bc *buildContext, baseName string) error {
	outputPath := formatOutputPath(b.Name(), baseName, bc.SiteDir)
	bc.Logger.Info("Generating ePub", slog.String("output", outputPath))

	coverImagePath := ""
	if bc.Config.Book.Cover.Image != "" {
		coverImagePath = bc.Config.ResolvePath(bc.Config.Book.Cover.Image)
	}
	epubGen := output.NewEpubGenerator(output.EpubMeta{
		Title:           bc.Config.Book.Title,
		Subtitle:        bc.Config.Book.Subtitle,
		Author:          bc.Config.Book.Author,
		Language:        bc.Config.Book.Language,
		Version:         bc.Config.Book.Version,
		Description:     bc.Config.Book.Description,
		IncludeCover:    bc.Config.Output.Cover,
		CoverImagePath:  coverImagePath,
		CoverBackground: bc.Config.Book.Cover.Background,
		Publisher:       bc.Config.Book.Publisher,
		ISBN:            bc.Config.Book.ISBN,
		Date:            bc.Config.Book.Date,
		Rights:          bc.Config.Book.Copyright,
		Subjects:        bc.Config.Book.Subjects,
	})
	// Use the book root as the image-containment base so chapters can reference
	// shared assets above their own directory (e.g. ../images/pic.png).
	epubGen.SetBookRoot(bc.Config.BaseDir())
	epubGen.SetImageRoot(imageRoot(bc.Config))
	// EPUB styling contract: SetCSS carries only the user's custom CSS; the
	// generator derives its own reader-friendly stylesheet from the theme.
	epubGen.SetCSS(bc.CustomCSS)
	epubGen.SetTheme(bc.Theme)
	// Remote images are downloaded while packaging; an interrupted build
	// must not keep waiting on them.
	epubGen.SetContext(ctx)
	epubGen.SetMathCache(newMathCache())
	// Draw the default cover as a PNG too, in the build's Chrome or one
	// started for it; without Chrome the ePub keeps the SVG cover.
	epubGen.SetCoverRasterizer(func(svg []byte, width, height int) ([]byte, error) {
		return rasterizeEPUBCover(ctx, bc.PDFBrowser, svg, width, height)
	})
	// Keep source paths until the EPUB writer knows the final archive names.
	for i, ch := range bc.ChaptersHTML {
		var sourceFile, sourceDir string
		if i < len(bc.ChapterFiles) && bc.ChapterFiles[i] != "" {
			sourceFile = bc.ChapterFiles[i]
			sourceDir = filepath.Dir(bc.Config.ResolvePath(sourceFile))
		}
		epubGen.AddChapter(output.EpubChapter{
			Depth: ch.Depth,
			// An ePub is only read, so the number can be part of the title.
			Title:       ch.NumberedTitle(),
			TitleAnchor: ch.TitleAnchor,
			ID:          ch.ID,
			Filename:    epubChapterFilename(i),
			HTML:        ch.Content,
			SourceFile:  sourceFile,
			SourceDir:   sourceDir,
			Glossary:    sourceFile == "" && ch.ID == glossaryChapterID,
			Section:     ch.Section,
		})
	}
	if err := epubGen.Generate(outputPath); err != nil {
		return fmt.Errorf("failed to generate ePub: %w", err)
	}
	bc.Logger.Info("Output ready", slog.String("format", "ePub"), slog.String("path", outputPath))
	return nil
}

// epubChapterFilename names the archive document of the index-th chapter
// (0-based) by its position: ch001.xhtml, ch002.xhtml, …. Naming documents
// after their heading slugs gave a long CJK title a file name of several
// hundred bytes, which e-book managers that unpack the book cannot create,
// and renaming a chapter lost readers' positions and highlights.
func epubChapterFilename(index int) string {
	return fmt.Sprintf("ch%03d.xhtml", index+1)
}

// ---- Typst PDF ----

// typstBuilder generates PDF output via Typst.
type typstBuilder struct{}

func (b *typstBuilder) Name() string { return "typst" }

func (b *typstBuilder) Build(ctx context.Context, bc *buildContext, baseName string) error {
	// For Typst, we work directly with Markdown content rather than HTML.

	outputPath := formatOutputPath(b.Name(), baseName, bc.SiteDir)
	bc.Logger.Info("Generating PDF via Typst", slog.String("output", outputPath))

	// Determine the Typst project root: the book source directory, made
	// absolute. Image paths are rewritten to be root-relative against this
	// directory so that "typst compile --root <root>" can resolve them.
	typstRoot, err := filepath.Abs(imageRoot(bc.Config))
	if err != nil {
		return fmt.Errorf("failed to resolve book root directory: %w", err)
	}

	chapters := typstChapters(ctx, bc, typstRoot)

	if err := utils.EnsureDir(filepath.Dir(outputPath)); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	typstTimeout := time.Duration(bc.Config.Output.PDFTimeout) * time.Second
	if typstTimeout <= 0 {
		typstTimeout = defaultTypstTimeout
	}

	typstOpts := []typst.GeneratorOption{
		typst.WithTimeout(typstTimeout),
		typst.WithPageSize(bc.Config.Style.PageSize),
		typst.WithTitle(bc.Config.Book.Title),
		typst.WithAuthor(bc.Config.Book.Author),
		typst.WithDescription(bc.Config.Book.Description),
		typst.WithVersion(bc.Config.Book.Version),
		typst.WithLanguage(bc.Config.Book.Language),
		// Read the resolved theme, not the raw config: the theme already
		// carries the built-in values with the user's style overlaid, so all
		// backends render the same typography.
		typst.WithFontFamily(bc.Theme.FontFamily),
		typst.WithFontSize(bc.Theme.ResolvedFontSize()),
		typst.WithLineHeight(bc.Theme.LineHeight),
		typst.WithRootDir(typstRoot),
		typst.WithMargins(typstMargins(bc.Config)),
	}
	if bc.References != nil {
		typstOpts = append(typstOpts, typst.WithReferences(bc.References))
	}
	typstGen := typst.NewGenerator(typstOpts...)

	if err := typstGen.GenerateBook(ctx, chapters, outputPath); err != nil {
		return fmt.Errorf("failed to generate PDF via Typst: %w", err)
	}

	bc.Logger.Info("Output ready", slog.String("format", "Typst PDF"), slog.String("path", outputPath))
	return nil
}

// typstMargins returns the page margins for the Typst PDF, left, right, top
// and bottom. They come from the same resolution as the Chromium PDF's @page
// rule: the theme's margins, overridden by style.margin and then by
// output.margin_*. Typst used to fall back to a fixed 20mm on every edge, so
// the two PDFs of one book had different page boxes and a theme's margins
// never reached Typst at all.
func typstMargins(cfg *config.BookConfig) (left, right, top, bottom string) {
	m := renderer.ResolveMargins(cfg)
	mm := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + "mm" }
	return mm(m.Left), mm(m.Right), mm(m.Top), mm(m.Bottom)
}

// typstChapters returns the book's chapters for the Typst generator: the
// book title first, then every chapter's Markdown with its images rewritten
// to resolve under root. Each chapter keeps its source path, which is what
// lets the generator turn links between chapter files into links inside the
// one PDF, and its title, which the generator prints when the chapter does
// not open with a heading of its own.
func typstChapters(ctx context.Context, bc *buildContext, root string) []typst.Chapter {
	// The book title is not added as a chapter: the Typst template already
	// sets it on the title page, and a "# Title" chapter printed it twice,
	// numbered, as if it were the first chapter.
	chapters := make([]typst.Chapter, 0, len(bc.ChaptersHTML))
	// Mermaid diagrams were drawn by the chapter pipeline, so this renderer
	// serves them from its cache and starts no browser of its own.
	diagrams := NewMermaidRenderer(MermaidOptions(bc.PDFBrowser))
	defer diagrams.Close()
	for i, ch := range bc.ChaptersHTML {
		md, file := "", ""
		if i < len(bc.ChapterMarkdown) {
			md = bc.ChapterMarkdown[i]
		}
		// Rewrite chapter-relative image paths to root-relative paths that
		// resolve under root, skipping images that do not exist.
		chapterDir := ""
		if i < len(bc.ChapterFiles) && bc.ChapterFiles[i] != "" {
			file = bc.ChapterFiles[i]
			chapterDir = filepath.Dir(bc.Config.ResolvePath(file))
		}
		md = typstPlantUML(ctx, bc.Config, bc.Trust, md, bc.Logger)
		md = typstMermaid(ctx, diagrams, md, MermaidScope(i, file), bc.Logger)
		md = rewriteTypstImagePaths(md, chapterDir, bc.Config.BaseDir(), root, bc.Logger)
		chapters = append(chapters, typst.Chapter{
			File: file, Title: ch.Title, Markdown: md,
			// The PDF numbers and nests headings as the book's other
			// formats do, rather than by Typst's own count.
			Number: ch.Number, HeadingNumbers: navHeadingNumbers(ch.Headings, nil), Depth: ch.Depth,
		})
	}
	return chapters
}

// navHeadingNumbers adds the numbered headings of a chapter's navigation tree
// to numbers, by heading id.
func navHeadingNumbers(headings []renderer.NavHeading, numbers map[string]string) map[string]string {
	for _, h := range headings {
		if h.Number != "" && h.ID != "" {
			if numbers == nil {
				numbers = make(map[string]string)
			}
			numbers[h.ID] = h.Number
		}
		numbers = navHeadingNumbers(h.Children, numbers)
	}
	return numbers
}

// rewriteTypstImagePaths rewrites chapter-relative Markdown image paths so they
// resolve when the document is compiled with "typst compile --root <root>".
//
// Images are located with the same Markdown parser the Typst converter uses,
// so an image is rewritten exactly when it will be rendered: examples inside
// code blocks and code spans are left alone, and a destination's title, angle
// brackets, escapes and percent-encoding are understood rather than taken as
// part of the file name. Each local image is resolved relative to chapterDir,
// then bookDir (see typst.BookImagePath) and rewritten to a root-relative path; one that is
// missing or outside the root is replaced with its alt text, so a single
// broken image does not abort the whole PDF build; the chapter pipeline has
// reported it. Remote and data:
// images are left for the Typst generator, which downloads or decodes them.
func rewriteTypstImagePaths(md, chapterDir, bookDir, root string, logger *slog.Logger) string {
	if md == "" {
		return md
	}
	return typst.RewriteImages(md, func(dest string) (string, bool) {
		path, err := typst.BookImagePath(dest, chapterDir, bookDir, root)
		if err != nil {
			if logger != nil {
				// The chapter pipeline has already reported a missing image
				// and one outside the book, with its chapter.
				level := slog.LevelWarn
				if errors.Is(err, typst.ErrImageNotFound) || errors.Is(err, typst.ErrImageOutsideRoot) {
					level = slog.LevelDebug
				}
				logger.Log(context.Background(), level, "Typst: skipping image, using its alt text",
					slog.String("path", dest), slog.String("reason", err.Error()))
			}
			return "", false
		}
		return path, true
	})
}
