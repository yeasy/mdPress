package renderer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// Going to a chapter marks that chapter, in one step, and a key after a click
// draws no frame around the text. On a phone the title stays on one line.
func TestStandaloneReadingWalk(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	cfg := newTestConfig()
	cfg.Book.Title = "一本书名很长很长的书，长得手机顶栏放不下"
	r, err := NewStandaloneHTMLRenderer(cfg, newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("<p>正文。</p>", 40)
	html, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{
		{Title: "一", ID: "one", Content: `<h2 id="one-a">甲</h2>` + text + `<h2 id="one-b">乙</h2>` + text},
		{Title: "二", ID: "two", Content: text + `<h2 id="two-a">丙</h2>` + text},
		{Title: "三", ID: "three", Content: `<h2 id="end">后记</h2><p>完。</p>`, Headings: []NavHeading{{Title: "后记", ID: "end"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	var outline, ring, bar string
	var steps int
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1440, 800), chromedp.Navigate("file://"+path),
		chromedp.Poll[chromedp.Void](`!!document.querySelector('.right-toc-link')`),
		chromedp.Evaluate[chromedp.Void](`(() => {
			window.steps = 0;
			document.querySelector('#main-content').addEventListener('scroll', () => steps++);
			document.querySelector('.chapter-nav a[href="#two"]').click();
		})()`),
		chromedp.Poll[chromedp.Void](`document.querySelector('.right-toc-link')?.dataset.target === 'two-a'`),
		evalInto(`[...document.querySelectorAll('.right-toc-link')].map(a => a.textContent).join()`, &outline),
		evalInto(`window.steps`, &steps),
		chromedp.MouseClickXY(720, 500), browsertest.Keys("x"),
		evalInto(`document.activeElement.id + ' ' + getComputedStyle(document.activeElement).outlineStyle`, &ring),
		chromedp.EmulateViewport(375, 800),
		evalInto(`(() => {
			const bar = document.querySelector('.toolbar'), brand = bar.querySelector('.toolbar-brand');
			return brand.getClientRects().length + ' ' + (brand.getBoundingClientRect().height < 30) + ' ' + (bar.scrollWidth <= 375);
		})()`, &bar),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatal(err)
	}
	if outline != "丙" {
		t.Errorf("outline after going to the second chapter = %q", outline)
	}
	if steps != 1 {
		t.Errorf("the book went by in %d steps", steps)
	}
	if ring != "main-content none" {
		t.Errorf("after a click and a key: %q", ring)
	}
	if bar != "1 true true" {
		t.Errorf("title in a phone's bar (boxes, one line, fits) = %q", bar)
	}
	// The last heading cannot reach even the middle of this tall pane.
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1440, 1080),
		// The contents slide back in from the side of the phone.
		chromedp.Poll[chromedp.Void](`(() => {
			const link = document.querySelector('.toc-link[data-target="three"]'), box = link.getBoundingClientRect();
			return !document.getElementById('left-sidebar').getAnimations({subtree: true}).length &&
				link.contains(document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2));
		})()`),
		chromedp.Click(chromedp.CSS(`.toc-link[data-target="three"]`)),
		chromedp.Poll[chromedp.Void](`document.getElementById('end').getBoundingClientRect().top > innerHeight / 2 &&
			!!document.querySelector('.toc-link.active[data-target="end"]') &&
			!!document.querySelector('.right-toc-link.active[data-target="end"]')`),
	); err != nil {
		var state string
		_ = chromedp.Do(ctx, evalInto(`(() => {
			const pane = document.getElementById('main-content'), marked = query => [...document.querySelectorAll(query)].map(a => a.dataset.target).join();
			return JSON.stringify({hash: location.hash, window: [innerWidth, innerHeight], pane: [pane.scrollTop, pane.clientHeight, pane.scrollHeight],
				end: document.getElementById('end').getBoundingClientRect().top, left: marked('.toc-link.active'), right: marked('.right-toc-link.active'),
				focus: document.activeElement.className});
		})()`, &state))
		t.Fatalf("both outlines should follow the short final chapter: %v %s", err, state)
	}
	// The entire book fits, so clicking either chapter moves no pixels.
	short, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{
		{Title: "一", ID: "first", Content: "<p>甲。</p>"},
		{Title: "后记", ID: "last", Content: "<p>乙。</p>"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "short.html")
	if err := os.WriteFile(path, []byte(short), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx,
		chromedp.Navigate("file://"+path),
		chromedp.WaitReady(chromedp.CSS(`.toc-link.active[data-target="first"]`)),
		chromedp.Click(chromedp.CSS(`.toc-link[data-target="last"]`)),
		chromedp.Poll[chromedp.Void](`document.getElementById('main-content').scrollHeight === document.getElementById('main-content').clientHeight &&
			!!document.querySelector('.toc-link.active[data-target="last"]')`),
	); err != nil {
		t.Fatalf("chapter selection without scrolling: %v", err)
	}
}

func TestStandaloneContentsAtMobileBreakpoint(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	path := writeLongTOCStandalone(t)
	const open = `document.getElementById('btn-sidebar').getAttribute('aria-expanded') === 'true' &&
		document.getElementById('left-sidebar').getBoundingClientRect().left === 0 &&
		!!document.elementFromPoint(72, 100)?.closest('#left-sidebar')`
	const shut = `document.getElementById('btn-sidebar').getAttribute('aria-expanded') === 'false' &&
		document.getElementById('left-sidebar').getBoundingClientRect().right <= 0 &&
		!document.querySelector('#sidebar-overlay.visible')`
	for _, width := range []int64{375, 768, 769, 1440} {
		before, after := shut, open
		if width > 768 {
			before, after = open, shut
		}
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(width, 812),
			chromedp.Navigate("file://"+path),
			chromedp.Poll[chromedp.Void](before),
			chromedp.Click(chromedp.CSS("#btn-sidebar")),
			chromedp.Poll[chromedp.Void](after),
			chromedp.Click(chromedp.CSS("#btn-sidebar")),
			chromedp.Poll[chromedp.Void](before),
		); err != nil {
			t.Fatalf("toggle the table of contents twice at width %d: %v", width, err)
		}
	}
}
