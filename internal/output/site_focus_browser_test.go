package output

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/yeasy/mdpress/internal/browsertest"
)

// Focus reading leaves the text alone on the screen. The words being read stay
// where they are, the toolbar comes when it is asked for, and Escape first
// closes what is in front.
func TestSiteFocusReading(t *testing.T) {
	t.Parallel()
	browser := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	text := strings.Repeat(`<h2>小节</h2><p>`+strings.Repeat(`分布式系统需要在一致性与可用性之间权衡，索引能提升查询性能。`, 6)+`</p>`, 24)
	gen.AddChapter(SiteChapter{Title: "原理", Filename: "index.html", Content: `<h1>原理</h1>` + text})
	gen.AddChapter(SiteChapter{Title: "实践", Filename: "two.html", Content: `<h1>实践</h1>` + text})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)

	do := func(ctx context.Context, name string, steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			var state string
			_ = chromedp.Do(ctx, evalInto(`[document.documentElement.className, !!document.fullscreenElement, scrollY, innerWidth, document.querySelector('.page-header').getBoundingClientRect().bottom, document.activeElement.className].join()`, &state))
			t.Fatalf("%s: %v (%s)", name, err, state)
		}
	}
	poll := func(expression string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](expression, chromedp.WithPollingTimeout(5*time.Second))
	}
	run := chromedp.Evaluate[chromedp.Void]
	helpers := run(`window.root = document.documentElement;
		// A browser without a screen refuses to fill it.
		let full = null;
		const fill = async el => { await 0; full = el; document.dispatchEvent(new Event('fullscreenchange')); };
		Object.defineProperty(document, 'fullscreenElement', { get: () => full });
		root.requestFullscreen = () => fill(root);
		document.exitFullscreen = () => fill(null);
		window.on = () => root.classList.contains('focus-reading');
		window.edge = () => document.querySelector('.page-header').getBoundingClientRect().bottom;
		window.still = () => { // Wait for the header to come to rest.
			const now = edge(), same = window.was === now;
			window.was = now;
			return same;
		};
		window.scroll = top => scrollTo({top, behavior: 'instant'});
		window.calm = () => { // Lines set anew above change how far the page is scrolled, not what is seen.
			const now = scrollY + '/' + root.scrollHeight;
			if (window.place !== now) { window.place = now; window.since = performance.now(); }
			return scrollY > 0 && performance.now() - since > 200;
		};
		window.pick = () => { window.words = [...document.querySelectorAll('#main-content p')].find(p => p.getBoundingClientRect().top > 80); window.from = words.getBoundingClientRect().top; };
		window.moved = () => Math.abs(words.getBoundingClientRect().top - from);
		window.must = (ok, what) => { if (!ok) throw Error(what); };`)
	loaded := poll(`document.readyState === 'complete' && !!document.getElementById('mdpress-focus') && !!window.mdpressReader`)
	hidden, shown := poll(`on() && edge() <= 0 && still()`), poll(`on() && edge() > 30 && still()`)
	pointer := func(x, y float64) chromedp.Action[chromedp.Void] {
		return chromedp.MouseEvent(chromedp.MouseMoved, x, y)
	}

	do(browser, "open", chromedp.EmulateViewport(1440, 900), chromedp.Navigate(srv.URL+"/index.html"), loaded, helpers,
		run(`must(edge() > 30 && getComputedStyle(document.getElementById('mdpress-focus-leave')).display === 'none', 'the page opens in focus reading'); scroll(900)`),
		poll(`calm()`), run(`pick()`))
	do(browser, "enter", browsertest.Keys("f"), hidden, poll(`document.fullscreenElement === root`),
		run(`must(moved() < 2, 'the words moved by ' + moved());
			must(getComputedStyle(document.querySelector('.sidebar')).visibility === 'hidden' && document.querySelector('.sidebar').inert, 'the contents are still there');
			must(!document.querySelector('.main-body > .page-toc').getClientRects().length, 'the outline is still there');
			must(document.getElementById('mdpress-focus').getAttribute('aria-pressed') === 'true', 'the menu does not tell');
			const box = words.getBoundingClientRect();
			must(Math.abs(box.left + box.right - innerWidth) < 20, 'the text is not in the middle')`))
	do(browser, "toolbar", pointer(700, 400), pointer(700, 4), shown,
		run(`must(moved() < 2, 'the toolbar moves the words')`),
		chromedp.Click(`.header-more-btn`), poll(`!document.querySelector('.header-more-menu').hidden`),
		pointer(1100, 500), chromedp.Sleep(200*time.Millisecond), run(`must(edge() > 30, 'the toolbar left an open menu')`),
		browsertest.Keys(kb.Escape), poll(`document.querySelector('.header-more-menu').hidden`), run(`must(on(), 'closing the menu ended the mode')`),
		pointer(700, 500), hidden)
	do(browser, "search", browsertest.Keys("/"), poll(`!!document.querySelector('.search-inline[open]')`), browsertest.Keys("f"),
		run(`must(on(), 'a letter of the search ended the mode')`),
		browsertest.Keys(kb.Escape), poll(`!document.querySelector('.search-inline[open]')`), run(`must(on(), 'closing the search ended the mode')`))
	do(browser, "keyboard", run(`document.querySelector('.skip-link').focus()`), browsertest.Keys(kb.Tab), run(`document.querySelector('.header-search-btn').focus()`), shown,
		run(`document.activeElement.blur()`), pointer(700, 520), chromedp.MouseClickXY(20, 520), pointer(700, 540), hidden)
	do(browser, "next chapter", browsertest.Keys(kb.ArrowRight), poll(`location.pathname.endsWith('/two.html') && document.querySelector('#main-content h1').textContent.includes('实践')`), hidden,
		run(`must(document.fullscreenElement === root, 'turning to the next chapter left the full screen')`))
	do(browser, "leave", run(`scroll(700)`), poll(`calm()`), run(`pick()`), browsertest.Keys(kb.Escape), poll(`!on() && !document.fullscreenElement && edge() > 30`),
		run(`must(moved() < 2, 'leaving moved the words'); must(!document.querySelector('.sidebar').inert, 'the contents cannot be used')`))
	// Loaded anew, the page stays as it was, but only the reader can fill the screen.
	do(browser, "reload", browsertest.Keys("f"), hidden, chromedp.Reload(), loaded, helpers, hidden,
		run(`must(document.querySelector('.sidebar').inert, 'the hidden contents can be reached')`), browsertest.Keys("f"), poll(`!on()`),
		chromedp.Reload(), loaded, helpers, run(`must(!on(), 'the mode came back')`))
	// The browser's own way out ends the mode as well.
	do(browser, "browser exit", browsertest.Keys("f"), poll(`document.fullscreenElement === root`), run(`void document.exitFullscreen()`), poll(`!on()`))

	// Two pages take the room of the header, and give it back to the panel.
	do(browser, "two pages", run(`document.getElementById('mdpress-pages').click()`), poll(`mdpress.pages.active`),
		run(`window.tall = () => parseFloat(getComputedStyle(document.getElementById('mdpress-leaves')).getPropertyValue('--page-tall')); window.before = tall()`),
		browsertest.Keys("f"), hidden, poll(`tall() > before`),
		run(`window.taller = tall()`), pointer(700, 4), shown, run(`must(tall() === taller, 'the toolbar divides the pages anew')`),
		chromedp.Click(`#reader-notes`), poll(`!document.getElementById('reader-panel').hidden`), poll(`tall() === before`),
		pointer(500, 500), chromedp.Sleep(200*time.Millisecond), run(`must(edge() > 30, 'the toolbar left the open notes')`),
		browsertest.Keys(kb.Escape), poll(`document.getElementById('reader-panel').hidden`), hidden, poll(`tall() === taller`),
		browsertest.Keys(kb.Escape), poll(`!on() && tall() === before`))
}

