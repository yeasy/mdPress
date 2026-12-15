package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestPageLinkTitlesNameTheChapterOfARepeatedTitle(t *testing.T) {
	summary := func(file, number string) []SiteChapter {
		return []SiteChapter{{Title: "Summary", Filename: file, Number: number}}
	}
	got := pageLinkTitles([]SiteChapter{
		{Title: "第八章：多智能体协作", Filename: "8.html", Children: summary("8s.html", "")},
		{Title: "Chapter 9: Evals", Filename: "9.html", Children: summary("9s.html", "")},
		{Title: "Operations", Filename: "10.html", Children: summary("10s.html", "")},
		{Title: "Autonomy", Number: "Chapter 11", Filename: "11.html", Children: summary("11s.html", "")},
		{Title: "Teams", Number: "Chapter 12", Filename: "12.html", Children: summary("12s.html", "12.1")},
		{Title: "Part-time work", Filename: "13.html", Children: summary("13s.html", "")},
	})
	for file, want := range map[string]string{
		"8.html":   "第八章：多智能体协作",
		"8s.html":  "第八章 · Summary",
		"9s.html":  "Chapter 9 · Summary",
		"10s.html": "Operations · Summary",
		"11s.html": "Chapter 11 · Summary",
		"12s.html": "Summary",
		"13s.html": "Part-time work · Summary",
	} {
		if got[file] != want {
			t.Errorf("%s: got %q, want %q", file, got[file], want)
		}
	}
	// A page the caller left unnamed still needs its own title on the link.
	if got := pageTurnTitle(SiteChapter{Title: "Loose", Filename: "page_3.html"}, got); got != "Loose" {
		t.Errorf("unnamed page: got %q", got)
	}
}

// The previous page and the page count share the row under the next page, and
// a long title never pushes the count off it.
func TestPageEndLeadsWithTheNextPage(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	long := strings.Repeat("A very long chapter title ", 8)
	gen.AddChapter(SiteChapter{Title: long, Filename: "a.html", Content: "<p>First.</p>"})
	gen.AddChapter(SiteChapter{Title: "B", Filename: "b.html", Content: "<p>Text.</p>"})
	gen.AddChapter(SiteChapter{Title: "C", Filename: "c.html", Content: "<p>Last.</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	for _, width := range []int64{320, 1280} {
		var problem string
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(width, 900),
			chromedp.Navigate(srv.URL+"/b.html"),
			chromedp.WaitVisible(chromedp.CSS(".page-count")),
			evalInto(`(() => {
				const box = s => document.querySelector(s).getBoundingClientRect();
				const hit = s => { const b = box(s); return document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2)?.closest(s); };
				const next = box('.page-nav .next'), prev = box('.page-nav .prev'), count = box('.page-count');
				if (document.documentElement.scrollWidth > innerWidth) return 'page scrolls sideways';
				if (prev.top < next.bottom) return 'next page is not first';
				if (Math.abs(prev.top - count.top) > 1) return 'page count is not on the previous-page row';
				if (prev.right > count.left) return 'previous page runs into the page count';
				if (Math.abs(count.right - next.right) > 1) return 'page count does not line up with the next page';
				if (!hit('.page-nav .prev')) return 'the previous page is covered';
				return '';
			})()`, &problem)); err != nil {
			t.Fatal(err)
		}
		if problem != "" {
			t.Errorf("at %d px: %s", width, problem)
		}
	}
}
