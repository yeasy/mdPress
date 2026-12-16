package cmd

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// The button of a folded code block only opens the block. Its code is edited
// like any other, and the editor is not cut to the folded height.
func TestServeEditsFoldedCode(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	code := func(name string) string {
		var b strings.Builder
		for i := 1; i <= 80; i++ {
			fmt.Fprintf(&b, "%s%d\n", name, i)
		}
		return "```text\n" + b.String() + "```\n\n"
	}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# Book\n\n"+code("first")+"Between.\n\n"+code("second"))
	url := startBrowserPreview(t, root, true)

	// clickOn clicks the middle of what the expression finds. Only a click on
	// the text itself edits it, so the target is a word, not its line.
	clickOn := func(expression string) {
		t.Helper()
		at, err := chromedp.Run(ctx, chromedp.Evaluate[[2]float64](fmt.Sprintf(`(() => {
			const target = %s;
			// Scrolling to the button itself would scroll its block, and open it.
			target.closest('.code-wrapper').scrollIntoView({block: 'center', behavior: 'instant'});
			const text = document.createRange();
			text.selectNodeContents(target);
			const box = text.getClientRects()[0];
			return [box.left + box.width / 2, box.top + box.height / 2];
		})()`, expression)))
		if err != nil {
			t.Fatalf("find %s: %v", expression, err)
		}
		if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1])); err != nil {
			t.Fatal(err)
		}
	}
	poll := func(what, expression string) {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](expression, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
			state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('#main-content').innerHTML.replace(/(first|second)\d+\s*/g, '').slice(-1500)`))
			t.Fatalf("%s: %v\n%s", what, err, state)
		}
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 800), chromedp.Navigate(url)); err != nil {
		t.Fatal(err)
	}
	poll("both blocks fold", `document.querySelectorAll('.mdpress-folded > .mdpress-unfold').length === 2`)

	clickOn(`document.querySelector('.mdpress-unfold')`)
	poll("the button opens its block", `document.querySelectorAll('.mdpress-folded').length === 1`)
	time.Sleep(600 * time.Millisecond)
	if editing, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`!!document.querySelector('.mdpress-inline-edit')`)); err != nil || editing {
		t.Fatalf("the button must not start editing (editing=%v, err=%v)", editing, err)
	}

	clickOn(`document.querySelector('.mdpress-folded .cl')`)
	poll("folded code is edited in full", `(() => {
		const editor = document.querySelector('.mdpress-inline-edit');
		if (!editor || !editor.textContent.includes('second1')) return false;
		const folded = editor.closest('.mdpress-folded');
		return !folded || getComputedStyle(folded).maxHeight === 'none';
	})()`)
}
