// math.go implements pre/post processing for math formulas.
//
// Problem: goldmark follows CommonMark spec where `_` inside words may be
// treated as emphasis delimiters, so `$x_1^2$` becomes `$x<em>1</em>^2$`,
// breaking the formula structure.
//
// Solution: Before goldmark processes the Markdown source, replace $$...$$ and
// $...$ with placeholder tokens (e.g. MDPMATHBLOCK000000) that contain no
// Markdown special characters. After goldmark renders HTML, replace the
// placeholders back with HTML span elements that KaTeX auto-render can find.
//
// Delimiters follow Pandoc's tex_math_dollars extension, the de-facto standard
// for dollar math in Markdown:
//
//   - $$...$$ is a formula; it is display math when it stands on its own
//     line(s) and inline math when it shares a line with other text (GitBook).
//   - $...$ is inline math when the opening $ is not followed by whitespace,
//     the closing $ is not preceded by whitespace, and the closing $ is not
//     followed by a digit. So "$5/$10" and "$20,000 and $30,000" stay prices.
//   - \$ is a literal dollar sign and never opens or closes a formula.
//   - Inline code spans and fenced code blocks are opaque: no delimiter inside
//     them counts, and no formula spans across them.
//
// One deliberate divergence from Pandoc: a single-dollar formula must fit on
// one source line. The preprocessor runs before block parsing, so allowing a
// newline would let a stray $ pair across list items or table rows.
package markdown

import (
	"fmt"
	"html"
	"strings"
)

const (
	// mathBlockPrefix and mathInlinePrefix start every placeholder token; a
	// fixed-width decimal index (mathPlaceholderDigits wide) follows.
	mathBlockPrefix       = "MDPMATHBLOCK"
	mathInlinePrefix      = "MDPMATHINLINE"
	mathPlaceholderDigits = 6
	// mathBlockFmt is the format string for display math placeholder tokens.
	mathBlockFmt = mathBlockPrefix + "%06d"
	// mathInlineFmt is the format string for inline math placeholder tokens.
	mathInlineFmt = mathInlinePrefix + "%06d"
	// mathMaxFormulas bounds each formula list so every index fits the fixed
	// placeholder width; formulas past it are left as literal source.
	mathMaxFormulas = 1_000_000
)

// mathPreprocessor stores extracted math formulas so they can be restored after
// goldmark has finished processing the Markdown source.
type mathPreprocessor struct {
	blocks  []string // display math formula contents (without $$ delimiters)
	inlines []string // inline math formula contents (without $ delimiters)
}

// newMathPreprocessor creates a new math preprocessor.
func newMathPreprocessor() *mathPreprocessor {
	return &mathPreprocessor{}
}

// preprocess replaces $$...$$ and $...$ in the Markdown source with safe
// placeholder tokens. The placeholders only contain alphanumeric characters so
// they cannot trigger any Markdown syntax rules inside goldmark.
//
// Placeholder formats:
//
//	MDPMATHBLOCK000000   for display math
//	MDPMATHINLINE000000  for inline math
func (m *mathPreprocessor) preprocess(md string) string {
	// Math substitution is never applied inside fenced code blocks (``` or
	// ~~~). Code samples routinely contain '$' characters (shell "$HOME", "$$"
	// for a PID, Makefile/awk "$$", etc.) that must not be mangled into math.
	return ProcessOutsideCode(md, m.substituteMath)
}

// ProcessOutsideCode applies fn to every part of a Markdown document that is
// not inside a fenced code block, leaving fenced content byte-for-byte intact.
//
// Any transformation of Markdown source has to respect this boundary: a book
// that documents a tool will show that tool's own syntax inside fences, and
// rewriting it there corrupts the very thing the page is trying to display.
// (Inline `code` spans are a separate, narrower concern — see
// ProcessOutsideCodeSpans.)
func ProcessOutsideCode(md string, fn func(string) string) string {
	var out strings.Builder
	lines := splitLinesKeepEndings(md)

	var nonFenced strings.Builder // accumulates consecutive non-fenced lines
	flush := func() {
		if nonFenced.Len() == 0 {
			return
		}
		out.WriteString(fn(nonFenced.String()))
		nonFenced.Reset()
	}

	inFence := false
	var fenceChar byte // '`' or '~'
	var fenceLen int   // length of the opening fence marker

	for _, line := range lines {
		if !inFence {
			if ch, n, ok := mathFenceMarker(line); ok {
				// Opening fence: flush pending non-fenced content, then emit the
				// fence line verbatim and enter fenced state.
				flush()
				out.WriteString(line)
				inFence = true
				fenceChar = ch
				fenceLen = n
				continue
			}
			nonFenced.WriteString(line)
			continue
		}

		// Inside a fenced block: emit lines verbatim. A fence closes only on a
		// matching marker of the same char and at least the opening length,
		// with no info string after it.
		out.WriteString(line)
		if ch, n, ok := mathFenceMarker(line); ok && ch == fenceChar && n >= fenceLen && !mathFenceHasInfo(line) {
			inFence = false
		}
	}
	flush()
	return out.String()
}

