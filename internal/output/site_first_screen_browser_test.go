package output

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// The page's script names the language of a code block and, on a touch screen,
// puts a button after each link. The text must not move when it does, and a
// button stays on the line of its link, also at the end of a paragraph.
func TestFirstScreenKeepsItsPlaceOnTouch(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "zh-CN"})
	links := strings.Repeat(`<a href="two.html">linked chapter</a> and `, 9)
	gen.AddChapter(SiteChapter{Title: "One", Filename: "one.html", Content: `<h1 id="one">One</h1><p id="links">` + links + `more.</p>` +
		`<pre data-lang="sh"><code>ls</code></pre><p id="after">After the code.</p>` +
		`<p id="phrases">本章先介绍版本号的含义、依赖版本的选择，以及如何用锁文件固定选定的版本，再讨论哪些服务应该一起发布，最后说明站点之间的差异应当写在哪里、由谁来维护，以及怎样在上线之前逐项核对，见<a href="two.html">版本</a></p>`})
	gen.AddChapter(SiteChapter{Title: "Two", Filename: "two.html", Content: `<h1 id="two">Two</h1><p>Text.</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".js") {
			time.Sleep(200 * time.Millisecond) // The page shows first.
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx := newBrowser(t)
	// Where the lines end differs with the letters of a system: at some widths
	// one ends right after a link.
	for _, width := range []int64{390, 449, 495, 541, 600, 656, 702, 768, 820} {
		var before, after, alone string
		const place = `['links', 'after'].map(id => { const box = document.getElementById(id).getBoundingClientRect(); return Math.round(box.top) + '+' + Math.round(box.height); }).join()`
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 900, chromedp.EmulateMobile, chromedp.EmulateTouch),
			chromedp.Navigate(srv.URL+"/one.html"), waitUntil(`!!document.querySelector('#phrases .reader-preview-toggle')`), chromedp.Sleep(200*time.Millisecond),
			evalInto(place, &after),
			evalInto(`[...document.querySelectorAll('.content .reader-preview-toggle')].filter(button => {
				const link = [...button.previousElementSibling.getClientRects()].pop();
				return button.getBoundingClientRect().top > link.bottom;
			}).map(button => button.parentElement.id).join()`, &alone),
			// The page as it was before the script.
			chromedp.Evaluate[chromedp.Void](`(async () => {
				const page = new DOMParser().parseFromString(await (await fetch(location.href)).text(), 'text/html');
				document.querySelector('.content').replaceWith(page.querySelector('.content'));
				document.documentElement.setAttribute('data-previews-wait', '');
			})()`, chromedp.EvalAwaitPromise),
			evalInto(place, &before)); err != nil {
			t.Fatal(err)
		}
		if before != after {
			t.Errorf("%dpx: the text is at %s before the script and at %s after", width, before, after)
		}
		if alone != "" {
			t.Errorf("%dpx: a button has a line to itself in %s", width, alone)
		}
	}
}

// Chinese text is shown once its lines are chosen, so it does not move. When
// the script takes long, the text does not wait for it.
func TestChineseTextWaitsForItsLinesOnlyBriefly(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "一", Filename: "one.html", Content: `<h1 id="one">一</h1><p>` + strings.Repeat("本章先介绍版本号的含义、依赖版本的选择，以及如何用锁文件固定选定的版本。", 6) + `</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	ctx := newBrowser(t)
	// Each frame is looked at, for the first that shows the text. Without the
	// time limit the text waits for the script, however slow the machine is.
	if err := chromedp.Do(ctx, chromedp.Func(func(c context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(c, target, cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{
			Source: `const later = window.setTimeout;
				window.setTimeout = (run, ms, ...rest) => {
					if (document.documentElement?.hasAttribute('data-phrases-wait') && window.lineDelay === undefined) {
						window.lineDelay = ms;
						if (location.search === '?slow=false') return 0;
					}
					return later(run, ms, ...rest);
				};
				requestAnimationFrame(function look() {
					const text = document.querySelector('.content p');
					if (!text) return requestAnimationFrame(look);
					window.firstTextFrame = true;
					if (getComputedStyle(text).visibility !== 'visible') return requestAnimationFrame(look);
					window.shownText = text.querySelector('.phrase-set') || text.matches('.phrase-set') ? 'with its lines' : 'before its lines';
				});`})
		return err
	})); err != nil {
		t.Fatal(err)
	}
	for _, slow := range []bool{false, true} {
		// A new origin keeps Chrome from reusing the previous script. Hold
		// the response through the first frame with text in the DOM, or
		// through the first visible frame when the script is slow.
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ".js") {
				<-release
			}
			files.ServeHTTP(w, r)
		}))
		defer srv.Close()
		frame := "window.firstTextFrame"
		if slow {
			frame = "window.shownText"
		}
		err := chromedp.Do(ctx, chromedp.EmulateViewport(768, 900),
			// Does not wait for the page to load, as Navigate does.
			chromedp.Func(func(c context.Context, target *chromedp.Target) error {
				_, err := cdp.Call(c, target, cdppage.Navigate, cdppage.NavigateParams{URL: srv.URL + "/one.html?slow=" + strconv.FormatBool(slow)})
				return err
			}),
			waitUntil(`location.search === '?slow=`+strconv.FormatBool(slow)+`' && `+frame))
		close(release)
		if err != nil {
			t.Fatal(err)
		}
		var shown string
		var delay int
		if err := chromedp.Do(ctx, waitUntil("window.shownText"), evalInto(`window.lineDelay || 0`, &delay), evalInto(`window.shownText`, &shown)); err != nil {
			t.Fatal(err)
		}
		if delay != 150 {
			t.Errorf("script fallback set to %dms, want 150ms", delay)
		}
		if want := map[bool]string{false: "with its lines", true: "before its lines"}[slow]; shown != want {
			t.Errorf("slow script %t: the text is shown %s, want %s", slow, shown, want)
		}
	}
}

