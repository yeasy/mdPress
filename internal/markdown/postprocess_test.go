package markdown

import (
	htmlpkg "html"
	"regexp"
	"strings"
	"testing"
)

// ===== GFM Alerts =====

func TestProcessAlertNote(t *testing.T) {
	// goldmark renders > [!NOTE]\n> text as:
	input := "<blockquote>\n<p>[!NOTE]\nThis is important.</p>\n</blockquote>"
	result := postProcess(input, "en")

	if strings.Contains(result, "<blockquote>") {
		t.Error("blockquote should be replaced by alert div")
	}
	if !strings.Contains(result, "alert-note") {
		t.Error("should have alert-note class")
	}
	if !strings.Contains(result, "alert-icon") {
		t.Error("NOTE should have info icon")
	}
	if !strings.Contains(result, "Note") {
		t.Error("should have Note label")
	}
	if !strings.Contains(result, "This is important.") {
		t.Error("content should be preserved")
	}
}

func TestProcessAlertTip(t *testing.T) {
	input := "<blockquote>\n<p>[!TIP]\nHelpful advice.</p>\n</blockquote>"
	result := postProcess(input, "en")

	if !strings.Contains(result, "alert-tip") {
		t.Error("should have alert-tip class")
	}
	if !strings.Contains(result, "alert-icon") {
		t.Error("TIP should have lightbulb icon")
	}
}

func TestProcessAlertWarning(t *testing.T) {
	input := "<blockquote>\n<p>[!WARNING]\nBe careful.</p>\n</blockquote>"
	result := postProcess(input, "en")

	if !strings.Contains(result, "alert-warning") {
		t.Error("should have alert-warning class")
	}
	if !strings.Contains(result, "alert-icon") {
		t.Error("WARNING should have warning icon")
	}
}

func TestProcessAlertCaution(t *testing.T) {
	input := "<blockquote>\n<p>[!CAUTION]\nDangerous.</p>\n</blockquote>"
	result := postProcess(input, "en")

	if !strings.Contains(result, "alert-caution") {
		t.Error("should have alert-caution class")
	}
}

func TestProcessAlertImportant(t *testing.T) {
	input := "<blockquote>\n<p>[!IMPORTANT]\nKey info.</p>\n</blockquote>"
	result := postProcess(input, "en")

	if !strings.Contains(result, "alert-important") {
		t.Error("should have alert-important class")
	}
}

func TestProcessAlertNormalBlockquote(t *testing.T) {
	// Normal blockquotes without [!TYPE] should not be affected
	input := "<blockquote>\n<p>Just a regular quote.</p>\n</blockquote>"
	result := postProcess(input, "en")

	if !strings.Contains(result, "<blockquote>") {
		t.Error("normal blockquote should not be converted")
	}
}

func TestProcessAlertMultiple(t *testing.T) {
	input := "<blockquote>\n<p>[!NOTE]\nFirst.</p>\n</blockquote>\n" +
		"<p>Middle text.</p>\n" +
		"<blockquote>\n<p>[!WARNING]\nSecond.</p>\n</blockquote>"
	result := postProcess(input, "en")

	if strings.Count(result, "alert-note") != 1 {
		t.Error("should have exactly one alert-note")
	}
	if strings.Count(result, "alert-warning") != 1 {
		t.Error("should have exactly one alert-warning")
	}
	if !strings.Contains(result, "Middle text.") {
		t.Error("text between alerts should be preserved")
	}
}

// ===== Mermaid =====

func TestProcessMermaidBasic(t *testing.T) {
	input := `<pre><code class="language-mermaid">graph TD
    A--&gt;B
    B--&gt;C</code></pre>`
	result := postProcess(input, "en")

	if strings.Contains(result, "<pre>") {
		t.Error("pre block should be replaced")
	}
	if !strings.Contains(result, `class="mermaid"`) {
		t.Error("should have mermaid class div")
	}
	// The diagram stays HTML-escaped in the markup. Mermaid reads textContent,
	// which the browser decodes back to "A-->B"; emitting the raw text instead
	// corrupts the DOM for any diagram containing "<".
	if !strings.Contains(result, "A--&gt;B") {
		t.Error("mermaid source should stay HTML-escaped in the markup")
	}
	if strings.Contains(result, "A-->B") {
		t.Error("raw mermaid arrows leaked into the markup")
	}
}

