package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/internal/pdf"
)

func TestPublishCheckFixBrowser(t *testing.T) {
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
	var mu sync.Mutex
	var applied []string
	s := NewServer("127.0.0.1", 0, "", "", discardLogger())
	s.Editor = &SourceEditor{}
	s.PublishCheck = func(context.Context) (PublishReview, error) {
		mu.Lock()
		defer mu.Unlock()
		var issues []PublishIssue
		if !strings.Contains(strings.Join(applied, " "), "b/one.md") {
			issues = append(issues, PublishIssue{Kind: "link-target", Severity: "error", File: "intro.md", Line: 5,
				Message: "Markdown link target is outside the build graph: one.md",
				Fixes: []PublishFix{
					{ID: "a", File: "intro.md", Line: 5, From: "one.md", To: "a/one.md"},
					{ID: "b", File: "intro.md", Line: 5, From: "one.md", To: "b/one.md"},
				}})
		}
		if !strings.Contains(strings.Join(applied, " "), "author=") {
			issues = append(issues, PublishIssue{Kind: "missing-author", Severity: "warning",
				Message: "Missing author (book.author) (recommended)",
				Fixes:   []PublishFix{{ID: "author", File: "book.yaml", Input: "author"}}})
		}
		return PublishReview{Issues: issues}, nil
	}
	s.ApplyPublishFix = func(_ context.Context, id, value string) error {
		mu.Lock()
		defer mu.Unlock()
		if id == "author" && !strings.Contains(strings.Join(applied, " "), "stale") {
			applied = append(applied, "stale")
			return ErrPublishFixStale
		}
		if id == "b" {
			id = "b/one.md"
		}
		applied = append(applied, id+"="+value)
		return nil
	}
	mux := http.NewServeMux()
	s.registerPublishCheck(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<!doctype html><html lang=zh-CN><body><div class=header-right></div>"+publishCheckAssets+"</body></html>")
	})
	host := httptest.NewServer(mux)
	defer host.Close()
	feedback := func(text string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-publish-check-feedback').textContent.includes(` + "`" + text + "`" + `) &&
			document.querySelector('#mdpress-publish-check-status').dataset.state !== 'pending'`)
	}
	submitAuthor := chromedp.Evaluate[chromedp.Void](`(() => {
		const form = document.querySelector('.publish-check-input');
		form.querySelector('input').value = ' Ada ';
		form.requestSubmit();
	})()`)
	if err := chromedp.Do(ctx, chromedp.Navigate(host.URL), chromedp.Click(chromedp.CSS("#mdpress-publish-check-trigger")),
		// Two plausible targets are offered as a choice, each naming its path.
		chromedp.Poll[chromedp.Void](`(() => {
			const fixes = document.querySelector('.publish-check-fixes');
			return fixes?.textContent === '可能是：a/one.mdb/one.md' && fixes.querySelectorAll('button').length === 2;
		})()`),
		chromedp.Click(chromedp.CSS(".publish-check-fix:nth-of-type(2)")),
		feedback("已修改 intro.md 第 5 行：one.md → b/one.md"),
		chromedp.Poll[chromedp.Void](`document.querySelectorAll('#mdpress-publish-check-issues li').length === 1 &&
			document.activeElement.matches('.publish-check-rerun')`),
		// A fix planned against older source is refused and the list refreshed.
		submitAuthor,
		feedback("源文件在检查后有改动"),
		submitAuthor,
		feedback("已在 book.yaml 中写入作者"),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-publish-check-status').textContent === '未发现源文件问题。'`),
	); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(applied, " "); got != "b/one.md= stale author=Ada" {
		t.Fatalf("applied %q", got)
	}
}
