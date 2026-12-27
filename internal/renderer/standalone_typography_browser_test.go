package renderer

import (
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// Read the same book on a phone and a wide screen, then enlarge its body text.
// Headings and code must scale with the reader, without covering any prose.
func TestStandaloneReadingTypeAndControls(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	path := writeStandalone(t, "<h2>初次使用 Getting started</h2>"+
		"<pre><code>mdpress serve</code></pre>"+strings.Repeat("<p>段落示例。A paragraph of text.</p>", 60))
	const check = `(() => {
		const root = document.documentElement, pane = document.getElementById('main-content');
		const one = selector => pane.querySelector(selector);
		const size = node => parseFloat(getComputedStyle(node).fontSize);
		const p = one('p'), body = size(p), heading = size(one('h2')), title = size(one('.chapter-title'));
		const code = size(one('pre code'));
		if (!pane.style.fontSize && body !== (innerWidth > 768 ? 18 : 17))
			throw Error('wrong screen type size: ' + body);
		if (!(title > heading && heading > body && body >= 16 && code >= .8 * body && code <= body))
			throw Error('title, heading, body, code: ' + [title, heading, body, code]);
		if (parseFloat(getComputedStyle(p).lineHeight) < 1.5 * body) throw Error('crowded lines');
		if (pane.scrollWidth > pane.clientWidth || root.scrollWidth > innerWidth) throw Error('horizontal overflow');
		if (innerWidth > 1400 && !pane.style.fontSize) {
			root.lang = 'en';
			const english = p.clientWidth / body;
			root.lang = 'zh-CN';
			const chinese = p.clientWidth / body;
			if (english < 30 || english > 38 || chinese <= english || chinese > 45)
				throw Error('reading measures in em: ' + [english, chinese]);
		}
		if (pane.style.fontSize && (body !== 24 || !getComputedStyle(p).fontFamily.includes('Georgia')))
			throw Error('reader typeface or size lost');
		const controls = document.querySelectorAll('.toolbar button, .code-copy-btn');
		for (const btn of controls) {
			const rect = btn.getBoundingClientRect();
			if (rect.width < 44 || rect.height < 44 || !btn.getAttribute('aria-label') ||
				Number(getComputedStyle(btn).opacity) === 0) throw Error('unusable control: ' + btn.outerHTML);
		}
	})()`
	for _, width := range []int64{1500, 320} {
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(width, 700),
			chromedp.Navigate("file://"+path),
			chromedp.WaitReady(chromedp.CSS(".code-copy-btn")),
			chromedp.Evaluate[chromedp.Void](check),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const pane = document.getElementById('main-content');
				pane.style.fontSize = '24px';
				pane.style.fontFamily = 'Georgia, serif';
				pane.scrollTop = 620;
			})()`),
			chromedp.WaitVisible(chromedp.CSS("#back-to-top.visible")),
			chromedp.Evaluate[chromedp.Void](check),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const button = document.getElementById('back-to-top'), r = button.getBoundingClientRect();
				if (r.bottom > document.getElementById('main-content').getBoundingClientRect().top)
					throw Error('back-to-top covers text');
				if (!button.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)))
					throw Error('back-to-top cannot be clicked');
			})()`),
			chromedp.Click(chromedp.CSS("#back-to-top")),
			chromedp.Poll[chromedp.Void](`document.querySelector('#main-content').scrollTop === 0`),
		); err != nil {
			t.Fatalf("reading at %dpx: %v", width, err)
		}
	}
}
