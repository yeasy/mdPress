package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// Two books previewed at once are on two ports, which a browser keeps apart.
// The choice between two pages and one holds for both.
func TestSiteKeepsTwoPagesOnEveryLocalPort(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "原理", Filename: "index.html",
		Content: `<h1>原理</h1>` + strings.Repeat(`<p>分布式系统需要在一致性与可用性之间权衡，数据库索引能够显著提升查询性能。</p>`, 60)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	var ports [2]string
	for i := range ports {
		srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
		defer srv.Close()
		ports[i] = srv.URL + "/index.html"
	}
	paged := func(on bool) chromedp.Action[chromedp.Void] {
		want := `document.documentElement.classList.contains('two-pages')`
		if !on {
			want = `document.readyState === 'complete' && window.__setPages && !` + want
		}
		return chromedp.Poll[chromedp.Void](want, chromedp.WithPollingTimeout(5*time.Second))
	}
	choose := chromedp.Evaluate[chromedp.Void](`document.getElementById('mdpress-pages').click()`)
	for _, step := range []struct {
		name    string
		actions []chromedp.Action[chromedp.Void]
	}{
		{"one page at first", []chromedp.Action[chromedp.Void]{chromedp.EmulateViewport(1440, 900), chromedp.Navigate(ports[0]), paged(false)}},
		{"a choice made before there was a cookie", []chromedp.Action[chromedp.Void]{
			chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`), chromedp.Reload(), paged(true)}},
		{"two pages on the other port", []chromedp.Action[chromedp.Void]{chromedp.Navigate(ports[1]), paged(true)}},
		{"back to one page there", []chromedp.Action[chromedp.Void]{choose, paged(false)}},
		{"one page on the first port", []chromedp.Action[chromedp.Void]{chromedp.Navigate(ports[0]), paged(false)}},
		{"two pages again", []chromedp.Action[chromedp.Void]{choose, paged(true), chromedp.Navigate(ports[1]), paged(true)}},
	} {
		if err := chromedp.Do(ctx, step.actions...); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
	}
}
