package renderer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chromedp/chromedp"
)

// In a dark code theme, plain words of code had the page's dark text color on
// the theme's dark ground. Every block stands on that ground, in every mode.
func TestStandaloneDarkCodeTheme(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	thm := newTestTheme(t)
	thm.CodeTheme = "dracula"
	r, err := NewStandaloneHTMLRenderer(newTestConfig(), thm)
	if err != nil {
		t.Fatal(err)
	}
	html, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{{Title: "A", ID: "a",
		Content: `<pre class="chroma"><code class="language-go"><span class="cl"><span class="nx">plain</span></span></code></pre><pre><code>none</code></pre>`}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.html")
	if err := os.WriteFile(path, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx, chromedp.Navigate("file://"+path), chromedp.WaitReady(chromedp.CSS("pre code"))); err != nil {
		t.Fatal(err)
	}
	const want = "rgb(40, 42, 54) rgb(248, 248, 242)"
	for _, mode := range []string{"light", "warm", "dark"} {
		got, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`(() => {
			document.documentElement.dataset.theme = '`+mode+`';
			return [...document.querySelectorAll('.nx, pre:not(.chroma) code')].map(el =>
				getComputedStyle(el.closest('pre')).backgroundColor + ' ' + getComputedStyle(el).color);
		})()`))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0] != want || got[1] != want {
			t.Errorf("%s: %q, want %q", mode, got, want)
		}
	}
}
