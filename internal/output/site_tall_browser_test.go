package output

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// A long code block or diagram shows its beginning and a button for the rest.
// Whatever leads a reader into the hidden part opens it, and paper gets it all.
func TestSiteFoldsTallBlocks(t *testing.T) {
	ctx := newBrowser(t)
	code := func(id string, lines int) string {
		var b strings.Builder
		for i := 1; i <= lines; i++ {
			fmt.Fprintf(&b, "<span id=\"%s-%d\">line %d</span>\n", id, i, i)
		}
		return fmt.Sprintf(`<pre id="%s" data-lang="go"><code>%s</code></pre>`, id, b.String())
	}
	diagram := func(id string, width, height int) string {
		return fmt.Sprintf(`<div class="mermaid-diagram" id="%s"><svg width="%d" height="%d" viewBox="0 0 %[2]d %[3]d" style="max-width:100%%;height:auto;"><rect width="10" height="10"/></svg></div>`, id, width, height)
	}
	picture := `<p><img id="photo" src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='400' height='800'%3E%3C/svg%3E"></p>`
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Tall", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title: "Tall", Filename: "tall.html",
		Content: "<h1>Tall</h1>" + code("short", 60) + code("long", 100) + code("jump", 100) + code("found", 100) +
			diagram("small", 300, 500) + diagram("smaller", 300, 800) + diagram("cut", 300, 2000) + picture + "<p>End</p>",
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	media := func(name string) chromedp.Action[chromedp.Void] {
		return chromedp.Func(func(c context.Context, target *chromedp.Target) error {
			_, err := cdp.Call(c, target, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: name})
			return err
		})
	}
	const setup = `
		window.box = id => { const el = document.getElementById(id); return el.closest('.code-wrapper') || el; };
		window.folded = id => box(id).classList.contains('mdpress-folded');
		window.height = id => Math.round(document.getElementById(id).getBoundingClientRect().height);
		window.frame = () => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)));
		window.shown = id => { const r = document.getElementById(id).getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight; };
		void 0`
	var printed, raw string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(srv.URL+"/tall.html"),
		chromedp.WaitReady(chromedp.CSS(".mdpress-unfold")),
		chromedp.Evaluate[chromedp.Void](setup),
		media("print"),
		evalInto(`JSON.stringify({cut: box('long').scrollHeight > box('long').clientHeight + 1,
			button: getComputedStyle(document.querySelector('.mdpress-unfold')).display})`, &printed),
		media(""),
		evalInto(`(async () => {
			const r = {
				short: folded('short'), long: folded('long'), label: box('long').querySelector('.mdpress-unfold').textContent,
				longHeight: Math.round(box('long').getBoundingClientRect().height),
				small: height('small'), smaller: height('smaller'), smallerFolded: folded('smaller'),
				cut: folded('cut'), cutHeight: height('cut'), photo: height('photo'),
			};
			const article = document.querySelector('#main-content');
			box('long').querySelector('.mdpress-unfold').click();
			r.clicked = !folded('long') && !box('long').querySelector('.mdpress-unfold');
			document.getElementById('jump-90').scrollIntoView({block:'center', behavior:'instant'});
			await frame();
			r.jumped = !folded('jump') && shown('jump-90');
			mdpress.reveal(document.getElementById('found-80').firstChild);
			r.revealed = !folded('found');
			// A live reload mounts the page again.
			document.querySelectorAll('.code-wrapper').forEach(el => el.replaceWith(el.querySelector('pre')));
			window.__addCopyButtons(article);
			r.kept = !folded('long');
			return JSON.stringify(r);
		})()`, &raw, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	if printed != `{"cut":false,"button":"none"}` {
		t.Errorf("a printed page must show the whole code and no button: %s", printed)
	}
	var r struct {
		Short, Long, SmallerFolded, Cut, Clicked, Jumped, Revealed, Kept bool
		Label                                                            string
		LongHeight, Small, Smaller, CutHeight, Photo                     int
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if r.Short || !r.Long || r.Label != "Show all 100 lines" || r.LongHeight > 520 {
		t.Errorf("60 lines stay whole and 100 fold to about 20: %s", raw)
	}
	near := func(got, want int) bool { return got >= want-12 && got <= want+12 }
	if !near(r.Small, 500) || !near(r.Smaller, 640) || r.SmallerFolded || !near(r.Photo, 640) {
		t.Errorf("a figure a little taller than a screen is drawn smaller, others as they are: %s", raw)
	}
	if !r.Cut || r.CutHeight != 640 {
		t.Errorf("a diagram still too tall at 70%% folds: %s", raw)
	}
	if !r.Clicked || !r.Jumped || !r.Revealed || !r.Kept {
		t.Errorf("the button, a jump and a search match open a block, and it stays open: %s", raw)
	}
}
