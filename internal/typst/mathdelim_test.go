package typst

import (
	"bytes"
	"html"
	"log/slog"
	"regexp"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/markdown"
)

// mathDelimCorpus exercises every delimiter rule of the HTML pipeline.
var mathDelimCorpus = []string{
	"Plans cost $5/$10 per month.",
	"Between $5-$10 or $20,000 and $30,000.",
	"It costs $5 and $10.",
	"Pay $ 5 and $ 6.",
	"Euler $e^{i\\pi}+1=0$ holds.",
	"Set $x$, then $y_1$.",
	"Price $5 then $x$.",
	`Escaped \$x\$ stays text, $y$ is math.`,
	`Content may hold an escaped dollar: $a\$b$.`,
	`Double backslash closes: $a\\$.`,
	"$x$5 is not math",
	"Use `echo $$` to print the PID and `kill $$` to stop it.",
	"A stray ` backtick.\n\n$$\nx^2\n$$\n\nAnother ` here.\n",
	"The rate is $$10^{-7}$$ per day.",
	"$$\n\\frac{a}{b}\n$$",
	"> $$ a_1 $$\n",
	"text\n$$\na\n$$\nmore text",
	"- item $a*b*c$ and $d_e_f$\n- $$x$$",
	"```\n$not math$\n```\n\n$math$",
	"    $indented code$\n\npara $x$",
	"Two $a$ formulas $b$ on a line, $ c$ not, $d $ not.",
	"Multi\n$$\na \\\\\nb\n$$\n",
	"Unclosed $$ display and $x$ inline.",
	"Line $a\nb$ split.",
	"| a | b |\n|---|---|\n| $x|y$ | $z$ |",
	"# Heading $E=mc^2$\n\nBody.",
}

var mathSpanPattern = regexp.MustCompile(`(?s)<span class="math math-(inline|display)">(.*?)</span>`)

// TestMathDelimitersMatchHTML checks that the Typst converter finds exactly
// the formulas the HTML pipeline renders, in the same order: the delimiter
// rules are mirrored from internal/markdown, and must not drift.
func TestMathDelimitersMatchHTML(t *testing.T) {
	parser := markdown.NewParser()
	for _, md := range mathDelimCorpus {
		htmlOut, _, err := parser.Parse([]byte(md))
		if err != nil {
			t.Fatal(err)
		}
		var want []mathFormula
		for _, m := range mathSpanPattern.FindAllStringSubmatch(htmlOut, -1) {
			body := html.UnescapeString(m[2])
			display := m[1] == "display"
			delim := "$"
			if display {
				delim = "$$"
			}
			want = append(want, mathFormula{src: strings.TrimSuffix(strings.TrimPrefix(body, delim), delim), display: display})
		}
		_, got := extractMath([]byte(md))
		if len(got) != len(want) {
			t.Errorf("%q: found %d formulas %+v, HTML has %d %+v", md, len(got), got, len(want), want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%q: formula %d = %+v, HTML has %+v", md, i, got[i], want[i])
			}
		}
	}
}

func TestRestoreMathSource(t *testing.T) {
	src, formulas := extractMath([]byte("a $x_1$ b\n\n$$\ny\n$$\n"))
	if got, want := restoreMathSource(string(src), formulas), "a $x_1$ b\n\n$$\ny\n$$\n"; got != want {
		t.Errorf("restore = %q, want %q", got, want)
	}
	// Text that merely resembles a placeholder is left alone.
	if got := restoreMathSource(mathPlaceholderPrefix+"999999 "+mathPlaceholderPrefix+"x", formulas); got != mathPlaceholderPrefix+"999999 "+mathPlaceholderPrefix+"x" {
		t.Errorf("restore changed a non-placeholder: %q", got)
	}
}

