package renderer

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// writeLongTOCStandalone renders a book whose table of contents is taller
// than the sidebar, so the sidebar has somewhere to scroll.
func writeLongTOCStandalone(t *testing.T) string {
	t.Helper()
	renderer, err := NewStandaloneHTMLRenderer(newTestConfig(), newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	var chapters []ChapterHTML
	for i := 0; i < 80; i++ {
		id := fmt.Sprintf("ch%d", i)
		chapters = append(chapters, ChapterHTML{Title: "Chapter " + id, ID: id, Content: "<p>Text.</p>"})
	}
	// Opening the active group above the viewport used to shift the saved offset.
	chapters[0].Content = `<h2 id="topic">Topic</h2><p>Text.</p>`
	chapters[0].Headings = []NavHeading{{Title: "Topic", ID: "topic"}}
	document, err := renderer.Render(&RenderParts{ChaptersHTML: chapters})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The sidebar's scroll position survives a reload. It used to be read from
// #sidebar-nav, which never scrolls, so 0 was saved every second.
func TestStandaloneSidebarScrollSurvivesReload(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	path := writeLongTOCStandalone(t)
	// What the page finds stored, before its own script runs.
	const found = `window.storedAtStart = String(localStorage.getItem('mdpress-sidebar-scroll-current'));`
	if err := chromedp.Do(ctx,
		func(c context.Context, target *chromedp.Target) (chromedp.Void, error) {
			_, err := cdp.Call(c, target, cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: found})
			return chromedp.Void{}, err
		},
		chromedp.EmulateViewport(1280, 600),
		chromedp.Navigate("file://"+path),
	); err != nil {
		t.Fatal(err)
	}
	// On a busy runner, Chrome 158 gives a few reloads in a hundred an empty
	// localStorage that never receives the stored values. The page has nothing
	// to restore then, so reload again. Any other value is the page's doing.
	var stored string
	for attempt := 0; attempt < 5; attempt++ {
		if err := chromedp.Do(ctx,
			chromedp.WaitReady(chromedp.CSS("#left-sidebar")),
			chromedp.Evaluate[chromedp.Void](`document.getElementById('left-sidebar').scrollTop = 300`),
			chromedp.Poll[chromedp.Void](`localStorage.getItem('mdpress-sidebar-scroll-current') === '300'`),
			chromedp.Reload(),
			evalInto(`window.storedAtStart`, &stored),
		); err != nil {
			t.Fatal(err)
		}
		if stored != "null" {
			break
		}
		t.Log("Chrome reloaded the page without its localStorage; reloading again")
	}
	if stored != "300" {
		t.Fatalf("sidebar position stored across the reload = %q, want 300", stored)
	}
	var restored float64
	if err := chromedp.Do(ctx,
		chromedp.WaitReady(chromedp.CSS("#left-sidebar")),
		// Another layout pass can change the visible chapter without moving
		// the reading pane. Keep the restored position through both passes.
		chromedp.WaitReady(chromedp.CSS(`[data-group-id="ch0"] .toc-link.active`)),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('ch0').hidden = true`),
		chromedp.WaitReady(chromedp.CSS(`.toc-link.active[data-target="ch1"]`)),
		chromedp.Sleep(800*time.Millisecond),
		evalInto(`document.getElementById('left-sidebar').scrollTop`, &restored),
		// Once the reader moves, the active chapter should follow again.
		chromedp.Evaluate[chromedp.Void](`document.getElementById('ch60').scrollIntoView()`),
		chromedp.Poll[chromedp.Void](`document.getElementById('left-sidebar').scrollTop > 1000`),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatal(err)
	}
	if restored < 295 || restored > 305 {
		t.Errorf("sidebar scrollTop after reload = %v, want about 300", restored)
	}
}

// Scrolling the sidebar before the page has finished laying out keeps that
// position. On a slow machine the scroll spy's first pass, which brings the
// active link into view, came after the reader's scroll and undid it.
func TestStandaloneSidebarScrollBeforeLayoutIsKept(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	path := writeLongTOCStandalone(t)
	// Stand in for a slow machine: the page learns what is on screen a second late.
	late := `(() => {
		const Observer = window.IntersectionObserver;
		window.IntersectionObserver = function(callback, options) {
			return new Observer((entries, observer) => setTimeout(() => callback(entries, observer), 1000), options);
		};
	})();`
	var position, active float64
	var saved string
	if err := chromedp.Do(ctx,
		func(c context.Context, target *chromedp.Target) (chromedp.Void, error) {
			_, err := cdp.Call(c, target, cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: late})
			return chromedp.Void{}, err
		},
		chromedp.EmulateViewport(1280, 600),
		chromedp.Navigate("file://"+path),
		chromedp.WaitReady(chromedp.CSS("#left-sidebar")),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('left-sidebar').scrollTop = 300`),
		chromedp.Poll[chromedp.Void](`document.querySelector('#sidebar-nav .toc-link.active') !== null`,
			chromedp.WithPollingTimeout(10*time.Second)),
		chromedp.Sleep(800*time.Millisecond),
		evalInto(`document.getElementById('left-sidebar').scrollTop`, &position),
		evalInto(`document.querySelectorAll('#sidebar-nav .toc-link.active').length`, &active),
		evalInto(`String(localStorage.getItem('mdpress-sidebar-scroll-current'))`, &saved),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatal(err)
	}
	if position < 295 || position > 305 || saved != fmt.Sprint(position) {
		t.Errorf("sidebar scrollTop = %v, saved %q; want the reader's 300 kept and saved", position, saved)
	}
	if active != 1 {
		t.Errorf("active links = %v, want the scroll spy to have marked one", active)
	}
}

