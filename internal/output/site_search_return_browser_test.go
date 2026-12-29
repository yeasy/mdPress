package output

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// Before the index arrives, Return opens an exact title from the menu or
// waits for a body match. A generated number must not demote the exact title.
func TestSearchKeepsAnEarlyReturn(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Number: "第一章", Title: "故障排查指南", Filename: "one.html", Content: `<p>开头。</p>`})
	gen.AddChapter(SiteChapter{Number: "第二章", Title: "故障排查", Filename: "two.html", Content: `<p>远处的向量。</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	for _, query := range []string{"故障排查", "向量"} {
		t.Run(query, func(t *testing.T) {
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/search-index.json" {
					<-release
				}
				files.ServeHTTP(w, r)
			}))
			defer srv.Close()
			ctx := newBrowser(t)
			err := chromedp.Do(ctx, chromedp.EmulateViewport(1200, 800), chromedp.Navigate(srv.URL+"/one.html"),
				chromedp.WaitReady(chromedp.CSS(".reader-bookmark")),
				browsertest.Keys("/"), waitUntil(`!!document.querySelector('.search-inline[open]')`),
				browsertest.Keys(query), browsertest.Keys(kb.Enter))
			if err == nil && query == "故障排查" {
				err = chromedp.Do(ctx, waitUntil(`!document.querySelector('.search-inline[open]')`))
			}
			close(release)
			if err != nil {
				t.Fatal(err)
			}
			if err := chromedp.Do(ctx, waitUntil(`location.pathname === '/two.html' && !document.querySelector('.search-inline[open]')`)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The top-level menu only offers a partial title. Return must wait until
// either the missing branch or the full index supplies the exact chapter.
func TestSiteSearchWaitsForHiddenChapter(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "前言", Filename: "intro.html", Content: "<p>开头。</p>"})
	gen.AddChapter(SiteChapter{Title: "故障排查指南", Filename: "guide.html", Content: "<p>指南。</p>"})
	part := SiteChapter{Title: "附录", Filename: "appendix.html", Content: "<p>附录。</p>",
		Children: []SiteChapter{{Title: "故障排查", Number: "1.1", Filename: "help.html", Content: "<p>帮助。</p>"}}}
	for i := range 100 {
		part.Children = append(part.Children, SiteChapter{Title: fmt.Sprintf("条目 %d", i), Filename: fmt.Sprintf("item%d.html", i)})
	}
	gen.AddChapter(part)
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	for _, first := range []string{"index", "menu", "failed-index", "visible"} {
		t.Run(first, func(t *testing.T) {
			index, menu := make(chan struct{}), make(chan struct{})
			releaseIndex := sync.OnceFunc(func() { close(index) })
			releaseMenu := sync.OnceFunc(func() { close(menu) })
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/search-index.json" {
					<-index
					if first == "failed-index" {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
				} else if strings.HasPrefix(r.URL.Path, "/assets/contents-") {
					<-menu
				}
				files.ServeHTTP(w, r)
			}))
			defer srv.Close()
			defer releaseIndex()
			defer releaseMenu()
			ctx := newBrowser(t)
			if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/intro.html"),
				waitUntil(`!!document.querySelector('.sidebar-nav [data-lazy]')`),
			); err != nil {
				t.Fatal(err)
			}
			if first == "visible" {
				if err := chromedp.Do(ctx,
					chromedp.Evaluate[chromedp.Void](`openSearch('故障排查指南')`), browsertest.Keys(kb.Enter),
					waitUntil(`location.pathname === '/guide.html' && !document.querySelector('.search-inline[open]')`),
				); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err := chromedp.Do(ctx,
				chromedp.Evaluate[chromedp.Void](`openSearch('故障排查')`), browsertest.Keys(kb.Enter),
				chromedp.Evaluate[chromedp.Void](`if (!document.querySelector('.search-inline[open]')) throw Error('opened a partial title')`),
			); err != nil {
				t.Fatal(err)
			}
			if first != "menu" {
				releaseIndex()
			}
			if first == "failed-index" {
				if err := chromedp.Do(ctx, waitUntil(`document.querySelector('.search-status').textContent === __ui.searchUnavailable`)); err != nil {
					t.Fatal(err)
				}
			}
			if first != "index" {
				releaseMenu()
			}
			if err := chromedp.Do(ctx, waitUntil(`location.pathname === '/help.html' && !document.querySelector('.search-inline[open]')`)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A result in the current chapter need not change the URL. It must still
// create a separate visit, so Back keeps the reader in the book.
func TestSiteSearchBackWithinChapter(t *testing.T) {
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	dir := t.TempDir()
	gen.AddChapter(SiteChapter{Title: "用法", Filename: "guide.html", Content: "<h1>用法</h1>" +
		strings.Repeat("<p>正文。</p>", 120) + "<p>最后一段。</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	ctx := newBrowser(t)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 760), chromedp.Navigate(srv.URL+"/guide.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-bookmark")),
		chromedp.Evaluate[chromedp.Void](`window.scrollTo({top: 680, behavior: 'instant'}); openSearch('最后一段')`),
		chromedp.Click(chromedp.CSS(".search-results:not([inert]) .search-result")),
		waitUntil(`window.scrollY > 2400 && CSS.highlights.has('mdpress-search-current')`),
		chromedp.Evaluate[chromedp.Void](`history.back()`),
		waitUntil(`location.pathname === '/guide.html' && Math.abs(window.scrollY - 680) <= 1`),
	); err != nil {
		t.Fatal(err)
	}
}
