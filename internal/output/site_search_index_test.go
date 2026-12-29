package output

import (
	"encoding/json"
	"fmt"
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

func TestSearchIndexUsesRenderedSectionBoundaries(t *testing.T) {
	page := SiteChapter{Title: "Guide", Filename: "guide.html", Headings: []SiteNavHeading{
		{Title: "Setup", ID: "setup", Children: []SiteNavHeading{{Title: "Usage", ID: "usage"}}},
		{Title: "Usage", ID: "usage-2"},
	}}
	body := `<p>🚀 Setup and Usage</p><h2 id="setup">Setup</h2><p>Install it.</p>` +
		`<h3 id="usage">Usage</h3><p>Run it.</p><h2 id="usage-2">Usage</h2><p>Next steps.</p>`
	entries := appendSearchEntries(nil, page, body, "", nil)
	for i, want := range []string{"Setup\nInstall it.", "Usage\nRun it.", "Usage\nNext steps."} {
		if got := jsSnippet(entries[0].Text, entries[i+1]); got != want {
			t.Errorf("section %q includes another passage: got %q, want %q", entries[i+1].Fragment, got, want)
		}
	}
}

func TestSearchIndexInlineBoundaries(t *testing.T) {
	page := SiteChapter{Headings: []SiteNavHeading{{Title: "技术原理", ID: "guide"}, {Title: "Next", ID: "next"}}}
	body := `<p>🚀</p><h2 id="guide">技术<strong>原理</strong></h2>` +
		`<p>通过<a href="#guide">数<em>据</em>库</a><code>索引</code>，加快查询。</p>` +
		"<p>Use <strong>the</strong>\n   <i>command</i>\t <span>line</span>&nbsp;now.</p>" +
		`<p>co<wbr>oper<em>ate</em> <span>R&amp;D</span><br>test</p>` +
		`<h2 id="next">Next</h2><p>甲</p><p>乙</p><table><tr><td>A</td><td>B</td></tr></table>`
	entries := appendSearchEntries(nil, page, body, "", nil)
	for i, want := range []string{
		"技术原理\n通过数据库索引，加快查询。\nUse the command line now.\ncooperate R&D test",
		"Next\n甲\n乙\nA\nB",
	} {
		if got := jsSnippet(entries[0].Text, entries[i+1]); got != want {
			t.Errorf("section %q = %q, want %q", entries[i+1].Fragment, got, want)
		}
	}
}

func TestSearchIndexLongSection(t *testing.T) {
	page := SiteChapter{Headings: []SiteNavHeading{{Title: "A", ID: "a"}, {Title: "B", ID: "b"}}}
	first := strings.Repeat("🚀", 50_000) + "beyond the old limit"
	body := `<h2 id="a">A</h2>` + first + `<h2 id="b">B</h2><p>尾段</p>`
	entries := appendSearchEntries(nil, page, body, "", nil)
	if entries[0].Text != "A\n"+first+"\nB\n尾段" || jsSnippet(entries[0].Text, entries[1]) != "A\n"+first ||
		jsSnippet(entries[0].Text, entries[2]) != "B\n尾段" {
		t.Error("the index and both section ranges must include text beyond 50,000 characters")
	}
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
	if !strings.HasPrefix(snippet, "Beta\nLorem ipsum") {
		t.Errorf("Beta's snippet should start at its heading, got %q", snippet)
	}

	// The browser rebuilds the full records from the pointers.
	js := readSiteBundle(t, dir, "intro.html")
	if !strings.Contains(js, "function expandSearchIndex(") || !strings.Contains(js, "expandSearchIndex(data)") {
		t.Error("site JavaScript must expand compact heading records")
	}
}

// TestSearchEntriesForHeadingsUTF16Offsets covers text outside the Basic
// Multilingual Plane: offsets are in UTF-16 units so JavaScript's slice lands
// on the heading, not two characters past it per emoji.
func TestSearchEntriesForHeadingsUTF16Offsets(t *testing.T) {
	page := SiteChapter{Title: "P", Filename: "p.html", Headings: []SiteNavHeading{{Title: "数据库", ID: "db"}}}
	body := `<p>🚀🚀 intro</p><h2 id="db">数据库</h2><p>索引 text</p>`
	entries := appendSearchEntries(nil, page, body, "", nil)
	if got := jsSnippet(entries[0].Text, entries[1]); !strings.HasPrefix(got, "数据库\n索引") {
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
	body := `<p>This page covers Usage and Setup.</p><h2 id="setup">Setup</h2><p>install it first.</p>` +
		`<h2 id="usage">Usage</h2><p>run the tool.</p>`
	entries := appendSearchEntries(nil, page, body, "", nil)
	if got := jsSnippet(entries[0].Text, entries[2]); !strings.HasPrefix(got, "Usage\nrun the tool") {
		t.Errorf("Usage snippet should come from under the heading, got %q", got)
	}
}

// TestSearchIndexPointsHeadingsAtTheirPage covers a book large enough to be
// rendered in parallel: every heading record still points at its own page's
// record, and the pages keep book order.
func TestSearchIndexPointsHeadingsAtTheirPage(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "en"})
	const pages = 40
	for n := range pages {
		heading := fmt.Sprintf("Section %d", n)
		gen.AddChapter(SiteChapter{
			Title:    fmt.Sprintf("Chapter %d", n),
			Filename: fmt.Sprintf("ch%02d.html", n),
			Content:  fmt.Sprintf("<h2 id=\"s%d\">%s</h2><p>Words of chapter %d.</p>", n, heading, n),
			Headings: []SiteNavHeading{{Title: heading, ID: fmt.Sprintf("s%d", n)}},
		})
	}
	dir := t.TempDir()
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "search-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []searchEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != pages*2 {
		t.Fatalf("want %d records, got %d", pages*2, len(entries))
	}
	for n := range pages {
		page, heading := entries[n*2], entries[n*2+1]
		if want := fmt.Sprintf("ch%02d.html", n); page.Filename != want {
			t.Fatalf("record %d is %q, want %q", n*2, page.Filename, want)
		}
		if heading.Page == nil || *heading.Page != n*2 || heading.Fragment != fmt.Sprintf("s%d", n) {
			t.Errorf("heading of %s points at %v", page.Filename, heading.Page)
		}
	}
	for n := range pages {
		if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("ch%02d.html", n))); err != nil {
			t.Errorf("page %d was not written: %v", n, err)
		}
	}
}

