package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// pagesSetup finds the passages of a chapter shown as two facing pages, and
// tells whether any text of the chapter moved since note was called.
const pagesSetup = `(() => {
	window.article = document.querySelector('#mdpress-leaves');
	window.blocks = [...article.querySelectorAll('[data-mdpress-inline]')].filter(el => el.getClientRects().length && !el.querySelector('img'));
	window.places = () => {
		const walker = document.createTreeWalker(article, NodeFilter.SHOW_TEXT), range = document.createRange(), out = [];
		while (walker.nextNode()) {
			const node = walker.currentNode;
			if (node.parentElement.closest('.header-anchor, button, [aria-hidden], .md-block-label, .page-nav, .page-foot')) continue;
			for (let i = 0; i < node.length; i++) {
				range.setStart(node, i); range.setEnd(node, i + 1);
				const box = range.getBoundingClientRect();
				if (box.width && /\S/.test(node.data[i])) out.push({letter: node.data[i], x: box.left, y: box.top, block: node.parentElement.closest('[data-mdpress-inline]')});
			}
		}
		return out;
	};
	window.letters = list => list.map(place => place.letter).join('');
	window.note = () => { window.before = places(); };
	window.moved = () => {
		if (!document.documentElement.classList.contains('two-pages')) return 'one column';
		const now = places();
		if (letters(now) !== letters(before)) return 'other text';
		const at = now.findIndex((place, i) => Math.abs(place.x - before[i].x) > 1 || Math.abs(place.y - before[i].y) > 1.5);
		return at < 0 ? '' : letters(now.slice(at, at + 8)) + ' by ' + (now[at].x - before[at].x).toFixed(1) + ', ' + (now[at].y - before[at].y).toFixed(1);
	};
	window.caret = () => {
		const {focusNode, focusOffset} = getSelection(), range = document.createRange();
		range.setStart(focusNode, focusOffset);
		const box = range.getClientRects()[0] || (focusNode.nodeType === 1 ? focusNode : focusNode.parentElement).getClientRects()[0];
		return [box.left, box.top + box.height / 2];
	};
	window.onScreen = place => place.x > 0 && place.x < innerWidth;
	return blocks.length;
})()`

// twoPagesReady holds once a preview is connected and in two facing pages.
const twoPagesReady = `document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' && document.readyState === 'complete' && document.documentElement.classList.contains('two-pages')`

func openTwoPages(t *testing.T, url string) chromedp.Action[chromedp.Void] {
	t.Helper()
	// Chosen before the page loads: a reload can leave the next step waiting for
	// the page it replaced.
	choose := func(ctx context.Context, target *chromedp.Target) (chromedp.Void, error) {
		_, err := cdp.Call(ctx, target, page.AddScriptToEvaluateOnNewDocument,
			page.AddScriptToEvaluateOnNewDocumentParams{Source: `try { localStorage.setItem('mdpress-pages', '2'); } catch {}`})
		return chromedp.Void{}, err
	}
	return chromedp.Steps(chromedp.EmulateViewport(1440, 900), choose, chromedp.Navigate(url),
		chromedp.Poll[chromedp.Void](twoPagesReady, chromedp.WithPollingTimeout(8*time.Second)),
		chromedp.Poll[chromedp.Void](columnFitsFont, chromedp.WithPollingTimeout(8*time.Second)),
		chromedp.Sleep(300*time.Millisecond))
}

const passageOpen = `document.activeElement.matches('.mdpress-inline-edit .cm-content')`
const passageClosed = `!document.querySelector('.mdpress-inline-edit')`

