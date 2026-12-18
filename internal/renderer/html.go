// Package renderer assembles individual parts into the final HTML document.
// It uses html/template for safe HTML rendering, combining theme CSS, cover, TOC, and chapter content.
package renderer

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/pkg/utils"
)

// HTMLRenderer assembles individual parts into the final HTML document.
type HTMLRenderer struct {
	config *config.BookConfig
	theme  *theme.Theme
	tmpl   *template.Template
}

// ChapterHTML represents the HTML content of a single chapter.
type ChapterHTML struct {
	Title string // Chapter title
	// Number is the generated number shown before the title ("Chapter 3",
	// "3.2"), empty when the chapter takes none or carries its own.
	Number      string
	ID          string       // Chapter unique identifier
	TitleAnchor string       // Source heading ID replaced by the rendered chapter title.
	Content     string       // Chapter HTML content
	Depth       int          // Chapter depth in book structure (0-based)
	Headings    []NavHeading // Heading tree within the chapter, used for navigation
	// Section is the group label this chapter starts (SUMMARY.md "## Heading"
	// lines, or book.yaml `section:`). The site sidebar has always rendered
	// it; ePub and PDF dropped it, flattening a grouped book into one list.
	Section string
}

// NumberedTitle returns the title as a reader sees it in plain text, with
// its generated number in front.
func (c ChapterHTML) NumberedTitle() string { return NumberedTitle(c.Number, c.Title) }

// NumberedTitle puts a generated number before a title.
func NumberedTitle(number, title string) string {
	if number == "" {
		return title
	}
	return number + " " + title
}

// NavHeading represents a navigation heading tree within a chapter.
type NavHeading struct {
	Title    string
	Number   string // Generated section number, shown before the title.
	ID       string
	Children []NavHeading
}

// RenderParts contains the individual parts to be rendered.
type RenderParts struct {
	MathCache    katex.SpanCache // Optional reuse for the live preview download.
	CoverHTML    string          // Cover page HTML
	TOCHTML      string          // Table of contents HTML
	ChaptersHTML []ChapterHTML   // All chapters
	CustomCSS    string          // Custom CSS
}

// Template data structure.
type templateData struct {
	Title            string
	Author           string
	Language         string
	CSS              template.CSS
	CoverHTML        template.HTML
	TOCHTML          template.HTML
	Chapters         []templateChapter
	HeaderText       string
	FooterText       string
	Watermark        string
	WatermarkOpacity float64
	// NeedsMermaid is set when a diagram was left for the browser to draw
	// (build-time rendering was unavailable or rejected it); only then does
	// the document load the Mermaid script.
	NeedsMermaid bool
}

type templateChapter struct {
	Depth int
	// Level is the PDF outline level of the chapter title: 1, or deeper for
	// a chapter nested in the book's outline.
	Level   int
	Head    *runningHead
	Title   string
	Number  string
	ID      string
	Content template.HTML
}

// NewHTMLRenderer creates a new HTML renderer for assembling book content.
func NewHTMLRenderer(cfg *config.BookConfig, thm *theme.Theme) (*HTMLRenderer, error) {
	if cfg == nil {
		return nil, errors.New("config must not be nil")
	}
	tmpl, err := newPDFTemplate(utils.ResolveCDNPlaceholders)
	if err != nil {
		return nil, fmt.Errorf("failed to parse HTML template: %w", err)
	}

	return &HTMLRenderer{
		config: cfg,
		theme:  thm,
		tmpl:   tmpl,
	}, nil
}