// The scroll spy's first pass can also run between the reader's scroll and the
// event that reports it. It took the scroll for none and brought the active
// link back into view.
func TestStandaloneSidebarScrollBeforeItsEventIsKept(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	path := writeLongTOCStandalone(t)
	// Scroll right before the first pass, in the same task.
	between := `(() => {
		const Observer = window.IntersectionObserver;
		window.IntersectionObserver = function(callback, options) {
			return new Observer((entries, observer) => {
				if (!window.scrolledBeforePass) {
					window.scrolledBeforePass = true;
					document.getElementById('left-sidebar').scrollTop = 300;
				}
				callback(entries, observer);
			}, options);
		};
	})();`
	var position float64
	if err := chromedp.Do(ctx,
		func(c context.Context, target *chromedp.Target) (chromedp.Void, error) {
			_, err := cdp.Call(c, target, cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: between})
			return chromedp.Void{}, err
		},
		chromedp.EmulateViewport(1280, 600),
		chromedp.Navigate("file://"+path),
		chromedp.Poll[chromedp.Void](`window.scrolledBeforePass && document.querySelector('#sidebar-nav .toc-link.active') !== null`,
			chromedp.WithPollingTimeout(10*time.Second)),
		chromedp.Sleep(800*time.Millisecond),
		evalInto(`document.getElementById('left-sidebar').scrollTop`, &position),
		// Once the reader moves, the active chapter should follow again.
		chromedp.Evaluate[chromedp.Void](`document.getElementById('ch60').scrollIntoView()`),
		chromedp.Poll[chromedp.Void](`document.getElementById('left-sidebar').scrollTop > 1000`),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatal(err)
	}
	if position < 295 || position > 305 {
		t.Errorf("sidebar scrollTop = %v, want the reader's 300 kept", position)
	}
}