// A passage is edited where it stands on the two pages: opening it, wherever it
// is clicked, and leaving it move no text, also where it goes on over the page.
func TestServeEditStaysInTwoPages(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	const sentence = "分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升**查询性能**，但是会增加写入开销和存储空间，使用 `kubectl apply` 部署后请核对结果。"
	var body strings.Builder
	for i := range 24 {
		fmt.Fprintf(&body, "第 %d 段。%s\n\n", i, strings.Repeat(sentence, i%4+1))
		switch i {
		case 3:
			body.WriteString("## 小节标题\n\n- 第一项，" + sentence + "\n- 第二项，" + strings.Repeat(sentence, 3) + "\n\n")
		case 7:
			body.WriteString("```go\nfunc alpha() int { return 1 }\n\n" + strings.Repeat("var x = 1 // a line\n", 12) + "```\n\n")
		case 9:
			body.WriteString("| 名称 | 说明 |\n| --- | --- |\n| 甲 | 第一种情况 |\n| 乙 | 第二种情况 |\n\n*表1-1 两种情况的对比和它们各自适用的不同场合*\n\n")
		case 12:
			body.WriteString("> 引用的文字，" + sentence + "\n\n")
		}
	}
	writeTestFile(t, filepath.Join(root, "README.md"), "# 手册\n\n"+body.String())
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url)); err != nil {
		t.Fatal(err)
	}
	count, err := chromedp.Run(ctx, chromedp.Evaluate[int](pagesSetup))
	if err != nil || count < 25 {
		t.Fatalf("%d passages, %v", count, err)
	}
	divided := 0
	for i := range count {
		// The first letters of the passage, and the last ones, which can be on
		// another page.
		for _, end := range []string{"start", "end"} {
			type click struct {
				X, Y    float64
				Name    string
				Letter  int
				Divided bool
			}
			at, err := chromedp.Run(ctx, chromedp.Evaluate[click](fmt.Sprintf(`(() => {
				const block = blocks[%d], own = places().filter(place => block.contains(place.block) || place.block === block);
				const pick = %q === 'start' ? Math.min(6, own.length - 1) : Math.max(0, own.length - 4);
				const probe = own[pick], step = article.clientWidth + parseFloat(getComputedStyle(article).columnGap);
				const turn = Math.floor((probe.x - article.getBoundingClientRect().left) / step);
				if (turn) mdpress.pages.top = mdpress.pages.top + turn * 2 * article.clientHeight + 2;
				note();
				const place = places().filter(place => block.contains(place.block) || place.block === block)[pick];
				return {x: place.x + 3, y: place.y + 8, name: letters(own).slice(0, 10), letter: pick, divided: Math.abs(own[0].x - own.at(-1).x) > article.clientWidth / 2 && own[0].y > own.at(-1).y};
			})()`, i, end)))
			if err != nil {
				t.Fatal(err)
			}
			if at.Divided {
				divided++
			}
			if err := chromedp.Do(ctx, chromedp.MouseClickXY(at.X, at.Y),
				chromedp.Poll[chromedp.Void](passageOpen, chromedp.WithPollingTimeout(8*time.Second)), chromedp.Sleep(80*time.Millisecond)); err != nil {
				t.Fatalf("%s of %s: %v", end, at.Name, err)
			}
			opened, err := chromedp.Run(ctx, chromedp.Evaluate[string](`moved()`))
			if err != nil {
				t.Fatal(err)
			}
			caret, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](`caret()`))
			if err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Do(ctx, browsertest.Keys(kb.Escape), chromedp.Poll[chromedp.Void](passageClosed, chromedp.WithPollingTimeout(30*time.Second)),
				chromedp.Sleep(50*time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			left, err := chromedp.Run(ctx, chromedp.Evaluate[string](`moved()`))
			if err != nil {
				t.Fatal(err)
			}
			if opened != "" || left != "" {
				t.Errorf("%s of %s (divided %v) moved: opened %q, left %q", end, at.Name, at.Divided, opened, left)
			}
			if max(caret[0]-at.X, at.X-caret[0]) > 20 || max(caret[1]-at.Y, at.Y-caret[1]) > 14 {
				t.Errorf("%s of %s (divided %v): clicked %.0f, %.0f and the caret is at %.0f, %.0f", end, at.Name, at.Divided, at.X, at.Y, caret[0], caret[1])
			}
		}
	}
	if divided == 0 {
		t.Error("no passage goes on over a page")
	}
}

