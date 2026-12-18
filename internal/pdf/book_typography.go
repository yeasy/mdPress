package pdf

import (
	"fmt"
	"strings"
)

// BookFontCSS sets the default print typography. The font URLs are served by
// the generator when WithBookFonts is set.
func BookFontCSS() string {
	var css strings.Builder
	// Each weight is a separate static font: Chromium prints a variable font
	// as Type 3 glyphs, which print shops reject.
	face := func(family, file, weight, style, unicodeRange string) {
		fmt.Fprintf(&css, "@font-face {\n  font-family: %q;\n  src: url(%q) format(\"woff2\");\n  font-weight: %s;\n  font-style: %s;\n",
			family, bookFontURLPrefix+file, weight, style)
		if unicodeRange != "" {
			fmt.Fprintf(&css, "  unicode-range: %s;\n", unicodeRange)
		}
		css.WriteString("}\n")
	}
	// Limit the sans face to CJK so code can use it for Chinese comments
	// without losing fixed-width Latin letters, numbers and operators.
	const sansSCRange = "U+2E80-2EFF, U+3000-303F, U+31C0-31EF, U+3400-4DBF, U+4E00-9FFF, U+F900-FAFF, U+FE10-FE1F, U+FE30-FE4F, U+FF00-FFEF, U+20000-323AF"
	for _, w := range []struct{ weight, suffix string }{{"400", ""}, {"700", "-bold"}} {
		face("mdPress Serif", "source-serif-4"+w.suffix+".woff2", w.weight, "normal", "")
		face("mdPress Serif", "source-serif-4"+w.suffix+"-italic.woff2", w.weight, "italic", "")
		face("mdPress Sans", "source-sans-3"+w.suffix+".woff2", w.weight, "normal", "")
		face("mdPress Serif SC", "noto-serif-sc"+w.suffix+".woff2", w.weight, "normal", "")
		face("mdPress Sans SC", "noto-sans-sc"+w.suffix+".woff2", w.weight, "normal", sansSCRange)
	}
	css.WriteString(`
:root {
  --mdpress-print-serif: "mdPress Serif", "CJK-Embedded", serif;
  --mdpress-print-sans: "mdPress Sans", "CJK-Embedded", sans-serif;
}

/* An explicit Hans script takes precedence over the region. The zh default
   applies to Chinese books with no region or a Simplified Chinese region. */
:root:lang(zh-Hans),
:root:lang(zh):not(:lang(zh-Hant), :lang(zh-TW), :lang(zh-HK), :lang(zh-MO)) {
  --mdpress-print-serif: "mdPress Serif", "mdPress Serif SC", "CJK-Embedded", serif;
  --mdpress-print-sans: "mdPress Sans", "mdPress Sans SC", "CJK-Embedded", sans-serif;
  --mdpress-print-mono: "mdPress Sans SC", "CJK-Embedded", var(--font-family-mono, monospace);
}

.cover-title, .cover-subtitle,
.toc-title, .toc-section-title, .toc-entry-title,
.chapter-title, .chapter-content {
  font-family: var(--mdpress-print-serif);
}

.cover-metadata, .toc, .chapter-content :is(th, td, .alert-title) {
  font-family: var(--mdpress-print-sans);
}

.toc-pageno {
  font-variant-numeric: lining-nums tabular-nums;
}

/* The generator supplies a system CJK fallback with !important. Prefer the
   shipped SC face for Chinese code comments while retaining that fallback. */
:root:lang(zh-Hans) .chapter-content :is(code, pre, kbd, samp, .hljs),
:root:lang(zh):not(:lang(zh-Hant), :lang(zh-TW), :lang(zh-HK), :lang(zh-MO)) .chapter-content :is(code, pre, kbd, samp, .hljs) {
  font-family: var(--mdpress-print-mono) !important;
}
`)
	return css.String()
}
