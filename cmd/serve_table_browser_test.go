package cmd

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

const tableBook = `# 手册

开头一段。

| 类型 | 说明 | 数量 |
| :--- | --- | ---: |
| **发布**分支 | 从主干建立，见[官方文档](https://example.com/a/long/address)与 ` + "`git tag`" + ` 命令。 | 12 |
| 热修 | 第一行<br>第二行 |  |
| 灰度发布 | 按 <kbd>Ctrl</kbd> 停止，$E = mc^2$，见图 2-5。 | 3 |
| 命令 | ` + "`a \\| b`" + ` 与 a \| b | 7 |

a | b
--- | ---
c | d

> | 长 | 短 |
> |---|---|
> |必须移植的缺陷不能自行放弃应交由对应的批准人决定再按灰度的办法逐步扩大范围发现问题就立即停下来|一|

![图](p.png)

*图 2-5 同一处入账缺陷*

结尾一段。
`

// tableScript finds the cells of the tables on screen, and the place and look
// of every letter of the page.
const tableScript = `(() => {
	window.tables = () => [...document.querySelectorAll('#main-content table')].filter(el => el.checkVisibility());
	window.at = (table, row, column) => {
		const cell = tables()[table].rows[row].cells[column];
		cell.scrollIntoView({block:'nearest', behavior:'instant'});
		const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT), range = document.createRange();
		while (walker.nextNode() && !walker.currentNode.data.trim());
		const node = walker.currentNode, text = node.nodeType === 3 && node.data.trim();
		if (text) { range.setStart(node, 0); range.setEnd(node, 1); }
		const box = (text ? range : cell).getBoundingClientRect();
		return [text ? box.right - 1 : box.left + box.width / 2, box.top + box.height / 2];
	};
	window.places = () => {
		const walker = document.createTreeWalker(document.querySelector('#main-content'), NodeFilter.SHOW_TEXT), range = document.createRange(), out = [];
		while (walker.nextNode()) {
			const node = walker.currentNode;
			if (node.parentElement.closest('.header-anchor, button, [aria-hidden]')) continue;
			const {color, fontFamily, fontWeight, fontStyle} = getComputedStyle(node.parentElement);
			for (let i = 0; i < node.length; i++) {
				range.setStart(node, i); range.setEnd(node, i + 1);
				const box = range.getBoundingClientRect();
				if (box.width && /\S/.test(node.data[i])) out.push([node.data[i], box.left + scrollX, box.top + scrollY, [color, fontFamily, fontWeight, fontStyle].join('; ')]);
			}
		}
		return out;
	};
	window.moved = () => {
		const now = places(), text = list => list.map(at => at[0]).join('');
		if (text(now) !== text(before)) return 'shows ' + text(now);
		const at = now.findIndex((place, i) => Math.abs(place[1] - before[i][1]) > 1 || Math.abs(place[2] - before[i][2]) > 1);
		if (at >= 0) return text(now.slice(at, at + 8)) + ' by ' + (now[at][1] - before[at][1]).toFixed(1) + ', ' + (now[at][2] - before[at][2]).toFixed(1);
		const other = now.findIndex((place, i) => place[3] !== before[i][3]);
		return other < 0 ? '' : text(now.slice(other, other + 8)) + ' as ' + now[other][3] + ', not ' + before[other][3];
	};
	// The cell with the caret, and its text.
	window.caret = () => {
		const cell = document.activeElement.closest('td, th');
		return cell ? [cell.parentElement.rowIndex, cell.cellIndex, document.activeElement.innerText.trim()].join(' ').trim() : 'no cell';
	};
	window.paste = (html, text) => {
		const clipboardData = new DataTransfer();
		if (html) clipboardData.setData('text/html', html);
		clipboardData.setData('text/plain', text);
		document.activeElement.dispatchEvent(new ClipboardEvent('paste', {clipboardData, bubbles: true, cancelable: true}));
	};
	return true;
})()`

