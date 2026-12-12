package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestReaderLinksRoundTrip(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Types", Filename: "ref/types.html", Content: `<h1>Types</h1><h2 id="note"><a class="header-anchor" href="#note" aria-hidden="true">#</a>Notes for C#</h2><p>Additional context.</p><pre>Sample!</pre>`})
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
	var preview, title, source string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(780, 493),
		chromedp.Navigate(srv.URL+"/guide.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-preview-toggle")),
		evalInto(`(document.querySelector('.reader-preview-toggle').click(),true)`, new(bool)),
		chromedp.WaitVisible(chromedp.CSS(".reader-preview-example")),
		evalInto(`document.querySelector('.reader-preview-popover').innerText`, &preview),
		evalInto(`document.querySelector('.reader-preview-open').firstChild.data`, &title),
		chromedp.Click(chromedp.CSS(".reader-preview-open")),
		chromedp.WaitVisible(chromedp.CSS("#note")),
		// The heading is visible before smooth scrolling finishes. Wait for
		// its scroll margin or the end of the page before aiming the click.
		chromedp.Poll[chromedp.Void](`(() => {
			const note = document.getElementById('note');
			const margin = parseFloat(getComputedStyle(note).scrollMarginTop);
			return Math.abs(note.getBoundingClientRect().top - margin) <= 1 ||
				scrollY + innerHeight >= document.documentElement.scrollHeight - 1;
		})()`),
		chromedp.Click(chromedp.CSS(".reader-backlinks summary")),
		chromedp.WaitVisible(chromedp.CSS(".reader-backlinks details[open] a")),
		chromedp.Click(chromedp.CSS(".reader-backlinks a")),
		chromedp.WaitVisible(chromedp.CSS("#migration")),
		evalInto(`location.hash`, &source)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview, "Additional context.") || !strings.Contains(preview, "Sample!") || source != "#migration" {
		t.Fatalf("preview %q, returned to %q", preview, source)
	}
	if title != "Notes for C#" {
		t.Fatalf("preview title included markup or lost title text: %q", title)
	}
}