// ProcessOutsideCodeSpans applies fn outside backtick-delimited inline code
// spans, leaving their contents unchanged. Code spans are found with
// CommonMark's rules; see codeSpanRanges.
func ProcessOutsideCodeSpans(text string, fn func(string) string) string {
	spans := codeSpanRanges(text)
	if len(spans) == 0 {
		return fn(text)
	}
	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, sp := range spans {
		if sp[0] > last {
			b.WriteString(fn(text[last:sp[0]]))
		}
		b.WriteString(text[sp[0]:sp[1]])
		last = sp[1]
	}
	if last < len(text) {
		b.WriteString(fn(text[last:]))
	}
	return b.String()
}

// codeSpanRanges returns the [start, end) byte ranges of the inline code spans
// in text, following CommonMark: a run of n backticks opens a span that the
// next run of exactly n backticks closes. A backslash-escaped backtick does not
// open a span, and an opening run with no closer is literal text. A span never
// crosses a blank line, because a code span lives inside one paragraph; without
// that bound one stray backtick paired with another paragraphs later and hid
// everything in between.
func codeSpanRanges(text string) [][2]int {
	var spans [][2]int
	i := 0
	for i < len(text) {
		switch text[i] {
		case '\\':
			i += 2 // an escaped character, possibly a backtick
		case '`':
			n := byteRunLen(text, i, '`')
			closeAt := findBacktickRun(text, i+n, n)
			if closeAt < 0 {
				i += n
				continue
			}
			spans = append(spans, [2]int{i, closeAt + n})
			i = closeAt + n
		default:
			i++
		}
	}
	return spans
}

// findBacktickRun returns the index of the next run of exactly n backticks at
// or after from, or -1 when a blank line or the end of text comes first.
func findBacktickRun(text string, from, n int) int {
	j := from
	for j < len(text) {
		switch text[j] {
		case '`':
			run := byteRunLen(text, j, '`')
			if run == n {
				return j
			}
			j += run
		case '\n':
			if isBlankLineAt(text, j+1) {
				return -1
			}
			j++
		default:
			j++
		}
	}
	return -1
}

// byteRunLen returns how many consecutive c bytes start at text[i].
func byteRunLen(text string, i int, c byte) int {
	n := 0
	for i+n < len(text) && text[i+n] == c {
		n++
	}
	return n
}

// isBlankLineAt reports whether the line starting at text[i] holds only
// whitespace.
func isBlankLineAt(text string, i int) bool {
	for i < len(text) {
		switch text[i] {
		case ' ', '\t', '\r':
			i++
		case '\n':
			return true
		default:
			return false
		}
	}
	return true
}

// substituteMath replaces the formulas in a chunk of non-fenced Markdown
// source. Code spans are found first and copied verbatim — CommonMark gives
// them precedence over every other inline construct — and delimiters are then
// matched left to right within each code-free segment, so neither a $ nor a
// $$ inside `...` can open or close a formula.
func (m *mathPreprocessor) substituteMath(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	last := 0
	for _, sp := range codeSpanRanges(src) {
		m.substituteSegment(&b, src, last, sp[0])
		b.WriteString(src[sp[0]:sp[1]])
		last = sp[1]
	}
	m.substituteSegment(&b, src, last, len(src))
	return b.String()
}

