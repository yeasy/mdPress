package cmd

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/yeasy/mdpress/internal/browsertest"
)

// In focus reading a paragraph is edited as ever: its letters are text, and
// the first Escape closes the editor, not the mode.
func TestServeFocusReadingWhileEditingBrowser(t *testing.T) {
	browser := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# Book\n\n"+strings.Repeat("Words to edit here. ", 12)+"\n\nMore words.\n")
	address := startBrowserPreview(t, root, true)
	ctx, cancel := chromedp.NewContext(browser)
	defer cancel()
	ctx, cancelTimeout := context.WithTimeout(ctx, 40*time.Second)
	defer cancelTimeout()
	poll := func(expression string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](expression, chromedp.WithPollingTimeout(10*time.Second))
	}
	mode := `document.documentElement.classList.contains('focus-reading')`
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 800), chromedp.Navigate(address),
		poll(`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' && !!window.__mdpressCreatePassageEditor`),
		// In a real full screen the first Escape is the browser's own.
		chromedp.Evaluate[chromedp.Void](`document.documentElement.requestFullscreen = undefined`),
		browsertest.Keys("f"), poll(mode),
		chromedp.Click(`#main-content p`), poll(`!!document.activeElement.closest('.mdpress-inline-edit')`),
		browsertest.Keys("f"), poll(`document.querySelector('.mdpress-inline-edit').textContent.includes('f')`), poll(mode),
		browsertest.Keys(kb.Escape), poll(`!document.querySelector('.mdpress-inline-edit')`), poll(mode),
		browsertest.Keys(kb.Escape), poll(`!`+mode)); err != nil {
		t.Fatal(err)
	}
}