// A table is edited where it stands, one cell at a time: opening a cell moves
// nothing, keys and menus work on cells, rows and columns, one undo history
// covers the table, and the source keeps every row that did not change.
func TestServeEditsTableCells(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	path := filepath.Join(root, "README.md")
	writeTestFile(t, filepath.Join(root, "p.png"), string(steadyPicture(t)))
	writeTestFile(t, filepath.Join(root, "GLOSSARY.md"), "# 术语表\n\n## 灰度发布\n\n先让一小部分用户使用新版本。\n")
	writeTestFile(t, path, tableBook)
	url := startBrowserPreview(t, root, true)

	do := func(t *testing.T, what string, actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, actions...); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	text := func(t *testing.T, script string) string {
		t.Helper()
		value, err := chromedp.Run(ctx, chromedp.Evaluate[string](script))
		if err != nil {
			t.Fatalf("%s: %v", script, err)
		}
		return value
	}
	poll := func(t *testing.T, condition string) {
		t.Helper()
		do(t, condition, chromedp.Poll[chromedp.Void](condition, chromedp.WithPollingTimeout(8*time.Second)))
	}
	load := func(t *testing.T, width int64) {
		t.Helper()
		// The preview follows the file a moment later.
		revision := fmt.Sprintf("%x", sha256.Sum256([]byte(tableBook)))
		for deadline := time.Now().Add(8 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			do(t, "load", chromedp.EmulateViewport(width, 1000), chromedp.Navigate(url))
			if strings.HasPrefix(text(t, `document.querySelector('#main-content [data-mdpress-inline]')?.dataset.mdpressInline ?? ''`), revision) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the preview does not follow the file")
			}
		}
		do(t, "wait", chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' && document.querySelector('#main-content img')?.naturalWidth`,
			chromedp.WithPollingTimeout(8*time.Second)),
			// Where the font draws characters wider than 1em, the page widens its
			// column right before it is first drawn, which a slow machine does late.
			chromedp.Poll[chromedp.Void](`(() => {
				const ruler = document.querySelector('.prose-ruler');
				const wide = ruler.getBoundingClientRect().width > 48 * parseFloat(getComputedStyle(ruler).fontSize) + 0.5;
				return wide === !!document.documentElement.style.getPropertyValue('--reader-character');
			})()`, chromedp.WithPollingTimeout(8*time.Second)),
			chromedp.Evaluate[chromedp.Void](tableScript))
	}
	click := func(t *testing.T, table, row, column int) {
		t.Helper()
		at, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](fmt.Sprintf(`at(%d, %d, %d)`, table, row, column)))
		if err != nil {
			t.Fatal(err)
		}
		do(t, "click", chromedp.MouseClickXY(at[0], at[1]))
		poll(t, fmt.Sprintf(`document.activeElement.matches('.cm-content') && caret().startsWith('%d %d')`, row, column))
	}
	press := func(t *testing.T, keys string, modifiers ...chromedp.Modifier) {
		t.Helper()
		do(t, "press", browsertest.Keys(keys, modifiers...))
	}
	leave := func(t *testing.T) {
		t.Helper()
		press(t, kb.Escape)
		poll(t, `!document.querySelector('.mdpress-inline-edit, .mdpress-table-tools')`)
	}

	for _, width := range []int64{390, 1100, 1440} {
		t.Run(fmt.Sprintf("in place at %d", width), func(t *testing.T) {
			load(t, width)
			// Capture the first layout before a ResizeObserver can correct it.
			do(t, "watch the first cell", chromedp.Evaluate[chromedp.Void](`(() => {
				const width = tables()[0].getBoundingClientRect().width;
				document.addEventListener('focusin', event => {
					const table = event.target.closest('.mdpress-table-edit');
					if (table) window.firstWidthChange ??= table.getBoundingClientRect().width - width;
				});
			})()`))
			for table, rows := range []int{5, 2, 2} {
				for row := range rows {
					for column := range map[bool]int{true: 3, false: 2}[table == 0] {
						do(t, "measure", chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`at(%d, %d, %d); window.before = places(); void 0`, table, row, column)))
						click(t, table, row, column)
						if moved := text(t, `moved()`); moved != "" {
							t.Errorf("table %d, cell %d, %d: %s", table, row, column, moved)
						}
					}
				}
			}
			if change := text(t, `Math.abs(window.firstWidthChange) <= 1 ? '' : String(window.firstWidthChange)`); change != "" {
				t.Errorf("table width changed by %s on first focus", change)
			}
			leave(t)
			if moved := text(t, `moved()`); moved != "" {
				t.Errorf("left: %s", moved)
			}
			if saved, err := os.ReadFile(path); err != nil || string(saved) != tableBook {
				t.Fatalf("reading the cells wrote the file: %v\n%s", err, saved)
			}
		})
	}

	menu := func(kind, name string) func(*testing.T) {
		return func(t *testing.T) {
			t.Helper()
			do(t, "open the menu", chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`document.querySelector('.mdpress-table-%s').click()`, kind)),
				chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`[...document.querySelectorAll('.mdpress-table-menu button')].find(el => [%q, %q].includes(el.textContent)).click()`,
					strings.Split(name, "|")[0], strings.Split(name, "|")[1])))
		}
	}
	const release = "| **发布**分支 | 从主干建立，见[官方文档](https://example.com/a/long/address)与 `git tag` 命令。 | 12 |\n"
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
		// old is replaced by new in the book, and caret has the caret's cell.
		old, new, caret string
	}{
		{"keys", func(t *testing.T) {
			click(t, 0, 2, 2)
			press(t, "3"+kb.Tab+kb.Tab)
			press(t, kb.Enter, chromedp.ModifierShift)
			press(t, "新|行")
		}, "| 热修 | 第一行<br>第二行 |  |\n| 灰度发布 | 按 <kbd>Ctrl</kbd> 停止，$E = mc^2$，见图 2-5。 |",
			"| 热修 | 第一行<br>第二行 | 3 |\n| 灰度发布 | 按 <kbd>Ctrl</kbd> 停止，$E = mc^2$，见图 2-5。<br>新\\|行 |", "3 1"},
		{"a row more", func(t *testing.T) {
			click(t, 1, 1, 1)
			press(t, kb.Tab+"e"+kb.Tab+"f"+kb.Enter+"g")
		}, "c | d\n", "c | d\n| e | f |\n|  | g |\n", "3 1 g"},
		{"undo", func(t *testing.T) {
			click(t, 0, 1, 2)
			press(t, kb.End+"5"+kb.Tab+"新")
			menu("row", "Delete row|删除行")(t)
			modifier := chromedp.ModifierCtrl
			if text(t, `navigator.platform`) == "MacIntel" {
				modifier = chromedp.ModifierMeta
			}
			press(t, "z", modifier)
			press(t, "z", modifier)
		}, " 12 |\n", " 125 |\n", "2 0 热修"},
		{"move and align", func(t *testing.T) {
			click(t, 0, 2, 0)
			press(t, kb.ArrowUp, chromedp.ModifierAlt)
			menu("column", "Center|居中")(t)
		}, "| :--- | --- | ---: |\n" + release + "| 热修 | 第一行<br>第二行 |  |\n",
			"| :--: | --- | ---: |\n| 热修 | 第一行<br>第二行 |  |\n" + release, "1 0 热修"},
		{"paste cells", func(t *testing.T) {
			click(t, 0, 4, 1)
			do(t, "paste", chromedp.Evaluate[chromedp.Void](`paste('<table><tr><td><b>粗</b></td><td>1</td></tr><tr><td>a<br>b</td><td>2</td></tr></table>', '粗\t1\nab\t2'); void 0`))
		}, "| 命令 | `a \\| b` 与 a \\| b | 7 |\n", "| 命令 | **粗** | 1 |\n|  | a<br>b | 2 |\n", ""},
		{"the source", func(t *testing.T) {
			click(t, 1, 1, 0)
			menu("row", "Edit Markdown source|编辑 Markdown 源码")(t)
			poll(t, `document.activeElement.innerText.includes('--- | ---')`)
			press(t, kb.End+" 源")
			do(t, "back", chromedp.Evaluate[chromedp.Void](`document.querySelector('.mdpress-table-back').click()`))
		}, "c | d\n", "c | d 源\n", "1 1 d 源"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeTestFile(t, path, tableBook)
			load(t, 1100)
			tc.run(t)
			if caret := text(t, `caret()`); !strings.HasPrefix(caret, tc.caret) {
				t.Errorf("the caret is in %q, want %q", caret, tc.caret)
			}
			want := strings.Replace(tableBook, tc.old, tc.new, 1)
			if want == tableBook {
				t.Fatal("the case changes nothing")
			}
			if err := chromedp.Do(ctx, pollSavedMarkdown("index.html", want, true, 8*time.Second)); err != nil {
				saved, _ := os.ReadFile(path)
				t.Fatalf("saved\n%s\nwant\n%s\n%v", saved, want, err)
			}
			leave(t)
		})
	}
}
