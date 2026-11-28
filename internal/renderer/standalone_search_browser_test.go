package renderer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// standaloneSearchProbeJS types a query into the single-file HTML's search
// box and reports each result's target and highlighted excerpt.
const standaloneSearchProbeJS = `(async function() {
  var input = document.getElementById('search-input');
  document.getElementById('btn-search').click();
  input.value = %s;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  await new Promise(function(r) { setTimeout(r, 500); });
  return JSON.stringify(Array.prototype.map.call(
    document.querySelectorAll('#search-results-list .search-result'),
    function(el) {
      return {
        target: el.getAttribute('data-target'),
        title: el.querySelector('.search-result-title').textContent,
        excerpt: el.querySelector('.search-result-excerpt').innerHTML
      };
    }));
})()`

type standaloneSearchResult struct {
	Target  string `json:"target"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt"`
}

func runStandaloneSearch(t *testing.T, path, query string) []standaloneSearchResult {
	t.Helper()
	ctx := newOfflineStandaloneBrowser(t)
	quoted, err := json.Marshal(query)
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := chromedp.Do(ctx,
		chromedp.Navigate("file://"+path),
		chromedp.WaitReady(chromedp.CSS("#search-input")),
		evalInto(strings.Replace(standaloneSearchProbeJS, "%s", string(quoted), 1), &raw,
			func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
	); err != nil {
		t.Fatalf("search probe failed: %v", err)
	}
	var results []standaloneSearchResult
	if err := json.Unmarshal([]byte(raw), &results); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	return results
}

func writeStandalone(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(renderStandalone(t, content)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestStandaloneSearchResolvesToPrecedingHeading: a match in body text used to
// resolve to the top of the chapter, because closest() only walks ancestors
// and a paragraph is never inside its heading.
func TestStandaloneSearchResolvesToPrecedingHeading(t *testing.T) {
	path := writeStandalone(t, `<h2 id="setup">Setup</h2><p>Install first.</p>`+
		`<h2 id="usage">Usage</h2><p>Run the <em>zorbulax</em> command.</p>`)
	results := runStandaloneSearch(t, path, "zorbulax")
	if len(results) != 1 {
		t.Fatalf("want one result, got %+v", results)
	}
	if results[0].Target != "usage" || results[0].Title != "Usage" {
		t.Errorf("body match should resolve to the Usage section, got %+v", results[0])
	}
}

// TestStandaloneSearchHighlightKeepsEntities: highlighting used to run over
// the already-escaped excerpt, so searching "amp" marked the inside of
// "&amp;" and the reader saw "&<mark>amp</mark>;".
func TestStandaloneSearchHighlightKeepsEntities(t *testing.T) {
	path := writeStandalone(t, `<p>Salt &amp; pepper make an example.</p>`)
	results := runStandaloneSearch(t, path, "amp")
	if len(results) == 0 {
		t.Fatal("want results for amp")
	}
	for _, r := range results {
		if strings.Contains(r.Excerpt, "&<mark>") || strings.Contains(r.Excerpt, "<mark>amp</mark>;") {
			t.Errorf("highlight broke an entity: %s", r.Excerpt)
		}
		if !strings.Contains(r.Excerpt, "&amp; pepper") {
			t.Errorf("ampersand should survive escaping: %s", r.Excerpt)
		}
		if !strings.Contains(r.Excerpt, "ex<mark>amp</mark>le") {
			t.Errorf("the real match should be highlighted: %s", r.Excerpt)
		}
	}
}
