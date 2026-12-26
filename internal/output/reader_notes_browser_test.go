package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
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
				const b = [...document.querySelectorAll('.reader-note-bubble button, #reader-panel-body button')].find(b => b.textContent === text);
				assert(b, 'missing button: ' + text); b.click();
			};
			async function select(selector,action) {
				const r = document.createRange(); r.selectNodeContents(document.querySelector(selector));
				const sel = getSelection(); sel.removeAllRanges(); sel.addRange(r);
				document.dispatchEvent(new Event('selectionchange'));
				const tools = document.querySelector('.reader-selection-tools');
				for (const end = performance.now() + 3000; tools.hidden && performance.now() < end;) await tick();
				// Shown already for other words, it follows the selection a frame later.
				await tick(); await tick();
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
		assert(document.querySelector('#one mark.note-end') && document.querySelector('.reader-note-bubble').hidden && document.querySelector('#reader-panel').hidden, 'the note did not close on its passage');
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
		document.querySelector('#two mark').click();
		document.querySelector('.reader-selection-tools [data-action=highlight]').click();
		assert(!document.querySelector('#two mark') && document.querySelector('#reader-panel').hidden, 'removed highlight retained');
		window.mdpressNotes.list();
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

// A draft can become a highlight before it is finished. The same mark
// can then be edited from both the list and a second tab.
func TestReaderNoteDraftAndConcurrentChanges(t *testing.T) {
	srv := httptest.NewServer(http.FileServer(http.Dir(browserTestSite(t))))
	defer srv.Close()
	first := newBrowser(t)
	open := chromedp.Steps(
		chromedp.EmulateViewport(1440, 900), chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-selection-tools")),
		chromedp.Evaluate[chromedp.Void](`
			window.choose = () => getSelection().selectAllChildren(document.querySelector('.content > p'));
			window.press = text => [...document.querySelectorAll('#reader-panel button, .reader-note-bubble button')].find(b => b.textContent === text).click();
			window.write = text => {
				const input = document.querySelector('.reader-note-input');
				input.value = text; input.dispatchEvent(new Event('input'));
			};
			window.notes = () => Object.keys(localStorage).filter(k => k.startsWith('mdpress:reader-notes:')).map(k => JSON.parse(localStorage[k]).body);
		`))
	run := func(js string) chromedp.Action[chromedp.Void] { return chromedp.Evaluate[chromedp.Void](js) }
	if err := chromedp.Do(first, open,
		run(`choose()`), chromedp.Click(chromedp.CSS(".reader-selection-tools [data-action=note]")),
		run(`write('first draft')`), browsertest.Keys(kb.Escape),
		run(`choose()`), chromedp.Click(chromedp.CSS(".reader-selection-tools [data-action=highlight]")),
		run(`mdpressNotes.list(); press('Continue writing'); press('Save note');
			if (notes().length !== 1 || notes()[0] !== 'first draft' || !document.querySelector('mark.note-end') ||
				document.querySelectorAll('.reader-note-card').length !== 1) throw Error('duplicate passage: ' + notes())`),
	); err != nil {
		t.Fatalf("reopen the highlighted draft: %v", err)
	}
	second, closeTab := chromedp.NewContext(first)
	defer closeTab()
	if err := chromedp.Do(second, open, run(`mdpressNotes.list()`)); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(first, run(`press('Edit note'); write('second version'); press('Save note')`)); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(second,
		chromedp.Poll[chromedp.Void](`document.querySelector('.reader-notes-list')?.textContent.includes('second version')`),
		run(`press('Edit note');
			if (document.querySelector('.reader-note-input').value !== 'second version') throw Error('stale note');
			write('unfinished in tab two')`)); err != nil {
		t.Fatalf("an open list should offer the latest text: %v", err)
	}
	if err := chromedp.Do(first, run(`press('Edit note'); write('newer edit'); press('Save note')`)); err != nil {
		t.Fatal(err)
	}
	// What one tab stores reaches the other a moment later.
	if err := chromedp.Do(second, chromedp.Poll[chromedp.Void](`notes()[0] === 'newer edit'`), run(`press('Save note');
			if (notes()[0] !== 'newer edit' || document.querySelector('.reader-note-input')?.value !== 'unfinished in tab two' ||
				!document.querySelector('#reader-panel [role=alert]')?.textContent.includes('newer edit')) throw Error('lost a concurrent edit');
			press('Replace saved note');
			if (notes()[0] !== 'unfinished in tab two') throw Error('could not confirm the replacement')`)); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(second, run(`press('Edit note'); write('still editing')`)); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(first,
		chromedp.Poll[chromedp.Void](`document.querySelector('.reader-notes-list')?.textContent.includes('unfinished in tab two')`),
		run(`press('Delete note')`)); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(second, chromedp.Poll[chromedp.Void](`!notes().length`), run(`press('Save note');
			if (notes().length || document.querySelector('.reader-note-input')?.value !== 'still editing') throw Error('resurrected a deleted note');
			press('Restore note');
			if (notes()[0] !== 'still editing') throw Error('could not restore the draft')`)); err != nil {
		t.Fatal(err)
	}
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

// A click on a highlight shows its icons, and one on a note opens it in a
// bubble at the passage. Neither opens the side panel or moves the text.
func TestSiteMarksOpenInPlace(t *testing.T) {
	dir := t.TempDir()
	g := NewSiteGenerator(SiteMeta{Title: "Field Guide", Language: "en-US"})
	long := strings.Repeat("Enough words to fill several lines of the column. ", 12)
	g.AddChapter(SiteChapter{Title: "First", Filename: "first.html", Content: `<h1>First</h1><p id="first">` + long + `</p><p id="second">` + long + `</p>` +
		strings.Repeat(`<p>`+long+`</p>`, 12)})
	if err := g.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1400, 900), chromedp.Navigate(srv.URL+"/first.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-selection-tools")),
		chromedp.Evaluate[chromedp.Void](`
			window.$ = selector => document.querySelector(selector);
			window.wait = ms => new Promise(done => setTimeout(done, ms));
			window.tools = $('.reader-selection-tools'); window.bubble = $('.reader-note-bubble');
			window.action = name => tools.querySelector('[data-action=' + name + ']');
			window.stored = () => Object.keys(localStorage).filter(key => key.startsWith('mdpress:reader-notes')).map(key => JSON.parse(localStorage.getItem(key)));
			window.lines = () => ['first', 'second'].map(id => {
				const text = document.createRange(); text.selectNodeContents(document.getElementById(id));
				const all = [...text.getClientRects()], bottom = Math.max(...all.map(r => r.bottom));
				return [all[0].left, all[0].top, bottom].map(Math.round).join();
			}).join(' ');
			window.choose = async (id, from, to) => {
				const range = document.createRange(), walker = document.createTreeWalker(document.getElementById(id), NodeFilter.SHOW_TEXT);
				let at = 0;
				for (let n = walker.nextNode(); n; at += n.length, n = walker.nextNode()) {
					if (from >= at && from < at + n.length) range.setStart(n, from - at);
					if (to > at && to <= at + n.length) range.setEnd(n, to - at);
				}
				getSelection().removeAllRanges(); getSelection().addRange(range); await wait(500);
			};
			window.start = lines();
			window.quiet = what => { if (!$('#reader-panel').hidden || lines() !== start) throw Error(what + ' opened the panel or moved the text'); };`),
	); err != nil {
		t.Fatal(err)
	}
	probe := func(name, js string) {
		t.Helper()
		var got string
		if err := chromedp.Do(ctx, evalInto(`(async () => {
			const assert = (v, msg) => { if (!v) throw Error(msg); };
			`+js+`
			return 'ok';
		})()`, &got, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil || got != "ok" {
			t.Fatalf("%s: %q, %v", name, got, err)
		}
	}
	// A real click, which first presses the pointer.
	click := func(selector string) {
		t.Helper()
		at, err := chromedp.Run(ctx, chromedp.Evaluate[[]float64](`(() => { const r = document.querySelector('`+selector+`').getClientRects()[0]; return [r.left + r.width / 2, r.top + r.height / 2]; })()`))
		if err != nil {
			t.Fatal(err)
		}
		// Apart from the last click, or the two make a double click.
		if err := chromedp.Do(ctx, chromedp.Sleep(600*time.Millisecond), chromedp.MouseClickXY(at[0], at[1]), chromedp.Sleep(500*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
	}
	press := func(keys string) {
		t.Helper()
		if err := chromedp.Do(ctx, browsertest.Keys(keys), chromedp.Sleep(100*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
	}

	probe("highlight", `await choose('first', 7, 12); action('highlight').click(); assert($('#first mark').textContent === 'words', 'no highlight');`)
	click("#first mark")
	probe("click on a highlight", `
		assert(!tools.hidden && action('highlight').title === 'Remove highlight' && action('note').title === 'Add note', 'offers ' + action('highlight').title);
		assert(bubble.hidden && !getSelection().toString(), 'more than the icons'); quiet('a highlight');`)
	click("#first mark")
	probe("second click", `assert(tools.hidden, 'the icons stay after a second click');`)
	click("#first mark")
	press(kb.Escape)
	probe("Escape", `assert(tools.hidden, 'the icons stay after Escape');
		await choose('first', 7, 12); assert(!tools.hidden && action('highlight').title === 'Remove highlight', 'selected again it offers ' + action('highlight').title);
		await choose('first', 20, 24); assert(action('highlight').title === 'Highlight', 'other text offers ' + action('highlight').title);
		getSelection().removeAllRanges(); await wait(400); assert(tools.hidden, 'the icons stay without a selection');`)
	click("#first mark")
	click(".reader-selection-tools [data-action=highlight]")
	probe("remove", `assert(!$('#first mark') && !stored().length && tools.hidden, 'not removed'); quiet('removing');`)
	click("#reader-status button")
	probe("undo", `assert($('#first mark').textContent === 'words' && stored().length === 1, 'not restored'); quiet('undo');`)

	// Writing a note in place.
	click("#first mark")
	click(".reader-selection-tools [data-action=note]")
	probe("write", `
		assert(!bubble.hidden && document.activeElement.matches('.reader-note-bubble textarea'), 'no field');
		const box = bubble.getBoundingClientRect(), mark = $('#first mark').getBoundingClientRect();
		assert(box.top >= mark.bottom && box.top < mark.bottom + 16 && box.left >= $('#first').getBoundingClientRect().left - 1 && box.left <= mark.left && box.right >= mark.right, 'the bubble stands elsewhere'); quiet('writing');`)
	press("Why these?")
	click("#second")
	probe("click beside unsaved text", `assert(!bubble.hidden && $('.reader-note-bubble textarea').value === 'Why these?', 'the text is gone');`)
	press(kb.Escape)
	probe("put away", `assert(bubble.hidden && $('#reader-status').textContent.includes('kept in My notes'), 'silent about the draft');`)
	click("#first mark")
	probe("icons with a draft", `assert(!tools.hidden, 'no icons');`)
	click(".reader-selection-tools [data-action=note]")
	probe("draft", `
		assert($('.reader-note-bubble textarea').value === 'Why these?', 'the draft is lost');
		[...bubble.querySelectorAll('button')].find(b => b.textContent === 'Save note').click();
		assert(bubble.hidden && stored()[0].body === 'Why these?' && $('#first mark.has-note.note-end'), 'not saved'); quiet('saving');`)
	click("#first mark")
	probe("read", `
		assert(!bubble.hidden && tools.hidden && $('.reader-note-bubble .reader-note-body').textContent === 'Why these?', 'the note does not show'); quiet('a note');
		scrollBy({top: 60, behavior: 'instant'}); await wait(100);
		const box = bubble.getBoundingClientRect(), mark = $('#first mark').getBoundingClientRect();
		assert(!bubble.hidden && Math.abs(box.top - mark.bottom - 8) < 2, 'the bubble does not follow the text');
		scrollTo({top: 3000, behavior: 'instant'}); await wait(100);
		assert(bubble.hidden, 'the bubble stays without its passage');
		scrollTo({top: 0, behavior: 'instant'}); await wait(100);`)
	click("#first mark")
	click("#second")
	probe("click beside", `assert(bubble.hidden, 'the bubble stays after a click beside it');`)

	// The keyboard.
	probe("focus", `$('#first mark').focus();`)
	press(kb.Enter)
	probe("Enter", `assert(!bubble.hidden && bubble.contains(document.activeElement), 'the focus is at ' + document.activeElement.className);`)
	press(kb.Escape)
	probe("Escape in the bubble", `assert(bubble.hidden && document.activeElement === $('#first mark'), 'the focus is at ' + document.activeElement.tagName);`)
	click("#first mark")
	click(`.reader-note-bubble [aria-label="Delete note"]`)
	probe("delete", `assert(bubble.hidden && !$('#first mark') && !stored().length, 'not deleted'); quiet('deleting');`)
	click("#reader-status button")
	probe("undo a deletion", `assert(stored()[0].body === 'Why these?' && $('#first mark.has-note'), 'the note is lost');`)

	// My notes follows what happens in the text.
	probe("My notes", `
		mdpressNotes.list(); assert($('.reader-note-card'), 'no card');
		[...document.querySelectorAll('.reader-note-card button')].find(b => b.textContent === 'Delete note').click();
		assert(!$('.reader-note-card') && $('.reader-notes-empty') && !$('#first mark'), 'the list is stale');
		$('#reader-status button').click(); assert($('.reader-note-card') && $('#first mark'), 'the list misses the note');
		mdpressReader.closePanel();`)

	// On a phone it is a card at the foot of the screen.
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 800), chromedp.Sleep(300*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	click("#first mark")
	probe("phone", `
		const box = bubble.getBoundingClientRect();
		assert(!bubble.hidden && $('#reader-panel').hidden && box.left === 8 && box.right === innerWidth - 8 && box.bottom === innerHeight - 8, 'stands at ' + JSON.stringify(box));`)
}
