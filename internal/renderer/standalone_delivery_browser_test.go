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

func TestStandaloneChineseSearchVariants(t *testing.T) {
	r, err := NewStandaloneHTMLRenderer(newTestConfig(), newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	html, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{
		{Title: "GitOps 与部署：构建，发布", Number: "第一章", ID: "ops",
			Content: "<p>局部修复。</p><p>最优设置。</p><p>最优与局部。</p><p>局部的<strong>最优</strong>解。</p>"},
		{Title: "实践：发布", ID: "full", Content: "<p><code>cfg：value</code> <code>C#</code></p>"},
		{Title: "实践:发布", ID: "half", Content: "<p>正文。</p>"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := newOfflineStandaloneBrowser(t)
	if err := chromedp.Do(ctx, chromedp.Navigate("file://"+path), chromedp.Click(chromedp.CSS("#btn-search")),
		chromedp.Evaluate[chromedp.Void](`(async () => {
			const input = document.getElementById('search-input');
			for (const [query, expected] of [
				['“GitOps与部署:构建,发布”', ''], ['GitOps与部署:构建,发布', 'ops'],
				['实践:发布', 'half,full'], ['实践：发布', 'full,half'],
				['C++', ''], ['cfg:value', ''], ['"局部最优"', ''], ['局部最优', 'ops']
			]) {
				input.value = query;
				input.dispatchEvent(new Event('input'));
				await new Promise(requestAnimationFrame);
				const ids = [...document.querySelectorAll('.search-result')].map(el => el.dataset.target).join();
				if (ids !== expected) throw Error(query + ' returned ' + ids);
			}
			const result = document.querySelector('.search-result');
			if (!result.textContent.includes('近似') || result.querySelector('mark').textContent !== '局部的最优')
				throw Error('wrong excerpt');
			result.click();
			if (CSS.highlights.get('mdpress-search-current')?.values().next().value?.toString() !== '局部的最优')
				throw Error('wrong passage');
		})()`, chromedp.EvalAwaitPromise),
	); err != nil {
		t.Fatal(err)
	}
}

// WebKit scrolls to a native fragment before popstate. All three kinds of
// jump must save the original position first, including percent-encoded IDs
// from the HTML template and links nested in the Markdown.
func TestStandaloneLocalLinksKeepReadingPlace(t *testing.T) {
	r, err := NewStandaloneHTMLRenderer(newTestConfig(), newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("<p>More text.</p>", 60)
	html, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{
		{Title: "前言", ID: "intro", Content: text + `<p><a href="#检查"><em>在正文中查看</em></a></p>` + text},
		{Title: "第一章", ID: "第一章", Content: text + `<h2 id="检查">检查</h2>` + text},
	}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := newOfflineStandaloneBrowser(t)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 760), standaloneMotion("reduce"),
		chromedp.Navigate("file://"+path),
		chromedp.Evaluate[chromedp.Void](`(async () => {
			const pane = document.getElementById('main-content');
			const frame = () => new Promise(requestAnimationFrame);
			for (const [from, to] of [
				['#intro a em', '#检查'],
				['#intro .nav-next', '#第一章 .chapter-title'],
				['.toc-link[data-target="第一章"]', '#第一章 .chapter-title']
			]) {
				const link = document.querySelector(from);
				if (from.startsWith('.toc')) {
					pane.scrollTop = 620;
					document.getElementById('btn-sidebar').click();
				} else {
					link.scrollIntoView({block: 'center', behavior: 'instant'});
				}
				await frame();
				const origin = pane.scrollTop;
				link.click();
				await frame();
				const target = document.querySelector(to);
				if (document.activeElement !== target || pane.inert || target.getBoundingClientRect().top > 200)
					throw Error(from + ' did not focus ' + to);
				await new Promise(done => {
					window.addEventListener('popstate', done, {once:true});
					history.back();
				});
				await frame();
				if (pane.scrollTop !== origin) throw Error(from + ': ' + origin + ' -> ' + pane.scrollTop);
			}
		})()`, chromedp.EvalAwaitPromise),
	); err != nil {
		t.Fatal(err)
	}
}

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
		// The browser drops a scroll by key until it has drawn the page
		// without the search window.
		js(`new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))`, chromedp.EvalAwaitPromise),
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
