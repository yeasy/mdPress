package output

import (
	"errors"
	"fmt"
	"log/slog"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/pkg/utils"
)

// siteKaTeXDir is where the site's KaTeX stylesheet and fonts live. The
// version is part of the path so a host may cache it indefinitely: the font
// file names are KaTeX's own and do not change between releases.
var siteKaTeXDir = path.Join(siteAssetDir, "katex-"+katex.Version)

// siteMath is what renderSiteMath leaves besides the formulas.
type siteMath struct {
	// stylesheet is the KaTeX stylesheet's path from the site's root, or ""
	// for a book without math.
	stylesheet string
	// classes holds each page's katex.FontClasses.
	classes [][]string
	// failed marks the pages with a formula KaTeX rejected, and those that a
	// draft leaves unfinished. They are always made again.
	failed []bool
	// left are the pages a draft leaves unfinished.
	left []int
}

// renderSiteMath typesets every formula of every page in place and, when the
// book has any, writes the KaTeX stylesheet and the fonts the formulas use
// into the site. It returns the stylesheet's site-root-relative path, or ""
// for a book without math.
func renderSiteMath(pages []SiteChapter, reused []*pageRecord, assets *assetExtractor, readingShare, draft bool, cache katex.SpanCache) (math siteMath, err error) {
	mathDoc := &katex.Document{Cache: cache}
	math.classes, math.failed = make([][]string, len(pages)), make([]bool, len(pages))
	// Formulas are most of the work of a book that has many. The cached ones
	// are read first: an interpreter is not started for a book without others.
	hasMath, cached := make([]bool, len(pages)), make([]bool, len(pages))
	utils.ForEach(len(pages), func(i int) {
		hasMath[i] = strings.Contains(pages[i].Content, katex.SpanMarker)
		if hasMath[i] && reused[i] == nil {
			var rendered string
			if rendered, cached[i] = katex.CachedMathSpans(pages[i].Content, cache); cached[i] {
				pages[i].Content = rendered
			}
		}
	})
	var left []int // Pages to typeset.
	for i := range pages {
		if hasMath[i] && !cached[i] && reused[i] == nil {
			left = append(left, i)
		}
	}
	if draft {
		math.left = left
	}
	problems := make([][]error, len(left))
	utils.ForEach(len(left), func(at int) {
		i := left[at]
		if math.failed[i] = draft; !draft {
			pages[i].Content, problems[at] = mathDoc.RenderMathSpans(pages[i].Content)
			math.failed[i] = len(problems[at]) > 0
		}
	})
	for at, errs := range problems {
		for _, err := range errs {
			slog.Warn("Formula could not be rendered; KaTeX will show it as an error",
				slog.String("page", pages[left[at]].Filename), slog.String("error", err.Error()))
		}
	}
	if !slices.Contains(hasMath, true) {
		return math, nil
	}

	errs := make([]error, len(pages))
	utils.ForEach(len(pages), func(i int) {
		if reused[i] != nil {
			math.classes[i] = reused[i].Math
		} else if hasMath[i] {
			math.classes[i], errs[i] = katex.FontClasses(pages[i].Content)
		}
	})
	if err := errors.Join(errs...); err != nil {
		return math, fmt.Errorf("package KaTeX for the site: %w", err)
	}
	classes := slices.Concat(math.classes...)
	if draft && len(left) > 0 {
		if classes, err = katex.EveryClass(); err != nil {
			return math, fmt.Errorf("package KaTeX for the site: %w", err)
		}
	}
	files, err := katex.SubsetAssetsFor(classes)
	if err != nil {
		return math, fmt.Errorf("package KaTeX for the site: %w", err)
	}
	var license []byte
	if readingShare {
		for _, file := range files {
			if file.Path == "LICENSE" {
				license = file.Data
				break
			}
		}
	}
	for _, f := range files {
		if readingShare {
			switch f.Path {
			case "LICENSE":
				continue
			case "katex.min.css":
				comment := "/*!\n" + strings.ReplaceAll(string(license), "*/", "* /") + "\n*/\n"
				f.Data = append([]byte(comment), f.Data...)
			}
		}
		rel := path.Join(siteKaTeXDir, f.Path)
		dest := filepath.Join(assets.outputDir, filepath.FromSlash(rel))
		if err := utils.EnsureDir(filepath.Dir(dest)); err != nil {
			return math, fmt.Errorf("create %s: %w", filepath.Dir(rel), err)
		}
		if err := assets.writeFile(dest, f.Data); err != nil {
			return math, fmt.Errorf("write %s: %w", rel, err)
		}
		if f.Path == "katex.min.css" {
			math.stylesheet = rel
		}
	}
	return math, nil
}

// undrawnDiagram is a diagram that a draft leaves for later. Its source is no
// more part of the text than the drawing is.
var undrawnDiagram = regexp.MustCompile(`<div class="mermaid">[^<]*</div>`)

// stripKaTeX removes rendered formulas from page HTML. KaTeX markup is the
// laid-out glyphs, a MathML twin and an annotation carrying the LaTeX source;
// as text it reads "E=mc2E = mc^2", which is noise in a search index or a
// meta description.
func stripKaTeX(html string) string {
	html = katex.WithoutSpans(html) // A draft has some.
	const open = `<span class="katex`
	if !strings.Contains(html, open) {
		return html
	}
	var out strings.Builder
	out.Grow(len(html))
	for {
		start := strings.Index(html, open)
		if start < 0 {
			out.WriteString(html)
			return out.String()
		}
		out.WriteString(html[:start])
		end := balancedSpanEnd(html, start)
		out.WriteString(" ")
		html = html[end:]
	}
}

// balancedSpanEnd returns the offset just past the </span> that closes the
// <span> opening at start, or len(html) if it is never closed.
func balancedSpanEnd(html string, start int) int {
	depth := 0
	i := start
	for i < len(html) {
		nextOpen := strings.Index(html[i:], "<span")
		nextClose := strings.Index(html[i:], "</span>")
		if nextClose < 0 {
			return len(html)
		}
		if nextOpen >= 0 && nextOpen < nextClose {
			depth++
			i += nextOpen + len("<span")
			continue
		}
		depth--
		i += nextClose + len("</span>")
		if depth == 0 {
			return i
		}
	}
	return len(html)
}
