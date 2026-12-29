package output

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// readerScript is what a reader does and sees on a page.
const readerScript = `(() => {
	const root = document.documentElement;
	const press = (group, name) => document.querySelector(group + ' button[' + name + ']').click();
	const mouse = (type, x, on) => on.dispatchEvent(new MouseEvent(type, { clientX: x, bubbles: true, cancelable: true }));
	const handle = document.querySelector('.sidebar-resize-handle');
	const active = group => document.querySelector(group + ' .active');
	window.reader = {
		theme: name => press('.theme-toggle', 'data-theme="' + name + '"'),
		spacing: name => press('.spacing-toggle', 'data-spacing="' + name + '"'),
		size: step => press('.text-size', 'data-text-step="' + step + '"'),
		lines: () => document.getElementById('mdpress-line-numbers').click(),
		pages: () => document.getElementById('mdpress-pages').click(),
		widen: by => {
			const from = document.querySelector('.sidebar').getBoundingClientRect().width;
			mouse('mousedown', from, handle); mouse('mousemove', from + by, document); mouse('mouseup', from + by, document);
		},
		narrow: () => mouse('dblclick', 0, handle),
		// Coming back to a tab or a window.
		back: async () => { dispatchEvent(new Event('focus')); await reader.wait(400); },
		look: () => {
			const theme = active('.theme-toggle').dataset.theme, spacing = active('.spacing-toggle').dataset.spacing;
			const faults = [];
			if (theme !== 'system' && (root.getAttribute('data-theme') || 'light') !== theme) faults.push('not in its theme');
			if ((root.getAttribute('data-spacing') || 'standard') !== spacing) faults.push('not in its spacing');
			if ((root.getAttribute('data-text-size') || '100') + '%' !== document.querySelector('.text-size-now').textContent) faults.push('not in its size');
			return [theme, spacing, document.querySelector('.text-size-now').textContent,
				Math.round(document.querySelector('.sidebar').getBoundingClientRect().width),
				root.classList.contains('two-pages') ? 'two pages' : 'one page', ...(document.querySelector('.line-numbers span') ? ['numbered'] : []), ...faults].join(', ');
		},
		// The passage at the top of the window, and how much of it has gone by.
		place: () => {
			const edge = document.querySelector('.page-header').getBoundingClientRect().bottom;
			const all = [...document.querySelectorAll('#main-content > p')], at = all.find(p => p.getBoundingClientRect().bottom > edge);
			const box = at.getBoundingClientRect();
			return all.indexOf(at) + (edge - box.top) / box.height;
		},
		wait: ms => new Promise(done => setTimeout(done, ms)),
	};
	return '';
})()`

