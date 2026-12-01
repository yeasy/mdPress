package output

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// jsSnippet reproduces what expandSearchIndex in the site JavaScript rebuilds
// for a heading record: page.x.slice(o, e) in UTF-16 code units, or the
// heading title when the heading was not found in the text.
func jsSnippet(pageText string, e searchEntry) string {
	if e.End == 0 {
		return e.Title
	}
	units := utf16.Encode([]rune(pageText))
	return string(utf16.Decode(units[e.Start:e.End]))
}

// TestSearchIndexHeadingRecordsAreCompact pins the size fix: a heading record
// used to repeat up to 500 characters of its page's text, which made heading
// records 62% of the manual's search index. It now points into the page.
func TestSearchIndexHeadingRecordsAreCompact(t *testing.T) {
	body := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit. ", 40)
	content := "<h2 id=\"alpha\">Alpha</h2><p>" + body + "</p><h2 id=\"beta\">Beta</h2><p>" + body + "</p>"
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Intro", Filename: "intro.html", Content: content,
		Headings: []SiteNavHeading{{Title: "Alpha", ID: "alpha"}, {Title: "Beta", ID: "beta"}}})
	dir := t.TempDir()
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "search-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw []map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 3 {
		t.Fatalf("want 1 page + 2 heading records, got %d: %s", len(raw), data)
	}
	for _, rec := range raw[1:] {
		if _, ok := rec["x"]; ok {
			t.Errorf("heading record must not repeat page text: %v", rec)
		}
		if rec["i"] != float64(0) || rec["h"] == nil {
			t.Errorf("heading record must point at its page record: %v", rec)
		}
	}
	if len(data) > len(body)*2+1500 {
		t.Errorf("index is %d bytes; heading records are still carrying page text", len(data))
	}

	var entries []searchEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	snippet := jsSnippet(entries[0].Text, entries[2])
	if !strings.HasPrefix(snippet, "Beta Lorem ipsum") {
		t.Errorf("Beta's snippet should start at its heading, got %q", snippet)
	}

	// The browser rebuilds the full records from the pointers.
	js := readSiteBundle(t, dir, "intro.html")
	if !strings.Contains(js, "function expandSearchIndex(") || !strings.Contains(js, "request.then(expandSearchIndex)") {
		t.Error("site JavaScript must expand compact heading records")
	}
}

// TestSearchEntriesForHeadingsUTF16Offsets covers text outside the Basic
// Multilingual Plane: offsets are in UTF-16 units so JavaScript's slice lands
// on the heading, not two characters past it per emoji.
func TestSearchEntriesForHeadingsUTF16Offsets(t *testing.T) {
	page := SiteChapter{Title: "P", Filename: "p.html", Headings: []SiteNavHeading{{Title: "数据库", ID: "db"}}}
	text := "🚀🚀 intro 数据库 索引 text"
	entries := searchEntriesForHeadings(page, text, 0)
	if got := jsSnippet(text, entries[0]); !strings.HasPrefix(got, "数据库 索引") {
		t.Errorf("snippet = %q", got)
	}
}

// TestSearchIndexIsNotHTMLEscaped: both index assets are external, so escaping
// <, > and & as \u003c only inflated the files.
func TestSearchIndexIsNotHTMLEscaped(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{Title: "B", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Code", Filename: "code.html",
		Content: `<pre><code>if a &lt; b &amp;&amp; c &gt; d {} "&lt;/script&gt;"</code></pre>`})
	dir := t.TempDir()
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "search-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\\u003c") || !strings.Contains(string(data), "if a < b && c > d") {
		t.Errorf("search index should carry code text verbatim: %s", data)
	}
	var entries []searchEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatalf("index must stay valid JSON: %v", err)
	}
	script, err := os.ReadFile(filepath.Join(dir, "search-index.js"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "window.__mdpressOfflineSearchIndex = " + string(data) + ";\n"; string(script) != want {
		t.Error("external offline script must use exactly the serialized search index")
	}
}

// TestSearchEntriesForHeadingsDocumentOrder: a heading whose title is
// mentioned earlier in the prose gets the snippet under the heading.
func TestSearchEntriesForHeadingsDocumentOrder(t *testing.T) {
	page := SiteChapter{Title: "P", Filename: "p.html", Headings: []SiteNavHeading{
		{Title: "Setup", ID: "setup"}, {Title: "Usage", ID: "usage"},
	}}
	text := "This page covers Usage and Setup. Setup install it first. Usage run the tool."
	entries := searchEntriesForHeadings(page, text, 0)
	if got := jsSnippet(text, entries[1]); !strings.HasPrefix(got, "Usage run the tool") {
		t.Errorf("Usage snippet should come from under the heading, got %q", got)
	}
}