func TestSiteFocusReadingByTouch(t *testing.T) {
	t.Parallel()
	browser := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "One", Filename: "index.html", Content: `<h1>One</h1>` + strings.Repeat(`<p>`+strings.Repeat(`Some words to read. `, 12)+`</p>`, 30)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	tap := func(selector string) chromedp.Action[chromedp.Void] {
		return func(ctx context.Context, target *chromedp.Target) (chromedp.Void, error) {
			box, err := chromedp.Evaluate[[]float64](`(() => { const box = [...document.querySelectorAll('`+selector+`')].find(el => el.getBoundingClientRect().top > 0).getBoundingClientRect();
				return [box.left + box.width / 2, box.top + Math.min(box.height / 2, 12)]; })()`)(ctx, target)
			if err != nil {
				return chromedp.Void{}, err
			}
			// Chrome without a screen gives no click for a synthesized tap gesture on Linux.
			for _, touch := range []input.DispatchTouchEventParams{
				{Type: input.DispatchTouchEventTypeTouchStart, TouchPoints: []*input.TouchPoint{{X: box[0], Y: box[1]}}},
				{Type: input.DispatchTouchEventTypeTouchEnd, TouchPoints: []*input.TouchPoint{}},
			} {
				if _, err := cdp.Call(ctx, target, input.DispatchTouchEvent, touch); err != nil {
					return chromedp.Void{}, err
				}
			}
			return chromedp.Void{}, nil
		}
	}
	poll := func(expression string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](expression, chromedp.WithPollingTimeout(5*time.Second))
	}
	edge := `document.querySelector('.page-header').getBoundingClientRect().bottom`
	mode := `document.documentElement.classList.contains('focus-reading')`
	steps := []struct {
		name string
		do   []chromedp.Action[chromedp.Void]
	}{
		{"open", []chromedp.Action[chromedp.Void]{chromedp.EmulateViewport(390, 844, chromedp.EmulateMobile, chromedp.EmulateTouch), chromedp.Navigate(srv.URL + "/index.html"),
			poll(`document.readyState === 'complete' && !!window.mdpressReader`),
			// As on an iPhone, where a page cannot have the full screen.
			chromedp.Evaluate[chromedp.Void](`document.documentElement.requestFullscreen = undefined; scrollTo(0, 600)`), poll(`scrollY === 600`)}},
		{"enter", []chromedp.Action[chromedp.Void]{tap(".header-more-btn"), poll(`!document.querySelector('.header-more-menu').hidden`), tap("#mdpress-focus"), poll(mode + ` && ` + edge + ` <= 0`)}},
		{"tap for the toolbar", []chromedp.Action[chromedp.Void]{tap("#main-content p"), poll(edge + ` > 30`)}},
		{"tap again", []chromedp.Action[chromedp.Void]{tap("#main-content p"), poll(edge + ` <= 0`)}},
		{"top of the page", []chromedp.Action[chromedp.Void]{chromedp.Evaluate[chromedp.Void](`scrollTo(0, 0)`), poll(edge + ` > 30`),
			chromedp.Evaluate[chromedp.Void](`scrollTo(0, 300)`), poll(edge + ` <= 0`)}},
		{"leave", []chromedp.Action[chromedp.Void]{tap("#main-content p"), poll(`document.querySelector('.page-header').getBoundingClientRect().top === 0`), tap("#mdpress-focus-leave"), poll(`!` + mode)}},
	}
	for _, step := range steps {
		if err := chromedp.Do(browser, step.do...); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
	}
}
