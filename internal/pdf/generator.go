// Package pdf renders HTML documents to PDF using Chromium.
package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime" // aliased: cdproto/runtime already owns the name "runtime" here
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/pkg/utils"
)

// allowedChromiumFlags is an allowlist of safe Chromium command-line flags
// that users are permitted to set via the CHROME_FLAGS environment variable.
var allowedChromiumFlags = map[string]bool{
	"no-sandbox":                       true,
	"disable-gpu":                      true,
	"headless":                         true,
	"disable-dev-shm-usage":            true,
	"font-render-hinting":              true,
	"disable-software-rasterizer":      true,
	"disable-extensions":               true,
	"disable-background-networking":    true,
	"disable-sync":                     true,
	"disable-translate":                true,
	"mute-audio":                       true,
	"no-first-run":                     true,
	"safebrowsing-disable-auto-update": true,
	"hide-scrollbars":                  true,
	"disable-notifications":            true,
	"disable-crash-reporter":           true,
	"noerrdialogs":                     true,
	// Flags set programmatically (print-to-pdf, allow-file-access-from-files,
	// no-pdf-header-footer, user-data-dir) are intentionally excluded from
	// the allowlist to prevent user overrides via CHROME_FLAGS.
}

// newlineStripper removes CR and LF characters from log messages to prevent
// log injection via user-controlled flag names.
var newlineStripper = strings.NewReplacer("\n", "", "\r", "")

// cjkFontCandidate describes a CJK font with filesystem paths that Chromium
// can load via file:// URL for embedding in PDF output.
//
// Only file:// sources are used — no local() — because fonts resolved through
// local() are managed by the OS font API (Core Text on macOS) and Chrome's
// Skia PDF backend cannot embed them.  Fonts loaded via file:// URL are read
// as raw bytes and can be embedded, ensuring CJK glyphs appear in the PDF.
type cjkFontCandidate struct {
	// family is the original font family name (used only for documentation).
	family string
	// paths are candidate filesystem paths checked in order; the first
	// existing file is used as the file:// URL source in the @font-face rule.
	paths []string
}

type cjkFontSource struct {
	path string
}

// systemCJKFontCandidates lists CJK font paths in preference order.
// User-installed fonts come first because Chrome can embed them via file:// URL.
// macOS system fonts (managed by Core Text) come last as a fallback; Chrome
// may not be able to embed them cleanly, but they are better than nothing.
var systemCJKFontCandidates = []cjkFontCandidate{
	// ── User-installed fonts (macOS ~/Library/Fonts) ────────────────────────
	// Confirmed embeddable: Chrome reads raw bytes via file:// and embeds them.
	{
		family: "Microsoft YaHei",
		paths: func() []string {
			paths := []string{
				"/Library/Fonts/msyh.ttc",
				`C:\Windows\Fonts\msyh.ttc`,
			}
			if home, err := os.UserHomeDir(); err == nil {
				paths = append([]string{filepath.Join(home, "Library", "Fonts", "msyh.ttc")}, paths...)
			}
			return paths
		}(),
	},
	// ── Linux / Docker (Noto CJK, WenQuanYi) ──────────────────────────────
	{
		family: "Noto Sans SC",
		paths: []string{
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/google-noto-cjk/NotoSansCJKsc-Regular.otf",
			"/usr/share/fonts/noto-cjk/NotoSansCJKsc-Regular.otf",
		},
	},
	{
		family: "WenQuanYi Micro Hei",
		paths: []string{
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
			"/usr/share/fonts/wqy-microhei/wqy-microhei.ttc",
		},
	},
	// ── Homebrew / user-installed Noto CJK (macOS) ───────────────────────
	{
		family: "Noto Sans CJK SC (Homebrew)",
		paths: func() []string {
			prefixes := []string{"/opt/homebrew/share/fonts", "/usr/local/share/fonts"}
			paths := make([]string, 0, len(prefixes)*2)
			for _, prefix := range prefixes {
				paths = append(paths,
					prefix+"/NotoSansCJKsc-Regular.otf",
					prefix+"/NotoSansCJK-Regular.ttc",
				)
			}
			return paths
		}(),
	},
	// ── macOS system fonts ────────────────────────────────────────────────
	// PingFang SC is the default CJK font on macOS 10.11+.
	// Chrome can embed fonts loaded via file:// URL even from the sealed
	// system volume, because Chromium reads raw bytes via open(2), bypassing
	// Core Text.
	{
		family: "PingFang SC",
		paths:  []string{"/System/Library/Fonts/PingFang.ttc"},
	},
	{
		family: "Hiragino Sans GB",
		paths: []string{
			"/System/Library/Fonts/Hiragino Sans GB.ttc",
			"/System/Library/Fonts/ヒラギノ角ゴシック W3.ttc",
			"/System/Library/Fonts/HiraginoSans-W3.ttc",
		},
	},
	{
		family: "Songti SC",
		paths: []string{
			"/System/Library/Fonts/Supplemental/Songti.ttc",
			"/System/Library/Fonts/STSong.ttf",
		},
	},
	{
		family: "Heiti SC",
		paths: []string{
			"/System/Library/Fonts/STHeiti Light.ttc",
			"/System/Library/Fonts/STHeiti Medium.ttc",
		},
	},
}

// buildCJKFontFaceCSS generates a @font-face rule that aliases the first
// available CJK font file as "CJK-Embedded", plus a body font-family override
// that places "CJK-Embedded" first in the stack.
//
// Design rationale:
//   - Chrome's Skia PDF backend silently drops glyphs from fonts that it
//     cannot embed.  Fonts selected via the normal font-family stack (e.g.
//     PingFang SC, Hiragino Sans GB) are managed by Core Text and cannot be
//     embedded; only fonts loaded from raw bytes via file:// URL can be embedded.
//   - By using a unique alias "CJK-Embedded" backed by a file:// URL and
//     placing it first in body's font-family, we force Chrome to load the font
//     from disk for CJK code points — making those glyphs embeddable.
//   - unicode-range limits "CJK-Embedded" to actual CJK code points; Latin
//     and other characters continue to use the remaining font-family entries.
//
// cjkFontResult holds the @font-face CSS and the path of the selected font.
type cjkFontResult struct {
	css      string // empty when no CJK font is found
	fontPath string // filesystem path of the selected font
	family   string // family name of the selected candidate
}

func buildCJKFontFaceCSS() cjkFontResult {
	// Find the first available CJK font file.
	var font cjkFontSource
	var family string
	for _, c := range systemCJKFontCandidates {
		for _, p := range c.paths {
			if _, err := os.Stat(p); err == nil {
				font = cjkFontSource{path: p}
				family = c.family
				break
			}
		}
		if font.path != "" {
			break
		}
	}
	if font.path == "" {
		return cjkFontResult{} // no CJK font found
	}
	return cjkFontResult{css: cjkFontFaceCSS(font), fontPath: font.path, family: family}
}

