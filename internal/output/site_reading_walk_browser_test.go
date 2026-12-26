package output

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// TestReadingWalk does what a reader does in a book of real shape, and looks
// for what would make them stop: a page that moves, a frame around the text, a
// control that closes too soon.
func TestReadingWalk(t *testing.T) {
	picture := `<img alt="图" src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(encodedPNG(t, 900, 300)) + `">`
	long := "第二章：一个很长的标题：为什么手机的顶栏放不下它也不该把按钮挤出去"
	paragraphs := strings.Repeat("<p>检索是一段正文，说明怎样检索。</p>", 30)
	dir, cover := t.TempDir(), filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(cover, encodedPNG(t, 64, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN", CoverFile: cover})
	gen.AddChapter(SiteChapter{Title: "第一章", Filename: "a/one.html", Content: `<h1 id="one">第一章</h1>` + picture + paragraphs})
	// The ninth block, where the first screens end, is a table.
	gen.AddChapter(SiteChapter{Title: long, Filename: "b/two.html", Headings: []SiteNavHeading{{Title: "小节", ID: "s"}, {Title: "远处的向量", ID: "far"}}, Content: `<h1 id="two">` + long + `</h1>` +
		strings.Repeat("<p>短。</p>", 4) + strings.Repeat("<table><tr><td>一</td></tr></table>", 6) + `<h2 id="s">小节</h2>` + strings.Repeat(paragraphs, 5) +
		`<h2 id="far">远处的向量</h2>` + paragraphs})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	check := func(step, script string, actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		var got string
		if err := chromedp.Do(ctx, append(actions, evalInto(script, &got))...); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if got != "" {
			t.Errorf("%s: %s", step, got)
		}
	}
	at := func(path string, width int64) []chromedp.Action[chromedp.Void] {
		return []chromedp.Action[chromedp.Void]{
			chromedp.EmulateViewport(width, 800), chromedp.Navigate(srv.URL + path),
			waitUntil(`document.readyState === 'complete' && !!document.querySelector('.reader-bookmark')`),
			// Where the font draws characters wider than 1em the page widens its
			// column right before it is first drawn.
			waitUntil(`(ruler => ruler.getBoundingClientRect().width > 48 * parseFloat(getComputedStyle(ruler).fontSize) + 0.5)(document.querySelector('.prose-ruler')) === !!document.documentElement.style.getPropertyValue('--reader-character')`),
		}
	}
	const noRing = `(() => {
		const el = document.activeElement, ring = getComputedStyle(el);
		return ring.outlineStyle === 'none' ? '' : 'a frame around ' + el.tagName + '.' + el.className;
	})()`

	check("phone, picture", `document.documentElement.scrollWidth > 375 ? 'the page is ' + document.documentElement.scrollWidth + 'px wide' : ''`, at("/a/one.html", 375)...)
	check("phone, long title", `(() => {
		const last = document.querySelector('.header-more-btn').getBoundingClientRect().right;
		return document.documentElement.scrollWidth > 375 || last > 375 ? 'the last button ends at ' + last : '';
	})()`, at("/b/two.html", 375)...)

	check("a picture alone", `(() => {
		const box = document.querySelector('.content > img').getBoundingClientRect(), text = document.querySelector('.content > p').getBoundingClientRect();
		return Math.abs(box.left + box.width / 2 - text.left - text.width / 2) > 1 || box.left < text.left - 1 ? 'it stands at ' + box.left + ', the text at ' + text.left : '';
	})()`, at("/a/one.html", 1440)...)
	check("next chapter", `(() => {
		const icon = document.querySelector('link[rel~="icon"]');
		if (!window.stays) return 'the whole page was loaded again';
		if (!icon.href.startsWith(location.origin + '/assets/')) return 'the icon is now ' + icon.href;
		const left = document.querySelector('.content > p').getBoundingClientRect().left;
		return left === window.stays ? '' : 'the column went from ' + window.stays + ' to ' + left;
	})()`,
		chromedp.Evaluate[chromedp.Void](`void (window.stays = document.querySelector('.content > p').getBoundingClientRect().left)`),
		chromedp.Click(chromedp.CSS(".page-nav .next")), waitUntil(`location.pathname === '/b/two.html' && !!document.querySelector('#two')`))
	check("Escape", `document.body.classList.contains('sidebar-collapsed') ? 'the contents went away' : ''`, browsertest.Keys(kb.Escape))
	check("text size", `document.querySelector('.header-more-menu').hidden ? 'the menu closed after one step' : ''`,
		chromedp.Click(chromedp.CSS(".header-more-btn")), chromedp.Click(chromedp.CSS(`[data-text-step="1"]`)))
	check("menu closed with Escape", noRing, browsertest.Keys(kb.Escape), browsertest.Keys("x"))
	check("recent pages", `(() => {
		const title = document.querySelector('.search-inline .search-result .search-result-title').textContent;
		return /^#/.test(title) ? 'listed as ' + title : '';
	})()`,
		browsertest.Keys("/"), waitUntil(`!!document.querySelector('.search-inline[open] .search-result')`))
	check("found from the keyboard", noRing, browsertest.Keys("检索"),
		waitUntil(`document.querySelectorAll('.search-inline mark').length > 0`), browsertest.Keys(kb.Enter),
		waitUntil(`!document.querySelector('.search-inline[open]') && !!document.querySelector('.search-jump-notice')`), browsertest.Keys("x"))
	// The section found is five screens and more away. It is gone to in one step.
	check("a section far down", `window.steps.length > 1 ? 'the page went by in ' + window.steps.length + ' steps: ' + window.steps : ''`,
		browsertest.Keys(kb.Escape), // The search before may still be gliding to its match.
		chromedp.Evaluate[chromedp.Void](`(() => {
			window.scrollTo({top: 0, behavior: 'instant'});
			window.steps = [];
			setTimeout(() => addEventListener('scroll', () => { if (steps.at(-1) !== scrollY) steps.push(scrollY); }), 100);
		})()`),
		chromedp.Sleep(200*time.Millisecond), browsertest.Keys("/"), waitUntil(`!!document.querySelector('.search-inline[open]')`), browsertest.Keys("远处的向量"),
		waitUntil(`[...document.querySelectorAll('.search-inline .search-result')].some(r => r.textContent.includes('远处的向量'))`), browsertest.Keys(kb.Enter),
		waitUntil(`location.hash === '#far' && !!document.querySelector('.search-jump-notice')`), chromedp.Sleep(700*time.Millisecond))
	check("Tab", `getComputedStyle(document.activeElement).outlineStyle === 'none' ? 'no ring on ' + document.activeElement.className : ''`, browsertest.Keys(kb.Tab))
}
