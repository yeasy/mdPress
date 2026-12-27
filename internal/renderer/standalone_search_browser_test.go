package renderer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func standaloneMotion(preference string) chromedp.Action[chromedp.Void] {
	return func(c context.Context, t *chromedp.Target) (chromedp.Void, error) {
		return cdp.Call(c, t, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
			Features: []*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: preference}},
		})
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
		standaloneMotion("reduce"),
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

// The section title labels each result, but in a long section it can be
// several screens away from the words in the excerpt.
func TestStandaloneSearchKeepsTheMatchingWords(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	// Chinese line measurement can temporarily reduce the scroll height
	// when switching from a phone to a desktop width.
	filler := strings.Repeat("<p>"+strings.Repeat("分布式系统需要在一致性与可用性之间权衡。", 4)+"</p>", 35)
	path := writeStandalone(t, `<h2 id="use">Use</h2>`+filler+
		`<details><summary>Example</summary><p>Try the <b>command</b> line.</p></details>`+filler)
	const visible = `(() => {
		const hit = CSS.highlights.get('mdpress-search-current')?.values().next().value;
		const pane = document.getElementById('main-content');
		const top = pane.getBoundingClientRect().top + pane.clientTop;
		if (!hit || hit.toString() !== 'command line') return false;
		const box = hit.getBoundingClientRect();
		return box.top >= top && box.bottom <= top + pane.clientHeight && box.height > 0;
	})()`
	var raw string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1400, 800),
		chromedp.Navigate("file://"+path),
		chromedp.WaitReady(chromedp.CSS("#search-input")),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('main-content').insertAdjacentHTML('afterbegin','<section class="cover-hero"></section>')`),
		evalInto(strings.Replace(standaloneSearchProbeJS, "%s", `"command line"`, 1), &raw,
			func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('search-input').dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', bubbles:true}))`),
		chromedp.Poll[chromedp.Void](visible, chromedp.WithPollingTimeout(3*time.Second)),
		chromedp.EmulateViewport(390, 670),
		chromedp.Poll[chromedp.Void](visible),
		chromedp.EmulateViewport(1250, 700),
		chromedp.Poll[chromedp.Void](visible),
		chromedp.Click(chromedp.CSS("#btn-sidebar")),
		chromedp.Poll[chromedp.Void](visible),
		// A cover image can settle after the jump without changing the
		// size of the chapter containing the match.
		chromedp.Evaluate[chromedp.Void](`document.getElementById('main-content').style.overflowAnchor = 'none';
			document.querySelector('.cover-hero').style.height = '2400px'`),
		chromedp.Poll[chromedp.Void](visible, chromedp.WithPollingTimeout(3*time.Second)),
		// A border, like a non-overlay scrollbar, takes space inside the
		// pane's outer bounds. Move the last pixels of the match behind it.
		chromedp.Evaluate[chromedp.Void](`(() => {
			const pane = document.getElementById('main-content'), cover = document.querySelector('.cover-hero');
			const hit = CSS.highlights.get('mdpress-search-current').values().next().value;
			pane.style.borderBlock = '20px solid transparent';
			const shift = pane.getBoundingClientRect().bottom - hit.getBoundingClientRect().bottom - 5;
			cover.style.height = parseFloat(cover.style.height) + shift + 'px';
		})()`),
		chromedp.Poll[chromedp.Void](visible, chromedp.WithPollingTimeout(3*time.Second)),
		// Scroll the whole match just past the inner top edge.
		chromedp.Evaluate[chromedp.Void](`(() => {
			const pane = document.getElementById('main-content');
			const hit = CSS.highlights.get('mdpress-search-current').values().next().value;
			pane.scrollTop += hit.getBoundingClientRect().bottom - pane.getBoundingClientRect().top - 5;
		})()`),
		chromedp.Poll[chromedp.Void](`!CSS.highlights.has('mdpress-search-current')`, chromedp.WithPollingTimeout(3*time.Second)),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('main-content').scrollTop = 0`),
		chromedp.EmulateViewport(420, 760),
		chromedp.Poll[chromedp.Void](`document.getElementById('main-content').scrollTop === 0`),
	); err != nil {
		t.Fatalf("search should follow a match through reflow until the reader moves on: %v (%s)", err, raw)
	}
}

func TestStandaloneSearchRevealsWideCodeAndTables(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	prefix := strings.Repeat("longUnbrokenValue", 14)
	path := writeStandalone(t, "<pre><code>"+prefix+"EndOfCode</code></pre>"+
		"<table><tr><td>"+prefix+"</td><td>EndOfTable</td></tr></table>")
	if err := chromedp.Do(ctx, chromedp.Navigate("file://"+path), chromedp.WaitReady(chromedp.CSS(".table-wrapper"))); err != nil {
		t.Fatal(err)
	}
	// Reduced motion must not introduce an extra transition during a resize.
	for _, tc := range []struct{ query, motion string }{
		{"EndOfCode", "reduce"}, {"EndOfTable", "reduce"},
		{"EndOfCode", "no-preference"}, {"EndOfTable", "no-preference"},
	} {
		query := tc.query
		var raw string
		const visible = `(() => {
			const range = CSS.highlights.get('mdpress-search-current')?.values().next().value;
			if (!range) return false;
			const box = range.getBoundingClientRect();
			const scroller = range.startContainer.parentElement.closest('pre,.table-wrapper');
			const bounds = scroller.getBoundingClientRect();
			return scroller.scrollLeft > 0 && box.left >= bounds.left && box.right <= bounds.right;
		})()`
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(1200, 780),
			standaloneMotion(tc.motion),
			evalInto(strings.Replace(standaloneSearchProbeJS, "%s", `"`+query+`"`, 1), &raw,
				func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
			chromedp.Click(chromedp.CSS(".search-result")),
			chromedp.Poll[chromedp.Void](visible, chromedp.WithPollingTimeout(3*time.Second)),
			chromedp.EmulateViewport(390, 680),
			chromedp.Poll[chromedp.Void](visible, chromedp.WithPollingTimeout(3*time.Second)),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const range = CSS.highlights.get('mdpress-search-current').values().next().value;
				const pane = range.startContainer.parentElement.closest('pre,.table-wrapper');
				// A simultaneous height change can still be waiting for the observer.
				document.getElementById('main-content').style.height = '570px';
				// Rotating a phone twice in one frame can leave the same pane
				// width but reduce its scroll offset at the wider intermediate size.
				const left = pane.scrollLeft;
				pane.style.width = '960px';
				pane.style.maxWidth = 'none';
				const clamped = pane.scrollLeft;
				pane.style.removeProperty('width');
				pane.style.removeProperty('max-width');
				if (clamped >= left || range.getBoundingClientRect().left <= pane.getBoundingClientRect().right)
					throw Error('expected the wider pane to clamp the scroll offset');
				window.dispatchEvent(new Event('resize'));
			})()`),
			chromedp.Poll[chromedp.Void](visible, chromedp.WithPollingTimeout(3*time.Second)),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const range = CSS.highlights.get('mdpress-search-current').values().next().value;
				range.startContainer.parentElement.closest('pre,.table-wrapper').scrollLeft = 0;
				// Resize can reach the observer before the pending scroll event.
				document.getElementById('main-content').style.height = '490px';
			})()`),
			chromedp.Poll[chromedp.Void](`!CSS.highlights.has('mdpress-search-current')`, chromedp.WithPollingTimeout(3*time.Second)),
			chromedp.EmulateViewport(1200, 780),
			chromedp.Poll[chromedp.Void](`[...document.querySelectorAll('pre,.table-wrapper')].every(box => !box.scrollLeft)`),
		); err != nil {
			t.Fatalf("match %q (%s) should follow reflow until the reader scrolls away: %v (%s)", query, tc.motion, err, raw)
		}
	}
}

// The browser can deliver scroll and resize together, after the new dimensions
// already apply. The reader's own movement still takes priority over reflow.
func TestStandaloneSearchLeavesBeforeResize(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	path := writeStandalone(t, `<div style="height:2800px"></div><pre>`+strings.Repeat("example", 80)+
		`</pre><p id="hit">Landing point</p><div style="height:2800px"></div>`)
	var raw string
	const shown = `CSS.highlights.has('mdpress-search-current')`
	for _, event := range []string{
		`new WheelEvent('wheel', {deltaY: 1600})`,
		`new KeyboardEvent('keydown', {key: 'End', bubbles: true})`,
		`new TouchEvent('touchmove', {touches: [new Touch({identifier:1,target:pane})]})`,
	} {
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(1250, 610),
			chromedp.Navigate("file://"+path),
			chromedp.WaitReady(chromedp.CSS("#search-input")),
			evalInto(strings.Replace(standaloneSearchProbeJS, "%s", `"Landing point"`, 1), &raw,
				func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
			chromedp.Click(chromedp.CSS(".search-result")),
			chromedp.Poll[chromedp.Void](shown),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const pane = document.getElementById('main-content');
				pane.dispatchEvent(new WheelEvent('wheel', {ctrlKey:true,deltaY:100}));
				const touch = (box,x,y) => new Touch({identifier:1,target:box,clientX:x,clientY:y});
				const code = document.querySelector('pre');
				code.dispatchEvent(new TouchEvent('touchstart', {bubbles:true,touches:[touch(code,220,100)]}));
				code.dispatchEvent(new TouchEvent('touchmove', {bubbles:true,touches:[touch(code,20,100)]}));
				if (!CSS.highlights.has('mdpress-search-current')) throw Error('scrolling code lost the match');
				const finger = touch(pane,0,210);
				pane.dispatchEvent(new TouchEvent('touchstart', {touches:[finger]}));
				pane.dispatchEvent(new TouchEvent('touchmove', {touches:[finger,finger]}));
				if (!CSS.highlights.has('mdpress-search-current')) throw Error('zoom lost the match');
				pane.dispatchEvent(`+event+`);
				pane.scrollTop += 1600;
				pane.style.height = '530px';
			})()`),
			chromedp.Poll[chromedp.Void](`!`+shown+` && document.getElementById('hit').getBoundingClientRect().bottom < 0`,
				chromedp.WithPollingTimeout(2*time.Second)),
		); err != nil {
			t.Fatalf("manual scroll followed by resize should stay away from the match (%s): %v", event, err)
		}
	}
}