// Code breaks over the page at the same line when it is open for editing,
// wherever on the page it stands: the height of the window moves it.
func TestServeEditBreaksCodeWhereThePageDoes(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# 手册\n\n"+strings.Repeat("一行文字。\n\n", 14)+
		"```go\nfunc alpha() int { return 1 }\n\n"+strings.Repeat("var x = 1 // a line\n", 12)+"```\n\n"+strings.Repeat("一行文字。\n\n", 30))
	if err := chromedp.Do(ctx, openTwoPages(t, startBrowserPreview(t, root, true))); err != nil {
		t.Fatal(err)
	}
	divided := 0
	for i := int64(0); i < 16; i++ {
		type click struct {
			X, Y    float64
			Divided bool
		}
		// The window can already be taller while the columns still break at
		// the previous height. Wait for the frame, even on a step that adds
		// no line. A one-pixel width change must also recenter the gutter.
		width, height := 1440+i%2, 620+i*28
		ready := fmt.Sprintf(`(() => {
			const root = document.documentElement, head = document.querySelector('.page-header');
			return root.clientWidth === %d && root.clientHeight === %d &&
				parseInt(root.style.getPropertyValue('--page-room')) === root.clientHeight - head.offsetHeight &&
				document.querySelector('.page-frame').offsetWidth === document.querySelector('.main').clientWidth;
		})()`, width, height)
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, height),
			chromedp.Poll[chromedp.Void](ready, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
			t.Fatalf("waiting for pages at %d x %d: %v", width, height, err)
		}
		if _, err := chromedp.Run(ctx, chromedp.Evaluate[int](pagesSetup)); err != nil {
			t.Fatal(err)
		}
		at, err := chromedp.Run(ctx, chromedp.Evaluate[click](`(() => {
			const block = blocks.find(block => block.textContent.includes('func alpha'));
			note();
			const own = before.filter(place => block.contains(place.block) || place.block === block);
			return {x: own[6].x + 3, y: own[6].y + 8, divided: own[0].x !== own.at(-1).x && own[0].y > own.at(-1).y};
		})()`))
		if err != nil {
			t.Fatal(err)
		}
		if at.Divided {
			divided++
		}
		if err := chromedp.Do(ctx, chromedp.MouseClickXY(at.X, at.Y),
			chromedp.Poll[chromedp.Void](passageOpen, chromedp.WithPollingTimeout(8*time.Second)), chromedp.Sleep(80*time.Millisecond)); err != nil {
			t.Fatalf("%d high: %v", height, err)
		}
		opened, err := chromedp.Run(ctx, chromedp.Evaluate[string](`moved()`))
		if err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx, browsertest.Keys(kb.Escape), chromedp.Poll[chromedp.Void](passageClosed, chromedp.WithPollingTimeout(30*time.Second))); err != nil {
			t.Fatal(err)
		}
		if opened != "" {
			t.Errorf("%d high (divided %v): opening the code moved %s", height, at.Divided, opened)
		}
	}
	if divided == 0 {
		t.Error("the code goes on over no page")
	}
}

