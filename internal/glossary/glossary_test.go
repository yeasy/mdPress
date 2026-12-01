package glossary

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "GLOSSARY.md")
	content := `# Glossary

## API
Application Programming Interface.

## Markdown
A lightweight markup language.

## GFM
GitHub Flavored Markdown, an extension of Markdown.
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write GLOSSARY.md failed: %v", err)
	}

	g, err := ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	if len(g.Terms) != 3 {
		t.Fatalf("expected 3 terms, got %d", len(g.Terms))
	}
	if g.Terms[0].Name != "API" {
		t.Errorf("first term: got %q", g.Terms[0].Name)
	}
	if g.Terms[0].Definition != "Application Programming Interface." {
		t.Errorf("first definition: got %q", g.Terms[0].Definition)
	}
}

func TestParseFileMultiLineDef(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "GLOSSARY.md")
	content := `## Docker
A platform for building,
shipping, and running
applications in containers.
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write GLOSSARY.md failed: %v", err)
	}

	g, err := ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	if len(g.Terms) != 1 {
		t.Fatalf("expected 1 term, got %d", len(g.Terms))
	}
	if !strings.Contains(g.Terms[0].Definition, "platform") {
		t.Error("multi-line definition should be joined")
	}
}

func TestParseFileEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "GLOSSARY.md")
	if err := os.WriteFile(path, []byte("# Glossary\n"), 0o644); err != nil {
		t.Fatalf("write GLOSSARY.md failed: %v", err)
	}

	g, err := ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	if len(g.Terms) != 0 {
		t.Errorf("expected 0 terms, got %d", len(g.Terms))
	}
}

func TestParseFileNonExistent(t *testing.T) {
	_, err := ParseFile("/nonexistent/GLOSSARY.md")
	if err == nil {
		t.Error("should fail for non-existent file")
	}
}

func TestProcessHTML(t *testing.T) {
	g := &Glossary{
		Terms: []Term{
			{Name: "API", Definition: "Application Programming Interface"},
			{Name: "Markdown", Definition: "A markup language"},
		},
	}

	html := "<p>This API uses Markdown format.</p>"
	result := g.ProcessHTML(html)

	if !strings.Contains(result, `class="glossary-term"`) {
		t.Error("should add glossary-term class")
	}
	if !strings.Contains(result, `title="Application Programming Interface"`) {
		t.Error("should add tooltip with definition")
	}
}

// A tooltip needs a pointer, so the term has to be a link to the glossary
// entry for readers on paper, e-ink, or a touch screen.
func TestProcessHTMLLinksTermsToGlossaryEntries(t *testing.T) {
	g := &Glossary{
		Terms: []Term{{Name: "Cloud Native", Definition: "Built for the cloud"}},
	}

	result := g.ProcessHTML("<p>A Cloud Native app.</p>")

	if !strings.Contains(result, `<a href="#glossary-cloud-native" class="glossary-term"`) {
		t.Errorf("term should link to its glossary entry, got: %s", result)
	}
	if strings.Contains(result, `<span class="glossary-term"`) {
		t.Errorf("term should no longer be a bare span, got: %s", result)
	}

	// The anchor must match the id RenderHTML emits for the same term.
	if !strings.Contains(g.RenderHTML(), `id="glossary-cloud-native"`) {
		t.Errorf("glossary page is missing the target id:\n%s", g.RenderHTML())
	}
}

// Rewriting a term inside the author's own link would nest <a> in <a>.
func TestProcessHTMLLeavesTermsInsideLinksAlone(t *testing.T) {
	g := &Glossary{
		Terms: []Term{{Name: "API", Definition: "Application Programming Interface"}},
	}

	html := `<p>See the <a href="/api">API reference</a> or the API itself.</p>`
	result := g.ProcessHTML(html)

	if !strings.Contains(result, `<a href="/api">API reference</a>`) {
		t.Errorf("existing link text should be untouched, got: %s", result)
	}
	if strings.Count(result, `class="glossary-term"`) != 1 {
		t.Errorf("only the occurrence outside the link should be linked, got: %s", result)
	}
}

func TestProcessHTMLNoTerms(t *testing.T) {
	g := &Glossary{}
	html := "<p>Hello world</p>"
	result := g.ProcessHTML(html)
	if result != html {
		t.Error("empty glossary should not modify HTML")
	}
}

// TestProcessHTMLSkipsTags guards the tag/anchor skipping in ProcessHTML: a
// glossary term that also occurs inside a tag's attribute value must never be
// linked there. Injecting the link inside the tag corrupts the markup — with
// skipping off, term "test" against `<a href="test">link</a>` comes back as
// `<a href="<a href="#glossary-test" class="glossary-term" ...>test</a>">link</a>`.
//
// The old assertion only checked for a `<a <span` shape the linker can no
// longer emit (it links with `<a href=...>`, not `<span>`), so it passed even
// when attribute skipping was removed entirely.
func TestProcessHTMLSkipsTags(t *testing.T) {
	g := &Glossary{
		Terms: []Term{{Name: "test", Definition: "a self-test"}},
	}

	// The term appears only inside the anchor's href attribute, never in body
	// text, so the whole anchor must come back byte-for-byte unchanged — in
	// particular no class="glossary-term" injected between `<a` and `>`.
	const anchor = `<a href="test">link</a>`
	if got := g.ProcessHTML(anchor); got != anchor {
		t.Errorf("term inside an attribute value must not be linked;\n want %q\n  got %q", anchor, got)
	}

	// The same holds for a non-anchor tag: the attribute is left alone while the
	// identical term in the surrounding body text IS linked, so the skip is not
	// just disabling glossary linking wholesale.
	body := g.ProcessHTML(`<p><img alt="test"> a test here</p>`)
	if !strings.Contains(body, `<img alt="test">`) {
		t.Errorf("term inside a tag attribute must be left alone, got: %s", body)
	}
	if !strings.Contains(body, `<a href="#glossary-test" class="glossary-term"`) {
		t.Errorf("the term in body text should be linked, got: %s", body)
	}
}

