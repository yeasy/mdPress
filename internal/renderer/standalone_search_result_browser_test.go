package renderer

import (
	"strconv"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// The forty characters before a match can fill both lines of a clamped
// excerpt on a phone. Check every painted fragment of the matched words.
func TestStandaloneSearchShowsWholeMatchOnPhone(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	const identifier = "ChangeNotificationRegistrationIdentifier"
	const title = "如何在多语言书籍中设置章节的标题层次与搜索索引以便在不同设备上阅读时保持一致的行距与留白"
	path := writeStandalone(t,
		`<h2 id="spacing">段落和行距</h2><p>`+strings.Repeat("文字需要留白，", 8)+
			`相邻两行应当容易分辨。</p>`+
			`<h2 id="`+title+`">`+title+`</h2><p>`+strings.Repeat("汉字", 20)+`<code>`+identifier+`</code> here.</p>`+
			`<h2 id="how-to-run-commands-from-the-terminal-in-your-project">Running commands from the terminal</h2>`+
			`<p>After opening a terminal in the project directory, use the <strong>command</strong> <em>line</em> to build the example.</p>`)

	const check = `(() => {
		const list = document.getElementById('search-results-list');
		const excerpt = list.querySelector('.search-result-excerpt');
		const mark = excerpt?.querySelector('mark');
		if (!mark || mark.textContent !== document.getElementById('search-input').value) return 'missing match';
		if (list.scrollWidth > list.clientWidth) return 'results scroll sideways';
		const bounds = excerpt.getBoundingClientRect(), view = list.getBoundingClientRect();
		const parts = [...mark.getClientRects()];
		if (!parts.length) return 'empty match';
		for (const r of parts) {
			if (!r.width || !r.height || r.left < bounds.left - 1 || r.right > bounds.right + 1 ||
				r.top < Math.max(bounds.top, view.top) - 1 || r.bottom > Math.min(bounds.bottom, view.bottom) + 1 ||
				document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2) !== mark) {
				return 'clipped match at ' + JSON.stringify(r) + ' in ' + JSON.stringify(bounds);
			}
		}
		return '';
	})()`
	for _, tc := range []struct {
		query         string
		width, height int64
	}{
		{"相邻两行", 320, 568}, {identifier, 320, 568}, {"command line", 320, 568},
		{identifier, 568, 320},
	} {
		query := tc.query
		var results, problem string
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(tc.width, tc.height),
			chromedp.Navigate("file://"+path),
			chromedp.WaitReady(chromedp.CSS("#search-input")),
			evalInto(strings.Replace(standaloneSearchProbeJS, "%s", strconv.Quote(query), 1), &results, chromedp.EvalAwaitPromise),
			evalInto(check, &problem),
		); err != nil {
			t.Fatalf("search for %q: %v", query, err)
		}
		if problem != "" {
			t.Errorf("search for %q at %dx%d: %s (%s)", query, tc.width, tc.height, problem, results)
		}
	}
}

// Two excerpts starting the same way can be many screens apart. Each row
// should identify one occurrence and lead to that exact range.
func TestStandaloneSearchDistinguishesSimilarPassages(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	const prefix = "Before you publish this chapter, check the "
	path := writeStandalone(t, `<h2 id="steps">Steps</h2><p>`+prefix+`index in print.</p>`+
		`<div style="height:1800px"></div><p id="second">`+prefix+`index on the web. See index.</p>`)
	var results string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(390, 640), chromedp.Navigate("file://"+path),
		chromedp.WaitReady(chromedp.CSS("#search-input")),
		evalInto(strings.Replace(standaloneSearchProbeJS, "%s", `"index"`, 1), &results, chromedp.EvalAwaitPromise),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const rows = document.querySelectorAll('.search-result');
			if (rows.length !== 3 || [...rows].some(row => row.querySelectorAll('mark').length !== 1))
				throw Error('expected one result per occurrence');
			rows[2].click();
		})()`),
		chromedp.Poll[chromedp.Void](`(() => {
			const hit = CSS.highlights.get('mdpress-search-current')?.values().next().value;
			if (!hit || !document.getElementById('second').contains(hit.startContainer)) return false;
			const rect = hit.getBoundingClientRect();
			return hit.startOffset === hit.startContainer.data.lastIndexOf('index') &&
				rect.top >= document.getElementById('main-content').getBoundingClientRect().top && rect.bottom <= innerHeight;
		})()`),
	); err != nil {
		t.Fatalf("select last occurrence: %v (%s)", err, results)
	}
}