// TestForEachPageReportsTheEarliestFailure keeps parallel rendering's errors
// the same as the sequential loop's: the first failing page in book order.
func TestForEachPageReportsTheEarliestFailure(t *testing.T) {
	pages := make([]SiteChapter, 64)
	for i := range pages {
		pages[i].Filename = fmt.Sprintf("p%d.html", i)
	}
	err := forEachPage(pages, func(i int) error {
		if i == 9 || i == 40 {
			return fmt.Errorf("page %d", i)
		}
		return nil
	})
	if err == nil || err.Error() != "page 9" {
		t.Errorf("got %v, want the error of page 9", err)
	}

	// Pages that share a file are written in order, so the last one wins.
	shared := []SiteChapter{{Filename: "same.html"}, {Filename: "other.html"}, {Filename: "same.html"}}
	var order []int
	if err := forEachPage(shared, func(i int) error { order = append(order, i); return nil }); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(order) != "[0 1 2]" {
		t.Errorf("pages sharing a file rendered as %v, want in order", order)
	}

	// On a disk that ignores case, a book's GLOSSARY.html and the generated
	// glossary.html are one file too, so they are written in order.
	order = nil
	cased := []SiteChapter{{Filename: "GLOSSARY.html"}, {Filename: "a.html"}, {Filename: "glossary.html"}}
	if err := forEachPage(cased, func(i int) error { order = append(order, i); return nil }); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(order) != "[0 1 2]" {
		t.Errorf("pages whose files differ only in case rendered as %v, want in order", order)
	}
}