// Without scripts a phone still gets to the other pages, and wide content
// scrolls by itself.
func TestPhoneReadsWithoutScripts(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "en-US"})
	wide := strings.Repeat("<td>ConfigurationValue</td>", 9)
	gen.AddChapter(SiteChapter{Title: "One", Filename: "one.html", Content: `<h1 id="one">One</h1><table><tbody><tr>` + wide + `</tr></tbody></table><pre><code>` + strings.Repeat("mdpress build ", 30) + `</code></pre>`})
	gen.AddChapter(SiteChapter{Title: "Two", Filename: "two.html", Content: `<h1 id="two">Two</h1>`,
		Children: []SiteChapter{{Title: "Inner", Filename: "inner.html", Content: `<h1 id="inner">Inner</h1>`}}})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	// What a build in several languages puts into the slot of the menu.
	file := filepath.Join(dir, "one.html")
	page, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	page = bytes.Replace(page, []byte(`<template id="mdpress-language-menu" hidden></template>`),
		[]byte(`<nav class="header-languages" aria-label="Language"><span>English</span><a href="../zh/one.html">中文</a></nav>`), 1)
	if err := os.WriteFile(file, page, 0o600); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Width                                 int
		Language, Next, Inner, Toggle, Search bool
	}
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(375, 812),
		chromedp.Func(func(c context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(c, t, emulation.SetScriptExecutionDisabled, emulation.SetScriptExecutionDisabledParams{Value: true})
			return err
		}),
		chromedp.Navigate(siteFileURL(dir, "one.html", "")), chromedp.WaitReady("body"),
		evalInto(`(() => {
			const seen = s => { const e = document.querySelector(s), r = e?.getBoundingClientRect(); return !!r && r.width > 0 && r.height > 0 && r.left >= 0 && r.right <= 375 && getComputedStyle(e).visibility === 'visible'; };
			return {Width: document.documentElement.scrollWidth, Language: seen('.header-languages a'), Next: seen('.sidebar a[href="two.html"]'),
				Inner: seen('.sidebar a[href="inner.html"]'), Toggle: seen('.sidebar-toggle'), Search: seen('.header-search-btn')};
		})()`, &got)); err != nil {
		t.Fatal(err)
	}
	if got.Width > 375 || !got.Language || !got.Next || !got.Inner || got.Toggle || got.Search {
		t.Errorf("a phone without scripts shows %+v, want a page 375 wide with the languages and the contents, and no button that does nothing", got)
	}
}
