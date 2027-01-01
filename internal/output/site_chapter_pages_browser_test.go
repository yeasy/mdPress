package output

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// In two facing pages a chapter is read on from its introduction through all of
// its sections, and the next chapter starts on a page of its own. The address,
// the menu and the outline follow the section being read.
func TestSectionsFollowOnTwoPages(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	page := func(file, title string, paragraphs int, extra string, children ...SiteChapter) SiteChapter {
		var b strings.Builder
		fmt.Fprintf(&b, `<h1 id="top">%s</h1>`, title)
		for i := 1; i <= paragraphs; i++ {
			if i == 3 {
				fmt.Fprintf(&b, `<h2 id="more">%s的小标题</h2>`, title)
			}
			fmt.Fprintf(&b, `<p>%s第 %d 段。%s</p>`, title, i, strings.Repeat("节与节之间不留空白，读者一路读下去，只有新的一章才另起一页。", i%4+1))
		}
		return SiteChapter{Title: title, Filename: file, Content: b.String() + extra, Children: children}
	}
	gen.AddChapter(page("one/index.html", "甲章", 3, "",
		page("one/a.html", "甲一", 44, `<p id="way"><a href="#more">本节</a> <a href="deep/b.html#more">下一节</a></p>`),
		page("one/deep/b.html", "甲二", 5, `<p><a href="../a.html">上一节</a></p>`),
		page("one/c.html", "甲三", 48, "")))
	gen.AddChapter(page("two/index.html", "乙章", 3, "", page("two/a.html", "乙一", 9, "")))
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	var slow atomic.Int64 // How long a request by the page takes.
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Dest") == "empty" {
			time.Sleep(time.Duration(slow.Load()))
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()

	type state struct {
		Path, Title, Active, Folio, Sections, Outline string
		Leaps, Alone                                  []string
	}
	const look = `(() => {
		const box = document.getElementById('mdpress-leaves'), edge = box.getBoundingClientRect();
		const size = name => parseFloat(getComputedStyle(document.documentElement).getPropertyValue(name));
		const wide = size('--page-column') + size('--page-gap'), tall = size('--page-tall'), line = size('--page-line');
		const pageOf = rect => Math.floor((rect.left - edge.left + box.scrollLeft) / wide + .1);
		const leaps = [], alone = [];
		const blocks = [...box.querySelectorAll(':scope > .content > :is(h1, h2, p)')].filter(el => el.getClientRects().length);
		blocks.forEach((el, i) => {
			const next = blocks[i + 1], rects = el.getClientRects(), last = rects[rects.length - 1];
			if (!next) return;
			const to = next.getClientRects()[0], pages = pageOf(to) - pageOf(last);
			if (/^H/.test(el.tagName) && pages) alone.push(el.textContent);
			// Only what does not fit goes to the next page: a title takes its first lines along.
			if (pages > 1 || pages && last.bottom - edge.top < tall - 7 * line) leaps.push(next.textContent.slice(0, 8));
		});
		return {path: location.pathname + location.hash, title: document.title, active: document.querySelector('.nav-item.active')?.textContent || '',
			folio: [...document.querySelectorAll('.page-folio')].map(el => el.textContent).filter(Boolean).join(' - '),
			sections: mdpress.sections.all.map(el => mdpress.sections.file(el) + (el.id === 'main-content' ? '*' : '')).join(' '),
			outline: [...document.querySelectorAll('.toc-link')].map(el => el.textContent).join(), leaps, alone};
	})()`
	see := func(step string, actions ...chromedp.Action[chromedp.Void]) state {
		t.Helper()
		for _, action := range actions {
			if err := chromedp.Do(ctx, action); err != nil {
				t.Fatalf("%s: %v", step, err)
			}
		}
		got, err := chromedp.Run(ctx, chromedp.Evaluate[state](look))
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		return got
	}
	run := chromedp.Evaluate[chromedp.Void]
	wait := chromedp.Sleep(400 * time.Millisecond)
	press := func(key string) chromedp.Action[chromedp.Void] {
		return chromedp.Steps(run(`document.body.dispatchEvent(new KeyboardEvent('keydown', { key: '`+key+`', bubbles: true, cancelable: true }))`), wait)
	}
	whole := func(files int) string {
		return fmt.Sprintf(`document.documentElement.classList.contains('two-pages') && mdpress.sections.all.length === %d && !document.documentElement.hasAttribute('data-pages-wait')`, files)
	}
	joined := func(files int) chromedp.Action[chromedp.Void] {
		return chromedp.Steps(chromedp.Poll[chromedp.Void](whole(files), chromedp.WithPollingTimeout(8*time.Second)), wait)
	}

	// Opened in the middle of the chapter, a section begins its pages. The one
	// before it ends where it ends.
	got := see("open", chromedp.EmulateViewport(1500, 900), chromedp.Navigate(srv.URL+"/one/a.html"),
		run(`localStorage.setItem('mdpress-pages', '2')`), chromedp.Reload(), browsertest.ReloadUntil(whole(4)), wait)
	if want := "one/index.html one/a.html* one/deep/b.html one/c.html"; got.Sections != want {
		t.Errorf("sections %q, want %q", got.Sections, want)
	}
	if strings.Join(got.Leaps, "") != "甲一" && strings.Join(got.Leaps, "") != "#甲一" || len(got.Alone) > 0 {
		t.Errorf("space is left before %q, titles alone: %q", got.Leaps, got.Alone)
	}
	if got.Path != "/one/a.html" || got.Active != "甲一" || !strings.HasPrefix(got.Folio, "3 - 4 / ") || got.Outline != "甲一的小标题" {
		t.Errorf("opened at %+v", got)
	}

	// Turning on: the section changes when the one before has gone, and Back
	// returns to where the reader was in it.
	const shownLines = `(() => {
		const edge = document.getElementById('mdpress-leaves').getBoundingClientRect();
		return [...document.querySelectorAll('#mdpress-leaves > .content > :is(h1, h2, p)')].flatMap(el => [...el.getClientRects()]
			.filter(box => box.left > edge.left - 5 && box.right < edge.right + 5)
			.map(box => el.textContent.slice(0, 8) + [box.left, box.top, box.height].map(Math.round))).join(' ');
	})()`
	var paths []string
	var last, back string // the lines of the last pages of the chapter
	for range 16 {
		see("lines", evalInto(shownLines, &last))
		got = see("turn", press("ArrowRight"))
		if len(paths) == 0 || paths[len(paths)-1] != got.Path {
			paths = append(paths, got.Path)
		}
		if strings.HasPrefix(got.Path, "/two") {
			break
		}
	}
	if order := strings.Join(paths, " "); order != "/one/a.html /one/c.html /two/index.html" && order != "/one/a.html /one/deep/b.html /one/c.html /two/index.html" {
		t.Errorf("sections in turn: %s", order)
	}
	if got.Sections != "two/index.html* two/a.html" || !strings.HasPrefix(got.Folio, "1 - 2 / ") {
		t.Errorf("the next chapter opens at %+v", got)
	}
	got = see("back over the start", press("ArrowLeft"), joined(4))
	if got.Path != "/one/c.html" || got.Active != "甲三" {
		t.Errorf("back over the start of a chapter: %+v", got)
	}
	got = see("Back", press("ArrowLeft"), run(`history.back()`), wait, run(`history.back()`), wait, joined(4), evalInto(shownLines, &back))
	if got.Path != "/one/c.html" || back != last {
		t.Errorf("Back leads to %s at %s, not to where the reader was, %s", got.Path, back, last)
	}

	// The menu and a link lead to a section in place, and an address that two
	// sections share is that of the one being read.
	const at = `(() => { const box = document.querySelector('#main-content #more').getBoundingClientRect(), page = document.getElementById('mdpress-leaves').getBoundingClientRect(); return box.left >= page.left - 1 && box.right <= page.right + 1; })()`
	var kept, shown bool
	got = see("menu", run(`mdpress.sections.all[2].dataset.kept = ''; document.querySelector('.nav-chapter[data-file="one/a.html"]').click()`), wait,
		run(`document.querySelector('#way a:last-of-type').click()`), wait,
		evalInto(`'kept' in document.getElementById('main-content').dataset && document.querySelectorAll('#more').length === 1`, &kept), evalInto(at, &shown))
	if got.Path != "/one/deep/b.html#more" || got.Active != "甲二的小标题" && got.Active != "甲二" || !kept || !shown {
		t.Errorf("a link to another section: %+v, in place %v, shown %v", got, kept, shown)
	}
	// Links keep their meaning, whichever folder the address is in now.
	var links string
	if err := chromedp.Do(ctx, evalInto(`[...document.querySelectorAll('#mdpress-leaves > .content > p a')].map(a => new URL(a.href).pathname + a.hash).join(' ')`, &links)); err != nil {
		t.Fatal(err)
	}
	if want := "/one/deep/b.html#more /one/a.html"; !strings.HasSuffix(links, want) {
		t.Errorf("links lead to %q", links)
	}

	// Pressing the mouse in the section beside makes it the one being read, and
	// no text moves.
	var moved string
	got = see("press", run(`document.querySelector('.nav-chapter[data-file="one/deep/b.html"]').click()`), wait, evalInto(`(() => {
		const places = () => [...document.querySelectorAll('#mdpress-leaves :is(h1, h2, p)')].map(el => { const box = el.getBoundingClientRect(); return [box.left, box.top, box.height].map(Math.round).join(); });
		const before = places(), edge = document.getElementById('mdpress-leaves').getBoundingClientRect();
		const other = [...document.querySelectorAll('#mdpress-leaves > .content:not(#main-content) > p')].find(el => { const box = el.getClientRects()[0]; return box.left > edge.left - 5 && box.left < edge.right; });
		if (!other) return 'no other section';
		window.entered = mdpress.sections.file(mdpress.sections.of(other));
		window.visits = history.length;
		other.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
		return places().filter((place, i) => place !== before[i]).join(' ');
	})()`, &moved), wait)
	var entered bool
	if err := chromedp.Do(ctx, evalInto(`location.pathname === '/' + entered && mdpress.sections.file(document.getElementById('main-content')) === entered && history.length === visits`, &entered)); err != nil {
		t.Fatal(err)
	}
	if moved != "" || !entered {
		t.Errorf("a section entered with the mouse: %+v, moved: %q", got, moved)
	}

	// One column shows the section alone, and two pages again the chapter.
	var alone string
	got = see("one column", run(`document.querySelector('.nav-chapter[data-file="one/c.html"]').click()`), wait, run(`document.getElementById('mdpress-pages').click()`), wait,
		evalInto(`mdpress.sections.all.filter(el => el.getClientRects().length).map(mdpress.sections.file).join() + ' ' + scrollY`, &alone),
		run(`document.getElementById('mdpress-pages').click()`), wait)
	if alone != "one/c.html 0" || got.Path != "/one/c.html" || got.Active != "甲三" {
		t.Errorf("in one column %q, then %+v", alone, got)
	}

	// Where the other sections take long, the one asked for is shown first. They
	// follow it once they arrive, and no line that is there moves.
	slow.Store(int64(1500 * time.Millisecond))
	got = see("slow", chromedp.Navigate(srv.URL+"/two/index.html"), chromedp.Poll[chromedp.Void](`document.documentElement.classList.contains('two-pages')`), chromedp.Sleep(900*time.Millisecond))
	if got.Sections != "two/index.html*" {
		t.Errorf("sections before they arrived: %q", got.Sections)
	}
	const lines = `[...document.querySelectorAll('#main-content > :is(h1, h2, p)')].map(el => [...el.getClientRects()].map(box => [box.left, box.top, box.height].map(Math.round))).join(' ')`
	var before, after string
	got = see("slow, later", evalInto(lines, &before), joined(2), evalInto(lines, &after))
	if got.Sections != "two/index.html* two/a.html" || before != after || len(got.Leaps) > 0 {
		t.Errorf("%q arrived, space before %q; the text was at %s and is at %s", got.Sections, got.Leaps, before, after)
	}
	slow.Store(0)
	got = see("slow, turned", press("ArrowRight"))
	if !strings.HasPrefix(got.Path, "/two/") {
		t.Errorf("turned to %+v", got)
	}
}