// cjkFontFaceCSS renders the stylesheet injected for font. It is separate from
// the discovery above so its output can be asserted on a machine with no CJK
// font installed.
func cjkFontFaceCSS(font cjkFontSource) string {
	const cjkRange = "U+2E80-2EFF, U+3000-303F, U+3400-4DBF, U+4E00-9FFF, " +
		"U+F900-FAFF, U+FE30-FE4F, U+FF00-FFEF, " +
		"U+20000-2A6DF, U+2A700-2B73F, U+2B740-2B81F, U+2B820-2CEAF"

	var css strings.Builder
	// Declare the embeddable CJK alias restricted to CJK code points.
	fmt.Fprintf(&css,
		"@font-face {\n  font-family: \"CJK-Embedded\";\n  src: %s;\n  font-style: normal;\n  font-weight: 400;\n  unicode-range: %s;\n}\n\n",
		cjkFontSrc(font), cjkRange)
	// Override body font-family so Chrome selects "CJK-Embedded" for CJK code
	// points instead of a Core Text–managed system font.
	// Use !important to win the CSS cascade over theme CSS which sets
	// body { font-family: var(--font-family); } and would otherwise
	// override this injection, causing CJK characters to render as tofu.
	//
	// Only the first entry is ours. The rest of the stack is deferred to
	// var(--font-family), the same custom property theme.ToCSS() writes from
	// style.font_family and the theme's own fonts, because this block is spliced
	// in after the document stylesheet: a literal stack here used to replace the
	// requested typography outright, so every PDF came out in the browser
	// default sans while the site and the ePub honored the setting. The
	// unicode-range on @font-face keeps "CJK-Embedded" confined to CJK code
	// points, so Latin text still renders in the book's own font. The literal
	// stack survives as the var() fallback for documents with no theme CSS.
	css.WriteString("body {\n" +
		"  font-family: \"CJK-Embedded\", var(--font-family,\n" +
		"    -apple-system, BlinkMacSystemFont, \"Segoe UI\",\n" +
		"    \"PingFang SC\", \"Hiragino Sans GB\", \"Heiti SC\", \"Heiti TC\",\n" +
		"    \"Microsoft YaHei\", \"Noto Sans SC\", \"Noto Sans CJK SC\",\n" +
		"    \"Source Han Sans SC\", \"WenQuanYi Micro Hei\",\n" +
		"    \"Roboto\", \"Droid Sans\", \"Helvetica Neue\", sans-serif) !important;\n" +
		"}\n")
	// Override monospace elements too — code/pre have their own font-family
	// that does not inherit from body, so CJK characters in code blocks would
	// be missing without this rule. Same deal as body: defer to the theme's
	// --font-family-mono rather than pinning a fixed monospace stack.
	css.WriteString("code, pre, kbd, samp, .hljs {\n" +
		"  font-family: \"CJK-Embedded\", var(--font-family-mono,\n" +
		"    ui-monospace, \"SF Mono\", Menlo, Monaco,\n" +
		"    Consolas, \"Liberation Mono\", \"Courier New\",\n" +
		"    \"PingFang SC\", \"Hiragino Sans GB\", \"Microsoft YaHei\",\n" +
		"    \"Noto Sans Mono CJK SC\", monospace) !important;\n" +
		"}\n")
	// Override Mermaid SVG text elements — Mermaid renders diagrams as SVG
	// and sets font-family directly on <text>/<foreignObject> elements.
	// Without this rule, CJK characters in diagrams render as tofu in PDF.
	// Mermaid renders diagrams as SVG.  SVG <text> elements resolve fonts
	// differently from HTML — Chrome's PDF backend may fail to fall back to
	// system Latin fonts after a unicode-range-restricted CJK @font-face.
	// Place common Latin fonts explicitly before the CJK stack so digits
	// and ASCII characters always render in the PDF.
	css.WriteString(".mermaid text, .mermaid tspan, .mermaid foreignObject,\n" +
		".mermaid .label, .mermaid .nodeLabel, .mermaid .edgeLabel,\n" +
		".mermaid .cluster-label, .mermaid .titleText,\n" +
		".mermaid [class*=\"Label\"] {\n" +
		"  font-family: -apple-system, BlinkMacSystemFont, \"Segoe UI\",\n" +
		"    Helvetica, Arial, \"CJK-Embedded\", \"PingFang SC\", \"Hiragino Sans GB\",\n" +
		"    \"Microsoft YaHei\", \"Noto Sans SC\", \"Noto Sans CJK SC\",\n" +
		"    \"Source Han Sans SC\", sans-serif !important;\n" +
		"}\n")
	return css.String()
}

func cjkFontSrc(src cjkFontSource) string {
	// Use a relative URL that will be resolved by the local HTTP server
	// started in Generate().  Previous approaches (file:// URLs and data:
	// URIs) failed on macOS because:
	//   - file:// fonts: Chrome's Skia PDF backend cannot embed fonts loaded
	//     from file:// @font-face on macOS (glyphs render on screen but are
	//     silently dropped during PDF serialization).
	//   - data: URIs: TTC font files are 20+ MB; base64 encoding produces
	//     30+ MB of inline CSS that Chrome cannot reliably parse.
	// Serving fonts via HTTP (localhost) lets Chrome's network stack fetch
	// the raw font bytes, which Skia can then embed into the PDF output.
	//
	// A format() hint helps Chrome correctly identify the font format,
	// especially for TTC (TrueType Collection) files like PingFang.ttc.
	ext := strings.ToLower(filepath.Ext(src.path))
	switch ext {
	case ".ttc", ".otc":
		return `url("/cjk-font") format("collection")`
	case ".otf":
		return `url("/cjk-font") format("opentype")`
	case ".woff":
		return `url("/cjk-font") format("woff")`
	case ".woff2":
		return `url("/cjk-font") format("woff2")`
	default: // .ttf or unknown
		return `url("/cjk-font") format("truetype")`
	}
}

// injectCJKFontFaceCSS inserts a <style> block with CJK @font-face rules
// immediately before </head> in htmlContent and returns the modified string.
// When there is no </head> tag the block is prepended to the content.
// Injecting into the HTML (rather than via JavaScript after page load) ensures
// Chrome's font-matching pass sees the rules during the initial layout.
func injectCJKFontFaceCSS(htmlContent string, logger *slog.Logger) string {
	result := buildCJKFontFaceCSS()
	if result.css == "" {
		if logger != nil {
			logger.Warn("No CJK font file found on system — PDF may show blank squares for CJK text")
		}
		return htmlContent
	}
	if logger != nil {
		logger.Info("CJK font for PDF embedding", slog.String("family", result.family), slog.String("path", result.fontPath))
	}
	block := "<style data-cjk-fonts=\"1\">\n" + result.css + "</style>\n"
	if idx := strings.Index(htmlContent, "</head>"); idx != -1 {
		return htmlContent[:idx] + block + htmlContent[idx:]
	}
	return block + htmlContent
}

// Generator converts HTML into PDF files.
type Generator struct {
	timeout                 time.Duration
	pageWidth               float64 // Millimeters.
	pageHeight              float64 // Millimeters.
	marginLeft              float64
	marginRight             float64
	marginTop               float64
	marginBottom            float64
	printBackground         bool
	displayHeaderFooter     bool
	headerTemplate          string
	footerTemplate          string
	generateDocumentOutline bool // Generate clickable PDF bookmarks from heading hierarchy.
	generateTaggedPDF       bool // Generate tagged (accessible) PDF.
	coverPage               bool // Page one is full-bleed cover artwork.
	metadata                DocumentMetadata

	// browser, when set, is a shared Chrome to print in (see WithBrowser).
	browser *Browser

	// assetRoot, when set, is served at AssetURLPrefix (see WithAssetRoot).
	assetRoot string

	bookFonts bool // Serve the bundled typefaces (see WithBookFonts).

	// isolateNetwork confines the print tab to the document's own origin
	// (see WithNetworkIsolation).
	isolateNetwork bool

	// disableTOCPageCache turns off remembering TOC page numbers between
	// builds (see toc_cache.go).
	disableTOCPageCache bool

	mermaidWarned atomic.Bool // the unavailable-Mermaid warning was logged
}

type chromiumRuntimeDirs struct {
	root      string
	homeDir   string
	userData  string
	tmpDir    string
	xdgConfig string
	xdgCache  string
	cleanup   func()
}

// GeneratorOption customizes a PDF generator.
type GeneratorOption func(*Generator)

const (
	defaultTimeout           = 60 * time.Second
	chromiumPrintTimeout     = 120 * time.Second
	defaultPageWidth         = 210.0 // A4
	defaultPageHeight        = 297.0
	defaultMargin            = 20.0
	fontSrvReadHeaderTimeout = 10 * time.Second
	fontSrvReadTimeout       = 30 * time.Second
	fontSrvWriteTimeout      = 60 * time.Second
	fontSrvIdleTimeout       = 60 * time.Second
)

