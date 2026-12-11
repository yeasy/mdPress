package typst

import (
	"fmt"
	"strings"

	"github.com/yeasy/mdpress/internal/markdown"
)

// markdown.ReplaceMath applies the HTML pipeline's delimiter rules before
// Markdown parsing, so emphasis markers inside formulas stay literal. Typst
// uses one ordered list for both display and inline formulas and restores
// each placeholder when it writes the surrounding text.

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
	out := markdown.ReplaceMath(string(md), m.add)
	return []byte(out), m.formulas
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
