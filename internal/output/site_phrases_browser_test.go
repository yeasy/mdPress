package output

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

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
			`<ul><li id="item">读多写少的业务场景下，合理使用缓存能够降低数据库压力，也会带来数据不一致的风险。<ul><li>嵌套</li></ul></li></ul>` +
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
		split(item, "业务", "场景下，", "合理", "缓存", "能够", "数据库", "压力，", "风险。")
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
				japanese: !!document.querySelector('#ja wbr'), english: !!document.querySelector('#en wbr, #en[class], #en .phrase-line'),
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
// TestSiteChapterTurnFinishesItsLines: a chapter turned to from the page is
// shown once its first screens are prepared. The rest must end up exactly as
// on a page loaded by itself.
func TestSiteChapterTurnFinishesItsLines(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	for _, name := range []string{"one", "two"} {
		var body strings.Builder
		fmt.Fprintf(&body, "<h1>%s</h1>", name)
		for i := range 120 {
			fmt.Fprintf(&body, "<p>第%d段：分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能，但是会增加写入开销和存储空间。</p>", i)
		}
		body.WriteString("<pre><code>a very long line " + strings.Repeat("of code ", 60) + "</code></pre>")
		gen.AddChapter(SiteChapter{Title: name, Filename: name + ".html", Content: body.String()})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const settled = `document.querySelectorAll('#main-content p.phrase-set').length === 120`
	const article = `[...document.querySelectorAll('#main-content p, #main-content pre')].map(el => [el.className, el.tabIndex, el.getAttribute('role'), el.innerHTML].join(' ')).join('\n')`
	var turned, loaded string
	var sameDocument bool
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1000, 800),
		chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.Poll[chromedp.Void](settled),
		chromedp.Evaluate[chromedp.Void](`(() => { window.sameDocument = true; document.querySelector('.page-nav a.next').click(); })()`),
		chromedp.Poll[chromedp.Void](`location.pathname === '/two.html' && `+settled),
		evalInto(`window.sameDocument === true`, &sameDocument),
		evalInto(article, &turned),
		chromedp.Navigate(srv.URL+"/two.html"),
		chromedp.Poll[chromedp.Void](settled),
		evalInto(article, &loaded),
	); err != nil {
		t.Fatal(err)
	}
	if !sameDocument {
		t.Error("the chapter was loaded as a new page")
	}
	if turned != loaded {
		a, b := strings.Split(turned, "\n"), strings.Split(loaded, "\n")
		for i := range min(len(a), len(b)) {
			if a[i] != b[i] {
				t.Errorf("block %d of a chapter turned to is %s\nand loaded %s", i, a[i], b[i])
				break
			}
		}
	}
}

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

