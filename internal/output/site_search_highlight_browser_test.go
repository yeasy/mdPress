package output

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// siteSnippetProbeJS returns the rendered snippet HTML and href of every result.
const siteSnippetProbeJS = `(async function() {
  var input = document.getElementById('search-input');
  window.openSearch();
  input.value = %s;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  await new Promise(function(r) { setTimeout(r, 600); });
  return JSON.stringify(Array.prototype.map.call(
    document.querySelectorAll('#search-results .search-result'),
    function(el) {
      var s = el.querySelector('.search-result-snippet');
      return { href: el.getAttribute('href'), title: el.querySelector('.search-result-title').textContent, snippet: s ? s.innerHTML : '' };
    }));
})()`

type siteSnippet struct {
	Href    string `json:"href"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

// TestSiteSearchHighlightKeepsEntities: the site highlighted matches in the
// already-escaped snippet, so searching "amp" marked the inside of "&amp;".
// It also checks a heading record rebuilt from the compact index links to
// its section and carries the snippet under the heading.
func TestSiteSearchHighlightKeepsEntities(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Highlight", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title: "Kitchen", Filename: "kitchen.html",
		Content: `<h1>Kitchen</h1><p>Salt &amp; pepper make an example.</p>` +
			`<h2 id="spices">Spices</h2><p>Cumin is quixotically fragrant.</p>`,
		Headings: []SiteNavHeading{{Title: "Spices", ID: "spices"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	probe := func(query string) []siteSnippet {
		quoted, _ := json.Marshal(query)
		var raw string
		if err := chromedp.Do(ctx,
			chromedp.Navigate(srv.URL+"/kitchen.html"),
			chromedp.WaitReady(chromedp.CSS("#search-input")),
			evalInto(strings.Replace(siteSnippetProbeJS, "%s", string(quoted), 1), &raw,
				func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		); err != nil {
			t.Fatalf("search %q: %v", query, err)
		}
		var out []siteSnippet
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("decode %q: %v", raw, err)
		}
		return out
	}

	results := probe("amp")
	if len(results) == 0 {
		t.Fatal("want results for amp")
	}
	for _, r := range results {
		if strings.Contains(r.Snippet, "&<mark>") || strings.Contains(r.Snippet, "<mark>amp</mark>;") {
			t.Errorf("highlight broke an entity: %s", r.Snippet)
		}
	}
	if !strings.Contains(results[0].Snippet, "&amp; pepper") || !strings.Contains(results[0].Snippet, "ex<mark>amp</mark>le") {
		t.Errorf("snippet should keep the ampersand and mark the real match: %s", results[0].Snippet)
	}

	var heading *siteSnippet
	hits := probe("quixotically")
	for i := range hits {
		if hits[i].Title == "Spices" {
			heading = &hits[i]
			break
		}
	}
	if heading == nil {
		t.Fatal("the Spices heading record should match text under it")
	}
	if !strings.HasSuffix(heading.Href, "kitchen.html#spices") {
		t.Errorf("heading result should link to its section, got %q", heading.Href)
	}
	if !strings.Contains(heading.Snippet, "<mark>quixotically</mark>") {
		t.Errorf("heading snippet should come from under the heading: %s", heading.Snippet)
	}
}
