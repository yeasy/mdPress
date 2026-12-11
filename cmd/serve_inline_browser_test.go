package cmd

import (
	"context"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/yeasy/mdpress/internal/pdf"
)

func TestServeInlineEditingBrowser(t *testing.T) {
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
	allocator, closeAllocator := chromedp.NewExecAllocator(t.Context(), opts...)
	defer closeAllocator()
	browser, closeBrowser := chromedp.NewContext(allocator)
	defer closeBrowser()
	if err := chromedp.Do(browser); err != nil {
		t.Skipf("Chrome/Chromium failed to start: %v", err)
	}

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
			chromedp.Poll[chromedp.Void](`location.pathname === '/chapter.html' && document.querySelector('#mdpress-serve-panel [data-field="ws"]')?.textContent === 'connected'`),
		)
	}

	type textPoint struct{ X, Y, Top, ScrollY float64 }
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
		// The source endpoint reads the file under the same lock as autosave.
		// Polling the file directly can race its replacement on Windows.
		if err := chromedp.Do(ctx, chromedp.PollFunction[chromedp.Void](`async (want) => {
			const response = await fetch('/__mdpress_edit?page=chapter.html', {
				headers: {'X-Mdpress-Editor': '1'}, cache: 'no-store',
			});
			if (!response.ok) throw new Error('Could not read the chapter: HTTP ' + response.status);
			return (await response.json()).text === want;
		}`, chromedp.WithPollingArgs(want), chromedp.WithPollingInterval(25*time.Millisecond),
			chromedp.WithPollingTimeout(6*time.Second))); err != nil {
			t.Fatalf("Markdown did not match after autosave: %v", err)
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
		if err := chromedp.Do(ctx, chromedp.KeyEvent(" do")); err != nil {
			t.Fatalf("edit at clicked caret: %v", err)
		}
		if mobile {
			waitForSource(t, ctx, strings.Replace(original, before, after, 1))
			hasCaret(t, ctx, passage)
		} else {
			if err := chromedp.Do(ctx,
				chromedp.KeyEvent(kb.Enter, chromedp.KeyModifiers(chromedp.ModifierCtrl)),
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
			return
		}
		if err := chromedp.Do(ctx,
			chromedp.Click(chromedp.CSS(".mdpress-edit-chapter")),
			chromedp.Poll[chromedp.Void](`document.querySelector('textarea.mdpress-editor-source')?.value.includes('# Chapter') &&
				document.querySelector('textarea.mdpress-editor-source')?.value.includes('Please do **keep** this intact.')`),
		); err != nil {
			t.Fatalf("open the full chapter source: %v", err)
		}
	}
	t.Run("edit and keep reading", func(t *testing.T) { editPassage(t, false) })
	t.Run("touch and keep reading", func(t *testing.T) { editPassage(t, true) })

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
			chromedp.KeyEvent(" do"),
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
		if err := chromedp.Do(ctx, chromedp.KeyEvent(" still")); err != nil {
			t.Fatalf("continue typing after autosave: %v", err)
		}
		waitForSource(t, ctx, strings.Replace(original, before, "Please do still **keep** this intact.", 1))
		hasCaret(t, ctx, passage)

		const nextPassage = passage + " + p"
		if err := chromedp.Do(ctx, chromedp.KeyEvent(" really")); err != nil {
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
			chromedp.KeyEvent(" amended"),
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
			chromedp.KeyEvent(" local"),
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
				chromedp.KeyEvent(kb.Home),
				chromedp.KeyEvent(kb.End, chromedp.KeyModifiers(chromedp.ModifierShift)),
				chromedp.KeyEvent(kb.Backspace),
				chromedp.Poll[chromedp.Void](`document.activeElement?.matches('.mdpress-inline-edit .cm-content') &&
					document.activeElement.textContent.trim() === ''`),
			); err != nil {
				t.Fatalf("clear the paragraph: %v", err)
			}
			if navigation.key != "" {
				if err := chromedp.Do(ctx, chromedp.KeyEvent(navigation.key)); err != nil {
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
				chromedp.KeyEvent(boundary.edge),
				chromedp.KeyEvent(boundary.key),
				chromedp.Poll[chromedp.Void](`document.activeElement?.matches('#main-content #passage + p .cm-content') &&
					document.activeElement.textContent.includes('this intact.The next paragraph')`,
					chromedp.WithPollingTimeout(6*time.Second)),
				chromedp.KeyEvent("joined"),
			); err != nil {
				t.Fatalf("join paragraphs and type at their junction: %v", err)
			}
			want := strings.Replace(original, before+"\n\n"+middleText, before+"joined"+middleText, 1)
			waitForSource(t, ctx, want)
		})
	}

	t.Run("ordinary preview", func(t *testing.T) {
		address := startBrowserPreview(t, root, false)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, false); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(passage))); err != nil {
			t.Fatalf("click paragraph in ordinary preview: %v", err)
		}
		hasEditor, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`Boolean(document.querySelector('[data-mdpress-inline], .mdpress-edit-chapter, .mdpress-inline-edit'))`))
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
		case <-time.After(10 * time.Second):
			t.Error("preview server did not shut down")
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
