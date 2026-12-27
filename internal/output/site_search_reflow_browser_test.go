package output

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// A match at the foot of the right page can move to another spread when
// the text grows. Keep those words in view, until the reader moves on.
func TestSiteSearchKeepsMatchThroughReflow(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "首页", Filename: "intro.html", Content: "<p>首页。</p>"})
	var book strings.Builder
	for part := 1; part <= 2; part++ {
		for line := 1; line <= 100; line++ {
			fmt.Fprintf(&book, `<p data-part="%d">掌握阅读<strong>技巧</strong>%03d</p>`, part, line)
		}
	}
	book.WriteString(`<p data-part="3">` + strings.Repeat("这是一段跨页的正文。", 180) +
		`<strong>hori</strong>zon。` + strings.Repeat("正文。", 400) + "</p>")
	gen.AddChapter(SiteChapter{Title: "正文", Filename: "guide.html", Content: book.String()})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	// Pick the last line on the right as actually laid out by this browser.
	var term string
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1500, 850), chromedp.Navigate(srv.URL+"/guide.html"),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('mdpress-pages').click()`),
		waitUntil(`mdpress.pages.active`),
		evalInto(`(() => {
			const view = document.getElementById('mdpress-leaves').getBoundingClientRect();
			return [...document.querySelectorAll('#main-content p[data-part]')].filter(p => {
				const r = p.getBoundingClientRect();
				return r.left > view.left + view.width/2 && r.right <= view.right + 1 && r.top > view.top + view.height/2;
			}).at(-1)?.textContent.replace(/^掌握/, '') || '';
		})()`, &term)); err != nil || term == "" {
		t.Fatalf("find a match near the foot of the right page: %q, %v", term, err)
	}
	runSearch(t, ctx, srv.URL+"/intro.html", "“"+term+"”")
	run := func(actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	js := func(code string) chromedp.Action[chromedp.Void] { return chromedp.Evaluate[chromedp.Void](code) }
	run(chromedp.Click(chromedp.CSS(".search-result")), waitUntil(`location.pathname === '/guide.html' &&
		mdpress.pages.active && CSS.highlights.has('mdpress-search-current')`), js(pressTextSize))

	check := func(step string, part int, actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		run(actions...)
		var got struct {
			Term    string
			Part    int
			Visible bool
			X, Y    float64
		}
		run(evalInto(`(() => {
			const hit = [...(CSS.highlights.get('mdpress-search-current') || [])][0];
			if (!hit || hit.collapsed) return {};
			const r = hit.getBoundingClientRect(), start = hit.startContainer;
			const p = (start.nodeType === Node.TEXT_NODE ? start.parentElement : start).closest('p');
			const view = mdpress.pages.active ? document.getElementById('mdpress-leaves').getBoundingClientRect() :
				{left:0, right:innerWidth, top:document.querySelector('.page-header').getBoundingClientRect().bottom, bottom:innerHeight};
			return {term:hit.toString(), part:Number(p?.dataset.part || 0), x:r.left, y:r.top,
				visible:r.width > 0 && r.height > 0 && r.left >= view.left-1 && r.right <= view.right+1 && r.top >= view.top-1 && r.bottom <= view.bottom+1};
		})()`, &got))
		if got.Term != term || got.Part != part || !got.Visible {
			t.Errorf("%s: want %q in part %d in view, got %+v", step, term, part, got)
		}
	}
	check("open", 1)
	check("larger text", 1, js(`press('='); press('+'); press('+')`), waitUntil(`document.documentElement.dataset.textSize === '130'`))
	check("smaller text", 1, js(`press('0')`))
	check("shorter window", 1, chromedp.EmulateViewport(1500, 680),
		waitUntil(`mdpress.pages.active && document.getElementById('mdpress-leaves').offsetHeight < 600`))
	check("menu size", 1, js(`document.querySelector('.text-size [data-text-step="1"]').click()`))
	check("narrow", 1, chromedp.EmulateViewport(600, 760), waitUntil(`!mdpress.pages.active`))
	check("wide again", 1, chromedp.EmulateViewport(1500, 850), waitUntil(`mdpress.pages.active`))
	check("next match", 2, browsertest.Keys("n"))
	check("reset", 2, js(`press('0')`))
	check("previous match", 1, browsertest.Keys("N"))
	check("line spacing", 1, js(`document.querySelector('.spacing-toggle [data-spacing="relaxed"]').click()`))
	check("one column", 1, js(`document.getElementById('mdpress-pages').click()`), waitUntil(`!mdpress.pages.active`))
	check("two pages", 1, js(`document.getElementById('mdpress-pages').click()`), waitUntil(`mdpress.pages.active`))

	// Highlighting part of the match, attaching a note and deleting it
	// replace text nodes. The current match and its neighbors survive.
	click := func(css string) chromedp.Action[chromedp.Void] { return chromedp.Click(chromedp.CSS(css)) }
	check("highlight", 1, js(`(() => {
		const r = [...CSS.highlights.get('mdpress-search-current')][0].cloneRange();
		r.setEnd(r.startContainer, r.startOffset + 1);
		getSelection().removeAllRanges(); getSelection().addRange(r);
	})()`), click(".reader-selection-tools [data-action=highlight]"),
		waitUntil(`document.querySelector('mark.reader-mark')?.textContent === '阅'`))
	check("resize with a highlight", 1, js(`press('+')`))
	check("save note", 1, click("mark.reader-mark"), click(".reader-selection-tools [data-action=note]"),
		waitUntil(`document.activeElement.matches('.reader-note-input')`), browsertest.Keys("说明"),
		click(".reader-note-bubble .reader-primary"), waitUntil(`!!document.querySelector('mark.note-end')`))
	check("remove note", 1, click("mark.reader-mark"), click(`.reader-note-bubble [aria-label="删除笔记"]`),
		waitUntil(`!document.querySelector('mark.reader-mark')`))
	check("next after removing the note", 2, browsertest.Keys("n"))
	check("previous after removing the note", 1, browsertest.Keys("N"))

	// A turn wins over the old match even while the highlight remains.
	var first, turned, after string
	const folio = `document.querySelector('.page-folio').textContent`
	run(evalInto(folio, &first), browsertest.Keys(kb.ArrowRight), evalInto(folio, &turned),
		js(`press('+'); press('-')`), evalInto(folio, &after))
	if first == turned || turned != after {
		t.Errorf("started on page %s, turned to %s, resizing took us to %s", first, turned, after)
	}

	// A new search replaces the previous one. The start of this paragraph
	// is several pages away from the word that should stay in view.
	term = "horizon"
	check("another query", 3, chromedp.Click(chromedp.CSS(".header-search-btn")), browsertest.Keys(term),
		chromedp.Click(chromedp.CSS(".search-results:not([inert]) .search-result")),
		waitUntil(`[...(CSS.highlights.get('mdpress-search-current') || [])][0]?.toString() === 'horizon'`))
	check("within a long paragraph", 3, js(`press('+'); press('+')`))
	run(browsertest.Keys(kb.Escape), browsertest.Keys(kb.Home), js(`press('0')`), evalInto(folio, &after))
	if after != "1" {
		t.Errorf("after canceling the search and going home, resizing took us to %s", after)
	}
	run(waitUntil(`!CSS.highlights.has('mdpress-search-current')`))
}

// Both orientations of the phone show one column. The beginning of a
// paragraph can be several screens away from the result in its middle.
func TestSiteSearchKeepsMatchAfterRotation(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Guide", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Home", Filename: "intro.html", Content: "<p>Home.</p>"})
	filler := strings.Repeat("Read this line. ", 180)
	gen.AddChapter(SiteChapter{Title: "Body", Filename: "guide.html",
		Content: "<p>" + filler + "the needle " + strings.Repeat("Read this line. ", 80) +
			`<em id="second">needle</em> ` + filler + "</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 844)); err != nil {
		t.Fatal(err)
	}
	runSearch(t, ctx, srv.URL+"/intro.html", "needle")
	const visible = `(() => {
		const hit = [...(CSS.highlights.get('mdpress-search-current') || [])][0];
		if (mdpress.pages.active || hit?.toString() !== 'needle') return false;
		const box = hit.getBoundingClientRect();
		return box.top >= document.querySelector('.page-header').getBoundingClientRect().bottom-1 &&
			box.bottom <= innerHeight && box.left >= 0 && box.right <= innerWidth;
	})()`
	// n glides to a nearby match. The scroll events during the glide
	// should not be mistaken for the reader leaving that match.
	const second = visible + ` && document.getElementById('second').contains([...CSS.highlights.get('mdpress-search-current')][0].startContainer)`
	if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(".search-result")),
		waitUntil(visible), browsertest.Keys("n"), waitUntil(second),
		chromedp.Evaluate[chromedp.Void](pressTextSize)); err != nil {
		t.Fatalf("open the result: %v", err)
	}
	// The first frame at the new width may still be moving towards the
	// old coordinates. Check the words once the scroll has stopped.
	const still = `(() => {
		const position = innerWidth + ':' + scrollY;
		if (window.hitAt !== position) { window.hitAt = position; window.stillFrames = 0; }
		return ++window.stillFrames >= 4;
	})()`
	for _, view := range [][2]int64{{844, 390}, {390, 844}} {
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(view[0], view[1]),
			chromedp.Poll[chromedp.Void](still+" && "+second, chromedp.WithPollingTimeout(3*time.Second))); err != nil {
			var state string
			_ = chromedp.Do(ctx, evalInto(`JSON.stringify({x:scrollX, y:scrollY, following:mdpress.pages.following,
				header:document.querySelector('.page-header').getBoundingClientRect().bottom,
				match:[...(CSS.highlights.get('mdpress-search-current') || [])][0]?.getBoundingClientRect()})`, &state))
			t.Fatalf("keep the match visible at %dx%d: %v, %s", view[0], view[1], err, state)
		}
	}
	// A text-size key changes the layout synchronously, even if an earlier
	// resize is still pending when the reader presses n.
	if err := chromedp.Do(ctx, browsertest.Keys("N"), waitUntil(still+" && "+visible),
		browsertest.Keys("n"), chromedp.Evaluate[chromedp.Void](`press('-')`),
		chromedp.Poll[chromedp.Void](still+" && "+second, chromedp.WithPollingTimeout(3*time.Second))); err != nil {
		t.Fatalf("reduce the text while moving to the second match: %v", err)
	}

	// The reader went to the end. Resizing should not take them back to
	// the middle of the chapter even if the words are still highlighted.
	var away bool
	if err := chromedp.Do(ctx, browsertest.Keys("G"),
		waitUntil(`scrollY + innerHeight >= document.documentElement.scrollHeight-2`),
		chromedp.EmulateViewport(844, 390),
		chromedp.Evaluate[chromedp.Void](`press('+')`),
		evalInto(`[...CSS.highlights.get('mdpress-search-current')][0].getBoundingClientRect().bottom < 0`, &away)); err != nil || !away {
		t.Fatalf("resizing after leaving the result: away=%t, %v", away, err)
	}
}

// A history entry may point to the nth match, far from the heading in
// the URL. Changing the type size at a footnote moves both destinations.
func TestSiteHistoryReturnsToTheSearchMatch(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Guide", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Home", Filename: "intro.html", Content: "<p>Home.</p>"})
	filler := strings.Repeat("<p>Read another line.</p>", 120)
	gen.AddChapter(SiteChapter{Title: "Body", Filename: "guide.html",
		Content: "<p>First needle</p>" + filler +
			`<p id="second">Second needle<sup id="fnref:1"><a class="footnote-ref" href="#fn:1">1</a></sup></p>` + filler +
			`<ol><li id="fn:1">Note <a class="footnote-backref" href="#fnref:1">Back</a></li></ol>` + filler})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	run := func(step string, actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, actions...); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	js := func(code string) chromedp.Action[chromedp.Void] { return chromedp.Evaluate[chromedp.Void](code) }
	see := func(expr string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](expr, chromedp.WithPollingTimeout(3*time.Second))
	}
	run("two pages", chromedp.EmulateViewport(1500, 850), chromedp.Navigate(srv.URL+"/intro.html"),
		js(`document.getElementById('mdpress-pages').click()`))
	runSearch(t, ctx, srv.URL+"/intro.html", "needle")
	const second = `(() => {
		const hit = [...(CSS.highlights.get('mdpress-search-current') || [])][0];
		return hit?.toString() === 'needle' && document.getElementById('second')?.contains(hit.startContainer) && visible(hit);
	})()`
	run("second match", js(pressTextSize), js(`window.visible = target => {
		const box = target.getBoundingClientRect();
		const view = mdpress.pages.active ? document.getElementById('mdpress-leaves').getBoundingClientRect() :
			{left:0, right:innerWidth, top:document.querySelector('.page-header').getBoundingClientRect().bottom, bottom:innerHeight};
		return box.left >= view.left-1 && box.right <= view.right+1 && box.top >= view.top-1 && box.bottom <= view.bottom+1;
	}; ''`), chromedp.Click(chromedp.CSS(".search-result")),
		see(`mdpress.pages.active && CSS.highlights.has('mdpress-search-current')`), browsertest.Keys("n"), see(second))
	run("footnote", chromedp.Click(chromedp.CSS(".footnote-ref")),
		see(`location.hash === '#fn:1' && visible(document.getElementById('fn:1'))`), js(`press('+'); press('+'); press('+')`))
	run("back to the same match", js(`history.back()`), see(second))
	run("preceding chapter", js(`history.back()`), see(`location.pathname === '/intro.html' && !document.getElementById('second')`),
		js(`press('0')`))
	run("forward to the same match", js(`history.forward()`), see(second))
	// Leave the highlighted words by hand. This time Forward should
	// restore the page the reader turned to, even at the same URL.
	const folio = `document.querySelector('.page-folio').textContent`
	var before, turned, returned string
	run("turn away", evalInto(folio, &before), browsertest.Keys(kb.ArrowRight), evalInto(folio, &turned))
	run("back and forward after turning", js(`history.back()`),
		see(`location.pathname === '/intro.html' && !document.getElementById('second')`), js(`history.forward()`),
		see(`mdpress.pages.active && !!document.getElementById('second')`), evalInto(folio, &returned))
	if turned == before || returned != turned {
		t.Fatalf("match on page %s, turned to %s, Forward took us to %s", before, turned, returned)
	}
	run("forward to the footnote in one column", js(`document.getElementById('mdpress-pages').click()`),
		see(`!mdpress.pages.active`), js(`history.forward()`), see(`location.hash === '#fn:1' && visible(document.getElementById('fn:1'))`))
	run("footnote backlink below the header", chromedp.Click(chromedp.CSS(".footnote-backref")),
		see(`location.hash === '#fnref:1' && visible(document.getElementById('fnref:1'))`))
}
