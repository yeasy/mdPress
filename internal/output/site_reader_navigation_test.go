package output

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chromedp/chromedp"
)

// The home page and first chapter share annotations. Subsequent SPA swaps must
// update the reader's chapter identity even across directory depths.
func TestSiteReaderFollowsNavigation(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Version: "v2", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Intro", Filename: "intro.html", Content: "<h1>Intro</h1><p>Start here.</p>"})
	gen.AddChapter(SiteChapter{Title: "Install", Filename: "guide/setup.html", Content: "<h1>Install</h1><h2 id='linux'>Linux</h2><p>Read this.</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.StripPrefix("/book", http.FileServer(http.Dir(dir))))
	defer srv.Close()
	var initial, next, small bool
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/book/"),
		chromedp.WaitReady(chromedp.CSS("#reader-bookmark")),
		evalInto(`mdpressReader.chapterId === "intro.html" && mdpressReader.version === "v2" && document.getElementById("reader-ask").hidden`, &initial),
		chromedp.Click(chromedp.CSS(".page-nav a.next")),
		chromedp.WaitReady(chromedp.CSS("#linux")),
		evalInto(`mdpressReader.chapterId === "guide/setup.html" && mdpressReader.chapterNumber === 2 &&
mdpressReader.headingFor(document.querySelector("#linux + p")).url === location.origin + "/book/guide/setup.html#linux"`, &next),
		chromedp.EmulateViewport(390, 800),
		chromedp.Click(chromedp.CSS("#reader-notes")),
		evalInto(`document.querySelector("#reader-panel").getAttribute("aria-modal") === "true" &&
document.getElementById("main-content").inert && document.documentElement.scrollWidth <= window.innerWidth`, &small),
	); err != nil {
		t.Fatal(err)
	}
	if !initial || !next || !small {
		t.Fatalf("reader states: home=%v, nested=%v, mobile=%v", initial, next, small)
	}
}
