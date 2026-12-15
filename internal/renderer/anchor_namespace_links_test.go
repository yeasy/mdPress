package renderer

import (
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/linkrewrite"
)

// singlePageChapters runs the chapters through linkrewrite exactly as the
// build does for the PDF and single-file HTML.
func singlePageChapters(t *testing.T, files []string, chapters []ChapterHTML) []ChapterHTML {
	t.Helper()
	targets := map[string]linkrewrite.Target{}
	for i, ch := range chapters {
		targets[linkrewrite.NormalizePath(files[i])] = linkrewrite.Target{ChapterID: ch.ID}
	}
	out := make([]ChapterHTML, len(chapters))
	for i, ch := range chapters {
		out[i] = ch
		out[i].Content = linkrewrite.RewriteLinks(ch.Content, files[i], targets, linkrewrite.ModeSingle)
	}
	return out
}

// crossChapterBook has two chapters with an "Overview" heading and a footnote
// [^1] each, plus a chapter linking into the second one — and a first chapter
// that links forward into it before it has been namespaced.
func crossChapterBook(t *testing.T) []ChapterHTML {
	files := []string{"part1/README.md", "part2/README.md", "part3/README.md"}
	chapters := []ChapterHTML{
		{Title: "Part One", ID: "part-one", Content: `<h2 id="overview">Overview</h2>` +
			`<p>See <a href="../part2/README.md#overview">part two</a>` +
			`<sup id="fnref:1"><a href="#fn:1" class="footnote-ref" role="doc-noteref">1</a></sup>.</p>` +
			`<div class="footnotes" role="doc-endnotes"><ol><li id="fn:1"><p>One. <a href="#fnref:1" class="footnote-backref" role="doc-backlink">↩︎</a></p></li></ol></div>`},
		{Title: "Part Two", ID: "part-two", Content: `<h2 id="overview">Overview</h2>` +
			`<h2 id="part-three">Part three, in brief</h2>` +
			`<p>Back to <a href="../part1/README.md">part one</a>, on to <a href="../part3/README.md">part three</a>` +
			`<sup id="fnref:1"><a href="#fn:1" class="footnote-ref" role="doc-noteref">1</a></sup>.</p>` +
			`<div class="footnotes" role="doc-endnotes"><ol><li id="fn:1"><p>Two. <a href="#fnref:1" class="footnote-backref" role="doc-backlink">↩︎</a></p></li></ol></div>`},
		{Title: "Part Three", ID: "part-three", Content: `<p>Read <a href="../part2/README.md#overview">part two's overview</a>.</p>`},
	}
	return singlePageChapters(t, files, chapters)
}

func assertCrossChapterAnchors(t *testing.T, html string) {
	t.Helper()
	if strings.Contains(html, linkrewrite.SingleTargetAttr) {
		t.Errorf("the link-resolution marker must not reach the output")
	}
	// Part one and part three both link to part two's Overview, which is the
	// one that had to be renamed.
	if got := strings.Count(html, `href="#part-two--overview"`); got < 2 {
		t.Errorf("links into part two must reach part two's Overview, got %d such links", got)
	}
	if strings.Contains(html, `>part two</a>`) && strings.Contains(html, `<a href="#overview">part two</a>`) {
		t.Errorf("part one's link to part two's Overview still points at its own Overview")
	}
	// A chapter-only link must reach the chapter's own anchor, even though
	// the linking chapter has a heading with the same slug.
	if !strings.Contains(html, `<a href="#part-three">part three</a>`) {
		t.Errorf("chapter-only link must point at the chapter anchor:\n%s", html)
	}
	if !strings.Contains(html, `<a href="#part-one">part one</a>`) {
		t.Errorf("chapter-only link to part one must point at the chapter anchor")
	}
	// Footnotes: each chapter's ids are unique and its links stay local.
	for _, id := range []string{`id="fn:1"`, `id="fnref:1"`, `id="part-two--fn:1"`, `id="part-two--fnref:1"`} {
		if got := strings.Count(html, id); got != 1 {
			t.Errorf("%s should appear exactly once, got %d", id, got)
		}
	}
	if got := strings.Count(html, `href="#part-two--fn:1"`); got != 1 {
		t.Errorf("part two's footnote reference must point at part two's note, got %d", got)
	}
	if got := strings.Count(html, `href="#part-two--fnref:1"`); got != 1 {
		t.Errorf("part two's back-reference must return to part two's reference, got %d", got)
	}
	if got := strings.Count(html, `href="#fn:1"`); got != 1 {
		t.Errorf("only part one's reference should keep #fn:1, got %d", got)
	}
}

// TestRender_CrossChapterFragmentLinks covers the single-document PDF path:
// linkrewrite used to reduce "../part2/README.md#overview" to "#overview",
// which in a book with two Overviews lands on the first one.
func TestRender_CrossChapterFragmentLinks(t *testing.T) {
	r, err := NewHTMLRenderer(newTestConfig(), newTestTheme(t))
	if err != nil {
		t.Fatalf("NewHTMLRenderer failed: %v", err)
	}
	html, err := r.Render(&RenderParts{ChaptersHTML: crossChapterBook(t)})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	assertCrossChapterAnchors(t, html)
}

// TestStandaloneRender_CrossChapterFragmentLinks is the same check for the
// single-file HTML.
func TestStandaloneRender_CrossChapterFragmentLinks(t *testing.T) {
	r, err := NewStandaloneHTMLRenderer(newTestConfig(), newTestTheme(t))
	if err != nil {
		t.Fatalf("NewStandaloneHTMLRenderer failed: %v", err)
	}
	html, err := r.Render(&RenderParts{ChaptersHTML: crossChapterBook(t)})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	assertCrossChapterAnchors(t, html)
}

