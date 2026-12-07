package renderer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	var restored float64
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 600),
		chromedp.Navigate("file://"+path),
		chromedp.WaitReady(chromedp.CSS("#left-sidebar")),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('left-sidebar').scrollTop = 300`),
		chromedp.Poll[chromedp.Void](`localStorage.getItem('mdpress-sidebar-scroll-current') === '300'`),
		chromedp.Reload(),
		chromedp.WaitReady(chromedp.CSS("#left-sidebar")),
		// The scroll spy marks the first chapter active once the page has
		// laid out; that used to scroll its link into view, undoing the
		// restore a moment later. Read the position after it has run and
		// any smooth scroll it started has had time to finish.
		chromedp.Poll[chromedp.Void](`document.querySelector('#sidebar-nav .toc-link.active') !== null`,
			chromedp.WithPollingTimeout(5*time.Second)),
		chromedp.Sleep(800*time.Millisecond),
		evalInto(`document.getElementById('left-sidebar').scrollTop`, &restored),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatal(err)
	}
	// Layout on load may nudge it by a few pixels; before the fix it was 0.
	if restored < 250 {
		t.Errorf("sidebar scrollTop after reload = %v, want about 300", restored)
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
