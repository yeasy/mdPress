package htmlmd

import (
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/yeasy/mdpress/internal/markdown"
)

func convertString(t *testing.T, source string, options Options) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	var body *html.Node
	walk(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "body" {
			body = n
		}
		return body == nil
	})
	return Convert(body, options)
}

func TestConvertBlocks(t *testing.T) {
	cases := []struct {
		name, html, want string
	}{
		{"heading and paragraph", `<h2 id="x">Hello <em>world</em></h2><p>One   two
three.</p>`, "## Hello *world*\n\nOne two three."},
		{"emphasis keeps outer spaces", `<p>a<strong> bold </strong>b</p>`, "a **bold** b"},
		{"nested list", `<ul><li>one<ul><li>inner</li></ul></li><li>two</li></ul>`, "- one\n  - inner\n- two"},
		{"stray block before items", `<ul><p>x</p><li>a</li><li>b</li></ul>`, "- x\n- a\n- b"},
		{"stray block between items", `<ul><li>a</li><div>x</div><li>b</li><li>c</li></ul>`, "- a\n- x\n- b\n- c"},
		{"ordered start", `<ol start="3"><li>c</li><li>d</li></ol>`, "3. c\n4. d"},
		{"reversed", `<ol reversed><li>b</li><li>a</li></ol>`, "- 2\\. b\n- 1\\. a"},
		{"reversed reset", `<ol reversed start="7"><li>g</li><li value="2">b</li><li>a</li></ol>`, "- 7\\. g\n- 2\\. b\n- 1\\. a"},
		{"ordered reset", `<ol><li>a</li><li value="3">c</li><li>d</li></ol>`, "- 1\\. a\n- 3\\. c\n- 4\\. d"},
		{"negative start", `<ol start="-1"><li>before</li><li>now</li></ol>`, "- -1\\. before\n- 0\\. now"},
		{"loose list", `<ul><li><p>a</p><p>b</p></li><li><p>c</p></li></ul>`, "- a\n\n  b\n\n- c"},
		{"task list", `<ul><li><input type="checkbox" checked> done</li><li><input type="checkbox"> todo</li></ul>`, "- [x] done\n- [ ] todo"},
		{"blockquote", `<blockquote><p>a</p><p>b</p></blockquote>`, "> a\n>\n> b"},
		{"code block", `<pre><code class="language-go">fmt.Println("&lt;")
</code></pre>`, "```go\nfmt.Println(\"<\")\n```"},
		{"code block with fences", "<pre>```\nx\n```</pre>", "````\n```\nx\n```\n````"},
		{"inline code", "<p>use <code>a`b</code> now</p>", "use ``a`b`` now"},
		{"link and image", `<p><a href="/a b" title="T">go</a> <img src="i.png" alt="pic"></p>`,
			"[go](https://example.com/a%20b \"T\") ![pic](https://example.com/i.png)"},
		{"script link dropped", `<p><a href="javascript:alert(1)">x</a></p>`, "x"},
		{"table", `<table><tr><th>A</th><th align="right">B</th></tr><tr><td>1|2</td><td>3</td></tr></table>`,
			"| A | B |\n| --- | ---: |\n| 1\\|2 | 3 |"},
		{"colspan", `<table><tr><th colspan="2">A</th></tr><tr><td>1</td><td>2</td></tr></table>`,
			"| A |  |\n| --- | --- |\n| 1 | 2 |"},
		{"rowspan", `<table><tr><th>Region</th><th>Quarter</th><th>Sales</th></tr>
<tr><td rowspan="2">South</td><td>Q1</td><td>120</td></tr><tr><td>Q2</td><td>180</td></tr>
<tr><td>North</td><td>Q3</td><td>210</td></tr></table>`,
			"| Region | Quarter | Sales |\n| --- | --- | --- |\n| South | Q1 | 120 |\n|  | Q2 | 180 |\n| North | Q3 | 210 |"},
		{"row and column spans", `<table><tr><th colspan="2" rowspan="2">Group</th><th align="right">Cost</th></tr>
<tr><td>12</td></tr></table>`, "| Group |  | Cost |\n| --- | --- | ---: |\n|  |  | 12 |"},
		{"span inside row group", `<table><tbody><tr><td>A</td><td rowspan="0">B</td></tr><tr><td>C</td><td>D</td></tr></tbody>
<tbody><tr><td>E</td><td>F</td><td>G</td></tr></tbody></table>`,
			"| A | B |  |\n| --- | --- | --- |\n| C |  | D |\n| E | F | G |"},
		{"layout table", `<table><tr><td><p>a</p><p>b</p><p>c</p><p>d</p></td></tr></table>`, "a\n\nb\n\nc\n\nd"},
		{"line start escapes", `<p>1. not a list</p><p># not heading</p><p>- not item</p>`,
			"1\\. not a list\n\n\\# not heading\n\n\\- not item"},
		{"hard break", `<p>a<br>b</p>`, "a\\\nb"},
		{"figure", `<figure><img src="a.png" alt="A"><figcaption>Caption</figcaption></figure>`,
			"![A](https://example.com/a.png)\n\n*Caption*"},
		{"katex", `<p>Area <span class="katex"><math><semantics><annotation encoding="application/x-tex">\pi r^2</annotation></semantics></math><span class="katex-html">πr2</span></span>.</p>`,
			"Area $\\pi r^2$."},
		{"lazy image", `<p><img src="data:image/gif;base64,R0" data-src="real.jpg"></p>`, "![](https://example.com/real.jpg)"},
		{"scripts dropped", `<p>a<script>alert(1)</script></p><style>p{}</style>`, "a"},
	}
	base, _ := url.Parse("https://example.com/post/")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := convertString(t, tc.html, Options{Base: base})
			if tc.name == "link and image" {
				got = strings.Replace(got, "https://example.com/post/i.png", "https://example.com/i.png", 1)
			}
			if tc.name == "figure" || tc.name == "lazy image" {
				got = strings.ReplaceAll(got, "/post/", "/")
			}
			if got != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestReverseRankingRoundTrip(t *testing.T) {
	// A Markdown ordered list counts upwards even if its source says 3, 2, 1.
	md := convertString(t, `<ol reversed start="3"><li>铜牌</li><li>银牌</li><li>金牌</li></ol>`, Options{})
	parser := markdown.NewParser(markdown.WithAllowHTML(false))
	rendered, _, err := parser.Parse([]byte(md))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []string{"3. 铜牌", "2. 银牌", "1. 金牌"} {
		if !strings.Contains(rendered, "<li>"+item+"</li>") {
			t.Errorf("missing rank %q after rendering %q as %q", item, md, rendered)
		}
	}
}

func TestConvertHeadingOptions(t *testing.T) {
	got := convertString(t, `<h1 id="intro">Intro</h1><h2 id="skip">Next</h2>`,
		Options{HeadingIDs: map[string]bool{"intro": true}, HeadingShift: 1})
	if want := "## Intro {#intro}\n\n### Next"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Text with Markdown, math and template syntax must come back unchanged
// after mdPress renders the converted Markdown.
func TestConvertEscapesRoundTrip(t *testing.T) {
	texts := []string{
		`Price is $5 and $6 today`,
		`a *star* and _under_ and snake_case_name`,
		"back`tick and \\ backslash",
		`[not a link](x) and <b>not html</b> &amp; &copy;`,
		`{{ book.title }} stays literal`,
		`~~not struck~~ | pipe`,
		`![not image](y)`,
	}
	parser := markdown.NewParser(markdown.WithAllowHTML(false))
	for _, text := range texts {
		source := "<p>" + html.EscapeString(text) + "</p>"
		md := convertString(t, source, Options{})
		rendered, _, err := parser.Parse([]byte(md))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := html.Parse(strings.NewReader(rendered))
		if err != nil {
			t.Fatal(err)
		}
		if got := clean(textContent(doc)); got != clean(text) {
			t.Errorf("text %q became markdown %q and rendered as %q", text, md, got)
		}
		if strings.Contains(rendered, "<b>") || strings.Contains(rendered, "<a ") || strings.Contains(rendered, "<em>") ||
			strings.Contains(rendered, "<del>") || strings.Contains(rendered, "<img") || strings.Contains(rendered, "katex") {
			t.Errorf("text %q rendered markup: %s", text, rendered)
		}
	}
}

func TestArticleFindsContent(t *testing.T) {
	page := `<html lang="en"><head><title>Post | Site</title><meta property="og:site_name" content="Site">
<meta name="author" content="Ada"></head><body>
<nav><a href="/">Home</a><a href="/about">About</a></nav>
<div class="sidebar"><p>Sidebar text that is long enough to count as a paragraph, really.</p></div>
<div class="content"><h1>Post</h1>
<p>First paragraph of the story, with commas, and enough words to be scored as content.</p>
<p>Second paragraph of the story, also long enough, with more commas, to win the score.</p>
<div class="share-buttons"><a href="#">Share</a></div>
</div><footer>Copyright</footer></body></html>`
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	meta := ReadMetadata(doc)
	if meta.Title != "Post" || meta.Author != "Ada" || meta.Language != "en" {
		t.Fatalf("metadata = %+v", meta)
	}
	content := Article(doc)
	RemoveTitleHeading(content, meta.Title)
	got := Convert(content, Options{})
	if strings.Contains(got, "Sidebar") || strings.Contains(got, "Share") || strings.Contains(got, "Home") ||
		strings.Contains(got, "# Post") || !strings.Contains(got, "First paragraph") || !strings.Contains(got, "Second paragraph") {
		t.Fatalf("article = %q", got)
	}
}

func TestArticlePrefersSemanticElement(t *testing.T) {
	page := `<body><div><p>Menu text that goes on for a while, with commas, to tempt the scorer.</p></div>
<article><h2>Title</h2><p>The real article body is here, and it is long enough to be chosen as the main content of this page.</p>
<aside>Related posts</aside></article></body>`
	doc, _ := html.Parse(strings.NewReader(page))
	got := Convert(Article(doc), Options{})
	if strings.Contains(got, "Menu") || strings.Contains(got, "Related") || !strings.Contains(got, "real article") {
		t.Fatalf("article = %q", got)
	}
}

func TestArticleKeepsCompleteSectionsAndTables(t *testing.T) {
	const main = `<h2>Receiving</h2><p>Check the quantity and the package when goods arrive. Record every delivery on the same day.</p>`
	const exception = `<h2>Exception</h2><p>Keep refrigerated.</p>`
	const table = `<table><tr><th>ID</th><th>Decision</th></tr><tr><td>0001</td><td><p>Check the shipment and the invoice before accepting the delivery. This package must be returned to the supplier.</p></td></tr><tr><td>0002</td><td>Accept</td></tr></table>`
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"siblings", `<section>` + main + `</section><section>` + exception + `</section>`, []string{"Receiving", "Keep refrigerated."}},
		{"article", `<article><section>` + main + `</section><section>` + exception + `</section></article>`, []string{"Receiving", "Keep refrigerated."}},
		{"main", `<main><article>` + main + `</article><section>` + exception + `</section></main>`, []string{"Receiving", "Keep refrigerated."}},
		{"marked table", `<article>` + table + `</article>`, []string{"| ID | Decision |", "| 0001 |", "| 0002 | Accept |"}},
		{"unmarked table", table, []string{"| ID | Decision |", "| 0001 |", "| 0002 | Accept |"}},
		{"list", `<ol><li><p>Check each mark on the invoice carefully before receiving the shipment.</p></li><li>Sign it.</li></ol>`, []string{"1. Check", "2. Sign it."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(`<nav>Browse</nav>` + tc.body + `<aside>Related</aside><footer>Copyright</footer>`))
			if err != nil {
				t.Fatal(err)
			}
			got := Convert(Article(doc), Options{})
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in %q", want, got)
				}
			}
			for _, extra := range []string{"Browse", "Related", "Copyright"} {
				if strings.Contains(got, extra) {
					t.Errorf("kept %q in %q", extra, got)
				}
			}
		})
	}
}

func TestConvertLeavesNoTemplateVariable(t *testing.T) {
	got := convertString(t, `<p>Write {{ book.title }} or {{{x}}} to insert it.</p>`, Options{})
	if strings.Contains(got, "{{") {
		t.Fatalf("a template variable survived: %q", got)
	}
	if !strings.Contains(got, `\{\{ book.title }}`) {
		t.Fatalf("the braces were not kept as text: %q", got)
	}
}

func TestConvertKeepsDisplayMathInParagraph(t *testing.T) {
	source := `<p>Before <span class="katex-display"><annotation encoding="application/x-tex">a
- c

+ d</annotation></span> after.</p>`
	got := convertString(t, source, Options{})
	if !strings.Contains(got, "$$\na\n- c\n+ d\n$$") {
		t.Fatalf("the formula changed:\n%s", got)
	}
}

func TestHeadingIDsListOnlyWritableIDs(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<h2 id="Early_life_(1879)">A</h2><h2 id="career">B</h2>`))
	if err != nil {
		t.Fatal(err)
	}
	ids := HeadingIDs(doc)
	if ids["Early_life_(1879)"] || !ids["career"] {
		t.Fatalf("HeadingIDs = %v", ids)
	}
}