// Render assembles all parts into a complete HTML document.
func (r *HTMLRenderer) Render(parts *RenderParts) (string, error) {
	if parts == nil {
		return "", errors.New("render parts cannot be nil")
	}

	// Assemble CSS: theme CSS + custom CSS + print CSS.
	fullCSS := r.buildFullCSS(parts.CustomCSS)

	// Every chapter lands in one document here, but heading ids are only unique
	// per chapter, so two chapters that both have "## Overview" mint the same
	// id. Chrome records a single destination for it, and the printed table of
	// contents then gives the second entry the first chapter's page number and
	// links there too — while the PDF bookmarks, built from the headings
	// themselves, show the right page, so the document contradicts itself.
	// Make the ids unique document-wide and remap the TOC to match.
	namespacer := newAnchorNamespacer()
	namespacer.printPDF = true
	for _, ch := range parts.ChaptersHTML {
		namespacer.ReserveChapter(ch.ID, ch.TitleAnchor)
	}

	// Convert chapter data.
	contents := make([]string, len(parts.ChaptersHTML))
	for i, ch := range parts.ChaptersHTML {
		namespacer.MarkChapter(ch.ID)
		contents[i], _ = namespacer.Rewrite(ch.ID, ch.Content)
	}
	// Cross-chapter links can only be resolved once every chapter's ids are
	// known: a link may point forward into a chapter not yet namespaced.
	chapters := make([]templateChapter, len(parts.ChaptersHTML))
	var mathMarkup []string
	mathDoc := katex.Document{Cache: parts.MathCache}
	for i, ch := range parts.ChaptersHTML {
		content := namespacer.ResolveLinks(contents[i])
		// Typeset math now, in Go, the way the ePub and single-file HTML do.
		// The PDF used to fetch KaTeX from a CDN at print time, without an
		// integrity check, and Chrome was never told to wait for it: a slow
		// network printed raw LaTeX with no warning at all.
		if strings.Contains(content, `class="math math-`) {
			rendered, mathErrs := mathDoc.RenderMathSpans(content)
			for _, mathErr := range mathErrs {
				slog.Warn("Formula could not be rendered; KaTeX will show it as an error",
					slog.String("chapter", ch.Title), slog.String("error", mathErr.Error()))
			}
			content = rendered
			mathMarkup = append(mathMarkup, content)
		}
		if ch.Depth > 0 {
			content = nestHeadings(content, ch.Depth)
		}
		chapters[i] = templateChapter{
			Depth:   ch.Depth,
			Level:   ch.Depth + 1,
			Title:   ch.Title,
			Number:  ch.Number,
			ID:      namespacer.chapterDest(ch.ID),
			Content: template.HTML(content),
		}
	}
	setRunningHeads(r.config, chapters)
	// The KaTeX stylesheet carries its fonts as data URIs, so only a book
	// with a formula pays for it.
	if len(mathMarkup) > 0 {
		mathCSS, err := katexInlineStylesheet(mathMarkup...)
		if err != nil {
			return "", fmt.Errorf("failed to inline KaTeX stylesheet: %w", err)
		}
		fullCSS = mathCSS + "\n" + fullCSS
	}
	tocHTML := namespacer.RemapTOC(parts.TOCHTML, r.config.Output.TOCMaxDepth)

	// Build header and footer text.
	headerText := r.config.Style.Header.Left
	footerText := r.config.Style.Footer.Center

	// Clamp watermark opacity to [0.0, 1.0] for defense-in-depth.
	opacity := r.config.Output.WatermarkOpacity
	if opacity < 0 {
		opacity = 0
	} else if opacity > 1 {
		opacity = 1
	}

	data := templateData{
		Title:            r.config.Book.Title,
		Author:           r.config.Book.Author,
		Language:         r.config.Book.Language,
		CSS:              template.CSS(fullCSS),
		CoverHTML:        template.HTML(parts.CoverHTML),
		TOCHTML:          template.HTML(tocHTML),
		Chapters:         chapters,
		HeaderText:       headerText,
		FooterText:       footerText,
		Watermark:        r.config.Output.Watermark,
		WatermarkOpacity: opacity,
		NeedsMermaid:     chaptersNeedMermaid(parts.ChaptersHTML),
	}

	var result strings.Builder
	if err := r.tmpl.Execute(&result, data); err != nil {
		return "", fmt.Errorf("failed to render HTML template: %w", err)
	}

	return result.String(), nil
}

// buildFullCSS assembles the complete CSS.
func (r *HTMLRenderer) buildFullCSS(customCSS string) string {
	var css strings.Builder

	// Theme CSS.
	if r.theme != nil {
		css.WriteString(r.theme.ToCSS())
		css.WriteString("\n")
		// ToCSS()'s body margin is a page margin, but @page already owns the
		// page box in a paged medium, so the two stacked: `margin_left: 30mm`
		// printed as 50mm. Keep the same measure with and without a cover.
		// Comes before the custom CSS so users still keep the final say.
		css.WriteString("body {\n  margin: 0;\n}\n\n")
		// Class-based syntax-highlighting stylesheet (light; PDF has no dark mode).
		css.WriteString(markdown.HighlightCSSLight(r.theme.CodeTheme))
		css.WriteString("\n")
	}

	// Custom CSS (sanitized to prevent style-tag breakout).
	if customCSS != "" {
		css.WriteString(utils.SanitizeCSS(customCSS))
		css.WriteString("\n")
	}

	// Print CSS.
	css.WriteString(r.buildPrintCSS())

	return css.String()
}