func TestRenderHTML(t *testing.T) {
	g := &Glossary{
		Terms: []Term{
			{Name: "Zebra", Definition: "An animal"},
			{Name: "Apple", Definition: "A fruit"},
		},
	}

	html := g.RenderHTML()
	if !strings.Contains(html, "glossary-page") {
		t.Error("should have glossary-page class")
	}
	if !strings.Contains(html, "<dl") {
		t.Error("should use definition list")
	}
	// Should be alphabetically sorted
	appleIdx := strings.Index(html, "Apple")
	zebraIdx := strings.Index(html, "Zebra")
	if appleIdx > zebraIdx {
		t.Error("terms should be sorted alphabetically")
	}
}

// Every output format renders the chapter title itself, so the page body must
// not carry a second "Glossary" heading.
func TestRenderHTMLHasNoOwnHeading(t *testing.T) {
	g := &Glossary{Terms: []Term{{Name: "Apple", Definition: "A fruit"}}}

	if strings.Contains(g.RenderHTML(), "<h1") {
		t.Errorf("glossary page should not render its own title:\n%s", g.RenderHTML())
	}
}

func TestRenderHTMLEmpty(t *testing.T) {
	g := &Glossary{}
	if g.RenderHTML() != "" {
		t.Error("empty glossary should return empty string")
	}
}

func TestRenderHTMLEscaping(t *testing.T) {
	g := &Glossary{
		Terms: []Term{{Name: "<script>", Definition: `"alert('xss')"`}},
	}
	html := g.RenderHTML()
	if strings.Contains(html, "<script>") {
		t.Error("should escape HTML in term names")
	}
}

// TestProcessHTMLMatchingRules pins the matching rules the manual states in
// "Glossary Terms Auto-Linking": acronyms match exactly as written,
// whole-word, longest term first. The page used to document a book.yaml
// `glossary:` key instead, so none of this was written down anywhere a reader
// could check it.
func TestProcessHTMLMatchingRules(t *testing.T) {
	g := &Glossary{
		Terms: []Term{
			{Name: "API", Definition: "Application Programming Interface"},
			{Name: "REST API", Definition: "A REST-style API"},
		},
	}

	result := g.ProcessHTML("<p>The REST API is great. Many APIs exist. Plain api here.</p>")

	if !strings.Contains(result, `href="#glossary-rest-api" class="glossary-term" title="A REST-style API">REST API</a>`) {
		t.Errorf("the longer term should win over the one it contains, got: %s", result)
	}
	if strings.Contains(result, ">APIs<") || strings.Contains(result, `>API</a>s`) {
		t.Errorf("APIs is not the term API, got: %s", result)
	}
	if strings.Contains(result, `>api</a>`) {
		t.Errorf("an acronym must match only as written, got: %s", result)
	}
	if got := strings.Count(result, `class="glossary-term"`); got != 1 {
		t.Errorf("expected 2 linked occurrences, got %d: %s", got, result)
	}
}

// TestProcessHTMLSkipsCodeAndHeadings pins that auto-linking never rewrites a
// term inside a code block, an inline code span, or a heading. Splicing an <a>
// into a code sample changes the very text the page is displaying, and a link
// nested in a heading makes the rendered heading disagree with the table of
// contents entry derived from the same text.
func TestProcessHTMLSkipsCodeAndHeadings(t *testing.T) {
	g := &Glossary{Terms: []Term{{Name: "API", Definition: "An interface."}}}
	g.prepare()

	cases := []struct {
		name string
		in   string
	}{
		{"fenced code", `<pre><code>API in fence</code></pre>`},
		{"inline code", `<p>Use <code>API</code> here.</p>`},
		{"highlighted code", `<pre class="chroma"><code><span>API</span></code></pre>`},
		{"heading h2", `<h2 id="x">API in a heading</h2>`},
		{"existing link", `<p><a href="/x">API</a></p>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := g.ProcessHTML(tc.in); strings.Contains(got, "glossary-term") {
				t.Errorf("term linked where it must not be:\n in:  %s\n out: %s", tc.in, got)
			}
		})
	}

	// Ordinary prose must still be linked.
	prose := `<p>The API is documented.</p>`
	if got := g.ProcessHTML(prose); !strings.Contains(got, "glossary-term") {
		t.Errorf("prose term stopped being linked: %s", got)
	}
}
