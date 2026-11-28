package glossary

import (
	"fmt"
	"strings"
	"testing"
)

// TestAcronymsMatchCaseSensitively pins that a term containing capitals
// beyond its first letter, or written entirely in capitals, is an acronym or a
// proper name and matches only as written: the glossary term "IT" must not
// link every "it" in the book.
func TestAcronymsMatchCaseSensitively(t *testing.T) {
	g := &Glossary{Terms: []Term{
		{Name: "IT", Definition: "Information technology"},
		{Name: "JavaScript", Definition: "A language"},
		{Name: "C", Definition: "A language"},
	}}
	out := g.ProcessHTML("<p>it works. It is IT. javascript or JavaScript. c or C.</p>")
	for _, want := range []string{`>IT</a>`, `>JavaScript</a>`, `>C</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if got := strings.Count(out, `class="glossary-term"`); got != 3 {
		t.Errorf("linked %d occurrences, want 3: %s", got, out)
	}
}

// TestLowercaseTermsMatchSentenceCase pins that a term written in lower case,
// or capitalized only on its first letter, also matches the other of those two
// forms (a word at the start of a sentence), but not arbitrary casing.
func TestLowercaseTermsMatchSentenceCase(t *testing.T) {
	g := &Glossary{Terms: []Term{
		{Name: "Markdown", Definition: "A markup language"},
		{Name: "container", Definition: "A process box"},
	}}
	out := g.ProcessHTML("<p>markdown, Markdown, MARKDOWN; container, Container, CONTAINER.</p>")
	for _, want := range []string{`>markdown</a>`, `>Markdown</a>`, `>container</a>`, `>Container</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if got := strings.Count(out, `class="glossary-term"`); got != 4 {
		t.Errorf("linked %d occurrences, want 4: %s", got, out)
	}
}

// TestTermsWithPunctuationMatch pins Unicode-aware boundaries: \b never
// matched after "C++" or before ".NET", so those terms were never linked.
func TestTermsWithPunctuationMatch(t *testing.T) {
	g := &Glossary{Terms: []Term{
		{Name: "C++", Definition: "A language"},
		{Name: "C#", Definition: "A language"},
		{Name: ".NET", Definition: "A runtime"},
		{Name: "C", Definition: "A language"},
		{Name: "AT&T", Definition: "A company"},
	}}
	out := g.ProcessHTML("<p>Use C++, C# or C on .NET (not ASP.NET) at AT&amp;T.</p>")
	for _, want := range []string{
		`href="#glossary-c-3" class="glossary-term" title="A language">C++</a>`,
		`>C#</a>`, `>C</a> on`, `>.NET</a>`, `>AT&amp;T</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if strings.Contains(out, "ASP<a") || strings.Contains(out, "ASP.<a") {
		t.Errorf(".NET must not match inside ASP.NET: %s", out)
	}
	if got := strings.Count(out, `class="glossary-term"`); got != 5 {
		t.Errorf("linked %d occurrences, want 5: %s", got, out)
	}
}

// TestBoundariesAreUnicodeAware pins that a Latin term does not match inside a
// longer word that continues with a non-ASCII letter, while CJK text, which
// has no spaces, still delimits terms.
func TestBoundariesAreUnicodeAware(t *testing.T) {
	g := &Glossary{Terms: []Term{
		{Name: "API", Definition: "x"},
		{Name: "机器学习", Definition: "y"},
		{Name: "Caf", Definition: "z"},
	}}
	out := g.ProcessHTML("<p>Café; 调用API时; 机器学习系统; APIs; API_KEY; API2.</p>")
	if got := strings.Count(out, `class="glossary-term"`); got != 2 {
		t.Errorf("linked %d occurrences, want 2: %s", got, out)
	}
	if !strings.Contains(out, `>API</a>时`) || !strings.Contains(out, `>机器学习</a>系统`) {
		t.Errorf("CJK-adjacent terms not linked: %s", out)
	}
}

// TestSlugsAreUnique pins that terms whose names slugify alike ("C++" and
// "C") get distinct, deterministic anchors, and that the term links and the
// glossary page agree on them.
func TestSlugsAreUnique(t *testing.T) {
	g := &Glossary{Terms: []Term{
		{Name: "C++", Definition: "plus"},
		{Name: "C", Definition: "plain"},
		{Name: "C#", Definition: "sharp"},
	}}
	page := g.RenderHTML()
	for _, id := range []string{`id="glossary-c"`, `id="glossary-c-2"`, `id="glossary-c-3"`} {
		if strings.Count(page, id) != 1 {
			t.Errorf("want exactly one %s in:\n%s", id, page)
		}
	}
	// Slugs are assigned in name order, independent of file order.
	if !strings.Contains(page, `id="glossary-c"><strong>C</strong>`) {
		t.Errorf("C should own glossary-c:\n%s", page)
	}
	out := g.ProcessHTML("<p>C and C# and C++</p>")
	for _, want := range []string{`href="#glossary-c" class="glossary-term" title="plain">C</a>`,
		`href="#glossary-c-2" class="glossary-term" title="sharp">C#</a>`,
		`href="#glossary-c-3" class="glossary-term" title="plus">C++</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
}

// TestProcessHTMLSkipsMathScriptStyle pins that terms are never linked inside
// a formula, a script or a style sheet.
func TestProcessHTMLSkipsMathScriptStyle(t *testing.T) {
	g := &Glossary{Terms: []Term{{Name: "x", Definition: "a variable"}}}
	cases := []string{
		`<p><span class="math math-inline">$x + 1$</span></p>`,
		`<p><span class="math math-display">$$<span>x</span>$$</span></p>`,
		`<script>var x = 1;</script>`,
		`<style>.x { color: red }</style>`,
		`<!-- x -->`,
	}
	for _, in := range cases {
		if got := g.ProcessHTML(in); got != in {
			t.Errorf("ProcessHTML(%s) = %s; want unchanged", in, got)
		}
	}
	// Text after a skipped region is still processed.
	got := g.ProcessHTML(`<p><span class="math math-inline">$x$</span> where x is</p>`)
	if strings.Count(got, `class="glossary-term"`) != 1 {
		t.Errorf("term after formula not linked: %s", got)
	}
}

// TestProcessHTMLPreservesBytes pins that everything outside the linked terms
// is copied byte for byte, malformed markup included.
func TestProcessHTMLPreservesBytes(t *testing.T) {
	g := &Glossary{Terms: []Term{{Name: "zzz", Definition: "none"}}}
	for _, in := range []string{
		`<p a='1' b="2>3">text &amp; &lt;tag&gt;</p>`,
		`<p>unclosed <b>bold`,
		`a < b and c > d`,
		`<br/><img src=x alt=y>&nbsp;<!--c-->`,
		"<p>\u00e9\u4e2d</p>",
	} {
		if got := g.ProcessHTML(in); got != in {
			t.Errorf("ProcessHTML(%q) = %q", in, got)
		}
	}
}

func benchGlossary(nTerms int) *Glossary {
	g := &Glossary{}
	for i := 0; i < nTerms; i++ {
		g.Terms = append(g.Terms, Term{Name: fmt.Sprintf("Term%03d word", i), Definition: "definition"})
	}
	return g
}

func benchHTML(size int) string {
	var b strings.Builder
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, "<p>Paragraph %d mentions Term%03d word and some <code>code</code> and <em>emphasis</em> plus ordinary prose that goes on.</p>\n", i, i%400)
	}
	return b.String()
}

// BenchmarkProcessHTML links 300 terms across a 270 KB chapter.
func BenchmarkProcessHTML(b *testing.B) {
	g := benchGlossary(300)
	html := benchHTML(270 * 1024)
	g.ProcessHTML("<p>warm up</p>")
	b.SetBytes(int64(len(html)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = g.ProcessHTML(html)
	}
}
