package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// Use CodeMirror's history keymap. Ctrl-Shift-Z is a Linux-only alias.
func redoPassageEdit() chromedp.Action[chromedp.Void] {
	if runtime.GOOS == "darwin" {
		return browsertest.Keys("z", chromedp.ModifierMeta, chromedp.ModifierShift)
	}
	return browsertest.Keys("y", chromedp.ModifierCtrl)
}

// The page is refreshed in a pause of an edit, not at its end: the passage goes
// on in the rebuilt page, with its caret, its undo history and what is typed next.
func TestServeRefreshesDuringEdit(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "SUMMARY.md"), "# Summary\n\n* [Alpha](a.md)\n* [Beta](b.md)\n")
	const page = "# Alpha\n\nBefore-word stands above.\n\nMiddle-word is the one edited.\n\nAfter-word stands below.\n"
	writeTestFile(t, filepath.Join(root, "a.md"), page)
	writeTestFile(t, filepath.Join(root, "b.md"), "# Beta\n\nBeta-word.\n")
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1200, 900), chromedp.Navigate(url+"/a.html"),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`, chromedp.WithPollingTimeout(8*time.Second)),
		chromedp.Evaluate[chromedp.Void](chapterSetup)); err != nil {
		t.Fatal(err)
	}
	write := func(old, now string) {
		t.Helper()
		writeTestFile(t, filepath.Join(root, "a.md"), strings.Replace(fileText(t, root, "a.md"), old, now, 1))
	}
	keys := func(text string) {
		t.Helper()
		if err := chromedp.Do(ctx, browsertest.Keys(text)); err != nil {
			t.Fatal(err)
		}
	}
	saved := func(want string) {
		t.Helper()
		if err := chromedp.Do(ctx, pollSavedMarkdown("a.html", want, true, 8*time.Second)); err != nil {
			t.Fatalf("%v: the file is %q", err, fileText(t, root, "a.md"))
		}
	}
	clickWord(t, ctx, "Middle-word")
	waitFor(t, ctx, "open the passage", passageOpen)

	// The marker of an alert makes the paragraph one while it is being written.
	keys(kb.Home + "> [!WARNING]")
	waitFor(t, ctx, "show the alert", passageOpen+` && !!document.activeElement.closest('.alert-warning')`)
	keys(kb.Enter + "Z")
	alert := strings.Replace(page, "Middle-word", "> [!WARNING]\n> ZMiddle-word", 1)
	saved(alert)
	waitFor(t, ctx, "keep the alert", passageOpen+` && !!document.activeElement.closest('.alert-warning') && document.activeElement.textContent.startsWith('ZMiddle')`)
	if err := chromedp.Do(ctx, chromedp.Sleep(1200*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	keys("Y")
	saved(strings.Replace(alert, "ZMiddle", "ZYMiddle", 1))

	// Another program changes the text above and below, in the same file.
	write("Before-word", "Before-new-word")
	write("After-word", "After-new-word")
	waitFor(t, ctx, "show the text changed elsewhere", passageOpen+` && ['Before-new-word', 'After-new-word'].every(word => document.querySelector('#main-content').textContent.includes(word))`)
	keys("X")
	final := strings.NewReplacer("ZMiddle", "ZYXMiddle", "Before-word", "Before-new-word", "After-word", "After-new-word").Replace(alert)
	saved(final)

	// What was written before the page changed can still be undone.
	write("After-new-word", "After-newer-word")
	waitFor(t, ctx, "show the next change", passageOpen+` && document.querySelector('#main-content').textContent.includes('After-newer-word')`)
	modifier := chromedp.ModifierCtrl
	if runtime.GOOS == "darwin" {
		modifier = chromedp.ModifierMeta
	}
	if err := chromedp.Do(ctx, browsertest.Keys("z", modifier)); err != nil {
		t.Fatal(err)
	}
	saved(strings.NewReplacer("ZYXMiddle", "ZYMiddle", "After-new-word", "After-newer-word").Replace(final))
	if err := chromedp.Do(ctx, redoPassageEdit()); err != nil {
		t.Fatal(err)
	}
	saved(strings.Replace(final, "After-new-word", "After-newer-word", 1))
	keys(kb.Escape)
	waitFor(t, ctx, "end the edit", passageClosed)
}

// Return goes on in an alert that is being written below a paragraph, before
// and after the page shows it as one.
func TestServeWritesAlertBelowParagraph(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	const page = "# Alpha\n\nBefore-word.\n\nAfter-word.\n"
	writeTestFile(t, filepath.Join(root, "a.md"), page)
	writeTestFile(t, filepath.Join(root, "SUMMARY.md"), "# Summary\n\n* [Alpha](a.md)\n")
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1200, 900), chromedp.Navigate(url+"/a.html"),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`, chromedp.WithPollingTimeout(8*time.Second)),
		chromedp.Evaluate[chromedp.Void](chapterSetup)); err != nil {
		t.Fatal(err)
	}
	clickWord(t, ctx, "Before-word")
	waitFor(t, ctx, "open the passage", passageOpen)
	if err := chromedp.Do(ctx, browsertest.Keys(kb.End+kb.Enter+"> [!NOTE]"+kb.Enter+"One")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, "show the alert", passageOpen+` && !!document.activeElement.closest('.alert-note') && document.activeElement.textContent === 'One'`)
	if err := chromedp.Do(ctx, browsertest.Keys(kb.Enter+"Two")); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(page, "Before-word.", "Before-word.\n\n> [!NOTE]\n> One\n>\n> Two", 1)
	if err := chromedp.Do(ctx, pollSavedMarkdown("a.html", want, true, 8*time.Second)); err != nil {
		t.Fatalf("%v: the file is %q", err, fileText(t, root, "a.md"))
	}
}

