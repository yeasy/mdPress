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

// Return pressed before the results are there, as on a slow connection, opens
// the first one when it comes. It used to be lost.
func TestSearchKeepsAnEarlyReturn(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "第一章", Filename: "one.html", Content: `<h1>第一章</h1><p>开头。</p>`})
	gen.AddChapter(SiteChapter{Title: "第二章", Filename: "two.html", Content: `<h1>第二章</h1><p>远处的向量。</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "search-index") {
			time.Sleep(600 * time.Millisecond)
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1200, 800), chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-bookmark")),
		browsertest.Keys("/"), waitUntil(`!!document.querySelector('.search-inline[open]')`),
		browsertest.Keys("向量"), browsertest.Keys(kb.Enter),
		waitUntil(`location.pathname === '/two.html' && !document.querySelector('.search-inline[open]')`)); err != nil {
		t.Fatal(err)
	}
}
