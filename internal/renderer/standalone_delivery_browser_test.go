package renderer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// This book scrolls in its own pane. If accepting a search result returns
// focus to the toolbar, Page Down clears the highlight but cannot turn a page.
func TestStandalonePageDownAfterSearch(t *testing.T) {
	text := strings.Repeat("<p>More text.</p>", 60)
	path := writeStandalone(t, `<a href="#a">Earlier</a>`+strings.Repeat("<p>More text.</p>", 18)+
		`<a id="near-return" href="#a">Return here</a>`+text+`<p id="hit">Needle in a haystack.</p>
		<a id="after-hit" href="#a">Continue here</a>`+text+`<pre><code>Codeword</code></pre>
		<a id="after-code" href="#a">After the code</a>`+text)
	ctx := newOfflineStandaloneBrowser(t)
	js := chromedp.Evaluate[chromedp.Void]
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 760),
		chromedp.Navigate("file://"+path), standaloneMotion("reduce"),
		js(`document.getElementById('main-content').scrollTop = 620`),
		chromedp.Click(chromedp.CSS("#btn-search")), browsertest.Keys(kb.Escape),
		js(`if (document.activeElement.id !== 'btn-search') throw Error('cancel lost focus')`),
		browsertest.Keys(kb.Tab), browsertest.Keys("k", chromedp.ModifierCtrl),
		browsertest.Keys("Needle"), browsertest.Keys(kb.Enter),
		chromedp.Poll[chromedp.Void](`CSS.highlights.has('mdpress-search-current') &&
			document.getElementById('hit').getBoundingClientRect().bottom < innerHeight`),
		js(`if (getComputedStyle(document.activeElement).outlineStyle !== 'none') throw Error('unexpected focus ring')`),
		browsertest.Keys("k", chromedp.ModifierCtrl), browsertest.Keys(kb.Escape),
		js(`if (document.activeElement.id !== 'hit') throw Error('cancel lost the previous match')`),
		browsertest.Keys(kb.PageDown),
		chromedp.Poll[chromedp.Void](`document.getElementById('hit').getBoundingClientRect().bottom < 0`),
		browsertest.Keys(kb.Tab),
		js(`if (document.activeElement.id !== 'after-hit') throw Error('Tab returned to the start of the book')`),
		// The compositor may deliver the last few frames of Page Down
		// after popstate. Verify the settled position and the stored visit.
		js(`window.restoreTest = async (gesture) => {
			const pane = document.getElementById('main-content');
			const frame = () => new Promise(resolve => requestAnimationFrame(resolve));
			const travel = method => new Promise(resolve => {
				window.addEventListener('popstate', resolve, {once:true});
				history[method]();
			});
			await travel('back');
			if (gesture) {
				pane.dispatchEvent(new WheelEvent('wheel', {bubbles: true, deltaY: 123}));
				pane.scrollTop = 123;
			} else {
				await frame();
				pane.scrollTop += 29;
				await travel('forward');
				await travel('back');
				for (const delta of [29, 20, 10]) {
					await frame();
					pane.scrollTop += delta;
				}
			}
			for (let i = 0; i < 12; i++) await frame();
			if (location.hash || pane.scrollTop !== (gesture ? 123 : 620)) {
				throw Error('wrong reading position after Back: ' + pane.scrollTop);
			}
		}; window.restoreTest(false)`, chromedp.EvalAwaitPromise),
		browsertest.Keys(kb.Tab),
		js(`if (document.activeElement.id !== 'near-return') throw Error('Tab left the restored passage')`),
		js(`document.getElementById('main-content').scrollTop = 0`),
		browsertest.Keys("k", chromedp.ModifierCtrl), browsertest.Keys("Codeword"), browsertest.Keys(kb.Enter),
		js(`if (!document.activeElement.matches('pre')) throw Error('focus lost at the code block')`),
		browsertest.Keys(kb.Tab),
		js(`if (document.activeElement.id !== 'after-code') throw Error('Tab went to an earlier link')`),
		js(`history.back()`),
		chromedp.Poll[chromedp.Void](`!location.hash && document.getElementById('main-content').scrollTop === 0`),
		js(`history.forward()`),
		chromedp.Poll[chromedp.Void](`location.hash === '#a' && document.getElementById('main-content').scrollTop > 3000`),
		browsertest.Keys(kb.Tab),
		js(`if (document.getElementById('main-content').scrollTop < 3000) throw Error('Tab undid Forward')`),
		// A fresh scroll gesture after Back takes priority over restoration.
		js(`window.restoreTest(true)`, chromedp.EvalAwaitPromise),
	); err != nil {
		t.Fatal(err)
	}
}

