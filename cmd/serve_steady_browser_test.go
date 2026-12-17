package cmd

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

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
					for deadline := time.Now().Add(8 * time.Second); ; time.Sleep(5 * time.Millisecond) {
						if saved, err := os.ReadFile(path); err == nil && strings.Contains(string(saved), "ZQZ") {
							break
						}
						if time.Now().After(deadline) {
							t.Fatal("the passage was not saved")
						}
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
