package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// The page's script names the language of a code block and, on a touch screen,
// puts a button after each link. The text must not move when it does, and a
// button stays on the line of its link, also at the end of a paragraph.
func TestFirstScreenKeepsItsPlaceOnTouch(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "zh-CN"})
	links := strings.Repeat(`<a href="two.html">linked chapter</a> and `, 9)
	gen.AddChapter(SiteChapter{Title: "One", Filename: "one.html", Content: `<h1 id="one">One</h1><p id="links">` + links + `more.</p>` +
		`<pre data-lang="sh"><code>ls</code></pre><p id="after">After the code.</p>` +
		`<p id="phrases">本章先介绍版本号的含义、依赖版本的选择，以及如何用锁文件固定选定的版本，再讨论哪些服务应该一起发布，最后说明站点之间的差异应当写在哪里、由谁来维护，以及怎样在上线之前逐项核对，见<a href="two.html">版本</a></p>`})
	gen.AddChapter(SiteChapter{Title: "Two", Filename: "two.html", Content: `<h1 id="two">Two</h1><p>Text.</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".js") {
			time.Sleep(200 * time.Millisecond) // The page shows first.
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx := newBrowser(t)
	// Where the lines end differs with the letters of a system: at some widths
	// one ends right after a link.
	for _, width := range []int64{390, 449, 495, 541, 600, 656, 702, 768, 820} {
		var before, after, alone string
		const place = `['links', 'after'].map(id => { const box = document.getElementById(id).getBoundingClientRect(); return Math.round(box.top) + '+' + Math.round(box.height); }).join()`
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 900, chromedp.EmulateMobile, chromedp.EmulateTouch),
			chromedp.Navigate(srv.URL+"/one.html"), waitUntil(`!!document.querySelector('#phrases .reader-preview-toggle')`), chromedp.Sleep(200*time.Millisecond),
			evalInto(place, &after),
			evalInto(`[...document.querySelectorAll('.content .reader-preview-toggle')].filter(button => {
				const link = [...button.previousElementSibling.getClientRects()].pop();
				return button.getBoundingClientRect().top > link.bottom;
			}).map(button => button.parentElement.id).join()`, &alone),
			// The page as it was before the script.
			chromedp.Evaluate[chromedp.Void](`(async () => {
				const page = new DOMParser().parseFromString(await (await fetch(location.href)).text(), 'text/html');
				document.querySelector('.content').replaceWith(page.querySelector('.content'));
				document.documentElement.setAttribute('data-previews-wait', '');
			})()`, chromedp.EvalAwaitPromise),
			evalInto(place, &before)); err != nil {
			t.Fatal(err)
		}
		if before != after {
			t.Errorf("%dpx: the text is at %s before the script and at %s after", width, before, after)
		}
		if alone != "" {
			t.Errorf("%dpx: a button has a line to itself in %s", width, alone)
		}
	}
}
