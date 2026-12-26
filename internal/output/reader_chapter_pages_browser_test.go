package output

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// openJoinedChapter opens a chapter of three sections, a page each, in two
// facing pages. Beside an open panel they need a wider window. The first two sections share the first spread. The probe runs
// a script on the page that throws where something is wrong.
func openJoinedChapter(t *testing.T, width int64) (context.Context, func(string)) {
	t.Helper()
	ctx := newBrowser(t)
	dir := t.TempDir()
	section := func(name string, paragraphs int, extra string) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<h1 id="%s">Section %s with a title long enough to reach the bookmark at its side</h1>`, name, name)
		fmt.Fprintf(&b, `<p id="%s-first">The opening of %s says what it is about.</p><h2 id="same">Same in %s</h2>%s`, name, name, name, extra)
		for i := 1; i <= paragraphs; i++ {
			fmt.Fprintf(&b, `<p id="%s-%d">Paragraph %d of %s. %s</p>`, name, i, i, name, strings.Repeat("Every section keeps what the reader wrote in it. ", i%4+2))
		}
		return b.String()
	}
	g := NewSiteGenerator(SiteMeta{Title: "Field Guide", Language: "en-US", Version: "v2"})
	g.AddChapter(SiteChapter{Title: "One", Filename: "guide/one.html", Content: section("one", 4, ""), Children: []SiteChapter{
		{Title: "Two", Filename: "guide/two.html", Content: section("two", 3,
			`<p id="ways"><a id="own" href="#same">here</a>, <a id="before" href="one.html#same">before</a> and <a id="apart" href="../other.html#same">apart</a>.</p>`)},
		{Title: "Three", Filename: "guide/three.html", Content: section("three", 30, "")},
	}})
	g.AddChapter(SiteChapter{Title: "Other", Filename: "other.html", Content: section("other", 2, "")})
	if err := g.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 900), chromedp.Navigate(srv.URL+"/guide/one.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`), reloadJoinedChapter); err != nil {
		t.Fatal(err)
	}
	return ctx, func(js string) {
		t.Helper()
		var got string
		err := chromedp.Do(ctx, evalInto(`(async () => {
			const assert = (v, msg) => { if (!v) throw Error(msg); };
			const wait = ms => new Promise(done => setTimeout(done, ms));
			const until = async (f, msg) => { for (const end = performance.now() + 5000; !f();) { assert(performance.now() < end, 'never: ' + msg); await wait(20); } };
			const $ = selector => document.querySelector(selector);
			const inSection = (name, selector) => $('#' + name + '-first').closest('.content').querySelector(selector);
			const reading = () => mdpressReader.chapterId.replace(/^.*\/|\.html$/g, '');
			const panel = $('#reader-panel'), body = $('#reader-panel-body');
			const click = text => {
				const b = [...document.querySelectorAll('.reader-note-bubble button, #reader-panel-body button')].find(b => b.textContent === text);
				assert(b, 'missing button: ' + text); b.click();
			};
			const turn = async key => { document.body.dispatchEvent(new KeyboardEvent('keydown', {key, bubbles: true, cancelable: true})); await wait(450); };
			const stored = () => Object.keys(localStorage).filter(key => key.startsWith('mdpress:reader-notes')).map(key => JSON.parse(localStorage.getItem(key)));
			const onSpread = el => {
				const page = $('#mdpress-leaves').getBoundingClientRect(), box = el.getClientRects()[0];
				return box.left >= page.left - 1 && box.right <= page.right + 1;
			};
			// Where every line of the chapter stands.
			const lines = () => {
				const box = $('#mdpress-leaves'), left = box.scrollLeft - box.getBoundingClientRect().left;
				return [...box.querySelectorAll(':scope > .content > :is(h1, h2, p, .reader-bookmark-slot)')].map((el, i) => {
					const text = document.createRange(); text.selectNodeContents(el);
					return i + ' ' + el.tagName + ' ' + [...text.getClientRects()].map(r => [r.left + left, r.top, r.width].map(Math.round)).join(' ');
				}).join('\n');
			};
			async function select(selector, action) {
				mdpress.pages.show($(selector));
				getSelection().selectAllChildren($(selector));
				const tools = $('.reader-selection-tools');
				await until(() => !tools.hidden, 'selection tools for ' + selector);
				tools.querySelector('[data-action="' + action + '"]').click();
			}
			`+js+`
			return 'ok';
		})()`, &got, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }))
		if err != nil || got != "ok" {
			t.Fatalf("probe: %q, %v", got, err)
		}
	}
}

