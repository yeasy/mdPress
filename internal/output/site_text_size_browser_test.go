package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// textSizeBook serves a chapter with some of everything whose size could go its own way.
func textSizeBook(t *testing.T, language, text string) func() string {
	t.Helper()
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: language})
	gen.AddChapter(SiteChapter{Title: "One", Filename: "index.html",
		Content: `<h1 id="one">One</h1><h2 id="two">Two</h2>` + strings.Repeat("<p>"+strings.Repeat(text, 9)+"</p>", 12) +
			`<pre><code>go build ./...</code></pre><table><tbody><tr><td>a</td><td>b</td></tr></tbody></table><p class="caption">1-1</p>` +
			strings.Repeat("<p>"+strings.Repeat(text, 9)+"</p>", 30)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	return func() string {
		srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
		t.Cleanup(srv.Close)
		return srv.URL + "/index.html"
	}
}

// pressTextSize presses Command or Control with a key, as a browser would send
// it, and answers whether the page kept the key from the browser.
const pressTextSize = `window.press = key => {
	const mac = /Mac|iPhone|iPad/.test(navigator.platform);
	return !document.body.dispatchEvent(new KeyboardEvent('keydown', { key: key, metaKey: mac, ctrlKey: !mac, bubbles: true, cancelable: true }));
}; ''`

// A larger text size enlarges all of a chapter's text in proportion and nothing
// else: the column and the controls stay as they are, and so does the place.
func TestSiteTextSizeChangesTheTextAlone(t *testing.T) {
	for language, text := range map[string]string{"zh-CN": "读者可以选择文字的大小，版面保持不变。", "en": "Readers choose how large the text is and the page stays as it was. "} {
		t.Run(language, func(t *testing.T) {
			ctx := newBrowser(t)
			var ready, faults string
			if err := chromedp.Do(ctx, chromedp.EmulateViewport(1440, 900), chromedp.Navigate(textSizeBook(t, language, text)()),
				evalInto(pressTextSize, &ready), evalInto(`(async () => {
				const found = [], px = (at, name) => parseFloat(getComputedStyle(document.querySelector(at))[name]);
				const type = ['h1', 'h2', 'p', 'pre code', 'td', 'p.caption'].map(name => '#main-content ' + name);
				const rest = ['.sidebar .nav-item', '.breadcrumb', '.page-toc-nav a', '.page-nav a'].filter(at => document.querySelector(at));
				const before = type.map(at => px(at, 'fontSize')), around = rest.map(at => px(at, 'fontSize'));
				const width = px('#main-content > p', 'width'), step = px('#main-content > p', 'fontSize');
				scrollTo({ top: 1500, behavior: 'instant' });
				const edge = document.querySelector('.page-header').getBoundingClientRect().bottom;
				const at = [...document.querySelectorAll('#main-content > p')].find(p => p.getBoundingClientRect().bottom > edge);
				const share = () => { const box = at.getBoundingClientRect(); return (edge - box.top) / box.height; }, place = share();
				const check = async (scale, name) => {
					const said = document.querySelector('#reader-status');
					if (!name.includes('menu') && (said.hidden || !said.textContent.endsWith(Math.round(scale * 100) + '%'))) found.push(name + ': the page says ' + said.textContent);
					await new Promise(done => setTimeout(done, 120)); // lines are set again after a change
					if (document.querySelector('.text-size-now').textContent !== Math.round(scale * 100) + '%') found.push(name + ': the menu has ' + document.querySelector('.text-size-now').textContent);
					type.forEach((at, i) => { if (Math.abs(px(at, 'fontSize') / before[i] - scale) > .01) found.push(name + ': ' + at + ' is ' + px(at, 'fontSize') + ', was ' + before[i]); });
					rest.forEach((at, i) => { if (px(at, 'fontSize') !== around[i]) found.push(name + ': ' + at + ' changed'); });
					const now = px('#main-content > p', 'width');
					if (Math.abs(now - width) > step * 1.5) found.push(name + ': the column went from ' + width + ' to ' + now);
					if (Math.abs(share() - place) > .1) found.push(name + ': the place went from ' + place + ' to ' + share());
				};
				if (!press('-')) found.push('- went to the browser');
				await check(.9, 'smaller');
				press('+');
				await check(1, 'back');
				for (const scale of [1.1, 1.2, 1.3, 1.4]) { if (!press('=')) found.push('+ went to the browser'); await check(scale, 'at ' + scale); }
				if (!press('+')) found.push('+ at the end went to the browser');
				await check(1.4, 'at the end');
				if (press('0')) found.push('0 kept from the browser, which has a zoom of its own to reset');
				await check(1, 'reset');
				document.querySelector('.text-size [data-text-step="1"]').click();
				await check(1.1, 'from the menu');
				document.querySelector('.text-size-now').click();
				await check(1, 'reset in the menu');
				return found.join('; ');
			})()`, &faults, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil {
				t.Fatal(err)
			}
			if faults != "" {
				t.Error(faults)
			}
		})
	}
}

// Two pages stay two pages at every size, in a window that has just room for
// them too, and the size holds on the other ports of this computer.
func TestSiteTextSizeKeepsTwoPages(t *testing.T) {
	ctx := newBrowser(t)
	serve := textSizeBook(t, "zh-CN", "读者可以选择文字的大小，版面保持不变。")
	first, second := serve(), serve()
	const paged = `document.documentElement.classList.contains('two-pages')`
	wait := func(want string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](want, chromedp.WithPollingTimeout(5*time.Second))
	}
	var ready, faults, reloaded, elsewhere string
	const size = `document.documentElement.getAttribute('data-text-size') + ' ' + getComputedStyle(document.querySelector('#main-content p')).fontSize + ' ' + document.querySelector('.text-size-now').textContent`
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1440, 900), chromedp.Navigate(first),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('mdpress-pages').click()`), wait(paged),
		evalInto(pressTextSize, &ready), evalInto(`(() => {
			const found = [], two = () => `+paged+`;
			press('-');
			if (!two()) found.push('one page at 90%');
			press('+');
			for (const at of [110, 120, 130, 140]) {
				press('+');
				if (!two()) found.push('one page at ' + at + '%');
				const wide = [...document.querySelectorAll('#main-content > p')].slice(0, 8).filter(p => p.scrollWidth > p.clientWidth + 1);
				if (wide.length) found.push('text runs out of its page at ' + at + '%');
			}
			return found.join('; ');
		})()`, &faults),
		chromedp.Reload(), wait(paged), evalInto(size, &reloaded),
		chromedp.Navigate(second), wait(paged), evalInto(size, &elsewhere)); err != nil {
		t.Fatal(err)
	}
	if faults != "" {
		t.Error(faults)
	}
	for name, got := range map[string]string{"reloaded": reloaded, "on another port": elsewhere} {
		if want := "140 22.4px 140%"; got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}
