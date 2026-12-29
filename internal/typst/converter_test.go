package typst

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func convert(md string) string {
	return (&MarkdownToTypstConverter{}).Convert(md)
}

// TestConvertBlocks pins the Typst emitted for each block construct.
func TestConvertBlocks(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"atx headings", "# One\n\n## Two\n\n###### Six", "= One <mdpress:0:one>\n\n== Two <mdpress:0:two>\n\n====== Six <mdpress:0:six>"},
		{"heading closing hashes dropped", "## Title ##", "== Title <mdpress:0:title>"},
		{"setext headings", "Title\n=====\n\nSub\n---", "= Title <mdpress:0:title>\n\n== Sub <mdpress:0:sub>"},
		{"heading with specials", "# C# & $5 // notes", `= C\# & \$5 \/\/ notes <mdpress:0:c--5--notes>`},
		{"custom heading id becomes a label", "# Intro {#intro}", "= Intro <mdpress:0:intro>"},
		{"duplicate headings get the HTML suffix", "# A\n\n# A", "= A <mdpress:0:a>\n\n= A <mdpress:0:a-2>"},
		{"non-ASCII id uses the label function", "# 安装 指南", "= 安装 指南\n#label(\"mdpress:0:安装-指南\")"},
		{"empty heading has no label", "#", "="},
		{"paragraphs", "First para.\n\nSecond para.", "First para.\n\nSecond para."},
		{"soft wrap is a space", "one\ntwo", "one two"},
		{"hard breaks", "one  \ntwo\\\nthree", "one#linebreak()two#linebreak()three"},
		{"thematic break", "a\n\n***\n\nb", "a\n\n#line(length: 100%)\n\nb"},
		{"unordered list", "- a\n- b", "#list(tight: true,\n  [a],\n  [b],\n)"},
		{"plus list is a bullet list", "+ a\n+ b", "#list(tight: true,\n  [a],\n  [b],\n)"},
		{"ordered list", "1. a\n2. b", "#enum(tight: true,\n  [a],\n  [b],\n)"},
		{"ordered list start", "5. a\n6. b", "#enum(start: 5, tight: true,\n  [a],\n  [b],\n)"},
		{"paren ordered list", "3) c", "#enum(start: 3, tight: true,\n  [c],\n)"},
		{
			"nested list",
			"- a\n  - b\n- c",
			"#list(tight: true,\n  [a\n#list(tight: true,\n  [b],\n)],\n  [c],\n)",
		},
		{"loose list", "- a\n\n  more\n- b", "#list(tight: false,\n  [a\n\nmore],\n  [b],\n)"},
		{"task list", "- [ ] todo\n- [x] done", "#list(tight: true,\n  [☐ todo],\n  [☑ done],\n)"},
		{"blockquote", "> quoted\n> text", "#quote(block: true)[quoted text]"},
		{"blockquote paragraphs", "> a\n>\n> b", "#quote(block: true)[a\n\nb]"},
		{"heading inside a container", "> # T", "#quote(block: true)[#heading(level: 1)[T]<mdpress:0:t>]"},
		{"fenced code", "```go\nx := 1\n```", "```go\nx := 1\n```"},
		{"tilde fence", "~~~python\n# not a heading\n~~~", "```python\n# not a heading\n```"},
		{"indented code", "    indented\n    more", "```\nindented\nmore\n```"},
		{"info string metadata is not code", "```python title=\"x\"\npass\n```", "```python\npass\n```"},
		{"lang Typst cannot parse", "```c++\nint x;\n```", `#raw(block: true, lang: "c++", "int x;")`},
		{
			"table",
			"| a | b | c |\n|:--|--:|:-:|\n| 1 | 2 |",
			"#table(\n  columns: 3,\n  align: (left, right, center,),\n  table.header([a], [b], [c], ),\n  [1], [2], [], \n)",
		},
		{"html comment dropped", "<!-- note to self -->\n\ntext", "text"},
		{"html block keeps its text", "<div class=\"x\">Hi &amp; bye</div>", "Hi & bye"},
		{"link reference definition", "[x]: https://e.com\n\ntext", "text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := convert(tt.in); got != tt.want {
				t.Errorf("Convert(%q)\n got: %q\nwant: %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestConvertInlines pins the Typst emitted for each inline construct.
func TestConvertInlines(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"emphasis", "*a* and _b_", "#emph[a] and #emph[b]"},
		{"strong", "**a** and __b__", "#strong[a] and #strong[b]"},
		{"strong emphasis", "***a***", "#emph[#strong[a]]"},
		{"nested", "*a **b** c*", "#emph[a #strong[b] c]"},
		{"intraword strong", "**API**s", "#strong[API]s"},
		{"intraword underscores are literal", "snake_case_name", `snake\_case\_name`},
		{"strikethrough", "~~gone~~", "#strike[gone]"},
		{"emphasis across a soft wrap", "*a\nb*", "#emph[a b]"},
		{"code span", "use `go test` now", "use `go test` now"},
		{"code span keeps specials verbatim", "`$x // @y #z`", "`$x // @y #z`"},
		{"code span containing a backtick", "``a`b``", `#raw("a` + "`" + `b")`},
		{"code span followed by paren", "`f`(x)", "`f`(x)"},
		{"external link", "[docs](https://e.com/a_b#c)", `#link("https://e.com/a_b#c")[docs]`},
		{"link text is escaped", "[a [b] // c](https://e.com)", `#link("https://e.com")[a \[b\] \/\/ c]`},
		{"link text keeps formatting", "[**b**](https://e.com)", `#link("https://e.com")[#strong[b]]`},
		{"relative link keeps its text", "[next](ch2.md)", "next"},
		{"PDF downloads and citations", `[标签](paper.pdf#page=2) [出处](paper.pdf "mdpress:source")`, "标签 出处"},
		{"local file", "[**Original**](file:///private/report.pdf)", "#strong[Original]"},
		{"local HTML link", `<a href="file:///private/report.pdf">Report</a>`, "Report"},
		{"local server", "[preview](http://LOCALHOST.:4000/view)", "preview"},
		{"loopback", "[preview](http://127.0.2.1:4000/view)", "preview"},
		{"IPv6 loopback", "[preview](http://[::1]/view)", "preview"},
		{"local auto-link keeps visible text", "<http://127.0.0.1/view>", `http:\/\/127.0.0.1\/view`},
		{"anchor without heading keeps its text", "[x](#nowhere)", "x"},
		{"anchor to a labeled heading", "# H {#h}\n\n[x](#h) [y](#H)", "= H <mdpress:0:h>\n\n#link(<mdpress:0:h>)[x] y"},
		{"anchor to a slugged heading", "## Set up Go\n\n[x](#set-up-go)", "== Set up Go <mdpress:0:set-up-go>\n\n#link(<mdpress:0:set-up-go>)[x]"},
		{"percent-encoded anchor", "## 安装\n\n[x](#%E5%AE%89%E8%A3%85)", "== 安装\n#label(\"mdpress:0:安装\")\n\n#link(label(\"mdpress:0:安装\"))[x]"},
		{"link to a file outside the book keeps its text", "[y](ch.md#h)", "y"},
		{"autolink", "<https://e.com/x>", `#link("https://e.com/x")[https:\/\/e.com\/x]`},
		{"email autolink", "<me@e.com>", `#link("mailto:me@e.com")[me\@e.com]`},
		{"bare url", "see https://e.com/a_b.", `see #link("https://e.com/a_b")[https:\/\/e.com\/a\_b];.`},
		{"image", "![a chart](img/c.png)", `#image("img/c.png", alt: "a chart")`},
		{"image without alt", "![](c.png)", `#image("c.png")`},
		{"image title is not part of the path", `![a](c.png "Title")`, `#image("c.png", alt: "a")`},
		{"image angle destination", "![a](<my pic.png>)", `#image("my pic.png", alt: "a")`},
		{"image percent-encoded", "![a](my%20pic.png)", `#image("my pic.png", alt: "a")`},
		{"image backslash path", `![a](img\c.png)`, `#image("img/c.png", alt: "a")`},
		{"image path with quote", `![a](<a"b.png>)`, `#image("a\"b.png", alt: "a")`},
		{"remote image falls back to alt", "![logo](https://e.com/l.png)", "logo"},
		{"data image falls back to alt", "![dot](data:image/png;base64,AAAA)", "dot"},
		{"call followed by paren is terminated", "*a*(b)", "#emph[a];(b)"},
		{"call followed by period is terminated", "x ![a](c.png).", `x #image("c.png", alt: "a");.`},
		{"entities", "&amp; &copy; &#65; \\&amp;", "& © A &amp;"},
		{"inline html dropped", "a <span>b</span> c", "a b c"},
		{"br tag", "a<br>b", "a#linebreak()b"},
		{
			"footnotes",
			"A[^n] and B[^n].\n\n[^n]: The *note*.",
			"A#footnote[The #emph[note];.]<mdpress-fn:0:1> and B#footnote(<mdpress-fn:0:1>);.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := convert(tt.in); got != tt.want {
				t.Errorf("Convert(%q)\n got: %q\nwant: %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestConvertProseIsLiteral is the regression suite for prose that Typst used
// to interpret as syntax. Each input either lost text silently ("//" and "/*"
// open comments, "~" is a non-breaking space, "--" an en dash, "-1" a minus
// sign) or aborted the whole PDF (a lone "]", an unpaired "*").
func TestConvertProseIsLiteral(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"block comment opener", "See src/*.go for the code", `See src\/\*.go for the code`},
		{"line comment", "a // b", `a \/\/ b`},
		{"url-like text", "ftp://host/x", `ftp:\/\/host\/x`},
		{"block comment closer", "x */ y", `x \*\/ y`},
		{"tilde", "Edit ~/.bashrc", `Edit \~\/.bashrc`},
		{"lone closing bracket", "a ] b", `a \] b`},
		{"lone opening bracket", "a [ b", `a \[ b`},
		{"double hyphen", "use --force", `use \-\-\u{2060}force`},
		{"word-initial hyphen", "-v or a-b or x - y", `\-\u{2060}v or a\-b or x \- y`},
		{"soft hyphen shorthand", "a-?b", `a\-?b`},
		{"minus sign", "x -1 degrees", `x \-1 degrees`},
		{"heading marker at line start", "= not a heading", `\= not a heading`},
		{"term marker at line start", "/ not: a term", `\/ not: a term`},
		{"enum marker at line start", "1\\. not a list", `1\. not a list`},
		{"enum marker in a list item", "- 2\\. inner", "#list(tight: true,\n  [2\\. inner],\n)"},
		{"unpaired asterisk", "2 * 3 = 6", `2 \* 3 \= 6`},
		{"unpaired underscores", "x _y_z", `x \_y\_z`},
		{"dollars that are not math, code, reference", "$ x $ and $5 #y @z", `\$ x \$ and \$5 \#y \@z`},
		{"angle brackets", "3 < 4 > 2", `3 \< 4 \> 2`},
		{"backslash escapes", `\$5 \*not\* \# C:\dir`, `\$5 \*not\* \# C:\\dir`},
		{"escaped backtick", "a \\` b", "a \\` b"},
		{"unmatched backticks", "a ```plantuml block", "a \\`\\`\\`plantuml block"},
		{"unicode escape spelled in prose", `\u{41}`, `\\u{41}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := convert(tt.in); got != tt.want {
				t.Errorf("Convert(%q)\n got: %q\nwant: %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestEscapeTypstText checks every Typst markup character is escaped and that
// everything else, including non-ASCII text, passes through.
func TestEscapeTypstText(t *testing.T) {
	for _, c := range `\#$*_` + "`" + `<>@[]~/-=+` {
		if got, want := escapeTypstText(string(c)), `\`+string(c); got != want {
			t.Errorf("escapeTypstText(%q) = %q, want %q", c, got, want)
		}
	}
	for _, s := range []string{"plain", "100% & (x) {y} 'q' \"d\" ...", "中文 русский 👋"} {
		if got := escapeTypstText(s); got != s {
			t.Errorf("escapeTypstText(%q) = %q, want it unchanged", s, got)
		}
	}
	if got := escapeTypstText("a\nb"); got != "a b" {
		t.Errorf("a newline must not start a new markup line, got %q", got)
	}
}

// A sentence wrapped in the source must not grow a space where the lines meet:
// Chinese and Japanese have none between words. See markdown.CJKLineBreaks.
func TestConvertCJKSoftBreak(t *testing.T) {
	full := strings.Repeat("中文", 16)
	tests := []struct{ in, want string }{
		{full + "\n测试", full + "测试"},
		{"**术语**\n释义", "#strong[术语] 释义"},
		{"中文，\n测试", "中文，测试"},
		{full + "日本語\nテキスト", full + "日本語テキスト"},
		{"中文\nabc", "中文 abc"},
		{"abc\ndef", "abc def"},
		{"한국어\n텍스트", "한국어 텍스트"},
		{full + "**中文**\n测试", full + "#strong[中文]测试"},
	}
	for _, tt := range tests {
		if got := convert(tt.in); got != tt.want {
			t.Errorf("Convert(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestConvertCodeBlockFenceLongerThanBody(t *testing.T) {
	tests := []struct {
		name, content, lang, wantFence string
	}{
		{"triple-backtick body promotes to four", "```mermaid\nstateDiagram-v2\n```", "markdown", "````"},
		{"quadruple-backtick body promotes to five", "````text\ninner\n````", "markdown", "`````"},
		{"no backticks keeps three", "plain code", "", "```"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := convertCodeBlock(tt.content, tt.lang)
			if !strings.HasPrefix(got, tt.wantFence+tt.lang+"\n") || !strings.HasSuffix(got, "\n"+tt.wantFence) {
				t.Errorf("convertCodeBlock fence = %q, want %q", got, tt.wantFence)
			}
		})
	}
}

func TestConvertDocumentedFence(t *testing.T) {
	// A ```` fence documenting a ``` fence: the inner fence is body text.
	got := convert("````markdown\n```mermaid\nstateDiagram-v2\n```\n````")
	if want := "````markdown\n```mermaid\nstateDiagram-v2\n```\n````"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestConvertClosesUnterminatedFenceAtEOF(t *testing.T) {
	// CommonMark closes an unterminated fence at the end of the document.
	if got, want := convert("text\n\n```go\nfunc main() {}"), "text\n\n```go\nfunc main() {}\n```"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestConvertEmpty(t *testing.T) {
	for _, in := range []string{"", "\n\n", "   "} {
		if got := convert(in); got != "" {
			t.Errorf("Convert(%q) = %q, want empty", in, got)
		}
	}
}

func TestConvertCRLF(t *testing.T) {
	if got, want := convert("# T\r\n\r\na\r\nb\r\n"), "= T <mdpress:0:t>\n\na b"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestConvertResolveImage(t *testing.T) {
	c := &MarkdownToTypstConverter{ResolveImage: func(dest string) (string, bool) {
		if dest == "missing.png" {
			return "", false
		}
		return "/resolved/" + dest, true
	}}
	got := c.Convert("![a](x.png) ![b](missing.png)")
	if want := `#image("/resolved/x.png", alt: "a") b`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// ---- Compilation tests: run the real Typst compiler on converter output. ----

// tortureMarkdown is prose built from every construct that used to vanish or
// abort compilation. Each marker word must survive into the PDF text.
const tortureMarkdown = `# Heading with C# and $5 and // slashes {#top}

See src/*.go for alpha. Then a // beta, then ~/.bashrc gamma.
Brackets ] delta [ epsilon. Flags --force zeta and -1 eta.
**API**s theta and 2 * 3 iota and x _y_z kappa.
ftp://host/lambda and https://example.com/mu_nu link.

= not a heading omicron

+ plus list pi

/ not a term: rho

1\. not an enum sigma

> quoted tau with a [link [nested]](https://example.com) upsilon

| col phi | col chi |
|---------|---------|
| psi */ | omega ` + "`code`" + ` |

Footnote ref[^n] here.

[^n]: The footnote body.

` + "```c++\nint cplusplus = 1;\n```" + `

Jump [back](#top).
`

// typstMarkers are the phrases of tortureMarkdown whose survival proves that
// no text was swallowed by a comment or reinterpreted as syntax.
var typstMarkers = []string{
	"src/*.go", "alpha", "a // beta", "~/.bashrc gamma", "] delta [ epsilon",
	"--force zeta", "-1 eta", "theta", "2 * 3 iota", "x _y_z kappa",
	"ftp://host/", "lambda", "mu_nu", "= not a heading omicron", "plus list pi",
	"/ not a term: rho", "1. not an enum sigma", "tau", "upsilon", "psi */",
	"omega", "The footnote body", "int cplusplus = 1;", "C# and $5 and // slashes",
}

func requireTypst(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst not installed")
	}
}

func TestTortureDocumentCompilesAndKeepsText(t *testing.T) {
	requireTypst(t)
	out := filepath.Join(t.TempDir(), "out.pdf")
	gen := NewGenerator(WithTitle("Torture"))
	if err := gen.Generate(context.Background(), tortureMarkdown, out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed; compile success verified only")
	}
	raw, err := exec.CommandContext(context.Background(), "pdftotext", out, "-").Output()
	if err != nil {
		t.Fatalf("pdftotext: %v", err)
	}
	// Some PDF readers preserve the word joiner that keeps leading hyphens
	// with their word. Ignore this layout hint when checking visible text.
	visible := strings.ReplaceAll(string(raw), "\u2060", "")
	text := strings.Join(strings.Fields(visible), " ")
	for _, m := range typstMarkers {
		if !strings.Contains(text, m) {
			t.Errorf("PDF text lost %q", m)
		}
	}
	if t.Failed() {
		t.Logf("full text: %s", text)
	}
}

// TestConverterOutputIsValidTypst compiles converter output for individual
// inputs that each used to make Typst reject the whole document.
func TestConverterOutputIsValidTypst(t *testing.T) {
	requireTypst(t)
	for _, md := range []string{
		"a ] b", "x */ y", "2 * 3", "x _y_z", "**API**s", "*a*(b)", "`f`.x",
		"``a`b``", "[l](https://e.com)[z]", "A[^1].\n\n[^1]: n", "- 1\\. x",
		"> - a\n>\n> b", "| a |\n|---|\n| ] |", "a<br>b", "&amp;", "# T {#t}\n\n[x](#t)",
	} {
		dir := t.TempDir()
		typ := filepath.Join(dir, "doc.typ")
		if err := os.WriteFile(typ, []byte(convert(md)), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(context.Background(), "typst", "compile", typ, filepath.Join(dir, "doc.pdf")).CombinedOutput(); err != nil {
			t.Errorf("Convert(%q) = %q does not compile: %v\n%s", md, convert(md), err, out)
		}
	}
}

// A ```math block is display math, as in the HTML output; other fences and
// an empty math block stay code.
func TestConvertMathFence(t *testing.T) {
	got := convert("```math\n\\frac{a}{b}\n```\n\n```text\n\\frac{a}{b}\n```")
	if !strings.HasPrefix(got, "$ ") || !strings.Contains(got, "frac(a, b)") {
		t.Errorf("```math was not converted to display math:\n%s", got)
	}
	if !strings.Contains(got, "```text\n\\frac{a}{b}\n```") {
		t.Errorf("other fences must stay code:\n%s", got)
	}
}

// fakeReferences numbers targets the way crossref.Resolver does.
type fakeReferences map[string]string

func (f fakeReferences) ReferenceText(_, id string) (string, bool) {
	label, ok := f[id]
	return label, ok
}

func (f fakeReferences) CaptionText(id string) (string, bool) {
	label, ok := f[id]
	if !ok || !strings.HasPrefix(id, "fig-") && !strings.HasPrefix(id, "tab-") {
		return "", false
	}
	if id == "fig-a" {
		label += ": Arch"
	}
	return label, true
}

// Figures and tables marked "{#id}" carry the HTML output's numbered caption
// and a label that {{ref:id}} and "#id" links reach.
func TestConvertCrossReferenceTargets(t *testing.T) {
	md := "# Intro\n\n![Arch](a.png){#fig-a}\n\n| A | B |\n|---|---|\n| 1 | 2 |\n{#tab-b}\n\n" +
		"See {{ref:fig-a}}, {{ref:tab-b}}, {{ref:intro}} and [the table](#tab-b); `{{ref:fig-a}}` is code; {{ref:nope}} is unknown.\n"
	c := &MarkdownToTypstConverter{
		References:   fakeReferences{"fig-a": "Figure 1", "tab-b": "Table 1", "intro": "§1"},
		ResolveImage: func(dest string) (string, bool) { return dest, true },
	}
	got := c.ConvertBook([]Chapter{{File: "a.md", Markdown: md}})
	for _, want := range []string{
		`#figure([#image("a.png", alt: "Arch")], caption: [Figure 1: Arch], numbering: none)<mdpress-ref:fig-a>`,
		"#align(center)[Table 1]<mdpress-ref:tab-b>\n#table(",
		"See #link(<mdpress-ref:fig-a>)[Figure 1], #link(<mdpress-ref:tab-b>)[Table 1], #link(<mdpress:0:intro>)[§1] and #link(<mdpress-ref:tab-b>)[the table]",
		"`{{ref:fig-a}}` is code",
		"{{ref:nope}} is unknown",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	if strings.Contains(got, "{#") {
		t.Errorf("an attribute was printed as text:\n%s", got)
	}
}

// GitHub alerts are boxes titled like the HTML output's, not quotes that
// start with "[!NOTE]".
func TestConvertAlerts(t *testing.T) {
	tests := []struct{ in, want string }{
		{"> [!NOTE]\n> Read *this*.", `#block(width: 100%, fill: rgb("#f0f6fd"), stroke: (left: 3pt + rgb("#6ba5e9")), inset: (x: 12pt, y: 8pt), radius: (right: 6pt))[#text(fill: rgb("#085bbd"), weight: "bold")[Note]` + "\n\nRead #emph[this];.]"},
		{"> [!WARNING] Hot\n> stove\n>\n> Second.", `#text(fill: rgb("#825700"), weight: "bold")[Hot]` + "\n\nstove\n\nSecond.]"},
		{"> [!TIP] *My* view\n>\n> Text.", `weight: "bold")[#emph[My] view]` + "\n\nText.]"},
		{"> [!TIP] Only this.", `weight: "bold")[Tip]` + "\n\nOnly this.]"},
		{"> [!TIP]", `#text(fill: rgb("#17702f"), weight: "bold")[Tip]]`},
		{"> [!note]\n> Either case", `weight: "bold")[Note]` + "\n\nEither case]"},
		{"> [!remark]\n> is a quote", `#quote(block: true)[\[!remark\] is a quote]`},
	}
	for _, tt := range tests {
		if got := convert(tt.in); !strings.Contains(got, tt.want) {
			t.Errorf("convert(%q) =\n%s\nwant it to contain\n%s", tt.in, got, tt.want)
		}
	}
}
