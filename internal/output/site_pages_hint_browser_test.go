package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// The first time the window has room for two pages the header says so, in its
// free space and once ever.
func TestSiteHintsAtTwoPagesOnce(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "原理", Filename: "index.html",
		Content: `<h1>原理</h1>` + strings.Repeat(`<p>分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能，但是会增加写入开销和存储空间。</p>`, 60)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const spots = `[...document.querySelectorAll('.content p, .page-header button, .chapter-location')].filter(el => !el.closest('.pages-hint')).slice(0, 30)
		.map(el => { const box = el.getBoundingClientRect(); return [box.left, box.top, box.width].map(Math.round); }).join(' ')`
	shown := chromedp.Poll[chromedp.Void](`[...document.querySelectorAll('.pages-hint.is-shown')].some(hint => getComputedStyle(hint).opacity === '1')`, chromedp.WithPollingTimeout(6*time.Second))
	gone := chromedp.Poll[chromedp.Void](`!document.querySelector('.pages-hint')`, chromedp.WithPollingTimeout(12*time.Second))
	var narrow, again, inHeader, paged bool
	var before, after string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(900, 900), chromedp.Navigate(srv.URL+"/index.html"), chromedp.Sleep(3*time.Second),
		evalInto(`!!document.querySelector('.pages-hint')`, &narrow),
		chromedp.EmulateViewport(1440, 900), chromedp.Sleep(500*time.Millisecond), evalInto(spots, &before),
		shown, evalInto(spots, &after),
		evalInto(`(() => {
			const box = el => el.getBoundingClientRect(), hint = box(document.querySelector('.pages-hint')), header = box(document.querySelector('.page-header'));
			return hint.top >= header.top && hint.bottom <= header.bottom && hint.right <= box(document.querySelector('.header-search-btn')).left;
		})()`, &inHeader),
		gone, chromedp.Reload(), chromedp.Sleep(3200*time.Millisecond),
		evalInto(`!!document.querySelector('.pages-hint')`, &again),
	); err != nil {
		t.Fatal(err)
	}
	if narrow || again {
		t.Errorf("the hint in a narrow window: %v, a second time: %v", narrow, again)
	}
	if before != after || !inHeader {
		t.Errorf("the hint stays in the header (%v) and moves nothing:\n%s\n%s", inHeader, before, after)
	}
	if err := chromedp.Do(ctx,
		evalInto(`(localStorage.removeItem('mdpress-pages-hint'), true)`, &paged),
		chromedp.Reload(), shown, chromedp.Click(chromedp.CSS(".pages-hint button")),
		chromedp.Poll[chromedp.Void](`document.documentElement.classList.contains('two-pages')`, chromedp.WithPollingTimeout(4*time.Second)),
		gone, evalInto(`localStorage.getItem('mdpress-pages') === '2'`, &paged),
	); err != nil {
		t.Fatal(err)
	}
	if !paged {
		t.Error("the choice is not kept")
	}
}
