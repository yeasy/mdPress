package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

func TestReaderLinksRoundTrip(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Types", Filename: "ref/types.html", Content: `<h1>Types</h1><h2 id="note">Notes</h2><p>Additional context.</p><pre>Sample!</pre>`})
	gen.AddChapter(SiteChapter{Title: "Guide", Filename: "guide.html", Content: `<h2 id="migration">Migration</h2><p>See <a href="ref/types.html#note">notes</a>.</p><p><a class="glossary-term" href="ref/types.html">Term</a></p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"index.html", "ref/types.html"} {
		page := readSiteFile(t, dir, f)
		if !strings.Contains(page, "Referenced from (1)") || !strings.Contains(page, "guide.html#migration") || !strings.Contains(page, "See notes.") {
			t.Errorf("missing backlink in %s", f)
		}
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	var preview, source string
	if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/guide.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-preview-toggle")),
		evalInto(`document.querySelector('#main-content a[href="ref/types.html#note"]').dispatchEvent(
			new PointerEvent('pointerover', {bubbles: true, pointerType: 'mouse'}))`, new(bool)),
		chromedp.WaitVisible(chromedp.CSS(".reader-preview-example")),
		chromedp.KeyEvent(kb.Escape), chromedp.WaitNotVisible(chromedp.CSS("#reader-preview")),
		evalInto(`(document.querySelector('.reader-preview-toggle').click(),true)`, new(bool)),
		chromedp.WaitVisible(chromedp.CSS(".reader-preview-example")),
		evalInto(`document.querySelector('.reader-preview-popover').innerText`, &preview),
		chromedp.Click(chromedp.CSS(".reader-preview-open")), chromedp.WaitVisible(chromedp.CSS("#note")),
		chromedp.Click(chromedp.CSS(".reader-backlinks summary")),
		chromedp.Click(chromedp.CSS(".reader-backlinks a")), chromedp.WaitVisible(chromedp.CSS("#migration")),
		evalInto(`location.hash`, &source)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview, "Additional context.") || !strings.Contains(preview, "Sample!") || source != "#migration" {
		t.Fatalf("preview %q, returned to %q", preview, source)
	}
}
