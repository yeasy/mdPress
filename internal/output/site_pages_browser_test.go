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
		const content = document.getElementById('main-content').getBoundingClientRect();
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
		poll(`Math.abs(document.getElementById('main-content').scrollLeft / 2 % 1) < 1 && mdpress.pages.top > 0`),
		chromedp.Sleep(400*time.Millisecond),
		evalInto(folio, &turned), evalInto(first, &before),
		// A narrow window scrolls. Wide again, the same words are shown.
		chromedp.EmulateViewport(900, 900), poll(`!`+paged),
		evalInto(`String(document.getElementById('mdpress-pages').hidden)`, &narrow),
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
		evalInto(`(() => { const box = document.getElementById('s45').getBoundingClientRect(), page = document.getElementById('main-content').getBoundingClientRect(); return String(box.left >= page.left - 1 && box.right <= page.right + 1); })()`, &sectionShown),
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
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.mdpress-chapter-source').remove()`),
		poll(paged), evalInto(`(() => { const box = document.getElementById('s45').getBoundingClientRect(), page = document.getElementById('main-content').getBoundingClientRect(); return String(box.left >= page.left - 1 && box.right <= page.right + 1); })()`, &resumed),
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
