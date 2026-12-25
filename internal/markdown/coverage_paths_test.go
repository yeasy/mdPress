package markdown

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

// These tests cover parser features whose only callers live in other packages
// (the editable preview, Obsidian folders, Typst output, the docs link check),
// so this package's own suite never exercised them.

var readerMarker = regexp.MustCompile(`data-mdpress-inline="([0-9a-f]{64}):(\d+):(\d+)"`)

// readerRanges returns the source text each editable-preview marker points at,
// decoding its UTF-16 offset and length the way the preview's editor does.
func readerRanges(t *testing.T, source, html string) []string {
	t.Helper()
	units := utf16.Encode([]rune(source))
	revision := fmt.Sprintf("%x", sha256.Sum256([]byte(source)))
	var got []string
	for _, m := range readerMarker.FindAllStringSubmatch(html, -1) {
		if m[1] != revision {
			t.Errorf("marker revision %s, want sha256 of the source %s", m[1], revision)
		}
		offset, _ := strconv.Atoi(m[2])
		length, _ := strconv.Atoi(m[3])
		if offset+length > len(units) {
			t.Fatalf("marker %s:%s runs past the source", m[2], m[3])
		}
		got = append(got, string(utf16.Decode(units[offset:offset+length])))
	}
	return got
}

func TestReaderEditRangesMapBlocksToTheirSource(t *testing.T) {
	source := "---\ntitle: x\n---\n# Title 😀\n\nPara $x_1$ text.\n\n- item one\n- item two\n\n" +
		"| a | b |\n| - | - |\n| 1 | 2 |\n\n```go\nfmt.Println()\n```\n\nSetext\n===\n\n> [!NOTE]\n> alert\n>\n> more\n"
	html, _, _, err := NewParser(WithReaderEditRanges()).ParseWithDiagnostics([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"# Title 😀",        // the emoji is two UTF-16 units
		"Para $x_1$ text.", // math placeholders map back to the formula
		"- item one",       // tight list items get a span wrapper
		"- item two",
		"| a | b |\n| - | - |\n| 1 | 2 |",
		"```go\nfmt.Println()\n```", // both fences of a top-level code block
		"Setext\n===",               // the underline belongs to the heading
		"> alert",                   // the text of an alert, without its marker
		"> more",
	}
	got := readerRanges(t, source, html)
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("edit ranges:\n got %q\nwant %q", got, want)
	}
	if !strings.Contains(html, `<div data-mdpress-inline=`) || !strings.Contains(html, `<li><span data-mdpress-inline=`) {
		t.Errorf("code blocks and tight list items should be wrapped:\n%s", html)
	}
	if strings.Count(html, "data-mdpress-inline") != len(want) {
		t.Errorf("only these blocks should be editable:\n%s", html)
	}
}