// TestSiteChineseLinesShareOneWidth: ending lines between words left them up
// to a long word short of the edge. They are justified, with breaks chosen for
// the whole paragraph so that no line is spread far more than the rest.
func TestSiteChineseLinesShareOneWidth(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	long := `<p id="plain">分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能，但是会增加写入开销和存储空间。使用Docker启动后的3个服务会<strong>自动注册</strong>到集群，第3章介绍了“容器”的概念，请运行<code>kubectl apply</code>命令。</p>`
	const note = `<sup><a href="#fn">12</a></sup>`
	gen.AddChapter(SiteChapter{Title: "原理", Filename: "guide.html",
		Content: `<h1>原理</h1>` + long +
			`<p id="short">一个镜像可以创建多个相互独立的容器。</p>` +
			`<p id="broken">读多写少的业务场景下，合理使用缓存能够降低数据库压力，也会带来风险。<br>第二行没有写满一行就结束。</p>` +
			`<p id="noted">任何可能出错的事情最终都会出错` + note + `，因此可靠的软件必须假设网络` + note + `、磁盘以及依赖服务随时可能发生故障，并在设计之初准备好重试与降级的办法。` + note + `</p>`})
	gen.AddChapter(SiteChapter{Title: "长章", Filename: "long.html", Content: `<h1>长章</h1>` + strings.Repeat(strings.Replace(long, ` id="plain"`, "", 1), 1300)})
	var quoted strings.Builder
	for width := 14; width < 34; width++ {
		fmt.Fprintf(&quoted, `<p style="width: %dem">分布式系统需要在一致性与可用性之间权衡，数据库索引能够提升查询性能，这一章介绍了“容器”的概念。</p>`, width)
	}
	gen.AddChapter(SiteChapter{Title: "引号", Filename: "brackets.html", Content: `<h1>引号</h1>` + quoted.String()})
	var menus strings.Builder
	for width := 20; width < 48; width++ {
		fmt.Fprintf(&menus, `<p style="width: %dem">要切换书，点侧栏顶部的书名；没有侧栏时点工具栏的「已打开的书」。同一菜单里还有「打开…」「新建标签页」「复制标签页」和「并排打开」。在菜单里选「显示标签栏」可以恢复窗口标签栏。</p>`, width)
	}
	gen.AddChapter(SiteChapter{Title: "菜单", Filename: "menus.html", Content: `<h1>菜单</h1>` + menus.String()})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	// The lines of a block: how far each ends from the edge, and the widest
	// space between two of its Chinese characters, both in ems. Without a
	// Chinese font a character is narrower than an em.
	const measure = `(block => {
		const size = parseFloat(getComputedStyle(block).fontSize), edge = block.getBoundingClientRect().right;
		const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT), range = document.createRange();
		const lines = [];
		const canvas = document.createElement('canvas').getContext('2d');
		canvas.font = getComputedStyle(block).font;
		const advance = canvas.measureText('汉').width;
		let line = null, before = null;
		while (walker.nextNode()) {
			for (let i = 0; i < walker.currentNode.length; i++) {
				range.setStart(walker.currentNode, i); range.setEnd(walker.currentNode, i + 1);
				const rect = range.getBoundingClientRect(), han = /\p{Script=Han}/u.test(walker.currentNode.data[i]);
				if (!rect.width || walker.currentNode.parentElement.closest('sup')) continue;
				if (!before || rect.top > before.rect.bottom - 2) lines.push(line = { spread: 0 });
				else if (han && before.han) line.spread = Math.max(line.spread, (rect.left - before.rect.left - advance) / size);
				// Code keeps the space it is broken at.
				line.short = walker.currentNode.parentElement.closest('code') ? 0 : (edge - rect.right) / size;
				before = { rect, han };
			}
		}
		return lines;
	})`
	type line struct{ Spread, Short float64 }
	// Chrome trims a bracket that starts a line, which left the last line half
	// a character to spread.
	var brackets struct {
		Found int
		Worst float64
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1100, 900), chromedp.Navigate(srv.URL+"/brackets.html"),
		chromedp.WaitReady(chromedp.CSS("p.phrase-set")),
		evalInto(`(() => {
			const measure = `+measure+`, out = {found: 0, worst: 0};
			for (const block of document.querySelectorAll('p.phrase-set')) {
				const ends = block.querySelectorAll('.phrase-line'), next = ends[ends.length - 1].nextSibling;
				if (!next || next.data?.[0] !== '“') continue;
				out.found++;
				out.worst = Math.max(out.worst, measure(block).at(-1).spread);
			}
			return out;
		})()`, &brackets)); err != nil {
		t.Fatal(err)
	}
	if brackets.Found == 0 || brackets.Worst > .05 {
		t.Errorf("last lines that start with a bracket: %+v", brackets)
	}
	// Chrome closes up two brackets side by side, though not across a place a
	// line may end: a line with such pairs ran over, and the word that did not
	// fit was spread over a line of its own.
	var menu struct{ Set, Broken int }
	if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/menus.html"),
		chromedp.WaitReady(chromedp.CSS("p.phrase-set")),
		evalInto(`(() => {
			const measure = `+measure+`, out = {set: 0, broken: 0};
			for (const block of document.querySelectorAll('p.phrase-set')) {
				out.set++;
				if (measure(block).length !== block.querySelectorAll('.phrase-line').length + 1) out.broken++;
			}
			return out;
		})()`, &menu)); err != nil {
		t.Fatal(err)
	}
	if menu.Set == 0 || menu.Broken > 0 {
		t.Errorf("paragraphs with more lines than were chosen: %+v", menu)
	}
	check := func(name string, lines []line, ends int) {
		t.Helper()
		if len(lines) < 2 {
			t.Errorf("%s: the block does not wrap: %+v", name, lines)
		}
		for i, line := range lines {
			// Beside Latin, Chrome puts the space of two gaps in one.
			if last := i == len(lines)-1; last && line.Spread > .05 || line.Spread > .45 {
				t.Errorf("%s: line %d is spread too far: %+v", name, i, line)
			} else if i < ends && line.Short > .15 && line.Spread > .15 {
				t.Errorf("%s: line %d is spread and still ends short of the edge: %+v", name, i, line)
			}
		}
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(540, 900), chromedp.Navigate(srv.URL+"/guide.html"),
		chromedp.WaitReady(chromedp.CSS("#plain.phrase-set"))); err != nil {
		t.Fatal(err)
	}
	// The same page at other widths: the lines have to be chosen again.
	for _, width := range []int64{540, 520, 500, 490, 900, 510} {
		var plain, short, broken, noted []line
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 900),
			chromedp.Evaluate[chromedp.Void](`new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))`, chromedp.EvalAwaitPromise),
			evalInto(measure+`(document.getElementById('plain'))`, &plain),
			evalInto(measure+`(document.getElementById('short'))`, &short),
			evalInto(measure+`(document.getElementById('broken'))`, &broken),
			evalInto(measure+`(document.getElementById('noted'))`, &noted)); err != nil {
			t.Fatal(err)
		}
		check(fmt.Sprintf("%dpx", width), plain, len(plain)-1)
		check(fmt.Sprintf("%dpx, with a line break", width), broken, len(broken)-2)
		check(fmt.Sprintf("%dpx, with notes", width), noted, len(noted)-1)
		if len(short) != 1 && width > 400 || short[len(short)-1].Spread > .05 {
			t.Errorf("%dpx: a line of its own is spread: %+v", width, short)
		}
	}

	// A phone's lines hold too few characters to share out what is left.
	var phone struct {
		Chosen int
		Lines  []line
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 900),
		chromedp.Poll[chromedp.Void](`!document.querySelector('#plain.phrase-set')`),
		evalInto(`document.querySelectorAll('#plain .phrase-line').length`, &phone.Chosen),
		evalInto(measure+`(document.getElementById('plain'))`, &phone.Lines)); err != nil {
		t.Fatal(err)
	}
	if phone.Chosen != 0 || len(phone.Lines) < 3 {
		t.Errorf("a phone's lines: %+v", phone)
	}
	for i, line := range phone.Lines {
		if line.Spread > .15 { // A gap beside Latin, and rounding.
			t.Errorf("line %d on a phone is spread: %+v", i, line)
		}
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(900, 900), chromedp.WaitReady(chromedp.CSS("#plain.phrase-set"))); err != nil {
		t.Fatal(err)
	}

	// A book that does not want its text justified gets the browser's lines.
	var plain struct{ Before, After int }
	if err := chromedp.Do(ctx, evalInto(`document.querySelectorAll('#plain .phrase-line').length`, &plain.Before),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('plain').style.cssText = 'text-align: start; width: 300px'`),
		chromedp.Poll[chromedp.Void](`!document.querySelector('#plain.phrase-set')`),
		evalInto(`document.querySelectorAll('#plain .phrase-line').length`, &plain.After)); err != nil {
		t.Fatal(err)
	}
	if plain.Before == 0 || plain.After != 0 {
		t.Errorf("lines chosen for justified text stay in text that is not: %+v", plain)
	}

	// In a very long page the paragraphs wait for the reader.
	var far struct {
		Before int
		Lines  []line
	}
	if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/long.html"),
		chromedp.Poll[chromedp.Void](`document.querySelector('.content p.phrase-set')`),
		evalInto(`document.querySelectorAll('.content p.phrase-set').length`, &far.Before),
		chromedp.Evaluate[chromedp.Void](`[...document.querySelectorAll('.content p')].at(-1).scrollIntoView()`),
		chromedp.Poll[chromedp.Void](`[...document.querySelectorAll('.content p')].at(-1).matches('.phrase-set')`),
		evalInto(measure+`([...document.querySelectorAll('.content p')].at(-1))`, &far.Lines)); err != nil {
		t.Fatal(err)
	}
	if far.Before > 100 {
		t.Errorf("%d paragraphs were measured before the reader came to them", far.Before)
	}
	check("a long page", far.Lines, len(far.Lines)-1)
}

// TestSiteLongChineseCaptionsStayCentered: a caption long enough to have its
// words marked was justified like a paragraph. As wide as the whole column, it
// started left of the text.
func TestSiteLongChineseCaptionsStayCentered(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	const long = "表 2-6 扩大放量比例时三个账户在每一档的开关状态以及对应的桶号，列出它们在两档之间的变化。"
	gen.AddChapter(SiteChapter{Title: "开关", Filename: "flags.html",
		Content: `<h1>开关</h1><p id="text">` + strings.Repeat("账户活跃度不同，每一档还要核对实际入账笔数。", 8) + `</p>
			<table><tbody><tr><td>10002</td><td>打开</td></tr></tbody></table>
			<p class="caption"><em>表2-5 扩大放量比例时三个账户的开关状态</em></p>
			<table><tbody><tr><td>10008</td><td>关闭</td></tr></tbody></table>
			<p class="caption">` + long + `</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	for _, width := range []int64{390, 1920} {
		var faults string
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(width, 1000),
			chromedp.Navigate(srv.URL+"/flags.html"),
			chromedp.WaitReady(chromedp.CSS("#text.phrase-wrapped")),
			evalInto(`(() => {
				const text = document.getElementById('text').getBoundingClientRect(), found = [];
				for (const caption of document.querySelectorAll('p.caption')) {
					if (!caption.matches('.phrase-wrapped')) found.push('not prepared: ' + caption.textContent);
					const range = document.createRange(), lines = [];
					range.selectNodeContents(caption);
					for (const box of range.getClientRects()) {
						if (!box.width) continue;
						const line = lines.at(-1);
						if (line && box.top < line.bottom - 2) { line.left = Math.min(line.left, box.left); line.right = Math.max(line.right, box.right); }
						else lines.push({ left: box.left, right: box.right, bottom: box.bottom });
					}
					for (const line of lines) {
						const off = (line.left + line.right - text.left - text.right) / 2;
						if (Math.abs(off) > 2) found.push(off.toFixed(1) + 'px off center: ' + caption.textContent);
					}
				}
				return found.join('; ');
			})()`, &faults),
		); err != nil {
			t.Fatalf("%dpx: %v", width, err)
		}
		if faults != "" {
			t.Errorf("%dpx: %s", width, faults)
		}
	}
}

