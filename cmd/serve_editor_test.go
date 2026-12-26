package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/yeasy/mdpress/internal/browsertest"
)

func TestQuickstartBlankBrowser(t *testing.T) {
	restoreGlobalFlags(t)
	root := filepath.Join(t.TempDir(), "New book")
	rootCmd.SetArgs([]string{"quickstart", root, "--blank"})
	var err error
	output := captureStdout(t, func() { err = rootCmd.Execute() })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, shellQuote(os.Args[0])+" serve --edit --open "+shellQuote(root)) {
		t.Errorf("blank book has no usable preview instructions: %s", output)
	}
	address := startBrowserPreview(t, root, true)
	browser := newServeBrowser(t)
	ctx, cancel := context.WithTimeout(browser, 60*time.Second)
	defer cancel()
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(320, 640),
		chromedp.Navigate(address),
		chromedp.WaitReady(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const title = document.querySelector('.chapter-location');
			if (title.offsetWidth < 36 || document.documentElement.scrollWidth > innerWidth) throw Error("chapter menu squeezed out");
			if (document.getElementById('main-content').offsetWidth < innerWidth - 1) throw Error("blank chapter collapsed");
			if (document.querySelector('.page-nav').offsetHeight) throw Error("empty navigation visible");
			if (!document.querySelector('.mdpress-start-writing')) throw Error("no entry point in blank chapter");
		})()`),
		chromedp.Click(chromedp.CSS(".mdpress-start-writing")),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-chapter-source-input:read-write')`),
		browsertest.Keys("First paragraph."),
		chromedp.Click(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Poll[chromedp.Void](`document.querySelector('p[data-mdpress-inline]')?.textContent === 'First paragraph.' &&
			!document.querySelector('.mdpress-start-writing')`),
	); err != nil {
		late, stop := context.WithTimeout(browser, 5*time.Second)
		defer stop()
		state, _ := chromedp.Run(late, chromedp.Evaluate[string](`JSON.stringify([document.readyState, document.activeElement.outerHTML.slice(0, 160),
			document.querySelector('.mdpress-chapter-source-input')?.value, document.querySelector('#main-content')?.innerText.slice(0, 200)])`))
		t.Fatalf("%v %s", err, state)
	}
	if got, err := os.ReadFile(filepath.Join(root, "chapter.md")); err != nil || strings.TrimSpace(string(got)) != "# Chapter 1\n\nFirst paragraph." {
		t.Fatalf("first paragraph written incorrectly: %q, %v", got, err)
	}
}

