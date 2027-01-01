package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// A saved file shows in two facing pages also when it is another section of the
// chapter than the one being read, and so does a section added to the chapter.
func TestServeRebuildsSectionsOnTwoPages(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) { writeTestFile(t, filepath.Join(root, name), text) }
	paragraph := strings.Repeat("节与节之间不留空白，读者一路读下去。", 6) + "\n\n"
	const contents = "# Summary\n\n- [序](README.md)\n- [甲](one/README.md)\n  - [甲一](one/a.md)\n"
	write("SUMMARY.md", contents+"  - [甲二](one/b.md)\n")
	write("README.md", "# 序\n\n"+paragraph)
	write("one/README.md", "# 甲\n\n"+paragraph)
	write("one/a.md", "# 甲一\n\n"+paragraph+"原来的一段。\n\n"+paragraph)
	write("one/b.md", "# 甲二\n\n"+strings.Repeat(paragraph, 5))
	url := startBrowserPreview(t, root, true)
	shows := func(step, expression string) {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](expression, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
			got, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.getElementById('mdpress-leaves').textContent`))
			t.Fatalf("%s: %v: %s", step, err, got)
		}
	}
	const files = `mdpress.sections.all.map(el => mdpress.sections.file(el) + (el.id === 'main-content' ? '*' : '')).join(' ')`
	if err := chromedp.Do(ctx, openTwoPages(t, url+"/one/index.html"), browsertest.ReloadUntil(twoPagesReady+` && mdpress.sections.all.length === 3`)); err != nil {
		t.Fatal(err)
	}
	shows("the chapter", files+` === 'one/index.html* one/a.html one/b.html'`)
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.kept = mdpress.sections.all[1].querySelector('p')`)); err != nil {
		t.Fatal(err)
	}
	write("one/a.md", "# 甲一\n\n"+paragraph+"改过的一段。\n\n"+paragraph)
	shows("another section saved", `mdpress.sections.all[1].textContent.includes('改过的一段。') && kept.isConnected`)
	write("one/README.md", "# 甲\n\n新的开头。\n\n"+paragraph)
	shows("this section saved", `document.getElementById('main-content').textContent.includes('新的开头。') && kept.isConnected`)
	write("one/c.md", "# 甲三\n\n"+paragraph)
	write("SUMMARY.md", contents+"  - [甲三](one/c.md)\n  - [甲二](one/b.md)\n")
	shows("a section added", files+` === 'one/index.html* one/a.html one/c.html one/b.html'`)
}

