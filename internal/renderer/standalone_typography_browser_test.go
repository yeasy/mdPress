package renderer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// Read the same book on a phone and a wide screen, then enlarge its body text.
// Headings and code must scale with the reader, without covering any prose.
func TestStandaloneReadingTypeAndControls(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	content := "<h2>初次使用 Getting started</h2>" +
		"<pre><code>mdpress serve</code></pre>" + strings.Repeat("<p>段落示例。A paragraph of text.</p>", 60)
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
			const measure = p.clientWidth / body;
			const expected = root.lang === 'en' ? 36 : 44;
			if (Math.abs(measure - expected) > 1)
				throw Error(root.lang + ' reading measure in em: ' + measure);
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
	// Render separate books: changing :lang() on an already laid out page
	// is not how the language links switch between editions.
	for _, tc := range []struct {
		lang  string
		width int64
	}{{"en", 1500}, {"zh-CN", 1500}, {"zh-CN", 320}} {
		cfg := newTestConfig()
		cfg.Book.Language = tc.lang
		r, err := NewStandaloneHTMLRenderer(cfg, newTestTheme(t))
		if err != nil {
			t.Fatal(err)
		}
		html, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{{Title: "A", ID: "a", Content: content}}})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "book.html")
		if err := os.WriteFile(path, []byte(html), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(tc.width, 700),
			chromedp.Navigate("file://"+path),
			chromedp.WaitReady(chromedp.CSS(".code-copy-btn")),
			chromedp.Evaluate[chromedp.Void](`if (document.documentElement.lang !== "`+tc.lang+`") throw Error('wrong book language')`),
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
			t.Fatalf("reading %s at %dpx: %v", tc.lang, tc.width, err)
		}
	}
}
