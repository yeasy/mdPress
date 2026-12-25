package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
	g.AddChapter(SiteChapter{Title: "Second", TitleAnchor: "second", Filename: "deep/第二 章.html",
		Content: `<p id="two">More notes.</p><p id="draft">An unfinished thought.</p>`})
	if err := g.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	clickToChapter := func(selector, condition string) {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(selector)),
			chromedp.Poll[chromedp.Void](condition, chromedp.WithPollingTimeout(6*time.Second))); err != nil {
			t.Fatalf("click %s: %v", selector, err)
		}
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
				document.dispatchEvent(new Event('selectionchange'));
				const tools = document.querySelector('.reader-selection-tools');
				for (const end = performance.now() + 3000; tools.hidden && performance.now() < end;) await tick();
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
	navigate("/deep/第二 章.html")
	probe(`
		await select('#two','highlight');
		await select('#draft','note');
		const field = document.querySelector('.reader-note-input'); field.value = 'Continue later.';
		field.dispatchEvent(new Event('input'));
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
		assert(md.includes('\n> Start with this line.\n\nCarry this annotation.\n'), 'the note does not follow its passage: '+md);
		assert(md.indexOf('\n## [First]') < md.indexOf('\n### [Install]') && md.indexOf('\n### [Install]') < md.indexOf('\n## [Second]'), 'not in chapters and sections: '+md);
		assert(decodeURI(md).includes('deep/第二 章.html>)') && !md.includes('Second ·') && !md.includes('Continue later.'), 'wrong title or draft exported: '+md);
	`)
	clickToChapter("#reader-panel-body button.reader-primary", `document.activeElement.matches('#one mark')`)
	probe(`
		assert(window.mdpressNotes.isBookmarked(), 'canonical chapter and first-page alias diverged');
		assert(document.querySelector('.reader-reread-progress').textContent === 'Highlight 1 / 2', 'incorrect reading order');
	`)
	clickToChapter(".reader-reread-bar button:nth-of-type(2)", `document.activeElement.matches('#two mark')`)
	probe(`
		assert(document.querySelector('.reader-reread-progress').textContent === 'Highlight 2 / 2', 'incorrect next highlight');
		document.querySelectorAll('.reader-reread-bar button')[2].click();
		assert(document.querySelector('.reader-reread-bar').hidden, 'reread mode did not end');
		document.querySelector('#two mark').click(); click('Delete mark');
		assert(!document.querySelector('#two mark'), 'deleted highlight retained');
		click('Continue writing');
		assert(document.querySelector('.reader-note-input').value === 'Continue later.', 'rereading lost the draft');
		window.mdpressNotes.list();
		const link = document.querySelector('#reader-panel-body a');
		assert(link.pathname === '/guide/first.html', 'bookmark lost its native link');
		let intercepted;
		link.addEventListener('click', e => { intercepted = e.defaultPrevented; e.preventDefault(); }, {once:true});
		link.dispatchEvent(new MouseEvent('click', {ctrlKey:true, bubbles:true, cancelable:true}));
		assert(intercepted === false, 'modified bookmark click intercepted');
	`)
	clickToChapter("#reader-panel-body a", `!!document.querySelector('#one mark')`)
	probe(`
		assert(document.querySelector('#reader-panel').hidden, 'bookmark did not close the notes panel');
		window.mdpressNotes.list(); click('Continue writing');
		assert(document.querySelector('.reader-note-input').value === 'Continue later.', 'bookmark lost the draft');
		window.mdpressNotes.list(); click('Go to passage'); await tick();
		assert(location.hash.startsWith('#mdpress-mark-') && document.activeElement.matches('#one mark'), 'wrong same-chapter passage');
		mdpressReader.article.style.minHeight = '2200px';
		window.scrollTo({top:700, behavior:'instant'});
		window.mdpressNotes.list(); click('Reread highlights'); await tick();
		assert(scrollY < 700, 'reread did not focus the passage');
		await new Promise(resolve => { window.addEventListener('hashchange', resolve, {once:true}); history.back(); });
		await tick();
		assert(scrollY === 700, 'returning to a note lost the reading position: ' + scrollY);
		window.mdpressNotes.list(); click('Go to passage'); await tick();
		assert(scrollY < 700 && document.activeElement.matches('#one mark'), 'reopening the same note did not refocus it');
		window.mdpressNotes.list(); click('Reread highlights');
		document.querySelector('.page-toc-nav a').click(); await tick();
		assert(location.hash === '#install' && document.querySelector('.reader-reread-bar').hidden, 'outline left rereading active');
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

func TestSiteReaderNotesFollowSection(t *testing.T) {
	dir := t.TempDir()
	g := NewSiteGenerator(SiteMeta{Title: "Field Guide", Language: "en-US"})
	g.AddChapter(SiteChapter{Title: "First", Filename: "first.html", Content: `<h1>First</h1>
		<h2 id="同名">Learn <em>C#</em></h2><p id="first">Same words.</p>
		<h2 id="同名-2">Learn <em>C#</em></h2><p id="second">Same words.</p>`})
	if err := g.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	var label string
	var followed, ambiguous bool
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/first.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-selection-tools")),
		evalInto(`(() => {
			const p = document.getElementById('second');
			getSelection().selectAllChildren(p);
			return mdpressReader.headingFor(p).label;
		})()`, &label),
		chromedp.Click(chromedp.CSS(".reader-selection-tools [data-action=highlight]")),
		evalInto(`(() => {
			document.getElementById('first').insertAdjacentHTML('beforebegin','<p>New paragraph.</p>');
			mdpressNotes.refresh();
			return !!document.querySelector('#second mark.reader-mark') && !document.querySelector('#first mark');
		})()`, &followed),
		evalInto(`(() => {
			document.getElementById('second').insertAdjacentHTML('beforebegin','<p>Same words.</p>');
			mdpressNotes.refresh();
			return !!document.querySelector('mark.reader-mark');
		})()`, &ambiguous),
	); err != nil {
		t.Fatal(err)
	}
	if label != "Learn C#" || !followed || ambiguous {
		t.Fatalf("heading %q, highlighted original section=%v, highlighted ambiguous quote=%v", label, followed, ambiguous)
	}
}

