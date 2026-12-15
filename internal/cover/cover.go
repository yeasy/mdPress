// Package cover generates and renders book cover pages.
// It builds a styled HTML cover from book metadata such as title, author, and version.
package cover

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/yeasy/mdpress/internal/colorutil"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/pkg/utils"
)

// defaultCoverBg is the deep navy used for the default cover background when
// the book does not configure book.cover.background or book.cover.image and
// the active theme has no cover palette of its own (technical, custom, or nil
// themes). It gives the out-of-the-box cover a premium, professionally-typeset
// look.
const defaultCoverBg = "#102a43"

// defaultCoverFontFamily is the cover font stack used when no theme is set
// (or the theme does not define a font family).
const defaultCoverFontFamily = `-apple-system, BlinkMacSystemFont, "Segoe UI", "Noto Sans SC", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "WenQuanYi Micro Hei", sans-serif`

// cssFontFamilySafe rejects font-family values containing characters that
// could break out of a CSS property declaration (mirrors theme validation).
var cssFontFamilySafe = regexp.MustCompile(`^[^;{}<>\\]*$`)

// CoverGenerator builds the HTML cover page.
type CoverGenerator struct {
	meta config.BookMeta
	// thm is the active document theme; may be nil, in which case the
	// generator falls back to its built-in defaults.
	thm *theme.Theme
}

// NewCoverGenerator creates a new cover generator from book metadata and the
// active theme (nil theme falls back to built-in defaults).
func NewCoverGenerator(meta config.BookMeta, thm *theme.Theme) *CoverGenerator {
	return &CoverGenerator{
		meta: meta,
		thm:  thm,
	}
}

// coverDefaults returns the theme-derived cover styling: the default
// background color (used when neither cover.background nor cover.image is
// configured), the text ink for dark backgrounds, and the ink for light
// backgrounds. Each built-in theme gets a cover that harmonizes with its
// interior pages; custom and nil themes fall back to the navy default.
func coverDefaults(thm *theme.Theme) (defaultBg, darkInk, lightInk string) {
	name := ""
	if thm != nil {
		name = thm.Name
	}
	switch name {
	case "elegant":
		// Deep warm brown-burgundy with cream ink, matching elegant's warm
		// cream serif pages (#FFFBF0 / #3E2723).
		return "#33261D", "#F5EDDF", "#3E2723"
	case "minimal":
		// Light neutral background with near-black ink for the clean,
		// whitespace-heavy minimal look.
		return "#FAFAFA", "#F6F8FC", "#111111"
	default:
		// technical, custom, or nil theme: the deep navy publication cover.
		return defaultCoverBg, "#f6f8fc", "#14304a"
	}
}

// Style is shared by the print cover, EPUB title page and library thumbnail.
type Style struct {
	Background, Ink, FontFamily string
	Light                       bool
}

// ResolveStyle uses the theme unless the author supplies a color or artwork.
// A background image uses light ink, independent of the theme's paper color.
func ResolveStyle(thm *theme.Theme, background string, hasImage bool) Style {
	bg, darkInk, lightInk := coverDefaults(thm)
	if color := strings.TrimSpace(background); colorutil.IsSafeColor(color) {
		bg = color
	} else if hasImage {
		bg = ""
	}
	style := Style{Background: bg, Ink: darkInk, FontFamily: defaultCoverFontFamily, Light: colorutil.IsLight(bg)}
	if style.Light {
		style.Ink = lightInk
	}
	if thm != nil && thm.FontFamily != "" && cssFontFamilySafe.MatchString(thm.FontFamily) {
		style.FontFamily = thm.FontFamily
	}
	return style
}

