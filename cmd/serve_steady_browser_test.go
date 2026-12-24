package cmd

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// columnFitsFont tells whether a Chinese page has its final width. Where the
// font draws characters wider than 1em, the page widens its column right before
// it is first drawn, which a slow machine does late.
const columnFitsFont = `(() => {
	const ruler = document.querySelector('.prose-ruler');
	if (!ruler) return document.readyState === 'complete';
	const wide = ruler.getBoundingClientRect().width > 48 * parseFloat(getComputedStyle(ruler).fontSize) + 0.5;
	return wide === !!document.documentElement.style.getPropertyValue('--reader-character');
})()`

// fading tells whether text that changed on its own is fading in or out.
const fading = `(!!document.querySelector('.mdpress-fade') || document.querySelector('#main-content').getAnimations({subtree:true})
	.some(a => !(a instanceof CSSTransition) && !(a instanceof CSSAnimation)))`

// steadyWatch notes, on every frame, where the text after the edited block is
// and whether the typed word is on screen.
const steadyWatch = `(() => {
	const article = document.querySelector('#main-content');
	const tail = () => [...article.querySelectorAll('p')].find(p => p.textContent === 'Tail paragraph.');
	const shown = el => el.getClientRects().length > 0 && el.textContent.includes('ZQZ');
	window.steady = {frames:[], kept:[...article.children], picture:article.querySelector('img')};
	const note = () => {
		const frame = Math.round(tail().getBoundingClientRect().top) + (
			[...article.querySelectorAll('p, h2, li, td, pre, .cm-line')].some(shown) ? ' new' : ' old');
		if (steady.frames.at(-1) !== frame) steady.frames.push(frame);
		steady.faded ||= ` + fading + `;
		requestAnimationFrame(note);
	};
	note();
})()`

func steadyPicture(t *testing.T) []byte {
	t.Helper()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 320, 160))); err != nil {
		t.Fatal(err)
	}
	return picture.Bytes()
}