// buildPrintCSS generates print-related CSS rules.
func (r *HTMLRenderer) buildPrintCSS() string {
	var css strings.Builder

	pageSize := r.config.Style.PageSize
	if pageSize == "" {
		pageSize = "A4"
	}
	// Defense-in-depth: validate at point of use, not just config load time.
	if !config.IsValidPageSize(pageSize) {
		pageSize = "A4"
	}

	margins := ResolveMargins(r.config)

	// A cover is artwork printed to the edge of the sheet, so page one gets no
	// page box. Without a cover, page one is the table of contents or the first
	// chapter and needs the book's margins like any other page — zeroing them
	// there printed the first page edge to edge. The rule is emitted either way
	// because the template carries an unconditional `@page :first { margin: 0 }`
	// that this stylesheet has to override.
	firstPageMargin := fmt.Sprintf("%.0fmm %.0fmm %.0fmm %.0fmm",
		margins.Top, margins.Right, margins.Bottom, margins.Left)
	if r.config.Output.Cover {
		firstPageMargin = "0"
	}

	fmt.Fprintf(&css, `
@page {
  size: %s;
  margin: %.0fmm %.0fmm %.0fmm %.0fmm;
}

@page :first {
  margin: %s;
}

.chapter {
  page-break-before: always;
}

.cover-page {
  page-break-after: always;
}

.toc-page {
  page-break-after: always;
}
`, pageSize,
		margins.Top,
		margins.Right,
		margins.Bottom,
		margins.Left,
		firstPageMargin)

	// Build-time diagrams are inline <svg>, which the img rule does not reach:
	// a tall flowchart was sliced across pages. Cap them the same way and keep
	// them whole; the viewBox scales the drawing to the capped box.
	capMM := printableImageHeightMM(pageSize, margins)
	fmt.Fprintf(&css, `
@media print {
  img {
    max-height: %.0fmm;
    object-fit: contain;
  }
  .mermaid-diagram, .plantuml-diagram {
    break-inside: avoid;
  }
  .mermaid-diagram svg, .plantuml-diagram svg {
    max-height: %.0fmm;
  }
}
`, capMM, capMM)

	return css.String()
}

// printableImageHeightMM is the tallest an image may be before it gets sliced
// across pages. A viewport-relative cap cannot express this: "vh" is the full
// sheet, margins included, so a tall image overflows the content box and the
// bottom of it is silently clipped. Measure the real content box instead and
// leave a little headroom for the caption or paragraph an image usually
// travels with.
func printableImageHeightMM(pageSize string, margins PageMargins) float64 {
	dims := utils.GetPageDimensions(pageSize)
	const headroomMM = 10.0
	h := dims.Height - margins.Top - margins.Bottom - headroomMM
	// Absurd margins must not produce a zero or negative cap, which would make
	// every image vanish.
	if minH := dims.Height * 0.25; h < minH {
		h = minH
	}
	return h
}

// chaptersNeedMermaid reports whether any chapter still holds a Mermaid source
// block for the client-side loader; diagrams drawn at build time do not.
func chaptersNeedMermaid(chapters []ChapterHTML) bool {
	for _, ch := range chapters {
		if markdown.NeedsMermaid(ch.Content) {
			return true
		}
	}
	return false
}

// headingStartTag matches the opening tag of a heading element.
var headingStartTag = regexp.MustCompile(`<h([1-6])(\s[^>]*)?>`)

// nestHeadings places the headings of a chapter nested depth levels deep in
// the book's outline below its title, as the table of contents and the ePub
// navigation do: Chrome builds the PDF bookmarks from heading levels, and
// every chapter title is an <h1>, so a sub-chapter and its sections used to
// become top-level bookmarks. aria-level changes the level Chrome and screen
// readers use, not how the heading looks.
func nestHeadings(content string, depth int) string {
	return headingStartTag.ReplaceAllStringFunc(content, func(tag string) string {
		if strings.Contains(tag, "aria-level") {
			return tag
		}
		level := min(depth+max(2, int(tag[2]-'0')), 6)
		return tag[:3] + ` aria-level="` + strconv.Itoa(level) + `"` + tag[3:]
	})
}
