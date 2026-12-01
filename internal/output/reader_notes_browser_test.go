package output

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// Exercise the emitted scripts and real DOM, including a first chapter also
// rendered at index.html and the second chapter in a different directory.
func TestSiteReaderNotesAcrossChapters(t *testing.T) {
	dir := t.TempDir()
	g := NewSiteGenerator(SiteMeta{Title: "Field Guide", Language: "en-US", Version: "v2"})
	g.AddChapter(SiteChapter{Title: "First", Filename: "guide/first.html",
		Content: `<h1>First</h1><h2 id="install">Install</h2><p id="one">Start <strong>with</strong> <a href="#install">this</a> <code>line</code>.</p>`})
	g.AddChapter(SiteChapter{Title: "Second", Filename: "deep/second.html",
		Content: `<h1>Second</h1><p id="two">More notes.</p>`})
	if err := g.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	waitForFocusedMark := func(selector string) {
		t.Helper()
		// Navigation replaces the document. A node query started on the old
		// page can retain its old root while the new document already has focus.
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
			var focused bool
			if err := chromedp.Do(ctx, evalInto(fmt.Sprintf("document.activeElement.matches(%q)", selector), &focused)); err == nil && focused {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("the browser did not focus %s", selector)
	}
	clickToChapter := func(buttonSelector, markSelector string) {
		t.Helper()
		// A cross-chapter click destroys the JavaScript execution context.
		// Dispatch browser input separately so the probe can return first.
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(buttonSelector))); err != nil {
			t.Fatalf("click %s: %v", buttonSelector, err)
		}
		waitForFocusedMark(markSelector)
	}
	navigate := func(path string) {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+path), chromedp.WaitReady(chromedp.CSS(".reader-selection-tools"))); err != nil {
			t.Fatal(err)
		}
	}
	probe := func(js string) {
		t.Helper()
		var got string
		script := `(async () => {
			const assert = (v, msg) => { if (!v) throw Error(msg); };
			const tick = () => new Promise(requestAnimationFrame);
			const click = text => {
				const b = [...document.querySelectorAll('#reader-panel-body button')].find(b => b.textContent === text);
				assert(b, 'missing button: ' + text); b.click();
			};
			async function select(selector,action) {
				const r = document.createRange(); r.selectNodeContents(document.querySelector(selector));
				const sel = getSelection(); sel.removeAllRanges(); sel.addRange(r);
				document.dispatchEvent(new Event('selectionchange')); await tick(); await tick();
				const tools = document.querySelector('.reader-selection-tools');
				assert(!tools.hidden, 'toolbar is hidden'); tools.querySelector('[data-action="'+action+'"]').click();
			}
		` + js + `
			return 'ok';
		})()`
		err := chromedp.Do(ctx, evalInto(script, &got, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }))
		if err != nil || got != "ok" {
			t.Fatalf("reader probe: %q, %v", got, err)
		}
	}
	navigate("/index.html")
	probe(`
		const p = document.querySelector('#one');
		p.focus();
		const caret = document.createRange(); caret.selectNodeContents(p); caret.collapse(true);
		getSelection().removeAllRanges(); getSelection().addRange(caret);
		for (let n = 0; n < 5; n++) p.dispatchEvent(new KeyboardEvent('keydown', {key:'ArrowRight', shiftKey:true, bubbles:true, cancelable:true}));
		await tick(); await tick();
		assert(getSelection().toString() === 'Start' && mdpressReader.chapterId === 'guide/first.html', 'keyboard selection triggered page navigation');
		const strong = document.querySelector('#one strong'), link = document.querySelector('#one a');
		await select('#one','note');
		const field = document.querySelector('.reader-note-input'); field.value = 'Carry this annotation.';
		field.dispatchEvent(new Event('input')); click('Save note');
		assert(document.querySelector('#one strong') === strong && document.querySelector('#one a') === link, 'authored inline nodes replaced');
		assert(link.href.endsWith('#install') && !link.querySelector('[role=button]'), 'marked link no longer navigates');
		assert(document.querySelector('#one').textContent === 'Start with this line.', 'body text changed');
		assert(document.querySelector('.reader-margin-note'), 'missing margin entry');
		assert(window.mdpressNotes.bookmark(), 'could not bookmark chapter');
		await tick();
	`)
	navigate("/deep/second.html")
	probe(`
		await select('#two','highlight');
		window.mdpressNotes.list();
		assert(document.querySelector('#reader-panel-body').textContent.includes('Carry this annotation.'), 'lost note across chapters');
		assert(!window.mdpressNotes.isBookmarked(), 'wrong bookmarked chapter');
		let download;
		const makeURL = URL.createObjectURL.bind(URL);
		URL.createObjectURL = blob => { download = blob; return makeURL(blob); };
		document.addEventListener('click', e => { if (e.target.download) e.preventDefault(); }, {capture:true});
		click('Export Markdown');
		const md = await download.text();
		assert(md.includes('Start with this line.') && md.includes('Carry this annotation.') && md.includes('guide/first.html#install') && md.includes('Chapter bookmark'), 'incomplete Markdown export: '+md);
	`)
	clickToChapter("#reader-panel-body button.reader-primary", "#one mark")
	probe(`
		assert(window.mdpressNotes.isBookmarked(), 'canonical chapter and first-page alias diverged');
		assert(document.querySelector('.reader-reread-progress').textContent === 'Highlight 1 / 2', 'incorrect reading order');
	`)
	clickToChapter(".reader-reread-bar button:nth-of-type(2)", "#two mark")
	probe(`
		assert(document.querySelector('.reader-reread-progress').textContent === 'Highlight 2 / 2', 'incorrect next highlight');
		document.querySelectorAll('.reader-reread-bar button')[2].click();
		assert(document.querySelector('.reader-reread-bar').hidden, 'reread mode did not end');
		document.querySelector('#two mark').click(); click('Delete mark');
		assert(!document.querySelector('#two mark'), 'deleted highlight retained');
	`)
	navigate("/guide/first.html")
	probe(`
		const meta = document.querySelector('[data-reader-chapter]');
		assert(window.mdpressNotes.isBookmarked() && document.querySelector('#one mark'), 'original edition missing data');
		meta.dataset.readerVersion = 'v3';
		document.dispatchEvent(new Event('reader-page-change'));
		assert(!window.mdpressNotes.isBookmarked() && !document.querySelector('#one mark'), 'edition leaked into live refresh');
		meta.dataset.readerVersion = 'v2';
		document.dispatchEvent(new Event('reader-page-change'));
		assert(window.mdpressNotes.isBookmarked() && document.querySelector('#one mark'), 'original edition could not be restored');
	`)
}
