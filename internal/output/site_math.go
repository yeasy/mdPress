package output

import (
	"fmt"
	"log/slog"
	"path"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/pkg/utils"
)

// siteKaTeXDir is where the site's KaTeX stylesheet and fonts live. The
// version is part of the path so a host may cache it indefinitely: the font
// file names are KaTeX's own and do not change between releases.
var siteKaTeXDir = path.Join(siteAssetDir, "katex-"+katex.Version)

// renderSiteMath typesets every formula of every page in place and, when the
// book has any, writes the KaTeX stylesheet and the fonts the formulas use
// into the site. It returns the stylesheet's site-root-relative path, or ""
// for a book without math.
func renderSiteMath(pages []SiteChapter, assets *assetExtractor, readingShare bool, cache katex.SpanCache) (string, error) {
	var markup []string
	mathDoc := katex.Document{Cache: cache}
	// A cached formula only needs to be read. The others are typeset one page
	// after another, sharing one interpreter and what it has typeset.
	cached := make([]bool, len(pages))
	utils.ForEach(len(pages), func(i int) {
		if strings.Contains(pages[i].Content, `class="math math-`) {
			var rendered string
			if rendered, cached[i] = katex.CachedMathSpans(pages[i].Content, cache); cached[i] {
				pages[i].Content = rendered
			}
		}
	})
	for i := range pages {
		if cached[i] {
			markup = append(markup, pages[i].Content)
			continue
		}
		if !strings.Contains(pages[i].Content, `class="math math-`) {
			continue
		}
		rendered, errs := mathDoc.RenderMathSpans(pages[i].Content)
		for _, err := range errs {
			slog.Warn("Formula could not be rendered; KaTeX will show it as an error",
				slog.String("page", pages[i].Filename), slog.String("error", err.Error()))
		}
		pages[i].Content = rendered
		markup = append(markup, rendered)
	}
	if len(markup) == 0 {
		return "", nil
	}

	files, err := katex.SubsetAssets(markup...)
	if err != nil {
		return "", fmt.Errorf("package KaTeX for the site: %w", err)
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
	stylesheet := ""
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
			return "", fmt.Errorf("create %s: %w", filepath.Dir(rel), err)
		}
		if err := assets.writeFile(dest, f.Data); err != nil {
			return "", fmt.Errorf("write %s: %w", rel, err)
		}
		if f.Path == "katex.min.css" {
			stylesheet = rel
		}
	}
	return stylesheet, nil
}

// stripKaTeX removes rendered formulas from page HTML. KaTeX markup is the
// laid-out glyphs, a MathML twin and an annotation carrying the LaTeX source;
// as text it reads "E=mc2E = mc^2", which is noise in a search index or a
// meta description.
func stripKaTeX(html string) string {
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