// Every book previewed on this computer has a port of its own. How its reader
// likes to read holds for all of them, those that are open already included.
func TestSiteSharesChoicesBetweenLocalPorts(t *testing.T) {
	browser := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "原理", Filename: "index.html", Content: `<h1>原理</h1>` +
		strings.Repeat(`<p>`+strings.Repeat(`分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能。`, 6)+`</p>`, 60)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	do := func(tab context.Context, script string) string {
		t.Helper()
		var got string
		if err := chromedp.Do(tab, evalInto(`(async () => { `+script+` })()`, &got,
			func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil {
			t.Fatal(err)
		}
		return got
	}
	// open serves the book on another port, in a tab of its own.
	open := func() context.Context {
		t.Helper()
		srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
		t.Cleanup(srv.Close)
		tab, closeTab := chromedp.NewContext(browser)
		t.Cleanup(closeTab)
		var ready string
		if err := chromedp.Do(tab, chromedp.EmulateViewport(1440, 900), chromedp.Navigate(srv.URL+"/index.html"),
			evalInto(readerScript, &ready)); err != nil {
			t.Fatal(err)
		}
		return tab
	}
	want := func(name string, tab context.Context, script, look string) {
		t.Helper()
		if got := do(tab, script+`; return reader.look()`); got != look {
			t.Errorf("%s: got %q, want %q", name, got, look)
		}
	}

	if err := chromedp.Do(browser, chromedp.Navigate("about:blank")); err != nil {
		t.Fatal(err)
	}
	const usual, chosen = "system, standard, 100%, 280, one page", "dark, relaxed, 120%, 360, one page"
	one, two := open(), open()
	want("a new reader", two, `await reader.back()`, usual)
	want("choices in one book", one, `reader.theme('dark'); reader.spacing('relaxed'); reader.size(1); reader.size(1); reader.widen(80)`, chosen)
	want("the other book before it is returned to", two, ``, usual)

	// The words being read stay where they are.
	if got := do(two, `scrollTo({ top: 3000, behavior: 'instant' }); await reader.wait(150);
		const before = reader.place(); await reader.back(); await reader.wait(200);
		return Math.abs(reader.place() - before) < .1 ? '' : 'from ' + before + ' to ' + reader.place()`); got != "" {
		t.Errorf("the place went %s", got)
	}
	want("the other book, returned to", two, ``, chosen)
	three := open()
	want("a book opened later", three, ``, chosen)

	// A click that brings the window to the front meets the text where it was.
	want("a choice before a click", one, `reader.size(1)`, "dark, relaxed, 130%, 360, one page")
	want("during the click", two, `dispatchEvent(new Event('focus')); dispatchEvent(new Event('pointerdown')); await reader.wait(400)`, chosen)
	want("after the click", two, `dispatchEvent(new Event('pointerup')); await reader.wait(1000)`, "dark, relaxed, 130%, 360, one page")
	want("back again", one, `reader.size(-1)`, chosen)
	want("back again in the other book", two, `await reader.back()`, chosen)

	// What is being written is not disturbed. The choice is taken over after it.
	want("one more choice", one, `reader.theme('warm'); reader.size(-1)`, "warm, relaxed, 110%, 360, one page")
	want("while writing", two, `const field = document.createElement('textarea'); document.querySelector('#main-content').append(field);
		field.focus(); await reader.back(); await reader.wait(1200)`, chosen)
	want("after writing", two, `document.activeElement.blur(); await reader.wait(1300)`, "warm, relaxed, 110%, 360, one page")

	want("two pages", three, `await reader.back(); reader.pages()`, "warm, relaxed, 110%, 360, two pages")
	want("two pages in an open book", two, `await reader.back()`, "warm, relaxed, 110%, 360, two pages")

	want("line numbers", three, `reader.lines()`, "warm, relaxed, 110%, 360, two pages, numbered")
	want("line numbers in an open book", two, `await reader.back()`, "warm, relaxed, 110%, 360, two pages, numbered")

	// The usual state is a choice as well.
	want("back to the usual", three, `reader.lines(); reader.pages(); reader.theme('system'); reader.spacing('standard'); reader.size(0); reader.narrow()`, usual)
	want("the usual in an open book", two, `await reader.back()`, usual)
	if err := chromedp.Do(one, chromedp.Reload(), evalInto(readerScript, new(string))); err != nil {
		t.Fatal(err)
	}
	want("the usual in a book opened again", one, ``, usual)
}

// A choice kept before there were cookies for it is not lost.
func TestSiteSharesAnEarlierChoice(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book"})
	gen.AddChapter(SiteChapter{Title: "One", Filename: "index.html", Content: `<h1>One</h1><p>Text.</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	var ports [2]string
	for i := range ports {
		srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
		defer srv.Close()
		ports[i] = srv.URL
	}
	var look, lost string
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1440, 900), chromedp.Navigate(ports[0]+"/index.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-theme', 'dark'); localStorage.setItem('mdpress-spacing', 'compact'); localStorage.setItem('mdpress-sidebar-width:/', '320')`),
		chromedp.Reload(), chromedp.Navigate(ports[1]+"/index.html"),
		evalInto(readerScript, new(string)), evalInto(`reader.look()`, &look),
		// The page for a wrong address may be the first of a book to be opened.
		chromedp.Evaluate[chromedp.Void](`localStorage.clear()`), chromedp.Navigate(ports[1]+"/404.html"),
		evalInto(`document.documentElement.getAttribute('data-theme') || ''`, &lost)); err != nil {
		t.Fatal(err)
	}
	if want := "dark, compact, 100%, 320, one page"; look != want {
		t.Errorf("got %q, want %q", look, want)
	}
	if lost != "dark" {
		t.Errorf("the 404 page is in theme %q", lost)
	}
}