// TestRewrite_NamespacesNonHeadingIDs pins that ids other than headings are
// made unique, and that SVG paint references follow a renamed id.
func TestRewrite_NamespacesNonHeadingIDs(t *testing.T) {
	ns := newAnchorNamespacer()
	ns.Reserve("a")
	ns.Reserve("b")
	ns.Rewrite("a", `<figure id="fig"></figure><svg><linearGradient id="g"></linearGradient><rect fill="url(#g)"/></svg>`)
	got, _ := ns.Rewrite("b", `<figure id="fig"></figure><svg><linearGradient id="g"></linearGradient><rect fill="url(#g)"/></svg><a href='#fig'>x</a>`)
	for _, want := range []string{`id="b--fig"`, `id="b--g"`, `fill="url(#b--g)"`, `href='#b--fig'`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	// Non-heading ids must not be offered to the TOC remapper.
	for _, anchor := range ns.anchors {
		if anchor.original == "fig" || anchor.original == "g" {
			t.Errorf("non-heading id %q recorded as a TOC destination", anchor.original)
		}
	}
}

// TestRewrite_PercentEncodedFragment covers CJK headings: goldmark keeps the
// id raw but percent-encodes the link to it.
func TestRewrite_PercentEncodedFragment(t *testing.T) {
	ns := newAnchorNamespacer()
	ns.Reserve("a")
	ns.Reserve("b")
	ns.Rewrite("a", `<h2 id="概述">概述</h2>`)
	got, _ := ns.Rewrite("b", `<h2 id="概述">概述</h2><a href="#%E6%A6%82%E8%BF%B0">x</a>`)
	if !strings.Contains(got, `href="#b--概述"`) {
		t.Errorf("percent-encoded in-chapter link should follow the renamed heading: %s", got)
	}
	link := ns.ResolveLinks(`<a href="#%E6%A6%82%E8%BF%B0" data-mdpress-target="b#%E6%A6%82%E8%BF%B0">x</a>`)
	if link != `<a href="#b--概述">x</a>` {
		t.Errorf("cross-chapter CJK link = %s", link)
	}
}

// Anchor handling must leave malformed, unrelated and escaped markup alone,
// even with a forward local reference before the renamed id.
func TestRewriteMixedMarkup(t *testing.T) {
	ns := newAnchorNamespacer()
	ns.Reserve("old")
	tail := `</p>&lt;h1 id="old"&gt;<!-- id="old" --><b data-id="old">x</b><span id="old"`
	input := `<a HREF='#old'>ref</a><H3 ID="old">Heading</H3><svg:use xlink:href="#old"/>` + tail
	want := `<a HREF='#ch--old'>ref</a><H3 ID="ch--old">Heading</H3><svg:use xlink:href="#ch--old"/>` + tail
	if got, _ := ns.Rewrite("ch", input); got != want || len(ns.anchors) != 1 || ns.anchors[0].level != 3 {
		t.Fatalf("unexpected rewrite %s, anchors %+v", got, ns.anchors)
	}
}

func TestStandaloneControlsKeepTheirIDs(t *testing.T) {
	r, err := NewStandaloneHTMLRenderer(newTestConfig(), newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	chapters := singlePageChapters(t, []string{"a.md", "b.md"}, []ChapterHTML{
		{Title: "First", ID: "first", Content: `<a href="b.md">Read</a><a href="b.md#search-input">Find</a>`},
		{Title: "Main Content", ID: "main-content", TitleAnchor: "main-content",
			Content: `<a href="#main-content">Top</a><h2 id="search-input">Search Input</h2><a href="#search-input">Here</a>`},
	})
	doc, err := r.Render(&RenderParts{ChaptersHTML: chapters})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"main-content", "search-input"} {
		if got := strings.Count(doc, ` id="`+id+`"`); got != 1 {
			t.Errorf("reader control %s appears %d times", id, got)
		}
	}
	for _, want := range []string{
		`<article class="chapter" id="chapter--main-content"`, `href="#chapter--main-content">Read`,
		`href="#chapter--main-content">Top`, `href="#chapter--main-content" class="nav-next"`,
		`id="main-content--search-input"`, `href="#main-content--search-input">Find`, `href="#main-content--search-input">Here`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestRewriteQuotedAnchorIDs(t *testing.T) {
	ns := newAnchorNamespacer()
	ns.Rewrite("a", `<a id='reused'></a>`)
	got, _ := ns.Rewrite("b", `<a id='reused'></a><a href="#reused">local</a><a id="a&amp;b"></a><a href="#a%26b">special</a>`)
	for _, want := range []string{`id='b--reused'`, `href="#b--reused"`, `href="#a&amp;b"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	link := ns.ResolveLinks(`<a href="#a%26b" data-mdpress-target="b#a%26b">cross</a>`)
	if link != `<a href="#a&amp;b">cross</a>` {
		t.Errorf("cross-chapter link escaped twice: %s", link)
	}
}

func BenchmarkDocumentAnchors(b *testing.B) {
	body := strings.Repeat(`<p><strong>正文</strong> <a href="#notes">See notes</a>.</p><svg><path fill="url(#g)"/></svg>`, 128) +
		`<h2 id="notes">Notes</h2><a href="#notes" data-mdpress-target="ch#notes">x</a><svg><linearGradient id="g"></linearGradient></svg>`
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		ns := newAnchorNamespacer()
		ns.Reserve("notes")
		rendered, _ := ns.Rewrite("ch", body)
		if !strings.Contains(ns.ResolveLinks(rendered), `href="#ch--notes">x`) {
			b.Fatal("lost cross-chapter link")
		}
	}
}