func TestProcessMermaidSequenceDiagram(t *testing.T) {
	input := `<pre><code class="language-mermaid">sequenceDiagram
    Alice-&gt;&gt;Bob: Hello
    Bob-&gt;&gt;Alice: Hi</code></pre>`
	result := postProcess(input, "en")

	if !strings.Contains(result, "Alice-&gt;&gt;Bob") {
		t.Error("mermaid source should stay HTML-escaped in the markup")
	}
}

// TestProcessMermaidClassDiagramAnnotation guards the case that made this
// escaping matter: `<<interface>>` emitted raw is parsed as an HTML tag, so
// the annotation vanishes from the page and the diagram fails to render.
func TestProcessMermaidClassDiagramAnnotation(t *testing.T) {
	input := `<pre><code class="language-mermaid">classDiagram
    class Source {
        &lt;&lt;interface&gt;&gt;
    }
    Source &lt;|.. LocalSource</code></pre>`
	result := postProcess(input, "en")

	if !strings.Contains(result, "&lt;&lt;interface&gt;&gt;") {
		t.Errorf("interface annotation did not survive escaping: %s", result)
	}
	if strings.Contains(result, "<<interface>>") {
		t.Error("raw <<interface>> leaked into the markup; the browser will swallow it as a tag")
	}
	if !strings.Contains(result, "Source &lt;|.. LocalSource") {
		t.Error("class relation should stay escaped")
	}
}

func TestProcessMermaidPreservesOtherCode(t *testing.T) {
	input := `<pre><code class="language-go">func main() {}</code></pre>`
	result := postProcess(input, "en")

	if !strings.Contains(result, "<pre>") {
		t.Error("non-mermaid code blocks should be preserved")
	}
	if strings.Contains(result, "mermaid") {
		t.Error("go code should not be treated as mermaid")
	}
}

func TestNeedsMermaid(t *testing.T) {
	if NeedsMermaid("<p>no diagrams</p>") {
		t.Error("should return false without mermaid")
	}
	if !NeedsMermaid(`<div class="mermaid">graph TD</div>`) {
		t.Error("should return true with mermaid")
	}
}

// TestProcessMermaidKeepsDiagramText pins that diagram text survives
// verbatim. A regex sanitizer used to run here, and its event-handler pattern
// read "set online = true" as an onfoo= attribute, cutting the note to "set".
func TestProcessMermaidKeepsDiagramText(t *testing.T) {
	diagrams := []string{
		"sequenceDiagram\n    Note over A: set online = true",
		"graph LR\n    A -->|onload = start| B\n    B -->|data: x| C",
		"graph TD\n    A[\"href = javascript: docs\"] --> B",
		"graph TD\n    A[style sheet] --> B[form fields]",
	}
	for _, d := range diagrams {
		in := `<pre><code class="language-mermaid">` + htmlpkg.EscapeString(d) + "\n</code></pre>"
		got := processMermaid(in)
		want := "<div class=\"mermaid\">\n" + htmlpkg.EscapeString(d) + "\n</div>"
		if got != want {
			t.Errorf("processMermaid changed the diagram:\n got %s\nwant %s", got, want)
		}
	}
}

// TestProcessMermaidOutputIsInert pins the real safety property: whatever the
// diagram source holds, the output carries it only as escaped text, so no
// markup reaches the DOM even when Mermaid fails to load.
func TestProcessMermaidOutputIsInert(t *testing.T) {
	payloads := []string{
		`<script>alert(1)</script>`,
		`<iframe src="javascript:alert(1)">`,
		`<img onload="alert(1)" src=x>`,
		`<a href="javascript:alert(1)">click</a>`,
		`</div><script>alert(1)</script>`,
		`<style>body{background:url(//evil.example/x)}</style>`,
	}
	for _, p := range payloads {
		in := "<pre><code class=\"language-mermaid\">graph TD\nA[" + htmlpkg.EscapeString(p) + "]</code></pre>"
		got := processMermaid(in)
		body := strings.TrimSuffix(strings.TrimPrefix(got, "<div class=\"mermaid\">"), "</div>")
		if strings.ContainsAny(body, "<>") {
			t.Errorf("markup leaked from %q: %s", p, got)
		}
		if htmlpkg.UnescapeString(body) != "\ngraph TD\nA["+p+"]\n" {
			t.Errorf("payload text not preserved for %q: %s", p, got)
		}
	}
}

