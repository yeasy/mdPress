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
		{Title: "三", ID: "three", Content: text},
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
}