// Selected text is painted where it stands on the two pages, once the pointer
// is released too, and nothing moves.
func TestServeSelectionOnTwoPages(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# 手册\n\n"+strings.Repeat("分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能，但是会增加写入开销和存储空间。\n\n", 30))
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url), chromedp.Evaluate[chromedp.Void](pagesSetup)); err != nil {
		t.Fatal(err)
	}
	at, err := chromedp.Run(ctx, chromedp.Evaluate[[3]float64](`(() => {
		const own = places().filter(place => place.block?.matches('p'));
		note();
		return [own[4].x + 2, own[12].x + 2, own[4].y + 9];
	})()`))
	if err != nil {
		t.Fatal(err)
	}
	press := func(event *input.DispatchMouseEventParams) {
		event.Button, event.Buttons, event.ClickCount = input.MouseButtonLeft, 1, 1
	}
	if err := chromedp.Do(ctx,
		chromedp.MouseEvent(chromedp.MousePressed, at[0], at[2], press),
		chromedp.MouseEvent(chromedp.MouseMoved, (at[0]+at[1])/2, at[2], press),
		chromedp.MouseEvent(chromedp.MouseMoved, at[1], at[2], press),
		chromedp.MouseEvent(chromedp.MouseReleased, at[1], at[2], func(event *input.DispatchMouseEventParams) {
			event.Button, event.ClickCount = input.MouseButtonLeft, 1
		}),
		chromedp.Poll[chromedp.Void](`!!document.querySelector('.mdpress-selection-backdrop') && !document.querySelector('.reader-selection-tools').hidden`, chromedp.WithPollingTimeout(6*time.Second)),
	); err != nil {
		t.Fatal(err)
	}
	painted, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(() => {
		const layer = document.querySelector('.mdpress-selection-backdrop'), box = layer.getBoundingClientRect();
		const [left, top, , bottom] = layer.style.clipPath.match(/[\d.]+/g).map(Number);
		const text = window.__mdpressSelectionRange().getBoundingClientRect(), middle = box.top + (top + bottom) / 2;
		const off = [box.left + left - text.left, middle - (text.top + text.bottom) / 2];
		// Chrome paints it well anywhere, but Safari not inside the columns.
		return moved() + (off.some(by => Math.abs(by) > 2) ? ' painted off by ' + off.map(Math.round) : '') +
			(layer.closest('#mdpress-leaves') ? ' painted inside the columns' : '');
	})()`))
	if err != nil || painted != "" {
		t.Errorf("selected text: %s, %v", painted, err)
	}
}

// A paragraph moved whole to the top of the right page has its selection and
// caret there too, not at the foot of the left one, where Chrome drew them.
func TestServeSelectsInFirstParagraphOfPage(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# 手册\n\n"+strings.Repeat("分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能，但是会增加写入开销和存储空间，读多写少时才划算。\n\n", 60))
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url)); err != nil {
		t.Fatal(err)
	}
	for height := int64(800); height <= 1000; height += 20 {
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(1440, height), chromedp.Sleep(400*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		// The third letter of the first paragraph on the right page, if it starts
		// there with no space left out below the one before.
		at := eval[[]float64](t, ctx, `(() => {
			const page = document.querySelector('#mdpress-leaves').getBoundingClientRect();
			const first = [...document.querySelectorAll('#main-content > p')].find(p => p.getClientRects()[0].left > page.left + page.width / 2);
			if (!first || first.getClientRects()[0].top > page.top + 4) return [];
			window.first = first;
			const range = document.createRange(), text = document.createTreeWalker(first, NodeFilter.SHOW_TEXT).nextNode();
			range.setStart(text, 2); range.setEnd(text, 3);
			const box = range.getBoundingClientRect();
			return [box.left + box.width / 2, box.top + box.height / 2];
		})()`)
		if len(at) == 0 {
			continue
		}
		if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1], chromedp.ClickCount(2)),
			chromedp.Poll[chromedp.Void](passageOpen, chromedp.WithPollingTimeout(8*time.Second)), chromedp.Sleep(100*time.Millisecond)); err != nil {
			t.Fatalf("%d high: %v", height, err)
		}
		if wrong := eval[string](t, ctx, `(() => {
			const editor = document.querySelector('.mdpress-inline-edit'), selection = getSelection();
			if (!first.contains(editor) || !selection.toString()) return 'nothing selected';
			const text = selection.getRangeAt(0).getBoundingClientRect(), content = editor.querySelector('.cm-content');
			const drawn = [...editor.querySelectorAll('.cm-selectionBackground')].filter(box => getComputedStyle(box).visibility === 'visible').map(box => box.getBoundingClientRect());
			if (!drawn.length) return getComputedStyle(content.querySelector('.cm-line'), '::selection').backgroundColor === 'rgba(0, 0, 0, 0)' ? 'the selection is not shown' : '';
			return drawn.some(box => Math.abs(box.left - text.left) > 3 || Math.abs(box.top - text.top) > 8) ? 'drawn at ' + [drawn[0].left, drawn[0].top] + ' for text at ' + [text.left, text.top] : '';
		})()`); wrong != "" {
			t.Errorf("%d high: %s", height, wrong)
		}
		return
	}
	t.Error("no paragraph starts the right page")
}

// Typing in a passage lets the text flow on from page to page, the arrow keys
// follow its lines over the page, and the pages turn when the caret leaves them.
func TestServeWritingFlowsOverTwoPages(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	var body strings.Builder
	// The second one has many lines on both pages, whatever the fonts here.
	for i := range 14 {
		fmt.Fprintf(&body, "第 %d 段。%s\n\n", i, strings.Repeat("分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能，但是会增加写入开销和存储空间。", []int{4, 7, 5}[i%3]))
	}
	writeTestFile(t, filepath.Join(root, "README.md"), "# 手册\n\n"+body.String())
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url), chromedp.Evaluate[chromedp.Void](pagesSetup)); err != nil {
		t.Fatal(err)
	}
	// The passage that goes on from the left page to the right one, and its lines.
	type start struct {
		X, Y  float64
		Lines int
		Index int
	}
	const lines = `(block => {
		const out = [], range = document.createRange(), walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT);
		while (walker.nextNode()) for (let i = 0; i < walker.currentNode.length; i++) {
			range.setStart(walker.currentNode, i); range.setEnd(walker.currentNode, i + 1);
			const box = range.getClientRects()[0], last = out.at(-1);
			if (!box?.width) continue;
			if (!last || box.top > last.y + 14 || box.top < last.y - 14) out.push({x: box.left, y: box.top});
		}
		return out;
	})`
	at, err := chromedp.Run(ctx, chromedp.Evaluate[start](`(() => {
		window.linesOf = `+lines+`;
		const index = blocks.findIndex(block => { const own = linesOf(block); return own[0].x < innerWidth / 2 && own.at(-1).x > innerWidth / 2 && own.at(-1).x < innerWidth; });
		const own = linesOf(window.passage = blocks[index]);
		// In the middle of a character, wherever the font has it.
		const at = document.createTreeWalker(passage, NodeFilter.SHOW_TEXT).nextNode(), range = document.createRange();
		range.setStart(at, at.data.indexOf('段')); range.setEnd(at, at.data.indexOf('段') + 1);
		const box = range.getBoundingClientRect();
		return {x: box.left + box.width / 2, y: box.top + box.height / 2, lines: own.length, index};
	})()`))
	if err != nil || at.Lines < 3 {
		t.Fatalf("no passage goes on over the page: %+v, %v", at, err)
	}
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(at.X, at.Y), chromedp.Poll[chromedp.Void](passageOpen, chromedp.WithPollingTimeout(8*time.Second)),
		chromedp.Sleep(80*time.Millisecond)); err != nil {
		state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`JSON.stringify([%v, %v, document.elementFromPoint(%v, %v)?.outerHTML.slice(0, 120),
			document.activeElement.className, document.documentElement.className, passage.isConnected, passage.getClientRects().length,
			getSelection().toString().length, document.querySelector('.mdpress-inline-edit')?.outerHTML.slice(0, 200)])`, at.X, at.Y, at.X, at.Y)))
		t.Fatalf("a click opens no passage: %v %s", err, state)
	}
	line := func() int {
		t.Helper()
		n, err := chromedp.Run(ctx, chromedp.Evaluate[int](`(() => {
			const [x, y] = caret();
			return linesOf(passage).findIndex(line => Math.abs(line.y + 10 - y) < 14 && (x > innerWidth / 2) === (line.x > innerWidth / 2));
		})()`))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, way := range []struct {
		key  string
		step int
	}{{kb.ArrowDown, 1}, {kb.ArrowUp, -1}} {
		for range at.Lines - 1 {
			before := line()
			if err := chromedp.Do(ctx, browsertest.Keys(way.key), chromedp.Sleep(60*time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			if now := line(); now != before+way.step {
				t.Fatalf("%q moved the caret from line %d to %d of %d", way.key, before, now, at.Lines)
			}
		}
	}
	native, err := chromedp.Run(ctx, chromedp.Evaluate[string](`[getComputedStyle(passage.querySelector('.cm-line')).caretColor !== 'rgba(0, 0, 0, 0)', getComputedStyle(passage.querySelector('.cm-cursor-primary')).visibility].join()`))
	if err != nil || native != "true,hidden" {
		t.Errorf("a passage on two pages has the caret of the browser: %s, %v", native, err)
	}
	// Enough text to move the caret to the pages after these.
	if err := chromedp.Do(ctx, browsertest.Keys(strings.Repeat("ZQZ words ", 200)),
		chromedp.Poll[chromedp.Void](`article.scrollLeft > 0 && (() => { const [x] = caret(); return x > 0 && x < innerWidth; })()`, chromedp.WithPollingTimeout(5*time.Second))); err != nil {
		state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify([article.scrollLeft, caret(), document.documentElement.className, passage.getClientRects().length])`))
		t.Fatalf("the caret is out of view: %v %s", err, state)
	}
	paged, err := chromedp.Run(ctx, chromedp.Evaluate[string](`[document.documentElement.classList.contains('two-pages'), article.scrollTop, Math.round(article.scrollLeft / 10)].join()`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(paged, "true,0,") {
		t.Errorf("the pages while writing: %s", paged)
	}
	if err := chromedp.Do(ctx, pollSavedMarkdown("index.html", "ZQZ words ZQZ", false, 8*time.Second), browsertest.Keys(kb.Escape),
		chromedp.Poll[chromedp.Void](passageClosed+` && article.textContent.includes('ZQZ') && document.documentElement.classList.contains('two-pages')`, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
		t.Fatal(err)
	}
}

// A chapter of one page is edited where it stands in the middle, and gets a
// page beside it once the text needs one.
func TestServeOnePageGrowsIntoTwo(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# 手册\n\n第一段文字。\n\n第二段文字，在这里继续写。\n\n第三段文字。\n")
	url := startBrowserPreview(t, root, true)
	const alone = `document.documentElement.classList.contains('one-page')`
	if err := chromedp.Do(ctx, openTwoPages(t, url), chromedp.Evaluate[chromedp.Void](pagesSetup)); err != nil {
		t.Fatal(err)
	}
	at, err := chromedp.Run(ctx, chromedp.Evaluate[[]float64](`(() => { note(); const box = blocks.find(el => el.textContent.startsWith('第二')).getBoundingClientRect(); return [box.left + 60, box.top + 12, +`+alone+`]; })()`))
	if err != nil || at[2] != 1 {
		t.Fatalf("the chapter is on one page: %v, %v", at, err)
	}
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1]),
		chromedp.Poll[chromedp.Void](passageOpen, chromedp.WithPollingTimeout(8*time.Second)), chromedp.Sleep(150*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	moved, err := chromedp.Run(ctx, chromedp.Evaluate[string](`moved() + (`+alone+` ? '' : ' not one page')`))
	if err != nil || moved != "" {
		t.Errorf("opening a passage moved %q, %v", moved, err)
	}
	if err := chromedp.Do(ctx, browsertest.Keys(strings.Repeat("接着写下去的文字，", 100)),
		chromedp.Poll[chromedp.Void](`!`+alone+` && document.documentElement.classList.contains('two-pages') && (() => { const [x] = caret(); return x > innerWidth / 2 && x < innerWidth; })()`,
			chromedp.WithPollingTimeout(5*time.Second)),
		pollSavedMarkdown("index.html", "接着写下去的文字，接着", false, 8*time.Second), browsertest.Keys(kb.Escape),
		chromedp.Poll[chromedp.Void](passageClosed+` && !`+alone+` && document.querySelectorAll('.page-folio')[1].textContent.startsWith('2 / ')`,
			chromedp.WithPollingTimeout(8*time.Second))); err != nil {
		state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify([document.documentElement.className, article.scrollLeft, caret(), article.textContent.length, getComputedStyle(article).height, getComputedStyle(article).columnWidth])`))
		t.Fatalf("a second page for longer text: %v %s", err, state)
	}
}

// The editor counts a passage divided between pages as no taller than one, and
// would leave out the last lines of a much longer one: it takes one column.
func TestServeEditLongCodeInOneColumn(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# Book\n\nBefore the code.\n\n```go\n"+strings.Repeat("var x = 1\n", 120)+"```\n\nAfter the code.\n")
	url := startBrowserPreview(t, root, true)
	const paged = `document.documentElement.classList.contains('two-pages')`
	if err := chromedp.Do(ctx, openTwoPages(t, url)); err != nil {
		t.Fatal(err)
	}
	at, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](`(() => {
		const box = document.querySelector('#main-content pre code').getClientRects()[0];
		return [box.left + 12, box.top + 30];
	})()`))
	if err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1]),
		chromedp.Poll[chromedp.Void](passageOpen+` && !`+paged, chromedp.WithPollingTimeout(8*time.Second)),
		browsertest.Keys(kb.Escape),
		chromedp.Poll[chromedp.Void](passageClosed+` && `+paged, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
		t.Fatal(err)
	}
}

// The code of a diagram opens above its drawing, on the pages being read. The
// drawing alone, however tall by itself, is no reason to take one column.
func TestServeEditDiagramStaysInTwoPages(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	paragraph := strings.Repeat("Some text around the diagram that fills the page with words. ", 8) + "\n\n"
	fence := func(kind, format string, lines int) string {
		var code strings.Builder
		for i := range lines {
			fmt.Fprintf(&code, format+"\n", i, i+1)
		}
		return "```mermaid\n" + kind + "\n" + code.String() + "```\n\n"
	}
	// A small one low on a right page, a tall one, one that the text after it
	// went past, a tall one of short code, and one with more lines of code than
	// a page has. Which of the captioned ones the text goes past depends on the
	// fonts.
	captioned, chain := "", ""
	for i := range 16 {
		chain += fmt.Sprintf(" --> S%d", i+1)
	}
	for i := range 6 {
		captioned += strings.Repeat(paragraph, 2+i%3) + fence("graph TD", "  S%d --> S%d", 14) + fmt.Sprintf("Figure 1-%d The steps\n\n", i+1) + strings.Repeat(paragraph, 5)
	}
	writeTestFile(t, filepath.Join(root, "README.md"), "# Diagrams\n\n"+
		strings.Repeat(paragraph, 3)+fence("graph TD", "  S%d --> S%d", 3)+
		strings.Repeat(paragraph, 5)+fence("graph TD", "  S%d --> S%d", 16)+
		captioned+"```mermaid\ngraph TD\n  S0"+chain+"\n```\n\n"+strings.Repeat(paragraph, 3)+fence("sequenceDiagram", "  Alice->>Bob: Message %d of %d", 35)+strings.Repeat(paragraph, 6))
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url),
		chromedp.Poll[chromedp.Void](`document.querySelectorAll('#mdpress-leaves .mermaid-diagram svg').length === 10`, chromedp.WithPollingTimeout(30*time.Second)),
		chromedp.Sleep(500*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	const where = `(() => {
		const all = [...document.querySelectorAll('#mdpress-leaves [data-mdpress-inline]')].filter(el => el.querySelector('.mermaid-diagram, .md-block-mermaid'));
		return JSON.stringify([document.querySelector('#mdpress-leaves').scrollLeft, all.map(el => [...el.getClientRects()].map(box => [box.x, box.y, box.width, box.height].map(Math.round)))]);
	})()`
	type state struct {
		Two, Seen, Fits, Room bool
		Turned                float64
	}
	rooms := 0
	for _, diagram := range []struct{ name, svg string }{
		{"small", "all[0]"}, {"tall", "all[1]"}, {"captioned", "all.find(svg => svg.closest('.page-afloat'))"}, {"chained", "all.at(-2)"}, {"long", "all.at(-1)"},
		// The text that went past it filled the page before. That takes a
		// drawing that grew after the pages were divided, in the right place.
		{"overleaf", "await overleaf(all)"},
	} {
		name := diagram.name
		at, err := chromedp.Run(ctx, chromedp.Evaluate[struct {
			X, Y float64
		}](fmt.Sprintf(`(async () => {
			const overleaf = async all => {
				const style = document.head.appendChild(document.createElement('style')), leaves = document.querySelector('#mdpress-leaves');
				const step = (leaves.clientWidth + parseFloat(getComputedStyle(leaves).columnGap)) / 2;
				const page = box => Math.floor((box.left - leaves.getBoundingClientRect().left + leaves.scrollLeft) / step);
				for (let at = 0; at < 48; at++) {
					style.textContent = '#main-content > h1 + p { padding-bottom: calc(' + at %% 12 + ' * var(--page-line)); }' +
						'#mdpress-leaves p { letter-spacing: ' + Math.floor(at / 12) / 2 + 'px; }' +
						'.page-afloat > .mermaid-diagram { margin-block: 20px !important; }';
					document.dispatchEvent(new Event('mdpress-typography'));
					await new Promise(done => setTimeout(done, 120));
					const found = all.find(svg => {
						const block = svg.closest('.page-afloat');
						if (!block) return false;
						const stands = page(block.getBoundingClientRect()), before = [...block.previousElementSibling.getClientRects()].at(-1);
						return stands %% 2 === 0 && page(before) === stands - 2 && before.bottom < leaves.getBoundingClientRect().top + leaves.clientHeight - 100;
					});
					if (found) return found;
				}
			};
			const all = [...document.querySelectorAll('#mdpress-leaves .mermaid-diagram svg')], svg = %s;
			if (!svg) throw new Error('the text went past no diagram');
			mdpress.pages.show(svg);
			window.turned = document.querySelector('#mdpress-leaves').scrollLeft;
			const box = svg.getBoundingClientRect();
			window.drawn = box.height;
			return {x: box.left + box.width / 2, y: box.top + 12};
		})()`, diagram.svg), chromedp.EvalAwaitPromise))
		if err != nil {
			t.Fatal(err)
		}
		read, err := chromedp.Run(ctx, chromedp.Evaluate[string](where))
		if err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx, chromedp.MouseClickXY(at.X, at.Y),
			chromedp.Poll[chromedp.Void](`document.querySelector('.mdpress-inline-edit .md-mermaid-live > svg')`, chromedp.WithPollingTimeout(15*time.Second)),
			chromedp.Sleep(400*time.Millisecond)); err != nil {
			seen, _ := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`(() => {
				const at = document.elementFromPoint(%f, %f), open = document.querySelector('.mdpress-inline-edit');
				return JSON.stringify({at: at?.outerHTML.slice(0, 200), open: open?.outerHTML.slice(-600), page: document.documentElement.className, focus: document.activeElement?.className});
			})()`, at.X, at.Y)))
			t.Fatalf("open %s: %v; %s", name, err, seen)
		}
		check := func(when string) {
			t.Helper()
			now, err := chromedp.Run(ctx, chromedp.Evaluate[state](`(() => {
				const leaves = document.querySelector('#mdpress-leaves'), page = leaves.getBoundingClientRect();
				const svg = document.querySelector('.md-mermaid-live > svg'), box = svg.getBoundingClientRect();
				// The facing page holds any drawing. Below code on the right page
				// there must be room to read it, which depends on the fonts.
				const code = [...document.querySelectorAll('.mdpress-inline-edit .cm-line')].at(-1).getBoundingClientRect();
				const left = code.right < page.left + page.width / 2, right = !left && code.right <= page.right + 1;
				const room = left || right && page.top + leaves.clientHeight - code.bottom > Math.max(200, Math.min(svg.viewBox.baseVal.height * 10 / 16, drawn * .6) + 60);
				return {two: document.documentElement.classList.contains('two-pages'), turned: leaves.scrollLeft - turned, room,
					seen: box.left >= page.left && box.right <= page.right + 1, fits: box.top >= page.top - 1 && box.bottom <= page.top + leaves.clientHeight + 1};
			})()`))
			if err != nil {
				t.Fatal(err)
			}
			if !now.Two || now.Turned != 0 || !now.Fits || now.Room && !now.Seen {
				t.Errorf("%s, %s: %+v", name, when, now)
			}
			if now.Room {
				rooms++
			}
		}
		check("opened")
		if err := chromedp.Do(ctx, browsertest.Keys(kb.End), browsertest.Keys(kb.Enter), browsertest.Keys("%% a note"), chromedp.Sleep(400*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		check("written in")
		if err := chromedp.Do(ctx, browsertest.Keys(kb.Escape),
			chromedp.Poll[chromedp.Void](passageClosed, chromedp.WithPollingTimeout(30*time.Second)),
			chromedp.Sleep(time.Second)); err != nil {
			t.Fatal(err)
		}
		if after, err := chromedp.Run(ctx, chromedp.Evaluate[string](where)); err != nil || after != read {
			t.Errorf("%s, closed: %s, %v; before %s", name, after, err, read)
		}
	}
	if rooms == 0 {
		t.Error("no page had room for a drawing beside its code")
	}
}

// A click on the space around the text ends an edit as one between the
// passages does. The page then shows what was written, instead of keeping the
// layout of the edit until something else ends it.
func TestServeClickAroundTheTextEndsEdit(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	long := strings.Repeat("Words of a paragraph that goes on for a while, so that it takes up more than one line.\n\n", 60)
	names := []string{"Margin", "Turn", "Header", "Column"}
	var body strings.Builder
	for _, name := range append(names, "Drag") {
		body.WriteString(name + "-word begins this paragraph.\n\n")
	}
	writeTestFile(t, filepath.Join(root, "README.md"), "# Manual\n\n"+body.String()+long)
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url), chromedp.Evaluate[chromedp.Void](chapterSetup)); err != nil {
		t.Fatal(err)
	}
	const spread = `document.querySelector('.page-folio').textContent`
	for _, name := range names {
		at := ""
		switch name {
		case "Margin": // below the text of the pages
			at = `(() => { const box = document.querySelector('#mdpress-leaves').getBoundingClientRect(); return [box.left + 80, (box.bottom + innerHeight) / 2]; })()`
		case "Turn": // the margin beside them turns the pages
			at = `(() => { const box = document.querySelector('.page-turn[data-turn="1"]').getBoundingClientRect(); return [box.right - 8, box.top + box.height / 2]; })()`
		case "Header":
			at = `(() => { const box = document.querySelector('.page-header').getBoundingClientRect(); return [box.left + box.width / 2, box.top + box.height / 2]; })()`
		case "Column": // beside the text in one column
			eval[chromedp.Void](t, ctx, `window.__setPages(false)`)
			waitFor(t, ctx, "show one column", `!document.documentElement.classList.contains('two-pages')`)
			at = `(() => { const box = document.querySelector('.main').getBoundingClientRect(); return [box.right - 30, innerHeight / 2]; })()`
		}
		clickWord(t, ctx, name+"-word")
		waitFor(t, ctx, "open the passage "+name, passageOpen)
		if err := chromedp.Do(ctx, browsertest.Keys(name[:1]+"ZQZ"), pollSavedMarkdown("index.html", name[:1]+"ZQZ", false, 8*time.Second)); err != nil {
			t.Fatal(err)
		}
		before := eval[string](t, ctx, spread)
		point := eval[[2]float64](t, ctx, at)
		if err := chromedp.Do(ctx, chromedp.MouseClickXY(point[0], point[1])); err != nil {
			t.Fatal(err)
		}
		waitFor(t, ctx, "end the edit of "+name, passageClosed)
		if err := chromedp.Do(ctx, chromedp.Sleep(900*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		if name != "Column" {
			if after := eval[string](t, ctx, spread); (after != before) != (name == "Turn") {
				t.Errorf("%s: the pages went from %s to %s", name, before, after)
			}
		}
		if name == "Turn" {
			eval[chromedp.Void](t, ctx, `mdpress.pages.turn(-1)`)
		}
	}

	// A drag that begins in the passage and ends there selects.
	eval[chromedp.Void](t, ctx, `window.__setPages(true)`)
	waitFor(t, ctx, "show two pages", twoPagesReady)
	clickWord(t, ctx, "Drag-word")
	waitFor(t, ctx, "open the passage again", passageOpen)
	from := eval[[2]float64](t, ctx, `(() => { const box = document.querySelector('.mdpress-inline-edit').getBoundingClientRect(); return [box.left + 40, box.top + 12]; })()`)
	to := [2]float64{eval[float64](t, ctx, `document.querySelector('#mdpress-leaves').getBoundingClientRect().left - 12`), from[1]}
	if err := chromedp.Do(ctx, chromedp.MouseEvent(chromedp.MousePressed, from[0], from[1], chromedp.ButtonLeft, chromedp.ClickCount(1)),
		chromedp.MouseEvent(chromedp.MouseMoved, to[0], to[1], chromedp.ButtonLeft),
		chromedp.MouseEvent(chromedp.MouseReleased, to[0], to[1], chromedp.ButtonLeft, chromedp.ClickCount(1)),
		chromedp.Sleep(700*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if eval[bool](t, ctx, passageClosed) {
		t.Error("a drag out of the passage ended the edit")
	}
}
