package output

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// TestTwoFacingPages reads a book as two facing pages: where the pages end,
// how they turn, and that the reader's place holds.
func TestTwoFacingPages(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	sentence := "分页以后，读者看到的每一页都应当从容，标题跟着正文，段落不会只剩一行。"
	for _, name := range []string{"one", "two"} {
		var b strings.Builder
		fmt.Fprintf(&b, `<h1 id="%s">章</h1>`, name)
		for i := 1; i <= 60; i++ {
			switch {
			case i%9 == 0:
				fmt.Fprintf(&b, `<h2 id="s%d">第 %d 节</h2>`, i, i)
			case i%13 == 0:
				b.WriteString("<pre><code>" + strings.Repeat("line of code\n", i/2) + "</code></pre>")
			case i%17 == 0:
				b.WriteString("<table><tbody>" + strings.Repeat("<tr><td>甲</td><td>乙</td></tr>", i/3) + "</tbody></table>")
			}
			fmt.Fprintf(&b, `<p>第 %d 段。%s</p>`, i, strings.Repeat(sentence, i%5+1))
		}
		gen.AddChapter(SiteChapter{Title: name, Filename: name + ".html", Content: b.String()})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	// What breaks a rule for where a page may end.
	const faults = `(() => {
		const content = document.getElementById('main-content'), size = name => parseFloat(getComputedStyle(document.documentElement).getPropertyValue(name));
		const box = content.getBoundingClientRect(), wide = size('--page-column') + size('--page-gap'), line = size('--page-line'), tall = size('--page-tall');
		const page = rect => Math.floor((rect.left - box.left + content.scrollLeft) / wide + .1), found = [];
		const blocks = [...content.children].filter(el => el.getClientRects().length && !el.matches('.page-foot'));
		blocks.forEach((el, i) => {
			const parts = [...el.getClientRects()], next = blocks[i + 1];
			if (/^H\d/.test(el.tagName) && next && page(next.getClientRects()[0]) !== page(parts[0])) found.push('alone: ' + el.textContent);
			if (el.tagName === 'P' && parts.length > 1 && parts.some(part => part.height < line * 1.5)) found.push('a single line: ' + el.textContent.slice(0, 7));
			if (el.tagName === 'P') {
				const off = (parts[0].top - box.top) % line;
				if (Math.min(off, line - off) > 1) found.push('not level by ' + off + ': ' + el.textContent.slice(0, 7));
			}
			// Every line but the last is as long as the column.
			if (el.tagName === 'P') {
				const text = document.createRange(), ends = new Map();
				text.selectNodeContents(el);
				for (const rect of text.getClientRects()) {
					const own = parts.findIndex(part => rect.left >= part.left - 1 && rect.left < part.right + 1), row = own + ':' + Math.round((rect.top + rect.bottom) / 2 / line);
					ends.set(row, Math.max(ends.get(row) ?? -Infinity, rect.right - parts[own]?.right));
				}
				const short = [...ends.values()].slice(0, -1).filter(end => end < -32);
				if (short.length) found.push('a short line by ' + short + ': ' + el.textContent.slice(0, 7));
			}
			if (parts.some(part => part.bottom - box.top > tall + 1)) found.push('cut off: ' + el.tagName);
		});
		return found.join('; ');
	})()`
	const folio = `[...document.querySelectorAll('.page-folio')].map(el => el.textContent).filter(Boolean).join(' - ')`
	const first = `(() => {
		const content = document.getElementById('mdpress-leaves').getBoundingClientRect();
		return [...document.querySelectorAll('#main-content > p')].find(p => { const box = p.getClientRects()[0]; return box.left > content.left - 5 && box.left < content.right; })?.textContent.slice(0, 7) || '';
	})()`
	const paged = `document.documentElement.classList.contains('two-pages')`
	press := func(key string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`document.body.dispatchEvent(new KeyboardEvent('keydown', { key: '` + key + `', bubbles: true, cancelable: true }))`)
	}
	poll := func(expression string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](expression)
	}
	// Waits across a change of page, when for a moment there is no document to ask.
	arrive := func(expression string) chromedp.Action[chromedp.Void] {
		return func(ctx context.Context, t *chromedp.Target) (chromedp.Void, error) {
			var ready bool
			var err error
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				if ready, err = chromedp.Evaluate[bool](expression)(ctx, t); err == nil && ready {
					return chromedp.Void{}, nil
				}
			}
			return chromedp.Void{}, fmt.Errorf("never true: %s (last error: %v)", expression, err)
		}
	}

	var offered bool
	var broken, opened, turned, before, narrow, after, sectionShown string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1500, 900),
		chromedp.Navigate(srv.URL+"/one.html"),
		// The script offers the pages once it has measured the window.
		arrive(`!document.getElementById('mdpress-pages').hidden`),
		evalInto(`!`+paged, &offered),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('mdpress-pages').click()`),
		poll(paged),
		evalInto(faults, &broken), evalInto(folio, &opened),
		press("ArrowRight"), press(" "),
		poll(`document.getElementById('mdpress-leaves').scrollLeft > 0 && mdpress.pages.top > 0`),
		chromedp.Sleep(400*time.Millisecond),
		evalInto(folio, &turned), evalInto(first, &before),
		// A narrow window scrolls. Wide again, the same words are shown.
		chromedp.EmulateViewport(900, 900), poll(`!`+paged),
		evalInto(`(() => {
			const more = document.querySelector('.header-more-btn'), item = document.getElementById('mdpress-pages');
			more.click();
			const gone = item.hidden && !item.getClientRects().length;
			more.click();
			return String(gone);
		})()`, &narrow),
		chromedp.EmulateViewport(1500, 900), poll(paged),
		evalInto(first, &after),
	); err != nil {
		t.Fatal(err)
	}
	if !offered {
		t.Error("two pages are on without being asked for")
	}
	if broken != "" {
		t.Errorf("page ends: %s", broken)
	}
	if !strings.HasPrefix(opened, "1 - 2 / ") || !strings.HasPrefix(turned, "5 - 6 / ") {
		t.Errorf("pages %q, after two turns %q", opened, turned)
	}
	if before == "" || after != before || narrow != "true" {
		t.Errorf("place %q, after another width %q; still offered when narrow: %s", before, after, narrow)
	}

	// Past the last page comes the next chapter, and back before its first
	// page the last page of this one.
	var next, back string
	if err := chromedp.Do(ctx,
		press("End"), press("ArrowRight"), arrive(`location.pathname === '/two.html' && !document.querySelector('.is-navigating')`),
		evalInto(folio, &next),
		press("ArrowLeft"), arrive(`location.pathname === '/one.html' && !document.querySelector('.is-navigating')`),
		evalInto(`String(document.querySelector('.page-turn[data-turn="1"]').hidden === false && (`+folio+`).split(' / ').length === 2 &&
			(p => p.at(-2) === p.at(-1))((`+folio+`).split(/ - | \/ /)))`, &back),
		// A section's address opens its page, and the choice is kept.
		chromedp.Navigate("about:blank"), chromedp.Navigate(srv.URL+"/two.html#s45"), arrive(paged),
		evalInto(`(() => { const box = document.getElementById('s45').getBoundingClientRect(), page = document.getElementById('mdpress-leaves').getBoundingClientRect(); return String(box.left >= page.left - 1 && box.right <= page.right + 1); })()`, &sectionShown),
	); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(next, "1 - 2 / ") || back != "true" {
		t.Errorf("next chapter opens at %q; back over its start leads to the last page: %s", next, back)
	}
	if sectionShown != "true" {
		t.Error("a section's address does not open its page")
	}

	// A passage is edited in the pages. The source of a whole chapter takes one
	// column, and paper its own layout.
	var written, editing, resumed, printed string
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#s45 + p').setAttribute('contenteditable', 'true')`),
		chromedp.Sleep(100*time.Millisecond), evalInto(`String(`+paged+`)`, &written),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#s45 + p').removeAttribute('contenteditable');
			document.getElementById('main-content').insertAdjacentHTML('beforeend', '<section class="mdpress-chapter-source"><textarea></textarea></section>')`),
		poll(`!`+paged), evalInto(`String(!document.querySelector('.page-whole, .page-start, [style*="--page-"]:not(html)'))`, &editing),
		// The source changes its height, or is scrolled. That is no reading.
		chromedp.Sleep(200*time.Millisecond), chromedp.Evaluate[chromedp.Void](`window.scrollBy({ top: -400, behavior: 'instant' })`), chromedp.Sleep(250*time.Millisecond),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.mdpress-chapter-source').remove()`),
		poll(paged), evalInto(`(() => { const box = document.getElementById('s45').getBoundingClientRect(), page = document.getElementById('mdpress-leaves').getBoundingClientRect(); return String(box.left >= page.left - 1 && box.right <= page.right + 1); })()`, &resumed),
		chromedp.Func(func(c context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(c, t, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: "print"})
			return err
		}),
		evalInto(`getComputedStyle(document.getElementById('main-content')).columnCount + ' ' + getComputedStyle(document.querySelector('.page-frame')).display`, &printed),
	); err != nil {
		t.Fatal(err)
	}
	if written != "true" {
		t.Error("editing a passage leaves the two pages")
	}
	if editing != "true" || resumed != "true" {
		t.Errorf("the source leaves the pages clean: %s, and returns to them: %s", editing, resumed)
	}
	if printed != "auto none" {
		t.Errorf("on paper: %s", printed)
	}
}