// parseMarginString converts a margin string (e.g., "20mm", "1in", "2.5cm") to millimeters.
// If the input is empty or invalid, it returns the default margin value.
func parseMarginString(s string, defaultMM float64) float64 {
	if s == "" {
		return defaultMM
	}
	s = strings.TrimSpace(s)
	matches := marginRe.FindStringSubmatch(s)
	if matches == nil {
		return defaultMM
	}
	value, err := strconv.ParseFloat(matches[1], 64)
	if err != nil {
		return defaultMM
	}
	unit := strings.ToLower(matches[2])
	if unit == "" {
		unit = "mm" // Default to mm if not specified
	}
	// Convert to millimeters
	switch unit {
	case "mm":
		return value
	case "cm":
		return value * 10
	case "in":
		return value * 25.4
	case "pt":
		return value * 25.4 / 72.0
	case "px":
		return value * 25.4 / 96.0 // Assume 96 DPI
	default:
		return defaultMM
	}
}

var marginRe = regexp.MustCompile(`(?i)^(\d+\.?\d*)\s*(mm|cm|in|pt|px)?$`)

var (
	chromiumExecutableCandidates = []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		// Windows binary names. exec.LookPath applies PATHEXT there, so the
		// ".exe" suffix must not be spelled out; on Unix these simply never
		// match anything.
		"chrome",
		"msedge",
	}
	// chromiumInstallPaths holds the well-known install locations for the
	// platform this binary runs on, checked after PATH.
	chromiumInstallPaths = platformChromiumInstallPaths(goruntime.GOOS, os.Getenv)
)

// platformChromiumInstallPaths returns the standard install locations of Chrome,
// Chromium and Edge for goos, in preference order. lookupEnv supplies the
// environment (os.Getenv in production, a stub in tests) for per-user macOS
// installs and the standard Windows installation roots.
//
// Windows is why this is a per-GOOS table rather than the flat list of macOS
// bundle paths it replaced: Chrome's Windows installer puts nothing on PATH, so
// a stock Windows box with Chrome installed exactly as the README instructs
// resolved nothing at all and every `mdpress build --format pdf` (and
// `--format all`) failed with "Chrome/Chromium was not found", with no way out
// short of hand-setting MDPRESS_CHROME_PATH. Edge is listed too because it ships
// with Windows, so PDF works there even before Chrome is installed. Returning
// per-GOOS lists also stops a Linux run from stat-ing macOS bundle paths.
func platformChromiumInstallPaths(goos string, lookupEnv func(string) string) []string {
	switch goos {
	case "darwin":
		paths := []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
		if home := lookupEnv("HOME"); filepath.IsAbs(home) {
			for _, path := range paths {
				paths = append(paths, filepath.Join(home, strings.TrimPrefix(path, "/")))
			}
		}
		return paths
	case "windows":
		// Every installer drops its browser under one of three roots, so the
		// table is (root × browser) rather than a flat list of absolute paths.
		relative := [][]string{
			{"Google", "Chrome", "Application", "chrome.exe"},
			{"Chromium", "Application", "chrome.exe"},
			{"Microsoft", "Edge", "Application", "msedge.exe"},
		}
		roots := []string{
			envOrDefault(lookupEnv, "ProgramFiles", `C:\Program Files`),
			envOrDefault(lookupEnv, "ProgramFiles(x86)", `C:\Program Files (x86)`),
			// Chrome's per-user ("no admin rights") install; there is no
			// sensible default for it, so an unset LOCALAPPDATA is skipped.
			strings.TrimSpace(lookupEnv("LOCALAPPDATA")),
		}
		paths := make([]string, 0, len(roots)*len(relative))
		for _, root := range roots {
			if root == "" {
				continue
			}
			for _, rel := range relative {
				paths = append(paths, filepath.Join(append([]string{root}, rel...)...))
			}
		}
		return paths
	default:
		// Linux and the other Unixes install into PATH, which the executable
		// candidates above already cover. Google's .deb/.rpm and the Chromium
		// snap keep the real binary outside PATH, so name those two directly.
		return []string{
			"/opt/google/chrome/chrome",
			"/snap/bin/chromium",
		}
	}
}

// envOrDefault reads name from lookupEnv, falling back when it is unset or blank.
func envOrDefault(lookupEnv func(string) string, name, fallback string) string {
	if value := strings.TrimSpace(lookupEnv(name)); value != "" {
		return value
	}
	return fallback
}

// NewGenerator creates a PDF generator.
// By default, it generates a document outline (clickable bookmarks) and tagged PDF.
func NewGenerator(opts ...GeneratorOption) *Generator {
	g := &Generator{
		timeout:                 defaultTimeout,
		pageWidth:               defaultPageWidth,
		pageHeight:              defaultPageHeight,
		marginLeft:              defaultMargin,
		marginRight:             defaultMargin,
		marginTop:               defaultMargin,
		marginBottom:            defaultMargin,
		printBackground:         true,
		generateDocumentOutline: true,
		generateTaggedPDF:       true,
	}
	for _, opt := range opts {
		opt(g)
	}
	return g
}

// WithTimeout sets the operation timeout.
func WithTimeout(d time.Duration) GeneratorOption {
	return func(g *Generator) { g.timeout = d }
}

// WithPageSize sets the page size in millimeters.
func WithPageSize(width, height float64) GeneratorOption {
	return func(g *Generator) {
		g.pageWidth = width
		g.pageHeight = height
	}
}

// WithMargins sets page margins in millimeters.
func WithMargins(left, right, top, bottom float64) GeneratorOption {
	return func(g *Generator) {
		g.marginLeft = left
		g.marginRight = right
		g.marginTop = top
		g.marginBottom = bottom
	}
}

// WithMarginStrings sets page margins from string values (e.g., "20mm", "1in").
// Uses default values if parsing fails.
func WithMarginStrings(left, right, top, bottom string) GeneratorOption {
	return func(g *Generator) {
		g.marginLeft = parseMarginString(left, defaultMargin)
		g.marginRight = parseMarginString(right, defaultMargin)
		g.marginTop = parseMarginString(top, defaultMargin)
		g.marginBottom = parseMarginString(bottom, defaultMargin)
	}
}

// WithPrintBackground toggles background printing.
func WithPrintBackground(print bool) GeneratorOption {
	return func(g *Generator) { g.printBackground = print }
}

// WithHeaderFooter toggles header and footer rendering.
func WithHeaderFooter(enable bool) GeneratorOption {
	return func(g *Generator) { g.displayHeaderFooter = enable }
}

// WithFooterTemplate sets a custom HTML footer template for PDF pages.
// The template is rendered by Chrome's PrintToPDF and supports CSS styling.
// Chrome provides special classes: "pageNumber", "totalPages", "date", "title", "url".
func WithFooterTemplate(tmpl string) GeneratorOption {
	return func(g *Generator) {
		g.footerTemplate = tmpl
		g.displayHeaderFooter = true
	}
}

// WithHeaderTemplate sets a custom HTML header template for PDF pages.
// The template is rendered by Chrome's PrintToPDF and supports CSS styling.
// Chrome provides special classes: "pageNumber", "totalPages", "date", "title", "url".
func WithHeaderTemplate(tmpl string) GeneratorOption {
	return func(g *Generator) {
		g.headerTemplate = tmpl
		g.displayHeaderFooter = true
	}
}

// WithCoverPage declares that page one is a cover — artwork printed to the
// edge of the sheet — so the print header and footer are taken back off it
// after printing. Chrome draws them from the PrintToPDF parameters rather than
// from the page box, so nothing in the document can keep them off the cover;
// see StripCoverHeaderFooter.
func WithCoverPage(cover bool) GeneratorOption {
	return func(g *Generator) { g.coverPage = cover }
}

// WithDocumentOutline toggles PDF bookmark/outline generation from heading hierarchy.
// Enabled by default. Requires Chrome 128+ for full support.
func WithDocumentOutline(enable bool) GeneratorOption {
	return func(g *Generator) { g.generateDocumentOutline = enable }
}

// WithMetadata sets the document information written into the PDF's /Info
// dictionary. Without it the PDF keeps whatever Chrome produced, which names
// headless Chrome as the creator and carries no author or subject.
func WithMetadata(m DocumentMetadata) GeneratorOption {
	return func(g *Generator) { g.metadata = m }
}

