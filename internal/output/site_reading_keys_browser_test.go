package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/internal/browsertest"
)

// j, k, d, u, gg and G move the page for a reader whose hands stay on the
// keyboard. They never fire while a key is being typed into a field.
func TestSiteReadingKeys(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Reader", Language: "en-US"})
	gen.AddChapter(SiteChapter{Title: "Chapter", Filename: "chapter.html",
		Content: "<h1>Chapter</h1>" + strings.Repeat("<p>A paragraph of the chapter.</p>", 200)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	at := func(condition string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](`(() => { const y = Math.round(scrollY), h = innerHeight, end = document.documentElement.scrollHeight - h; return ` + condition + `; })()`)
	}
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1200, 800),
		chromedp.Navigate(srv.URL+"/chapter.html"),
		chromedp.WaitReady(chromedp.CSS(".content h1")),
		// Three quick presses add up to three steps.
		browsertest.Keys("jjj"), at(`y === 216`),
		browsertest.Keys("k"), at(`y === 144`),
		browsertest.Keys("d"), at(`y === 144 + h / 2`),
		browsertest.Keys("u"), at(`y === 144`),
		browsertest.Keys("G"), at(`y >= end - 1`),
		browsertest.Keys("gg"), at(`y === 0`),
		// A lone g waits for its pair, and a key typed in a field is text.
		browsertest.Keys("g"), browsertest.Keys("j"), at(`y === 72`),
		chromedp.Click(chromedp.CSS(".header-search-btn")),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.search-input')`),
		browsertest.Keys("jG"),
		chromedp.Poll[chromedp.Void](`document.querySelector('.search-input').value === 'jG' && Math.round(scrollY) === 72`),
	); err != nil {
		state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify({y: scrollY, h: innerHeight, end: document.documentElement.scrollHeight - innerHeight})`))
		t.Fatalf("%v (state %s)", err, state)
	}
}
