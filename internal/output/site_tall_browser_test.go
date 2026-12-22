package output

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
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
	var refreshed, reached, pressed bool
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(srv.URL+"/tall.html"),
		chromedp.WaitReady(chromedp.CSS(".mdpress-unfold")),
		chromedp.Evaluate[chromedp.Void](setup),
		media("print"),
		evalInto(`JSON.stringify({cut: box('long').scrollHeight > box('long').clientHeight + 1,
			button: getComputedStyle(document.querySelector('.mdpress-unfold')).display})`, &printed),
		media(""),
		// Reached and pressed by key, the button opens its block once.
		chromedp.Evaluate[chromedp.Void](`box('small').scrollIntoView({behavior:'instant'}); box('jump').querySelector('.copy-btn').focus({preventScroll:true})`),
		browsertest.Keys("\t"),
		chromedp.Sleep(200*time.Millisecond),
		evalInto(`document.activeElement === box('jump').querySelector('.mdpress-unfold') && folded('jump')`, &reached),
		browsertest.Keys("\r"),
		evalInto(`!folded('jump')`, &pressed),
		chromedp.Evaluate[chromedp.Void](`document.activeElement.click()`),
		evalInto(`(async () => {
			const r = {
				short: folded('short'), long: folded('long'), label: box('long').querySelector('.mdpress-unfold').textContent,
				longHeight: Math.round(box('long').getBoundingClientRect().height),
				small: height('small'), smaller: height('smaller'), smallerFolded: folded('smaller'),
				cut: folded('cut'), cutHeight: height('cut'), photo: height('photo'),
			};
			const article = document.querySelector('#main-content');
			const button = box('long').querySelector('.mdpress-unfold');
			button.scrollIntoView({block:'center', behavior:'instant'});
			button.focus();
			button.click();
			r.clicked = !folded('long') && button.textContent === 'Show less' &&
				button.getAttribute('aria-expanded') === 'true' && document.activeElement === button;
			// Folded again from its end, the block leaves the button in place.
			button.scrollIntoView({block:'center', behavior:'instant'});
			await frame();
			const top = button.getBoundingClientRect().top;
			button.click();
			await frame();
			r.closed = folded('long') && button.getAttribute('aria-expanded') === 'false' &&
				Math.abs(button.getBoundingClientRect().top - top) < 2;
			// The faded strip beside the button belongs to it.
			const strip = button.getBoundingClientRect();
			r.strip = document.elementFromPoint(box('long').getBoundingClientRect().left + 60, strip.top + strip.height / 2) === button;
			button.click();
			document.getElementById('jump-90').scrollIntoView({block:'center', behavior:'instant'});
			await frame();
			r.jumped = !folded('jump') && shown('jump-90');
			// Folded after a jump into its end, a block shows its beginning.
			box('jump').querySelector('.mdpress-unfold').click();
			await frame();
			r.beginning = folded('jump') && box('jump').scrollTop === 0;
			box('jump').querySelector('.mdpress-unfold').click();
			mdpress.reveal(document.getElementById('found-80').firstChild);
			r.revealed = !folded('found');
			// A live reload mounts the page again.
			document.querySelectorAll('.code-wrapper').forEach(el => el.replaceWith(el.querySelector('pre')));
			window.__addCopyButtons(article);
			r.kept = !folded('long') && folded('cut');
			return JSON.stringify(r);
		})()`, &raw, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		// A refresh returns to the same place, so the same blocks are open.
		chromedp.Reload(),
		chromedp.WaitReady(chromedp.CSS(".mdpress-unfold")),
		chromedp.Evaluate[chromedp.Void](setup),
		evalInto(`!folded('long') && !folded('jump') && folded('cut')`, &refreshed),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	if !reached || !pressed {
		t.Errorf("Tab stops at the button (%v) and Return opens the block (%v)", reached, pressed)
	}
	if printed != `{"cut":false,"button":"none"}` {
		t.Errorf("a printed page must show the whole code and no button: %s", printed)
	}
	var r struct {
		Short, Long, SmallerFolded, Cut, Clicked, Closed, Strip, Jumped, Beginning, Revealed, Kept bool
		Label                                                                                      string
		LongHeight, Small, Smaller, CutHeight, Photo                                               int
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
	if !r.Clicked || !r.Closed || !r.Strip || !r.Jumped || !r.Beginning || !r.Revealed || !r.Kept || !refreshed {
		t.Errorf("the button opens and closes a block, a jump and a search match open it, and it stays as it was (refreshed=%v): %s", refreshed, raw)
	}
}

// The page must not move when its pictures arrive, not even for one drawn
// smaller because it is taller than a screen.
func TestSitePicturesKeepTheirPlace(t *testing.T) {
	ctx := newBrowser(t)
	root := t.TempDir()
	for name, size := range map[string][2]int{"plain.png": {300, 200}, "tall.png": {400, 1600}, "wide.png": {3000, 1000}} {
		if err := os.WriteFile(filepath.Join(root, name), encodedPNG(t, size[0], size[1]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Pictures", Language: "en-US"})
	gen.BookRoot = root
	gen.AddChapter(SiteChapter{
		Title: "Pictures", Filename: "pictures.html", SourcePath: "pictures.md",
		Content: `<h1>Pictures</h1><p><img src="plain.png" alt=""></p><p><img src="tall.png" alt=""></p>` +
			`<p>Beside <img src="plain.png" width="90" alt=""> text</p><p><img src="wide.png" alt=""></p><p>End</p>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	arrive := make(chan struct{})
	release := sync.OnceFunc(func() { close(arrive) })
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".png") {
			select {
			case <-arrive:
			case <-r.Context().Done():
				return
			}
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	defer release()

	// In a frame, the page can be measured while its pictures still load.
	const measure = `(() => {
		const doc = document.getElementById('f').contentDocument;
		const tall = doc.querySelectorAll('.content img')[1];
		window.boxes = () => JSON.stringify([...doc.querySelectorAll('.content img, .content p')].map(el => {
			const r = el.getBoundingClientRect();
			return [r.top + f.contentWindow.scrollY, r.width, r.height].map(Math.round);
		}));
		window.loaded = () => [...doc.querySelectorAll('.content img')].filter(img => img.complete && img.naturalWidth).length;
		return !!tall && tall.style.maxHeight !== '';
	})()`
	var before, after string
	var early int
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(srv.URL+"/404.html"),
		chromedp.Evaluate[chromedp.Void](`document.body.innerHTML = '<iframe id="f" src="/pictures.html" style="width:1200px;height:700px"></iframe>'; void 0`),
		chromedp.Poll[chromedp.Void](measure),
		evalInto(`loaded()`, &early),
		evalInto(`boxes()`, &before),
	); err != nil {
		t.Fatal(err)
	}
	release()
	if err := chromedp.Do(ctx,
		chromedp.Poll[chromedp.Void](`loaded() === 4`),
		chromedp.Evaluate[chromedp.Void](`new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done())))`),
		evalInto(`boxes()`, &after),
	); err != nil {
		t.Fatal(err)
	}
	if early != 0 {
		t.Fatalf("%d pictures arrived before the first measurement", early)
	}
	if before != after {
		t.Errorf("the page moved when its pictures arrived:\nbefore %s\nafter  %s", before, after)
	}
}