// WithTOCPageCache enables or disables remembering the table of contents'
// page numbers between builds of the same output file, which lets an
// unchanged layout skip the second print pass. Enabled by default; it is also
// off whenever the mdpress cache is disabled.
func WithTOCPageCache(enable bool) GeneratorOption {
	return func(g *Generator) { g.disableTOCPageCache = !enable }
}

// WithTaggedPDF toggles tagged (accessible) PDF generation.
// Enabled by default. Tagged PDFs include structural metadata for screen readers.
func WithTaggedPDF(enable bool) GeneratorOption {
	return func(g *Generator) { g.generateTaggedPDF = enable }
}

// WarnIfCJKFontsMissing checks whether the HTML content contains CJK characters
// and warns the user if no CJK fonts are installed on the system.
// This is a best-effort check — it logs a warning but does not block PDF generation.
func WarnIfCJKFontsMissing(htmlContent string, logger interface{ Warn(string, ...any) }) {
	if !utils.ContainsCJK(htmlContent) {
		return
	}
	status := utils.CheckCJKFonts()
	if status.Available {
		return
	}
	if logger != nil {
		logger.Warn("CJK characters detected but no CJK fonts found on the system. " +
			"PDF output may show blank squares instead of Chinese/Japanese/Korean text. " +
			utils.CJKFontInstallHint())
	}
}

// fontServer serves HTML and CJK font files over localhost HTTP so that
// Chrome can load fonts via standard HTTP requests.  This avoids file:// and
// data: URI issues with font embedding on macOS.
type fontServer struct {
	listener net.Listener
	server   *http.Server
	baseURL  string

	mu   sync.RWMutex
	html string
}

// newFontServer starts an HTTP server on a random localhost port, serving
// the given HTML content at "/", the CJK font file at "/cjk-font" and, when
// assetRoot is set, the images, fonts and stylesheets under it at
// AssetURLPrefix. With bookFonts enabled, it serves the bundled typefaces too.
//
// csp, when set, is sent as the document's Content-Security-Policy.
func newFontServer(htmlContent, fontPath, assetRoot string, bookFonts bool, csp string) (*fontServer, error) {
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to start font server: %w", err)
	}
	fs := &fontServer{listener: listener, html: htmlContent}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// The document is rewritten between print passes, so Chrome must not
		// reuse the copy it already has.
		w.Header().Set("Cache-Control", "no-store")
		if csp != "" {
			w.Header().Set("Content-Security-Policy", csp)
		}
		w.Write([]byte(fs.document())) //nolint:errcheck
	})
	if fontPath != "" {
		mux.HandleFunc("/cjk-font", func(w http.ResponseWriter, r *http.Request) {
			ext := strings.ToLower(filepath.Ext(fontPath))
			switch ext {
			case ".ttf":
				w.Header().Set("Content-Type", "font/ttf")
			case ".otf":
				w.Header().Set("Content-Type", "font/otf")
			case ".ttc", ".otc":
				w.Header().Set("Content-Type", "font/collection")
			case ".woff":
				w.Header().Set("Content-Type", "font/woff")
			case ".woff2":
				w.Header().Set("Content-Type", "font/woff2")
			default:
				w.Header().Set("Content-Type", "application/octet-stream")
			}
			http.ServeFile(w, r, fontPath)
		})
	}
	if assetRoot != "" {
		mux.Handle(AssetURLPrefix, assetHandler(assetRoot))
	}
	if bookFonts {
		mux.HandleFunc("GET "+bookFontURLPrefix+"{name}", serveBookFont)
	}
	server := &http.Server{
		Handler:           hostGuard(listener.Addr().String(), mux),
		ReadHeaderTimeout: fontSrvReadHeaderTimeout,
		ReadTimeout:       fontSrvReadTimeout,
		WriteTimeout:      fontSrvWriteTimeout,
		IdleTimeout:       fontSrvIdleTimeout,
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Debug("Font server error", slog.Any("error", err))
		}
	}()
	fs.server = server
	fs.baseURL = fmt.Sprintf("http://%s", listener.Addr().String())
	return fs, nil
}

// document returns the HTML currently being served.
func (fs *fontServer) document() string {
	fs.mu.RLock()
	defer fs.mu.RUnlock()
	return fs.html
}

// setDocument replaces the HTML served at "/" so the next navigation renders
// an updated document.
func (fs *fontServer) setDocument(htmlContent string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.html = htmlContent
	return nil
}

func (fs *fontServer) Close() {
	// server.Close() already closes the underlying listener, so we only
	// need to close the server itself.
	if err := fs.server.Close(); err != nil {
		slog.Debug("Failed to close font server", slog.Any("error", err))
	}
}

// Generate renders an HTML string to a PDF file. Canceling ctx kills Chrome and
// returns without writing anything.
func (g *Generator) Generate(ctx context.Context, htmlContent string, outputPath string) error {
	if outputPath == "" {
		return errors.New("generate: output path cannot be empty")
	}
	if htmlContent == "" {
		return errors.New("generate: HTML content cannot be empty")
	}

	// Find a CJK font and inject @font-face CSS into the HTML.
	cjkResult := buildCJKFontFaceCSS()
	if cjkResult.css != "" {
		slog.Info("CJK font for PDF embedding",
			slog.String("family", cjkResult.family),
			slog.String("path", cjkResult.fontPath))
		block := "<style data-cjk-fonts=\"1\">\n" + cjkResult.css + "</style>\n"
		if idx := strings.Index(htmlContent, "</head>"); idx != -1 {
			htmlContent = htmlContent[:idx] + block + htmlContent[idx:]
		} else {
			htmlContent = block + htmlContent
		}
	} else if utils.ContainsCJK(htmlContent) {
		if g.bookFonts {
			slog.Warn("CJK characters outside the bundled print fonts may need a system font to render. " +
				utils.CJKFontInstallHint())
		} else {
			slog.Warn("No CJK font file found on system — PDF may show blank squares for CJK text")
		}
	}

	// Start a local HTTP server to serve HTML + CJK font.  Chrome loads the
	// page from http://localhost which lets it fetch the font via standard
	// HTTP — avoiding file:// and data: URI embedding issues on macOS.
	csp := ""
	if g.isolateNetwork {
		csp = isolatedDocumentCSP
	}
	srv, err := newFontServer(htmlContent, cjkResult.fontPath, g.assetRoot, g.bookFonts, csp)
	if err != nil {
		// A file:// document cannot carry the policy, and the CLI fallback
		// cannot block the network: an isolated book is not printed that way.
		if g.isolateNetwork {
			return fmt.Errorf("start the PDF document server: %w", err)
		}
		// Fall back to file-based approach if HTTP server fails.
		slog.Warn("Failed to start font server, falling back to file:// approach",
			slog.Any("error", err))
		htmlContent = rewriteAssetURLsToFiles(htmlContent, g.assetRoot)
		if g.bookFonts {
			htmlContent = inlineBookFontURLs(htmlContent)
		}
		return g.generateFromString(ctx, htmlContent, outputPath)
	}
	defer srv.Close() //nolint:errcheck

	return g.generateFromSource(ctx, documentSource{
		url:     srv.baseURL,
		html:    htmlContent,
		rewrite: srv.setDocument,
	}, outputPath)
}

// generateFromString writes HTML to a temp file and generates PDF from it.
func (g *Generator) generateFromString(ctx context.Context, htmlContent string, outputPath string) error {
	tmpFile, err := os.CreateTemp("", "mdpress-*.html")
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if _, err := tmpFile.WriteString(htmlContent); err != nil {
		tmpFile.Close() //nolint:errcheck
		return fmt.Errorf("failed to write temporary file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("failed to close temporary file: %w", err)
	}

	return g.GenerateFromFile(ctx, tmpPath, outputPath)
}

// GenerateFromFile renders a local HTML file to PDF. Canceling ctx kills Chrome
// and returns without writing anything.
func (g *Generator) GenerateFromFile(ctx context.Context, htmlFilePath string, outputPath string) error {
	absHTMLPath, err := filepath.Abs(htmlFilePath)
	if err != nil {
		return fmt.Errorf("failed to resolve HTML file path: %w", err)
	}
	if _, err := os.Stat(absHTMLPath); err != nil {
		return fmt.Errorf("html file does not exist: %w", err)
	}

	fileURL := (&url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(absHTMLPath),
	}).String()

	return g.generateFromURL(ctx, fileURL, outputPath)
}

