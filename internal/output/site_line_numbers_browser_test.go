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

// numberedLines compares the numbers in the margin with the lines of each
// block. It answers with what is wrong.
const numberedLines = `// A line begins where a letter stands to the left of the one before it.
window.linesOf = block => {
	const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT), range = document.createRange();
	let lines = 0, before = { left: Infinity, top: 0 };
	for (let node = walker.nextNode(); node; node = walker.nextNode()) for (let i = 0; i < node.length; i++) {
		if (node.parentElement.closest('.header-anchor, button') || !node.data[i].trim()) continue;
		range.setStart(node, i); range.setEnd(node, i + 1);
		const box = range.getBoundingClientRect();
		if (box.left < before.left || before.top - box.top > 100) lines++; // Or at the top of the next page.
		before = box;
	}
	return lines;
};
window.numbered = () => {
	const numbers = [...document.querySelectorAll('.line-numbers span')].map(el => ({ n: +el.textContent, box: el.getBoundingClientRect() }));
	const faults = [];
	let next = 1;
	for (const block of document.querySelectorAll('#main-content :is(h1, h2, p, li, pre, table)')) {
		let own = 0, want = linesOf(block);
		for (const box of block.getClientRects()) {
			for (const number of numbers) {
				const middle = (number.box.top + number.box.bottom) / 2;
				if (middle < box.top || middle > box.bottom || number.box.right > box.left || box.left - number.box.right > 80) continue;
				own++;
				if (number.n !== next++) faults.push('line ' + (next - 1) + ' is numbered ' + number.n);
			}
		}
		if (block.matches('.tall')) want = 2;
		if (block.matches('pre, table, .caption')) want = 0;
		if (own !== want) faults.push(block.tagName + ' of ' + want + ' lines has ' + own + ' numbers');
	}
	if (numbers.length !== next - 1) faults.push(numbers.length + ' numbers for ' + (next - 1) + ' lines');
	if (numbers.some(number => number.box.left < 0)) faults.push('a number is cut off');
	return next < 30 ? 'only ' + (next - 1) + ' lines' : faults.slice(0, 5).join('; ');
}`

func TestSiteNumbersTheLinesOfTheText(t *testing.T) {
	t.Parallel()
	browser := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	text := strings.Repeat(`分布式系统需要在<strong>一致性</strong>与可用性之间权衡，<code>index</code> 能提升查询性能<sup>1</sup>。`, 4)
	gen.AddChapter(SiteChapter{Title: "原理", Filename: "index.html", Content: `<h1 id="a">原理</h1>` +
		`<p>` + text + `</p><ul><li>` + text + `</li><li>短行</li></ul><pre><code>one` + "\n" + `two</code></pre>` +
		`<table><tr><th>名</th><th>值</th></tr><tr><td>甲</td><td>乙</td></tr></table><p class="caption">表 1-1 名与值</p>` +
		// A formula with a fraction, in a line of its own height.
		`<p class="tall">前文<span class="katex"><span class="katex-html"><span class="base" style="display:inline-block;height:3em;vertical-align:-1.2em"><span style="display:block">1</span><span style="display:block">2</span></span></span></span>后文<br>第二行</p>` +
		strings.Repeat(`<h2 id="b">小节</h2><p>`+text+`</p>`, 5)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	check := func(name string, steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(browser, steps...); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var fault string
		if err := chromedp.Do(browser, chromedp.Sleep(400*time.Millisecond), chromedp.Evaluate[chromedp.Void](numberedLines), evalInto(`numbered()`, &fault)); err != nil || fault != "" {
			t.Errorf("%s: %s %v", name, fault, err)
		}
	}
	press := chromedp.Evaluate[chromedp.Void](`document.getElementById('mdpress-line-numbers').click()`)
	loaded := chromedp.Poll[chromedp.Void](`document.readyState === 'complete' && !!window.__setLineNumbers`)
	if err := chromedp.Do(browser, chromedp.EmulateViewport(1280, 900), chromedp.Navigate(srv.URL+"/index.html"), loaded,
		chromedp.Evaluate[chromedp.Void](`if (document.querySelector('.line-numbers')) throw Error('lines are numbered by default')`),
		chromedp.Evaluate[chromedp.Void](`window.before = [...document.querySelectorAll('#main-content > *')].map(el => el.getBoundingClientRect().top).join();
			window.copied = () => { getSelection().selectAllChildren(document.querySelector('.main-body')); const text = getSelection().toString(); getSelection().removeAllRanges(); return text; };
			window.plain = copied()`)); err != nil {
		t.Fatal(err)
	}
	check("chosen", press)
	if err := chromedp.Do(browser,
		chromedp.Evaluate[chromedp.Void](`if (window.before !== [...document.querySelectorAll('#main-content > *')].map(el => el.getBoundingClientRect().top).join()) throw Error('the text moved')`),
		chromedp.Evaluate[chromedp.Void](`if (copied().trim() !== plain.trim()) throw Error('numbers are copied with the text')`)); err != nil {
		t.Error(err)
	}
	check("larger text", chromedp.Evaluate[chromedp.Void](`document.querySelector('[data-text-step="1"]').click()`))
	check("another width", chromedp.EmulateViewport(700, 900))
	check("a phone", chromedp.EmulateViewport(390, 844))
	check("the next visit", chromedp.EmulateViewport(1280, 900), chromedp.Reload(), loaded)
	check("other text", chromedp.Evaluate[chromedp.Void](`document.querySelector('#main-content li').append('再加一些文字，让这一项多出一行来，后面的行号都要往后推，一行也不能少。'.repeat(2))`))
	check("two pages", chromedp.EmulateViewport(1800, 1400), chromedp.Evaluate[chromedp.Void](`document.getElementById('mdpress-pages').click()`),
		chromedp.Poll[chromedp.Void](`mdpress.pages.active`))
	var left string
	if err := chromedp.Do(browser, press, evalInto(`(async () => [document.querySelectorAll('.line-numbers').length,
		document.documentElement.hasAttribute('data-line-numbers'), localStorage.getItem('mdpress-line-numbers')].join())()`, &left,
		func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil || left != "0,false," {
		t.Errorf("numbers left behind: %q %v", left, err)
	}
}
