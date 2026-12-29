package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/pdf"
)

func TestPublishCheckOutlineBrowser(t *testing.T) {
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
	var attempts atomic.Int32
	s := NewServer("127.0.0.1", 0, "", "", discardLogger())
	s.Editor = &SourceEditor{}
	s.PublishCheck = func(context.Context) (PublishReview, error) {
		if attempts.Load() > 1 {
			return PublishReview{}, nil
		}
		return PublishReview{Issues: []PublishIssue{{Severity: "warning", File: "notes.md", Message: "Unlisted chapter", Kind: "unlisted-chapter", OutlineSource: "book.yaml"}}}, nil
	}
	s.PublishedPage = func(file string) string {
		if file != "notes.md" || attempts.Load() < 2 {
			t.Errorf("lookup of unpublished chapter %q", file)
		}
		return "published/field-guide.html"
	}
	s.ReadOutline = func(context.Context) (*config.EditableOutline, error) {
		revision := "original"
		if attempts.Load() > 0 {
			revision = "current"
		}
		return &config.EditableOutline{Source: "book.yaml", Revision: revision,
			Chapters: []config.OutlineChapter{{File: "end.md", Title: "Last"}},
			Unlisted: []config.OutlineChapter{{File: "notes.md", Title: "Notes"}}}, nil
	}
	s.AddOutlineChapter = func(_ context.Context, req config.AddOutlineChapterRequest) error {
		if attempts.Add(1) == 1 {
			return config.ErrOutlineConflict
		}
		if req.File != "notes.md" || req.Title != "Field guide" || req.Before != "end.md" || req.Revision != "current" {
			t.Errorf("form after reloading the outline submitted %+v", req)
		}
		return nil
	}
	mux := http.NewServeMux()
	s.registerPublishCheck(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<!doctype html><html lang=zh-CN><body><div class=header-right></div>"+publishCheckAssets+"</body></html>")
	})
	host := httptest.NewServer(mux)
	defer host.Close()
	click := func(query string) chromedp.Action[chromedp.Void] { return chromedp.Click(chromedp.CSS(query)) }
	if err := chromedp.Do(ctx, chromedp.Navigate(host.URL), click("#mdpress-publish-check-trigger"), click(".publish-check-add"),
		chromedp.Poll[chromedp.Void](`document.querySelector('input[name=title]')?.value === 'Notes' &&
			document.querySelector('#mdpress-publish-check-issues li p')?.textContent.includes('未列入目录') &&
			getComputedStyle(document.querySelector('.publish-check-add')).display === 'none'`),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const f = document.querySelector('.publish-outline-form');
			f.elements.title.value = 'Field guide';
			f.elements.position.value = 'before';
			f.elements.position.dispatchEvent(new Event('change'));
		})()`),
		click(".publish-outline-form [type=submit]"), click(".outline-reload"),
		chromedp.Poll[chromedp.Void](`document.querySelector('.publish-outline-form fieldset')?.disabled === false`),
		click(".publish-outline-form [type=submit]"),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-publish-check-status')?.dataset.state === 'clean' &&
			document.querySelector('#mdpress-publish-check-feedback')?.textContent.includes('已将 notes.md 加入 book.yaml') &&
			document.querySelector('#mdpress-publish-check-feedback a')?.textContent === '打开《Field guide》' &&
			document.querySelector('#mdpress-publish-check-feedback a')?.pathname === '/published/field-guide.html'`)); err != nil {
		t.Fatal(err)
	}
}