// documentSource describes where Chrome loads the document from. rewrite is
// non-nil only when the document can be replaced and re-printed — needed for
// the second pass that fills in table-of-contents page numbers.
type documentSource struct {
	url     string
	html    string
	rewrite func(string) error
}

// generateFromURL opens pageURL in Chrome and prints it to PDF.
func (g *Generator) generateFromURL(ctx context.Context, pageURL string, outputPath string) error {
	return g.generateFromSource(ctx, documentSource{url: pageURL}, outputPath)
}

// generateFromSource prints src to outputPath, optionally printing a second
// time to fill in the table of contents' page numbers.
//
// ctx bounds the whole render. It is the allocator's parent, so canceling it
// makes os/exec SIGKILL the browser: printing a 400-chapter book keeps Chrome
// busy for over a minute, and building the allocator from context.Background()
// meant Ctrl+C could not touch it — the interrupt was recorded, the render ran
// to completion regardless, and only then did the CLI print "build canceled".
func (g *Generator) generateFromSource(ctx context.Context, src documentSource, outputPath string) error {
	if helper := g.webKitHelper(); helper != "" {
		return g.generateWithWebKit(ctx, src, outputPath, helper)
	}
	sess, err := g.openRenderSession(ctx)
	if sess == nil {
		return err
	}
	defer sess.close()
	browserCtx := sess.tabCtx

	cachePath := g.tocPageCachePath(outputPath)
	firstHTML := src.html
	var pdfBuf []byte
	if err == nil {
		firstHTML = g.prefillTOCPages(src, cachePath)
		pdfBuf, err = g.printOnce(browserCtx, src.url)
	}
	if err != nil {
		// An interrupt is not a Chrome failure. Report it as itself, before the
		// fallback and the diagnostics below: retrying through the CLI would
		// start a second browser the user has already said they do not want, and
		// wrapping ctx.Err() in "failed to generate PDF with Chrome at ..." made
		// a deliberate Ctrl+C read like a broken installation.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		// A blown pdf_timeout is not something a second attempt can fix, and the
		// CLI fallback below would make the user wait out the same limit again.
		// Return the message that names the setting, unburied by the Chrome path
		// and Chrome's own stderr.
		var timeoutErr *printTimeoutError
		if errors.As(err, &timeoutErr) {
			return err
		}
		// Only try CLI fallback for file:// URLs. Parse the URL so the path is
		// decoded back to a real filesystem path: pageURL is percent-encoded
		// (url.URL.String() escaped spaces/CJK as %XX), and CutPrefix would
		// leave those escapes in place. generatePDFViaChromeCLI re-wraps the
		// path in a url.URL, which would then double-encode % as %25 and break
		// the fallback for paths containing spaces or non-ASCII characters.
		//
		// Not with a shared browser: a second Chrome cannot use the profile
		// directory the shared one holds open. Nor for an isolated book: the
		// CLI cannot block the network.
		if u, parseErr := url.Parse(src.url); parseErr == nil && u.Scheme == "file" && !sess.shared && !g.isolateNetwork {
			if fallbackErr := generatePDFViaChromeCLI(ctx, sess.chromePath, sess.runtimeDirs, u.Path, outputPath); fallbackErr == nil {
				g.stampMetadataFile(outputPath)
				return nil
			}
		}
		details := strings.TrimSpace(sess.output.String())
		if details != "" {
			return fmt.Errorf("failed to generate PDF with Chrome at %q: %w\nchrome output:\n%s", sess.chromePath, err, details)
		}
		return fmt.Errorf("failed to generate PDF with Chrome at %q: %w", sess.chromePath, err)
	}

	pdfBuf = g.printWithTOCPageNumbers(src, pdfBuf, firstHTML, cachePath, namedDestinationPages, func() ([]byte, error) {
		return g.printOnce(browserCtx, src.url)
	})

	// The page-number pass swallows its own errors by design, so a cancellation
	// during it would otherwise fall through and write the PDF anyway. A file on
	// disk looks current to make, to a deploy step and to the reader, so an
	// interrupted build must not leave one.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}

	pdfBuf = g.clearCoverHeaderFooter(pdfBuf)
	pdfBuf = g.stampMetadata(pdfBuf)

	// Atomic write: a partial write on a full volume must not truncate a
	// previously good PDF at outputPath (this error path skips the
	// cancellation-cleanup, so a corrupt file would otherwise be left in place).
	if err := utils.WriteFileAtomic(outputPath, pdfBuf, 0o644); err != nil {
		return fmt.Errorf("failed to write PDF file: %w", err)
	}

	return nil
}

// printWithTOCPageNumbers returns the finished document: firstPass when the
// page numbers it carries (none, or ones remembered from the previous build)
// are already right, otherwise a reprint with the page numbers read back from
// firstPass written into the table of contents.
//
// A printed table of contents is only useful with page numbers, and there is no
// way to know them before printing: CSS target-counter(), which would compute
// them during layout, is not implemented by Blink. So the document is printed
// once to find out which page each anchor landed on, and printed again with the
// numbers filled in. The page-number slots are already present and reserved in
// the first pass, so filling them cannot reflow the table and invalidate the
// numbers it now carries — which is also why a first pass printed with the
// right numbers already in place needs no second pass at all.
//
// pagesOf reads the page each anchor landed on from a printed document.
// firstHTML is the document the first pass printed; it differs from src.html
// (whose slots are empty) when remembered numbers were prefilled. cachePath,
// when set, receives the numbers for the next build. reprint prints a new
// document. Anything that goes wrong here leaves a correct document: the
// first pass when it carries no possibly-stale numbers, else a reprint with
// empty slots.
func (g *Generator) printWithTOCPageNumbers(src documentSource, firstPass []byte, firstHTML, cachePath string, pagesOf func([]byte) (map[string]int, error), reprint func() ([]byte, error)) []byte {
	if src.rewrite == nil || !hasTOCPageSlots(src.html) {
		return firstPass
	}
	reprintDoc := func(doc, why string) []byte {
		if err := src.rewrite(doc); err != nil {
			slog.Debug("Skipped PDF table-of-contents reprint", slog.String("reason", why), slog.Any("error", err))
			return firstPass
		}
		out, err := reprint()
		if err != nil {
			if firstHTML != src.html {
				slog.Warn("The table of contents may show page numbers from the previous build: the second print pass failed",
					slog.Any("error", err))
			} else {
				slog.Warn("Kept the table of contents without page numbers: the second print pass failed",
					slog.Any("error", err))
			}
			return firstPass
		}
		return out
	}

	pages, err := pagesOf(firstPass)
	if err != nil {
		slog.Debug("Skipped PDF table-of-contents page numbers", slog.Any("error", err))
		if firstHTML != src.html {
			// The prefilled numbers cannot be verified; do not ship them.
			return reprintDoc(src.html, "unverifiable cached page numbers")
		}
		return firstPass
	}
	numbered, filled := fillTOCPageNumbers(src.html, pages)
	if filled == 0 {
		slog.Debug("No table-of-contents entry matched a PDF destination")
	} else {
		saveTOCPages(cachePath, tocSlotPages(src.html, pages))
	}
	if numbered == firstHTML {
		if filled > 0 {
			slog.Debug("Table-of-contents page numbers unchanged since the last build; skipped the second print pass",
				slog.Int("entries", filled))
		}
		return firstPass
	}
	out := reprintDoc(numbered, "page numbers changed")
	slog.Debug("Filled PDF table-of-contents page numbers", slog.Int("entries", filled))
	return out
}

// printTimeoutError reports that Chrome ran past output.pdf_timeout.
//
// chromedp surfaces an expired deadline by canceling its inner context, so the
// error that came back was a bare "context canceled" — the same wording the
// Ctrl+C path produces. An author whose book simply needed more than two minutes
// waited out the limit, read "canceled", concluded something had crashed or that
// a stray keypress had killed the build, and had nothing to search for. Naming
// the setting is the whole point of this type.
type printTimeoutError struct {
	stage string // what was in progress, e.g. "rendering the PDF in Chrome"
	limit time.Duration
}