// A short command goes to the next line whole, unless the line it leaves would
// be spread far.
func TestSiteShortCommandsStayWhole(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	var b strings.Builder
	for width := 30; width <= 48; width++ {
		for lead := range 6 {
			fmt.Fprintf(&b, `<p style="width: %dem">%s没有对应的机制，可由机器人统一升级各仓的核心库，再由流水线用<code>go list -m all</code>核对实际选中的版本，并固定核心库版本，其余依赖仍由各仓自行决定。</p>`, width, strings.Repeat("它", lead))
		}
	}
	gen.AddChapter(SiteChapter{Title: "命令", Filename: "commands.html", Content: `<h1>命令</h1>` + b.String()})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	var cut string
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1400, 900), chromedp.Navigate(srv.URL+"/commands.html"),
		chromedp.WaitReady(chromedp.CSS("p.phrase-set")), chromedp.Sleep(300*time.Millisecond),
		evalInto(`String([...document.querySelectorAll('#main-content code')].filter(code => code.getClientRects().length > 1).length)`, &cut)); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s of 114 commands are cut in two", cut)
	if n, err := strconv.Atoi(cut); err != nil || n > 2 {
		t.Errorf("%s of 114 commands are cut in two", cut)
	}
}

// Some lines end halfway through a word. Joining its two text nodes again
// must keep a live match in the second half of that word.
func TestSearchRangeSurvivesJoiningALine(t *testing.T) {
	run := openPages(t, "<h1>乐曲</h1><p id=piece>"+strings.Repeat("高山流水", 14)+"</p>")
	if got := run(`(() => {
		const p = document.getElementById('piece');
		for (let width = 7; width < 25; width++) {
			p.style.width = width + 'em';
			mdpress.setPhraseLines();
			const split = [...p.querySelectorAll('.phrase-line')].find(el =>
				el.previousSibling?.textContent === '高山' && el.nextSibling?.textContent === '流水');
			if (!split) continue;
			const hit = document.createRange();
			hit.selectNodeContents(split.nextSibling);
			p.style.width = '24em';
			mdpress.setPhraseLines();
			return hit.toString();
		}
		return 'no split';
	})()`); got != "流水" {
		t.Fatalf("after rewrapping: %q", got)
	}
}
