package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/yeasy/mdpress/internal/browsertest"
	"github.com/yeasy/mdpress/internal/pdf"
)

func liveReloadBrowser(t *testing.T) context.Context {
	t.Helper()
	if testing.Short() {
		t.Skip("browser test skipped in short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chrome/Chromium unavailable: %v", err)
	}
	options := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	if executable := os.Getenv("MDPRESS_CHROME_PATH"); executable != "" {
		options = append(options, chromedp.ExecPath(executable))
	} else if executable := os.Getenv("CHROME_BIN"); executable != "" {
		options = append(options, chromedp.ExecPath(executable))
	}
	allocator, closeAllocator := chromedp.NewExecAllocator(t.Context(), options...)
	t.Cleanup(closeAllocator)
	browser, closeBrowser := chromedp.NewContext(allocator)
	t.Cleanup(closeBrowser)
	ctx, cancel := context.WithTimeout(browser, 30*time.Second)
	t.Cleanup(cancel)
	if err := chromedp.Do(ctx); err != nil {
		t.Skipf("Chrome/Chromium failed to start: %v", err)
	}
	return ctx
}

// A CSS-only rebuild renames the hashed site stylesheet and drops the old
// file, so the page must pick up the new href rather than re-request the old.
func TestLiveReloadCSSUpdateFollowsRenamedStylesheet(t *testing.T) {
	ctx := liveReloadBrowser(t)

	s := NewServer("127.0.0.1", 0, "", "", discardLogger())
	var build atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/__mdpress_ws", s.handleWebSocket)
	mux.HandleFunc("/assets/", func(w http.ResponseWriter, r *http.Request) {
		// Only the current build's stylesheet exists.
		want := fmt.Sprintf("/assets/site-%d.css", build.Load())
		if r.URL.Path != want {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/css")
		_, _ = fmt.Fprintf(w, "body { --build: %d; }", build.Load())
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, fmt.Sprintf(`<!doctype html><html><head><link rel="stylesheet" href="assets/site-%d.css"></head><body><p>x</p>`, build.Load())+s.liveReloadScript()+"</body></html>")
	})
	host := httptest.NewServer(mux)
	defer host.Close()

	cssVar := `getComputedStyle(document.body).getPropertyValue('--build').trim()`
	if err := chromedp.Do(ctx, chromedp.Navigate(host.URL),
		chromedp.Evaluate[chromedp.Void](`window.__marker = 1`),
		chromedp.Poll[chromedp.Void](cssVar+` === '0' && document.querySelector('#mdpress-serve-panel [data-field="ws"]')?.textContent === 'connected'`)); err != nil {
		t.Fatal(err)
	}
	build.Store(1)
	s.notifyCSSUpdate()
	if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](cssVar+` === '1' && document.querySelectorAll('link[rel=stylesheet]').length === 1 &&
		document.querySelector('#mdpress-serve-panel [data-field="status"]').textContent === 'Styles updated' &&
		document.querySelector('#mdpress-serve-status').getClientRects().length === 0`)); err != nil {
		t.Fatal(err)
	}
	links, err := chromedp.Run(ctx, chromedp.Evaluate[string](`Array.from(document.querySelectorAll('link[rel=stylesheet]')).map(l => new URL(l.href).pathname).join(',') + '|' + window.__marker`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(links, "/assets/site-1.css|") {
		t.Fatalf("stylesheets after css-update = %q, want only the new one", links)
	}
	if !strings.HasSuffix(links, "|1") {
		t.Fatalf("css-update reloaded the page: %q", links)
	}
}

func TestLiveReloadKeepsRoutineRebuildsInDevPanel(t *testing.T) {
	ctx := liveReloadBrowser(t)
	s := NewServer("127.0.0.1", 0, "", "", discardLogger())
	var build atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/__mdpress_ws", s.handleWebSocket)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><main>Build %d</main>%s`, build.Load(), s.liveReloadScript())
	})
	host := httptest.NewServer(mux)
	defer host.Close()

	const connected = `document.querySelector('#mdpress-serve-panel [data-field="ws"]')?.textContent === 'connected'`
	const panelStatus = `document.querySelector('#mdpress-serve-panel [data-field="status"]')?.textContent`
	const quiet = `document.querySelector('#mdpress-serve-status')?.getClientRects().length === 0`
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 844), chromedp.Navigate(host.URL),
		chromedp.Poll[chromedp.Void](connected)); err != nil {
		t.Fatalf("open live preview: %v", err)
	}
	s.notifyBuildStart()
	if err := chromedp.Do(ctx,
		chromedp.Poll[chromedp.Void](panelStatus+` === 'Rebuilding…' && `+quiet)); err != nil {
		t.Fatalf("keep rebuild progress in the Dev panel: %v", err)
	}
	build.Store(1)
	if _, err := chromedp.RunResponse(ctx, func(context.Context, *chromedp.Target) (chromedp.Void, error) {
		s.notifyClients()
		return chromedp.Void{}, nil
	}); err != nil {
		t.Fatalf("wait for the automatic reload: %v", err)
	}
	if err := chromedp.Do(ctx,
		chromedp.Poll[chromedp.Void](`document.querySelector('main')?.textContent === 'Build 1' && `+connected+` && `+
			panelStatus+` === 'Rebuild complete' && `+quiet),
		chromedp.Click(chromedp.CSS("#mdpress-serve-panel-toggle")),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-panel').getClientRects().length === 1 && `+
			panelStatus+` === 'Rebuild complete'`),
		chromedp.Click(chromedp.CSS("#mdpress-serve-panel-toggle"))); err != nil {
		t.Fatalf("reload quietly and retain the status in Dev: %v", err)
	}

	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.__mdpressLiveReload = () => new Promise(resolve => {
		window.__finishReload = () => { document.querySelector('main').textContent = 'Build 2'; resolve(); };
	});`)); err != nil {
		t.Fatal(err)
	}
	s.notifyClients()
	if err := chromedp.Do(ctx,
		chromedp.Poll[chromedp.Void](`window.__finishReload && document.querySelector('main').textContent === 'Build 1' && `+
			panelStatus+` === 'Refreshing preview…' && `+quiet),
		chromedp.Evaluate[chromedp.Void](`window.__finishReload()`),
		chromedp.Poll[chromedp.Void](`document.querySelector('main').textContent === 'Build 2' && `+
			panelStatus+` === 'Content updated' && `+quiet)); err != nil {
		t.Fatalf("report the in-place update after the page refreshes: %v", err)
	}

	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.__mdpressEditorActive = () => true;
		document.addEventListener('editor-preview-reload', e => window.__editorEvent = e.detail.type);`)); err != nil {
		t.Fatal(err)
	}
	build.Store(3)
	s.notifyClients()
	if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`window.__editorEvent === 'reload' && `+quiet+
		` && document.querySelector('main')?.textContent === 'Build 2'`)); err != nil {
		t.Fatalf("defer a quiet reload while editing: %v", err)
	}

	s.notifyBuildError("chapter.md: could not render the chapter")
	if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](`(() => {
		const card = document.querySelector('#mdpress-serve-status');
		const rect = card.getBoundingClientRect();
		return window.__editorEvent === 'error' && rect.width > 0 && rect.width < innerWidth &&
			rect.top > innerHeight / 2 && rect.bottom < innerHeight &&
			card.querySelector('[role=alert]').textContent === 'Build failed' &&
			!card.querySelector('details').open;
	})()`)); err != nil {
		t.Fatalf("show the compact error card with details folded: %v", err)
	}
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#mdpress-serve-status summary').focus()`),
		browsertest.Keys(kb.Enter),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-status details').open &&
			document.querySelector('#mdpress-serve-status pre').innerText.includes('chapter.md')`)); err != nil {
		t.Fatalf("open error details with the keyboard: %v", err)
	}
	if err := chromedp.Do(ctx,
		chromedp.Click(chromedp.CSS("#mdpress-serve-status .dismiss")),
		chromedp.Poll[chromedp.Void](quiet+` && document.activeElement.id === 'mdpress-serve-panel-toggle'`)); err != nil {
		t.Fatalf("dismiss the compact error card: %v", err)
	}
}
