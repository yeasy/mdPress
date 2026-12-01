package typst

import (
	"errors"
	"sort"
	"strings"
	"testing"
)

// latexCases pins the Typst written for the supported LaTeX subset.
var latexCases = []struct {
	name, in, want string
}{
	// Atoms
	{"letters are separate atoms", "ab", "a b"},
	{"numbers stay whole", "3.14 + 42", "3.14 + 42"},
	{"trailing dot is not a decimal point", "1.", "1 ."},
	{"operators", "a+b-c=d<e>f!", "a + b - c = d < e > f !"},
	{"no shorthand forms across atoms", "a<=b -> c", "a < = b - > c"},
	{"brackets print as written", "f(x)=[0,1)", `f \( x \) = \[ 0 \, 1 \)`},
	{"slash is not a fraction", "a/b", `a \/ b`},
	{"punctuation is escaped", `a;b:c|d`, `a \; b \: c\|d`},
	// Typst prints the spaces next to a bar, so none are written there; a
	// binary operator's spacing does not depend on them.
	{"bars are tight", `|x| + \|v\|_2 \mid y`, `\|x\|+\‖v\‖_(2) \∣ y`},
	{"non-ASCII letters are atoms", "面积=πr", "面 积 = π r"},
	{"comment", "a % note\n+ b", "a + b"},
	{"tilde is a space", "a~b", "a #h(0.3333em) b"},

	// Scripts
	{"subscript", "x_i", "x_(i)"},
	{"superscript", "x^2", "x^(2)"},
	{"both scripts", "x_i^2", "x_(i)^(2)"},
	{"group scripts", "x_{i+1}^{2n}", "x_(i + 1)^(2 n)"},
	{"one digit argument", "x^12", "x^(1) 2"},
	{"empty base", "{}^{14}_{6}C", `""_(6)^(14) C`},
	{"script without base", "^2", `""^(2)`},
	{"group base", "{a+b}^2", "attach(a + b, t: 2)"},
	{"primes", "f'(x) + f''", `f' \( x \) + f''`},
	{"prime and script", "x'^2", "x'^(2)"},
	{"command script", `x_\alpha`, "x_(α)"},
	{"nested scripts", "e^{x^2}", "e^(x^(2))"},
	{"empty script", "x_{}", `x_("")`},
	{"code base takes attach", `\phantom{x}^2`, `attach(#hide($x$), t: 2)`},

	// Fractions, roots, binomials
	{"frac", `\frac{a}{b}`, "frac(a, b)"},
	{"frac digits", `\frac12`, "frac(1, 2)"},
	{"dfrac", `\dfrac{1}{x}`, "display(frac(1, x))"},
	{"tfrac", `\tfrac{1}{x}`, "inline(frac(1, x))"},
	{"frac with comma", `\frac{a,b}{c}`, `frac(a \, b, c)`},
	{"empty frac", `\frac{}{b}`, `frac("", b)`},
	{"over", `{a \over b}`, "frac(a, b)"},
	{"choose", `{n \choose k}`, "binom(n, k)"},
	{"binom", `\binom{n}{k}`, "binom(n, k)"},
	{"sqrt", `\sqrt{x}`, "sqrt(x)"},
	{"nth root", `\sqrt[3]{x+1}`, "root(3, x + 1)"},

	// Symbols
	{"greek", `\alpha\beta\Gamma\varepsilon\epsilon\phi\varphi`, "α β Γ ε ϵ ϕ φ"},
	{"operators and relations", `a \cdot b \times c \pm d \leq e \geq f \neq g \approx h`, "a \\⋅ b \\× c \\± d \\≤ e \\≥ f \\≠ g \\≈ h"},
	{"calculus", `\infty \partial \nabla`, "\\∞ \\∂ \\∇"},
	{"arrows", `\to \rightarrow \Rightarrow \iff \mapsto`, "\\→ \\→ \\⇒ \\⟺ \\↦"},
	{"sets and logic", `\in \notin \subseteq \cup \cap \forall \exists \emptyset`, "\\∈ \\∉ \\⊆ \\∪ \\∩ \\∀ \\∃ \\∅"},
	{"dots", `\ldots \cdots \vdots \ddots`, "\\… \\⋯ \\⋮ \\⋱"},
	{"escaped characters", `\{ \} \# \$ \% \& \_ \|`, `\{ \} \# \$ \% \& \_\‖`},
	{"negation", `\not= \not\in \not\equiv`, "\\≠ \\∉ \\≢"},
	{"spacing", `a\,b\:c\;d\!e\quad f\qquad g\ h`, "a thin b med c thick d #h(-0.1667em) e quad f wide g #h(0.3333em) h"},
	{"hspace", `a\hspace{1em}b\kern2pt c\mkern18mu d`, "a #h(1em) b #h(2pt) c #h(1.0000em) d"},

	// Large operators
	{"sum with bounds", `\sum_{i=1}^{n} i`, "\\∑_(i = 1)^(n) i"},
	{"product", `\prod_{k} a_k`, "\\∏_(k) a_(k)"},
	{"integral", `\int_0^1 f(x)\,dx`, `\∫_(0)^(1) f \( x \) thin d x`},
	{"closed integral", `\oint_C`, "\\∮_(C)"},
	{"limits", `\sum\limits_{i} x`, "limits(\\∑)_(i) x"},
	{"nolimits", `\sum\nolimits_{i}`, "scripts(\\∑)_(i)"},
	{"lim", `\lim_{x \to 0} f(x)`, `op("lim", limits: #true)_(x \→ 0) f \( x \)`},
	{"functions", `\sin x + \log_2 n`, `op("sin") x + op("log")_(2) n`},
	{"liminf", `\liminf_{n} a_n`, `op("lim inf", limits: #true)_(n) a_(n)`},
	{"operatorname", `\operatorname{rank} A`, `op("rank", limits: #false) A`},
	{"operatorname*", `\operatorname*{argmax}_x f`, `op("argmax", limits: #true)_(x) f`},
	{"substack", `\sum_{\substack{i<n \\ j<m}} a`, `\∑_(i < n \ j < m) a`},
	{"overset", `\overset{def}{=}`, "limits(=)^(d e f)"},
	{"underset", `\underset{x}{\arg\min}`, `limits(op("arg") op("min", limits: #true))_(x)`},
	{"stackrel", `\stackrel{?}{=}`, "limits(=)^(?)"},
	{"xrightarrow", `\xrightarrow[b]{f}`, "limits(\\⟶)_(b)^(f)"},

	// Delimiters
	{"left right", `\left( \frac{a}{b} \right)`, `lr(\( frac(a, b) \))`},
	{"left right brackets", `\left[ x \right]`, `lr(\[ x \])`},
	{"left right braces", `\left\{ x \right\}`, `lr(\{ x \})`},
	{"left right bars", `\left| x \right|`, `lr(\| x \|)`},
	{"left right norm", `\left\| x \right\|`, "lr(\\‖ x \\‖)"},
	{"left right angle", `\left\langle x, y \right\rangle`, `lr(\⟨ x \, y \⟩)`},
	{"null delimiter", `\left. \frac{df}{dx} \right|_{x=0}`, `lr(frac(d f, d x) \|)_(x = 0)`},
	{"mismatched delimiters", `\left[ 0, 1 \right)`, `lr(\[ 0 \, 1 \))`},
	{"middle", `\left\{ x \middle| x > 0 \right\}`, `lr(\{ x mid(\|) x > 0 \})`},
	{"big", `\big( x \Big)`, `lr(\(, size: #1.2em) x lr(\), size: #1.8em)`},
	{"floor ceil", `\lfloor x \rfloor + \lceil y \rceil`, "\\⌊ x \\⌋ + \\⌈ y \\⌉"},

	// Fonts and text
	{"mathbf", `\mathbf{v}`, "upright(bold(v))"},
	{"boldsymbol", `\boldsymbol{\alpha}`, "bold(α)"},
	{"mathrm", `\mathrm{d}x`, "upright(d) x"},
	{"mathbb", `\mathbb{R}^n`, "bb(R)^(n)"},
	{"mathcal", `\mathcal{O}(n)`, `cal(O) \( n \)`},
	{"mathfrak", `\mathfrak{g}`, "frak(g)"},
	{"mathsf mathtt", `\mathsf{A}\mathtt{B}`, "sans(A) mono(B)"},
	{"mathnormal", `\mathnormal{x}`, "x"},
	{"text", `x \text{ if } y`, `x" if "y`},
	{"text with quotes", `\text{say "hi"}`, `"say \"hi\""`},
	{"textbf", `\textbf{bold}`, "#strong[bold]"},
	{"textit", `\textit{it}`, "#emph[it]"},
	{"texttt", `\texttt{a_b}`, `#raw("a_b")`},
	{"mbox", `\mbox{max}`, `"max"`},
	{"old font switch", `{\bf x} y`, "upright(bold(x)) y"},
	{"displaystyle", `\displaystyle\sum_i x`, "display(\\∑_(i) x)"},
	{"color", `\color{red} x + y`, "text(fill: #red, x + y)"},
	{"textcolor", `\textcolor{blue}{x}`, "text(fill: #blue, x)"},
	{"hex color", `\textcolor{#ff0000}{x}`, `text(fill: #rgb("#ff0000"), x)`},
	{"HTML color", `\color[HTML]{00FF00}{x}`, `text(fill: #rgb("#00FF00"), x)`},

	// Accents and decorations
	{"hat bar vec", `\hat{x} \bar{y} \vec{v}`, "hat(x) macron(y) arrow(v)"},
	{"dots accents", `\dot{x} \ddot{x}`, "dot(x) dot.double(x)"},
	{"tilde", `\tilde{a}\widetilde{ab}`, "tilde(a) tilde(a b)"},
	{"overline underline", `\overline{AB} \underline{x}`, "overline(A B) underline(x)"},
	{"overbrace", `\overbrace{a+b}^{n}`, "overbrace(a + b, n)"},
	{"underbrace", `\underbrace{a+b}_{\text{sum}}`, `underbrace(a + b, "sum")`},
	{"boxed inline", `\boxed{x}`, `#box(stroke: 0.5pt, inset: 0.25em, $x$)`},
	{"cancel", `\cancel{x}\bcancel{y}\xcancel{z}`, "cancel(x) cancel(y, inverted: #true) cancel(z, cross: #true)"},
	{"pmod", `a \equiv b \pmod{n}`, `a \≡ b quad \( op("mod") thin n \)`},

	// Environments
	{"pmatrix", `\begin{pmatrix} a & b \\ c & d \end{pmatrix}`, `mat(delim: "(", a, b; c, d)`},
	{"bmatrix", `\begin{bmatrix} 1 & 0 \\ 0 & 1 \\ \end{bmatrix}`, `mat(delim: "[", 1, 0; 0, 1)`},
	{"vmatrix", `\begin{vmatrix} a & b \\ c & d \end{vmatrix}`, `mat(delim: "|", a, b; c, d)`},
	{"Vmatrix", `\begin{Vmatrix} a \end{Vmatrix}`, `mat(delim: "‖", a)`},
	{"Bmatrix", `\begin{Bmatrix} a \end{Bmatrix}`, `mat(delim: "{", a)`},
	{"matrix", `\begin{matrix} a & \\ & d \end{matrix}`, `mat(delim: #none, a, ""; "", d)`},
	{"matrix with dots", `\begin{pmatrix} a_{11} & \cdots \\ \vdots & \ddots \end{pmatrix}`, `mat(delim: "(", a_(11), \⋯; \⋮, \⋱)`},
	{"array", `\left(\begin{array}{c|c} 1 & 2 \\ \hline 3 & 4 \end{array}\right)`, `lr(\( mat(delim: #none, 1, 2; 3, 4) \))`},
	{"cases", `f(x) = \begin{cases} 0 & x < 0 \\ x & \text{otherwise} \end{cases}`, `f \( x \) = cases(0 & x < 0, x & "otherwise")`},
	{"rcases", `\begin{rcases} a \\ b \end{rcases}`, "cases(reverse: #true, a, b)"},
	{"aligned alone", `\begin{aligned} a &= b + c \\ &= d \end{aligned}`, `a & = b + c \ & = d`},
	{"align* alone", `\begin{align*} x &= 1 \\ y &= 2 \end{align*}`, `x & = 1 \ y & = 2`},
	{"aligned nested", `x = \left\{\begin{aligned} a &= 1 \\ b &= 2 \end{aligned}\right.`, `x = lr(\{ mat(delim: #none, a & = 1; b & = 2))`},
	{"gathered", `\begin{gathered} a \\ b \end{gathered}`, `a \ b`},
	{"equation", `\begin{equation} E = mc^2 \label{eq:1} \end{equation}`, "E = m c^(2)"},
	{"alignat", `\begin{alignat}{2} a &= b & c &= d \end{alignat}`, "a & = b & c & = d"},
	{"top-level rows", `a = b \\ c = d`, `a = b \ c = d`},
	{"top-level alignment", `a &= b \\ c &= d`, `a & = b \ c & = d`},
	{"row spacing argument", `a \\[2pt] b`, `a \ b`},
	{"tag", `E = mc^2 \tag{1}`, `E = m c^(2) quad "(1)"`},
	{"nonumber", `a \nonumber \\ b \notag`, `a \ b`},
}