// A chapter of one page stands in the middle, with no empty page beside it,
// and what follows its text never takes a page of its own.
func TestChapterOfOnePage(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN", Copyright: "© 2026"})
	const chapters = 32
	for i := 1; i <= chapters; i++ {
		gen.AddChapter(SiteChapter{Title: fmt.Sprintf("第 %d 节", i), Filename: fmt.Sprintf("c%d.html", i),
			Content: fmt.Sprintf(`<h1 id="c%d">第 %d 节</h1>`, i, i) + strings.Repeat("<p>一行文字。</p>", i)})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	type shape struct {
		Pages, Folios                int
		Alone, Gutter, Next, Foot    bool
		Left, Right, Bottom, Tallest float64
		FootLeft, FootTop, FootEnd   float64
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1500, 900), chromedp.Navigate(srv.URL+"/c1.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`)); err != nil {
		t.Fatal(err)
	}
	var alone, beside, full int
	for i := 1; i <= chapters; i++ {
		if err := chromedp.Do(ctx, chromedp.Navigate(fmt.Sprintf("%s/c%d.html", srv.URL, i)),
			chromedp.Poll[chromedp.Void](`document.readyState === 'complete' && document.documentElement.classList.contains('two-pages')`)); err != nil {
			t.Fatal(err)
		}
		got, err := chromedp.Run(ctx, chromedp.Evaluate[shape](`(() => {
				const content = document.getElementById('main-content'), box = content.getBoundingClientRect(), main = document.querySelector('.main').getBoundingClientRect();
				const seen = el => !!el && el.getClientRects().length > 0, end = el => el.getBoundingClientRect();
				const text = [...content.querySelectorAll(':scope > p')], after = [...content.querySelectorAll('.page-nav')].filter(seen);
				const foot = content.querySelector('.page-foot'), leaves = document.getElementById('mdpress-leaves').getBoundingClientRect();
				return {
					pages: new Set(text.map(p => Math.round(end(p).left))).size,
					folios: [...document.querySelectorAll('.page-folio')].filter(el => el.textContent).length,
					alone: document.documentElement.classList.contains('one-page'), gutter: seen(document.querySelector('.page-gutter')),
					next: seen(content.querySelector('.page-nav .next')), foot: seen(foot),
					footLeft: end(foot).left - end(text.at(-1)).left, footTop: end(foot).top - leaves.top - parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--page-tall')), footEnd: leaves.bottom - end(foot).bottom,
					left: end(text[0]).left - main.left, right: main.right - end(text[0]).right,
					bottom: Math.max(...after.map(el => end(el).left > end(text.at(-1)).right ? 99999 : end(el).bottom), 0) - box.top, tallest: box.height,
				};
			})()`))
		if err != nil {
			t.Fatal(err)
		}
		if got.Alone != (got.Pages == 1) || got.Gutter == got.Alone || (got.Folios == 0) != got.Alone {
			t.Errorf("%d lines: %+v", i, got)
		}
		if got.Alone && (got.Left-got.Right > 1 || got.Right-got.Left > 1) {
			t.Errorf("%d lines are not in the middle: %+v", i, got)
		}
		if got.Bottom > got.Tallest+1 {
			t.Errorf("%d lines: what follows the text is cut off or on another page: %+v", i, got)
		}
		// The footer is below the page the text ends on, in the row of the page
		// numbers. The last one has the credit too, a second line above it.
		top := 0.0
		if i == chapters {
			top = -20
		}
		if !got.Foot || got.FootLeft < -1 || got.FootLeft > 1 || got.FootTop < top || got.FootEnd < 0 {
			t.Errorf("%d lines: the footer is not at the foot of the page: %+v", i, got)
		}
		switch {
		case !got.Alone:
			beside++
		case got.Next || i == chapters:
			alone++
		default:
			full++
		}
	}
	if alone < 10 || full == 0 || beside == 0 {
		t.Errorf("chapters with room to spare %d, that fill the page %d, longer %d", alone, full, beside)
	}
}

// On a page shorter than the window the footer stands at the foot of the
// window, and on a longer one it follows the text.
func TestFooterStandsAtTheFoot(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "One", Filename: "one.html", Content: `<h1 id="one">One</h1>` + strings.Repeat("<p>A line of text.</p>", 80)})
	gen.AddChapter(SiteChapter{Title: "Two", Filename: "two.html", Content: `<h1 id="two">Two</h1><p>A line of text.</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	footer := "© 2026"
	gen.Meta.FooterHTML = &footer
	long := t.TempDir()
	if err := gen.Generate(long); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, dir, page string
		width, height   int64
	}{
		{"short", dir, "two.html", 1440, 900}, {"short on a phone", dir, "two.html", 375, 812}, {"long", long, "one.html", 1440, 900},
	} {
		srv := httptest.NewServer(http.FileServer(http.Dir(tt.dir)))
		var got string
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(tt.width, tt.height), chromedp.Navigate(srv.URL+"/"+tt.page), evalInto(`(() => {
			const foot = document.querySelector('.page-foot'), long = document.documentElement.scrollHeight > innerHeight + 1;
			const above = foot.previousElementSibling, early = foot.getBoundingClientRect().top - above.getBoundingClientRect().bottom;
			scrollTo({ top: 1e6, behavior: 'instant' });
			const left = innerHeight - foot.getBoundingClientRect().bottom;
			return left < 20 || left > 45 ? 'ends ' + left + 'px above the foot of the window' : long && early > 60 ? 'is ' + early + 'px below the text' : String(long);
		})()`, &got)); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if want := fmt.Sprint(tt.name == "long"); got != want {
			t.Errorf("%s: the footer %s, want %s", tt.name, got, want)
		}
	}
}
