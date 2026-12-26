package output

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// A click on a picture shows it as large as the window allows, the next click
// brings that spot closer, and the page behind stays where it was.
func TestSitePictureOpensOnItsOwn(t *testing.T) {
	drawing := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" width="400" height="200" viewBox="0 0 400 200"><rect width="400" height="200" fill="#28c"/></svg>`))
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "One", Filename: "index.html", Content: `<h1 id="one">One</h1><div style="height:900px"></div>` +
		`<p><img id="art" src="` + drawing + `" alt="一张图"></p>` +
		`<p><a href="#one"><img id="linked" src="` + drawing + `" alt=""></a></p>` +
		`<p><img id="photo" src="data:image/png;base64,` + onePixelPNG + `" alt="" width="100" height="100"></p><div style="height:1200px"></div>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	ctx := newBrowser(t)
	const state = `(() => {
		const view = document.querySelector('.picture-view'), img = view?.querySelector('img');
		if (!view?.open) return 'closed';
		const box = img.getBoundingClientRect();
		return [img.alt, view.classList.contains('near') ? 'near' : 'whole', Math.round(box.width) + 'x' + Math.round(box.height)].join(' ');
	})()`
	settle := chromedp.Sleep(300 * time.Millisecond)
	press := func(key string) string {
		return `document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: '` + key + `', bubbles: true, cancelable: true }))`
	}
	var before, after float64
	var opened, near, again, closed, twice, linked, photo string
	var pressed bool
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1200, 800), chromedp.Navigate(srv.URL+"/index.html"),
		chromedp.Evaluate[chromedp.Void](`scrollTo({ top: document.getElementById('art').getBoundingClientRect().top - 200, behavior: 'instant' })`),
		settle, evalInto(`scrollY`, &before),
		chromedp.Click(`#art`), settle, evalInto(state, &opened),
		chromedp.MouseClickXY(300, 300), settle, evalInto(state, &near),
		chromedp.MouseClickXY(300, 300), settle, evalInto(state, &again),
		evalInto(press("Escape"), &pressed), settle, evalInto(state, &closed),
		chromedp.MouseClickXY(560, 300), chromedp.MouseClickXY(560, 300, chromedp.ClickCount(2)), settle, evalInto(state, &twice),
		chromedp.Click(`.picture-close`), settle, evalInto(`scrollY`, &after),
		chromedp.Click(`#photo`), settle, evalInto(state, &photo),
		chromedp.MouseClickXY(20, 400), settle,
		chromedp.Click(`#linked`), settle, evalInto(state, &linked)); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct{ name, got, want string }{
		{"one click", opened, "一张图 whole 1104x552"},
		{"a click on the picture", near, "一张图 near 2760x1380"},
		{"another", again, "一张图 whole 1104x552"},
		{"Escape", closed, "closed"},
		{"a double click", twice, "一张图 whole 1104x552"},
		{"a small photo keeps its size", photo, " whole 100x100"},
		{"a linked picture", linked, "closed"},
	} {
		if check.got != check.want {
			t.Errorf("%s: %q, want %q", check.name, check.got, check.want)
		}
	}
	if before != after || before == 0 {
		t.Errorf("the page went from %v to %v", before, after)
	}
}