// TestProcessMermaidHighlightedVariant pins that highlighting markup inside a
// mermaid block is removed rather than escaped into visible tags.
func TestProcessMermaidHighlightedVariant(t *testing.T) {
	in := `<pre class="chroma"><code class="language-mermaid"><span class="line"><span class="cl">graph TD
</span></span><span class="line"><span class="cl">A --&gt; B
</span></span></code></pre>`
	want := "<div class=\"mermaid\">\ngraph TD\nA --&gt; B\n</div>"
	if got := processMermaid(in); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestMermaidScript(t *testing.T) {
	s := mermaidScript()
	if !strings.Contains(s, "mermaid") {
		t.Error("should contain mermaid script")
	}
}

// ===== Captions =====

func TestProcessCaptions(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "Chinese figure caption",
			input: `<p>图 1 架构概览</p>`,
			want:  `<p class="caption">图 1 架构概览</p>`,
		},
		{
			name:  "italic caption under a diagram",
			input: `<p><em>图1-2 两张交易表，同一个账户</em></p>`,
			want:  `<p class="caption"><em>图1-2 两张交易表，同一个账户</em></p>`,
		},
		{
			name:  "bold caption with an edit range",
			input: `<p data-mdpress-inline="ab:1:2"><strong>Table 2</strong> Results</p>`,
			want:  `<p class="caption" data-mdpress-inline="ab:1:2"><strong>Table 2</strong> Results</p>`,
		},
		{
			name:  "Chinese table caption",
			input: `<p>表 3 性能对比</p>`,
			want:  `<p class="caption">表 3 性能对比</p>`,
		},
		{
			name:  "English Figure caption",
			input: `<p>Figure 10 Overview</p>`,
			want:  `<p class="caption">Figure 10 Overview</p>`,
		},
		{
			name:  "English Table caption",
			input: `<p>Table 2 Results</p>`,
			want:  `<p class="caption">Table 2 Results</p>`,
		},
		{
			name:  "no match - plain paragraph",
			input: `<p>This is a normal paragraph.</p>`,
			want:  `<p>This is a normal paragraph.</p>`,
		},
		{
			name:  "no match - Figured out",
			input: `<p>Figured out the solution</p>`,
			want:  `<p>Figured out the solution</p>`,
		},
		{
			name:  "no match - existing class",
			input: `<p class="note">Figure 1 test</p>`,
			want:  `<p class="note">Figure 1 test</p>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := processCaptions(tt.input)
			if got != tt.want {
				t.Errorf("processCaptions(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// ===== Integration: Parse + postProcess =====

func TestParseGFMAlert(t *testing.T) {
	parser := NewParser()
	md := "> [!NOTE]\n> This is a note about something important."
	html, _, err := parser.Parse([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if !strings.Contains(html, "alert-note") {
		t.Error("parsed alert should be converted")
	}
	if !strings.Contains(html, "Note") {
		t.Error("should have Note label")
	}
}

func TestParseMermaid(t *testing.T) {
	parser := NewParser()
	md := "```mermaid\ngraph LR\n    A-->B\n```"
	html, _, err := parser.Parse([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if !strings.Contains(html, `class="mermaid"`) {
		t.Errorf("mermaid block should be converted, got: %s", html[:min(200, len(html))])
	}
	// Mermaid fences must never be syntax-highlighted: the conversion regex
	// unescapes the raw diagram source, so chroma token spans would corrupt it.
	if strings.Contains(html, "chroma") || strings.Contains(html, "<span") {
		t.Errorf("mermaid content must not be tokenized, got: %s", html)
	}
}

// TestParsePlantUMLFenceShape verifies that plantuml fences keep the plain
// <pre><code class="language-plantuml"> shape (never syntax-highlighted),
// because internal/plantuml's post-parse regex matches exactly that shape to
// convert the fence into a rendered diagram.
func TestParsePlantUMLFenceShape(t *testing.T) {
	parser := NewParser()
	md := "```plantuml\n@startuml\nA -> B\n@enduml\n```"
	html, _, err := parser.Parse([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if !strings.Contains(html, `<pre><code class="language-plantuml">`) {
		t.Errorf("plantuml fence should keep the default code block shape, got: %s", html)
	}
	if strings.Contains(html, "chroma") || strings.Contains(html, "<span") {
		t.Errorf("plantuml content must not be tokenized, got: %s", html)
	}
	// Same pattern as plantumlPattern in internal/plantuml/plantuml.go.
	plantumlShape := regexp.MustCompile(
		`<pre[^>]*><code[^>]*class="[^"]*language-plantuml[^"]*"[^>]*>([\s\S]*?)</code></pre>`)
	if !plantumlShape.MatchString(html) {
		t.Errorf("plantuml fence no longer matches the internal/plantuml conversion regex, got: %s", html)
	}
}

func TestParseTableRendering(t *testing.T) {
	parser := NewParser()
	md := "| Name | Age |\n|------|-----|\n| Alice | 30 |\n| Bob | 25 |"
	html, _, err := parser.Parse([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if !strings.Contains(html, "<table>") {
		t.Error("table should be rendered")
	}
	if !strings.Contains(html, "<th>Name</th>") {
		t.Error("table header should be rendered")
	}
	if !strings.Contains(html, "<td>Alice</td>") {
		t.Error("table data should be rendered")
	}
}

func TestParseComplexTable(t *testing.T) {
	parser := NewParser()
	md := `| 左对齐 | 居中 | 右对齐 |
|:-------|:----:|-------:|
| 内容1  | 内容2 | 内容3  |
| **加粗** | *斜体* | ` + "`code`" + ` |`

	html, _, err := parser.Parse([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if !strings.Contains(html, "<table>") {
		t.Error("complex table should be rendered")
	}
	if !strings.Contains(html, "<strong>") {
		t.Error("inline formatting in table should work")
	}
}

// ===== Add Lazy Loading =====

func TestAddLazyLoading(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "single img tag without loading attribute",
			input: `<img src="image.jpg" alt="test">`,
			want:  `<img loading="lazy" src="image.jpg" alt="test">`,
		},
		{
			name:  "single img tag with existing loading=lazy",
			input: `<img src="image.jpg" alt="test" loading="lazy">`,
			want:  `<img src="image.jpg" alt="test" loading="lazy">`,
		},
		{
			name:  "single img tag with loading=eager",
			input: `<img src="image.jpg" alt="test" loading="eager">`,
			want:  `<img src="image.jpg" alt="test" loading="eager">`,
		},
		{
			name:  "multiple img tags mixed",
			input: `<img src="image1.jpg" alt="first"><img src="image2.jpg" loading="lazy"><img src="image3.jpg" alt="third">`,
			want:  `<img loading="lazy" src="image1.jpg" alt="first"><img src="image2.jpg" loading="lazy"><img loading="lazy" src="image3.jpg" alt="third">`,
		},
		{
			name:  "no img tags",
			input: `<p>This is plain HTML with no images</p>`,
			want:  `<p>This is plain HTML with no images</p>`,
		},
		{
			name:  "self-closing img tag",
			input: `<img src="image.jpg"/>`,
			want:  `<img loading="lazy" src="image.jpg"/>`,
		},
		{
			name:  "img tag with many attributes",
			input: `<img src="image.jpg" alt="description" class="responsive-img" id="main-image" width="800" height="600" data-custom="value">`,
			want:  `<img loading="lazy" src="image.jpg" alt="description" class="responsive-img" id="main-image" width="800" height="600" data-custom="value">`,
		},
		{
			name:  "img inside paragraph",
			input: `<p>Check this image: <img src="photo.jpg"></p>`,
			want:  `<p>Check this image: <img loading="lazy" src="photo.jpg"></p>`,
		},
		{
			name:  "img with loading=lazy in the middle",
			input: `<img src="image.jpg" loading="lazy" alt="test">`,
			want:  `<img src="image.jpg" loading="lazy" alt="test">`,
		},
		{
			name:  "img tag at start of HTML",
			input: `<img src="first.jpg"><div>Content</div>`,
			want:  `<img loading="lazy" src="first.jpg"><div>Content</div>`,
		},
		{
			name:  "multiple img tags in sequence",
			input: `<img src="a.jpg"><img src="b.jpg"><img src="c.jpg">`,
			want:  `<img loading="lazy" src="a.jpg"><img loading="lazy" src="b.jpg"><img loading="lazy" src="c.jpg">`,
		},
		{
			name:  "img with only src attribute",
			input: `<img src="minimal.jpg">`,
			want:  `<img loading="lazy" src="minimal.jpg">`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := addLazyLoading(tt.input)
			if got != tt.want {
				t.Errorf("addLazyLoading()\ngot:  %s\nwant: %s", got, tt.want)
			}
		})
	}
}

// ===== Strip Chroma Pre Style =====

func TestStripChromaPreStyle(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "removes background-color from pre",
			input: `<pre style="background-color:#fff;"><code>hello</code></pre>`,
			want:  `<pre><code>hello</code></pre>`,
		},
		{
			name:  "removes multi-property style from pre",
			input: `<pre style="color:#24292e;background-color:#fff;"><code>x</code></pre>`,
			want:  `<pre><code>x</code></pre>`,
		},
		{
			name:  "preserves span inline styles",
			input: `<pre style="background-color:#fff;"><code><span style="color:#d73a49">func</span></code></pre>`,
			want:  `<pre><code><span style="color:#d73a49">func</span></code></pre>`,
		},
		{
			name:  "no style attribute unchanged",
			input: `<pre><code>plain</code></pre>`,
			want:  `<pre><code>plain</code></pre>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripChromaPreStyle(tt.input)
			if got != tt.want {
				t.Errorf("stripChromaPreStyle()\ngot:  %s\nwant: %s", got, tt.want)
			}
		})
	}
}

