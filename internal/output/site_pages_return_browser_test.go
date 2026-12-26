package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// Two pages stay where the reader left them: at the words a search found, and
// at the pages turned to before the reader went to another window.
func TestTwoPagesStayWhereTheReaderIs(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "首页", Filename: "intro.html", Content: "<p>首页。</p>"})
	gen.AddChapter(SiteChapter{Title: "手册", Filename: "guide.html",
		Content: `<h1 id="guide">手册</h1><h2 id="first">概述</h2>` + strings.Repeat("<p>正文。</p>", 60) +
			`<h2 id="second">原理</h2>` + strings.Repeat("<p>正文。</p>", 90) + `<p>数据库索引。</p>` + strings.Repeat("<p>正文。</p>", 60),
		Headings: []SiteNavHeading{{Title: "概述", ID: "first"}, {Title: "原理", ID: "second"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1440, 900), chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`)); err != nil {
		t.Fatal(err)
	}
	runSearch(t, ctx, srv.URL+"/intro.html", "数据库索引")
	const folio = `document.querySelector('.page-folio').textContent`
	var landed, turned, back string
	var found bool
	if err := chromedp.Do(ctx,
		chromedp.Click(chromedp.CSS(".search-result")),
		waitUntil(`document.activeElement.id === 'second' && !!document.querySelector('.search-jump-notice')`),
		evalInto(folio, &landed), chromedp.Sleep(500*time.Millisecond),
		evalInto(`(() => {
			const box = [...CSS.highlights.get('mdpress-search-current')][0].getBoundingClientRect();
			return box.left > 0 && box.right < innerWidth && box.top > 0 && box.bottom < innerHeight;
		})()`, &found),
		browsertest.Keys(kb.Escape), browsertest.Keys(kb.Home), chromedp.Sleep(300*time.Millisecond),
		evalInto(folio, &turned),
		// Going to another window and back.
		chromedp.Evaluate[chromedp.Void](`(() => {
			const at = document.activeElement;
			window.dispatchEvent(new Event('blur'));
			window.dispatchEvent(new Event('focus'));
			at.dispatchEvent(new FocusEvent('focusin', {bubbles: true}));
		})()`),
		chromedp.Sleep(200*time.Millisecond), evalInto(folio, &back)); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Errorf("the words found are not on the pages from %q", landed)
	}
	if turned == landed || back != turned {
		t.Errorf("pages: found on %q, turned to %q, after another window %q", landed, turned, back)
	}
}
