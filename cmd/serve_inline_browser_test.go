package cmd

import (
	"context"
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
	original := "# Chapter\n\n" + strings.Repeat("A preceding paragraph.\n\n", 54) +
		"## Passage\n\n" + before + "\n\nThe next paragraph stays put.\n\n" +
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

	editPassage := func(t *testing.T, mobile bool) {
		writeTestFile(t, source, original)
		address := startBrowserPreview(t, root, true)
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := openChapter(ctx, address, mobile); err != nil {
			t.Fatalf("open chapter: %v", err)
		}
		point, err := chromedp.Run(ctx, chromedp.Evaluate[struct{ X, Y, Top, ScrollY float64 }](`(() => {
			const paragraph = document.querySelector('#main-content #passage + p');
			paragraph.scrollIntoView({block:'center', behavior:'instant'});
			const range = document.createRange();
			range.setStart(paragraph.firstChild, 5);
			range.setEnd(paragraph.firstChild, 6);
			const letter = range.getBoundingClientRect();
			return {x: letter.right - 0.5, y: (letter.top + letter.bottom) / 2, top: paragraph.getBoundingClientRect().top, scrollY};
		})()`))
		if err != nil {
			t.Fatalf("locate passage text: %v", err)
		}
		openPassage := chromedp.MouseClickXY(point.X, point.Y)
		save := chromedp.KeyEvent(kb.Enter, chromedp.KeyModifiers(chromedp.ModifierCtrl))
		if mobile {
			if point.ScrollY < 1000 {
				t.Fatalf("target passage must be deep in the chapter, scrollY = %.1f", point.ScrollY)
			}
			openPassage = chromedp.TapXY(point.X, point.Y)
			save = chromedp.Tap(chromedp.CSS(".mdpress-inline-save"))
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
		if err := chromedp.Do(ctx, chromedp.KeyEvent(" do"), save); err != nil {
			t.Fatalf("edit at clicked caret and save: %v", err)
		}
		if err := chromedp.Do(ctx,
			chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-inline-edit') &&
				document.querySelector('#main-content #passage + p[data-mdpress-inline]')?.textContent === 'Please do keep this intact.' &&
				document.querySelector('#main-content #passage + p strong')?.textContent === 'keep'`),
		); err != nil {
			t.Fatalf("show the saved and formatted passage: %v", err)
		}
		top, err := chromedp.Run(ctx, chromedp.Evaluate[float64](`document.querySelector('#main-content #passage + p').getBoundingClientRect().top`))
		if err != nil {
			t.Fatalf("locate saved passage: %v", err)
		}
		if math.Abs(top-point.Top) > 3 {
			t.Errorf("passage moved from %.1f to %.1f pixels after saving", point.Top, top)
		}
		saved, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if want := strings.Replace(original, before, after, 1); string(saved) != want {
			t.Fatalf("save did not replace just the clicked Markdown passage")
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