// RenderHTML returns a self-contained HTML cover page.
func (cg *CoverGenerator) RenderHTML() string {
	lang := cg.meta.Language
	if lang == "" {
		lang = "en"
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>%s</title>
  <style>body { margin: 0; }</style>
%s</head>
<body>
  <div class="cover-page">
%s  </div>
</body>
</html>
`, utils.EscapeHTML(lang), utils.EscapeHTML(cg.meta.Title), cg.renderStyles(), cg.renderCoverContent())
}

// RenderFragment leaves document structure and the page box to the PDF
// template. Its CSS must not reset the margins, type or colors of the book.
func (cg *CoverGenerator) RenderFragment() string {
	return cg.renderStyles() + cg.renderCoverContent()
}

func (cg *CoverGenerator) renderStyles() string {
	style := ResolveStyle(cg.thm, cg.meta.Cover.Background, cg.meta.Cover.Image != "")
	background := "background-color: " + style.Background + ";"
	if style.Background == "" {
		background = fmt.Sprintf("background-image: url('%s'); background-size: cover; background-position: center;", escapeURL(cg.meta.Cover.Image))
	}
	divider := "rgba(255, 255, 255, 0.5)"
	if style.Light {
		divider = "#D4D4D4"
	}
	return fmt.Sprintf(`  <style>
    .cover-page {
      box-sizing: border-box;
      width: 100%%;
      height: 100vh;
      padding: 10vh 10%%;
      %s
      color: %s;
      font-family: %s;
      page-break-after: always;
    }
    .cover-content {
      display: flex;
      flex-direction: column;
      width: 100%%;
      height: 100%%;
      text-align: left;
      overflow-wrap: anywhere;
      line-height: 1.45;
    }
    .cover-divider {
      width: 14%%;
      height: 0.45vh;
      background-color: %s;
      margin-bottom: auto;
    }
    .cover-title {
      font-size: clamp(32px, 7.8vw, 64px);
      font-weight: 700;
      letter-spacing: 0.01em;
      line-height: 1.23;
      text-wrap: balance;
    }
    .cover-subtitle {
      margin-top: 1em;
      font-size: clamp(18px, 3.5vw, 26px);
      text-wrap: balance;
      opacity: 0.86;
    }
    .cover-metadata {
      margin-top: auto;
      padding-top: 12vh;
      display: flex;
      flex-wrap: wrap;
      gap: 0.6em 1.8em;
      font-size: clamp(14px, 2.1vw, 17px);
      font-variant-numeric: lining-nums tabular-nums;
    }
    .cover-author {
      width: 100%%;
      font-size: 1.45em;
      font-weight: 600;
      margin-bottom: 0.25em;
    }
    .cover-meta-label {
      font-size: 0.8em;
      font-weight: 400;
      margin-right: 0.6em;
      opacity: 0.76;
    }
  </style>
`, background, style.Ink, style.FontFamily, divider)
}

// Labels returns localized labels for the cover page metadata.
func Labels(lang string) (author, version, date string) {
	if strings.HasPrefix(lang, "zh") {
		return "作者", "版本", "日期"
	}
	if strings.HasPrefix(lang, "ja") {
		return "著者", "バージョン", "日付"
	}
	if strings.HasPrefix(lang, "ko") {
		return "저자", "버전", "날짜"
	}
	return "Author", "Version", "Date"
}

// renderCoverContent builds the cover page HTML structure.
func (cg *CoverGenerator) renderCoverContent() string {
	var buf strings.Builder

	labelAuthor, labelVersion, labelDate := Labels(cg.meta.Language)

	buf.WriteString(`    <div class="cover-content">` + "\n")

	buf.WriteString(`      <div class="cover-divider"></div>` + "\n")

	// Title — use <div> instead of <h1> so Chrome's GenerateDocumentOutline
	// does not create a PDF bookmark for the cover title. The chapter template
	// already produces an <h1> for the first chapter; when that chapter's title
	// matches the book title (common for README/preface), an <h1> here would
	// create a duplicate bookmark entry.
	if cg.meta.Title != "" {
		fmt.Fprintf(&buf, `      <div class="cover-title">%s</div>`+"\n", utils.EscapeHTML(cg.meta.Title))
	}

	// Subtitle — same rationale: keep out of the document outline.
	if cg.meta.Subtitle != "" {
		fmt.Fprintf(&buf, `      <div class="cover-subtitle">%s</div>`+"\n", utils.EscapeHTML(cg.meta.Subtitle))
	}

	// Metadata
	buf.WriteString(`      <div class="cover-metadata">` + "\n")

	// Author
	if cg.meta.Author != "" {
		buf.WriteString(`        <div class="cover-meta-item cover-author">` + "\n")
		fmt.Fprintf(&buf, `          <span class="cover-meta-label">%s</span>`+"\n", labelAuthor)
		fmt.Fprintf(&buf, `          <span>%s</span>`+"\n", utils.EscapeHTML(cg.meta.Author))
		buf.WriteString(`        </div>` + "\n")
	}

	// Version
	if cg.meta.Version != "" {
		buf.WriteString(`        <div class="cover-meta-item">` + "\n")
		fmt.Fprintf(&buf, `          <span class="cover-meta-label">%s</span>`+"\n", labelVersion)
		fmt.Fprintf(&buf, `          <span>%s</span>`+"\n", utils.EscapeHTML(cg.meta.Version))
		buf.WriteString(`        </div>` + "\n")
	}

	// Date
	currentDate := time.Now().Format("2006-01-02")
	buf.WriteString(`        <div class="cover-meta-item">` + "\n")
	fmt.Fprintf(&buf, `          <span class="cover-meta-label">%s</span>`+"\n", labelDate)
	fmt.Fprintf(&buf, `          <span>%s</span>`+"\n", currentDate)
	buf.WriteString(`        </div>` + "\n")

	buf.WriteString(`      </div>` + "\n")

	buf.WriteString(`    </div>` + "\n")

	return buf.String()
}

// urlReplacer escapes URL-sensitive characters for CSS url() context.
// Pre-compiled to avoid allocation on every call.
var urlReplacer = strings.NewReplacer(
	`'`, "%27",
	`"`, "%22",
	`)`, "%29",
	`(`, "%28",
	`;`, "%3B",
	`#`, "%23",
	`?`, "%3F",
	"\n", "%0A",
	"\r", "%0D",
	`\`, "%5C",
)

// escapeURL escapes URL-sensitive characters for CSS url() context.
// It also rejects dangerous URI schemes (javascript:, vbscript:, data:).
func escapeURL(u string) string {
	lower := strings.ToLower(strings.TrimSpace(u))
	if strings.HasPrefix(lower, "javascript:") ||
		strings.HasPrefix(lower, "vbscript:") ||
		strings.HasPrefix(lower, "data:") {
		return ""
	}
	return urlReplacer.Replace(u)
}