func TestConvertLaTeXMath(t *testing.T) {
	for _, tt := range latexCases {
		if tt.want == "" {
			continue // compile-only case
		}
		got, err := convertLaTeXMath(tt.in, false)
		if err != nil {
			t.Errorf("%s: convertLaTeXMath(%q) error: %v", tt.name, tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("%s: convertLaTeXMath(%q)\n got: %s\nwant: %s", tt.name, tt.in, got, tt.want)
		}
	}
}

func TestConvertLaTeXMathDisplayBoxed(t *testing.T) {
	got, err := convertLaTeXMath(`\boxed{\frac{a}{b}}`, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := `#box(stroke: 0.5pt, inset: 0.25em, $display(frac(a, b))$)`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestConvertLaTeXMathTextEscapes(t *testing.T) {
	got, err := convertLaTeXMath(`\text{a \& b \$5 50\% \{x\} ~}`, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := "\"a & b $5 50% {x}  \""; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Constructs outside the subset, and malformed input, are reported instead
// of being guessed at.
func TestConvertLaTeXMathRejects(t *testing.T) {
	tests := []struct {
		in        string
		construct string // the unsupported construct, or "" for a syntax error
	}{
		{`\href{x}{y}`, `\href`},
		{`\begin{tikzcd} a \end{tikzcd}`, `environment "tikzcd"`},
		{`\text{$x$}`, "math inside text"},
		{`\text{\LaTeX}`, `\LaTeX inside text`},
		{`\color{chartreuse} x`, `color "chartreuse"`},
		{`\left< x \right\uparrowbar`, `delimiter "uparrowbar"`},
		{`\not\heartsuit`, `\not\heartsuit`},
		{`\frac{a}`, ""},
		{`{a`, ""},
		{`a}`, ""},
		{`x^`, ""},
		{`x^2^3`, ""},
		{`x_1_2`, ""},
		{`\left( x`, ""},
		{`\right)`, ""},
		{`\begin{pmatrix} a`, ""},
		{`\begin{pmatrix} a \end{bmatrix}`, ""},
		{`\`, ""},
		{`\sum\limits`, ""},
		{`\limits`, ""},
		{`\hspace{1 furlong}`, `length "1furlong"`},
		{strings.Repeat("{", 200) + "x" + strings.Repeat("}", 200), "nesting deeper than 64 levels"},
	}
	for _, tt := range tests {
		got, err := convertLaTeXMath(tt.in, false)
		if tt.in == `\sum\limits` {
			// \limits applies to the operator before it; this one is fine.
			if err != nil {
				t.Errorf("%q: unexpected error %v", tt.in, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("convertLaTeXMath(%q) = %q, want an error", tt.in, got)
			continue
		}
		var u *errMathUnsupported
		switch {
		case tt.construct == "" && !errors.Is(err, errMathSyntax):
			t.Errorf("%q: error %v, want a syntax error", tt.in, err)
		case tt.construct != "" && (!errors.As(err, &u) || u.construct != tt.construct):
			t.Errorf("%q: error %v, want unsupported %s", tt.in, err, tt.construct)
		}
	}
}

// mathCompileCorpus is every supported construct: the table above, plus
// every symbol, operator, font and accent command and every environment, so
// that a renamed Typst symbol or function fails here rather than in a book.
func mathCompileCorpus() []string {
	var corpus []string
	for _, tt := range latexCases {
		corpus = append(corpus, tt.in)
	}
	var names []string
	for name := range texSymbols {
		names = append(names, name)
	}
	for name := range texOperators {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		corpus = append(corpus, `x \`+name+`_{i}^{2} y`)
	}
	var fns []string
	for name := range texFontFunctions {
		fns = append(fns, name)
	}
	for name := range texAccents {
		fns = append(fns, name)
	}
	sort.Strings(fns)
	for _, name := range fns {
		corpus = append(corpus, `\`+name+`{x_1 y}^2`, `\`+name+`{}`)
	}
	for name := range texExtensibleArrows {
		corpus = append(corpus, `a \`+name+`{x_1 y} b`, `a \`+name+`[z]{} b`)
	}
	var envs []string
	for name := range texEnvironments {
		envs = append(envs, name)
	}
	sort.Strings(envs)
	for _, name := range envs {
		args := ""
		switch texEnvironments[name].args {
		case envColumnSpec:
			args = "{cc}"
		case envCount:
			args = "{2}"
		}
		corpus = append(corpus,
			`\begin{`+name+`}`+args+` a & b \\ c & d \end{`+name+`}`,
			`x = \begin{`+name+`}`+args+` a & \frac{1}{2} \\ & d \\ \end{`+name+`} + 1`,
			`\left( \begin{`+name+`}`+args+` a \end{`+name+`} \right)^2`)
	}
	for name := range texBigSizes {
		corpus = append(corpus, `\`+name+`( x \`+name+`\} \`+name+`.`)
	}
	for name := range texDelimiters {
		corpus = append(corpus, `\left\`+name+` x \right\`+name)
	}
	for key := range texNegations {
		corpus = append(corpus, `a \not`+key+` b`)
	}
	for name := range texColors {
		corpus = append(corpus, `\textcolor{`+name+`}{x}`, `{\color{`+name+`} y}`)
	}
	for c := byte(' '); c < 0x7f; c++ {
		if !strings.ContainsRune(`\{}%^_&$`, rune(c)) {
			corpus = append(corpus, "x"+string(c)+"y", string(c)+"^2", `\text{`+string(c)+`}`)
		}
		corpus = append(corpus, `\`+string(c))
	}
	return corpus
}

// TestConvertLaTeXMathCompiles compiles every formula of the corpus, inline
// and display, with the real typst CLI: whatever the converter accepts must
// compile.
func TestConvertLaTeXMathCompiles(t *testing.T) {
	requireTypst(t)
	var b strings.Builder
	n := 0
	for _, src := range mathCompileCorpus() {
		for _, display := range []bool{false, true} {
			got, err := convertLaTeXMath(src, display)
			if err != nil {
				continue
			}
			n++
			if display {
				b.WriteString("$ " + got + " $\n\n")
			} else {
				b.WriteString("Text $" + got + "$ text.\n\n")
			}
		}
	}
	if n < 1000 {
		t.Fatalf("only %d formulas converted; the corpus is not exercising the converter", n)
	}
	compileTypst(t, b.String())
}

func TestTokenizeTeX(t *testing.T) {
	toks, err := tokenizeTeX(`\alpha\,x^{2}_1 \\ % c` + "\n" + `\ y&`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tok := range toks {
		switch tok.kind {
		case tokCommand:
			got = append(got, `\`+tok.text)
		case tokChar:
			got = append(got, tok.text)
		case tokSpace:
			got = append(got, "␣")
		case tokOpen:
			got = append(got, "{")
		case tokClose:
			got = append(got, "}")
		case tokSup:
			got = append(got, "^")
		case tokSub:
			got = append(got, "_")
		case tokAmp:
			got = append(got, "&")
		case tokEOF:
			got = append(got, "EOF")
		}
	}
	want := `\alpha \, x ^ { 2 } _ 1 ␣ \\ ␣ ␣ \  y & EOF`
	if s := strings.Join(got, " "); s != want {
		t.Errorf("tokens = %s\nwant     %s", s, want)
	}
}
