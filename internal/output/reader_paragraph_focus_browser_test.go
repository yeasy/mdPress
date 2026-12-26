package output

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// A paragraph clicked to read or select in takes the focus, and the browser
// would ring it at the next key press. Only the Tab and arrow keys, which move
// the reader to a paragraph, may show where they are.
func TestSiteParagraphFocusRing(t *testing.T) {
	dir := t.TempDir()
	g := NewSiteGenerator(SiteMeta{Title: "Field Guide", Language: "en-US"})
	g.AddChapter(SiteChapter{Title: "First", Filename: "first.html",
		Content: `<h1>First</h1><p id="one">First paragraph.</p><p id="two">Second paragraph.</p><p id="three">Third paragraph.</p>`})
	if err := g.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	const state = `(() => {
		const p = document.activeElement;
		return (p.id || p.tagName) + ' ' + getComputedStyle(p).outlineStyle;
	})()`
	check := func(step, want string, actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		var got string
		if err := chromedp.Do(ctx, append(actions, evalInto(state, &got))...); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", step, got, want)
		}
	}
	const down, up = "\u0301", "\u0304"
	check("click", "two none",
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(srv.URL+"/first.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-selection-tools")),
		chromedp.Click(chromedp.CSS("#two")))
	check("a key after the click", "two none", browsertest.Keys("x"))
	check("copying after the click", "two none", browsertest.Keys("c", chromedp.ModifierCtrl))
	check("arrow down after the click", "two none", browsertest.Keys(down))
	check("a key after that click", "two none", browsertest.Keys("x"))
	check("script focus after a key", "one none", browsertest.Keys("x"),
		chromedp.Evaluate[chromedp.Void](`void document.querySelector('#one').focus()`))
	check("Tab", "two solid",
		chromedp.Evaluate[chromedp.Void](`(() => {
			const before = document.createElement('button');
			document.querySelector('#two').focus();
			document.querySelector('#one').before(before);
			before.focus();
		})()`),
		browsertest.Keys("\t"))
	check("arrow down", "three solid", browsertest.Keys(down))
	check("arrow up", "two solid", browsertest.Keys(up))
	check("a click on the ringed paragraph", "two none", chromedp.Click(chromedp.CSS("#two")))
}