// Text that is added or taken out further up leaves the open pages as they are,
// wherever in the chapter it was. Turning back divides the chapter as the site
// has it, with nothing left empty.
func TestServeRebuildKeepsOpenPages(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) { writeTestFile(t, filepath.Join(root, name), text) }
	var text strings.Builder
	for i := range 40 {
		fmt.Fprintf(&text, "第 %d 段。%s\n\n", i, strings.Repeat("翻到这一页的读者，不该被前面的改动带走。", i%5+1))
		if i%9 == 4 {
			fmt.Fprintf(&text, "| 项目 | 说明 |\n| --- | --- |\n%s\n表 %d 各项说明\n\n", strings.Repeat("| 一项 | 它的说明 |\n", 7), i)
		}
	}
	intro := "# 甲\n\n" + strings.Repeat("开头的一段话。\n\n", 4)
	section := "# 甲一\n\n" + text.String()
	write("SUMMARY.md", "# Summary\n\n- [序](README.md)\n- [甲](one/README.md)\n  - [甲一](one/a.md)\n")
	write("README.md", "# 序\n\n正文。\n")
	write("one/README.md", intro)
	write("one/a.md", section)
	url := startBrowserPreview(t, root, true)
	const setup = `(() => {
		const leaves = document.getElementById('mdpress-leaves');
		window.onPages = () => {
			const box = leaves.getBoundingClientRect(), out = [];
			for (const el of leaves.querySelectorAll('h1, p, td')) for (const at of el.getClientRects()) {
				if (at.width && at.left > box.left - 2 && at.left < box.right - 2 && !el.closest('.page-room, .page-nav, .page-foot')) {
					out.push([el.textContent.slice(0, 9), ...[at.left - box.left, at.top, at.height].map(Math.round)].join());
				}
			}
			return out.join('\n');
		};
		window.allPages = () => [...leaves.querySelectorAll('h1, p, td')].filter(el => !el.closest('.page-room, .page-nav, .page-foot'))
			.map(el => [...el.getClientRects()].map(at => [at.left + leaves.scrollLeft, at.top].map(Math.round)).join(' ')).join('\n');
	})()`
	if err := chromedp.Do(ctx, openTwoPages(t, url+"/one/a.html"), browsertest.ReloadUntil(twoPagesReady+` && mdpress.sections.all.length === 2`),
		chromedp.Evaluate[chromedp.Void](setup+`; mdpress.pages.turn(1); mdpress.pages.turn(1)`)); err != nil {
		t.Fatal(err)
	}
	run := func(expression string) string {
		t.Helper()
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](expression))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for i, lines := range []int{1, 3, 9, 17, 30} {
		added := fmt.Sprintf("改动 %d。%s\n\n", i, strings.Repeat("新写的话接在前面。", lines*4))
		for _, change := range []struct{ name, file, text, now string }{
			{"added to this section", "one/a.md", "# 甲一\n\n" + added + text.String(), fmt.Sprintf(`.includes('改动 %d。')`, i)},
			{"taken out of this section", "one/a.md", section, fmt.Sprintf(`.includes('改动 %d。') === false`, i)},
			{"added to the section before", "one/README.md", intro + added, fmt.Sprintf(`.includes('改动 %d。')`, i)},
			{"taken out of the section before", "one/README.md", intro, fmt.Sprintf(`.includes('改动 %d。') === false`, i)},
		} {
			before := run(`onPages()`)
			write(change.file, change.text)
			if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`document.getElementById('mdpress-leaves').textContent`+change.now, chromedp.WithPollingTimeout(8*time.Second)),
				chromedp.Sleep(150*time.Millisecond)); err != nil {
				t.Fatalf("%d lines %s: %v", lines, change.name, err)
			}
			if after := run(`onPages()`); after != before {
				t.Fatalf("%d lines %s moved the open pages from\n%s\nto\n%s", lines, change.name, before, after)
			}
		}
	}
	// One more change, and the reader turns back.
	write("one/a.md", "# 甲一\n\n最后的改动。\n\n"+strings.Repeat("又加一段话。\n\n", 9)+text.String())
	if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`document.getElementById('mdpress-leaves').textContent.includes('最后的改动。')`, chromedp.WithPollingTimeout(8*time.Second)),
		chromedp.Sleep(150*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if rooms := run(`String(document.querySelectorAll('.page-room.page-start').length)`); rooms == "0" {
		t.Error("nothing kept the open pages where they were, so turning back is not tried")
	}
	first := strings.SplitN(run(`onPages()`), ",", 2)[0]
	got := run(`mdpress.pages.turn(-1); const back = allPages(), shown = onPages(); mdpress.pages.changed(); JSON.stringify([back === allPages(), document.querySelectorAll('.page-room.page-start').length, shown])`)
	if !strings.HasPrefix(got, `[true,0,`) {
		t.Errorf("the pages turned back to are not those of the site: %s", got)
	}
	if strings.HasPrefix(got, `[true,0,"`+first) {
		t.Errorf("turning back shows the same pages: %s", got)
	}
}

