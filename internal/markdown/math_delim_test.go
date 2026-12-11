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

// TestMathInAttributeRestoresAsText pins that a formula inside an attribute
// value (image alt text, link title) is restored as plain text: a <span> there
// broke the markup of the surrounding tag.
func TestMathInAttributeRestoresAsText(t *testing.T) {
	p := NewParser()
	cases := []struct {
		in, want string
	}{
		{"![E $E=mc^2$](a.png)", `alt="E $E=mc^2$"`},
		{`[link](u.html "the $x<y$ case")`, `title="the $x&lt;y$ case"`},
	}
	for _, tc := range cases {
		out, _, err := p.Parse([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("Parse(%q) = %s; want it to contain %s", tc.in, out, tc.want)
		}
		if strings.Contains(out, "<span") {
			t.Errorf("Parse(%q) put a span inside an attribute: %s", tc.in, out)
		}
	}
}

// TestMathRestoreRawTextVerbatim pins that a placeholder inside a raw-text
// element (<script>, <style>) is restored byte-for-byte, unescaped.
func TestMathRestoreRawTextVerbatim(t *testing.T) {
	m := newMathPreprocessor()
	src := "<script>var s = \"$a<b$\";</script>\n\nText $c$.\n"
	out := m.postprocess(m.preprocess(src))
	if !strings.Contains(out, `var s = "$a<b$";`) {
		t.Errorf("script content altered: %s", out)
	}
	if !strings.Contains(out, `<span class="math math-inline">$c$</span>`) {
		t.Errorf("text math not restored: %s", out)
	}
}

// TestMathRestoreUnknownPlaceholderLiteral pins that text that merely looks
// like a placeholder survives unchanged.
func TestMathRestoreUnknownPlaceholderLiteral(t *testing.T) {
	m := newMathPreprocessor()
	m.inlines = []string{"x"}
	in := "<p>MDPMATHINLINE000000 MDPMATHINLINE000007 MDPMATH MDPMATHBLOCK12</p>"
	want := `<p><span class="math math-inline">$x$</span> MDPMATHINLINE000007 MDPMATH MDPMATHBLOCK12</p>`
	if got := m.postprocess(in); got != want {
		t.Errorf("postprocess = %s\nwant %s", got, want)
	}
}

func mathRestoreBenchInput(n int) (*mathPreprocessor, string) {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "Formula %d is $x_{%d}^2$ and display:\n\n$$\ny_{%d}\n$$\n\n", i, i, i)
	}
	m := newMathPreprocessor()
	html := "<p>" + m.preprocess(b.String()) + "</p>"
	return m, html
}

// BenchmarkMathRestore measures placeholder restoration for a chapter with
// 3000 formulas (1500 inline + 1500 display).
func BenchmarkMathRestore(b *testing.B) {
	m, html := mathRestoreBenchInput(1500)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.postprocess(html)
	}
}

// A renderer can run out of placeholders for one kind of formula while the
// other kind still fits. Rejected formulas must survive as literal source.
func TestReplaceMathPreservesRejectedFormulas(t *testing.T) {
	const src = "Price $5 and $10. Keep $x$.\n$$y$$\n`$code$`"
	got := ReplaceMath(src, func(b *strings.Builder, display bool, content, pending string) bool {
		if !display {
			return false
		}
		b.WriteString(pending + "[" + content + "]")
		return true
	})
	if want := "Price $5 and $10. Keep $x$.\n[y]\n`$code$`"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