// Leaving a passage changes that passage only: the text after it stays put on
// every frame, the old words never come back, and the other blocks, pictures
// included, are the ones that were there before.
func TestServeEditLeavesThePageStill(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	source := "# Book\n\nFirst paragraph with **bold** text.\n\n## Second heading\n\n- item one\n- item two\n\n> quoted words\n\n" +
		"| Name | Note |\n| --- | --- |\n| cell one | **two** |\n| three | four |\n\n" +
		"```go\nfunc alpha() int { return 1 }\nfunc beta() int { return 2 } // " + strings.Repeat("a long line ", 20) + "\n```\n\n" +
		"```\nplain code\n```\n\n![Picture](picture.png)\n\nTail paragraph.\n"
	for _, word := range []string{"First", "Second", "item one", "quoted", "cell one", "alpha", "plain"} {
		for _, leave := range []string{"click", "Escape"} {
			t.Run(word+"/"+leave, func(t *testing.T) {
				root := t.TempDir()
				path := filepath.Join(root, "README.md")
				writeTestFile(t, path, source)
				writeTestFile(t, filepath.Join(root, "picture.png"), string(steadyPicture(t)))
				url := startBrowserPreview(t, root, true)
				if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 1400), chromedp.Navigate(url),
					chromedp.Poll[chromedp.Void](`document.querySelector('#main-content img')?.complete &&
						document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`, chromedp.WithPollingTimeout(8*time.Second)),
					chromedp.Poll[chromedp.Void](columnFitsFont, chromedp.WithPollingTimeout(8*time.Second)),
					chromedp.Evaluate[chromedp.Void](steadyWatch)); err != nil {
					t.Fatal(err)
				}
				at, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](fmt.Sprintf(`(() => {
					const walker = document.createTreeWalker(document.querySelector('#main-content'), NodeFilter.SHOW_TEXT);
					let text;
					while ((text = walker.nextNode()) && !text.data.includes(%[1]q));
					const range = document.createRange();
					range.setStart(text, text.data.indexOf(%[1]q) + 1);
					range.setEnd(text, text.data.indexOf(%[1]q) + 2);
					const box = range.getClientRects()[0];
					return [box.left + 1, box.top + box.height / 2];
				})()`, word)))
				if err != nil {
					t.Fatal(err)
				}
				if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1]),
					chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-inline-edit .cm-content')`, chromedp.WithPollingTimeout(8*time.Second)),
					browsertest.Keys("ZQZ")); err != nil {
					t.Fatalf("type into the passage: %v", err)
				}
				// Escape leaves what is already saved; a click saves it first.
				if leave == "Escape" {
					if err := chromedp.Do(ctx, pollSavedMarkdown("index.html", "ZQZ", false, 8*time.Second)); err != nil {
						status, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('.mdpress-inline-status')?.textContent ?? ''`))
						t.Fatalf("the passage was not saved: %v (editor status %q)", err, status)
					}
					err = chromedp.Do(ctx, browsertest.Keys(kb.Escape))
				} else {
					err = chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`document.querySelector('#main-content').dispatchEvent(
						new MouseEvent('click', {detail:1, bubbles:true, cancelable:true}))`))
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-inline-edit') &&
					document.querySelector('#main-content').textContent.includes('ZQZ')`, chromedp.WithPollingTimeout(8*time.Second)),
					chromedp.Sleep(200*time.Millisecond)); err != nil {
					t.Fatalf("show the saved passage: %v", err)
				}
				frames, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`steady.frames`))
				if err != nil {
					t.Fatal(err)
				}
				var top float64
				var isNew bool
				for i, frame := range frames {
					var y float64
					var words string
					if _, err := fmt.Sscan(frame, &y, &words); err != nil {
						t.Fatal(err)
					}
					if i == 0 {
						top = y
					}
					if max(y-top, top-y) > 1 {
						t.Errorf("the text below moved: %v", frames)
						break
					}
					if isNew && words == "old" {
						t.Errorf("the old words came back: %v", frames)
						break
					}
					isNew = isNew || words == "new"
				}
				replaced, err := chromedp.Run(ctx, chromedp.Evaluate[int](`steady.kept.filter(el => !el.isConnected).length +
					(steady.picture.isConnected ? 0 : 100)`))
				if err != nil {
					t.Fatal(err)
				}
				if faded, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`steady.faded`)); err != nil || faded {
					t.Errorf("an edit made on the page faded in again (%v)", err)
				}
				if replaced != 1 {
					t.Errorf("one edit replaced %d blocks, want 1 (100 stands for the picture)", replaced)
				}
			})
		}
	}
}

