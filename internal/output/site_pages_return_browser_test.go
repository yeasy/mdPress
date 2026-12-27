package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// A late font can change the width of every word without a window resize
// or a font loadingdone event in WebKit. Simulate its effect on the lines.
func TestTwoPagesFollowMatchAfterTextRewraps(t *testing.T) {
	run := openPages(t, `<h1>Chapter</h1>`+strings.Repeat(`<p class="intro">`+
		strings.Repeat("Little cities and high hills. ", 4)+`</p>`, 60)+
		`<p id="found">Destination</p>`+strings.Repeat("<p>More.</p>", 90))
	if got := run(`(async () => {
		const range = document.createRange(), leaves = document.getElementById("mdpress-leaves");
		range.selectNodeContents(document.getElementById("found"));
		mdpress.pages.show(range, true);
		const before = leaves.scrollLeft;
		const style = document.createElement("style");
		style.textContent = "#main-content p.intro { letter-spacing: .35em }";
		document.head.appendChild(style);
		for (let end = performance.now() + 3000; performance.now() < end;) {
			await new Promise(requestAnimationFrame);
			const box = range.getBoundingClientRect(), view = leaves.getBoundingClientRect();
			if (leaves.scrollLeft > before && box.left >= view.left - 1 && box.right <= view.right + 1) return "";
		}
		return "text moved to " + range.getBoundingClientRect().left + " while the spread stayed at " + leaves.scrollLeft;
	})()`); got != "" {
		t.Error(got)
	}
}

// Two pages stay where the reader left them: at the words a search found, and
// at the pages turned to before the reader went to another window.
func TestTwoPagesStayWhereTheReaderIs(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "首页", Filename: "intro.html", Content: "<p>首页。</p>"})
	gen.AddChapter(SiteChapter{Title: "手册", Filename: "guide.html",
		Content: `<h1 id="guide">手册</h1><h2 id="first">概述</h2>` + strings.Repeat("<p>正文。</p>", 60) +
			`<h2 id="second">原理</h2>` + strings.Repeat("<p>正文。</p>", 90) + `<p>数据库索引。</p>` + strings.Repeat("<p>正文。</p>", 60),
		Headings: []SiteNavHeading{{Title: "概述", ID: "first"}, {Title: "原理", ID: "second"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1440, 900), chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`)); err != nil {
		t.Fatal(err)
	}
	runSearch(t, ctx, srv.URL+"/intro.html", "数据库索引")
	const folio = `document.querySelector('.page-folio').textContent`
	var landed, turned, back string
	var found bool
	if err := chromedp.Do(ctx,
		chromedp.Click(chromedp.CSS(".search-result")),
		waitUntil(`document.activeElement.id === 'second' && !!document.querySelector('.search-jump-notice')`),
		evalInto(folio, &landed), chromedp.Sleep(500*time.Millisecond),
		evalInto(`(() => {
			const box = [...CSS.highlights.get('mdpress-search-current')][0].getBoundingClientRect();
			return box.left > 0 && box.right < innerWidth && box.top > 0 && box.bottom < innerHeight;
		})()`, &found),
		browsertest.Keys(kb.Escape), browsertest.Keys(kb.Home), chromedp.Sleep(300*time.Millisecond),
		evalInto(folio, &turned),
		// Going to another window and back.
		chromedp.Evaluate[chromedp.Void](`(() => {
			const at = document.activeElement;
			window.dispatchEvent(new Event('blur'));
			window.dispatchEvent(new Event('focus'));
			at.dispatchEvent(new FocusEvent('focusin', {bubbles: true}));
		})()`),
		chromedp.Sleep(200*time.Millisecond), evalInto(folio, &back)); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Errorf("the words found are not on the pages from %q", landed)
	}
	if turned == landed || back != turned {
		t.Errorf("pages: found on %q, turned to %q, after another window %q", landed, turned, back)
	}
}

// WebKit can announce the scroll back to a link after a pending layout
// has run. The layout must not move the link between mouse down and up.
func TestReaderCanScrollAwayFromAnAnchorBeforeLayout(t *testing.T) {
	run := openPages(t, `<h1>First</h1><p><a id="jump" href="#far">Within chapter</a></p><div id="before">`+
		strings.Repeat("<p>Intervening paragraph.</p>", 60)+`</div><h2 id="far">Same section</h2>`)
	if got := run(`(async () => {
		mdpress.pages.set(false);
		const link = document.getElementById("jump");
		link.click();
		await new Promise(requestAnimationFrame);
		if (scrollY < innerHeight || mdpress.pages.visibleDestination?.id !== "far") return "missed the anchor";

		// A quick rotation and back can shorten the page and clamp scrollY
		// even though the browser reports only the final, original size.
		const before = document.getElementById("before");
		before.hidden = true;
		const clamped = scrollY;
		before.hidden = false;
		if (clamped >= innerHeight || document.getElementById("far").getBoundingClientRect().top < innerHeight)
			return "expected the browser to clamp the scroll position";
		window.dispatchEvent(new Event("resize"));
		for (let end = performance.now() + 3000; !mdpress.pages.visibleDestination && performance.now() < end;)
			await new Promise(requestAnimationFrame);
		if (!mdpress.pages.visibleDestination) return "lost the anchor after rotation";

		// The reader now scrolls back to the link while layout is pending.
		window.dispatchEvent(new Event("resize"));
		link.scrollIntoView({block: "center", behavior: "instant"});
		// Let layout run before the next scroll event.
		document.dispatchEvent(new Event("mdpress-typography"));
		if (mdpress.pages.following || link.getBoundingClientRect().bottom <= 0) return "returned to the old anchor";
		return "";
	})()`); got != "" {
		t.Error(got)
	}
}
