package crossref

import (
	"strings"
	"testing"
)

// TestRepeatedHeadingKeepsNumberingInStep pins that a heading title repeated
// in a later chapter still advances the counters: intro / overview / usage /
// overview / details numbered "details" 2.1 instead of 2.2.
func TestRepeatedHeadingKeepsNumberingInStep(t *testing.T) {
	r := NewResolver()
	r.RegisterSection("intro", "Intro", 1)
	r.RegisterSection("overview", "Overview", 2)
	r.RegisterSection("usage", "Usage", 1)
	r.RegisterSection("overview", "Overview", 2)
	r.RegisterSection("details", "Details", 2)

	if ref, _ := r.Resolve("details"); ref.NumberStr != "2.2" {
		t.Errorf("details = %s, want 2.2", ref.NumberStr)
	}
	// Without a chapter, the first registration wins.
	if ref, _ := r.Resolve("overview"); ref.NumberStr != "1.1" {
		t.Errorf("overview = %s, want 1.1", ref.NumberStr)
	}
}

// TestChapterScopedSections pins that a section ID repeated across chapters
// resolves, from inside a chapter, to that chapter's own heading.
func TestChapterScopedSections(t *testing.T) {
	r := NewResolver()
	r.RegisterChapterSection("ch1.md", "intro", "Intro", 1)
	r.RegisterChapterSection("ch1.md", "overview", "Overview", 2)
	r.RegisterChapterSection("ch2.md", "usage", "Usage", 1)
	r.RegisterChapterSection("ch2.md", "overview", "Overview", 2)
	r.RegisterChapterSection("ch2.md", "details", "Details", 2)

	if ref, _ := r.Resolve("details"); ref.NumberStr != "2.2" {
		t.Errorf("details = %s, want 2.2", ref.NumberStr)
	}
	for _, tc := range []struct{ chapter, want string }{
		{"ch1.md", ">§1.1<"},
		{"ch2.md", ">§2.1<"},
		{"ch3.md", ">§1.1<"}, // no own "overview": the first one
		{"", ">§1.1<"},
	} {
		out, unresolved := r.ProcessChapterHTMLWithUnresolved(tc.chapter, "<p>See {{ref:overview}}.</p>")
		if !strings.Contains(out, tc.want) || len(unresolved) != 0 {
			t.Errorf("chapter %q: %s (unresolved %v), want %s", tc.chapter, out, unresolved, tc.want)
		}
	}
	if ref, err := r.ResolveInChapter("ch2.md", "overview"); err != nil || ref.NumberStr != "2.1" {
		t.Errorf("ResolveInChapter = %+v, %v; want 2.1", ref, err)
	}
}

// TestUnicodeReferenceIDs pins that a placeholder naming a CJK (or any other
// heading-id) ID is recognized: it resolves when registered and is reported
// when not, instead of silently staying literal.
func TestUnicodeReferenceIDs(t *testing.T) {
	r := NewResolver()
	r.RegisterSection("简介", "简介", 1)
	r.RegisterSection("my_func", "my_func", 2)
	r.RegisterSection("41-归纳法与机器学习", "4.1 归纳法与机器学习", 2)

	out, unresolved := r.ProcessHTMLWithUnresolved(
		"<p>{{ref:简介}} {{ref:my_func}} {{ref:41-归纳法与机器学习}} {{ref:未知}} {{ref:a&amp;b}}</p>")
	for _, want := range []string{`href="#简介" class="ref-section">§1<`, `href="#my_func"`, `href="#41-归纳法与机器学习"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if strings.Join(unresolved, ",") != "未知,a&b" {
		t.Errorf("unresolved = %q, want [未知 a&b]", unresolved)
	}
}

// TestPlaceholdersInCodeAreLiteral pins that a placeholder inside code is a
// sample of the syntax, not a reference: it is neither replaced nor reported.
func TestPlaceholdersInCodeAreLiteral(t *testing.T) {
	r := NewResolver()
	r.RegisterFigure("fig1", "Arch")
	cases := []string{
		"<pre><code>{{ref:fig1}} {{ref:missing}}</code></pre>",
		"<p>Write <code>{{ref:fig1}}</code> or <code>{{ref:missing}}</code>.</p>",
		`<pre class="chroma"><code><span class="x">{{ref:fig1}}</span></code></pre>`,
		"<script>var s = '{{ref:fig1}}';</script>",
	}
	for _, in := range cases {
		out, unresolved := r.ProcessHTMLWithUnresolved(in)
		if out != in || len(unresolved) != 0 {
			t.Errorf("ProcessHTML(%s) = %s, unresolved %v; want unchanged", in, out, unresolved)
		}
	}
	// Prose after code is still processed.
	out, _ := r.ProcessHTMLWithUnresolved("<p><code>{{ref:fig1}}</code> vs {{ref:fig1}}</p>")
	if strings.Count(out, "ref-figure") != 1 {
		t.Errorf("prose reference after code not replaced: %s", out)
	}
}

// TestPlaceholderInAttributeBecomesText pins that a placeholder inside an
// attribute value (image alt text, a title) becomes the plain label: a link
// there would break the tag.
func TestPlaceholderInAttributeBecomesText(t *testing.T) {
	r := NewResolver()
	r.RegisterFigure("fig1", "Arch")
	out := r.ProcessHTML(`<p><img src="a.png" alt="As in {{ref:fig1}}"></p>`)
	if out != `<p><img src="a.png" alt="As in Figure 1"></p>` {
		t.Errorf("got %s", out)
	}
}
