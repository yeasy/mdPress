package markdown

import (
	"fmt"
	"strings"
	"testing"
)

// TestDoubleDollarInsideCodeSpansIsNotMath pins that $$ inside inline code is
// left alone, like single $ already was: "`echo $$` … `kill $$`" used to
// become one formula spanning both code spans.
func TestDoubleDollarInsideCodeSpansIsNotMath(t *testing.T) {
	inputs := []string{
		"Use `echo $$` to print the PID and `kill $$` to stop it.",
		"Use ``echo $$`` then ``kill $$`` here.",
		"A `$$` and\nanother `$$` on the next line.",
	}
	for _, in := range inputs {
		m := newMathPreprocessor()
		got := m.preprocess(in)
		if strings.Contains(got, "MDPMATH") {
			t.Errorf("preprocess(%q) = %q; want no math", in, got)
		}
		if got != in {
			t.Errorf("preprocess(%q) changed source: %q", in, got)
		}
	}
}

// TestCodeSpanDoesNotCrossParagraphs pins that an unmatched backtick does not
// pair with a backtick paragraphs later and hide the math in between.
func TestCodeSpanDoesNotCrossParagraphs(t *testing.T) {
	in := "A stray ` backtick.\n\n$$\nx^2\n$$\n\nAnother ` here.\n"
	m := newMathPreprocessor()
	if got := m.preprocess(in); !strings.Contains(got, "MDPMATHBLOCK") {
		t.Errorf("display math hidden by cross-paragraph code span: %q", got)
	}
}

// TestDollarDelimiterPandocRules pins Pandoc's tex_math_dollars rules: the
// opening $ is not followed by whitespace, the closing $ is not preceded by
// whitespace and not followed by a digit. Prices therefore stay text.
func TestDollarDelimiterPandocRules(t *testing.T) {
	cases := []struct {
		in   string
		math []string // expected inline formula contents, in order
	}{
		{"Plans cost $5/$10 per month.", nil},
		{"Between $5-$10 or $20,000 and $30,000.", nil},
		{"It costs $5 and $10.", nil},
		{"Pay $ 5 and $ 6.", nil},
		{"Euler $e^{i\\pi}+1=0$ holds.", []string{`e^{i\pi}+1=0`}},
		{"Set $x$, then $y_1$.", []string{"x", "y_1"}},
		{"Price $5 then $x$.", []string{"x"}},
		{`Escaped \$x\$ stays text, $y$ is math.`, []string{"y"}},
		{`Content may hold an escaped dollar: $a\$b$.`, []string{`a\$b`}},
		{`Double backslash closes: $a\\$.`, []string{`a\\`}},
		{"$x$5 is not math", nil},
	}
	for _, tc := range cases {
		m := newMathPreprocessor()
		m.preprocess(tc.in)
		if fmt.Sprint(m.inlines) != fmt.Sprint(tc.math) || len(m.inlines) != len(tc.math) {
			t.Errorf("preprocess(%q) inline math = %q, want %q", tc.in, m.inlines, tc.math)
		}
	}
}
