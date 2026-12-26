package cmd

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// While a book is edited in the page, a click on a picture still enlarges it
// and opens no editor, also for a picture in the middle of a text.
func TestServePictureWhileEditingBrowser(t *testing.T) {
	browser := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "p.png"), string(png))
	writeTestFile(t, filepath.Join(root, "README.md"), "# 书\n\n![图](p.png){width=120 height=80}\n\n前文 <img src=\"p.png\" width=\"120\" height=\"80\"> 后文。\n")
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
	for _, picture := range []string{`#main-content p:nth-of-type(1) img`, `#main-content p:nth-of-type(2) img`} {
		if err := chromedp.Do(ctx, chromedp.Click(picture), poll(`document.querySelector('.picture-view')?.open`), chromedp.Sleep(300*time.Millisecond)); err != nil {
			t.Fatalf("%s: %v", picture, err)
		}
		editing, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`!!document.querySelector('.mdpress-inline-edit')`))
		if err != nil || editing {
			t.Errorf("%s: an editor opened (%v)", picture, err)
		}
		if err := chromedp.Do(ctx, chromedp.Click(`.picture-close`), poll(`!document.querySelector('.picture-view').open`)); err != nil {
			t.Fatalf("%s: %v", picture, err)
		}
	}
}
