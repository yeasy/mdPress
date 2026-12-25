package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// The text of a callout is edited where it stands, and stays in the callout:
// Return parts its paragraphs, Backspace joins them, and text on the marker's
// line does not become the title when a line is added below it.
func TestServeAlertEditingBrowser(t *testing.T) {
	browser := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true

	const head = "# 书\n\n开头一段。\n\n"
	for _, test := range []struct{ name, source, click, keys, want, title string }{
		{"below the marker", "> [!NOTE]\n> 甲乙丙丁\n", "甲乙", "X", "> [!NOTE]\n> 甲X乙丙丁\n", "说明"},
		{"below a title", "> [!TIP] 标题\n> 甲乙丙丁\n", "甲乙", "X", "> [!TIP] 标题\n> 甲X乙丙丁\n", "标题"},
		{"Return", "> [!NOTE]\n> 甲乙丙丁\n", "甲乙", kb.Enter + "X", "> [!NOTE]\n> 甲\n>\n> X乙丙丁\n", "说明"},
		{"Return in a later paragraph", "> [!NOTE]\n> 甲。\n>\n> 乙丙丁\n", "乙丙", kb.Enter, "> [!NOTE]\n> 甲。\n>\n> 乙\n>\n> 丙丁\n", "说明"},
		{"Return and Backspace", "> [!NOTE]\n> 甲乙丙丁\n", "甲乙", kb.Enter + kb.Backspace + "X", "> [!NOTE]\n> 甲X乙丙丁\n", "说明"},
		{"on the marker's line", "> [!WARNING] 甲乙丙丁\n", "甲乙", "X", "> [!WARNING] 甲X乙丙丁\n", "警告"},
		{"Return on the marker's line", "> [!WARNING] 甲乙丙丁\n", "甲乙", kb.Enter + "X", "> [!WARNING]\n> 甲\n>\n> X乙丙丁\n", "警告"},
		{"Backspace at the start", "> [!WARNING] 甲乙丙丁\n", "甲乙", kb.Backspace + kb.Backspace + "X", "> [!WARNING] X乙丙丁\n", "警告"},
		{"a plain quote", "> 甲乙丙丁\n", "甲乙", kb.Enter + "X", "> 甲\n>\n> X乙丙丁\n", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, "README.md")
			writeTestFile(t, file, head+test.source)
			address := startBrowserPreview(t, root, true)
			ctx, cancel := chromedp.NewContext(browser)
			defer cancel()
			ctx, cancelTimeout := context.WithTimeout(ctx, 40*time.Second)
			defer cancelTimeout()
			poll := func(expression string) chromedp.Action[chromedp.Void] {
				return chromedp.Poll[chromedp.Void](expression, chromedp.WithPollingTimeout(10*time.Second))
			}
			if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 800), chromedp.Navigate(address),
				poll(`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`)); err != nil {
				t.Fatal(err)
			}
			// Between the first two characters.
			place := func(root string) string {
				return fmt.Sprintf(`(() => {
					const walker = document.createTreeWalker(document.querySelector(%q), NodeFilter.SHOW_TEXT);
					while (walker.nextNode()) {
						const at = walker.currentNode.data.indexOf(%q);
						if (at < 0) continue;
						const range = document.createRange();
						range.setStart(walker.currentNode, at);
						range.setEnd(walker.currentNode, at + 1);
						const box = range.getBoundingClientRect();
						return [box.right, box.top + box.height / 2];
					}
				})()`, root, string([]rune(test.click)[:1]))
			}
			before, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](place("#main-content")))
			if err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Do(ctx, chromedp.MouseClickXY(before[0], before[1]),
				poll(`document.activeElement.matches('.mdpress-inline-edit .cm-content')`)); err != nil {
				t.Fatalf("the text did not open: %v", err)
			}
			after, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](place(".mdpress-inline-edit")))
			if err != nil || max(after[0]-before[0], before[0]-after[0], after[1]-before[1], before[1]-after[1]) > 1 {
				t.Errorf("the text moved from %v to %v (%v)", before, after, err)
			}
			if err := chromedp.Do(ctx, browsertest.Keys(test.keys), browsertest.Keys(kb.Enter, chromedp.ModifierCtrl),
				poll(`!document.querySelector('.mdpress-inline-edit')`)); err != nil {
				t.Fatalf("close the text: %v", err)
			}
			var saved string
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				data, err := os.ReadFile(file) //nolint:gosec // The test's own file.
				if err != nil {
					t.Fatal(err)
				}
				if saved = string(data); saved == head+test.want {
					break
				}
			}
			if saved != head+test.want {
				t.Errorf("saved %q, want %q", saved, head+test.want)
			}
			if test.title != "" {
				if err := chromedp.Do(ctx, poll(fmt.Sprintf(`document.querySelector('.alert-title')?.textContent === %q`, test.title))); err != nil {
					t.Errorf("the title is no longer %q: %v", test.title, err)
				}
			}
		})
	}
}
