// epub_cover.go draws the default EPUB cover image.
//
// A book without a cover-image item shows up as a blank tile in Apple Books,
// Kobo and every other library UI. SVG is an EPUB 3 core media type, so the
// same title, subtitle and author the title page uses can be drawn directly;
// where Chrome is available the build turns it into a PNG for the reading
// systems that skip SVG cover images.
package output

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"unicode"

	"github.com/yeasy/mdpress/internal/cover"
	"github.com/yeasy/mdpress/pkg/utils"
)

// Cover geometry, in SVG user units. The 1:1.6 ratio is the common ebook
// thumbnail shape, so readers letterbox it as little as possible.
const (
	coverWidth   = 1600
	coverHeight  = 2560
	coverPadding = 170
)

// CoverRasterizer draws an SVG cover as a PNG of width × height pixels.
type CoverRasterizer func(svg []byte, width, height int) ([]byte, error)

// SetCoverRasterizer sets how the default cover is turned into a PNG. Not
// every library view displays an SVG cover-image, so the package declares a
// PNG when one can be drawn, and the SVG otherwise.
func (g *EpubGenerator) SetCoverRasterizer(r CoverRasterizer) { g.rasterizeCover = r }

// synthesizedCoverAsset renders the default cover for books that configure no
// cover image of their own.
func (g *EpubGenerator) synthesizedCoverAsset() *epubAsset {
	svg := []byte(g.renderCoverSVG())
	if g.rasterizeCover != nil {
		png, err := g.rasterizeCover(svg, coverWidth, coverHeight)
		if err == nil && bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")) {
			return &epubAsset{
				ID:          "cover-image",
				Filename:    "assets/cover.png",
				MediaType:   "image/png",
				Data:        png,
				Synthesized: true,
			}
		}
		slog.Debug("ePub cover drawn as SVG only", slog.Any("error", err))
	}
	return &epubAsset{
		ID:          "cover-image",
		Filename:    "assets/cover.svg",
		MediaType:   "image/svg+xml",
		Data:        svg,
		Synthesized: true,
	}
}

