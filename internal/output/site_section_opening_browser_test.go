package output

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// A section chosen in the menu is shown in two pages before the rest of its
// chapter is laid out, which takes many times as long. The rest then comes in
// around it, and nothing on the open pages moves.
func TestSectionOpensBeforeItsChapter(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	page := func(file, title string, paragraphs int, children ...SiteChapter) SiteChapter {
		var b strings.Builder
		fmt.Fprintf(&b, `<h1 id="top">%s</h1>`, title)
		for i := 1; i <= paragraphs; i++ {
			if i%6 == 3 {
				fmt.Fprintf(&b, `<h2 id="more-%d">%s的小标题</h2>`, i, title)
			}
			fmt.Fprintf(&b, `<p>%s第 %d 段。%s</p>`, title, i, strings.Repeat("目录里选中的一节先显示出来，同一章的其余部分随后补上。", i%4+1))
		}
		return SiteChapter{Title: title, Filename: file, Content: b.String(), Children: children}
	}
	gen.AddChapter(page("one/index.html", "甲章", 3, page("one/a.html", "甲一", 30)))
	gen.AddChapter(page("two/index.html", "乙章", 3,
		page("two/a.html", "乙一", 45), page("two/b.html", "乙二", 3), page("two/c.html", "乙三", 41), page("two/end.html", "乙末", 2)))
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

	// open follows a link of the menu, and tells what is on the open pages once
	// the section is there and again once all of its chapter is.
	const helpers = `
		window.reading = () => mdpress.sections.file(document.getElementById('main-content'));
		window.until = async done => { for (let i = 0; i < 400 && !done(); i++) await new Promise(r => setTimeout(r, 15)); return done(); };
		window.whole = n => () => mdpress.sections.all.length === n;
		window.lines = () => {
			const edge = document.getElementById('mdpress-leaves').getBoundingClientRect();
			return [...document.querySelectorAll('#mdpress-leaves > .content > :is(h1, h2, p)')].flatMap(el => [...el.getClientRects()]
				.filter(box => box.left > edge.left - 5 && box.right < edge.right + 5)
				.map(box => el.textContent.slice(0, 8) + [box.left - edge.left, box.top - edge.top, box.height].map(Math.round))).join(' ');
		};
		window.folio = () => [...document.querySelectorAll('.page-folio')].map(el => el.textContent).join('');
		window.open_ = async (file, sections) => {
			document.querySelector('.nav-chapter[data-file="' + file + '"]').click();
			if (!await until(() => reading() === file)) return 'not opened';
			const early = mdpress.sections.all.length, first = lines(), number = folio();
			if (!await until(whole(sections))) return 'the chapter never came in';
			await new Promise(r => setTimeout(r, 100));
			if (early >= sections) return 'the whole chapter was laid out first';
			if (number) return 'numbered too early: ' + number;
			if (!folio()) return 'no page numbers';
			if (!/^[^ ]*?\D0,0,/.test(first)) return 'does not start the pages: ' + first.slice(0, 80);
			return lines() === first ? '' : 'moved from ' + first.slice(0, 200) + ' to ' + lines().slice(0, 200);
		};
		true`
	var ready bool
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1500, 900), chromedp.Navigate(srv.URL+"/one/a.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`), chromedp.Navigate(srv.URL+"/one/index.html"),
		chromedp.Poll[chromedp.Void](`document.documentElement.classList.contains('two-pages') && mdpress.sections.all.length === 2`, chromedp.WithPollingTimeout(8*time.Second)),
		evalInto(helpers, &ready)); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ name, script string }{
		{"a section in the middle", `open_('two/b.html', 5)`},
		{"back in the other chapter", `(async () => { history.back(); return await until(() => reading() === 'one/index.html' && whole(2)()) ? '' : reading(); })()`},
		// One page long, with nothing after it: it stays on the left page.
		{"the last section", `open_('two/end.html', 5)`},
		{"turning back from it", `(async () => {
			document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true, cancelable: true }));
			// It started the pages. How much of the one before fits is up to the font.
			return await until(() => lines().includes('乙三第')) ? '' : lines().slice(0, 200);
		})()`},
		// Back and Forward lead to the pages as they were.
		{"Back and Forward", `(async () => {
			document.querySelector('.nav-chapter[data-file="one/a.html"]').click();
			await until(() => reading() === 'one/a.html' && whole(2)());
			const failed = await open_('two/c.html', 5);
			if (failed) return failed;
			document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, cancelable: true }));
			const before = lines();
			history.back();
			if (!await until(() => reading() === 'one/a.html' && whole(2)())) return 'Back leads to ' + reading();
			history.forward();
			if (!await until(() => reading() === 'two/c.html' && whole(5)())) return 'Forward leads to ' + reading();
			await new Promise(r => setTimeout(r, 200));
			return lines() === before ? '' : 'other pages: ' + lines().slice(0, 200) + ' not ' + before.slice(0, 200);
		})()`},
		// The rest waits for an open edit, and comes in once that is closed.
		{"an edit before the rest is there", `(async () => {
			document.querySelector('.nav-chapter[data-file="one/a.html"]').click();
			await until(() => reading() === 'one/a.html' && whole(2)());
			document.querySelector('.nav-chapter[data-file="two/c.html"]').click();
			await until(() => reading() === 'two/c.html');
			const edit = document.querySelector('#main-content > p');
			edit.setAttribute('contenteditable', 'true');
			await new Promise(r => setTimeout(r, 1200));
			if (mdpress.sections.all.length === 5) return 'the rest came in around an open edit';
			edit.removeAttribute('contenteditable');
			return await until(whole(5)) ? '' : 'the rest never came in';
		})()`},
		// A rebuilt book leaves the reader where they are.
		{"a rebuild before the rest is there", `(async () => {
			document.querySelector('.nav-chapter[data-file="one/a.html"]').click();
			await until(() => reading() === 'one/a.html' && whole(2)());
			document.querySelector('.nav-chapter[data-file="two/b.html"]').click();
			await until(() => reading() === 'two/b.html');
			const before = lines();
			if (whole(5)()) return 'the whole chapter was laid out first';
			window.__mdpressLiveReload();
			if (!await until(whole(5))) return 'the rest never came in';
			await new Promise(r => setTimeout(r, 300));
			return lines() === before ? '' : 'moved to ' + lines().slice(0, 200);
		})()`},
	} {
		var got string
		if err := chromedp.Do(ctx, evalInto(step.script, &got, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got != "" {
			t.Errorf("%s: %s", step.name, got)
		}
	}

	// Where the rest takes long, a turn back waits for it, and leads to the
	// pages before the section, not to the end of the chapter.
	if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/one/index.html"),
		chromedp.Poll[chromedp.Void](`document.documentElement.classList.contains('two-pages') && mdpress.sections.all.length === 2`, chromedp.WithPollingTimeout(8*time.Second)),
		evalInto(helpers, &ready)); err != nil {
		t.Fatal(err)
	}
	slow.Store(int64(300 * time.Millisecond))
	for _, step := range []struct{ name, script string }{
		{"turning back before the rest is there", `
			await opened('two/c.html');
			key('ArrowLeft');
			if (!await until(whole(5))) return 'the rest never came in';
			await pause(300);
			return lines().includes('乙一第 45 段') || lines().includes('乙二') ? '' : 'turned to ' + lines().slice(0, 200);`},
		// The reader went back to the title meanwhile, and is left there.
		{"a turn that is no longer wanted", `
			await opened('two/c.html');
			const before = lines();
			key('ArrowLeft');
			document.querySelector('.nav-chapter[data-file="two/c.html"]').click();
			if (!await until(whole(5))) return 'the rest never came in';
			await pause(300);
			return lines() === before ? '' : 'turned to ' + lines().slice(0, 200);`},
		// One column and back does not stop what is on its way.
		{"one column meanwhile", `
			await opened('two/c.html');
			document.getElementById('mdpress-pages').click();
			document.getElementById('mdpress-pages').click();
			key('ArrowLeft');
			if (!await until(whole(5))) return 'the rest never came in';
			await pause(300);
			return lines().includes('乙一第 45 段') || lines().includes('乙二') ? '' : 'the turn was lost: ' + lines().slice(0, 200);`},
	} {
		var got string
		if err := chromedp.Do(ctx, evalInto(`(async () => {
			const pause = ms => new Promise(r => setTimeout(r, ms));
			const key = name => document.body.dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true, cancelable: true }));
			const opened = async file => {
				document.querySelector('.nav-chapter[data-file="' + file + '"]').click();
				if (!await until(() => reading() === file)) throw Error('not opened');
				if (whole(5)()) throw Error('nothing was pending');
			};
			`+step.script+`
		})()`, &got, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got != "" {
			t.Errorf("%s: %s", step.name, got)
		}
		if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/one/index.html"),
			chromedp.Poll[chromedp.Void](`document.documentElement.classList.contains('two-pages') && mdpress.sections.all.length === 2`, chromedp.WithPollingTimeout(8*time.Second)),
			evalInto(helpers, &ready)); err != nil {
			t.Fatal(err)
		}
	}
}