func (e *printTimeoutError) Error() string {
	// Config validation accepts 5..3600 seconds, so keep the suggestion inside
	// the range the user is allowed to write.
	suggested := min(max(int(e.limit.Seconds())*2, 5), 3600)
	return fmt.Sprintf("%s exceeded output.pdf_timeout (%s); raise it in book.yaml for a book this size (output.pdf_timeout: %d)",
		e.stage, e.limit, suggested)
}

// timeoutError returns a printTimeoutError when ctx died of its deadline rather
// than of an actual cancellation, and nil otherwise.
// describePrintError turns Chrome's print failures into something a book
// author can act on. Margins that leave no room for content come back as a bare
// CDP code ("content area is empty (-32602)") that names neither the setting
// nor the arithmetic behind it, so the reader had no way to know which value to
// change.
// syncBuffer is a bytes.Buffer guarded by a mutex. chromedp forwards the
// browser's merged stdout/stderr into this writer from a goroutine that lives
// as long as the browser process, so reading the collected diagnostics while
// Chrome is still running is a concurrent read/write. bytes.Buffer is not safe
// for that, and the race detector flags it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (g *Generator) describePrintError(err error) error {
	if strings.Contains(err.Error(), "content area is empty") {
		return fmt.Errorf("page margins leave no room for content: "+
			"left+right = %gmm and top+bottom = %gmm on a %g x %gmm page "+
			"(check output.margin_* and style.margin in book.yaml): %w",
			g.marginLeft+g.marginRight, g.marginTop+g.marginBottom,
			g.pageWidth, g.pageHeight, err)
	}
	return fmt.Errorf("chromedp print to PDF: %w", err)
}

func (g *Generator) timeoutError(ctx context.Context, stage string) error {
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil
	}
	return &printTimeoutError{stage: stage, limit: g.timeout}
}

// WithNetworkIsolation lets the print tab load nothing but the document, what
// the local server hands out with it, and the pinned Mermaid script: every
// other http, https, ws, ftp and file request is blocked, and the document is
// served with isolatedDocumentCSP so no frame can open another origin. It is
// meant for books from a source the user does not control. Without it, an
// <img>, <iframe> or script in such a book would make Chrome fetch loopback,
// intranet or cloud-metadata URLs during the build and could print what they
// return into the PDF. Remote Markdown images are downloaded and inlined
// before printing, so isolation costs them nothing.
func WithNetworkIsolation() GeneratorOption {
	return func(g *Generator) { g.isolateNetwork = true }
}

// isolationPatterns returns the Network.setBlockedURLs patterns that confine a
// tab to pageURL's origin. Chrome applies the first pattern a request matches,
// so the allowance for the document's own origin comes first. A document
// loaded from a file keeps file:// access, which its rewritten assets need.
func isolationPatterns(pageURL string) []*network.BlockPattern {
	var patterns []*network.BlockPattern
	schemes := []string{"http", "https", "ws", "wss", "ftp", "file"}
	if u, err := url.Parse(pageURL); err == nil {
		switch u.Scheme {
		case "http", "https":
			patterns = append(patterns, &network.BlockPattern{URLPattern: u.Scheme + "://" + u.Host + "/*", Block: false})
			patterns = append(patterns, &network.BlockPattern{URLPattern: utils.MermaidCDNURL, Block: false})
		case "file":
			schemes = schemes[:len(schemes)-1]
		}
	}
	for _, scheme := range schemes {
		patterns = append(patterns, &network.BlockPattern{URLPattern: blockAllPattern(scheme), Block: true})
	}
	return patterns
}

// isolatedDocumentCSP is the Content-Security-Policy an isolated document is
// served with. Being a response header, nothing in the book can loosen it. It
// covers what Network.setBlockedURLs does not: a frame on another site runs in
// its own process, outside the print tab's blocking, so frames are refused
// outright. The pinned Mermaid script is the one outside resource a PDF may
// load (for diagrams not drawn at build time), and it is integrity-checked.
var isolatedDocumentCSP = "default-src 'self' data: blob:; " +
	"script-src 'self' 'unsafe-inline' " + utils.MermaidCDNURL + "; " +
	"style-src 'self' 'unsafe-inline' data:; " +
	"connect-src 'self'; frame-src 'none'; child-src 'none'; object-src 'none'; " +
	"base-uri 'none'; form-action 'none'"

// blockAllPattern matches every URL of scheme. It has to spell out the port
// and path: in URLPattern constructor syntax a bare "http://*" leaves the path
// at its default and only matches "/" on each host.
func blockAllPattern(scheme string) string {
	if scheme == "file" {
		return "file://*/*"
	}
	return scheme + "://*:*/*"
}

// isolateTab applies isolationPatterns to the tab before it navigates.
func isolateTab(ctx context.Context, t *chromedp.Target, pageURL string) error {
	if _, err := cdp.Call(ctx, t, network.Enable, network.EnableParams{}); err != nil {
		return fmt.Errorf("enable network domain: %w", err)
	}
	if _, err := cdp.Call(ctx, t, network.SetBlockedURLs, network.SetBlockedURLsParams{URLPatterns: isolationPatterns(pageURL)}); err != nil {
		return fmt.Errorf("isolate print tab: %w", err)
	}
	return nil
}

// printOnce navigates to pageURL in an existing browser context and prints it.
// The configured timeout applies to each print pass, not to the browser
// session, so enabling the table-of-contents page-number pass does not make a
// book that used to fit inside pdf_timeout start failing.
func (g *Generator) printOnce(browserCtx context.Context, pageURL string) ([]byte, error) {
	ctx, timeoutCancel := context.WithTimeout(browserCtx, g.timeout)
	defer timeoutCancel()

	mmToInch := func(mm float64) float64 { return mm / 25.4 }

	pdfBuf, err := chromedp.Run(ctx, chromedp.Action[[]byte](func(ctx context.Context, t *chromedp.Target) ([]byte, error) {
		if g.isolateNetwork {
			if err := isolateTab(ctx, t, pageURL); err != nil {
				return nil, err
			}
		}
		if _, err := chromedp.Steps(
			chromedp.Navigate(pageURL),
			chromedp.WaitReady("body"),
		)(ctx, t); err != nil {
			return nil, err
		}

		res, err := cdp.Call(ctx, t, runtime.Evaluate, runtime.EvaluateParams{
			Expression:   mermaidWaitJS,
			AwaitPromise: new(true),
		})
		if err != nil {
			return nil, fmt.Errorf("mermaid wait evaluation: %w", err)
		}
		if res.ExceptionDetails != nil {
			slog.Warn("mermaid wait exception", slog.String("text", res.ExceptionDetails.Text))
		}
		if res.Result != nil && res.Result.Value != nil {
			g.reportMermaidStatus(string(res.Result.Value))
		}

		// Wait for all @font-face sources to finish loading.
		res, err = cdp.Call(ctx, t, runtime.Evaluate, runtime.EvaluateParams{
			Expression:   `document.fonts.ready.then(() => 'ok')`,
			AwaitPromise: new(true),
		})
		if res.ExceptionDetails != nil {
			slog.Warn("font loading exception", slog.String("text", res.ExceptionDetails.Text))
		}
		if err != nil {
			return nil, fmt.Errorf("font-face loading wait: %w", err)
		}

		// Log font loading diagnostics for CJK debugging. Non-fatal, and only
		// worth a round trip (innerText forces layout) when debug is on.
		if slog.Default().Enabled(ctx, slog.LevelDebug) {
			res, err := cdp.Call(ctx, t, runtime.Evaluate, runtime.EvaluateParams{
				Expression: `(function() {` +
					`var diag = {` +
					`  fontsLoaded: document.fonts.size,` +
					`  cjkAvailable: document.fonts.check('16px "CJK-Embedded"'),` +
					`  hasChinese: /[\u4e00-\u9fff]/.test(document.body.innerText.substring(0,1000)),` +
					`  bodyFont: getComputedStyle(document.body).fontFamily.substring(0,150),` +
					`  codeFont: document.querySelector('code') ? getComputedStyle(document.querySelector('code')).fontFamily.substring(0,150) : 'no-code-element'` +
					`};` +
					// Check all loaded font faces for CJK-related entries
					`var cjkFonts = [];` +
					`document.fonts.forEach(function(f) {` +
					`  if (f.family.indexOf('CJK') >= 0 || f.status !== 'unloaded') {` +
					`    cjkFonts.push(f.family + ':' + f.status);` +
					`  }` +
					`});` +
					`diag.fontFaces = cjkFonts.join(', ');` +
					`return JSON.stringify(diag);` +
					`})()`,
			})
			if err == nil && res.Result != nil && res.Result.Value != nil {
				slog.Debug("PDF font diagnostics", slog.String("info", string(res.Result.Value)))
			}
		}

		// Force a full compositor paint pass before generating the PDF.
		if _, err := chromedp.CaptureScreenshot()(ctx, t); err != nil {
			return nil, err
		}

		params := page.PrintToPDFParams{
			PaperWidth:              mmToInch(g.pageWidth),
			PaperHeight:             mmToInch(g.pageHeight),
			MarginLeft:              new(mmToInch(g.marginLeft)),
			MarginRight:             new(mmToInch(g.marginRight)),
			MarginTop:               new(mmToInch(g.marginTop)),
			MarginBottom:            new(mmToInch(g.marginBottom)),
			PrintBackground:         new(g.printBackground),
			DisplayHeaderFooter:     new(g.displayHeaderFooter),
			PreferCSSPageSize:       new(true),
			GenerateDocumentOutline: new(g.generateDocumentOutline),
			GenerateTaggedPDF:       new(g.generateTaggedPDF),
		}
		if g.displayHeaderFooter {
			params.HeaderTemplate = "<span></span>"
			if g.headerTemplate != "" {
				params.HeaderTemplate = g.headerTemplate
			}
			// The empty footer suppresses Chrome's default (URL + page number).
			params.FooterTemplate = "<span></span>"
			if g.footerTemplate != "" {
				params.FooterTemplate = g.footerTemplate
			}
		}
		pdf, err := cdp.Call(ctx, t, page.PrintToPDF, params)
		if err != nil {
			// Chrome reports margins that leave no room for content as a
			// bare CDP code. Name the settings and the arithmetic instead,
			// so the reader knows which value to change.
			return nil, g.describePrintError(err)
		}
		return pdf.Data, nil
	}))
	if err != nil {
		if timeoutErr := g.timeoutError(ctx, "rendering the PDF in Chrome"); timeoutErr != nil {
			return nil, timeoutErr
		}
		return nil, err
	}
	return pdfBuf, nil
}

