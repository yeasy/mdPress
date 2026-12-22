package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestSiteChineseLinesEndBetweenWords: browsers break Chinese after any
// character, so words came apart at the ends of lines. The marks that prevent
// it must not show in the text: search, copying and highlights read across
// them.
func TestSiteChineseLinesEndBetweenWords(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	const text = "分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能，但是会增加写入开销和存储空间。"
	gen.AddChapter(SiteChapter{Title: "原理", Filename: "guide.html",
		Content: `<h1>原理</h1><h2 id="long">为什么需要重新理解缓存一致性协议</h2><p id="plain">` + text + `</p>` +
			`<p id="mixed">使用Docker启动后的3个服务会<strong>自动注册</strong>到集群，第3章介绍了“容器”的概念，请运行<code>kubectl apply</code>命令。</p>` +
			`<ul><li id="item">读多写少的业务场景下，合理使用缓存能够降低数据库压力。<ul><li>嵌套</li></ul></li></ul>` +
			`<p id="ja" lang="ja">データベースのインデックスは検索性能を大きく向上させますが、書き込みの負荷は増えます。</p>` +
			`<p id="en">Plain English text that is long enough to wrap on a narrow screen.</p>`,
		Headings: []SiteNavHeading{{Title: "为什么需要重新理解缓存一致性协议", ID: "long"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const lines = `(id => {
		const walker = document.createTreeWalker(document.getElementById(id), NodeFilter.SHOW_TEXT);
		const range = document.createRange();
		let out = '', bottom = null;
		while (walker.nextNode()) {
			const node = walker.currentNode;
			if (node.parentElement.closest('.header-anchor, li li')) continue;
			for (let i = 0; i < node.length; i++) {
				range.setStart(node, i); range.setEnd(node, i + 1);
				const rect = range.getBoundingClientRect();
				if (!rect.height) continue;
				if (bottom !== null && rect.top >= bottom - 2) out += '|';
				bottom = rect.bottom;
				out += node.data[i];
			}
		}
		return out;
	})`
	split := func(wrapped string, words ...string) {
		t.Helper()
		if !strings.Contains(wrapped, "|") {
			t.Errorf("the block does not wrap: %q", wrapped)
		}
		for _, word := range words {
			if !strings.Contains(wrapped, word) {
				t.Errorf("%q is split across lines in %q", word, wrapped)
			}
		}
	}
	// Several widths, so that every word meets the end of a line.
	for _, width := range []int{300, 320, 340, 360, 375, 390, 414} {
		var plain, item, mixed string
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(int64(width), 900),
			chromedp.Navigate(srv.URL+"/guide.html"),
			chromedp.WaitReady(chromedp.CSS("#plain.phrase-wrapped")),
			evalInto(lines+`('plain')`, &plain),
			evalInto(lines+`('item')`, &item),
			evalInto(lines+`('mixed')`, &mixed),
		); err != nil {
			t.Fatalf("%dpx: %v", width, err)
		}
		split(plain, "分布式", "系统", "需要", "一致性", "可用性", "权衡，", "数据库", "索引", "显著", "提升", "查询", "写入", "存储", "空间。")
		split(item, "业务", "场景下，", "合理", "缓存", "能够", "数据库", "压力。")
		split(mixed, "使用", "Docker", "启动后的", "3个", "自动", "注册", "第3章", "“容器”", "概念，", "命令。")
	}

	var got struct {
		Text, Rendered, Copied, Found string
		Marks, Gaps, Highlights       int
		Japanese, English, Outline    bool
	}
	if err := chromedp.Do(ctx,
		evalInto(`(() => {
			const p = document.getElementById('plain'), mixed = document.getElementById('mixed');
			const selection = getSelection(), range = document.createRange();
			range.selectNodeContents(p);
			selection.removeAllRanges(); selection.addRange(range);
			const copied = selection.toString();
			selection.removeAllRanges();
			window.find('数据库索引能够显著提升');
			const found = selection.toString();
			selection.removeAllRanges();
			const runs = mdpress.textRuns(p);
			return {
				text: p.textContent, rendered: p.innerText, copied, found,
				marks: runs.length, gaps: mixed.querySelectorAll('.phrase-gap').length,
				highlights: mdpress.runRange(runs[0], 20, 25).toString() === '数据库索引' ? 1 : 0,
				japanese: !!document.querySelector('#ja wbr'), english: !!document.querySelector('#en wbr'),
				outline: !!document.querySelector('.toc-link .phrase-break'),
			};
		})()`, &got),
	); err != nil {
		t.Fatal(err)
	}
	if got.Text != text || got.Rendered != text || got.Copied != text || got.Found != "数据库索引能够显著提升" {
		t.Errorf("line breaks changed what the page says: %+v", got)
	}
	if got.Marks != 1 || got.Highlights != 1 {
		t.Errorf("search should read the paragraph as one text: %+v", got)
	}
	if got.Gaps == 0 || got.Japanese || got.English || !got.Outline {
		t.Errorf("only Chinese text and the page outline should be prepared: %+v", got)
	}

	// Preparing a block again, or taking the marks out, leaves no trace.
	var again struct{ Same, Clean bool }
	if err := chromedp.Do(ctx, evalInto(`(() => {
		const p = document.getElementById('mixed'), before = p.innerHTML;
		mdpress.wrapPhrases(p); mdpress.wrapPhrases(document.querySelector('.content'));
		const same = p.innerHTML === before;
		mdpress.unwrapPhrases(p);
		return { same, clean: !p.querySelector('wbr, .phrase-break') && !p.hasAttribute('class') && p.childNodes.length === 5 };
	})()`, &again)); err != nil {
		t.Fatal(err)
	}
	if !again.Same || !again.Clean {
		t.Errorf("phrase breaks are not repeatable: %+v", again)
	}
}

// TestSiteChineseSearchAndNotesCrossPhraseBreaks: a search match and a saved
// highlight cover several words, each a text node of its own.
func TestSiteChineseSearchAndNotesCrossPhraseBreaks(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "原理", Filename: "guide.html",
		Content: `<h1>原理</h1><p id="plain">分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能。</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	runSearch(t, ctx, srv.URL+"/guide.html", "数据库索引")
	var marked string
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.search-results a').click()`),
		chromedp.Poll[chromedp.Void](`CSS.highlights.get('mdpress-search')?.size > 0`),
		evalInto(`[...CSS.highlights.get('mdpress-search')].map(String).join()`, &marked),
	); err != nil {
		t.Fatal(err)
	}
	if marked != "数据库索引" {
		t.Errorf("search marked %q", marked)
	}

	var note struct {
		Marks int
		Text  string
		Kept  bool
	}
	if err := chromedp.Do(ctx,
		chromedp.WaitReady(chromedp.CSS(".reader-selection-tools")),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const range = mdpress.runRange(mdpress.textRuns(document.getElementById('plain'))[0], 20, 25);
			getSelection().removeAllRanges(); getSelection().addRange(range);
			document.dispatchEvent(new Event('selectionchange')); document.dispatchEvent(new MouseEvent('mouseup', {bubbles: true}));
		})()`),
		chromedp.Poll[chromedp.Void](`!document.querySelector('.reader-selection-tools').hidden`),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.reader-selection-tools [data-action=highlight]').click()`),
		chromedp.Poll[chromedp.Void](`document.querySelector('#plain mark')`),
		evalInto(`({
			marks: document.querySelectorAll('#plain mark').length,
			text: document.querySelector('#plain mark').textContent,
			kept: !!document.querySelector('#plain.phrase-wrapped mark .phrase-break'),
		})`, &note),
	); err != nil {
		t.Fatal(err)
	}
	if note.Marks != 1 || note.Text != "数据库索引" || !note.Kept {
		t.Errorf("a highlight should be one mark with its line breaks: %+v", note)
	}
}
