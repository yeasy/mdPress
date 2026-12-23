package cmd

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// A sentence wrapped in the source reads without a gap where its lines meet,
// and opening it for editing shows the same: no character moves.
func TestServeEditKeepsWrappedChineseStill(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# 书\n\n"+
		// A word over two lines, a stop at the end of a line, and a Latin word at the start of one.
		"站点构建时会检查每一章的链接，指向不存在章节的链接会列在构建日志里，不影响\n其余页面。把配置写进仓库之后，团队里的每个人在自己的机器上都可\n"+
		"以得到同样的结果，不需要另外安装工具。\n构建结束后，mdPress 会给出每种格式的文件路径和耗时，方便在流水线里继续处理这些\n文件。\n\n"+
		// Markup at the ends of lines.
		"主题决定页面的颜色和字体，可以在配置文件中选择，也能用自己的样式表**逐项\n覆盖**，覆盖之后仍会随系统切换深浅色，全部变量和它们的默认值见[主题\n说明](https://example.com)，\n"+
		"其中也写明了打印时使用的字号、行距和页边距，以及默认提供的“深色”\n“浅色”两套配色各自适合在什么环境中阅读，读者可以随时切换。\n\n"+
		// Lines that stay apart.
		"**微调（Fine-tuning）**\n在预训练模型的基础上，用特定任务的数据继续训练，让模型更适合这类任务。\n")
	url := startBrowserPreview(t, root, true)
	const places = `(() => {
		const block = [...document.querySelector('#main-content').children].filter(el => el.matches('p, .mdpress-inline-edit'))[%d];
		const walker = document.createTreeWalker(block.querySelector('.cm-content') ?? block, NodeFilter.SHOW_TEXT);
		const range = document.createRange(), found = [];
		for (let node; (node = walker.nextNode()); ) for (let i = 0; i < node.length; i++) {
			if (!/\p{Script=Han}/u.test(node.data[i])) continue;
			range.setStart(node, i);
			range.setEnd(node, i + 1);
			const box = range.getClientRects()[0];
			if (box) found.push(node.data[i] + ' ' + Math.round(box.left) + ' ' + Math.round(box.top));
		}
		return found;
	})()`
	for _, width := range []int64{1280, 700, 390} {
		for i := range 3 {
			t.Run(fmt.Sprintf("%d/%d", width, i), func(t *testing.T) {
				if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 900), chromedp.Navigate(url),
					chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' && !!document.querySelector('.phrase-wrapped')`,
						chromedp.WithPollingTimeout(8*time.Second)),
					chromedp.Poll[chromedp.Void](columnFitsFont, chromedp.WithPollingTimeout(8*time.Second)),
					chromedp.Sleep(300*time.Millisecond)); err != nil {
					t.Fatal(err)
				}
				gaps, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`/可\s+以|逐项\s+覆盖|主题\s+说明|。\s+构建|”\s+“/.test(document.querySelector('#main-content').textContent) ||
					!/）\s+在预训练/.test(document.querySelector('#main-content').textContent)`))
				if err != nil || gaps {
					t.Fatalf("lines are not joined as they should be: %v %v", gaps, err)
				}
				before, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](fmt.Sprintf(places, i)))
				if err != nil {
					t.Fatal(err)
				}
				var ch string
				var x, y float64
				if _, err := fmt.Sscan(before[3], &ch, &x, &y); err != nil {
					t.Fatal(err)
				}
				if err := chromedp.Do(ctx, chromedp.MouseClickXY(x+4, y+8),
					chromedp.Poll[chromedp.Void](`document.activeElement?.matches('.mdpress-inline-edit .cm-content')`, chromedp.WithPollingTimeout(8*time.Second)),
					chromedp.Poll[chromedp.Void](columnFitsFont, chromedp.WithPollingTimeout(8*time.Second)),
					chromedp.Sleep(300*time.Millisecond)); err != nil {
					t.Fatalf("open the paragraph: %v", err)
				}
				after, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](fmt.Sprintf(places, i)))
				if err != nil {
					t.Fatal(err)
				}
				if len(after) != len(before) {
					t.Fatalf("%d characters became %d", len(before), len(after))
				}
				moved, first := 0, ""
				for n := range before {
					var a, b string
					var ax, ay, bx, by float64
					_, _ = fmt.Sscan(before[n], &a, &ax, &ay)
					_, _ = fmt.Sscan(after[n], &b, &bx, &by)
					if a != b || max(ax-bx, bx-ax) > 2 || max(ay-by, by-ay) > 2 {
						if moved++; first == "" {
							first = fmt.Sprintf("character %d: %s -> %s", n, before[n], after[n])
						}
					}
				}
				if moved > 0 {
					t.Errorf("%d of %d characters moved, first %s", moved, len(before), first)
				}
			})
		}
	}
}