// clearCoverHeaderFooter removes the running head and folio Chrome printed on
// the cover. Like the metadata rewrite below it is a finishing touch, so a
// document it cannot confidently edit is returned untouched with a debug note:
// a cover carrying a stray "Page 1 of 17" is a blemish, while a mis-edited
// content stream would be a broken book.
func (g *Generator) clearCoverHeaderFooter(data []byte) []byte {
	if !g.coverPage || !g.displayHeaderFooter {
		return data
	}
	stripped, err := StripCoverHeaderFooter(data)
	if err != nil {
		slog.Debug("Kept the print header and footer on the cover page", slog.Any("error", err))
		return data
	}
	return stripped
}

// stampMetadata rewrites the /Info dictionary of a freshly printed PDF.
// Metadata is a nicety, not a build requirement, so a document this rewriter
// cannot parse is returned untouched with a debug note rather than failing the
// build.
func (g *Generator) stampMetadata(data []byte) []byte {
	stamped, err := SetDocumentInfo(data, g.metadata, buildTime())
	if err != nil {
		slog.Debug("Skipped PDF metadata rewrite", slog.Any("error", err))
		return data
	}
	return stamped
}

// stampMetadataFile applies stampMetadata to an already-written PDF.
func (g *Generator) stampMetadataFile(path string) {
	data, err := os.ReadFile(path) //nolint:gosec // path is the build's own output file
	if err != nil {
		slog.Debug("Skipped PDF metadata rewrite", slog.Any("error", err))
		return
	}
	stamped := g.stampMetadata(data)
	if len(stamped) == len(data) && bytes.Equal(stamped, data) {
		return
	}
	// Atomic rewrite: on failure the already-written, valid (un-stamped) PDF is
	// left in place rather than truncated.
	if err := utils.WriteFileAtomic(path, stamped, 0o644); err != nil {
		slog.Debug("Failed to write PDF metadata", slog.Any("error", err))
	}
}

// checkChromiumAvailable verifies that Chrome or Chromium is installed.
// It first checks the MDPRESS_CHROME_PATH environment variable, then looks
// for common Chrome/Chromium executables in PATH and standard install locations.
func (g *Generator) checkChromiumAvailable() error {
	if _, err := resolveChromiumPath(); err != nil {
		return fmt.Errorf("chromium not available: %w", err)
	}
	return nil
}

// CheckChromiumAvailable reports whether Chrome or Chromium is installed.
func CheckChromiumAvailable() error {
	return NewGenerator().checkChromiumAvailable()
}

func resolveChromiumPath() (string, error) {
	if envPath := strings.TrimSpace(os.Getenv("MDPRESS_CHROME_PATH")); envPath != "" {
		if _, err := os.Stat(envPath); err == nil {
			return envPath, nil
		}
		return "", fmt.Errorf("MDPRESS_CHROME_PATH is set to %q but the file does not exist", envPath)
	}
	if envPath := strings.TrimSpace(os.Getenv("CHROME_BIN")); envPath != "" {
		if _, err := os.Stat(envPath); err == nil {
			return envPath, nil
		}
		return "", fmt.Errorf("CHROME_BIN is set to %q but the file does not exist", envPath)
	}

	for _, exe := range chromiumExecutableCandidates {
		if path, err := exec.LookPath(exe); err == nil {
			return path, nil
		}
	}

	for _, p := range chromiumInstallPaths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}

	return "", errors.New(
		"Chrome/Chromium was not found. Install one of the following:\n" +
			"  macOS:   brew install chromium or install Google Chrome\n" +
			"  Ubuntu:  sudo apt install chromium-browser\n" +
			"  Windows: install Google Chrome (https://www.google.com/chrome/)\n" +
			"  Or set MDPRESS_CHROME_PATH to a custom Chrome/Chromium path")
}

func chromiumAllocatorOptions(execPath string, runtime chromiumRuntimeDirs, output io.Writer) []chromedp.ExecAllocatorOption {
	opts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	opts = append(opts,
		chromedp.ExecPath(execPath),
		chromedp.UserDataDir(runtime.userData),
		chromedp.Env(chromiumRuntimeEnv(runtime)...),
		chromedp.Flag("allow-file-access-from-files", true),
		chromedp.Flag("disable-crash-reporter", true),
		chromedp.Flag("noerrdialogs", true),
		// Disable font hinting so that CJK glyphs render correctly in headless mode.
		// Without this flag some Chrome builds apply hinting that breaks CJK outlines
		// and the characters appear as blank squares in the generated PDF.
		chromedp.Flag("font-render-hinting", "none"),
	)
	if output != nil {
		opts = append(opts, chromedp.CombinedOutput(output))
	}

	for name, value := range parseChromiumFlags(os.Getenv("CHROME_FLAGS")) {
		opts = append(opts, chromedp.Flag(name, value))
	}

	return opts
}

func parseChromiumFlags(raw string) map[string]any {
	flags := make(map[string]any)
	for _, item := range strings.Fields(raw) {
		flag, ok := strings.CutPrefix(item, "--")
		if !ok || flag == "" {
			continue
		}

		// Extract the flag name (before '=' if present)
		flagName := flag
		if parts := strings.SplitN(flag, "=", 2); len(parts) == 2 {
			flagName = parts[0]
		}

		// Validate against allowlist
		if !allowedChromiumFlags[flagName] {
			sanitized := newlineStripper.Replace(flagName)
			slog.Warn("Rejecting disallowed Chromium flag", slog.String("flag", sanitized))
			continue
		}

		// Parse the flag value
		if parts := strings.SplitN(flag, "=", 2); len(parts) == 2 {
			switch strings.ToLower(parts[1]) {
			case "true":
				flags[parts[0]] = true
			case "false":
				flags[parts[0]] = false
			default:
				flags[parts[0]] = parts[1]
			}
			continue
		}
		flags[flag] = true
	}
	return flags
}

