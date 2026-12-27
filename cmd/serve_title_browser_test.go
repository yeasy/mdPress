package cmd

import (
	"context"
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

// The page title comes from SUMMARY.md, not from the chapter's Markdown.
// Editing it in place changes the entry and the heading that repeats it.
func TestServeChapterTitleBrowser(t *testing.T) {
	browser := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	const summary = "# Summary\n\n* [Introduction](README.md)\n* [2.1 Product decisions](spec/decisions.md)\n"
	const chapter = "## 2.1 Product decisions\n\nWhy the code is the way it is.\n"

	const title = `#main-content > [data-reader-chapter] ~ h1`
	open := func(t *testing.T, ctx context.Context) string {
		t.Helper()
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, "spec"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(root, "SUMMARY.md"), summary)
		writeTestFile(t, filepath.Join(root, "README.md"), "# Introduction\n\nWelcome.\n")
		writeTestFile(t, filepath.Join(root, "spec", "decisions.md"), chapter)
		address := startBrowserPreview(t, root, true)
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(1280, 800),
			chromedp.Navigate(address+"/spec/decisions.html"),
			chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' &&
				!!document.querySelector('#main-content > [data-reader-chapter] ~ h1 > .mdpress-title-trigger')`),
		); err != nil {
			t.Fatalf("open the chapter: %v", err)
		}
		return root
	}
	clickTitle := func(t *testing.T, ctx context.Context) {
		t.Helper()
		type point struct{ X, Y float64 }
		at, err := chromedp.Run(ctx, chromedp.Evaluate[point](`(() => {
			const h = document.querySelector('`+title+`');
			const text = [...h.childNodes].find(node => node.nodeType === Node.TEXT_NODE && node.data.includes('Product'));
			const range = document.createRange();
			range.setStart(text, text.data.indexOf('Product'));
			range.setEnd(text, text.data.indexOf('Product') + 3);
			const box = range.getBoundingClientRect();
			return {x: (box.left + box.right) / 2, y: (box.top + box.bottom) / 2};
		})()`))
		if err != nil {
			t.Fatalf("locate the title: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(at.X, at.Y),
			chromedp.Poll[chromedp.Void](`document.activeElement?.matches('.mdpress-title-field') &&
				getSelection().toString() === '2.1 Product decisions'`, chromedp.WithPollingTimeout(3*time.Second)),
		); err != nil {
			t.Fatalf("start editing the title: %v", err)
		}
	}

	t.Run("Escape keeps the title", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		root := open(t, ctx)
		clickTitle(t, ctx)
		if err := chromedp.Do(ctx,
			browsertest.Keys("Draft"),
			browsertest.Keys(kb.Escape),
			chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-title-field') &&
				document.querySelector('`+title+`').textContent.includes('2.1 Product decisions')`),
		); err != nil {
			t.Fatalf("cancel the title edit: %v", err)
		}
		if got := readProjectFile(t, root, "SUMMARY.md"); got != summary {
			t.Errorf("Escape changed SUMMARY.md: %q", got)
		}
	})

	t.Run("a concurrent rename keeps the draft", func(t *testing.T) {
		ctx, cancel := chromedp.NewContext(browser)
		defer cancel()
		root := open(t, ctx)
		clickTitle(t, ctx)
		if err := chromedp.Do(ctx, browsertest.Keys("Unpublished"),
			chromedp.Evaluate[chromedp.Void](`document.addEventListener('editor-preview-reload', () => { window.titleReload = true; })`)); err != nil {
			t.Fatal(err)
		}
		const other = "An external title"
		fromDisk := strings.Replace(summary, "2.1 Product decisions", other, 1)
		writeTestFile(t, filepath.Join(root, "SUMMARY.md"), fromDisk)
		if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`window.titleReload || document.querySelector('`+title+`').textContent.includes('An external title')`,
			chromedp.WithPollingTimeout(10*time.Second)), browsertest.Keys(kb.Enter),
			chromedp.Poll[chromedp.Void](`document.querySelector('.mdpress-unsaved textarea')?.value === 'Unpublished' &&
				document.querySelector('.mdpress-unsaved').textContent.includes('changed on disk') &&
				document.querySelector('`+title+`').textContent.includes('An external title')`, chromedp.WithPollingTimeout(8*time.Second)),
		); err != nil {
			t.Fatalf("a conflict should show the current title and a copyable draft: %v", err)
		}
		if got := readProjectFile(t, root, "SUMMARY.md"); got != fromDisk {
			t.Fatalf("overwrote the external title: %q", got)
		}
		if got := readProjectFile(t, root, "spec/decisions.md"); got != chapter {
			t.Fatalf("changed the chapter on conflict: %q", got)
		}
	})

	t.Run("compose a new title and press Return", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		root := open(t, ctx)
		clickTitle(t, ctx)
		if err := chromedp.Do(ctx,
			chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				if _, err := cdp.Call(ctx, target, input.ImeSetComposition, input.ImeSetCompositionParams{
					Text: "chanpin", SelectionStart: 7, SelectionEnd: 7,
				}); err != nil {
					return err
				}
				_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: "2.1 产品决定"})
				return err
			}),
			browsertest.Keys(kb.Enter),
		); err != nil {
			t.Fatalf("save the new title: %v", err)
		}
		want := strings.Replace(summary, "2.1 Product decisions", "2.1 产品决定", 1)
		for deadline := time.Now().Add(6 * time.Second); readProjectFile(t, root, "SUMMARY.md") != want && time.Now().Before(deadline); {
			time.Sleep(25 * time.Millisecond)
		}
		// A new chapter list reloads the page; it then shows the new title
		// in the page and in the sidebar.
		shown := false
		for deadline := time.Now().Add(10 * time.Second); !shown && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			// The page may be reloading; an evaluation then fails and is retried.
			shown, _ = chromedp.Run(ctx, chromedp.Evaluate[bool](`document.querySelector('`+title+`')?.textContent.includes('2.1 产品决定') &&
				[...document.querySelectorAll('.sidebar-nav a')].some(a => a.textContent.includes('2.1 产品决定'))`))
		}
		if !shown {
			t.Fatal("the rebuilt page does not show the new title")
		}
		if got, want := readProjectFile(t, root, "SUMMARY.md"), strings.Replace(summary, "2.1 Product decisions", "2.1 产品决定", 1); got != want {
			t.Errorf("SUMMARY.md = %q, want %q", got, want)
		}
		if got, want := readProjectFile(t, root, "spec/decisions.md"), strings.Replace(chapter, "2.1 Product decisions", "2.1 产品决定", 1); got != want {
			t.Errorf("chapter = %q, want %q", got, want)
		}
	})
}
