package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/internal/pdf"
)

// A CSS-only rebuild renames the hashed site stylesheet and drops the old
// file, so the page must pick up the new href rather than re-request the old.
func TestLiveReloadCSSUpdateFollowsRenamedStylesheet(t *testing.T) {
	if testing.Short() {
		t.Skip("browser test skipped in short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chrome/Chromium unavailable: %v", err)
	}
	browser, closeBrowser := chromedp.NewContext(t.Context())
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(browser, 30*time.Second)
	defer cancel()
	if err := chromedp.Do(ctx); err != nil {
		t.Skipf("Chrome/Chromium failed to start: %v", err)
	}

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
	if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](cssVar+` === '1' && document.querySelectorAll('link[rel=stylesheet]').length === 1`)); err != nil {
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