// The first paragraph of an alert is split into its title and its text; the
// range must be that of the text, on the text.
func TestReaderEditRangesOfAlerts(t *testing.T) {
	for source, want := range map[string][]string{
		"> [!TIP] Mine\n> one\n> two\n":         {"> one\n> two"},
		"> [!tip] **Mine**\\\n> one\n":          {"> one"},
		"> [!TIP] only line\n":                  {"> [!TIP] only line"}, // it has no line of its own
		"> [!TIP]\n>\n> body\n":                 {"> body"},
		"> [!TIP] Mine\n>\n> body\n":            {"> body"}, // the title is not text
		"> [!TIP]\n":                            nil,
		"> [!TIP] **two\n> lines** of title\n":  nil,
		"> [!TIP] <b>two\n> lines</b>\n> one\n": nil,
		"> [!TIP](x.md) a link\n> two\n":        {"> [!TIP](x.md) a link\n> two"},
		"> [!INFO] no alert\n> two\n":           {"> [!INFO] no alert\n> two"},
		"- > [!NOTE]\n  > in a list\n":          {"  > in a list"},
		"> > [!NOTE]\n> > inner\n":              {"> > inner"},
	} {
		html, _, _, err := NewParser(WithReaderEditRanges(), WithLanguage("zh-CN")).ParseWithDiagnostics([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		if got := readerRanges(t, source, html); strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("%q: edit ranges %q, want %q\n%s", source, got, want, html)
		}
		if strings.Contains(html, `class="alert-title" data-mdpress-inline`) || strings.Contains(html, "[!") && strings.Contains(source, "[!NOTE]") {
			t.Errorf("%q: unexpected HTML:\n%s", source, html)
		}
	}
}

func TestReaderEditRangesEdgeCases(t *testing.T) {
	p := NewParser(WithReaderEditRanges())
	// A header-only table still covers its delimiter row.
	source := "| a | b |\n| - | - |\n"
	html, _, _, _ := p.ParseWithDiagnostics([]byte(source))
	if got := readerRanges(t, source, html); len(got) != 1 || got[0] != "| a | b |\n| - | - |" {
		t.Errorf("header-only table range = %q", got)
	}
	// Invalid UTF-8 cannot be addressed in UTF-16; nothing is marked.
	html, _, _, _ = p.ParseWithDiagnostics([]byte("# T\xff\n\ntext\n"))
	if strings.Contains(html, "data-mdpress-inline") {
		t.Errorf("invalid UTF-8 should not get edit ranges:\n%s", html)
	}
	// Without the option nothing is marked.
	html, _, _ = NewParser().Parse([]byte("# T\n\ntext\n"))
	if strings.Contains(html, "data-mdpress-inline") {
		t.Errorf("edit ranges without WithReaderEditRanges:\n%s", html)
	}
}

func TestUTF16Length(t *testing.T) {
	for in, want := range map[string]int{"": 0, "abc": 3, "中文": 2, "😀": 2, "a😀b": 4} {
		if got := utf16Length([]byte(in)); got != want {
			t.Errorf("utf16Length(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestWikiLinksRenderAsResolvableMarkers(t *testing.T) {
	source := "See [[Other Note|the note]] and [[Plain]].\n\n" +
		"![[cat.png|120x80]] ![[doc.pdf]] [x [[in label]]](u) [[not]](a link) [[]]\n\n`[[code]]`\n"
	html, _, diags, err := NewParser(WithWikiLinks()).ParseWithDiagnostics([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<span data-mdpress-wikilink="Other Note">the note</span>`,
		`<span data-mdpress-wikilink="Plain">Plain</span>`,
		`<span data-mdpress-wiki-image="cat.png|120x80"></span>`,
		`![[doc.pdf]]`,               // an unsupported embed stays visible
		`<a href="u">x [[in label]]`, // a wiki link inside a link label is text
		`<code>[[code]]</code>`,
		`[[]]`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("output lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, `data-mdpress-wikilink="not"`) {
		t.Errorf("[[x]](y) is an ordinary link label, not a wiki link:\n%s", html)
	}
	if len(diags) != 2 || diags[0].Rule != "unsupported-wiki-embed" || diags[0].Line != 3 || diags[0].Column != 1 ||
		diags[0].WikiImage != "cat.png|120x80" || diags[1].WikiImage != "" || !strings.Contains(diags[1].Message, "![[doc.pdf]]") {
		t.Errorf("diagnostics = %+v", diags)
	}

	// Without the option, [[x]] is plain text.
	plain, _, _ := NewParser().Parse([]byte("[[Plain]]\n"))
	if strings.Contains(plain, "data-mdpress-wikilink") {
		t.Errorf("wiki links without WithWikiLinks:\n%s", plain)
	}

	resolved := ResolveWikiLinks(html, func(target string) (string, string) {
		if target == "Other Note" {
			return "other.html#a&b", ""
		}
		return "", `no note named "` + target + `"`
	})
	if !strings.Contains(resolved, `<a href="other.html#a&amp;b">the note</a>`) ||
		!strings.Contains(resolved, `<span class="unresolved-wikilink" title="no note named &#34;Plain&#34;">Plain</span>`) {
		t.Errorf("resolved links:\n%s", resolved)
	}

	images, warnings := ResolveWikiImages(html, diags, func(name string) string {
		if name == "cat.png" {
			return "img/cat.png"
		}
		return ""
	})
	if !strings.Contains(images, `<img src="img/cat.png" alt="cat.png" width="120" height="80" style="aspect-ratio:120/80">`) {
		t.Errorf("resolved image:\n%s", images)
	}
	if len(warnings) != 1 || warnings[0].WikiImage != "" {
		t.Errorf("only the unsupported embed should stay a warning: %+v", warnings)
	}
	missing, warnings := ResolveWikiImages(html, diags, func(string) string { return "" })
	if !strings.Contains(missing, "![[cat.png|120x80]]") || len(warnings) != 2 {
		t.Errorf("a missing image stays as text with its warning: %d warnings\n%s", len(warnings), missing)
	}
	if out, w := ResolveWikiImages("<p>none</p>", diags, nil); out != "<p>none</p>" || len(w) != len(diags) {
		t.Error("content without image markers should pass through unchanged")
	}
}

func TestWikiImageAttributes(t *testing.T) {
	for spec, want := range map[string][2]string{
		"a.png":         {"a.png", ""},
		"a.JPG|300":     {"a.JPG", ` width="300"`},
		`a.svg\|20x10`:  {"a.svg", ` width="20" height="10" style="aspect-ratio:20/10"`},
		"a.png|0":       {"", ""},
		"a.png|wide":    {"", ""},
		"a.pdf":         {"", ""},
		"a.png\t":       {"", ""}, // surrounding whitespace
		"a.png#section": {"", ""},
		"c:/a.png":      {"", ""},
	} {
		name, dims := wikiImageAttributes(spec)
		if name != want[0] || dims != want[1] {
			t.Errorf("wikiImageAttributes(%q) = %q, %q; want %q, %q", spec, name, dims, want[0], want[1])
		}
	}
}

func TestRewriteFencedBlocks(t *testing.T) {
	upper := func(code string) (string, bool) { return "IMG(" + strings.TrimSpace(code) + ")", true }
	for _, c := range []struct{ name, in, want string }{
		{"no such language", "text\n", "text\n"},
		{"top level", "a\n\n```mermaid\nA-->B\n```\n\nb\n", "a\n\nIMG(A-->B)\n\nb\n"},
		{"tilde fence with a space before the info", "~~~~ mermaid\nX\n~~~~\n", "IMG(X)\n"},
		{"inside a block quote keeps the prefix", "> ```mermaid\n> Q\n> ```\n", "> IMG(Q)\n"},
		{"example inside another fence", "````markdown\n```mermaid\nno\n```\n````\n", "````markdown\n```mermaid\nno\n```\n````\n"},
		{"other language", "```go\nmermaid := 1\n```\n", "```go\nmermaid := 1\n```\n"},
		{"unclosed fence runs to the end", "```mermaid\nU\n", "IMG(U)"},
		{"CRLF line endings", "```mermaid\r\nC\r\n```\r\nafter\r\n", "IMG(C)\r\nafter\r\n"},
		{"language in another case", "```Mermaid\nM\n```\n", "IMG(M)\n"},
		{"two blocks in order", "```mermaid\n1\n```\n\n```mermaid\n2\n```\n", "IMG(1)\n\nIMG(2)\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RewriteFencedBlocks(c.in, "mermaid", upper); got != c.want {
				t.Errorf("RewriteFencedBlocks(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
	keep := "```mermaid\nA\n```\n"
	if got := RewriteFencedBlocks(keep, "mermaid", func(string) (string, bool) { return "x", false }); got != keep {
		t.Errorf("a block the callback declines must stay: %q", got)
	}
}

func TestProcessOutsideCodeSpans(t *testing.T) {
	up := strings.ToUpper
	for in, want := range map[string]string{
		"plain":                "PLAIN",
		"a `b` c":              "A `b` C",
		"`all code`":           "`all code`",
		"x ``y ` z`` w":        "X ``y ` z`` W",
		"unclosed `tick here":  "UNCLOSED `TICK HERE",
		"`a` and `b`":          "`a` AND `b`",
		"escaped \\`not` code": "ESCAPED \\`NOT` CODE",
	} {
		if got := ProcessOutsideCodeSpans(in, up); got != want {
			t.Errorf("ProcessOutsideCodeSpans(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSourceHeadingsAndReferencesUsePhysicalLines(t *testing.T) {
	source := "---\ntitle: T\n---\n# One\n\n$$\na\\\\\nb\n$$\n\n## Two {#custom}\n\n" +
		"[link](a.md#x) ![img](i.png) `[code](no.md)`\n\n" +
		"<a href=\"b.md\" name=\"n\">b</a> <span id=\"s\"></span> <img src=\"h.png\">\n\n" +
		"```\n[fenced](no.md)\n```\n\n<pre><a href=\"pre.md\">p</a></pre>\n"
	p := NewParser()
	headings := p.SourceHeadings([]byte(source))
	if len(headings) != 2 || headings[0].Line != 4 || headings[0].Level != 1 ||
		headings[1].Line != 11 || headings[1].Level != 2 || headings[1].ID == "" {
		t.Errorf("headings = %+v (lines count the front matter and the multiline formula)", headings)
	}

	links, anchors := p.SourceReferences([]byte(source))
	if got := fmt.Sprint(links); got != "[{a.md#x 13} {b.md 15}]" {
		t.Errorf("SourceReferences links = %s", got)
	}
	if got := fmt.Sprint(anchors); got != "[n s]" {
		t.Errorf("anchors = %s", got)
	}
	if got := fmt.Sprint(p.MoveReferences([]byte(source))); got != "[{a.md#x 13} {i.png 13} {b.md 15} {h.png 15}]" {
		t.Errorf("MoveReferences = %s", got)
	}
	if links, anchors := p.SourceReferences([]byte("no links here\n")); links != nil || anchors != nil {
		t.Error("a source without [ or < has no references")
	}
	// With raw HTML off, HTML is not a reference source.
	links, _ = NewParser(WithAllowHTML(false)).SourceReferences([]byte("<a href=\"x.md\">x</a> [y](y.md)\n"))
	if got := fmt.Sprint(links); got != "[{y.md 1}]" {
		t.Errorf("references with raw HTML off = %s", got)
	}
}

func TestDiagramsAsCodeKeepsMermaidSource(t *testing.T) {
	source := "```mermaid\ngraph TD\nA-->B\n```\n"
	asCode, _, _ := NewParser(WithDiagramsAsCode()).Parse([]byte(source))
	if strings.Contains(asCode, `class="mermaid"`) || !strings.Contains(asCode, "language-mermaid") {
		t.Errorf("WithDiagramsAsCode should keep a code block:\n%s", asCode)
	}
	normal, _, _ := NewParser().Parse([]byte(source))
	if !strings.Contains(normal, `class="mermaid"`) {
		t.Errorf("the default parser should emit a Mermaid block:\n%s", normal)
	}
}
