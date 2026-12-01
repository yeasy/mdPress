package typst

import (
	"fmt"
	"strings"

	"github.com/yeasy/mdpress/internal/markdown"
)

// mathdelim.go finds the formulas of a Markdown document with exactly the
// delimiter rules of the HTML pipeline (internal/markdown/math.go), so that a
// dollar sign is math in the PDF precisely when it is math on the site:
//
//   - $$…$$ is display math when it stands on its own line(s), and inline
//     math when it shares its line with other text (GitBook's convention);
//   - $…$ is inline math when the opening $ is not followed by whitespace,
//     the closing $ is not preceded by whitespace and not followed by a
//     digit, and both are on one line (Pandoc's tex_math_dollars, so
//     "$5 and $10" stays two prices);
//   - \$ is a literal dollar; code blocks and code spans are opaque.
//
// Like the HTML pipeline, each formula is replaced with an alphanumeric
// placeholder before the Markdown is parsed, so that "_" and "*" inside a
// formula are not read as emphasis; the renderer turns each placeholder back
// into the formula when it writes text. The rules are mirrored here rather
// than shared because the HTML side keeps them unexported;
// TestMathDelimitersMatchHTML keeps the two in step.

const (
	// mathPlaceholderPrefix starts every placeholder; a fixed-width index
	// follows. It differs from the HTML pipeline's tokens, which never reach
	// this converter.
	mathPlaceholderPrefix = "MDPTYPSTMATH"
	mathPlaceholderDigits = 6
	mathPlaceholderLen    = len(mathPlaceholderPrefix) + mathPlaceholderDigits
	mathMaxFormulas       = 1_000_000
)

// mathFormula is one formula found in a chapter.
type mathFormula struct {
	src     string // LaTeX source, without delimiters
	display bool
}

// mathExtractor collects the formulas of one document.
type mathExtractor struct {
	formulas []mathFormula
}

// extractMath replaces the formulas of a Markdown document with placeholders
// and returns the rewritten source with the formulas, indexed by placeholder.
func extractMath(md []byte) ([]byte, []mathFormula) {
	if !strings.Contains(string(md), "$") {
		return md, nil
	}
	m := &mathExtractor{}
	out := markdown.ProcessOutsideCode(string(md), m.substituteMath)
	return []byte(out), m.formulas
}

// substituteMath replaces the formulas in a chunk of Markdown that contains
// no code block. Code spans are copied verbatim.
func (m *mathExtractor) substituteMath(src string) string {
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

// substituteSegment writes src[start:end] to b with its formulas replaced. src
// is the whole chunk, so a $$…$$ can be classified by the rest of its line.
func (m *mathExtractor) substituteSegment(b *strings.Builder, src string, start, end int) {
	emitted := start
	i := start
	for i < end {
		switch src[i] {
		case '\\':
			i += 2
		case '$':
			if i+1 < end && src[i+1] == '$' {
				closeAt := findDisplayMathClose(src, i+2, end)
				if closeAt < 0 {
					i++
					continue
				}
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
func (m *mathExtractor) add(b *strings.Builder, display bool, content, pending string) bool {
	if len(m.formulas) >= mathMaxFormulas {
		return false
	}
	b.WriteString(pending)
	fmt.Fprintf(b, "%s%0*d", mathPlaceholderPrefix, mathPlaceholderDigits, len(m.formulas))
	m.formulas = append(m.formulas, mathFormula{src: content, display: display})
	return true
}

// findDisplayMathClose returns the index of the $$ closing a display formula
// whose content starts at from, or -1.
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
// opened at src[open], or -1 if that $ does not open one.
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

// blockMathStandsAlone reports whether the $$…$$ at src[start:end] is display
// math: only indentation or blockquote markers precede it on its line, and
// only whitespace follows it.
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

// codeSpanRanges returns the [start, end) byte ranges of the inline code spans
// in text, following CommonMark: a run of n backticks opens a span that the
// next run of exactly n backticks closes, an escaped backtick opens nothing,
// and a span never crosses a blank line.
func codeSpanRanges(text string) [][2]int {
	var spans [][2]int
	i := 0
	for i < len(text) {
		switch text[i] {
		case '\\':
			i += 2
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

func byteRunLen(text string, i int, c byte) int {
	n := 0
	for i+n < len(text) && text[i+n] == c {
		n++
	}
	return n
}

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

// mathPlaceholderAt decodes the placeholder at the start of s, returning the
// formula index, or ok=false when s does not start with a placeholder naming
// one of n formulas.
func mathPlaceholderAt(s string, n int) (int, bool) {
	if len(s) < mathPlaceholderLen || !strings.HasPrefix(s, mathPlaceholderPrefix) {
		return 0, false
	}
	idx := 0
	for _, c := range []byte(s[len(mathPlaceholderPrefix):mathPlaceholderLen]) {
		if c < '0' || c > '9' {
			return 0, false
		}
		idx = idx*10 + int(c-'0')
	}
	if idx >= n {
		return 0, false
	}
	return idx, true
}

// restoreMathSource replaces placeholders in s with their formulas' source,
// delimiters included: for code, link destinations and alt text, where a
// formula is not typeset.
func restoreMathSource(s string, formulas []mathFormula) string {
	if len(formulas) == 0 || !strings.Contains(s, mathPlaceholderPrefix) {
		return s
	}
	var b strings.Builder
	for {
		k := strings.Index(s, mathPlaceholderPrefix)
		if k < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:k])
		idx, ok := mathPlaceholderAt(s[k:], len(formulas))
		if !ok {
			b.WriteString(mathPlaceholderPrefix)
			s = s[k+len(mathPlaceholderPrefix):]
			continue
		}
		delim := "$"
		if formulas[idx].display {
			delim = "$$"
		}
		b.WriteString(delim + formulas[idx].src + delim)
		s = s[k+mathPlaceholderLen:]
	}
}
