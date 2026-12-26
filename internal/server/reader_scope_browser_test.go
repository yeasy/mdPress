package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/output"
)

// Even identical books can be different projects. Reuse a single origin
// for a static site, two local previews, and the original preview restarted.
func TestLocalPreviewReaderScope(t *testing.T) {
	project := func() string {
		dir := t.TempDir()
		g := output.NewSiteGenerator(output.SiteMeta{Title: "Course notes", Language: "en", Version: "1"})
		g.AddChapter(output.SiteChapter{Title: "First", Filename: "first.html", Content: "<p>Introduction</p>"})
		g.AddChapter(output.SiteChapter{Title: "Last", Filename: "last.html", Content: "<p>Exercises</p>"})
		if err := g.Generate(filepath.Join(dir, "_book")); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	first, second := project(), project()
	preview := func(dir string) http.Handler {
		out := filepath.Join(dir, "_book")
		s := NewServer("127.0.0.1", 0, dir, out, nil)
		return s.injectLiveReload(http.FileServer(http.Dir(out)))
	}
	handlers := []http.Handler{http.FileServer(http.Dir(filepath.Join(first, "_book"))), preview(first), preview(second), preview(first)}
	var active atomic.Int32
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlers[active.Load()].ServeHTTP(w, r)
	}))
	defer httpServer.Close()
	ctx := liveReloadBrowser(t)
	visit := func(index int32, page, script string) {
		t.Helper()
		active.Store(index)
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(1440, 900),
			chromedp.Navigate(httpServer.URL+"/"+page+".html"),
			chromedp.WaitReady(chromedp.CSS("#reader-notes")),
			chromedp.Evaluate[chromedp.Void](script),
		); err != nil {
			t.Fatalf("visit %d: %v", index, err)
		}
	}
	// A bookmark in the old, unscoped format. The preview must ask before
	// adopting it, preserve it in storage and never show it in book two.
	visit(0, "first", `
		if (document.documentElement.dataset.readerProject) throw Error('marker in published HTML');
		mdpressNotes.bookmark();
	`)
	visit(1, "first", `
		if (mdpressNotes.isBookmarked()) throw Error('adopted notes without confirmation');
		mdpressNotes.list();
		[...document.querySelectorAll('#reader-panel button')].find(b => b.textContent === 'Import earlier notes').click();
		if (!mdpressNotes.isBookmarked()) throw Error('missing imported bookmark');
	`)
	visit(1, "last", `document.querySelector('.sidebar-close').click()`)
	visit(2, "first", `
		if (mdpressNotes.isBookmarked() || document.body.classList.contains('sidebar-collapsed')) throw Error('shared state');
		window.openSearch();
		if (document.querySelector('.search-results').textContent.includes('Last')) throw Error('shared history');
	`)
	visit(3, "first", `
		if (!mdpressNotes.isBookmarked() || !document.body.classList.contains('sidebar-collapsed')) throw Error('lost state');
		mdpressNotes.bookmark();
	`)
	visit(0, "first", `if (!mdpressNotes.isBookmarked()) throw Error('removed original bookmark')`)

	for _, remote := range []string{"127.0.0.1:56812", "192.0.2.20:56812"} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1/first.html", nil)
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		handlers[1].ServeHTTP(w, r)
		page := w.Body.String()
		if strings.Contains(page, first) || strings.Contains(page, `data-reader-project="`) != strings.HasPrefix(remote, "127.") {
			t.Errorf("project identity must be opaque and limited to local previews (%s)", remote)
		}
	}
}
