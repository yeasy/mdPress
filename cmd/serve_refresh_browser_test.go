package cmd

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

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