// The number and chapter title sit outside .chapter-content. A section of
// another chapter can have the same name, and a common word can fill all
// fifty visible results long before the intended chapter.
func TestStandaloneChapterSearchAndReturn(t *testing.T) {
	cfg := newTestConfig()
	cfg.Book.Language = "zh-CN"
	r, err := NewStandaloneHTMLRenderer(cfg, newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	filler := strings.Repeat("<p>先读完本章再检查与发布。</p>", 60)
	html, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{
		{Title: "前言", ID: "intro", Content: filler},
		{Title: "开始写作", ID: "write", Number: "第一章", Content: `<h2 id="check">检查与发布</h2>` + filler,
			Headings: []NavHeading{{Title: "检查与发布", ID: "check"}}},
		{Title: "组织章节", ID: "organize", Content: `<p>参见<a href="#write">开始写作</a>。</p>`},
		{Title: "检查与发布", ID: "publish", Number: "第三章", Content: "<p>发布前确认每项内容。</p>" + filler},
	}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := newOfflineStandaloneBrowser(t)
	js := chromedp.Evaluate[chromedp.Void]
	const check = `(async () => {
		const input = document.getElementById('search-input');
		for (const [title, id] of [
			['前言', 'intro'], ['开始写作', 'write'], ['组织章节', 'organize'],
			['第三章 检查与发布', 'publish'], ['“检查与发布”', 'publish'], ['检查与发布', 'publish']
		]) {
			input.value = title;
			input.dispatchEvent(new Event('input'));
			await new Promise(requestAnimationFrame);
			const first = document.querySelector('.search-result');
			if (first?.dataset.target !== id) throw Error(title + ': ' + first?.outerHTML);
		}
		const section = document.querySelector('.search-result:nth-child(2)');
		if (section?.dataset.target !== 'check' || !section.textContent.includes('开始写作')) throw Error('missing context');
	})()`
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 760),
		chromedp.Navigate("file://"+path), standaloneMotion("reduce"),
		js(`document.getElementById('main-content').scrollTop = 680`),
		chromedp.Click(chromedp.CSS("#btn-search")), js(check, chromedp.EvalAwaitPromise),
		browsertest.Keys(kb.ArrowDown), js(`(() => {
			const target = document.activeElement.getAttribute('aria-activedescendant');
			if (document.getElementById(target)?.dataset.target !== 'publish') throw Error('missing active option');
		})()`),
		browsertest.Keys(kb.Enter),
		chromedp.Poll[chromedp.Void](`location.hash === '#publish' && (() => {
			const hit = CSS.highlights.get('mdpress-search-current')?.values().next().value;
			return hit?.toString() === '检查与发布' && document.querySelector('#publish h1').contains(hit.startContainer)
				&& hit.getBoundingClientRect().top > 50 && hit.getBoundingClientRect().bottom < innerHeight;
		})()`),
		js(`history.back()`),
		chromedp.Poll[chromedp.Void](`!location.hash && document.getElementById('main-content').scrollTop === 680`),
		js(`history.forward()`),
		chromedp.Poll[chromedp.Void](`location.hash === '#publish' && document.getElementById('main-content').scrollTop > 3000`),
		// Reading on after a jump must override its original position.
		js(`document.getElementById('main-content').scrollTop = 2400`), chromedp.Reload(),
		chromedp.Poll[chromedp.Void](`document.getElementById('main-content').scrollTop === 2400`),
	); err != nil {
		t.Fatal(err)
	}

	// On mobile, a hidden link must never be the next stop after the toolbar.
	if err := chromedp.Do(ctx, js(`document.getElementById('btn-theme').focus()`),
		browsertest.Keys(kb.Tab), js(`(() => {
			const sidebar = document.getElementById('left-sidebar');
			if (!sidebar.inert || sidebar.contains(document.activeElement)) throw Error('off-screen focus');
			const label = sidebar.querySelector('.toc-toggle').getAttribute('aria-label');
			if (!label.includes('展开') || !label.includes('开始写作')) throw Error(label);
		})()`),
		chromedp.Click(chromedp.CSS("#btn-sidebar")),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.toc-link.active')`),
		browsertest.Keys(kb.Escape),
		chromedp.Poll[chromedp.Void](`document.activeElement.id === 'btn-sidebar' && document.getElementById('left-sidebar').inert`),
	); err != nil {
		t.Fatal(err)
	}
}
