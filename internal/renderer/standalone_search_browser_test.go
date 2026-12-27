package renderer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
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
  await new Promise(requestAnimationFrame);
  input.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', bubbles:true, isComposing:true}));
  if (!document.getElementById('search-overlay').classList.contains('visible')) {
    throw new Error('IME confirmation opened a result');
  }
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

func TestStandaloneNavigationScrollsReadingPane(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	renderer, err := NewStandaloneHTMLRenderer(newTestConfig(), newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	filler := strings.Repeat("<p>Reading pane content.</p>", 45)
	document, err := renderer.Render(&RenderParts{ChaptersHTML: []ChapterHTML{
		{Title: "Introduction", ID: "intro", Content: filler},
		{Title: "第一章", ID: "第一章", Content: filler + `<h2 id="usage">Usage</h2><p>Try the navigation<em>needle</em> command.</p>` + filler},
	}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}

	var chapterVisible, previousVisible, resultVisible bool
	var search string
	if err := chromedp.Do(ctx,
		func(c context.Context, t *chromedp.Target) (chromedp.Void, error) {
			return cdp.Call(c, t, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
				Features: []*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: "reduce"}},
			})
		},
		chromedp.Navigate("file://"+path),
		chromedp.WaitReady(chromedp.CSS("#search-input")),
		evalInto(`(function() {
			var chapter = document.getElementById('第一章');
			document.querySelector('#sidebar-nav a[href="#第一章"]').click();
			return document.getElementById('main-content').scrollTop > 0 && chapter.getBoundingClientRect().top < 250;
		})()`, &chapterVisible),
		evalInto(`(function() {
			document.querySelector('.nav-prev').click();
			return document.getElementById('intro').getBoundingClientRect().top < 250;
		})()`, &previousVisible),
		evalInto(strings.Replace(standaloneSearchProbeJS, "%s", `"navigationneedle"`, 1), &search,
			func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		evalInto(`(function() {
			document.querySelector('.search-result[data-target="usage"]').click();
			var top = document.getElementById('usage').getBoundingClientRect().top;
			return top >= 60 && top < 250;
		})()`, &resultVisible),
	); err != nil {
		t.Fatalf("navigation probe failed: %v", err)
	}
	if !chapterVisible || !previousVisible || !resultVisible {
		t.Errorf("reading pane did not reach all targets: chapter=%t previous=%t search=%t", chapterVisible, previousVisible, resultVisible)
	}
}

// TestStandaloneSearchCrossesPhraseBreaks: the words of a Chinese paragraph
// are separate text nodes once its line breaks are marked.
func TestStandaloneSearchCrossesPhraseBreaks(t *testing.T) {
	path := writeStandalone(t, `<h1 id="top">原理</h1><p>分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能。</p>`)
	results := runStandaloneSearch(t, path, "数据库索引")
	if len(results) != 1 || !strings.Contains(results[0].Excerpt, "权衡，<mark>数据库索引</mark>能够") {
		t.Errorf("search should match across phrase breaks, got %+v", results)
	}
}

func TestStandaloneSearchAcrossInlineMarkup(t *testing.T) {
	path := writeStandalone(t, `<h2 id="usage">用法</h2><p>技术<strong>原<em>理</em></strong>。</p>`+
		"<p>Use <code>command</code>\n  <em>line</em> here.</p><p>command</p> <p>line</p>"+
		`<h2 id="hard">换行</h2><p>command<br>line</p>`+"<h2 id=\"soft\">续行</h2><p>command\n  line</p>")
	for _, tc := range []struct {
		query    string
		sections []string
	}{{"技术原理", []string{"usage"}}, {"command line", []string{"usage", "hard", "soft"}}} {
		results := runStandaloneSearch(t, path, tc.query)
		if len(results) != len(tc.sections) {
			t.Errorf("search %q should cross formatting, not paragraphs, got %+v", tc.query, results)
			continue
		}
		for i, r := range results {
			if r.Target != tc.sections[i] || !strings.Contains(r.Excerpt, "<mark>"+tc.query+"</mark>") {
				t.Errorf("search %q in %q returned %+v", tc.query, tc.sections[i], r)
			}
		}
	}
}
