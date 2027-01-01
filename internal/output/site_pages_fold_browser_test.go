package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// The pages move at once when the sidebar opens or closes, and are divided
// anew a little later. The fold, the page numbers and the line numbers belong
// to the pages, so they must not wait for that.
func TestFoldMovesWithThePages(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "章", Filename: "index.html", Content: `<h1 id="one">章</h1>` +
		strings.Repeat(`<p>`+strings.Repeat("折痕应当始终在两页的正中。", 12)+`</p>`, 60)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const script = `(async () => {
		const found = [], wait = () => new Promise(done => setTimeout(done, 500)), at = selector => document.querySelector(selector).getBoundingClientRect();
		const check = when => {
			const pages = at('#mdpress-leaves'), fold = at('.page-gutter'), folio = at('.page-folio'), lines = at('.line-numbers');
			const off = (name, by) => { if (Math.abs(by) > 1) found.push(when + ': ' + name + ' is off by ' + by.toFixed(1)); };
			off('the fold', (fold.left + fold.right - pages.left - pages.right) / 2);
			off('the page number', folio.left - pages.left);
			off('the line numbers', lines.left - pages.left);
		};
		if (!document.querySelector('.line-numbers')) document.getElementById('mdpress-line-numbers').click();
		if (!document.documentElement.classList.contains('two-pages')) document.getElementById('mdpress-pages').click();
		await wait();
		if (!document.documentElement.classList.contains('two-pages')) return 'not in two pages';
		check('at first');
		for (const name of ['closing', 'opening']) {
			const before = at('#mdpress-leaves').left;
			document.body.classList.toggle('sidebar-collapsed', name === 'closing');
			check(name);
			if (Math.abs(at('#mdpress-leaves').left - before) < 50) found.push(name + ': the pages did not move');
			await wait();
			check('after ' + name);
		}
		return found.join('; ');
	})()`
	for _, width := range []int64{1280, 1700} {
		var got string
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 900), chromedp.Navigate(srv.URL), chromedp.WaitVisible("#main-content"),
			evalInto(script, &got, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil {
			t.Fatal(err)
		}
		if got != "" {
			t.Errorf("%d wide: %s", width, got)
		}
	}
}