// filterChromiumCLIFlags filters command-line arguments from CHROME_FLAGS environment variable
// to only include allowlisted flags, preventing command injection.
func filterChromiumCLIFlags(flagsString string) []string {
	var filtered []string
	for _, item := range strings.Fields(flagsString) {
		flag, ok := strings.CutPrefix(item, "--")
		if !ok || flag == "" {
			continue
		}

		// Extract the flag name (before '=' if present)
		flagName := flag
		if parts := strings.SplitN(flag, "=", 2); len(parts) == 2 {
			flagName = parts[0]
		}

		// Validate against allowlist
		if !allowedChromiumFlags[flagName] {
			sanitized := newlineStripper.Replace(flagName)
			slog.Warn("Rejecting disallowed Chromium flag", slog.String("flag", sanitized))
			continue
		}

		filtered = append(filtered, item)
	}
	return filtered
}

// staleChromiumRuntimeAge is how long a run-* directory must sit untouched
// before the next PDF build deletes it. pdf_timeout caps a single Chrome run at
// one hour, so half a day of no activity means the build that owned the
// directory is gone — while leaving enough slack that a still-running build can
// never have its profile pulled out from under it.
const staleChromiumRuntimeAge = 12 * time.Hour

// pruneStaleChromiumRuntimeDirs removes run-* directories abandoned by builds
// that never reached their deferred cleanup: an OOM kill, a canceled CI job,
// kill -9, a machine crash. Nothing else ever collected them — the cache sweep
// walks parsed-chapters only — so they piled up at a few megabytes each for the
// life of the machine, visible in `mdpress cache info` but removable only by a
// manual `mdpress cache clear`.
//
// Age, not process liveness, decides: PIDs get reused, and every portable way to
// ask whether one is still alive is wrong somewhere. Failures are logged at debug
// and otherwise ignored, because a PDF build must not fail over housekeeping.
func pruneStaleChromiumRuntimeDirs(rootBase string, now time.Time) {
	entries, err := os.ReadDir(rootBase)
	if err != nil {
		slog.Debug("Failed to scan Chrome runtime dirs", slog.String("dir", rootBase), slog.Any("error", err))
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "run-") {
			continue
		}
		info, err := entry.Info()
		if err != nil || now.Sub(info.ModTime()) < staleChromiumRuntimeAge {
			continue
		}
		dir := filepath.Join(rootBase, entry.Name())
		if err := os.RemoveAll(dir); err != nil {
			slog.Debug("Failed to remove stale Chrome runtime dir", slog.String("dir", dir), slog.Any("error", err))
			continue
		}
		slog.Debug("Removed stale Chrome runtime dir", slog.String("dir", dir))
	}
}

func prepareChromiumRuntimeDirs() (chromiumRuntimeDirs, error) {
	rootBase := filepath.Join(utils.CacheRootDir(), "chrome-runtime")
	if utils.CacheDisabled() {
		rootBase = filepath.Join(os.TempDir(), "mdpress-chrome-runtime")
	}
	if err := os.MkdirAll(rootBase, 0o755); err != nil {
		return chromiumRuntimeDirs{}, fmt.Errorf("create chrome runtime base dir: %w", err)
	}
	pruneStaleChromiumRuntimeDirs(rootBase, time.Now())

	root, err := os.MkdirTemp(rootBase, "run-*")
	if err != nil {
		return chromiumRuntimeDirs{}, fmt.Errorf("create chrome runtime temp dir: %w", err)
	}

	runtime := chromiumRuntimeDirs{
		root:      root,
		homeDir:   filepath.Join(root, "home"),
		userData:  filepath.Join(root, "user-data"),
		tmpDir:    filepath.Join(root, "tmp"),
		xdgConfig: filepath.Join(root, "xdg-config"),
		xdgCache:  filepath.Join(root, "xdg-cache"),
		cleanup: func() {
			if err := os.RemoveAll(root); err != nil {
				slog.Debug("Failed to clean up Chrome runtime directory", slog.String("dir", root), slog.Any("error", err))
			}
		},
	}
	for _, dir := range []string{runtime.homeDir, runtime.userData, runtime.tmpDir, runtime.xdgConfig, runtime.xdgCache} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			runtime.cleanup()
			return chromiumRuntimeDirs{}, fmt.Errorf("create chrome runtime subdir %q: %w", filepath.Base(dir), err)
		}
	}
	return runtime, nil
}

func chromiumRuntimeEnv(runtime chromiumRuntimeDirs) []string {
	// Do not override HOME: on macOS Chrome uses NSHomeDirectory() (from the passwd
	// database, not the $HOME env var) for its font metrics cache. Overriding HOME
	// does not provide meaningful isolation because --user-data-dir already isolates
	// Chrome's profile, but it can prevent Chrome from finding cached font metrics,
	// causing CJK characters to appear blank in the generated PDF.
	// Do not override XDG_CACHE_HOME: fontconfig stores its glyph/font cache there;
	// pointing it at an empty directory forces a full rescan on every PDF run which
	// can exceed the rendering timeout and leave CJK characters unresolved.
	return []string{
		"TMPDIR=" + runtime.tmpDir,
		"XDG_CONFIG_HOME=" + runtime.xdgConfig,
	}
}

// generatePDFViaChromeCLI is the last-resort path when chromedp cannot drive
// Chrome. It inherits ctx so the fallback is as interruptible as the main
// render: exec.CommandContext kills the browser when the caller cancels.
func generatePDFViaChromeCLI(ctx context.Context, chromePath string, runtime chromiumRuntimeDirs, htmlFilePath, outputPath string) error {
	fileURL := (&url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(htmlFilePath),
	}).String()
	tmpOutput := outputPath + ".tmp"
	if err := os.Remove(tmpOutput); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Debug("Failed to remove temporary PDF output file", slog.String("file", tmpOutput), slog.Any("error", err))
	}

	args := []string{
		"--headless",
		"--disable-gpu",
		"--allow-file-access-from-files",
		"--disable-crash-reporter",
		"--noerrdialogs",
		"--print-to-pdf=" + tmpOutput,
		"--no-pdf-header-footer",
		"--user-data-dir=" + runtime.userData,
	}
	args = append(args, filterChromiumCLIFlags(os.Getenv("CHROME_FLAGS"))...)
	args = append(args, fileURL)

	runCtx, cancel := context.WithTimeout(ctx, chromiumPrintTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, chromePath, args...)
	cmd.Env = append(os.Environ(), chromiumRuntimeEnv(runtime)...)
	// Limit captured output to prevent OOM from misbehaving Chrome process.
	const maxChromeOutput = 10 << 20 // 10 MB
	var combinedBuf bytes.Buffer
	lw := &utils.LimitedWriter{W: &combinedBuf, N: maxChromeOutput}
	cmd.Stdout = lw
	cmd.Stderr = lw
	err := cmd.Run()
	if err != nil {
		_ = os.Remove(tmpOutput) // clean up temp file on failure
		details := strings.TrimSpace(combinedBuf.String())
		if details != "" {
			return fmt.Errorf("chrome CLI fallback failed: %w\nchrome output:\n%s", err, details)
		}
		return fmt.Errorf("chrome CLI fallback failed: %w", err)
	}
	info, err := os.Stat(tmpOutput)
	if err != nil || info.Size() == 0 {
		_ = os.Remove(tmpOutput) // clean up empty/missing temp file
		return errors.New("chrome CLI fallback did not produce a PDF")
	}
	if err := os.Rename(tmpOutput, outputPath); err != nil {
		_ = os.Remove(tmpOutput) // clean up temp file on rename failure
		return fmt.Errorf("failed to finalize fallback PDF output: %w", err)
	}
	return nil
}