func (g *EpubGenerator) renderCoverSVG() string {
	style := cover.ResolveStyle(g.thm, g.meta.CoverBackground, false)
	_, versionLabel, _ := cover.Labels(g.meta.Language)
	font := utils.EscapeXML(style.FontFamily)
	secondary := "rgba(255,255,255,0.82)"
	if style.Light {
		secondary = "#475569"
	}

	titleLines := wrapCoverText(defaultString(g.meta.Title, "Untitled"), 18, 5)
	subtitleLines := wrapCoverText(g.meta.Subtitle, 34, 3)

	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" preserveAspectRatio="xMidYMid meet" role="img">
`, coverWidth, coverHeight, coverWidth, coverHeight)
	fmt.Fprintf(&b, "  <title>%s</title>\n", utils.EscapeXML(g.meta.Title))
	fmt.Fprintf(&b, "  <rect width=\"%d\" height=\"%d\" fill=\"%s\"/>\n", coverWidth, coverHeight, style.Background)
	fmt.Fprintf(&b, "  <rect x=\"%d\" y=\"%d\" width=\"180\" height=\"12\" fill=\"%s\"/>\n",
		coverPadding, coverPadding+40, utils.EscapeXML(secondary))

	// The title block is anchored a little above the optical center so a longer
	// title grows in both directions without colliding with the byline.
	titleSize := coverFontSize(132, titleLines...)
	titleLead := titleSize * 5 / 4
	y := 1000 - titleLead*(len(titleLines)-1)/2
	for _, line := range titleLines {
		fmt.Fprintf(&b, "  <text x=\"%d\" y=\"%d\" fill=\"%s\" font-family=\"%s\" font-size=\"%d\" font-weight=\"700\">%s</text>\n",
			coverPadding, y, style.Ink, font, titleSize, utils.EscapeXML(line))
		y += titleLead
	}

	if len(subtitleLines) > 0 {
		y += 32
		subtitleSize := coverFontSize(64, subtitleLines...)
		for _, line := range subtitleLines {
			fmt.Fprintf(&b, "  <text x=\"%d\" y=\"%d\" fill=\"%s\" font-family=\"%s\" font-size=\"%d\">%s</text>\n",
				coverPadding, y, utils.EscapeXML(secondary), font, subtitleSize, utils.EscapeXML(line))
			y += subtitleSize * 4 / 3
		}
	}

	footer := coverHeight - coverPadding - 90
	if author := truncateCoverText(strings.TrimSpace(g.meta.Author), 34); author != "" {
		fmt.Fprintf(&b, "  <text x=\"%d\" y=\"%d\" fill=\"%s\" font-family=\"%s\" font-size=\"%d\">%s</text>\n",
			coverPadding, footer, style.Ink, font, coverFontSize(62, author), utils.EscapeXML(author))
	}
	if version := strings.TrimSpace(g.meta.Version); version != "" {
		fmt.Fprintf(&b, "  <text x=\"%d\" y=\"%d\" fill=\"%s\" font-family=\"%s\" font-size=\"46\">%s %s</text>\n",
			coverPadding, footer+80, utils.EscapeXML(secondary), font, versionLabel, utils.EscapeXML(truncateCoverText(version, 24)))
	}

	b.WriteString("</svg>\n")
	return b.String()
}

// coverFontSize keeps wide capitals and unbroken names inside the SVG.
// Estimate advances in tenths of an em and use one size for the whole block.
func coverFontSize(size int, lines ...string) int {
	for _, line := range lines {
		width := 0
		for _, r := range line {
			switch {
			case runeCols(r) == 2 || strings.ContainsRune("MWmw@%", r):
				width += 10
			case unicode.IsUpper(r):
				width += 8
			default:
				width += 6
			}
		}
		if width > 0 {
			size = min(size, (coverWidth-2*coverPadding)*10/width)
		}
	}
	return size
}

func defaultString(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

// wrapCoverText breaks text into at most maxLines lines of roughly maxCols
// columns. SVG has no text wrapping, so the line breaks have to be decided
// here; CJK characters are counted as two columns because they render about
// twice as wide as Latin ones.
func wrapCoverText(text string, maxCols, maxLines int) []string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || maxLines <= 0 {
		return nil
	}

	var lines []string
	var line []rune
	width := 0
	lastSpace := -1

	flush := func(upTo int) {
		out := strings.TrimSpace(string(line[:upTo]))
		if out != "" {
			lines = append(lines, out)
		}
		rest := line[upTo:]
		// The space a line was broken at belongs to neither line; leaving it in
		// would count against the next line's width and force an early break.
		for len(rest) > 0 && rest[0] == ' ' {
			rest = rest[1:]
		}
		line = append([]rune{}, rest...)
		width = 0
		for _, r := range line {
			width += runeCols(r)
		}
		lastSpace = -1
	}

	for _, r := range text {
		if r == ' ' {
			lastSpace = len(line)
		}
		line = append(line, r)
		width += runeCols(r)
		if width <= maxCols {
			continue
		}
		if lastSpace > 0 {
			flush(lastSpace)
		} else {
			// A single unbreakable run (a long word, or CJK, which has no
			// spaces at all): break it where it overflows.
			flush(len(line) - 1)
		}
		if len(lines) == maxLines {
			// Text remains but there is no room for it.
			lines[maxLines-1] = truncateCoverText(lines[maxLines-1], maxCols-1) + "…"
			return lines
		}
	}
	if rest := strings.TrimSpace(string(line)); rest != "" {
		lines = append(lines, rest)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = truncateCoverText(lines[maxLines-1], maxCols-1) + "…"
	}
	return lines
}

func truncateCoverText(text string, maxCols int) string {
	width := 0
	for i, r := range text {
		width += runeCols(r)
		if width > maxCols {
			return strings.TrimSpace(text[:i])
		}
	}
	return text
}

func runeCols(r rune) int {
	if r > 0x2E7F && !unicode.IsSpace(r) {
		return 2
	}
	return 1
}