// However a file changes, the page patched block by block reads as the same
// page opened afresh, and the block at the top of the screen keeps its place.
func TestServeRebuildPatchesThePage(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	path := filepath.Join(root, "README.md")
	var body strings.Builder
	for i := range 40 {
		fmt.Fprintf(&body, "Same paragraph.\n\nParagraph number %d.\n\n", i)
		if i%10 == 5 {
			fmt.Fprintf(&body, "## Heading %d\n\n| a | b |\n| - | - |\n| %d | x |\n\n```go\nvar x%d int\n```\n\n", i, i, i)
		}
	}
	base := "# Book\n\n" + body.String()
	writeTestFile(t, path, base)
	url := startBrowserPreview(t, root, true)
	// What a reader can tell apart, and what the editor needs to find a block.
	const page = `(() => [...document.querySelectorAll('#main-content *')].filter(el => !el.closest('button, svg, .reader-bookmark-slot'))
		.map(el => el.tagName + ' ' + (el.dataset.mdpressInline ?? '') + ' ' + [...el.childNodes].filter(n => n.nodeType === 3).map(n => n.data.trim()).join('|') +
			' ' + [...el.querySelectorAll(':scope > button')].map(b => b.className).join()).join('\n') +
		'\n' + [...document.querySelectorAll('.page-toc a')].map(a => a.textContent).join('|'))()`
	const place = `[...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('Paragraph number 20.')).getBoundingClientRect().top`
	open := func() {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 900), chromedp.Navigate(url),
			chromedp.Poll[chromedp.Void](`document.readyState === 'complete' && document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' &&
				!!document.querySelector('.mdpress-edit-trigger')`, chromedp.WithPollingTimeout(8*time.Second)),
		); err != nil {
			t.Fatal(err)
		}
	}
	open()
	for _, change := range []struct{ name, source, shown string }{
		{"insert above", strings.Replace(base, "Paragraph number 3.", "Paragraph number 3.\n\nInserted above.\n\nAnd again.", 1), "Inserted above."},
		{"remove above", strings.Replace(base, "Paragraph number 4.\n\nSame paragraph.\n\n", "Short.\n\n", 1), "Short."},
		{"change a table, code and heading", strings.NewReplacer("## Heading 15", "## Renamed 15", "| 15 | x |", "| 15 | yy |", "var x25 int", "var y25 int").Replace(base), "Renamed 15"},
		{"grow the paragraph being read", strings.Replace(base, "Paragraph number 20.", "Paragraph number 20. "+strings.Repeat("Grown words. ", 40), 1), "Grown words."},
		{"move a block", strings.Replace(strings.Replace(base, "Paragraph number 30.\n\n", "", 1), "Paragraph number 10.", "Paragraph number 30.\n\nParagraph number 10. Moved.", 1), "Moved."},
	} {
		t.Run(change.name, func(t *testing.T) {
			// The paragraph sits just below the page header, once the page
			// has finished restoring its own place.
			if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.samePage = true`),
				chromedp.Poll[chromedp.Void](`(() => {
					const off = `+place+` - document.querySelector('.page-header').getBoundingClientRect().bottom - 10;
					if (Math.abs(off) < 1) return true;
					window.scrollBy(0, off);
					return false;
				})()`, chromedp.WithPollingTimeout(4*time.Second), chromedp.WithPollingInterval(100*time.Millisecond)),
				chromedp.Sleep(150*time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			top, err := chromedp.Run(ctx, chromedp.Evaluate[float64](place))
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, path, change.source)
			if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.querySelector('#main-content').textContent.includes(%q)`, change.shown),
				chromedp.WithPollingTimeout(10*time.Second)), chromedp.Sleep(200*time.Millisecond)); err != nil {
				t.Fatalf("show the change: %v", err)
			}
			same, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`window.samePage === true`))
			if err != nil {
				t.Fatal(err)
			}
			if !same {
				t.Error("the browser loaded the page again")
			}
			now, err := chromedp.Run(ctx, chromedp.Evaluate[float64](place))
			if err != nil {
				t.Fatal(err)
			}
			if max(now-top, top-now) > 1 {
				t.Errorf("the paragraph being read moved from %v to %v", top, now)
			}
			patched, err := chromedp.Run(ctx, chromedp.Evaluate[string](page))
			if err != nil {
				t.Fatal(err)
			}
			open()
			fresh, err := chromedp.Run(ctx, chromedp.Evaluate[string](page))
			if err != nil {
				t.Fatal(err)
			}
			if patched != fresh {
				a, b := strings.Split(patched, "\n"), strings.Split(fresh, "\n")
				for i := range min(len(a), len(b)) {
					if a[i] != b[i] {
						t.Fatalf("line %d of the patched page is %q, want %q (%d and %d lines)", i, a[i], b[i], len(a), len(b))
					}
				}
				t.Fatalf("the patched page has %d elements, want %d", len(a), len(b))
			}
		})
	}
}

