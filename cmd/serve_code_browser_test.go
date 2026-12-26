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

// A click in a code block or a table puts the caret where it was made. It
// used to land before the fence or the first border, where typing broke the
// whole block. The code also stays in place as its editor opens.
func TestServeEditsCodeAndTablesWhereClicked(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	var code, table strings.Builder
	for i := 1; i <= 90; i++ {
		fmt.Fprintf(&code, "\tfunc line%d() { return %d }\n", i, i)
		if i%5 == 0 {
			code.WriteString("\n")
		}
	}
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&table, "| 项目**重点**%d | 说明 `code%d` 文字 |\n", i, i)
	}
	source := "# Book\n\n| 名称 | 说明 |\n| --- | --- |\n" + table.String() + "\n```go\n" + code.String() + "```\n\nEnd.\n"

	for _, tc := range []struct {
		name, row, word string
		dx              float64
		want            string
	}{
		{"in a word", "line7(", "line", 0, "\tfunc lXine7() { return 7 }"},
		{"right of a line", "line8(", "line", 400, "\tfunc line8() { return 8 }X"},
		{"left of a line", "line9(", "line", -80, "\tXfunc line9() { return 9 }"},
		{"a bold word in a cell", "重点6", "重点", 0, "| 项目**重X点**6 | 说明 `code6` 文字 |"},
		{"after inline code in a cell", "code4", "文字", 0, "| 项目**重点**4 | 说明 `code4` 文X字 |"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "README.md")
			writeTestFile(t, path, source)
			url := startBrowserPreview(t, root, true)
			// The point just inside the word's second letter.
			locate := func() [2]float64 {
				t.Helper()
				at, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](fmt.Sprintf(`(() => {
					const row = [...document.querySelectorAll('#main-content :is(.cl, .md-code-line, tr)')].find(el => el.textContent.includes(%q));
					const walker = document.createTreeWalker(row, NodeFilter.SHOW_TEXT);
					let text;
					while ((text = walker.nextNode()) && !text.data.includes(%q));
					const range = document.createRange();
					const index = text.data.indexOf(%[2]q);
					range.setStart(text, index + 1);
					range.setEnd(text, index + 2);
					const box = range.getClientRects()[0];
					return [box.left + 1, box.top + box.height / 2];
				})()`, tc.row, tc.word)))
				if err != nil {
					t.Fatalf("locate %s: %v", tc.row, err)
				}
				return at
			}
			if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 900), chromedp.Navigate(url),
				chromedp.WaitReady(chromedp.CSS(".mdpress-unfold")),
				chromedp.Poll[chromedp.Void](columnFitsFont, chromedp.WithPollingTimeout(8*time.Second)),
				// Code is edited in the font it is read in, whatever that is.
				chromedp.Evaluate[chromedp.Void](`document.head.insertAdjacentHTML('beforeend', '<style>.content code { font-family: Georgia, "DejaVu Serif", serif !important; }</style>')`),
			); err != nil {
				t.Fatal(err)
			}
			before := locate()
			if err := chromedp.Do(ctx, chromedp.MouseClickXY(before[0]+tc.dx, before[1]),
				chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-inline-edit .cm-content')`, chromedp.WithPollingTimeout(8*time.Second)),
			); err != nil {
				t.Fatalf("open the editor: %v", err)
			}
			if strings.HasSuffix(tc.row, "(") {
				if after := locate(); max(before[0]-after[0], after[0]-before[0], before[1]-after[1], after[1]-before[1]) > 3 {
					t.Errorf("the code moved from %v to %v as it opened", before, after)
				}
			}
			if err := chromedp.Do(ctx, browsertest.Keys("X")); err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Do(ctx, pollSavedMarkdown("index.html", tc.want+"\n", false, 8*time.Second)); err != nil {
				saved, _ := os.ReadFile(path)
				line := "nothing"
				for _, l := range strings.Split(string(saved), "\n") {
					if strings.Contains(l, "X") {
						line = l
					}
				}
				t.Fatalf("typed into %q, want %q: %v", line, tc.want, err)
			}
		})
	}
}

// A click between two lines of a paragraph is a click on the paragraph.
func TestServeOpensBetweenLines(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# 书\n\n"+strings.Repeat("一段很长的正文，要占好几行。", 20)+"\n")
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 900), chromedp.Navigate(url),
		chromedp.WaitReady(chromedp.CSS(".mdpress-source-toggle"))); err != nil {
		t.Fatal(err)
	}
	at, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](`(() => {
		const range = document.createRange();
		range.selectNodeContents(document.querySelector('.content > p'));
		const lines = [...range.getClientRects()].filter(box => box.width > 9), next = lines.find(box => box.top > lines[0].top + 5);
		return [next.left + 100, (lines[0].bottom + next.top) / 2];
	})()`))
	if err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1]),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-inline-edit .cm-content')`, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
		t.Fatalf("a click between two lines opens nothing: %v", err)
	}
}
