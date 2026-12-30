package cmd

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/yeasy/mdpress/internal/browsertest"
	"github.com/yeasy/mdpress/internal/pdf"
)

func newServeBrowser(t *testing.T) context.Context {
	t.Helper()
	if testing.Short() {
		t.Skip("browser test skipped in short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chrome/Chromium unavailable: %v", err)
	}
	opts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	if executable := os.Getenv("MDPRESS_CHROME_PATH"); executable != "" {
		opts = append(opts, chromedp.ExecPath(executable))
	} else if executable := os.Getenv("CHROME_BIN"); executable != "" {
		opts = append(opts, chromedp.ExecPath(executable))
	}
	opts = append(opts, chromedp.Flag("disable-component-update", true))
	allocator, closeAllocator := chromedp.NewExecAllocator(t.Context(), opts...)
	t.Cleanup(closeAllocator)
	browser, closeBrowser := chromedp.NewContext(allocator)
	t.Cleanup(closeBrowser)
	if err := chromedp.Do(browser); err != nil {
		t.Skipf("Chrome/Chromium failed to start: %v", err)
	}
	return browser
}

// The preview reads the file under the same lock as autosave. Opening the
// file directly during replacement can prevent the rename on Windows.
func pollSavedMarkdown(page, want string, exact bool, timeout time.Duration) chromedp.Action[chromedp.Void] {
	return chromedp.PollFunction[chromedp.Void](`async (page, want, exact) => {
		const response = await fetch('/__mdpress_edit?page=' + encodeURIComponent(page), {
			headers: {'X-Mdpress-Editor': '1'}, cache: 'no-store',
		});
		if (!response.ok) throw new Error('Could not read the chapter: HTTP ' + response.status);
		const {text} = await response.json();
		return exact ? text === want : text.includes(want);
	}`, chromedp.WithPollingArgs(page, want, exact), chromedp.WithPollingInterval(25*time.Millisecond),
		chromedp.WithPollingTimeout(timeout))
}