// Opening a Chinese paragraph keeps its lines as they were read, and leaving
// it puts the page's own line breaks back.
func TestServeEditKeepsChineseLines(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# 手册\n\n"+
		"分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升**查询性能**，但是会增加写入开销和存储空间。使用Docker启动后的3个服务会自动注册到集群，第3章介绍了容器的概念。\n\n"+
		"- 读多写少的业务场景下，合理使用缓存能够把数据库的访问压力降低一个数量级，但也会带来数据不一致的风险。\n\n"+
		"> 请参考[官方安装文档](https://example.com/安装)了解更多细节，运行`kubectl`命令之后，mdPress Desktop 会显示“容器编排”的状态，并把 GitHub Actions 的运行结果同步到本地。\n\n结尾。\n")
	url := startBrowserPreview(t, root, true)
	const lines = `(selector => {
		const walker = document.createTreeWalker(document.querySelector(selector), NodeFilter.SHOW_TEXT);
		const range = document.createRange();
		let out = '', bottom = null;
		while (walker.nextNode()) {
			for (let i = 0; i < walker.currentNode.length; i++) {
				range.setStart(walker.currentNode, i); range.setEnd(walker.currentNode, i + 1);
				const rect = range.getBoundingClientRect();
				if (!rect.width || /\s/.test(walker.currentNode.data[i])) continue;
				if (bottom !== null && rect.top >= bottom - 2) out += '|';
				bottom = rect.bottom;
				out += walker.currentNode.data[i];
			}
		}
		return out;
	})`
	for _, width := range []int64{360, 397, 500, 540, 1280} {
		for _, block := range []string{"#main-content p", "#main-content li", "#main-content blockquote p"} {
			t.Run(fmt.Sprintf("%s/%d", block, width), func(t *testing.T) {
				if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 900), chromedp.Navigate(url),
					chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`,
						chromedp.WithPollingTimeout(8*time.Second)),
					chromedp.Poll[chromedp.Void](columnFitsFont, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
					t.Fatal(err)
				}
				measure := func() string {
					t.Helper()
					value, err := chromedp.Run(ctx, chromedp.Evaluate[string](lines+fmt.Sprintf("(%q)", block)))
					if err != nil {
						t.Fatal(err)
					}
					return value
				}
				read := measure()
				at, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](fmt.Sprintf(`(() => {
					const box = document.querySelector(%q).getClientRects()[0];
					const range = document.createRange();
					range.selectNodeContents(document.querySelector(%[1]q));
					const line = range.getClientRects()[0];
					return [line.left + 20, box.top + 14];
				})()`, block)))
				if err != nil {
					t.Fatal(err)
				}
				if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1]),
					chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-inline-edit .cm-content')`,
						chromedp.WithPollingTimeout(8*time.Second))); err != nil {
					t.Fatal(err)
				}
				opened := measure()
				if err := chromedp.Do(ctx, browsertest.Keys(kb.Escape),
					chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-inline-edit')`,
						chromedp.WithPollingTimeout(8*time.Second))); err != nil {
					t.Fatal(err)
				}
				left := measure()
				if !strings.Contains(read, "|") && width < 500 {
					t.Errorf("the block does not wrap: %q", read)
				}
				if chosen, err := chromedp.Run(ctx, chromedp.Evaluate[bool](fmt.Sprintf(
					`!!document.querySelector(%q).parentElement.querySelector('.phrase-set')`, block))); err != nil || chosen == (width <= 480) && width < 600 {
					t.Errorf("lines are chosen for a page, but not on a phone: %v, %v", chosen, err)
				}
				if opened != read {
					t.Errorf("opening the block moved its lines\n read %q\n open %q", read, opened)
				}
				if left != read {
					t.Errorf("leaving the block moved its lines\n read %q\n left %q", read, left)
				}
			})
		}
	}
}