// So they stay where a table opens them that the text before it goes past.
func TestServeRebuildKeepsPagesWithTable(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) { writeTestFile(t, filepath.Join(root, name), text) }
	var text strings.Builder
	for i := range 40 {
		fmt.Fprintf(&text, "第 %d 段。%s\n\n", i, strings.Repeat("翻到这一页的读者，不该被前面的改动带走。", i%5+1))
		if i%9 == 4 {
			fmt.Fprintf(&text, "| 项目 | 说明 |\n| --- | --- |\n%s\n表 %d 各项说明\n\n", strings.Repeat("| 一项 | 它的说明 |\n", 7), i)
		}
	}
	intro := "# 甲\n\n" + strings.Repeat("开头的一段话。\n\n", 4)
	section := "# 甲一\n\n" + text.String()
	write("SUMMARY.md", "# Summary\n\n- [序](README.md)\n- [甲](one/README.md)\n  - [甲一](one/a.md)\n")
	write("README.md", "# 序\n\n正文。\n")
	write("one/README.md", intro)
	write("one/a.md", section)
	url := startBrowserPreview(t, root, true)
	const setup = `(() => {
		const leaves = document.getElementById('mdpress-leaves');
		window.onPages = () => {
			const box = leaves.getBoundingClientRect(), out = [];
			for (const el of leaves.querySelectorAll('h1, p, td')) for (const at of el.getClientRects()) {
				if (at.width && at.left > box.left - 2 && at.left < box.right - 2 && !el.closest('.page-room, .page-nav, .page-foot')) {
					out.push([el.textContent.slice(0, 9), ...[at.left - box.left, at.top, at.height].map(Math.round)].join());
				}
			}
			return out.join('\n');
		};
		window.allPages = () => [...leaves.querySelectorAll('h1, p, td')].filter(el => !el.closest('.page-room, .page-nav, .page-foot'))
			.map(el => [...el.getClientRects()].map(at => [at.left + leaves.scrollLeft, at.top].map(Math.round)).join(' ')).join('\n');
	})()`
	if err := chromedp.Do(ctx, openTwoPages(t, url+"/one/a.html"), browsertest.ReloadUntil(twoPagesReady+` && mdpress.sections.all.length === 2`),
		chromedp.Evaluate[chromedp.Void](setup)); err != nil {
		t.Fatal(err)
	}
	run := func(expression string) string {
		t.Helper()
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](expression))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	const opensWithTable = `(async () => {
		const leaves = document.getElementById('mdpress-leaves'), at = leaves.getBoundingClientRect().left;
		mdpress.pages.top = 0;
		for (let i = 0; i < 20; i++) {
			let next = [...leaves.querySelectorAll('.page-afloat')].find(el => Math.abs(el.getBoundingClientRect().left - at) < 60);
			while (next && (next.matches('.page-afloat, .page-room') || !next.getClientRects().length)) next = next.nextElementSibling;
			if (next && next.getClientRects()[0].left < at) return true;
			mdpress.pages.turn(1);
			await new Promise(done => setTimeout(done, 30));
		}
		return false;
	})()`
	for height, found := int64(760), 0; height < 1000 && found < 3; height += 20 {
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(1440, height), chromedp.Sleep(300*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		opens, err := chromedp.Run(ctx, chromedp.Evaluate[bool](opensWithTable, chromedp.EvalAwaitPromise))
		if err != nil {
			t.Fatal(err)
		}
		if !opens {
			continue
		}
		found++
		before, added := run(`onPages()`), fmt.Sprintf("窗口高 %d。", height)
		write("one/a.md", "# 甲一\n\n"+added+"\n\n"+text.String())
		if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`document.getElementById('mdpress-leaves').textContent.includes('`+added+`')`, chromedp.WithPollingTimeout(8*time.Second)),
			chromedp.Sleep(150*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		if after := run(`onPages()`); after != before {
			t.Errorf("at %d a change moved the open pages from\n%s\nto\n%s", height, before, after)
		}
		// Turning back leads to the text before them.
		if back := run(`(() => { const table = [...document.querySelectorAll('.page-afloat')].find(el => mdpress.pages.active && Math.abs(el.getBoundingClientRect().left - document.getElementById('mdpress-leaves').getBoundingClientRect().left) < 60);
			mdpress.pages.turn(-1);
			const left = document.getElementById('mdpress-leaves').getBoundingClientRect().left;
			return String(Math.round(table.getBoundingClientRect().left - left)); })()`); back == "0" {
			t.Errorf("at %d turning back stays on the same pages", height)
		}
	}
}