// substituteSegment writes src[start:end] to b with its formulas replaced by
// placeholders. src is the whole chunk so that a $$...$$ can be classified by
// the rest of its line, which may lie outside this segment.
func (m *mathPreprocessor) substituteSegment(b *strings.Builder, src string, start, end int) {
	emitted := start
	i := start
	for i < end {
		switch src[i] {
		case '\\':
			// \$ is a literal dollar for goldmark to unescape, and \\ is a
			// literal backslash; neither may take part in a delimiter.
			i += 2
		case '$':
			if i+1 < end && src[i+1] == '$' {
				closeAt := findDisplayMathClose(src, i+2, end)
				if closeAt < 0 {
					// Unmatched $$: the first $ is text; the second may still
					// open an inline formula, as in Pandoc.
					i++
					continue
				}
				// A $$...$$ that shares its line with other text is inline
				// math, not display math. This follows GitBook, where "rate is
				// $$10^{-7}$$ per day" renders the formula in the running text;
				// books written for GitBook use $$ for all inline math because
				// GitBook does not recognize single-dollar delimiters.
				content := src[i+2 : closeAt]
				display := blockMathStandsAlone(src, i, closeAt+2)
				if !display {
					content = strings.TrimSpace(content)
				}
				if !m.add(b, display, content, src[emitted:i]) {
					i++
					continue
				}
				i = closeAt + 2
				emitted = i
				continue
			}
			closeAt := findInlineMathClose(src, i, end)
			if closeAt < 0 || !m.add(b, false, src[i+1:closeAt], src[emitted:i]) {
				i++
				continue
			}
			i = closeAt + 1
			emitted = i
		default:
			i++
		}
	}
	if emitted < end {
		b.WriteString(src[emitted:end])
	}
}

// add writes pending text followed by a placeholder for one formula. It
// reports false, writing nothing, when the formula list is full.
func (m *mathPreprocessor) add(b *strings.Builder, display bool, content, pending string) bool {
	list, format := &m.inlines, mathInlineFmt
	if display {
		list, format = &m.blocks, mathBlockFmt
	}
	if len(*list) >= mathMaxFormulas {
		return false
	}
	b.WriteString(pending)
	fmt.Fprintf(b, format, len(*list))
	*list = append(*list, content)
	return true
}

// findDisplayMathClose returns the index of the $$ closing a display formula
// whose content starts at from, or -1 if src[from:end] has none. Escaped
// characters (\$, \\) are skipped.
func findDisplayMathClose(src string, from, end int) int {
	for j := from; j < end; j++ {
		switch src[j] {
		case '\\':
			j++
		case '$':
			if j+1 < end && src[j+1] == '$' {
				return j
			}
		}
	}
	return -1
}

// findInlineMathClose returns the index of the $ closing the inline formula
// opened at src[open], or -1 if that $ does not open one. Pandoc's rules apply:
// the opener is not followed by whitespace, and the first unescaped $ after it
// closes the formula only if it is not preceded by whitespace and not followed
// by a digit; otherwise the opener is a literal dollar.
func findInlineMathClose(src string, open, end int) int {
	j := open + 1
	if j >= end || isMathSpace(src[j]) || src[j] == '$' {
		return -1
	}
	afterSpace := false
	for j < end {
		switch c := src[j]; c {
		case '\n':
			return -1
		case '\\':
			if j+1 < end && src[j+1] == '\n' {
				return -1
			}
			afterSpace = false
			j += 2
		case '$':
			if afterSpace || (j+1 < len(src) && src[j+1] >= '0' && src[j+1] <= '9') {
				return -1
			}
			return j
		default:
			afterSpace = isMathSpace(c)
			j++
		}
	}
	return -1
}

func isMathSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// blockMathStandsAlone reports whether the $$...$$ at src[start:end] is a
// display formula: nothing but indentation or blockquote markers precedes its
// opening $$ on that line, and nothing but whitespace follows its closing $$.
func blockMathStandsAlone(src string, start, end int) bool {
	lineStart := strings.LastIndexByte(src[:start], '\n') + 1
	if strings.Trim(src[lineStart:start], " \t>") != "" {
		return false
	}
	lineEnd := strings.IndexByte(src[end:], '\n')
	if lineEnd < 0 {
		lineEnd = len(src) - end
	}
	return strings.TrimSpace(src[end:end+lineEnd]) == ""
}

// restorePlainText replaces math placeholder tokens with their original
// $...$ / $$...$$ source. It is the plain-text counterpart to postprocess:
// where postprocess restores placeholders inside rendered HTML (as KaTeX
// spans), this restores them inside plain-text contexts — a heading's text and
// the slug derived from it — which otherwise carried the raw MDPMATH… token
// into every table of contents, sidebar entry, and anchor id.
func (m *mathPreprocessor) restorePlainText(s string) string {
	if !strings.Contains(s, "MDPMATH") {
		return s
	}
	for i, content := range m.blocks {
		s = strings.ReplaceAll(s, fmt.Sprintf(mathBlockFmt, i), "$$"+content+"$$")
	}
	for i, content := range m.inlines {
		s = strings.ReplaceAll(s, fmt.Sprintf(mathInlineFmt, i), "$"+content+"$")
	}
	return s
}

