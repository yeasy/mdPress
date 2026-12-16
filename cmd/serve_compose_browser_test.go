package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// An input method needs a focused field before the first key. With another
// paragraph still open, a selection got none, and the first letter of a
// Pinyin word replaced it as plain text.
func TestServeComposeOverSelectionBesideOpenEditor(t *testing.T) {
	browser := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true

	const original = "# 书\n\n第一段文字在这里。\n\n第二段文字在这里。\n\n第三段文字在这里。\n\n## 小节标题\n\n第四段文字在这里。\n"

	const blocks = `[...document.querySelectorAll('#main-content [data-mdpress-inline]')]`
	// textBox finds characters from..to of the block with the given text.
	textBox := func(t *testing.T, ctx context.Context, prefix string, from, to int) [3]float64 {
		t.Helper()
		box, err := chromedp.Run(ctx, chromedp.Evaluate[[3]float64](fmt.Sprintf(`(() => {
			const block = %s.find(el => el.textContent.includes(%q));
			const text = document.createTreeWalker(block, NodeFilter.SHOW_TEXT, {acceptNode: node =>
				node.parentElement.closest('button, .heading-number, .header-anchor') ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT}).nextNode();
			const range = document.createRange();
			range.setStart(text, %d);
			range.setEnd(text, %d);
			const rect = range.getBoundingClientRect();
			return [rect.left, rect.right, (rect.top + rect.bottom) / 2];
		})()`, blocks, prefix, from, to)))
		if err != nil {
			t.Fatalf("locate %q: %v", prefix, err)
		}
		return box
	}
	poll := func(expression string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](expression, chromedp.WithPollingTimeout(3*time.Second))
	}
	open := func(t *testing.T, ctx context.Context, prefix string) {
		t.Helper()
		box := textBox(t, ctx, prefix, 0, 2)
		if err := chromedp.Do(ctx, chromedp.MouseClickXY(box[1], box[2]),
			poll(`document.activeElement.matches('.mdpress-inline-edit .cm-content')`)); err != nil {
			t.Fatalf("open %q: %v", prefix, err)
		}
	}
	// drag selects from one point to another and waits for the input method's field.
	drag := func(t *testing.T, ctx context.Context, x1, y1, x2, y2 float64) {
		t.Helper()
		if err := chromedp.Do(ctx,
			chromedp.MouseEvent(chromedp.MousePressed, x1, y1, chromedp.ButtonLeft, chromedp.ClickCount(1)),
			chromedp.MouseEvent(chromedp.MouseMoved, (x1+x2)/2, (y1+y2)/2, chromedp.ButtonLeft),
			chromedp.MouseEvent(chromedp.MouseMoved, x2, y2, chromedp.ButtonLeft),
			chromedp.MouseEvent(chromedp.MouseReleased, x2, y2, chromedp.ButtonLeft, chromedp.ClickCount(1)),
			poll(`document.activeElement.matches('textarea.mdpress-selection-input')`)); err != nil {
			active, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.activeElement.outerHTML.slice(0, 200)`))
			t.Fatalf("the selection cannot be composed over: %v (focus in %s)", err, active)
		}
	}
	selectText := func(t *testing.T, ctx context.Context, prefix string, from, to int) {
		t.Helper()
		box := textBox(t, ctx, prefix, from, to)
		drag(t, ctx, box[0]+1, box[2], box[1]-1, box[2])
	}
	compose := func(t *testing.T, ctx context.Context, text string) {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			length := int64(len(text))
			_, err := cdp.Call(ctx, target, input.ImeSetComposition, input.ImeSetCompositionParams{
				Text: text, SelectionStart: length, SelectionEnd: length,
			})
			return err
		})); err != nil {
			t.Fatalf("compose %q: %v", text, err)
		}
	}
	confirm := func(t *testing.T, ctx context.Context, text string) {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: text})
			return err
		})); err != nil {
			t.Fatalf("confirm %q: %v", text, err)
		}
	}
	keys := func(t *testing.T, ctx context.Context, text string) {
		t.Helper()
		if err := chromedp.Do(ctx, browsertest.Keys(text)); err != nil {
			t.Fatal(err)
		}
	}
	// Wait out the autosave delay, so a save or rebuild overlaps the composition.
	const autosave = 900 * time.Millisecond

	for _, test := range []struct {
		name string
		run  func(t *testing.T, ctx context.Context)
		want string
	}{
		{"an untouched paragraph", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "第一段")
			selectText(t, ctx, "第二段", 3, 5)
			compose(t, ctx, "ni")
			confirm(t, ctx, "你")
		}, "# 书\n\n第一段文字在这里。\n\n第二段你在这里。\n\n第三段文字在这里。\n\n## 小节标题\n\n第四段文字在这里。\n"},
		{"unsaved typing", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "第一段")
			keys(t, ctx, "X")
			selectText(t, ctx, "第二段", 3, 5)
			compose(t, ctx, "ni")
			time.Sleep(autosave)
			confirm(t, ctx, "你")
		}, "# 书\n\n第一X段文字在这里。\n\n第二段你在这里。\n\n第三段文字在这里。\n\n## 小节标题\n\n第四段文字在这里。\n"},
		{"the next word right after the first", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "第一段")
			keys(t, ctx, "X")
			selectText(t, ctx, "第二段", 3, 5)
			compose(t, ctx, "ni")
			confirm(t, ctx, "你")
			compose(t, ctx, "hao")
			confirm(t, ctx, "好")
		}, "# 书\n\n第一X段文字在这里。\n\n第二段你好在这里。\n\n第三段文字在这里。\n\n## 小节标题\n\n第四段文字在这里。\n"},
		{"a selection across paragraphs that moved", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "第一段")
			keys(t, ctx, "XYZ")
			from, to := textBox(t, ctx, "第二段", 3, 5), textBox(t, ctx, "第三段", 3, 5)
			drag(t, ctx, from[0]+1, from[2], to[1]-1, to[2])
			compose(t, ctx, "ni")
			confirm(t, ctx, "你")
		}, "# 书\n\n第一XYZ段文字在这里。\n\n第二段你在这里。\n\n## 小节标题\n\n第四段文字在这里。\n"},
		{"a heading whose rebuild arrives meanwhile", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "小节")
			keys(t, ctx, "X")
			time.Sleep(autosave)
			selectText(t, ctx, "第二段", 3, 5)
			compose(t, ctx, "ni")
			time.Sleep(autosave)
			confirm(t, ctx, "你")
			compose(t, ctx, "hao")
			confirm(t, ctx, "好")
		}, "# 书\n\n第一段文字在这里。\n\n第二段你好在这里。\n\n第三段文字在这里。\n\n## 小节X标题\n\n第四段文字在这里。\n"},
		{"a heading still being saved", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "小节")
			keys(t, ctx, "X")
			// Hold the save back until the composition has begun.
			if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
				const fetchSource = window.fetch;
				const held = new Promise(resolve => { window.releaseSave = resolve; });
				window.fetch = async (...args) => {
					const response = await fetchSource(...args);
					if (args[1]?.method === 'PUT') await held;
					return response;
				};
				document.activeElement.dispatchEvent(new KeyboardEvent('keydown', {key:'s', ctrlKey:true, bubbles:true, cancelable:true}));
			})()`)); err != nil {
				t.Fatal(err)
			}
			selectText(t, ctx, "第二段", 3, 5)
			compose(t, ctx, "ni")
			if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.releaseSave()`)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(autosave)
			confirm(t, ctx, "你")
		}, "# 书\n\n第一段文字在这里。\n\n第二段你在这里。\n\n第三段文字在这里。\n\n## 小节X标题\n\n第四段文字在这里。\n"},
		{"an emptied paragraph", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "第一段")
			// The caret is after its second character of nine.
			keys(t, ctx, strings.Repeat(kb.Backspace, 2)+strings.Repeat(kb.Delete, 7))
			selectText(t, ctx, "第二段", 3, 5)
			compose(t, ctx, "ni")
			time.Sleep(autosave)
			confirm(t, ctx, "你")
		}, "# 书\n\n第二段你在这里。\n\n第三段文字在这里。\n\n## 小节标题\n\n第四段文字在这里。\n"},
		{"a composition given up", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "第一段")
			keys(t, ctx, "X")
			selectText(t, ctx, "第二段", 3, 5)
			compose(t, ctx, "ni")
			compose(t, ctx, "")
			selectText(t, ctx, "第三段", 3, 5)
			compose(t, ctx, "ni")
			confirm(t, ctx, "你")
		}, "# 书\n\n第一X段文字在这里。\n\n第二段文字在这里。\n\n第三段你在这里。\n\n## 小节标题\n\n第四段文字在这里。\n"},
		{"deleting, then composing", func(t *testing.T, ctx context.Context) {
			open(t, ctx, "第一段")
			selectText(t, ctx, "第二段", 3, 5)
			keys(t, ctx, kb.Backspace)
			compose(t, ctx, "ni")
			confirm(t, ctx, "你")
		}, "# 书\n\n第一段文字在这里。\n\n第二段你在这里。\n\n第三段文字在这里。\n\n## 小节标题\n\n第四段文字在这里。\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "README.md")
			writeTestFile(t, source, original)
			address := startBrowserPreview(t, root, true)
			ctx, cancel := context.WithTimeout(browser, 30*time.Second)
			defer cancel()
			if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 800), chromedp.Navigate(address),
				poll(`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`)); err != nil {
				t.Fatal(err)
			}
			test.run(t, ctx)
			var got []byte
			for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				var err error
				if got, err = os.ReadFile(source); err == nil && string(got) == test.want {
					// Later saves must leave it alone.
					time.Sleep(autosave)
					got, _ = os.ReadFile(source)
					break
				}
			}
			if string(got) != test.want {
				state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.activeElement.outerHTML.slice(0, 200) + ' unsaved: ' + document.querySelector('.mdpress-unsaved textarea')?.value`))
				t.Fatalf("source is\n%s\nwant\n%s\n(%s)", got, test.want, state)
			}
		})
	}
}
