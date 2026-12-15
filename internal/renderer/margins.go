// margins.go resolves the two places a book can set page margins.
//
// book.yaml has both `style.margin` (millimeters, as numbers) and
// `output.margin_top/bottom/left/right` (CSS lengths, as strings). Only the
// former reached the PDF: the generator asks Chrome to honor the document's
// own @page rule, and @page was built from style.margin alone. The output.*
// keys were parsed, validated, and documented in four places as the way to fix
// cramped output — and did nothing at all.
package renderer

import (
	"log/slog"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

// PageMargins are the effective page margins in millimeters.
type PageMargins struct {
	Top    float64
	Right  float64
	Bottom float64
	Left   float64
}

// ResolveMargins layers output.margin_* over style.margin. A value that cannot
// be parsed leaves that edge on the style.margin value rather than collapsing
// it to zero, so a typo cannot silently produce a borderless page. Both PDF
// engines read it, so the Chromium and Typst PDFs share one page box.
func ResolveMargins(cfg *config.BookConfig) PageMargins {
	m := PageMargins{
		Top:    cfg.Style.Margin.Top,
		Right:  cfg.Style.Margin.Right,
		Bottom: cfg.Style.Margin.Bottom,
		Left:   cfg.Style.Margin.Left,
	}
	for _, edge := range []struct {
		key string
		raw string
		dst *float64
	}{
		{"output.margin_top", cfg.Output.MarginTop, &m.Top},
		{"output.margin_right", cfg.Output.MarginRight, &m.Right},
		{"output.margin_bottom", cfg.Output.MarginBottom, &m.Bottom},
		{"output.margin_left", cfg.Output.MarginLeft, &m.Left},
	} {
		if mm, ok := parseLengthMM(edge.raw); ok {
			*edge.dst = mm
			continue
		}
		// Keeping the style.margin value is the safe fallback, but doing it
		// silently left the reader with a page that ignored a setting they had
		// written down and could still see in `mdpress config show`. Name the
		// key and the value so the typo is findable.
		if strings.TrimSpace(edge.raw) != "" {
			slog.Warn("invalid page margin; ignoring it and keeping style.margin",
				slog.String("key", edge.key), slog.String("value", edge.raw),
				slog.String("expected", "a non-negative CSS absolute length such as 20mm, 0.8in, 2cm, 24pt, or a bare number of millimeters"))
		}
	}
	return m
}

// millimetersPerUnit converts the CSS absolute length units to millimeters.
// Relative units (em, %, vh) are deliberately absent: they have no fixed
// meaning for a page box, and guessing one would be worse than ignoring the
// value.
var millimetersPerUnit = map[string]float64{
	"mm": 1,
	"cm": 10,
	"in": 25.4,
	"pt": 25.4 / 72,
	"pc": 25.4 / 6,
	"px": 25.4 / 96,
}

// parseLengthMM converts a CSS absolute length to millimeters. A bare number is
// read as millimeters, matching style.margin's own unit.
func parseLengthMM(raw string) (float64, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0, false
	}
	for unit, factor := range millimetersPerUnit {
		if numeric, found := strings.CutSuffix(s, unit); found {
			value, err := strconv.ParseFloat(strings.TrimSpace(numeric), 64)
			if err != nil || value < 0 {
				return 0, false
			}
			return value * factor, true
		}
	}
	value, err := strconv.ParseFloat(s, 64)
	if err != nil || value < 0 {
		return 0, false
	}
	return value, true
}

// DiagramBoxMM returns the width and height available to a printed diagram,
// including the same height cap applied by the PDF stylesheet.
func DiagramBoxMM(cfg *config.BookConfig) (float64, float64) {
	m := ResolveMargins(cfg)
	return utils.GetPageDimensions(cfg.Style.PageSize).Width - m.Left - m.Right, printableImageHeightMM(cfg.Style.PageSize, m)
}