// A reader can scroll the contents while a long book is still loading, before
// the page script has started. That place is kept and saved too. On a slow
// machine the check above scrolled that early and lost its place.
func TestStandaloneSidebarScrollBeforeScriptIsKept(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	content, err := os.ReadFile(writeLongTOCStandalone(t))
	if err != nil {
		t.Fatal(err)
	}
	document := string(content)
	marker := strings.Index(document, "mdpress-sidebar-scroll-")
	if marker < 0 {
		t.Fatal("the page script is missing from the document")
	}
	script := strings.LastIndex(document[:marker], "<script")
	if script < 0 {
		t.Fatal("the page script has no opening tag")
	}
	// Stand in for a long book: the page script arrives after the contents
	// have scrolled. A fixed delay was too short for a busy runner.
	scrolled := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/scrolled" {
			once.Do(func() { close(scrolled) })
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, document[:script])
		w.(http.Flusher).Flush()
		select {
		case <-scrolled:
		case <-time.After(20 * time.Second):
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, document[script:])
	}))
	t.Cleanup(server.Close)
	// Scroll as soon as the contents can, and note whether the page had
	// already been told of it when the parser reached the page script.
	early := `new MutationObserver(() => {
		const sidebar = document.getElementById('left-sidebar');
		if (!sidebar) return;
		if (window.scrolledEarly === undefined && sidebar.scrollHeight >= sidebar.clientHeight + 300) {
			window.scrolledEarly = false;
			sidebar.addEventListener('scroll', () => { window.scrolledEarly = true; fetch('/scrolled'); }, {once: true});
			sidebar.scrollTop = 300;
		}
		if (window.scrollToldBeforeScript === undefined &&
			[...document.scripts].some(script => script.textContent.includes('mdpress-sidebar-scroll-'))) {
			window.scrollToldBeforeScript = window.scrolledEarly === true;
		}
	}).observe(document, {childList: true, subtree: true});`
	var position float64
	var saved string
	var beforeScript bool
	if err := chromedp.Do(ctx,
		func(c context.Context, target *chromedp.Target) (chromedp.Void, error) {
			_, err := cdp.Call(c, target, cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: early})
			return chromedp.Void{}, err
		},
		chromedp.EmulateViewport(1280, 600),
		chromedp.Navigate(server.URL),
		chromedp.Poll[chromedp.Void](`document.querySelector('#sidebar-nav .toc-link.active') !== null`,
			chromedp.WithPollingTimeout(30*time.Second)),
		chromedp.Sleep(800*time.Millisecond),
		evalInto(`document.getElementById('left-sidebar').scrollTop`, &position),
		evalInto(`String(localStorage.getItem('mdpress-sidebar-scroll-current'))`, &saved),
		evalInto(`window.scrollToldBeforeScript === true`, &beforeScript),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatal(err)
	}
	if !beforeScript {
		t.Fatal("the contents did not finish scrolling before the page script ran")
	}
	if position < 295 || position > 305 || saved != fmt.Sprint(position) {
		t.Errorf("sidebar scrollTop = %v, saved %q; want the reader's 300 kept and saved", position, saved)
	}
}

// Blocked storage must not stop the page script: the theme read used to throw
// before any of the toolbar was wired up.
func TestStandaloneRunsWithStorageBlocked(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	path := writeStandalone(t, `<h2 id="a">A</h2><p>Text.</p>`)
	block := `for (const name of ['localStorage', 'sessionStorage']) {
		Object.defineProperty(window, name, { get() { throw new DOMException('blocked', 'SecurityError'); } });
	}`
	var collapsed bool
	if err := chromedp.Do(ctx,
		func(c context.Context, target *chromedp.Target) (chromedp.Void, error) {
			_, err := cdp.Call(c, target, cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: block})
			return chromedp.Void{}, err
		},
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate("file://"+path),
		chromedp.WaitReady(chromedp.CSS("#btn-sidebar")),
		chromedp.Click(chromedp.CSS("#btn-sidebar")),
		evalInto(`document.getElementById('left-sidebar').classList.contains('sidebar-collapsed')`, &collapsed),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatal(err)
	}
	if !collapsed {
		t.Error("with storage blocked the sidebar toggle did nothing: the page script stopped early")
	}
	var themeIcon string
	if err := chromedp.Do(ctx, evalInto(`document.getElementById('btn-theme').innerHTML`, &themeIcon)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(themeIcon, "<svg") {
		t.Errorf("theme button was not drawn: %q", themeIcon)
	}
}