// The page joins Chinese lines that were only wrapped in the source. Text
// highlighted when it still showed the line break is found all the same.
func TestSiteReaderNotesFollowJoinedLines(t *testing.T) {
	dir := t.TempDir()
	g := NewSiteGenerator(SiteMeta{Title: "Field Guide", Language: "zh-CN"})
	g.AddChapter(SiteChapter{Title: "First", Filename: "first.html", Content: "<h1>First</h1><p id=\"wrapped\">每个人都可\n以得到（同样）的结果。</p>"})
	if err := g.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	var before, after string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/first.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-selection-tools")),
		evalInto(`(() => {
			document.querySelectorAll('#wrapped .phrase-break').forEach(mark => mark.remove());
			const p = document.getElementById('wrapped');
			p.normalize();
			const at = p.firstChild.data.indexOf('都可'), range = document.createRange();
			range.setStart(p.firstChild, at);
			range.setEnd(p.firstChild, p.firstChild.data.indexOf('的结果'));
			getSelection().removeAllRanges();
			getSelection().addRange(range);
			return getSelection().rangeCount + '';
		})()`, &before),
		chromedp.Click(chromedp.CSS(".reader-selection-tools [data-action=highlight]")),
		evalInto(`(() => {
			const p = document.getElementById('wrapped');
			p.textContent = '新加的一句。每个人都可以得到（同样）的结果。';
			mdpressNotes.refresh();
			return [...p.querySelectorAll('mark.reader-mark')].map(mark => mark.textContent).join('');
		})()`, &after),
	); err != nil {
		t.Fatal(err)
	}
	if after != "都可以得到（同样）" {
		t.Fatalf("highlighted %q after the lines were joined", after)
	}
}

// The icons for selected text stay out of the way: they come after the pointer
// is released, stand in the margin, and offer to copy any text of the chapter,
// also where it cannot be marked.
func TestSiteSelectionToolsStayQuiet(t *testing.T) {
	dir := t.TempDir()
	g := NewSiteGenerator(SiteMeta{Title: "Field Guide", Language: "en-US"})
	g.AddChapter(SiteChapter{Title: "First", Filename: "first.html", Content: `<h1>First</h1>
		<p id="first">` + strings.Repeat("Enough words to fill several lines of the column. ", 12) + `</p><ul><li id="item">An item of a list.</li></ul>`})
	if err := g.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	var got string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1400, 900),
		chromedp.Navigate(srv.URL+"/first.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-selection-tools")),
		evalInto(`(async () => {
			const tools = document.querySelector('.reader-selection-tools'), wait = ms => new Promise(done => setTimeout(done, ms));
			const shown = () => [...tools.children].filter(b => !b.hidden).map(b => b.dataset.action).join();
			const p = document.getElementById('first'), out = [];
			let copied;
			mdpress.copyText = (text, done) => { copied = text; done(); };
			p.dispatchEvent(new PointerEvent('pointerdown', {bubbles: true}));
			const range = document.createRange();
			range.setStart(p.firstChild, 7); range.setEnd(p.firstChild, 12);
			getSelection().removeAllRanges(); getSelection().addRange(range);
			await wait(500);
			if (!tools.hidden) out.push('shown while selecting');
			p.dispatchEvent(new PointerEvent('pointerup', {bubbles: true}));
			await wait(500);
			if (tools.hidden || shown() !== 'copy,highlight,note') out.push('offers ' + shown());
			const box = tools.getBoundingClientRect(), text = document.createRange();
			text.selectNodeContents(p);
			if ([...text.getClientRects()].some(r => r.right > box.left && r.left < box.right && r.bottom > box.top && r.top < box.bottom)) out.push('covers the text');
			tools.querySelector('[data-action=copy]').click();
			if (copied !== 'words' || getSelection().toString() !== 'words') out.push('copied ' + copied);
			await wait(1100);
			if (!tools.hidden) out.push('stays after copying');
			getSelection().selectAllChildren(document.getElementById('item'));
			await wait(500);
			if (tools.hidden || shown() !== 'copy') out.push('a list item offers ' + shown());
			return out.join('; ');
		})()`, &got, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
	); err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Error(got)
	}
}
