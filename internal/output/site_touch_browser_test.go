package output

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// touchSite serves a chapter with links and returns its address.
func touchSite(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "发布工程概论", Filename: "one.html", Content: `<h1 id="one">发布工程概论</h1>` +
		`<p>本章先介绍<a href="two.html">版本号的含义</a>、<a href="two.html#b">依赖版本的选择</a>，以及如何用<a href="two.html#c">锁文件</a>固定选定的版本，再讨论哪些服务应该<a href="two.html#d">一起发布</a>，最后说明站点之间的差异应当写在哪里、由谁来维护，以及怎样在上线之前逐项核对。</p>`})
	gen.AddChapter(SiteChapter{Title: "版本", Filename: "two.html", Content: `<h1 id="two">版本</h1><h2 id="b">乙</h2><p>乙。</p><h2 id="c">丙</h2><p>丙。</p><h2 id="d">丁</h2><p>丁。</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	return srv.URL + "/one.html"
}

// TestButtonsAnswerAFinger taps around the middle of each button: Apple asks
// for 44 points, whatever the size of the icon. Nothing may run over the page,
// though the previews of links bring buttons into lines already chosen.
func TestButtonsAnswerAFinger(t *testing.T) {
	ctx, url := newBrowser(t), touchSite(t)
	for _, width := range []int64{390, 760, 820} {
		var small, bookmarked string
		var wide float64
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(width, 900, chromedp.EmulateMobile, chromedp.EmulateTouch),
			chromedp.Navigate(url), waitUntil(`document.querySelector('.reader-bookmark') && document.querySelector('.reader-preview-toggle')`),
			chromedp.Sleep(300*time.Millisecond),
			evalInto(`document.documentElement.scrollWidth`, &wide),
			evalInto(`(() => {
				document.querySelector('.header-more-btn').click();
				const small = [];
				const probe = (button, across, down) => {
					const box = button.getBoundingClientRect();
					if (!box.width || box.left < 0) return;
					const x = box.left + box.width / 2, y = box.top + box.height / 2;
					for (const [dx, dy] of [[0, 0], [-across, 0], [across, 0], [0, -down], [0, down]]) {
						if (button.contains(document.elementFromPoint(x + dx, y + dy))) continue;
						small.push((button.getAttribute('aria-label') || button.className) + ' at ' + dx + ',' + dy);
						return;
					}
				};
				document.querySelectorAll('.header-right > button, .header-more-btn, .header-more-menu button, .sidebar-close').forEach(b => probe(b, 21, 21));
				document.querySelectorAll('.nav-toggle').forEach(b => probe(b, 17, 17));
				document.querySelector('.header-more-btn').click();
				document.querySelectorAll('.reader-bookmark').forEach(b => probe(b, 21, 21));
				if (!matchMedia('(pointer: coarse)').matches) small.push('no touch screen');
				return small.join('; ');
			})()`, &small),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const box = document.querySelector('.reader-bookmark').getBoundingClientRect();
				document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2).closest('button')?.click();
			})()`),
			chromedp.Sleep(200*time.Millisecond),
			evalInto(`document.querySelector('.reader-bookmark').getAttribute('aria-pressed')`, &bookmarked),
			chromedp.Evaluate[chromedp.Void](`localStorage.clear()`),
		); err != nil {
			t.Fatal(err)
		}
		if small != "" {
			t.Errorf("at %dpx a finger misses: %s", width, small)
		}
		if bookmarked != "true" {
			t.Errorf("at %dpx a tap on the bookmark does nothing", width)
		}
		if wide > float64(width) {
			t.Errorf("the page is %.0fpx wide on a screen of %dpx", wide, width)
		}
	}
}

// TestIncreaseContrastOutranksTheTheme: the colors of a book's theme are its
// own only until the reader's system asks for more contrast.
func TestIncreaseContrastOutranksTheTheme(t *testing.T) {
	ctx, url := newBrowser(t), touchSite(t)
	read := func(contrast, scheme string) string {
		var got string
		if err := chromedp.Do(ctx,
			chromedp.Func(func(c context.Context, target *chromedp.Target) error {
				_, err := cdp.Call(c, target, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
					Features: []*emulation.MediaFeature{{Name: "prefers-contrast", Value: contrast}},
				})
				return err
			}),
			chromedp.Navigate(url),
			chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-theme', '`+scheme+`')`),
			chromedp.Navigate(url),
			evalInto(`['--color-link', '--color-border', '--reader-muted'].map(name => getComputedStyle(document.documentElement).getPropertyValue(name).trim()).join(' ')`, &got),
		); err != nil {
			t.Fatal(err)
		}
		return got
	}
	for scheme, want := range map[string]string{
		"light": "#1c4070 #7d8a97 #33404e", "dark": "#b9d6fb #7c8fa4 #cfd8e1", "warm": "#1d4a2f #748561 #333d2d",
	} {
		if got := read("more", scheme); got != want {
			t.Errorf("%s with more contrast: %s, want %s", scheme, got, want)
		}
		if got := read("no-preference", scheme); strings.Contains(got, strings.Fields(want)[2]) {
			t.Errorf("%s without it: %s", scheme, got)
		}
	}
}
