package renderer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chromedp/chromedp"
)

// A quote that opens with a bold label looks like an alert written as
// "> [!NOTE]", icon and all. Other quotes stay quotes.
func TestStandaloneLabeledQuotesAreAlerts(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	r, err := NewStandaloneHTMLRenderer(newTestConfig(), newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	html, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{{Title: "A", ID: "a", Content: `
		<blockquote><p><strong>注意</strong>：先保存。</p><p>再关闭。</p></blockquote>
		<blockquote><p><strong>Danger:</strong> Hot.</p></blockquote>
		<blockquote><p><strong>提示</strong></p><p>正文。</p></blockquote>
		<blockquote><p>请<strong>注意</strong>安全。</p></blockquote>`}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx, chromedp.Navigate("file://"+path), chromedp.WaitReady(chromedp.CSS(".alert"))); err != nil {
		t.Fatal(err)
	}
	got, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`[...document.querySelectorAll('.chapter-content :is(.alert, blockquote)')].map(el =>
		[el.className, el.querySelectorAll('.alert-title > svg.alert-icon path').length, ...[...el.querySelectorAll('p')].map(p => p.textContent)].join('|'))`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"alert alert-note|1|注意|先保存。|再关闭。", "alert alert-caution|1|Danger|Hot.", "alert alert-tip|1|提示|正文。", "|0|请注意安全。"}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %q, want %q", got[i], want[i])
		}
	}
}