// Opening a passage, and leaving it, moves none of its text: the editor has
// the page's own line ends, its code boxes and the look of its captions, and
// Markdown marks stay folded while the caret is not beside them.
func TestServeEditKeepsTheTextInPlace(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "p.png"), string(steadyPicture(t)))
	passages := []string{
		// 48 characters, which fill the column of 48 to the last pixel.
		"如果修复可以直接随主干发布，或者候选制品在上线前不需要修改，就不必建立发布分支。常见情况有两种。",
		"主干随时可以发布，例如内部 Web 服务，从主干生成 `rc` 制品并部署即可，**无须新建发布分支**，见[官方文档](https://example.com/a/long/address)。",
		"**解冲突**。先手工解决冲突，用 `git add` 标记已解决的文件，再执行 `git cherry-pick --continue`，最后用 `git log -1 --format=%B` 核对来源记录。新版 Git 在 `--continue` 后通常会自动保留这行记录。",
		"变量未定义时，Compose 会显示警告并将其替换为空字符串。可以用 `${MONGO_VERSION:-8.0}` 指定默认值，或用 `${MONGO_VERSION:?未设置 MONGO_VERSION}` 在变量缺失时报错退出。",
		"团队把服务部署到Kubernetes集群，用Prometheus采集指标，再由Grafana展示趋势。告警经Alertmanager分派给值班工程师，处理完毕后在Jira补充记录，方便下次Review时查阅，也便于新人了解SLO与Error Budget的由来。",
		"- 限制高权限工作流的示例由 `pull_request_target` 触发，拥有仓库写权限，工作流必须先确认原请求已经合入，绝不检出或执行未受信任的外部代码。",
		"## 先修主干再向后移植",
		"![图](p.png)\n\n*图 2-5 同一处入账缺陷*",
		// What the page adds to the Markdown: links to figures and terms, the
		// numbers of notes, and what tags, formulas and task marks draw.
		"必须移植的缺陷不能自行放弃，应交由对应的批准人决定，见图 2-5，再按灰度发布的办法逐步扩大范围，发现问题就立即停下来。[^1]",
		"按 <kbd>Ctrl</kbd> 与 <kbd>C</kbd> 停止运行，此时质量与能量满足 $E = mc^2$，这个公式与文字混排，前后的文字也应当留在原位不动。",
		"- [x] 已经完成的任务，见图 2-5",
		"```go\npackage main\n\nfunc main() {\n\tprintln(\"hello\", 42)\n}\n```",
		// Wider than the text, so it takes more of the column.
		"```text\n" + strings.Repeat("0123456789", 10) + "\n```",
	}
	writeTestFile(t, filepath.Join(root, "GLOSSARY.md"), "# 术语表\n\n## 灰度发布\n\n先让一小部分用户使用新版本。\n")
	writeTestFile(t, filepath.Join(root, "README.md"), "# 手册\n\n"+strings.Join(passages, "\n\n")+"\n\n结尾。\n\n[^1]: 脚注里的文字，见图 2-5。\n")
	passages = append(passages, "[^1]")
	url := startBrowserPreview(t, root, true)
	const setup = `(() => {
		window.blocks = [...document.querySelectorAll('#main-content :is(p, li, h2, div[data-mdpress-inline])')].filter(el => !el.querySelector('img, p') && el.textContent !== '结尾。');
		// How a letter is drawn: its color and font, and the line under a link.
		window.look = el => {
			const {color, fontFamily, fontWeight, fontStyle} = getComputedStyle(el), link = el.closest('a');
			const line = link ? getComputedStyle(link) : {};
			return [color, fontFamily, fontWeight, fontStyle, line.textDecoration, line.textUnderlineOffset, line.borderBottom].join('; ');
		};
		window.places = el => {
			const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT), range = document.createRange(), out = [];
			while (walker.nextNode()) {
				const node = walker.currentNode;
				if (node.parentElement.closest('.header-anchor, button, [aria-hidden], .md-block-label')) continue;
				const drawn = look(node.parentElement);
				for (let i = 0; i < node.length; i++) {
					range.setStart(node, i); range.setEnd(node, i + 1);
					const box = range.getBoundingClientRect();
					if (box.width && /\S/.test(node.data[i])) out.push([node.data[i], box.left, box.top, drawn, box.right]);
				}
			}
			return out;
		};
		window.moved = () => {
			const now = places(block), text = list => list.map(at => at[0]).join('');
			if (text(now) !== text(before)) return 'shows ' + text(now);
			// A letter's box can hold the gap before it, which the page has as a margin.
			const at = now.findIndex((place, i) => Math.min(Math.abs(place[1] - before[i][1]), Math.abs(place[4] - before[i][4])) > 1 || Math.abs(place[2] - before[i][2]) > 1.5);
			if (at >= 0) return text(now.slice(at, at + 8)) + ' by ' + (now[at][1] - before[at][1]).toFixed(1) + ', ' + (now[at][2] - before[at][2]).toFixed(1);
			const other = now.findIndex((place, i) => place[3] !== before[i][3]);
			if (other >= 0) return text(now.slice(other, other + 8)) + ' as ' + now[other][3] + ', not ' + before[other][3];
			return Math.abs(document.querySelector('#main-content').getBoundingClientRect().height - height) > 1.5 ? 'the page below' : '';
		};
		return blocks.length;
	})()`
	for _, width := range []int64{390, 1100, 1440} {
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 900), chromedp.Navigate(url),
			chromedp.Poll[chromedp.Void](`(() => {
				const picture = document.querySelector('#main-content img');
				picture?.scrollIntoView({behavior:'instant'});
				return picture?.naturalWidth && document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected';
			})()`, chromedp.WithPollingTimeout(8*time.Second)),
			chromedp.Poll[chromedp.Void](columnFitsFont, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
			t.Fatal(err)
		}
		count, err := chromedp.Run(ctx, chromedp.Evaluate[int](setup))
		if err != nil || count != len(passages) {
			t.Fatalf("%d passages, %v", count, err)
		}
		for i := range count {
			// Click a word between the marks, not beside one.
			at, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](fmt.Sprintf(`(() => {
				window.block = blocks[%d];
				block.scrollIntoView({block:'center', behavior:'instant'});
				window.before = places(block);
				window.height = document.querySelector('#main-content').getBoundingClientRect().height;
				const place = before[Math.min(7, before.length - 3)];
				return [place[1] + 4, place[2] + 9];
			})()`, i)))
			if err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1]),
				chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-inline-edit .cm-content')`,
					chromedp.WithPollingTimeout(8*time.Second))); err != nil {
				t.Fatalf("width %d, passage %d: %v", width, i, err)
			}
			opened, err := chromedp.Run(ctx, chromedp.Evaluate[string](`moved()`))
			if err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Do(ctx, browsertest.Keys(kb.Escape),
				chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-inline-edit')`,
					chromedp.WithPollingTimeout(8*time.Second))); err != nil {
				t.Fatal(err)
			}
			left, err := chromedp.Run(ctx, chromedp.Evaluate[string](`moved()`))
			if err != nil {
				t.Fatal(err)
			}
			if opened != "" || left != "" {
				t.Errorf("width %d, %.30q moved: opened %q, left %q", width, passages[i], opened, left)
			}
		}
	}
	// The sentence that fills the column takes one line wherever it fits. Fonts
	// decide that: some draw characters a little wider than the column counts.
	type fit struct {
		Lines              int
		Text, Column       float64
		Max, Family, Class string
	}
	full, err := chromedp.Run(ctx, chromedp.Evaluate[fit](`(() => {
		const block = blocks[0], style = getComputedStyle(block), text = document.createElement('span');
		text.style.cssText = 'position:absolute; white-space:nowrap';
		text.textContent = block.textContent;
		const lines = Math.round(block.getBoundingClientRect().height / parseFloat(style.lineHeight));
		block.append(text);
		const wide = text.getBoundingClientRect().width;
		text.remove();
		return {lines, text: wide, column: block.getBoundingClientRect().width, max: style.maxWidth, family: style.fontFamily, class: block.className};
	})()`))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("the sentence as wide as the column: %+v", full)
	// The measured width is itself rounded up to 1/64px.
	if full.Text <= full.Column+1.0/64 && full.Lines != 1 {
		t.Errorf("a sentence that fits the column takes %d lines", full.Lines)
	}
}