// reloadJoinedChapter loads the page again and waits until its three sections
// are laid out.
var reloadJoinedChapter = chromedp.Steps(
	chromedp.Evaluate[chromedp.Void](`window.wasHere = true; setTimeout(() => location.reload())`),
	browsertest.ReloadUntil(`document.readyState === 'complete' && !window.wasHere && mdpress.sections.all.length === 3 && !document.documentElement.hasAttribute('data-pages-wait')`),
	chromedp.Sleep(300*time.Millisecond))

// A chapter without a page outline must still have room for My notes.
// At this width the open panel temporarily replaces two pages with one.
func TestReaderReturnToPassageAfterPanelReflow(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "诗词", Language: "zh-CN"})
	var text strings.Builder
	for i := range 180 {
		fmt.Fprintf(&text, "<p>段%03d：此处有一些文字，空山新雨后。例%03d。</p>", i, i)
	}
	gen.AddChapter(SiteChapter{Title: "例句", Filename: "article.html", Content: text.String()})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1500, 850), chromedp.Navigate(srv.URL+"/article.html"),
		chromedp.Click(chromedp.CSS("#reader-notes")),
		chromedp.Poll[chromedp.Void](`document.querySelector('#reader-panel').getBoundingClientRect().top < innerHeight`),
		chromedp.Click(chromedp.CSS("#reader-close")),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('mdpress-pages').click()`),
		chromedp.Poll[chromedp.Void](`mdpress.pages.active`),
		// The end of a line on the right page belongs to this spread.
		chromedp.Evaluate[chromedp.Void](`(() => {
			const pages = document.getElementById('mdpress-leaves'), box = pages.getBoundingClientRect();
			const rows = [...pages.querySelectorAll('.content > p')].filter(p => {
				const r = p.getBoundingClientRect();
				return r.left > box.left + box.width / 2 && r.right <= box.right + 1;
			});
			const row = rows[3], input = document.querySelector('.search-input');
			window.openSearch();
			input.value = row.textContent.match(/例\d+/)[0];
			input.dispatchEvent(new Event('input', {bubbles:true}));
		})()`),
		chromedp.Click(chromedp.CSS(".search-results:not([inert]) .search-result:has(mark)")),
		chromedp.Poll[chromedp.Void](`(() => {
			const hit = [...(CSS.highlights.get('mdpress-search-current') || [])][0]?.getBoundingClientRect();
			const box = document.getElementById('mdpress-leaves').getBoundingClientRect();
			return hit?.left > box.left + box.width / 2 && hit.right <= box.right + 1;
		})()`),
		browsertest.Keys(kb.Escape),
		chromedp.Evaluate[chromedp.Void](`getSelection().selectAllChildren(document.querySelector('.content > p'))`),
		chromedp.Click(chromedp.CSS(`.reader-selection-tools [data-action="highlight"]`)),
		browsertest.Keys(kb.End),
		chromedp.Poll[chromedp.Void](`mdpress.pages.top > 0`),
		chromedp.Click(chromedp.CSS("#reader-notes")),
		chromedp.Poll[chromedp.Void](`!mdpress.pages.active`),
		chromedp.Evaluate[chromedp.Void](`[...document.querySelectorAll('#reader-panel button')].find(b => b.textContent === '回到原文').click()`),
		chromedp.Poll[chromedp.Void](`mdpress.pages.active && mdpress.pages.top === 0 && document.activeElement.matches('mark.reader-mark')`),
	); err != nil {
		t.Fatal(err)
	}
}

// Marks and notes show in every section of the chapter,
// and each is kept under the section it is in.
func TestReaderNotesInJoinedSections(t *testing.T) {
	ctx, probe := openJoinedChapter(t, 1900)
	probe(`
		await select('#one-first', 'highlight');
		assert(reading() === 'one', 'reading ' + reading());
	`)
	// One press and drag in the section beside the one being read.
	from, err := chromedp.Run(ctx, chromedp.Evaluate[[]float64](`(() => {
		const text = document.createRange(), node = document.querySelector('#two-first').firstChild;
		text.setStart(node, 0); text.setEnd(node, 11);
		const box = text.getBoundingClientRect();
		window.wasOn = mdpressReader.chapterId;
		return [box.left + 1, box.top + box.height / 2, box.right];
	})()`))
	if err != nil {
		t.Fatal(err)
	}
	x, y, end := from[0], from[1], from[2]
	if err := chromedp.Do(ctx,
		chromedp.MouseEvent(input.DispatchMouseEventTypeMousePressed, x, y, chromedp.ButtonLeft, chromedp.ClickCount(1)),
		chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, (x+end)/2, y, chromedp.ButtonLeft),
		chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, end, y, chromedp.ButtonLeft),
		chromedp.MouseEvent(input.DispatchMouseEventTypeMouseReleased, end, y, chromedp.ButtonLeft, chromedp.ClickCount(1)),
	); err != nil {
		t.Fatal(err)
	}
	probe(`
		const tools = $('.reader-selection-tools');
		await until(() => !tools.hidden, 'tools after a drag into another section');
		assert(wasOn.endsWith('one.html') && reading() === 'two', 'reading ' + reading() + ' after the press');
		assert(getSelection().toString() === 'The opening', 'selected ' + getSelection());
		const box = tools.getBoundingClientRect(), line = getSelection().getRangeAt(0).getBoundingClientRect(), column = $('#two-first').getClientRects()[0];
		assert(box.left >= column.right && box.left < column.right + 20 && Math.abs(box.top - Math.min(line.top + line.height / 2 - 19, innerHeight - box.height - 6)) < 3, 'the tools stand elsewhere: ' + box.left + ', ' + box.top);
		// A mark divides the text of its line, not the box of its paragraph.
		const boxes = () => [...document.querySelectorAll('#mdpress-leaves p')].map(p => [...p.getClientRects()].map(r => [r.left, r.top, r.width, r.height].map(Math.round)).join(' ')).join('\n');
		const before = boxes();
		tools.querySelector('[data-action=note]').click();
		const field = $('.reader-note-input'); field.value = 'About two.'; field.dispatchEvent(new Event('input'));
		click('Save note'); await wait(300);
		assert($('.reader-note-bubble').hidden && panel.hidden && boxes() === before, 'the text moved for a note');
		const note = stored().find(i => i.body), mark = stored().find(i => i.chapter === 'guide/one.html');
		assert(note.chapter === 'guide/two.html' && note.title === 'Two' && new URL(note.url).pathname === '/guide/two.html' && note.sectionUrl.endsWith('/guide/two.html#two'), 'stored as ' + JSON.stringify(note));
		assert(mark && mark.sectionUrl.endsWith('/guide/one.html#one'), 'the first mark is stored as ' + JSON.stringify(mark));
		assert($('#one-first mark') && $('#two-first mark') && $('#two-first mark.note-end'), 'not all marks are shown');
		// A heading whose id another section has too.
		await select('#three-2', 'highlight');
		assert(stored().find(i => i.chapter === 'guide/three.html')?.sectionUrl.endsWith('/guide/three.html#same'), 'lost the heading of a section beside');
		mdpress.pages.show($('#one')); await wait(100);
	`)
	if err := chromedp.Do(ctx, reloadJoinedChapter); err != nil {
		t.Fatal(err)
	}
	probe(`
		assert($('#one-first mark') && $('#two-first mark') && $('#two-first mark.note-end') && $('#three-2 mark'), 'not all marks are back');
		// Removing one in a section beside.
		mdpress.sections.enter($('#one')); assert(reading() === 'one', 'could not go to the first section');
		$('#two-first mark').click(); $('.reader-note-bubble [aria-label="Delete note"]').click();
		assert(!$('#two-first mark') && !$('#two-first mark.note-end') && $('#one-first mark') && $('#three-2 mark'), 'removed the wrong mark');
		assert(stored().map(i => i.chapter).sort().join() === 'guide/one.html,guide/three.html', 'left in store: ' + JSON.stringify(stored()));

		// Going back to a passage and rereading, across sections.
		mdpressNotes.list();
		const text = $('#three'), jumps = [...body.querySelectorAll('button')].filter(b => b.textContent === 'Go to passage');
		jumps.at(-1).click();
		await until(() => document.activeElement.matches('#three-2 mark'), 'the passage in another section');
		assert(reading() === 'three' && onSpread($('#three-2 mark')) && text.isConnected, 'not in place at the passage: ' + [reading(), onSpread($('#three-2 mark')), text.isConnected]);
		mdpressNotes.list(); click('Reread highlights');
		await until(() => document.activeElement.matches('#one-first mark'), 'the first highlight');
		assert(reading() === 'one' && onSpread($('#one-first mark')) && $('.reader-reread-progress').textContent === 'Highlight 1 / 2', 'rereading starts at ' + $('.reader-reread-progress').textContent);
		$('.reader-reread-bar button:nth-of-type(2)').click();
		await until(() => document.activeElement.matches('#three-2 mark'), 'the next highlight');
		assert(reading() === 'three' && $('.reader-reread-progress').textContent === 'Highlight 2 / 2' && !$('.reader-reread-bar').hidden && text.isConnected, 'rereading did not go on');
	`)
}

// Each section has a bookmark of its own, and no line moves as the reader goes
// from one to the next.
func TestReaderBookmarksInJoinedSections(t *testing.T) {
	_, probe := openJoinedChapter(t, 1500)
	probe(`
		const mark = name => inSection(name, '.reader-bookmark-slot > .reader-bookmark');
		for (const name of ['one', 'two', 'three']) assert(mark(name), 'no bookmark in ' + name);
		assert(mark('one').id === 'reader-bookmark', 'the id is not with the section being read');
		await select('#two-first', 'note');
		const field = $('.reader-note-input'); field.value = 'Kept.'; field.dispatchEvent(new Event('input')); click('Save note');
		mdpressReader.closePanel(); await wait(400);

		const before = lines();
		mark('two').click();
		assert(mark('two').getAttribute('aria-pressed') === 'true' && mark('one').getAttribute('aria-pressed') === 'false' && mark('three').getAttribute('aria-pressed') === 'false', 'bookmarked the wrong section');
		assert(stored().find(i => i.type === 'bookmark').id === 'b-guide/two.html', 'stored ' + JSON.stringify(stored()));
		for (const name of ['two', 'three', 'one', 'three', 'two']) {
			mdpress.sections.enter($('#' + name));
			assert(reading() === name && mdpressReader.article.contains($('#' + name)), 'the reader tools are at ' + reading() + ', not ' + name);
			assert(document.querySelectorAll('#reader-bookmark').length === 1 && mark(name).id === 'reader-bookmark', 'the bookmark of ' + name + ' has no id');
			await wait(60);
			const after = lines();
			if (after !== before) {
				const a = before.split('\n'), b = after.split('\n'), at = a.findIndex((line, i) => line !== b[i]);
				throw Error('text moved on entering ' + name + ': ' + a[at] + ' -> ' + b[at]);
			}
		}
		mark('two').click();
		assert(mark('two').getAttribute('aria-pressed') === 'false' && !stored().some(i => i.type === 'bookmark'), 'the bookmark stayed');
	`)
}

// Reading on into the next section leaves the panel open, with an answer on
// its way. A page of another chapter closes it.
func TestReaderPanelStaysAcrossJoinedSections(t *testing.T) {
	_, probe := openJoinedChapter(t, 1900)
	probe(`
		mdpressNotes.list(); await wait(400);
		const first = body.firstElementChild;
		for (let n = 0; n < 4 && reading() !== 'three'; n++) await turn('ArrowRight');
		assert(reading() === 'three', 'turned to ' + reading());
		assert(!panel.hidden && body.firstElementChild === first, 'the notes closed on the way');
		mdpressReader.closePanel(); await wait(400);
		assert(reading() === 'three' && document.activeElement === mdpressReader.article, 'closing the panel leads back to ' + reading());

		// An opener in a section the reader has left does not take them back.
		mdpress.pages.show($('#one')); mdpress.sections.enter($('#one'));
		$('#one-first').focus(); mdpressNotes.list(); await wait(400);
		for (let n = 0; n < 4 && reading() !== 'three'; n++) await turn('ArrowRight');
		mdpressReader.closePanel(); await wait(400);
		assert(reading() === 'three', 'the focus went back to ' + reading());
		mdpress.pages.show($('#one')); mdpress.sections.enter($('#one')); await wait(100);

		// Ask, and read on while the answer is written.
		let answer, dropped = false;
		const get = window.fetch;
		window.fetch = async (url, options) => {
			if (!String(url).startsWith('http://127.0.0.1:11434/')) return get(url, options);
			if (String(url).endsWith('/show')) return Response.json({model_info: {a: 1}, capabilities: ['completion']});
			options.signal.addEventListener('abort', () => { dropped = true; });
			await new Promise(done => { answer = done; });
			return Response.json({message: {content: JSON.stringify({claims: [{text: 'It is about three.', source: 1, quote: 'The opening of three says what it is about.'}]})}});
		};
		localStorage.setItem(mdpressReader.askKeys.local, 'my-model:1b');
		getSelection().selectAllChildren($('#three-first'));
		mdpressReader.ask('The opening of three says what it is about.', $('#three-first'));
		await until(() => body.querySelector('textarea'), 'the question field');
		getSelection().removeAllRanges();
		const field = body.querySelector('textarea');
		field.value = 'What is it about?'; field.dispatchEvent(new Event('input'));
		body.querySelector('form').requestSubmit();
		await until(() => answer, 'a request');
		for (const name of ['two', 'three', 'one']) mdpress.sections.enter($('#' + name));
		assert(!panel.hidden && !dropped && field.isConnected, 'reading on dropped the answer');
		answer();
		await until(() => body.querySelector('.reader-ask-citation'), 'the answer');
		const cited = body.querySelector('.reader-ask-citation');
		assert(new URL(cited.href).pathname === '/guide/three.html' && cited.textContent.includes('Three'), 'the source is given as ' + cited.textContent + ' at ' + cited.href);

		// Its source stands in another section.
		const text = $('#three'); cited.click();
		await until(() => $('.reader-ask-target'), 'the cited passage');
		assert($('.reader-ask-target').id === 'three-first' && reading() === 'three' && text.isConnected && onSpread($('#three-first')), 'cited ' + $('.reader-ask-target').id);

		mdpressNotes.list(); assert(!panel.hidden, 'the notes did not open');
		$('.nav-chapter[data-file="other.html"]').click();
		await until(() => reading() === 'other', 'the other chapter');
		assert(panel.hidden, 'the panel stayed open on a page of another chapter');
	`)
}

// Links are previewed in every section. One to a passage of its own page means
// that page, whichever section is being read.
func TestReaderPreviewsInJoinedSections(t *testing.T) {
	_, probe := openJoinedChapter(t, 1500)
	probe(`
		const card = $('#reader-preview'), title = () => card.querySelector('.reader-preview-open').textContent.replace('→', '');
		for (const id of ['own', 'before', 'apart']) assert($('#' + id).nextElementSibling?.matches('.reader-preview-toggle'), 'no preview for ' + id);
		assert(reading() === 'one', 'reading ' + reading());
		for (const [id, want, path] of [['own', 'Same in two', '/guide/two.html'], ['before', 'Same in one', '/guide/one.html'], ['apart', 'Same in other', '/other.html']]) {
			// Without a press, so that the section stays beside.
			$('#' + id).nextElementSibling.click();
			await until(() => !card.hidden && title() === want, 'the preview of ' + id + ', shown ' + title());
			assert(new URL(card.querySelector('.reader-preview-open').href).pathname === path, id + ' leads to ' + card.querySelector('.reader-preview-open').href);
			assert(card.querySelector('.reader-preview-summary').textContent.length > 20, 'the preview of ' + id + ' is empty');
			if (id !== 'own') $('#' + id).nextElementSibling.click();
			else {
				assert(reading() === 'one', 'a preview changed the section');
				card.querySelector('.reader-preview-open').click(); await wait(400);
				assert(card.hidden && reading() === 'two' && location.hash === '#same' && location.pathname === '/guide/two.html', 'the preview leads to ' + location.href);
				mdpress.sections.enter($('#one'));
			}
		}
	`)
}