// splitLinesKeepEndings splits s into lines, keeping each line's trailing "\n"
// (the final line has no newline unless the source ends with one). This lets
// preprocess reassemble the source without altering line endings.
func splitLinesKeepEndings(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i+1])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// mathFenceMarker reports whether line begins a fenced-code delimiter (a run of
// at least three '`' or '~', optionally preceded by up to three spaces of
// indentation). It returns the fence character, the marker length, and true.
func mathFenceMarker(line string) (byte, int, bool) {
	i := 0
	// Allow up to three leading spaces of indentation (CommonMark).
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return 0, 0, false
	}
	ch := line[i]
	n := 0
	for i+n < len(line) && line[i+n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

// mathFenceHasInfo reports whether the fence line carries a non-empty info
// string after its marker (e.g. "```bash"). A closing fence must have no info
// string, so this is used to reject candidate closers that carry one.
func mathFenceHasInfo(line string) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	ch := line[i]
	for i < len(line) && line[i] == ch {
		i++
	}
	rest := strings.TrimRight(line[i:], "\r\n")
	return strings.TrimSpace(rest) != ""
}

// postprocess restores placeholders to HTML elements that KaTeX auto-render
// can recognize and render.
//
// Display math placeholder → <span class="math math-display">$$...$$</span>
// Inline math placeholder  → <span class="math math-inline">$...$</span>
//
// KaTeX auto-render is configured with $$ and $ delimiters, so it scans the
// text nodes inside these spans and renders the LaTeX.
// postprocess restores math placeholders in the rendered HTML.
//
// Restoration is split by context. Outside code, a placeholder becomes the
// KaTeX-recognizable span. Inside a <pre> block it becomes the ORIGINAL source
// text instead: goldmark turns a CommonMark indented (4-space) code block into
// <pre><code>, and the preprocessor — which only knows about fenced blocks —
// had already tokenized any $...$ on those lines, so a blind replacement
// injected a rendered formula into a code sample that is supposed to be
// verbatim. Deciding this here, after goldmark has classified the blocks, is
// what keeps a list-continuation paragraph (also indented, but not code) from
// losing its math.
func (m *mathPreprocessor) postprocess(htmlStr string) string {
	if len(m.blocks) == 0 && len(m.inlines) == 0 {
		return htmlStr
	}
	var out strings.Builder
	out.Grow(len(htmlStr))
	rest := htmlStr
	for {
		open := strings.Index(rest, "<pre")
		if open < 0 {
			out.WriteString(m.restoreHTML(rest, false))
			break
		}
		closeIdx := strings.Index(rest[open:], "</pre>")
		if closeIdx < 0 {
			out.WriteString(m.restoreHTML(rest, false))
			break
		}
		end := open + closeIdx + len("</pre>")
		out.WriteString(m.restoreHTML(rest[:open], false))
		out.WriteString(m.restoreHTML(rest[open:end], true))
		rest = rest[end:]
	}
	return out.String()
}

// restoreHTML swaps placeholders in one region. When inCode is true the
// original "$...$" source is written back verbatim (HTML-escaped) rather than a
// math span, so a code sample keeps showing the characters the author typed.
func (m *mathPreprocessor) restoreHTML(region string, inCode bool) string {
	if !strings.Contains(region, "MDPMATH") {
		return region
	}
	for i, content := range m.blocks {
		placeholder := fmt.Sprintf(mathBlockFmt, i)
		// HTML-escape the formula content to prevent XSS injection.
		// KaTeX auto-render reads textContent from DOM nodes, so the
		// browser-decoded text still contains the original LaTeX.
		escaped := html.EscapeString(content)
		replacement := `<span class="math math-display">$$` + escaped + `$$</span>`
		if inCode {
			replacement = "$$" + escaped + "$$"
		}
		region = strings.ReplaceAll(region, placeholder, replacement)
	}
	for i, content := range m.inlines {
		placeholder := fmt.Sprintf(mathInlineFmt, i)
		escaped := html.EscapeString(content)
		replacement := `<span class="math math-inline">$` + escaped + `$</span>`
		if inCode {
			replacement = "$" + escaped + "$"
		}
		region = strings.ReplaceAll(region, placeholder, replacement)
	}
	return region
}