// The focus goes straight from one thing that takes text to the next as a
// passage opens, is typed over or goes on in a rebuilt page. An input method is
// switched off in between otherwise, and the first key after that is a letter.
func TestServeKeepsInputMethodOn(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	const page = "# Alpha\n\nFirst-word one two three.\n\nSecond-word stands below.\n\nThird-word is last.\n"
	writeTestFile(t, filepath.Join(root, "SUMMARY.md"), "# Summary\n\n* [Alpha](a.md)\n")
	writeTestFile(t, filepath.Join(root, "a.md"), page)
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1200, 900), chromedp.Navigate(url+"/a.html"),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`, chromedp.WithPollingTimeout(8*time.Second)),
		chromedp.Evaluate[chromedp.Void](chapterSetup),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const takesText = element => !!element && (element.isContentEditable || element.matches('textarea, input'));
			const remove = Element.prototype.remove;
			Element.prototype.remove = function() {
				if (this.contains(document.activeElement) && takesText(document.activeElement)) window.inputLost = true;
				return remove.call(this);
			};
			document.addEventListener('focusout', event => {
				if (takesText(event.target) && !takesText(event.relatedTarget)) window.inputLost = true;
			}, true);
		})()`)); err != nil {
		t.Fatal(err)
	}
	keys := func(text string, modifiers ...chromedp.Modifier) {
		t.Helper()
		if err := chromedp.Do(ctx, browsertest.Keys(text, modifiers...)); err != nil {
			t.Fatal(err)
		}
	}
	saved := func(want string) {
		t.Helper()
		if err := chromedp.Do(ctx, pollSavedMarkdown("a.html", want, true, 8*time.Second)); err != nil {
			t.Fatalf("%v: the file is %q", err, fileText(t, root, "a.md"))
		}
	}
	kept := func(step string) {
		t.Helper()
		if eval[bool](t, ctx, `!!window.inputLost`) {
			t.Fatalf("%s: the focus left the text in between", step)
		}
	}
	clickWord(t, ctx, "First-word")
	waitFor(t, ctx, "open the passage", passageOpen)
	kept("open")

	// The file changes in another program, with the window behind that one's.
	eval[bool](t, ctx, `(document.hasFocus = () => false, true)`)
	page2 := strings.Replace(page, "Second-word", "Second-new-word", 1)
	writeTestFile(t, filepath.Join(root, "a.md"), page2)
	waitFor(t, ctx, "show the text changed elsewhere", passageOpen+` && document.querySelector('#main-content').textContent.includes('Second-new-word')`)
	kept("refresh")
	eval[bool](t, ctx, `delete document.hasFocus`)

	// What is undone after the paragraph is divided stays in the paragraphs it was in.
	keys(kb.End + kb.Enter + "Added")
	page3 := strings.Replace(page2, "two three.", "two three.\n\nAdded", 1)
	saved(page3)
	if err := chromedp.Do(ctx, chromedp.Sleep(1500*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	modifier := chromedp.ModifierCtrl
	if runtime.GOOS == "darwin" {
		modifier = chromedp.ModifierMeta
	}
	keys("z", modifier)
	saved(page2)
	keys(kb.Escape)
	waitFor(t, ctx, "end the edit", passageClosed)

	// Typing over a selection hands the focus over as well.
	eval[bool](t, ctx, `(() => {
		window.inputLost = false;
		const text = [...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith('Third')).firstChild;
		const node = text.nodeType === Node.TEXT_NODE ? text : text.firstChild;
		getSelection().setBaseAndExtent(node, 0, node, 5);
		return true;
	})()`)
	waitFor(t, ctx, "take text for the selection", `document.activeElement.matches('.mdpress-selection-input')`)
	// The page is built again before the first key.
	page4 := strings.Replace(page2, "Second-new-word", "Second-newer-word", 1)
	writeTestFile(t, filepath.Join(root, "a.md"), page4)
	waitFor(t, ctx, "refresh around the selection", `document.querySelector('#main-content').textContent.includes('Second-newer-word')`)
	waitFor(t, ctx, "keep the selection", `document.activeElement.matches('.mdpress-selection-input')`)
	keys("Fourth")
	saved(strings.Replace(page4, "Third", "Fourth", 1))
	kept("type over a selection")
}

// A new revision can have exactly one match because the passage being edited
// was deleted. Neither its next keystroke nor its undo history belongs there.
func TestServeDoesNotMoveAnEditAcrossPassages(t *testing.T) {
	browser := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	modifier := chromedp.ModifierCtrl
	if runtime.GOOS == "darwin" {
		modifier = chromedp.ModifierMeta
	}
	for _, tc := range []struct {
		name, word, before, after, draft string
	}{
		{"undo", "Refused.", "Refused.\n\nPending.", "Pending.", "Refused."},
		{"undo after formatting change", "Refused.", "Summer:\n\nRefused.\n\nWinter:\n\n**Pending.**", "Winter:\n\nPending.", "Refused."},
		{"same length after formatting change", "Refused.", "Refused.\n\n**Pending.**", "Pending.\n\nNew paragraph.", "Refused."},
		{"same subheading under a new parent", "Pending.", "## Summer\n\n### Notes\n\nPending.", "## Winter\n\n### Notes\n\nPending.", "Pending.X"},
		{"another passage moved up", "Pending.", "Summer:\n\nPending.\n\nWinter:\n\nLater.", "Winter:\n\nPending.", "Pending.X"},
		{"undo after a label moved up", "Refused.", "Summer:\n\nRefused.\n\nWinter:\n\nAwaiting signoff.", "Winter:\n\nPending.\n\nSpring:\n\nNew.", "Refused."},
		{"redo after a label moved down", "Pending.", "Winter:\n\nPending.\n\nSpring:\n\nNew.", "Summer:\n\nPending.\n\nWinter:\n\nAwaiting signoff.", "Refused."},
		{"label moved during first read", "Pending.", "Summer:\n\nPending.\n\nWinter:\n\nAwaiting signoff.", "Winter:\n\nPending.\n\nSpring:\n\nNew.", "Draft"},
		{"compose", "Summer", "Summer pending.\n\npending.", "pending.", "Summer pending.夏"},
		{"new duplicate", "Pending.", "Lead.\n\nPending.\n\nLater.", "Lead.\n\nPending.\n\nPending.", "Pending.X"},
		{"another section", "Pending.", "## Summer\n\nPending.\n\n## Winter\n\nLater.", "## Winter\n\nPending.", "Pending.X"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := chromedp.NewContext(browser)
			defer cancel()
			root := t.TempDir()
			original := "# Alpha\n\n" + tc.before + "\n\nLast.\n"
			external := "# Alpha\n\n" + tc.after + "\n\nRevised-last.\n"
			writeTestFile(t, filepath.Join(root, "SUMMARY.md"), "# Summary\n\n* [Alpha](a.md)\n")
			writeTestFile(t, filepath.Join(root, "a.md"), original)
			url := startBrowserPreview(t, root, true)
			if err := chromedp.Do(ctx, chromedp.EmulateViewport(1200, 900), chromedp.Navigate(url+"/a.html"),
				chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`, chromedp.WithPollingTimeout(8*time.Second)),
				chromedp.Evaluate[chromedp.Void](chapterSetup)); err != nil {
				t.Fatal(err)
			}
			if tc.name == "label moved during first read" {
				eval[chromedp.Void](t, ctx, `(() => {
					const fetch = window.fetch;
					window.fetch = async (...args) => {
						if (new URL(args[0], location.href).searchParams.has('block')) {
							window.fetch = fetch;
							await new Promise(resolve => { window.resumeRead = resolve; });
						}
						return fetch(...args);
					};
				})()`)
				clickWord(t, ctx, tc.word)
				waitFor(t, ctx, "hold the first read", "typeof window.resumeRead === 'function'")
				if err := chromedp.Do(ctx, browsertest.Keys(tc.draft)); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(root, "a.md"), external)
				eval[chromedp.Void](t, ctx, "window.resumeRead()")
				waitFor(t, ctx, "keep early input as a draft", `document.querySelector('.mdpress-unsaved textarea')?.value === 'Draft'`)
				if got := fileText(t, root, "a.md"); got != external {
					t.Fatalf("applied early input to another passage: %q", got)
				}
				return
			}
			clickWord(t, ctx, tc.word)
			waitFor(t, ctx, "open the passage", passageOpen)
			if err := chromedp.Do(ctx, browsertest.Keys(kb.End)); err != nil {
				t.Fatal(err)
			}
			if tc.word == "Refused." {
				if err := chromedp.Do(ctx, browsertest.Keys("a", modifier), browsertest.Keys("Pending."),
					pollSavedMarkdown("a.html", strings.Replace(original, "Refused.", "Pending.", 1), true, 8*time.Second)); err != nil {
					t.Fatal(err)
				}
			} else if tc.name == "redo after a label moved down" {
				if err := chromedp.Do(ctx, browsertest.Keys("a", modifier), browsertest.Keys("Refused."),
					browsertest.Keys("z", modifier),
					chromedp.Poll[chromedp.Void](`document.activeElement.textContent === 'Pending.'`)); err != nil {
					t.Fatal(err)
				}
			}
			// Wait for the actual attempt to match this revision, not a timer
			// or a notification from the previous save.
			eval[chromedp.Void](t, ctx, `(() => {
				const reload = window.__mdpressLiveReload;
				window.__mdpressLiveReload = async around => {
					let external = false;
					if (around) {
						const find = around.find;
						around.find = (before, after) => { external = after.includes('Revised-last.'); return find(before, after); };
					}
					const done = await reload(around);
					if (external) window.checkedExternal = true;
					return done;
				};
			})()`)
			writeTestFile(t, filepath.Join(root, "a.md"), external)
			waitFor(t, ctx, "check the rebuilt passage", "window.checkedExternal === true")
			action := browsertest.Keys("X")
			switch {
			case tc.word == "Refused.":
				action = browsertest.Keys("z", modifier)
			case tc.name == "redo after a label moved down":
				action = redoPassageEdit()
			case tc.name == "compose":
				action = chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
					if _, err := cdp.Call(ctx, target, input.ImeSetComposition, input.ImeSetCompositionParams{
						Text: "xia", SelectionStart: 3, SelectionEnd: 3,
					}); err != nil {
						return err
					}
					_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: "夏"})
					return err
				})
			}
			if err := chromedp.Do(ctx, action); err != nil {
				t.Fatal(err)
			}
			const conflict = `document.querySelector('.mdpress-inline-status.is-error')?.textContent.includes('changed on disk')`
			waitFor(t, ctx, "show the conflict and preserve the draft", fmt.Sprintf(`%s && document.activeElement.textContent === %q &&
				Object.keys(sessionStorage).some(key => key.startsWith('mdpress:edit-recovery:') && JSON.parse(sessionStorage[key]).text === %q)`, conflict, tc.draft, tc.draft))
			if got := fileText(t, root, "a.md"); got != external {
				t.Fatalf("changed another passage: %q", got)
			}
		})
	}
}

// With the focus in another window, a file changed there is shown at once, also
// when the passage left open here is the one that changed or has gone.
func TestServeFollowsTheFileWhileAway(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	const page = "# Alpha\n\nFirst-word stands above.\n\nMiddle-word is open.\n\n| Head |\n| --- |\n| Cell-word |\n\nLast-word stands below.\n"
	open := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "SUMMARY.md"), "# Summary\n\n* [Alpha](a.md)\n")
		writeTestFile(t, filepath.Join(root, "a.md"), page)
		url := startBrowserPreview(t, root, true)
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(1200, 900), chromedp.Navigate(url+"/a.html")); err != nil {
			t.Fatal(err)
		}
		waitFor(t, ctx, "load the page", `document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`)
		eval[chromedp.Void](t, ctx, chapterSetup)
		return root
	}
	// Chrome under test always has the focus.
	const leave = `(() => { document.hasFocus = () => false; dispatchEvent(new Event('blur')); })()`
	for _, tc := range []struct{ name, word, old, now string }{
		{"passage changed", "Middle-word", "Middle-word is open.", "Changed-word is new."},
		{"passage gone", "Middle-word", "Middle-word is open.\n\n", ""},
		{"passage gone and another changed", "Middle-word", "above.\n\nMiddle-word is open.", "Changed-word."},
		{"beside a table", "Cell-word", "Last-word", "Changed-word"},
	} {
		for _, first := range []string{"leave", "change"} {
			t.Run(tc.name+", "+first+" first", func(t *testing.T) {
				root := open(t)
				clickWord(t, ctx, tc.word)
				waitFor(t, ctx, "open the passage", `!!document.activeElement.closest('.cm-content')`)
				want := strings.Replace(page, tc.old, tc.now, 1)
				if first == "leave" {
					eval[chromedp.Void](t, ctx, leave)
				}
				writeTestFile(t, filepath.Join(root, "a.md"), want)
				if first == "change" {
					waitFor(t, ctx, "build the page again", `document.querySelector('#mdpress-serve-tools').dataset.status === 'Rebuild complete'`)
					eval[chromedp.Void](t, ctx, leave)
				}
				waitFor(t, ctx, "show the file", fmt.Sprintf(`(text => text.includes('Changed-word') === %v && text.includes('Middle-word') === %v)(document.querySelector('#main-content').textContent)`,
					strings.Contains(want, "Changed-word"), strings.Contains(want, "Middle-word")))
				if got := fileText(t, root, "a.md"); got != want {
					t.Errorf("the file became %q", got)
				}
			})
		}
	}

	t.Run("source view", func(t *testing.T) {
		root := open(t)
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(".mdpress-source-toggle"))); err != nil {
			t.Fatal(err)
		}
		waitFor(t, ctx, "show the source", `document.activeElement.matches('.mdpress-chapter-source-input') && document.activeElement.value.startsWith('# Alpha')`)
		eval[chromedp.Void](t, ctx, `(input => input.setSelectionRange(input.value.indexOf('Last-word'), input.value.indexOf('Last-word')))(document.activeElement)`)
		want := strings.Replace(page, "First-word stands", "Changed-word now stands", 1)
		writeTestFile(t, filepath.Join(root, "a.md"), want)
		waitFor(t, ctx, "follow the file", fmt.Sprintf(`document.activeElement.value === %q && document.activeElement.value.slice(document.activeElement.selectionStart).startsWith('Last-word')`, want))
		// What is typed next is saved over the new text, without a conflict.
		if err := chromedp.Do(ctx, browsertest.Keys("Z"),
			pollSavedMarkdown("a.html", strings.Replace(want, "Last-word", "ZLast-word", 1), true, 8*time.Second)); err != nil {
			t.Fatalf("%v: the file is %q", err, fileText(t, root, "a.md"))
		}
	})
}
