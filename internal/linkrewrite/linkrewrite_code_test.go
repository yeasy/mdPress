package linkrewrite

import (
	"strings"
	"testing"
)

// TestRewriteLinks_LeavesCodeSamplesAlone covers a code sample that shows an
// anchor tag: goldmark escapes the angle brackets but not single quotes, so the
// old attribute regex matched inside the sample and turned `intro.md` into
// `intro.html` in text the reader was meant to copy verbatim.
func TestRewriteLinks_LeavesCodeSamplesAlone(t *testing.T) {
	targets := map[string]Target{
		"intro.md": {ChapterID: "intro", PageFilename: "intro.html"},
	}
	cases := []string{
		`<pre><code class="language-html">&lt;a href='intro.md'&gt;Intro&lt;/a&gt;</code></pre>`,
		`<p>Write <code>&lt;a href='intro.md'&gt;</code> in raw HTML.</p>`,
		`<pre><a href="intro.md">literal</a></pre>`,
		`<p>Plain text mentioning href='intro.md' is not a link.</p>`,
	}
	for _, mode := range []Mode{ModeSingle, ModeSite, ModeEpub} {
		for _, in := range cases {
			if got := RewriteLinks(in, "README.md", targets, mode); got != in {
				t.Errorf("mode %s rewrote a code sample:\n in: %s\ngot: %s", mode, in, got)
			}
		}
	}
	// A real link after the code block is still rewritten.
	in := `<pre><code>&lt;a href='intro.md'&gt;</code></pre><p><a href="intro.md">Intro</a></p>`
	got := RewriteLinks(in, "README.md", targets, ModeSite)
	want := `<pre><code>&lt;a href='intro.md'&gt;</code></pre><p><a href="intro.html">Intro</a></p>`
	if got != want {
		t.Errorf("real link after a code block:\n got: %s\nwant: %s", got, want)
	}
}

// TestRewriteLinks_UnresolvedKeepsAuthorTitle covers a dangling link that
// already carries a title: the explanatory title used to be appended
// regardless, producing a tag with two title attributes (invalid HTML, and
// browsers keep the first, so the marker's explanation was dropped anyway).
func TestRewriteLinks_UnresolvedKeepsAuthorTitle(t *testing.T) {
	targets := map[string]Target{"intro.md": {ChapterID: "intro"}}
	in := `<a href="missing.md" title="Read this">Missing</a>`
	got := RewriteLinks(in, "README.md", targets, ModeSingle)
	if n := strings.Count(got, "title="); n != 1 {
		t.Fatalf("expected exactly one title attribute, got %d: %s", n, got)
	}
	if !strings.Contains(got, `title="Read this"`) || !strings.Contains(got, `data-mdpress-link="unresolved-markdown"`) {
		t.Errorf("author title must survive and the link must still be marked: %s", got)
	}
}

func TestRewriteMultilineHTMLLink(t *testing.T) {
	targets := map[string]Target{"guide.md": {ChapterID: "guide", PageFilename: "guide.html"}}
	raw := "<!-- <a href='guide.md'> -->\n<A title=\"Terms > examples: href='old.md'\"\n HREF = guide.md#start>Go</A>"
	got := RewriteLinks(raw, "intro.md", targets, ModeSite)
	want := "<!-- <a href='guide.md'> -->\n<A title=\"Terms > examples: href='old.md'\" href=\"guide.html#start\">Go</A>"
	if got != want {
		t.Errorf("rewritten link = %s, want %s", got, want)
	}
}