// TestProcessAlertsEmitValidParagraphTags pins the paragraph structure of the
// converted alert. The [!TYPE] pattern consumes the first paragraph's opening
// <p> along with the marker, and for years the body's first paragraph shipped
// as bare text with an orphaned </p> — invalid HTML on every alert, and an
// empty <p></p> in the ePub after its sanitizer "repaired" it. Every shape a
// blockquote alert can take must come out balanced.
func TestProcessAlertsEmitValidParagraphTags(t *testing.T) {
	cases := map[string]struct {
		src  string
		want []string
	}{
		"first paragraph inline with marker": {
			src:  "> [!NOTE]\n> First para.\n>\n> Second para with **bold**.\n",
			want: []string{"<p>First para.</p>", "<p>Second para with <strong>bold</strong>.</p>"},
		},
		"single paragraph": {
			src:  "> [!NOTE]\n> Only para.\n",
			want: []string{"<p>Only para.</p>"},
		},
		"marker on its own paragraph": {
			src:  "> [!TIP]\n>\n> Body para.\n",
			want: []string{"<p>Body para.</p>"},
		},
		"marker only": {
			src:  "> [!WARNING]\n",
			want: nil,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			html, _, err := NewParser().Parse([]byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				if !strings.Contains(html, w) {
					t.Errorf("missing %q in:\n%s", w, html)
				}
			}
			// Balanced paragraphs: equal counts of <p and </p>, and no stray
			// closing tag on a line of bare text.
			opens := strings.Count(html, "<p>") + strings.Count(html, "<p ")
			closes := strings.Count(html, "</p>")
			if opens != closes {
				t.Errorf("unbalanced paragraph tags (%d open, %d close) in:\n%s", opens, closes, html)
			}
			if regexp.MustCompile(`(?m)^[^<\s][^<]*</p>`).MatchString(html) {
				t.Errorf("bare text closed by an orphaned </p> in:\n%s", html)
			}
		})
	}
}

func TestMathFenceRendersAsDisplayMath(t *testing.T) {
	p := NewParser()
	got, _, err := p.Parse([]byte("```math\n\\frac{a}{b} < c\n```\n\n$$\n\\frac{a}{b} < c\n$$\n\n````markdown\n```math\nx\n```\n````\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := "<span class=\"math math-display\">$$\n\\frac{a}{b} &lt; c\n$$</span>"
	if strings.Count(got, want) != 2 {
		t.Errorf("a ```math block should render like a $$ block:\n%s", got)
	}
	if !strings.Contains(got, "```math") {
		t.Errorf("a ```math fence inside a code sample must stay code:\n%s", got)
	}
}