// TestConvertMath pins how formulas reach the Typst document.
func TestConvertMath(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"inline", "Euler $e^{i\\pi}+1=0$ holds.", "Euler $e^(i π) + 1 = 0$ holds."},
		{"display", "$$\n\\frac{a}{b}\n$$", "$ frac(a, b) $"},
		{"display inside a paragraph", "text\n$$\na\n$$\nmore", "text $ a $ more"},
		{"gitbook inline double dollar", "rate $$10^{-7}$$ per day", "rate $10^(- 7)$ per day"},
		{"emphasis characters stay math", "$a*b*c$ and $d_e f_g$", "$a * b * c$ and $d_(e) f_(g)$"},
		{"prices are text", "It costs $5 and $10.", `It costs \$5 and \$10.`},
		{"math in a heading", "## Energy $E=mc^2$", "== Energy $E = m c^(2)$ <mdpress:0:energy-emc2>"},
		{"math in a link", "[see $x$](https://e.com)", `#link("https://e.com")[see $x$]`},
		{"math in a table", "| $x$ |\n|---|\n| $y_1$ |", "#table(\n  columns: 1,\n  align: (auto,),\n  table.header([$x$], ),\n  [$y_(1)$], \n)"},
		{"math in alt text is source", "![area $\\pi r^2$](a.png)", `#image("a.png", alt: "area $\\pi r^2$")`},
		{"code span keeps dollars", "`$x$` and $y$", "`$x$` and $y$"},
		{"code block keeps dollars", "```\n$x$\n```", "```\n$x$\n```"},
		{"empty formula", "a $$ $$ b", `a  b`},
		{"aligned display", "$$\n\\begin{aligned} a &= b \\\\ c &= d \\end{aligned}\n$$", `$ a & = b \ c & = d $`},
	}
	for _, tt := range tests {
		if got := convert(tt.in); got != tt.want {
			t.Errorf("%s: Convert(%q)\n got: %q\nwant: %q", tt.name, tt.in, got, tt.want)
		}
	}
}

// An unsupported formula is shown as its source and reported once per
// unsupported command.
func TestConvertMathFallback(t *testing.T) {
	var logs bytes.Buffer
	c := &MarkdownToTypstConverter{Logger: slog.New(slog.NewTextHandler(&logs, nil))}
	got := c.Convert("Inline $\\href{u}{x}$ and $\\href{v}{y}$.\n\n$$\n\\begin{tikzcd} A \\end{tikzcd}\n$$")
	want := "Inline #raw(lang: \"latex\", \"\\\\href{u}{x}\") and #raw(lang: \"latex\", \"\\\\href{v}{y}\");.\n\n" +
		"#raw(block: true, lang: \"latex\", \"\\\\begin{tikzcd} A \\\\end{tikzcd}\")"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if n := strings.Count(logs.String(), `reason="unsupported LaTeX \\href"`); n != 1 {
		t.Errorf("want one \\href warning, got %d:\n%s", n, logs.String())
	}
	if !strings.Contains(logs.String(), `environment \"tikzcd\"`) {
		t.Errorf("missing tikzcd warning:\n%s", logs.String())
	}
}

// TestMathDocumentCompiles converts a document full of formulas in every
// context Markdown allows and compiles it with the real typst CLI.
func TestMathDocumentCompiles(t *testing.T) {
	md := strings.Join(append(append([]string{}, mathDelimCorpus...),
		"# Maxwell $\\nabla \\cdot \\mathbf{E} = \\frac{\\rho}{\\varepsilon_0}$",
		"Quadratic: $x = \\frac{-b \\pm \\sqrt{b^2-4ac}}{2a}$.",
		"$$\n\\int_{-\\infty}^{\\infty} e^{-x^2}\\,dx = \\sqrt{\\pi}\n$$",
		"$$\n\\sum_{n=1}^{\\infty} \\frac{1}{n^2} = \\frac{\\pi^2}{6}\n$$",
		"$$\n\\lim_{x \\to 0} \\frac{\\sin x}{x} = 1\n$$",
		"$$\n\\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}^{-1} = \\frac{1}{ad-bc}\\begin{pmatrix} d & -b \\\\ -c & a \\end{pmatrix}\n$$",
		"$$\n|x| = \\begin{cases} x & x \\geq 0 \\\\ -x & \\text{otherwise} \\end{cases}\n$$",
		"$$\n\\begin{align} f(x) &= (x+1)^2 \\\\ &= x^2 + 2x + 1 \\end{align}\n$$",
		"> Quote with $\\alpha$ and\n>\n> $$\n> \\beta\n> $$",
		"- list $\\mathbb{R}^n$\n  - nested $\\left\\langle u, v \\right\\rangle$",
		"Footnote[^m].\n\n[^m]: With $\\hat{x}$.",
		"Unsupported $\\href{a}{b}$ falls back.",
		"$$\n\\begin{tikzcd} A \\arrow[r] & B \\end{tikzcd}\n$$",
		"Inline lines $a \\\\ b$ and alignment $a & b$.",
	), "\n\n")
	compileTypst(t, convert(md))
}