func TestTypingAcrossFocusChange(t *testing.T) {
	ctx := newServeBrowser(t)
	// The preview consumes the opening key before the editor takes focus.
	// Only subsequent keystrokes should reach the new field.
	setup := chromedp.Evaluate[chromedp.Void](`(() => {
		document.body.innerHTML = '<input><textarea></textarea>';
		const opener = document.querySelector('input');
		opener.onkeydown = e => {
			e.preventDefault();
			queueMicrotask(() => document.querySelector('textarea').focus());
		};
		opener.focus();
	})()`)
	const rest = "B.中"
	for _, first := range []string{"a", kb.Enter} {
		if err := chromedp.Do(ctx, setup, browsertest.Keys(first+rest)); err != nil {
			t.Fatal(err)
		}
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('textarea').value`))
		if err != nil {
			t.Fatal(err)
		}
		if got != rest {
			t.Fatalf("after consuming %q, new editor received %q, want %q", first, got, rest)
		}
	}
}

func TestServeInlineEditingBrowser(t *testing.T) {
	browser := newServeBrowser(t)
	// These cases deliberately reload a draft or leave a conflict open
	// before navigating the same tab to the next fixture.
	dialogs := chromedp.Events(browser, page.JavascriptDialogOpening)
	go func() {
		for dialog, err := range dialogs {
			if err != nil {
				return
			}
			if dialog.Type == page.DialogTypeBeforeunload {
				if _, err := chromedp.Call(browser, page.HandleJavaScriptDialog, page.HandleJavaScriptDialogParams{Accept: true}); err != nil && browser.Err() == nil {
					t.Errorf("confirm leaving the draft: %v", err)
				}
			}
		}
	}()

	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	source := filepath.Join(root, "chapter.md")
	const before = "Please **keep** this intact."
	const after = "Please do **keep** this intact."
	const middleText = "The next paragraph stays put."
	const followingText = "The following paragraph stays visible."
	original := "# Chapter\n\n" + strings.Repeat("A preceding paragraph.\n\n", 54) +
		"## Passage\n\n" + before + "\n\n" + middleText + "\n\n" + followingText + "\n\n" +
		strings.Repeat("Another paragraph.\n\n", 34)
	writeTestFile(t, source, original)
	writeTestFile(t, filepath.Join(root, "intro.md"), "# Introduction\n\nWelcome to the book.\n")
	writeTestFile(t, filepath.Join(root, "book.yaml"), "book:\n  title: Preview\nchapters:\n  - title: Introduction\n    file: intro.md\n  - title: Chapter\n    file: chapter.md\n")

	const sidebarChapter = `.sidebar-nav a[data-file="chapter.html"]`
	const passage = `#main-content #passage + p`
	openChapter := func(ctx context.Context, address string, mobile bool) error {
		viewport := chromedp.EmulateViewport(1280, 800)
		openLink := chromedp.Click(chromedp.CSS(sidebarChapter))
		if mobile {
			viewport = chromedp.EmulateViewport(390, 844, chromedp.EmulateMobile, chromedp.EmulateTouch, chromedp.EmulatePortrait)
			openLink = chromedp.Tap(chromedp.CSS(".page-nav a.next"))
		}
		return chromedp.Do(ctx,
			viewport,
			chromedp.Navigate(address),
			openLink,
			chromedp.Poll[chromedp.Void](`location.pathname === '/chapter.html' && document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' &&
				!document.querySelector('.page-rest')`), // The end of a chapter comes in after its first frame.
		)
	}

	type textPoint struct{ X, Y, Top, Bottom, ScrollY float64 }
	locateText := func(ctx context.Context, selector string, offset int) (textPoint, error) {
		return chromedp.Run(ctx, chromedp.Evaluate[textPoint](fmt.Sprintf(`(() => {
			const paragraph = document.querySelector(%q);
			paragraph.scrollIntoView({block:'center', behavior:'instant'});
			const range = document.createRange();
			range.setStart(paragraph.firstChild, %d);
			range.setEnd(paragraph.firstChild, %d);
			const letter = range.getBoundingClientRect();
			return {x: letter.right - 0.5, y: (letter.top + letter.bottom) / 2, top: paragraph.getBoundingClientRect().top, scrollY};
		})()`, selector, offset-1, offset)))
	}

	waitForSource := func(t *testing.T, ctx context.Context, want string) {
		t.Helper()
		if err := chromedp.Do(ctx, pollSavedMarkdown("chapter.html", want, true, 6*time.Second)); err != nil {
			// Say what was saved and what the editor holds, from where they part.
			saved, _ := os.ReadFile(source)
			from := 0
			for from < len(saved) && from < len(want) && saved[from] == want[from] {
				from++
			}
			from = max(0, from-40)
			clip := func(text string) string { return text[from:min(len(text), from+160)] }
			page, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify({
				editor: document.querySelector('.mdpress-inline-edit .cm-content')?.textContent ?? null,
				status: [...document.querySelectorAll('.mdpress-inline-tools [role="status"]')].map(el => el.textContent),
				unsaved: document.querySelector('.mdpress-unsaved textarea')?.value ?? null,
				focus: document.activeElement?.className ?? null,
			})`))
			t.Fatalf("Markdown did not match after autosave: %v\nsaved: %q\nwant:  %q\npage:  %s",
				err, clip(string(saved)), clip(want), page)
		}
	}
	hasCaret := func(t *testing.T, ctx context.Context, selector string) {
		t.Helper()
		active, err := chromedp.Run(ctx, chromedp.Evaluate[bool](fmt.Sprintf(
			`document.activeElement.matches(%q)`, selector+" .cm-content",
		)))
		if err != nil {
			t.Fatalf("inspect active paragraph: %v", err)
		}
		if !active {
			t.Fatalf("editor lost its caret in %s", selector)
		}
	}

	editPassage := func(t *testing.T, mobile bool) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, mobile); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		point, err := locateText(ctx, passage, 6)
		if err != nil {
			t.Fatalf("locate passage text: %v", err)
		}
		openPassage := chromedp.MouseClickXY(point.X, point.Y)
		if mobile {
			if point.ScrollY < 1000 {
				t.Fatalf("target passage must be deep in the chapter, scrollY = %.1f", point.ScrollY)
			}
			openPassage = chromedp.TapXY(point.X, point.Y)
		}
		if err := chromedp.Do(ctx, openPassage,
			chromedp.Poll[chromedp.Void](`document.activeElement?.matches('.mdpress-inline-edit .cm-content')`),
		); err != nil {
			t.Fatalf("open in-place editor: %v", err)
		}
		if mobile {
			top, err := chromedp.Run(ctx, chromedp.Evaluate[float64](`new Promise(resolve => {
				requestAnimationFrame(() => requestAnimationFrame(() => {
					resolve(document.querySelector('#main-content #passage + p').getBoundingClientRect().top);
				}));
			})`, chromedp.EvalAwaitPromise))
			if err != nil {
				t.Fatalf("locate passage after the first tap: %v", err)
			}
			if math.Abs(top-point.Top) > 4 {
				t.Errorf("first tap moved the passage from %.1f to %.1f pixels", point.Top, top)
			}
		}
		if err := chromedp.Do(ctx, browsertest.Keys(" do")); err != nil {
			t.Fatalf("edit at clicked caret: %v", err)
		}
		if mobile {
			waitForSource(t, ctx, strings.Replace(original, before, after, 1))
			hasCaret(t, ctx, passage)
		} else {
			if err := chromedp.Do(ctx,
				browsertest.Keys(kb.Enter, chromedp.ModifierCtrl),
				chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-inline-edit') &&
					document.querySelector('#main-content #passage + p[data-mdpress-inline]')?.textContent === 'Please do keep this intact.' &&
					document.querySelector('#main-content #passage + p strong')?.textContent === 'keep'`),
			); err != nil {
				t.Fatalf("show the saved and formatted passage: %v", err)
			}
			waitForSource(t, ctx, strings.Replace(original, before, after, 1))
		}
		top, err := chromedp.Run(ctx, chromedp.Evaluate[float64](`document.querySelector('#main-content #passage + p').getBoundingClientRect().top`))
		if err != nil {
			t.Fatalf("locate saved passage: %v", err)
		}
		if math.Abs(top-point.Top) > 3 {
			t.Errorf("passage moved from %.1f to %.1f pixels after saving", point.Top, top)
		}
		if mobile {
			fits, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
				const icon = document.querySelector('.page-header .mdpress-source-toggle');
				const bounds = icon?.getBoundingClientRect();
				return Boolean(bounds && bounds.width > 0 && bounds.left >= 0 && bounds.right <= innerWidth + 1);
			})()`))
			if err != nil || !fits {
				t.Fatalf("source toggle is outside the mobile header: %v", err)
			}
		}
	}
	t.Run("edit and keep reading", func(t *testing.T) { editPassage(t, false) })
	t.Run("touch and keep reading", func(t *testing.T) { editPassage(t, true) })

	const sourceToggle = ".page-header .mdpress-source-toggle"
	const sourceInput = ".mdpress-chapter-source-input"
	openSource := func(t *testing.T, ctx context.Context, want string) {
		t.Helper()
		if err := chromedp.Do(ctx,
			chromedp.Poll[chromedp.Void](`Boolean(document.querySelector('.page-header .mdpress-source-toggle[aria-label="Edit Markdown source"][aria-pressed="false"]')) &&
				!document.querySelector('#main-content .mdpress-edit-chapter')`),
			chromedp.Click(chromedp.CSS(sourceToggle)),
			chromedp.PollFunction[chromedp.Void](`(want) => {
				const input = document.querySelector('#main-content.mdpress-source-mode .mdpress-chapter-source .mdpress-chapter-source-input');
				const preview = document.querySelector('#main-content #passage + p');
				return input?.value === want && !input.readOnly && document.activeElement === input &&
					!preview?.getClientRects().length && Boolean(document.querySelector(
						'.page-header .mdpress-source-toggle[aria-pressed="true"][aria-label="Return to preview"]'
					));
			}`, chromedp.WithPollingArgs(want), chromedp.WithPollingTimeout(6*time.Second)),
		); err != nil {
			t.Fatalf("open editable chapter Markdown from the header: %v", err)
		}
	}
	moveToEndOfSource := chromedp.Evaluate[chromedp.Void](`(() => {
		const input = document.querySelector('.mdpress-chapter-source-input');
		input.setSelectionRange(input.value.length, input.value.length);
	})()`)

	t.Run("chapter source mode autosaves and keeps the reading position", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		point, err := locateText(ctx, passage, 6)
		if err != nil || point.ScrollY < 1000 {
			t.Fatalf("locate a reading position deep in the chapter: %+v, %v", point, err)
		}
		// The source opens on the passage being read, not at its top, and
		// leaving it untouched returns to the very same place.
		openSource(t, ctx, original)
		if err := chromedp.Do(ctx,
			chromedp.Poll[chromedp.Void](`(() => {
				const input = document.querySelector('.mdpress-chapter-source-input');
				return input.scrollTop > 0 && input.selectionStart > 0 && input.selectionStart === input.selectionEnd &&
					input.value[input.selectionStart - 1] === '\n';
			})()`, chromedp.WithPollingTimeout(3*time.Second)),
			chromedp.Evaluate[chromedp.Void](`document.querySelector('.page-header .mdpress-source-toggle').click()`),
			chromedp.PollFunction[chromedp.Void](`(top) => {
				const paragraph = document.querySelector('#main-content #passage + p');
				return !document.querySelector('.mdpress-chapter-source') && paragraph &&
					Math.abs(paragraph.getBoundingClientRect().top-top) <= 1;
			}`, chromedp.WithPollingArgs(point.Top), chromedp.WithPollingTimeout(6*time.Second)),
		); err != nil {
			t.Fatalf("open the source on the passage being read and come back to it: %v", err)
		}
		openSource(t, ctx, original)
		if err := chromedp.Do(ctx, moveToEndOfSource,
			browsertest.Keys(kb.Enter),
			browsertest.Keys("First source edit."),
		); err != nil {
			t.Fatalf("type in the complete chapter source: %v", err)
		}
		firstDraft := original + "\nFirst source edit."
		waitForSource(t, ctx, firstDraft)
		if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`
			document.activeElement?.matches('#main-content.mdpress-source-mode .mdpress-chapter-source-input') &&
			document.querySelector('.mdpress-source-toggle').getAttribute('aria-pressed') === 'true' &&
			!document.querySelector('.mdpress-chapter-source-status')?.getClientRects().length &&
			!document.querySelector('#mdpress-serve-status')?.getClientRects().length
		`, chromedp.WithPollingTimeout(6*time.Second))); err != nil {
			t.Fatalf("autosave must leave the source editor active and quiet: %v", err)
		}

		// Type and select the preview toggle in one task to test an immediate
		// exit, before the normal pause-based autosave can write the draft.
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
			const input = document.querySelector('.mdpress-chapter-source-input');
			input.setRangeText(' More source text.', input.value.length, input.value.length, 'end');
			input.dispatchEvent(new InputEvent('input', {bubbles: true, inputType: 'insertText'}));
			document.querySelector('.page-header .mdpress-source-toggle').click();
		})()`)); err != nil {
			t.Fatalf("edit again and immediately return to preview: %v", err)
		}
		waitForSource(t, ctx, firstDraft+" More source text.")
		// The preview comes back on the words just edited.
		if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`(() => {
			const toggle = document.querySelector('.page-header .mdpress-source-toggle');
			const edited = [...document.querySelectorAll('#main-content p')].find(p => p.textContent === 'First source edit. More source text.');
			const box = edited?.getBoundingClientRect();
			return !document.querySelector('#main-content.mdpress-source-mode') &&
				!document.querySelector('.mdpress-chapter-source') &&
				toggle?.getAttribute('aria-pressed') === 'false' &&
				toggle.getAttribute('aria-label') === 'Edit Markdown source' &&
				box && box.top >= 0 && box.bottom <= innerHeight;
		})()`, chromedp.WithPollingTimeout(6*time.Second))); err != nil {
			t.Fatalf("return to the edited passage with the latest Markdown rendered: %v", err)
		}
	})

	t.Run("chapter source conflict preserves both edits", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		openSource(t, ctx, original)
		external := strings.Replace(original, before, "An external revision.", 1)
		writeTestFile(t, source, external)
		if err := chromedp.Do(ctx, moveToEndOfSource,
			browsertest.Keys(kb.Enter),
			browsertest.Keys("An unsaved browser draft."),
			chromedp.Poll[chromedp.Void](`Boolean(
				document.querySelector('#main-content.mdpress-source-mode .mdpress-chapter-source .mdpress-editor-conflict')?.getClientRects().length
			)`, chromedp.WithPollingTimeout(6*time.Second)),
		); err != nil {
			t.Fatalf("show the conflicting source changes without switching away: %v", err)
		}
		value, err := chromedp.Run(ctx, chromedp.Value(chromedp.CSS(sourceInput)))
		if err != nil || value != original+"\nAn unsaved browser draft." {
			t.Fatalf("source editor lost the browser draft: %v", err)
		}
		waitForSource(t, ctx, external)
	})

	t.Run("type during consecutive paragraph saves", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 25*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatal(err)
		}
		click := func(selector string, offset int) {
			t.Helper()
			point, err := locateText(ctx, selector, offset)
			if err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Do(ctx, chromedp.MouseClickXY(point.X, point.Y)); err != nil {
				t.Fatal(err)
			}
		}
		click(passage, 6)
		if err := chromedp.Do(ctx,
			chromedp.Poll[chromedp.Void](`document.activeElement.matches('.cm-content')`),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const send = window.fetch;
				let held = false;
				window.saves = 0;
				window.fetch = async (...args) => {
					const save = args[1]?.method === 'PUT';
					if (save && !held) {
						held = true;
						await new Promise(resolve => { window.resumeWrite = resolve; });
					}
					const response = await send(...args);
					if (save) window.saves++;
					return response;
				};
			})()`), browsertest.Keys(" do"),
		); err != nil {
			t.Fatal(err)
		}
		click(passage+" + p", 3)
		if err := chromedp.Do(ctx, browsertest.Keys(" amended")); err != nil {
			t.Fatal(err)
		}
		click(passage+" + p + p", 3)
		// Keep an IME composition alive across both previous saves. Only
		// committed text belongs in the source, never its preedit spelling.
		if err := chromedp.Do(ctx, browsertest.Keys(" last"),
			chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				_, err := cdp.Call(ctx, target, input.ImeSetComposition, input.ImeSetCompositionParams{
					Text: "zhongwen", SelectionStart: 8, SelectionEnd: 8,
				})
				return err
			}),
			chromedp.Evaluate[chromedp.Void](`window.resumeWrite()`),
			// Both earlier paragraphs hand over as soon as they are saved,
			// without waiting for the book to be rebuilt.
			chromedp.Poll[chromedp.Void](`window.saves >= 2 && !document.querySelector('.mdpress-inline-edit:not([inert])')`, chromedp.WithPollingTimeout(6*time.Second)),
			// A failed build, such as one that met the file being replaced on
			// Windows, leaves the text being typed alone: its source is saved.
			chromedp.Evaluate[chromedp.Void](`document.dispatchEvent(new CustomEvent('editor-preview-reload', {detail:{type:'error', message:'busy'}}))`),
			chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: "中文"})
				return err
			}),
		); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(original, before, after, 1)
		want = strings.Replace(want, "The next paragraph", "The amended next paragraph", 1)
		want = strings.Replace(want, "The following paragraph", "The last中文 following paragraph", 1)
		waitForSource(t, ctx, want)
		hasCaret(t, ctx, passage+" + p + p")
	})

	holdRead := chromedp.Evaluate[chromedp.Void](`(() => {
		const send = window.fetch;
		window.fetch = async (...args) => {
			if (new URL(args[0], location.href).searchParams.has('block')) {
				window.fetch = send;
				await new Promise(resolve => { window.resumeRead = resolve; });
			}
			return send(...args);
		};
	})()`)
	for _, outcome := range []string{"saved", "conflict", "offline", "reload", "new editor"} {
		t.Run("leave chapter during an autosave/"+outcome, func(t *testing.T) {
			writeTestFile(t, source, original)
			ctx, cancel := context.WithTimeout(browser, 20*time.Second)
			defer cancel()
			if err := openChapter(ctx, startBrowserPreview(t, root, true), false); err != nil {
				t.Fatal(err)
			}
			point, err := locateText(ctx, passage, 6)
			if err != nil {
				t.Fatal(err)
			}
			if outcome == "reload" {
				// Reload before either the save response or the preview update arrives.
				if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`
					window.addEventListener('editor-preview-reload', e => e.stopPropagation(), true)`)); err != nil {
					t.Fatal(err)
				}
			}
			// The server has saved the first edit, but the browser has not yet
			// received the new revision when the author types more and leaves.
			if err := chromedp.Do(ctx,
				chromedp.MouseClickXY(point.X, point.Y),
				chromedp.Poll[chromedp.Void](`document.activeElement.matches('.cm-content')`),
				chromedp.Evaluate[chromedp.Void](`(() => {
					const send = window.fetch;
					window.fetch = async (...args) => {
						if (args[1]?.method !== 'PUT') return send(...args);
						window.fetch = send;
						const response = await send(...args);
						await new Promise((resolve, reject) => { window.resumeWrite = resolve; window.failWrite = reject; });
						return response;
					};
				})()`),
				browsertest.Keys(" do"),
				chromedp.Poll[chromedp.Void](`typeof window.resumeWrite === 'function'`),
				browsertest.Keys(" still"),
			); err != nil {
				t.Fatalf("type during an autosave: %v", err)
			}
			const latest = "Please do still **keep** this intact."
			want := strings.Replace(original, before, after, 1)
			if outcome == "reload" {
				if err := chromedp.Do(ctx, chromedp.Reload()); err != nil {
					t.Fatal(err)
				}
				openSource(t, ctx, want)
				if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`
					Object.defineProperty(navigator, 'clipboard', {value:{writeText: async text => window.copiedDraft = text}})`),
					chromedp.Click(chromedp.CSS(".mdpress-chapter-source .mdpress-editor-actions button")),
					chromedp.PollFunction[chromedp.Void](`text => window.copiedDraft === text`, chromedp.WithPollingArgs(latest)),
				); err != nil {
					t.Fatalf("recover the latest passage from the source editor after reload: %v", err)
				}
				return
			}
			if outcome == "new editor" {
				if err := chromedp.Do(ctx, browsertest.Keys("s", chromedp.ModifierCtrl)); err != nil {
					t.Fatal(err)
				}
			}
			if err := chromedp.Do(ctx,
				chromedp.Click(chromedp.CSS(`.sidebar-nav a[data-file="intro.html"]`)),
				chromedp.Poll[chromedp.Void](`location.pathname === '/intro.html' && !document.querySelector('.cm-content')`),
			); err != nil {
				t.Fatalf("leave with an edit still in flight: %v", err)
			}
			switch outcome {
			case "new editor":
				// Fail the previous chapter's explicit save while the next
				// chapter is still collecting input for its pending source read.
				point, err := locateText(ctx, "#main-content p[data-mdpress-inline]", 7)
				if err != nil {
					t.Fatal(err)
				}
				if err := chromedp.Do(ctx, holdRead, chromedp.MouseClickXY(point.X, point.Y),
					browsertest.Keys(" back"), chromedp.Evaluate[chromedp.Void](`window.failWrite(Error('offline'))`),
					chromedp.PollFunction[chromedp.Void](`text => document.activeElement.value === ' back' &&
						document.querySelector('.mdpress-unsaved textarea')?.value === text`,
						chromedp.WithPollingArgs(latest), chromedp.WithPollingTimeout(3*time.Second)),
					chromedp.Evaluate[chromedp.Void](`window.resumeRead()`),
					chromedp.Poll[chromedp.Void](`document.activeElement.matches('.cm-content') &&
						document.activeElement.textContent === 'Welcome back to the book.'`),
				); err != nil {
					t.Fatalf("keep typing in the new chapter after a late save failure: %v", err)
				}
				waitForSource(t, ctx, want)
				return
			case "saved":
				want = strings.Replace(original, before, latest, 1)
			case "conflict":
				want = strings.Replace(original, before, "Changed elsewhere.", 1)
				writeTestFile(t, source, want)
			case "offline":
				if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
					const send = window.fetch;
					window.fetch = (...args) => args[1]?.method === 'PUT' ? Promise.reject(Error('offline')) : send(...args);
				})()`)); err != nil {
					t.Fatal(err)
				}
			}
			if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.resumeWrite()`)); err != nil {
				t.Fatal(err)
			}
			if outcome != "saved" {
				draft := chromedp.PollFunction[chromedp.Void](`(text) =>
					document.querySelector('.mdpress-unsaved textarea')?.value === text`,
					chromedp.WithPollingArgs(latest), chromedp.WithPollingTimeout(4*time.Second))
				if err := chromedp.Do(ctx, draft, chromedp.Reload(), draft); err != nil {
					t.Fatalf("recover only the last edit after a failed save and reload: %v", err)
				}
			}
			waitForSource(t, ctx, want)
		})
	}

	keepEarlyInput := func(t *testing.T, replace, repeated bool) {
		chapter := original
		if repeated {
			chapter = strings.Replace(chapter, before, before+"\n\n"+before, 1)
		}
		writeTestFile(t, source, chapter)
		ctx, cancel := context.WithTimeout(browser, 20*time.Second)
		defer cancel()
		if err := openChapter(ctx, startBrowserPreview(t, root, true), false); err != nil {
			t.Fatal(err)
		}
		point, err := locateText(ctx, passage, 6)
		if err != nil {
			t.Fatal(err)
		}
		start := chromedp.MouseClickXY(point.X, point.Y)
		if replace {
			start = chromedp.Evaluate[chromedp.Void](`(() => {
				const text = document.querySelector('#passage + p strong').firstChild;
				getSelection().setBaseAndExtent(text, 0, text, text.length);
			})()`)
		}
		if err := chromedp.Do(ctx,
			holdRead, start, browsertest.Keys("draft"),
		); err != nil {
			t.Fatal(err)
		}
		external := strings.Replace(chapter, before, "Replaced externally.", 1)
		writeTestFile(t, source, external)
		const draft = `document.querySelector('.mdpress-unsaved textarea')?.value === 'draft'`
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.resumeRead()`),
			chromedp.Poll[chromedp.Void](draft), chromedp.Reload(), chromedp.Poll[chromedp.Void](draft),
		); err != nil {
			t.Fatalf("recover input across a stale source request and page reload: %v", err)
		}
		waitForSource(t, ctx, external)
	}
	t.Run("keep early input when the target changed on disk", func(t *testing.T) { keepEarlyInput(t, false, false) })
	t.Run("keep replacement text when the target changed on disk", func(t *testing.T) { keepEarlyInput(t, true, false) })
	t.Run("keep early input off a surviving copy of the target", func(t *testing.T) { keepEarlyInput(t, false, true) })

	// A generated section number is shown before the heading and is not in
	// the Markdown: the caret lands where the reader clicked in the written
	// title, and the number is never saved.
	t.Run("edit a numbered heading", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		type spot struct {
			Number           string
			NumberX, NumberY float64
			X, Y             float64
		}
		at, err := chromedp.Run(ctx, chromedp.Evaluate[spot](`(() => {
			const heading = document.querySelector('#main-content #passage');
			heading.scrollIntoView({block:'center', behavior:'instant'});
			const number = heading.querySelector(':scope > .heading-number');
			const box = number.getBoundingClientRect();
			const title = Array.from(heading.childNodes).find(node => node.nodeType === Node.TEXT_NODE && node.data.includes('Pas'));
			if (!title) throw new Error('heading is ' + heading.outerHTML);
			const range = document.createRange();
			range.setStart(title, title.data.indexOf('Pas') + 2);
			range.setEnd(title, title.data.indexOf('Pas') + 3);
			const letter = range.getBoundingClientRect();
			return {number: number.textContent.trim(), numberX: (box.left + box.right) / 2, numberY: (box.top + box.bottom) / 2,
				x: letter.right - 0.5, y: (letter.top + letter.bottom) / 2};
		})()`))
		if err != nil {
			t.Fatalf("locate the heading: %v", err)
		}
		if at.Number != "2.1" {
			t.Fatalf("the heading is numbered %q, want 2.1", at.Number)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(at.NumberX, at.NumberY),
			chromedp.Sleep(300*time.Millisecond),
		); err != nil {
			t.Fatal(err)
		}
		if open, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`!!document.querySelector('.mdpress-inline-edit')`)); err != nil || open {
			t.Fatalf("clicking the generated number opened an editor (%v, %v)", open, err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(at.X, at.Y),
			chromedp.Poll[chromedp.Void](`document.activeElement?.matches('#main-content #passage .cm-content')`),
			browsertest.Keys("X"),
		); err != nil {
			t.Fatalf("edit the heading: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, "## Passage", "## PasXsage", 1))
	})

	t.Run("autosave and move between paragraphs", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		point, err := locateText(ctx, passage, 6)
		if err != nil {
			t.Fatalf("locate initial paragraph: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(point.X, point.Y),
			chromedp.Poll[chromedp.Void](`document.activeElement?.matches('#main-content #passage + p .cm-content')`),
			browsertest.Keys(" do"),
		); err != nil {
			t.Fatalf("edit paragraph: %v", err)
		}

		waitForSource(t, ctx, strings.Replace(original, before, after, 1))
		hasCaret(t, ctx, passage)
		toolbarVisible, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`Boolean(
			document.querySelector('.mdpress-inline-tools')?.getClientRects().length
		)`))
		if err != nil {
			t.Fatalf("inspect inline editing controls: %v", err)
		}
		if toolbarVisible {
			t.Error("normal inline editing opened a visible toolbar")
		}
		if err := chromedp.Do(ctx, browsertest.Keys(" still")); err != nil {
			t.Fatalf("continue typing after autosave: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, before, "Please do still **keep** this intact.", 1))
		hasCaret(t, ctx, passage)

		const nextPassage = passage + " + p"
		if err := chromedp.Do(ctx, browsertest.Keys(" really")); err != nil {
			t.Fatalf("type before switching paragraphs: %v", err)
		}
		next, err := locateText(ctx, nextPassage, 3)
		if err != nil {
			t.Fatalf("locate next paragraph: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(next.X, next.Y),
			chromedp.Poll[chromedp.Void](`document.activeElement?.matches('#main-content #passage + p + p .cm-content')`,
				chromedp.WithPollingTimeout(6*time.Second)),
			browsertest.Keys(" amended"),
		); err != nil {
			state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](
				`JSON.stringify({active:document.activeElement?.className, tools:document.querySelector('.mdpress-inline-tools')?.textContent})`,
			))
			t.Fatalf("switch paragraphs while an edit needs saving: %v (%s)", err, state)
		}
		want := strings.Replace(original, before, "Please do still really **keep** this intact.", 1)
		want = strings.Replace(want, "The next paragraph", "The amended next paragraph", 1)
		waitForSource(t, ctx, want)
		hasCaret(t, ctx, nextPassage)

		external := strings.Replace(want, "Another paragraph.", "An external edit.", 1)
		writeTestFile(t, source, external)
		if err := chromedp.Do(ctx,
			browsertest.Keys(" local"),
			chromedp.Poll[chromedp.Void](`document.querySelector('.mdpress-inline-tools')?.textContent.includes('Copy draft')`),
		); err != nil {
			t.Fatalf("show the autosave conflict: %v", err)
		}
		draft, err := chromedp.Run(ctx, chromedp.Evaluate[string](
			`document.querySelector('#main-content #passage + p + p .cm-content')?.textContent`,
		))
		if err != nil || !strings.Contains(draft, "The amended local next paragraph") {
			t.Fatalf("expected the unsaved draft to remain in place, got %q: %v", draft, err)
		}
		waitForSource(t, ctx, external)
	})

	t.Run("replace a selection across paragraphs", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](`(() => {
				const first = document.querySelector('#main-content #passage + p');
				const second = first.nextElementSibling;
				first.scrollIntoView({block:'center', behavior:'instant'});
				const range = document.createRange();
				range.setStart(first.lastChild, ' this'.length);
				range.setEnd(second.firstChild, 'The next'.length);
				const selection = window.getSelection();
				selection.removeAllRanges();
				selection.addRange(range);
			})()`),
			browsertest.Keys(" joined"),
		); err != nil {
			t.Fatalf("replace a selection spanning two paragraphs with typed text: %v", err)
		}
		want := strings.Replace(original, before+"\n\n"+middleText, "Please **keep** this joined paragraph stays put.", 1)
		waitForSource(t, ctx, want)
	})

	// The heading's generated number and permalink are part of the selection.
	selectFromHeading := func(endText string) string {
		return fmt.Sprintf(`(() => {
			const heading = document.querySelector('#main-content #passage');
			heading.scrollIntoView({block:'center', behavior:'instant'});
			document.activeElement?.blur();
			let last = heading.nextElementSibling;
			while (!last.textContent.includes(%[1]q)) last = last.nextElementSibling;
			const text = [...last.childNodes].findLast(node => node.nodeType === Node.TEXT_NODE && node.data.includes(%[1]q));
			const range = document.createRange();
			range.setStart(heading, 0);
			range.setEnd(text, text.data.indexOf(%[1]q) + %[1]q.length);
			const selection = window.getSelection();
			selection.removeAllRanges();
			selection.addRange(range);
		})()`, endText)
	}
	t.Run("delete a selection from a heading across paragraphs", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](selectFromHeading("stays put.")),
			chromedp.Poll[chromedp.Void](`document.activeElement.matches('textarea.mdpress-selection-input')`,
				chromedp.WithPollingTimeout(3*time.Second)),
			browsertest.Keys(kb.Backspace),
		); err != nil {
			t.Fatalf("delete the heading and the paragraphs after it: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, "## Passage\n\n"+before+"\n\n"+middleText+"\n\n", "", 1))
	})
	t.Run("replace a selection from a heading into a paragraph", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](selectFromHeading(" this")),
			chromedp.Poll[chromedp.Void](`document.activeElement.matches('textarea.mdpress-selection-input')`,
				chromedp.WithPollingTimeout(3*time.Second)),
			browsertest.Keys("Keep it"),
		); err != nil {
			t.Fatalf("replace from the heading into the paragraph: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, "## Passage\n\n"+before, "Keep it intact.", 1))
	})

	t.Run("compose Chinese over a selection in a heading", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](`(() => {
				const heading = document.querySelector('#main-content #passage');
				heading.scrollIntoView({block:'center', behavior:'instant'});
				document.activeElement?.blur();
				const title = [...heading.childNodes].find(node => node.nodeType === Node.TEXT_NODE && node.data.includes('Passage'));
				const range = document.createRange();
				range.setStart(title, title.data.indexOf('Passage'));
				range.setEnd(title, title.data.indexOf('Passage') + 'Passage'.length);
				const selection = window.getSelection();
				selection.removeAllRanges();
				selection.addRange(range);
			})()`),
			// An input method composes only where the caret is editable, from its first key.
			chromedp.Poll[chromedp.Void](`document.activeElement.matches('textarea.mdpress-selection-input')`,
				chromedp.WithPollingTimeout(3*time.Second)),
			chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				if _, err := cdp.Call(ctx, target, input.ImeSetComposition, input.ImeSetCompositionParams{
					Text: "duan", SelectionStart: 4, SelectionEnd: 4,
				}); err != nil {
					return err
				}
				_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: "段落"})
				return err
			}),
		); err != nil {
			t.Fatalf("compose over the selected heading text: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, "## Passage", "## 段落", 1))
	})

	t.Run("type over a selection ending in a figure reference", func(t *testing.T) {
		// The table is in the chapter before, as books refer back to it.
		const figures = "# Chapter\n\n再看表 1-1。评审时要看。\n"
		writeTestFile(t, source, figures)
		intro := filepath.Join(root, "intro.md")
		writeTestFile(t, intro, "# Introduction\n\n*表1-1 示例数据*\n\n| A | B |\n|---|---|\n| 1 | 2 |\n")
		t.Cleanup(func() { writeTestFile(t, intro, "# Introduction\n\nWelcome to the book.\n") })
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](`(() => {
				const link = document.querySelector('#main-content a.figure-ref');
				const before = link.previousSibling;
				link.scrollIntoView({block:'center', behavior:'instant'});
				// Chrome focuses a link the pointer presses, as when Shift-click
				// extends the selection onto it.
				link.focus();
				const range = document.createRange();
				range.setStart(before, before.data.indexOf('看'));
				range.setEnd(link.firstChild, link.firstChild.data.length);
				const selection = window.getSelection();
				selection.removeAllRanges();
				selection.addRange(range);
			})()`),
			chromedp.Poll[chromedp.Void](`document.activeElement.matches('textarea.mdpress-selection-input')`,
				chromedp.WithPollingTimeout(3*time.Second)),
			chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				for _, preedit := range []string{"d", "du"} {
					if _, err := cdp.Call(ctx, target, input.ImeSetComposition, input.ImeSetCompositionParams{
						Text: preedit, SelectionStart: int64(len(preedit)), SelectionEnd: int64(len(preedit)),
					}); err != nil {
						return err
					}
				}
				_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: "读"})
				return err
			}),
		); err != nil {
			t.Fatalf("type over the selection: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(figures, "再看表 1-1。", "再读。", 1))
	})

	// Select from where one rendered text starts to where another ends.
	selectBetween := func(start, end string) string {
		return fmt.Sprintf(`(() => {
			const article = document.querySelector('#main-content');
			const find = text => {
				const walker = document.createTreeWalker(article, NodeFilter.SHOW_TEXT);
				for (let node = walker.nextNode(); node; node = walker.nextNode()) {
					if (node.data.includes(text)) return node;
				}
				throw new Error('no text ' + text);
			};
			const first = find(%[1]q), last = find(%[2]q);
			first.parentElement.scrollIntoView({block:'center', behavior:'instant'});
			document.activeElement?.blur();
			const range = document.createRange();
			range.setStart(first, first.data.indexOf(%[1]q));
			range.setEnd(last, last.data.indexOf(%[2]q) + %[2]q.length);
			const selection = window.getSelection();
			selection.removeAllRanges();
			selection.addRange(range);
		})()`, start, end)
	}
	const lists = "# Chapter\n\nIntro paragraph here.\n\n- first item\n- second item\n- third item\n\n" +
		"Before quote.\n\n> Quoted one.\n> Still quoted.\n\nAfter all.\n"
	for _, across := range []struct {
		name, start, end string
		keys, want       string
	}{
		{"type over a selection from a paragraph into a list", " here.", "second ", "X",
			strings.Replace(lists, "Intro paragraph here.\n\n- first item\n- second item", "Intro paragraphXitem", 1)},
		{"delete a selection from a list item through a paragraph", "second item", "Before quote.", kb.Backspace,
			strings.Replace(lists, "\n- second item\n- third item\n\nBefore quote.", "", 1)},
		{"type over a selection from a paragraph into a quote", "quote.", "Quoted ", "Y",
			strings.Replace(lists, "Before quote.\n\n> Quoted one.", "Before Yone.", 1)},
		{"delete a selection from a quote into a paragraph", "Quoted one.", "After ", kb.Backspace,
			strings.Replace(lists, "> Quoted one.\n> Still quoted.\n\nAfter all.", "all.", 1)},
	} {
		t.Run(across.name, func(t *testing.T) {
			writeTestFile(t, source, lists)
			address := startBrowserPreview(t, root, true)
			ctx, cancel := context.WithTimeout(browser, 30*time.Second)
			defer cancel()
			if err := openChapter(ctx, address, false); err != nil {
				t.Fatalf("open chapter: %v", err)
			}
			if err := chromedp.Do(ctx,
				chromedp.Evaluate[chromedp.Void](selectBetween(across.start, across.end)),
				chromedp.Poll[chromedp.Void](`document.activeElement.matches('textarea.mdpress-selection-input')`,
					chromedp.WithPollingTimeout(3*time.Second)),
				browsertest.Keys(across.keys),
			); err != nil {
				t.Fatalf("replace the selection: %v", err)
			}
			waitForSource(t, ctx, across.want)
		})
	}

	// Chromium on macOS runs an editing shortcut only when the key names its command.
	cutKey := chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		modifier, commands := chromedp.ModifierCtrl, []string(nil)
		if runtime.GOOS == "darwin" {
			modifier, commands = chromedp.ModifierMeta, []string{"cut"}
		}
		for _, kind := range []input.DispatchKeyEventType{input.DispatchKeyEventTypeRawKeyDown, input.DispatchKeyEventTypeKeyUp} {
			event := input.DispatchKeyEventParams{Type: kind, Key: "x", Code: "KeyX", WindowsVirtualKeyCode: 88,
				Modifiers: int64(modifier)}
			if kind == input.DispatchKeyEventTypeRawKeyDown {
				event.Commands = commands
			}
			if _, err := cdp.Call(ctx, target, input.DispatchKeyEvent, event); err != nil {
				return err
			}
		}
		return nil
	})
	const recordCut = `(() => {
		const setData = DataTransfer.prototype.setData;
		DataTransfer.prototype.setData = function(type, value) {
			if (type === 'text/plain') window.cutText = value;
			return setData.call(this, type, value);
		};
	})()`
	t.Run("cut a selection from the reading text", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](recordCut),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const text = document.querySelector('#main-content #passage + p').lastChild;
				text.parentElement.scrollIntoView({block:'center', behavior:'instant'});
				document.activeElement?.blur();
				const range = document.createRange();
				range.setStart(text, ' this '.length);
				range.setEnd(text, ' this intact'.length);
				const selection = window.getSelection();
				selection.removeAllRanges();
				selection.addRange(range);
			})()`),
			// A selection made by dragging puts the caret in a hidden field, where Cut arrives.
			chromedp.Poll[chromedp.Void](`document.activeElement.matches('textarea.mdpress-selection-input')`,
				chromedp.WithPollingTimeout(3*time.Second)),
			cutKey,
		); err != nil {
			t.Fatalf("cut the selected reading text: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, before, "Please **keep** this .", 1))
		if cut, err := chromedp.Run(ctx, chromedp.Evaluate[string](`window.cutText ?? '(no cut)'`)); err != nil || cut != "intact" {
			t.Fatalf("cut text on the clipboard: %q, %v", cut, err)
		}
	})
	t.Run("cut a selection inside the open paragraph", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		point, err := locateText(ctx, passage, 3)
		if err != nil {
			t.Fatalf("locate the paragraph: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(point.X, point.Y),
			chromedp.Poll[chromedp.Void](`document.activeElement?.matches('#main-content .mdpress-inline-edit .cm-content')`),
			browsertest.Keys(kb.End),
			browsertest.Keys(strings.Repeat(kb.ArrowLeft, len(" intact.")), chromedp.ModifierShift),
			cutKey,
		); err != nil {
			t.Fatalf("cut inside the open paragraph: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, before, "Please **keep** this", 1))
	})

	composeAcrossParagraphs := func(t *testing.T, active, reverse bool, prefix string, slow bool) {
		t.Helper()
		const left = "Please **keep this** intact."
		const right = "The **next paragraph** stays put."
		draft := strings.Replace(original, before+"\n\n"+middleText, left+"\n\n"+right, 1)
		writeTestFile(t, source, draft)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}

		if active {
			selector := passage
			if reverse {
				selector += " + p"
			}
			point, err := locateText(ctx, selector, 2)
			if err != nil {
				t.Fatalf("locate the first click inside a paragraph: %v", err)
			}
			if err := chromedp.Do(ctx, chromedp.MouseClickXY(point.X, point.Y),
				chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-inline-edit .cm-content')`,
					chromedp.WithPollingTimeout(3*time.Second))); err != nil {
				t.Fatalf("activate the editor before dragging: %v", err)
			}
		}

		if prefix != "" {
			if err := chromedp.Do(ctx,
				chromedp.Evaluate[chromedp.Void](`(() => {
					const fetchSource = window.fetch;
					let paused = false;
					window.fetch = async (...args) => {
						const url = new URL(args[0], location.href);
						if (!paused && url.pathname === '/__mdpress_edit' && args[1]?.method === 'PUT') {
							paused = true;
							await new Promise(resolve => { window.releaseDragWrite = resolve; });
						}
						return fetchSource(...args);
					};
				})()`),
				browsertest.Keys(kb.Home), browsertest.Keys(prefix),
				chromedp.Poll[chromedp.Void](`typeof window.releaseDragWrite === 'function'`, chromedp.WithPollingTimeout(3*time.Second)),
			); err != nil {
				t.Fatalf("hold the prior autosave in flight before dragging: %v", err)
			}
			draft = strings.Replace(draft, left, prefix+left, 1)
		}

		screenshot := func() image.Image {
			t.Helper()
			data, err := chromedp.Run(ctx, chromedp.CaptureScreenshot())
			if err != nil {
				t.Fatalf("capture the selection: %v", err)
			}
			screen, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("decode the selection screenshot: %v", err)
			}
			return screen
		}

		// Use the exact rendered boundaries, including inside bold text.
		endpoints, err := chromedp.Run(ctx, chromedp.Evaluate[[2]textPoint](`(() => {
			const article = document.querySelector('#main-content');
			const first = article.querySelector('#passage + p');
			const second = first.nextElementSibling;
			first.scrollIntoView({block:'center', behavior:'instant'});
			for (const name of ['compositionupdate', 'compositionend']) {
				document.addEventListener(name, e => article.setAttribute('data-test-' + name, e.data), true);
			}
			return [[first, 'keep'.length], [second, 'next '.length]].map(([paragraph, offset]) => {
				const range = document.createRange();
				range.setStart(paragraph.querySelector('strong, .md-strong').firstChild, offset);
				range.collapse(true);
				const rect = range.getBoundingClientRect();
				const line = paragraph.getBoundingClientRect();
				return {x: rect.x, y: (rect.top + rect.bottom) / 2, top: line.top, bottom: line.bottom};
			});
		})()`))
		if err != nil {
			t.Fatalf("locate selection boundaries: %v", err)
		}
		from, to := endpoints[0], endpoints[1]
		if reverse {
			from, to = to, from
		}
		leftButton := func(event *input.DispatchMouseEventParams) {
			event.Button = input.MouseButtonLeft
			event.Buttons = 1
			event.Force = 0.5
		}
		singleClick := func(event *input.DispatchMouseEventParams) { event.ClickCount = 1 }
		setComposition := func(value string) chromedp.Action[chromedp.Void] {
			return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				length := int64(len(value)) // The preedit spellings used here are ASCII.
				_, err := cdp.Call(ctx, target, input.ImeSetComposition, input.ImeSetCompositionParams{
					Text: value, SelectionStart: length, SelectionEnd: length,
				})
				return err
			})
		}
		waitForPreedit := func(value string) chromedp.Action[chromedp.Void] {
			return chromedp.PollFunction[chromedp.Void](`(value) =>
				document.querySelector('#main-content').getAttribute('data-test-compositionupdate') === value &&
				!document.querySelector('.mdpress-inline-edit, .mdpress-source-mode')`,
				chromedp.WithPollingArgs(value), chromedp.WithPollingTimeout(3*time.Second))
		}
		var unselected, dragging image.Image
		if !active {
			unselected = screenshot()
		}
		drag := []chromedp.Action[chromedp.Void]{
			chromedp.MouseEvent(chromedp.MouseMoved, from.X, from.Y),
			chromedp.MouseEvent(chromedp.MousePressed, from.X, from.Y, leftButton, singleClick),
			chromedp.MouseEvent(chromedp.MouseMoved,
				(from.X+to.X)/2, (from.Y+to.Y)/2, leftButton),
			chromedp.MouseEvent(chromedp.MouseMoved, to.X, to.Y, leftButton),
		}
		if prefix == "" {
			drag = append(drag, chromedp.Poll[chromedp.Void](`(() => {
				const selection = getSelection();
				if (selection.isCollapsed) return false;
				const range = selection.getRangeAt(0);
				return range.toString().replace(/\s/g, '') === 'thisintact.Thenext' &&
					range.startOffset === 'keep'.length && range.endOffset === 'next '.length;
			})()`, chromedp.WithPollingTimeout(3*time.Second)))
		}
		if err := chromedp.Do(ctx, drag...); err != nil {
			selection, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify({
				text:getSelection().toString(), from:getSelection().anchorOffset, to:getSelection().focusOffset
			})`))
			t.Fatalf("drag across the intended rendered text: %v (%s)", err, selection)
		}
		if !active {
			dragging = screenshot()
		}
		release := []chromedp.Action[chromedp.Void]{
			chromedp.MouseEvent(chromedp.MouseReleased, to.X, to.Y, chromedp.ButtonLeft, singleClick),
		}
		ready := 3 * time.Second
		if prefix != "" {
			release = append(release, chromedp.Evaluate[chromedp.Void](`window.releaseDragWrite()`))
			ready = 15 * time.Second // The selection waits for the rebuilt page, which can take seconds.
		}
		release = append(release, chromedp.Poll[chromedp.Void](`document.activeElement.matches('textarea.mdpress-selection-input')`,
			chromedp.WithPollingTimeout(ready)))
		if err := chromedp.Do(ctx, release...); err != nil {
			tag, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.activeElement.outerHTML.slice(0, 200)`))
			t.Fatalf("prepare native composition after the drag: %v (%s)", err, tag)
		}
		if !active {
			released := screenshot()
			for row, point := range endpoints {
				// Sample inside the selection, away from its left and right edges.
				x := int(point.X) + 4
				if row == 1 {
					x = int(point.X) - 12
				}
				paintedHeight := func(screen image.Image) int {
					rows := 0
					for y := int(math.Ceil(point.Top)); y < int(math.Floor(point.Bottom)); y++ {
						for sampleX := x; sampleX < x+8; sampleX++ {
							if screen.At(sampleX, y) != unselected.At(sampleX, y) {
								rows++
								break
							}
						}
					}
					return rows
				}
				held, after := paintedHeight(dragging), paintedHeight(released)
				if held < 10 || math.Abs(float64(held-after)) > 2 {
					t.Errorf("selection highlight changed height on line %d: %d pixels while dragging, %d after release", row+1, held, after)
				}
			}
		}
		copied, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(() => {
			const clipboardData = new DataTransfer();
			document.activeElement.dispatchEvent(new ClipboardEvent('copy', {bubbles: true, cancelable: true, clipboardData}));
			return clipboardData.getData('text/plain').replace(/\s/g, '');
		})()`))
		if err != nil || copied != "thisintact.Thenext" {
			t.Fatalf("copy the selected reading text before composing: %q, %v", copied, err)
		}
		if err := chromedp.Do(ctx, setComposition("gai"),
			waitForPreedit("gai"),
		); err != nil {
			t.Fatalf("start native composition immediately after dragging across rendered paragraphs: %v", err)
		}

		// Give any incorrectly scheduled autosave time to write the preedit.
		if err := chromedp.Do(ctx, chromedp.Sleep(800*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		waitForSource(t, ctx, draft)
		stable, err := chromedp.Run(ctx, chromedp.Evaluate[bool](fmt.Sprintf(`(() => {
			const first = document.querySelector('#main-content #passage + p');
			const second = first.nextElementSibling;
			return first.textContent === %q &&
				second.textContent === 'The next paragraph stays put.' &&
				Math.abs(first.getBoundingClientRect().top - %f) <= 2 &&
				Math.abs(second.getBoundingClientRect().top - %f) <= 2;
		})()`, prefix+"Please keep this intact.", endpoints[0].Top, endpoints[1].Top)))
		if err != nil || !stable {
			t.Fatalf("unconfirmed preedit disturbed the rendered selection: %v", err)
		}

		if err := chromedp.Do(ctx, setComposition(""),
			chromedp.Poll[chromedp.Void](`document.querySelector('#main-content').getAttribute('data-test-compositionend') === ''`,
				chromedp.WithPollingTimeout(3*time.Second)),
			chromedp.Sleep(800*time.Millisecond),
		); err != nil {
			t.Fatalf("cancel native composition: %v", err)
		}
		waitForSource(t, ctx, draft)
		if slow {
			// Every look at the clock finds the first parse out of time.
			if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
				const now = Date.now;
				let late = 0;
				Date.now = () => now() + (late += 25);
			})()`)); err != nil {
				t.Fatalf("slow the page's clock down: %v", err)
			}
		}
		if err := chromedp.Do(ctx, setComposition("gaichengzhongwen"), waitForPreedit("gaichengzhongwen"),
			chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				_, err := cdp.Call(ctx, target, input.InsertText, input.InsertTextParams{Text: "改成中文"})
				return err
			}),
		); err != nil {
			t.Fatalf("confirm Chinese text without reselecting or switching editor modes: %v", err)
		}
		want := strings.Replace(draft, left+"\n\n"+right, "Please **keep**改成中文**paragraph** stays put.", 1)
		waitForSource(t, ctx, want)
	}
	t.Run("compose Chinese over a selection across paragraphs", func(t *testing.T) {
		composeAcrossParagraphs(t, false, false, "", false)
	})
	// The first editor on a page is parsed cold: a slow machine used to match
	// the selection before its bold text was recognized, and drop the input.
	t.Run("compose Chinese over a selection on a slow machine", func(t *testing.T) {
		composeAcrossParagraphs(t, false, false, "", true)
	})
	t.Run("drag into the next paragraph from the active editor", func(t *testing.T) {
		composeAcrossParagraphs(t, true, false, "", false)
	})
	t.Run("drag into the previous paragraph from the active editor", func(t *testing.T) {
		composeAcrossParagraphs(t, true, true, "", false)
	})
	t.Run("drag into the next paragraph during an autosave", func(t *testing.T) {
		composeAcrossParagraphs(t, true, false, "Prefix ", false)
	})

	for _, navigation := range []struct{ name, key, text string }{
		{"arrow down", kb.ArrowDown, followingText},
		{"backspace", kb.Backspace, "Please keep this intact."},
		{"delete", kb.Delete, followingText},
		{"idle cleanup", "", followingText},
	} {
		t.Run("move from an empty paragraph with "+navigation.name, func(t *testing.T) {
			writeTestFile(t, source, original)
			address := startBrowserPreview(t, root, true)
			ctx, cancel := context.WithTimeout(browser, 30*time.Second)
			defer cancel()
			if err := openChapter(ctx, address, false); err != nil {
				t.Fatalf("open chapter: %v", err)
			}
			const middle = passage + " + p"
			point, err := locateText(ctx, middle, 3)
			if err != nil {
				t.Fatalf("locate paragraph to clear: %v", err)
			}
			if err := chromedp.Do(ctx,
				chromedp.MouseClickXY(point.X, point.Y),
				chromedp.Poll[chromedp.Void](`document.activeElement?.matches('#main-content #passage + p + p .cm-content')`),
				browsertest.Keys(kb.Home),
				browsertest.Keys(kb.End, chromedp.ModifierShift),
				browsertest.Keys(kb.Backspace),
				chromedp.Poll[chromedp.Void](`document.activeElement?.matches('.mdpress-inline-edit .cm-content') &&
					document.activeElement.textContent.trim() === ''`),
			); err != nil {
				t.Fatalf("clear the paragraph: %v", err)
			}
			if navigation.key != "" {
				if err := chromedp.Do(ctx, browsertest.Keys(navigation.key)); err != nil {
					t.Fatalf("press %s in the cleared paragraph: %v", navigation.name, err)
				}
			}
			want := strings.Replace(original, middleText+"\n\n", "", 1)
			waitForSource(t, ctx, want)
			if err := chromedp.Do(ctx,
				chromedp.Poll[chromedp.Void](fmt.Sprintf(
					`document.activeElement?.matches('.mdpress-inline-edit .cm-content') && document.activeElement.textContent === %q`, navigation.text,
				), chromedp.WithPollingTimeout(6*time.Second)),
			); err != nil {
				t.Fatalf("move from the cleared paragraph: %v", err)
			}
			waitForSource(t, ctx, want)
		})
	}

	for _, boundary := range []struct{ name, start, edge, key string }{
		{"backspace at the start", passage + " + p", kb.Home, kb.Backspace},
		{"delete at the end", passage, kb.End, kb.Delete},
	} {
		t.Run("join paragraphs with "+boundary.name, func(t *testing.T) {
			writeTestFile(t, source, original)
			address := startBrowserPreview(t, root, true)
			ctx, cancel := context.WithTimeout(browser, 30*time.Second)
			defer cancel()
			if err := openChapter(ctx, address, false); err != nil {
				t.Fatalf("open chapter: %v", err)
			}
			point, err := locateText(ctx, boundary.start, 3)
			if err != nil {
				t.Fatalf("locate paragraph to join: %v", err)
			}
			if err := chromedp.Do(ctx,
				chromedp.MouseClickXY(point.X, point.Y),
				chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.activeElement?.matches(%q)`, boundary.start+" .cm-content")),
				chromedp.Evaluate[chromedp.Void](`(() => {
					window.pageChanges = 0;
					document.addEventListener('reader-page-change', () => window.pageChanges++);
				})()`),
				browsertest.Keys(boundary.edge),
				browsertest.Keys(boundary.key),
				browsertest.Keys("joined"),
				// The joined paragraph takes the caret as soon as the file is
				// saved. Waiting for the book to rebuild stalled every join.
				chromedp.Poll[chromedp.Void](fmt.Sprintf(
					`document.activeElement?.matches(%q) && document.activeElement.textContent.includes("joined") && window.pageChanges === 0`,
					passage+" .cm-content"), chromedp.WithPollingTimeout(6*time.Second)),
			); err != nil {
				t.Fatalf("join paragraphs and type at their junction: %v", err)
			}
			want := strings.Replace(original, before+"\n\n"+middleText, before+"joined"+middleText, 1)
			waitForSource(t, ctx, want)
			hasCaret(t, ctx, passage)
		})
	}

	t.Run("Return starts a new paragraph", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		point, err := locateText(ctx, passage+" + p", 3)
		if err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(point.X, point.Y),
			chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.activeElement?.matches(%q)`, passage+" + p .cm-content")),
			browsertest.Keys(kb.End), browsertest.Keys(kb.Enter), browsertest.Keys("A new one."),
			// A second Return on the fresh line must not pile up blank lines.
			browsertest.Keys(kb.Enter), browsertest.Keys("And another"),
			browsertest.Keys(kb.Enter, chromedp.ModifierShift), browsertest.Keys("line."),
		); err != nil {
			t.Fatalf("type paragraphs: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, middleText, middleText+"\n\nA new one.\n\nAnd another\\\nline.", 1))
	})

	t.Run("Backspace joins what Return parted, and a paragraph that starts bold", func(t *testing.T) {
		const bold = "**Term**. Its meaning."
		text := strings.Replace(original, middleText, middleText+"\n\n"+bold, 1)
		writeTestFile(t, source, text)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		const middle, term = passage + " + p", passage + " + p + p"
		point, err := locateText(ctx, middle, 3)
		if err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(point.X, point.Y),
			chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.activeElement?.matches(%q)`, middle+" .cm-content")),
			browsertest.Keys(kb.End), browsertest.Keys(kb.ArrowLeft), browsertest.Keys(kb.Enter), browsertest.Keys(kb.Backspace), browsertest.Keys("X"),
		); err != nil {
			t.Fatalf("part a paragraph and join it: %v", err)
		}
		end := len(middleText) - 1
		text = strings.Replace(text, middleText, middleText[:end]+"X"+middleText[end:], 1)
		waitForSource(t, ctx, text)
		first, err := chromedp.Run(ctx, chromedp.Evaluate[textPoint](fmt.Sprintf(`(() => {
			const box = document.querySelector(%q).getBoundingClientRect();
			return {x: box.left + 1, y: (box.top + box.bottom) / 2};
		})()`, term+" strong")))
		if err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(first.X, first.Y),
			chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.activeElement?.matches(%q)`, term+" .cm-content")),
			browsertest.Keys(kb.Backspace),
		); err != nil {
			t.Fatalf("join a paragraph that starts bold: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(text, "\n\n"+bold, bold, 1))
	})

	t.Run("Return starts the next list item", func(t *testing.T) {
		list := strings.Replace(original, before, "1. First item\n2. Second item", 1)
		writeTestFile(t, source, list)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		const item = `#main-content #passage + ol li [data-mdpress-inline]`
		point, err := locateText(ctx, item, 3)
		if err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(point.X, point.Y),
			chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.activeElement?.matches(%q)`, item+" .cm-content")),
			browsertest.Keys(kb.End), browsertest.Keys(kb.Enter), browsertest.Keys("Added item"),
			browsertest.Keys(kb.Enter), browsertest.Keys("Third"),
			// The page draws only the first marker; the editor must show the new one.
			chromedp.Poll[chromedp.Void](`document.activeElement.querySelector('.md-marker')?.textContent === '2.'`,
				chromedp.WithPollingTimeout(3*time.Second)),
		); err != nil {
			t.Fatalf("add a list item: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(list, "1. First item\n", "1. First item\n2. Added item\n3. Third\n", 1))
		// Return on an item left empty ends the list instead of adding to it.
		if err := chromedp.Do(ctx, browsertest.Keys(kb.Enter), browsertest.Keys(kb.Enter), browsertest.Keys("After"),
			chromedp.Poll[chromedp.Void](`document.activeElement.closest('.cm-editor').querySelectorAll('.md-marker').length === 2`,
				chromedp.WithPollingTimeout(3*time.Second)),
		); err != nil {
			t.Fatalf("an empty item did not end the list: %v", err)
		}
	})

	t.Run("a deleted list marker leaves the page at once", func(t *testing.T) {
		list := strings.Replace(original, before, "- First item\n- Second item\n  - Nested item\n- Last item", 1)
		writeTestFile(t, source, list)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		const item = `#main-content #passage + ul > li:nth-child(2) > [data-mdpress-inline]`
		point, err := locateText(ctx, item, 3)
		if err != nil {
			t.Fatal(err)
		}
		undo := browsertest.Keys("z", chromedp.ModifierCtrl)
		if runtime.GOOS == "darwin" {
			undo = browsertest.Keys("z", chromedp.ModifierMeta)
		}
		// The page draws the bullets, and is built again only after a pause.
		bullets := func(when, want string) {
			t.Helper()
			got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`[...document.querySelectorAll('#main-content #passage + ul li')]
				.map(li => getComputedStyle(li).listStyleType === 'none' ? '-' : 'o').join('')`))
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Fatalf("bullets %s: %q, want %q", when, got, want)
			}
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(point.X, point.Y),
			chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.activeElement?.matches(%q)`, item+" .cm-content")),
		); err != nil {
			t.Fatalf("open the item: %v", err)
		}
		bullets("before the change", "oooo")
		if err := chromedp.Do(ctx, browsertest.Keys(kb.Home), browsertest.Keys(kb.Backspace)); err != nil {
			t.Fatal(err)
		}
		bullets("after Backspace", "o-oo")
		if err := chromedp.Do(ctx, undo); err != nil {
			t.Fatal(err)
		}
		bullets("after undo", "oooo")
	})

	t.Run("a bare arrow key does not turn the page", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](`(() => {
				const press = more => document.body.dispatchEvent(new KeyboardEvent('keydown',
					Object.assign({key:'ArrowLeft', bubbles:true, cancelable:true}, more)));
				const link = document.querySelector('.page-nav a.prev');
				link.onclick = event => { event.preventDefault(); window.turned = true; };
				press({});
				if (window.turned) throw Error('a bare arrow key turned the page of an editable preview');
				document.body.dispatchEvent(new KeyboardEvent('keydown', {key:'?', bubbles:true, cancelable:true}));
				const list = document.querySelector('.shortcut-list').textContent;
				if (list.includes('\u2190\u2190') || !/(Ctrl Alt|\u2303 \u2325) \u2190/.test(list) || !list.includes('Esc')) {
					throw Error('the shortcut list does not match an editable preview: ' + list);
				}
				link.onclick = null;
				press({ctrlKey:true, altKey:true});
			})()`),
			chromedp.Poll[chromedp.Void](`location.pathname.endsWith('/intro.html') || location.pathname === '/'`, chromedp.WithPollingTimeout(15*time.Second)),
		); err != nil {
			t.Fatalf("turn the page with the chord only: %v", err)
		}
	})

	t.Run("move to the next paragraph after the file changed outside", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		point, err := locateText(ctx, passage, 3)
		if err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseClickXY(point.X, point.Y),
			chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.activeElement?.matches(%q)`, passage+" .cm-content")),
			chromedp.Evaluate[chromedp.Void](`document.addEventListener('editor-preview-reload', () => { window.sawRebuild = true; })`),
		); err != nil {
			t.Fatal(err)
		}
		// Every marker on the open page now points into an older file.
		outside := strings.Replace(original, "# Chapter\n\n", "# Chapter\n\nAdded outside the preview.\n\n", 1)
		writeTestFile(t, source, outside)
		next, err := locateText(ctx, passage+" + p", 3)
		if err != nil {
			t.Fatal(err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Poll[chromedp.Void](`window.sawRebuild === true`, chromedp.WithPollingTimeout(10*time.Second)),
			chromedp.MouseClickXY(next.X, next.Y),
			chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.activeElement?.matches(%q)`, passage+" + p .cm-content"),
				chromedp.WithPollingTimeout(6*time.Second)),
			browsertest.Keys("X"),
		); err != nil {
			t.Fatalf("open the next paragraph on the rebuilt page: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(outside, "The next paragraph", "TheX next paragraph", 1))
	})

	clickCount := func(point textPoint, count int64) chromedp.Action[chromedp.Void] {
		return chromedp.MouseClickXY(point.X, point.Y, func(event *input.DispatchMouseEventParams) {
			event.ClickCount = count
		})
	}
	const wrappedParagraph = "First **soft line**.\nSecond [line](https://example.com)."
	for _, selection := range []struct {
		name, paragraph, replacement, renderedText string
		clicks                                     int64
		delay                                      bool
		edits                                      []chromedp.Action[chromedp.Void]
	}{
		{"double click selects a formatted word during loading", before, "Please **hold** this intact.", passage + " strong", 2, true,
			[]chromedp.Action[chromedp.Void]{browsertest.Keys("hold")}},
		{"triple click selects the paragraph during loading", wrappedParagraph, "Replacement.", passage, 3, true,
			[]chromedp.Action[chromedp.Void]{browsertest.Keys(kb.Delete), browsertest.Keys("Replacement.")}},
		{"triple click selects the mounted paragraph", wrappedParagraph, "Pasted paragraph.", passage, 3, false,
			[]chromedp.Action[chromedp.Void]{chromedp.Evaluate[chromedp.Void](`(() => {
				const clipboardData = new DataTransfer();
				clipboardData.setData('text/plain', 'Pasted paragraph.');
				document.activeElement.dispatchEvent(new ClipboardEvent('paste', {bubbles:true, cancelable:true, clipboardData}));
			})()`)}},
	} {
		t.Run(selection.name, func(t *testing.T) {
			chapter := strings.Replace(original, before, selection.paragraph, 1)
			writeTestFile(t, source, chapter)
			address := startBrowserPreview(t, root, true)
			ctx, cancel := context.WithTimeout(browser, 30*time.Second)
			defer cancel()
			if err := openChapter(ctx, address, false); err != nil {
				t.Fatalf("open chapter: %v", err)
			}
			point, err := locateText(ctx, selection.renderedText, 3)
			if err != nil {
				t.Fatalf("locate passage text: %v", err)
			}
			if selection.delay {
				if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
					const fetchSource = window.fetch;
					window.fetch = async (...args) => {
						const url = new URL(args[0], location.href);
						if (url.pathname === '/__mdpress_edit' && url.searchParams.has('block') &&
							(!args[1]?.method || args[1].method === 'GET')) {
							await new Promise(resolve => { window.releasePassageSource = resolve; });
						}
						return fetchSource(...args);
					};
				})()`), clickCount(point, 1),
					chromedp.Poll[chromedp.Void](`typeof window.releasePassageSource === 'function'`, chromedp.WithPollingTimeout(6*time.Second)),
				); err != nil {
					t.Fatalf("hold the first click's Markdown request: %v", err)
				}
			} else {
				if err := chromedp.Do(ctx, clickCount(point, 1),
					chromedp.Poll[chromedp.Void](`document.activeElement?.matches('.mdpress-inline-edit .cm-content')`, chromedp.WithPollingTimeout(6*time.Second)),
				); err != nil {
					t.Fatalf("mount the inline editor: %v", err)
				}
				point, err = locateText(ctx, passage+" .cm-line", 3)
				if err != nil {
					t.Fatalf("locate mounted passage text: %v", err)
				}
			}
			clicks := []chromedp.Action[chromedp.Void]{clickCount(point, 2)}
			if selection.clicks == 3 {
				clicks = append(clicks, clickCount(point, 3))
			}
			if selection.delay {
				clicks = append(clicks, chromedp.Poll[chromedp.Void](`
					document.querySelector('.reader-selection-tools')?.hidden &&
					!document.activeElement?.matches('#main-content #passage + p') &&
					window.getSelection()?.isCollapsed`, chromedp.WithPollingTimeout(6*time.Second)),
					chromedp.Evaluate[chromedp.Void](`window.releasePassageSource()`))
			}
			clicks = append(clicks, chromedp.Poll[chromedp.Void](`
				document.activeElement?.matches('#main-content #passage + p .cm-content') &&
				Boolean(document.activeElement.closest('.cm-editor').querySelector('.cm-selectionBackground')) &&
				document.querySelector('.reader-selection-tools')?.hidden`, chromedp.WithPollingTimeout(6*time.Second)))
			if err := chromedp.Do(ctx, append(clicks, selection.edits...)...); err != nil {
				t.Fatalf("select and replace text in CodeMirror: %v", err)
			}
			waitForSource(t, ctx, strings.Replace(chapter, selection.paragraph, selection.replacement, 1))
		})
	}

	t.Run("drag selection keeps reader annotation actions", func(t *testing.T) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		from, err := locateText(ctx, passage, 1)
		if err != nil {
			t.Fatalf("locate drag start: %v", err)
		}
		to, err := locateText(ctx, passage, 6)
		if err != nil {
			t.Fatalf("locate drag end: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.MouseEvent(chromedp.MouseMoved, from.X, from.Y),
			chromedp.MouseEvent(chromedp.MousePressed, from.X, from.Y, func(event *input.DispatchMouseEventParams) {
				event.Button, event.Buttons, event.ClickCount, event.Force = input.MouseButtonLeft, 1, 1, .5
			}),
			chromedp.MouseEvent(chromedp.MouseMoved, (from.X+to.X)/2, from.Y, func(event *input.DispatchMouseEventParams) {
				event.Button, event.Buttons, event.Force = input.MouseButtonLeft, 1, .5
			}),
			chromedp.MouseEvent(chromedp.MouseMoved, to.X, to.Y, func(event *input.DispatchMouseEventParams) {
				event.Button, event.Buttons, event.Force = input.MouseButtonLeft, 1, .5
			}),
			chromedp.MouseEvent(chromedp.MouseReleased, to.X, to.Y, func(event *input.DispatchMouseEventParams) {
				event.Button, event.ClickCount = input.MouseButtonLeft, 1
			}),
			chromedp.Poll[chromedp.Void](`document.querySelector('.reader-selection-tools')?.hidden === false &&
				!document.querySelector('.mdpress-inline-edit')`, chromedp.WithPollingTimeout(6*time.Second)),
			chromedp.Click(chromedp.CSS(`.reader-selection-tools [data-action="highlight"]`)),
			chromedp.Poll[chromedp.Void](`document.querySelector('#main-content #passage + p mark.reader-mark')?.textContent.trim() &&
				!document.querySelector('.mdpress-inline-edit, .mdpress-selection-input')`, chromedp.WithPollingTimeout(6*time.Second)),
		); err != nil {
			state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify({
				selected: window.getSelection()?.toString(), toolsHidden: document.querySelector('.reader-selection-tools')?.hidden,
				active: document.activeElement?.className, inlineEditor: !!document.querySelector('.mdpress-inline-edit'),
			})`))
			t.Fatalf("drag text for a reading annotation: %v, page state %s", err, state)
		}
	})

	t.Run("ordinary preview", func(t *testing.T) {
		address := startBrowserPreview(t, root, false)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		point, err := locateText(ctx, passage, 3)
		if err != nil {
			t.Fatalf("locate ordinary preview text: %v", err)
		}
		// Chromium on Windows includes trailing whitespace in a double-click selection.
		if err := chromedp.Do(ctx, clickCount(point, 1), clickCount(point, 2),
			chromedp.Poll[chromedp.Void](`window.getSelection()?.toString().trimEnd() === 'Please' &&
				document.querySelector('.reader-selection-tools')?.hidden === false`, chromedp.WithPollingTimeout(6*time.Second)),
		); err != nil {
			selected, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`window.getSelection()?.toString() || ''`))
			t.Fatalf("double click for a reading annotation in ordinary preview: selected %q: %v", selected, err)
		}
		hasEditor, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`Boolean(document.querySelector('[data-mdpress-inline], .mdpress-edit-chapter, .mdpress-inline-edit, .mdpress-source-toggle'))`))
		if err != nil {
			t.Fatalf("inspect ordinary preview: %v", err)
		}
		if hasEditor {
			t.Errorf("ordinary preview exposed the editor or its source map")
		}
	})
}

func startBrowserPreview(t *testing.T, root string, edit bool) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	address := "http://" + listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	var serveErr error
	go func() {
		defer close(done)
		serveErr = executeServe(ctx, root, serveOptions{Host: "127.0.0.1", Port: port, PortChanged: true, Edit: edit})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
			if serveErr != nil {
				t.Error(serveErr)
			}
		case <-time.After(time.Minute):
			// It finishes a rebuild under way first, and a busy Windows runner
			// has taken 11 seconds over one.
			stacks := make([]byte, 1<<20)
			t.Errorf("preview server did not shut down:\n%s", stacks[:runtime.Stack(stacks, true)])
		}
	})

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	for {
		if resp, err := client.Do(request); err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return address
			}
		}
		select {
		case <-done:
			t.Fatalf("preview server exited before it was ready: %v", serveErr)
		case <-timeout.C:
			t.Fatal("preview server did not respond")
		case <-tick.C:
		}
	}
}

func TestServeDiagramSourceBrowser(t *testing.T) {
	browser := newServeBrowser(t)

	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# Diagram\n\nBefore the figure.\n\n```mermaid\ngraph TD\n  A[Start] --> B[End]\n```\n\nFigure 1-3 A flow\n\nAfter the figure.\n")
	address := startBrowserPreview(t, root, true)

	ctx, cancel := chromedp.NewContext(browser)
	defer cancel()
	ctx, cancelTimeout := context.WithTimeout(ctx, 60*time.Second)
	defer cancelTimeout()

	type point struct{ X, Y float64 }
	// A drawn diagram has few glyphs: clicking the space beside a node must
	// open its source as a click on a node's label does.
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(address),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' &&
			document.querySelector('[data-mdpress-inline] .mermaid-diagram svg')`, chromedp.WithPollingTimeout(30*time.Second)),
	); err != nil {
		t.Fatalf("open the preview with a drawn diagram: %v", err)
	}
	blank, err := chromedp.Run(ctx, chromedp.Evaluate[point](`(() => {
			const box = document.querySelector('[data-mdpress-inline] .mermaid-diagram svg').getBoundingClientRect();
			return {x: box.left + 2, y: box.top + 2};
		})()`))
	if err != nil {
		t.Fatalf("locate the diagram: %v", err)
	}
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(blank.X, blank.Y),
		chromedp.Poll[chromedp.Void](`document.querySelector('.mdpress-inline-edit')?.textContent.includes('graph TD')`,
			chromedp.WithPollingTimeout(6*time.Second)),
	); err != nil {
		t.Fatalf("a click beside the diagram's nodes did not open its source: %v", err)
	}
	// The source's own preview draws the diagram with the copy the server embeds.
	if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`(() => {
		const edit = document.querySelector('.mdpress-inline-edit');
		if (edit.querySelector('.md-mermaid-error')) throw new Error(edit.querySelector('.md-mermaid-error').textContent);
		return edit.querySelector('svg[id], .md-mermaid-live svg');
	})()`, chromedp.WithPollingTimeout(15*time.Second))); err != nil {
		t.Fatalf("the source editor did not draw the diagram: %v", err)
	}
	// The caret is in the code, so typing at once does not break the fence.
	if err := chromedp.Do(ctx, browsertest.Keys("%% "), chromedp.Poll[chromedp.Void](
		`[...document.querySelectorAll('.mdpress-inline-edit .cm-line')].map(line => line.textContent).join('\n').startsWith('`+"```mermaid"+`\n%% graph TD\n')`,
		chromedp.WithPollingTimeout(6*time.Second))); err != nil {
		text, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('.mdpress-inline-edit')?.innerText ?? ''`))
		t.Fatalf("typing did not start in the diagram's code: %v; %q", err, text)
	}
	if err := chromedp.Do(ctx, browsertest.Keys(kb.Escape),
		chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-inline-edit') &&
			document.querySelector('[data-mdpress-inline] .mermaid-diagram svg')`, chromedp.WithPollingTimeout(6*time.Second)),
	); err != nil {
		t.Fatalf("Escape did not return to the drawn diagram: %v", err)
	}

	// Nor does a click on a node's label leave the caret before the fence.
	label, err := chromedp.Run(ctx, chromedp.Evaluate[point](`(() => {
		const label = [...document.querySelectorAll('[data-mdpress-inline] .mermaid-diagram svg *')].filter(el => el.textContent.trim() === 'End').at(-1);
		const range = document.createRange();
		range.selectNodeContents(label);
		const box = range.getBoundingClientRect();
		return {x: box.left + box.width / 2, y: box.top + box.height / 2};
	})()`))
	if err != nil {
		t.Fatalf("locate a node's label: %v", err)
	}
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(label.X, label.Y),
		chromedp.Poll[chromedp.Void](`(() => {
			const node = getSelection().focusNode, line = (node?.nodeType === 1 ? node : node?.parentElement)?.closest('.mdpress-inline-edit .cm-line');
			return !!line && line !== line.parentElement.querySelector('.cm-line');
		})()`, chromedp.WithPollingTimeout(6*time.Second)),
		browsertest.Keys(kb.Escape),
		chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-inline-edit')`, chromedp.WithPollingTimeout(6*time.Second)),
	); err != nil {
		t.Fatalf("a click on a label did not put the caret in the code: %v", err)
	}

	// A drag out of an open paragraph across the figure cannot become one
	// passage, but it must still select the page as a plain drag does.
	ends, err := chromedp.Run(ctx, chromedp.Evaluate[[]point](`(() => {
		const at = (text, offset) => {
			const p = [...document.querySelectorAll('#main-content p')].find(p => p.textContent.startsWith(text));
			const range = document.createRange();
			range.setStart(p.firstChild, offset - 1);
			range.setEnd(p.firstChild, offset);
			const box = range.getBoundingClientRect();
			return {x: box.left + box.width / 2, y: (box.top + box.bottom) / 2};
		};
		return [at('Before', 3), at('After', 5)];
	})()`))
	if err != nil {
		t.Fatalf("locate the paragraphs around the figure: %v", err)
	}
	from, to := ends[0], ends[1]
	press := func(event *input.DispatchMouseEventParams) {
		event.Button, event.Buttons, event.ClickCount, event.Force = input.MouseButtonLeft, 1, 1, .5
	}
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(from.X, from.Y),
		chromedp.Poll[chromedp.Void](`!!document.querySelector('.mdpress-inline-edit .cm-content')`, chromedp.WithPollingTimeout(6*time.Second)),
		chromedp.MouseEvent(chromedp.MouseMoved, from.X, from.Y),
		chromedp.MouseEvent(chromedp.MousePressed, from.X, from.Y, press),
		chromedp.MouseEvent(chromedp.MouseMoved, from.X, (from.Y+to.Y)/2, press),
		chromedp.MouseEvent(chromedp.MouseMoved, to.X, to.Y, press),
		chromedp.MouseEvent(chromedp.MouseReleased, to.X, to.Y, func(event *input.DispatchMouseEventParams) {
			event.Button, event.ClickCount = input.MouseButtonLeft, 1
		}),
		chromedp.Poll[chromedp.Void](`(() => {
			const text = getSelection().toString().replace(/\s+/g, ' ');
			return /^e?fore the figure\. .*Figure 1-3 A flow Aft/.test(text) &&
				!document.querySelector('.mdpress-inline-edit') && document.querySelector('.reader-selection-tools')?.hidden === false;
		})()`, chromedp.WithPollingTimeout(6*time.Second)),
	); err != nil {
		state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify({selected: getSelection().toString(),
			editor: !!document.querySelector('.mdpress-inline-edit')})`))
		t.Fatalf("drag from an open paragraph across the figure: %v, page state %s", err, state)
	}
}