func TestServeSourceLineNumbers(t *testing.T) {
	root := t.TempDir()
	long := "这一行很长，混排 Latin words 和数字 12345，也有 `inline_code_that_does_not_break` 与“引号”，窗口变窄时会折成好几行，行号仍然只算一行。"
	source := "# 行号\n\n" + strings.Repeat(long+"\n\n- 短行\n\n\tindented\n\n", 30) + "结尾。\n"
	writeTestFile(t, filepath.Join(root, "book.yaml"), "book:\n  title: 行号\n  language: zh-CN\nchapters:\n  - title: 行号\n    file: chapter.md\n")
	writeTestFile(t, filepath.Join(root, "chapter.md"), source)
	address := startBrowserPreview(t, root, true)
	ctx, cancel := context.WithTimeout(newServeBrowser(t), 60*time.Second)
	defer cancel()
	open := []chromedp.Action[chromedp.Void]{
		chromedp.WaitReady(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Evaluate[chromedp.Void](`if (document.querySelector('.mdpress-lines-toggle').getClientRects().length) throw Error('line numbers offered outside the source')`),
		chromedp.Click(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Poll[chromedp.Void](`document.querySelector('.mdpress-chapter-source-input')?.value.length > 0`),
	}
	toggle := chromedp.Click(chromedp.CSS(".mdpress-lines-toggle"))
	// Every row must wrap as the field wraps it, or the numbers drift.
	aligned := chromedp.Poll[chromedp.Void](`(() => {
		const input = document.querySelector('.mdpress-chapter-source-input'), rows = document.querySelector('.mdpress-source-lines');
		return rows.children.length === input.value.split('\n').length && rows.children.length > 100 &&
			Math.abs(rows.scrollHeight - input.scrollHeight) <= 1 && Math.abs(rows.scrollTop - input.scrollTop) <= 1 &&
			[...rows.children].every((row, i) => row.textContent === (input.value.split('\n')[i] || '\u200b')) &&
			getComputedStyle(rows.firstChild, '::before').visibility === 'visible' && document.documentElement.scrollWidth <= innerWidth;
	})()`, chromedp.WithPollingTimeout(5*time.Second))
	steps := append([]chromedp.Action[chromedp.Void]{
		chromedp.EmulateViewport(1280, 800), chromedp.Navigate(address),
	}, open...)
	steps = append(steps,
		chromedp.Evaluate[chromedp.Void](`if (document.querySelector('.mdpress-source-lines').getClientRects().length) throw Error('line numbers are on by default')`),
		toggle, aligned,
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-chapter-source-input')`),
	)
	for _, width := range []int64{390, 611, 820, 1440} {
		steps = append(steps, chromedp.EmulateViewport(width, 700), aligned)
	}
	steps = append(steps,
		chromedp.Evaluate[chromedp.Void](`(() => {
			const input = document.querySelector('.mdpress-chapter-source-input'), at = Math.floor(input.value.length / 2);
			input.scrollTop = input.scrollHeight / 3;
			input.setSelectionRange(at, at + 40);
		})()`),
		aligned,
		browsertest.Keys("新"), browsertest.Keys(kb.Enter), browsertest.Keys(kb.Enter), browsertest.Keys("行"),
		aligned,
		browsertest.Keys(kb.Backspace), browsertest.Keys(kb.Backspace), browsertest.Keys(kb.Backspace),
		aligned,
		// The choice holds for the next visit.
		chromedp.Click(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-chapter-source') && !document.querySelector('.mdpress-lines-toggle').getClientRects().length`),
		chromedp.Navigate(address),
	)
	steps = append(steps, open...)
	steps = append(steps, aligned, toggle,
		chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-source-lines').getClientRects().length &&
			document.querySelector('.mdpress-lines-toggle').getAttribute('aria-pressed') === 'false'`),
	)
	for i, step := range steps {
		if err := chromedp.Do(ctx, step); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
}

func TestServeEditorRequiresLocalPreview(t *testing.T) {
	t.Run("network binding", func(t *testing.T) {
		err := executeServe(context.Background(), t.TempDir(), serveOptions{Host: "0.0.0.0", Edit: true})
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Fatalf("expected local bind error, got %v", err)
		}
	})
	t.Run("remote book", func(t *testing.T) {
		err := executeServe(context.Background(), "https://github.com/yeasy/mdPress", serveOptions{Host: "127.0.0.1", Edit: true})
		if err == nil || !strings.Contains(err.Error(), "local book directory") {
			t.Fatalf("expected local source error, got %v", err)
		}
	})
}

const cleanEditorClose = "window.dispatchEvent(new Event('beforeunload', {cancelable:true}))"

func TestServeWarnsOnlyForUnsavedInput(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "book.yaml"), "book: {title: Drafts}\nchapters: [entry.markdown]\n")
	file := filepath.Join(root, "entry.markdown")
	writeTestFile(t, file, "# Drafts\n\nSome text.\n")
	address := startBrowserPreview(t, root, true)
	ctx, cancel := context.WithTimeout(newServeBrowser(t), 30*time.Second)
	defer cancel()

	// Dispatch the same cancelable event for a clean tab, a keystroke before
	// the first autosave and a write confirmed by the server.
	if err := chromedp.Do(ctx,
		chromedp.Navigate(address),
		chromedp.WaitReady(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Click(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Poll[chromedp.Void]("document.activeElement.matches('.mdpress-chapter-source-input:read-write')"),
		chromedp.Evaluate[chromedp.Void]("if (!"+cleanEditorClose+") throw Error('unmodified chapter blocked close')"),
		browsertest.Keys("Keystroke"),
		chromedp.Evaluate[chromedp.Void]("if ("+cleanEditorClose+") throw Error('unsaved chapter allowed close')"),
		chromedp.Poll[chromedp.Void](cleanEditorClose),
	); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(file); err != nil || !strings.Contains(string(got), "Keystroke") {
		t.Fatalf("chapter must be on disk before the warning clears: %q, %v", got, err)
	}
}

func TestServeUndoAfterPassageAutosave(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "book.yaml"), "book: {title: Undo}\nchapters: [entry.md]\n")
	file := filepath.Join(root, "entry.md")
	writeTestFile(t, file, "# Undo\n\nSome text.\n")
	address := startBrowserPreview(t, root, true)
	ctx, cancel := context.WithTimeout(newServeBrowser(t), 30*time.Second)
	defer cancel()
	modifier := chromedp.ModifierCtrl
	if runtime.GOOS == "darwin" {
		modifier = chromedp.ModifierMeta
	}
	const paragraph = "p[data-mdpress-inline]"
	if err := chromedp.Do(ctx, chromedp.Navigate(address), chromedp.WaitVisible(chromedp.CSS(paragraph))); err != nil {
		t.Fatal(err)
	}
	// A canceled close snapshots the draft immediately. Exercise the same
	// recovery copy as the draft timer without racing the next autosave.
	const recovery = "Object.keys(sessionStorage).find(k=>k.startsWith('mdpress:edit-recovery:'))"
	if err := chromedp.Do(ctx,
		linkTextPoint(t, ctx, paragraph, 4).click(1, 0),
		chromedp.Poll[chromedp.Void]("document.activeElement.matches('.cm-content')"),
		browsertest.Keys("Hello"),
		chromedp.Poll[chromedp.Void](cleanEditorClose),
		browsertest.Keys("Other"),
		chromedp.Evaluate[chromedp.Void]("if ("+cleanEditorClose+" || !"+recovery+") throw Error('missing passage recovery draft')"),
		browsertest.Keys("z", modifier),
		chromedp.Poll[chromedp.Void]("document.activeElement.textContent.includes('Hello') && !document.activeElement.textContent.includes('Other')"),
		chromedp.Evaluate[chromedp.Void]("if (!"+cleanEditorClose+" || "+recovery+") throw Error('undo retained a stale passage draft')"),
	); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(file); err != nil || !strings.Contains(string(got), "Hello") || strings.Contains(string(got), "Other") {
		t.Fatalf("undo changed the saved passage: %q, %v", got, err)
	}
}
