package output

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// A live-reload content swap detaches every heading; scroll-spy has to follow
// the new ones or it keeps reporting whatever the detached nodes say.
func TestSiteLiveReloadKeepsScrollSpy(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	filler := strings.Repeat("<p>Body text that takes up room on the page.</p>", 60)
	gen := NewSiteGenerator(SiteMeta{Title: "Spy", Language: "en-US"})
	gen.AddChapter(SiteChapter{Title: "Start", Filename: "start.html", Content: `<h1>Start</h1><p>x</p>`})
	gen.AddChapter(SiteChapter{
		Title:    "Intro",
		Filename: "intro.html",
		Content: `<h1 id="intro">Intro</h1>` + filler + `<h2 id="alpha">Alpha</h2>` + filler +
			`<h2 id="beta">Beta</h2>` + filler + `<h2 id="gamma">Gamma</h2>` + filler,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	// The generated sidebar lists no in-page headings, so add some for the
	// scroll-spy to mark; a client-side visit to the chapter picks them up.
	active := ""
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/start.html"),
		chromedp.WaitReady(chromedp.CSS(`.sidebar-nav a[data-file="intro.html"]`)),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const chapter = document.querySelector('.sidebar-nav a[data-file="intro.html"]');
			for (const id of ['alpha', 'beta', 'gamma']) {
				const a = document.createElement('a');
				a.className = 'nav-item nav-heading';
				a.dataset.file = 'intro.html';
				a.dataset.target = id;
				a.href = 'intro.html#' + id;
				chapter.after(a);
			}
			chapter.click();
		})()`),
		chromedp.Poll[chromedp.Void](`location.pathname === '/intro.html' && !!document.querySelector('.content h2#beta')`),
		chromedp.Evaluate[chromedp.Void](`window.__mdpressLiveReload()`, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		// The headings have no place until the whole chapter is laid out.
		chromedp.Poll[chromedp.Void](`!document.querySelector('.page-rest')`),
		chromedp.Evaluate[chromedp.Void](`window.scrollTo(0, document.getElementById('beta').getBoundingClientRect().top + window.scrollY - 100)`),
		chromedp.Poll[chromedp.Void](`document.querySelector('.nav-heading.active')?.dataset.target === 'beta'`),
	); err != nil {
		_ = chromedp.Do(ctx, evalInto(`document.querySelector('.nav-heading.active')?.dataset.target || ''`, &active))
		t.Fatalf("scroll-spy after live reload: %v (active heading %q)", err, active)
	}
}

// Two books served from one origin keep their own reader state.
func TestSiteReaderStateIsPerBook(t *testing.T) {
	ctx := newBrowser(t)
	root := t.TempDir()
	for _, book := range []string{"a", "b"} {
		gen := NewSiteGenerator(SiteMeta{Title: "Book " + book, Language: "en-US"})
		gen.AddChapter(SiteChapter{Title: "Intro", Filename: "intro.html", Content: `<h1>Intro</h1><p>x</p>`})
		if err := gen.Generate(filepath.Join(root, book)); err != nil {
			t.Fatalf("Generate failed: %v", err)
		}
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(root)))
	defer srv.Close()

	var keys string
	var collapsed bool
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1400, 900),
		chromedp.Navigate(srv.URL+"/a/intro.html"),
		chromedp.WaitReady(chromedp.CSS(".sidebar-toggle")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.sidebar-toggle').click()`),
		evalInto(`Object.keys(localStorage).sort().join(',')`, &keys),
		chromedp.Navigate(srv.URL+"/b/intro.html"),
		chromedp.WaitReady(chromedp.CSS(".sidebar-toggle")),
		evalInto(`document.body.classList.contains('sidebar-collapsed')`, &collapsed),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"mdpress-sidebar-collapsed:/a/", "mdpress-recent-pages:/a/"} {
		if !strings.Contains(keys, want) {
			t.Errorf("book a stored %q, want %s", keys, want)
		}
	}
	if collapsed {
		t.Error("collapsing the sidebar in book a collapsed it in book b too")
	}
}

// A recent-pages entry is data from storage, so it must never become a
// script or data URL in the search results.
func TestSiteRecentPagesRejectScriptURLs(t *testing.T) {
	ctx := newBrowser(t)
	dir := browserTestSite(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var hrefs string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.WaitReady(chromedp.CSS(".search-input")),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-recent-pages:/', JSON.stringify([
			{title: 'bad', href: 'javascript:alert(1)'},
			{title: 'data', href: 'data:text/html,x'},
			{title: 'ok', href: 'cjk.html'}])); window.openSearch()`),
		chromedp.Poll[chromedp.Void](`document.querySelectorAll('.search-results .search-result').length === 3`),
		evalInto(`Array.from(document.querySelectorAll('.search-results .search-result')).map(a => a.getAttribute('href')).join(' ')`, &hrefs),
	); err != nil {
		t.Fatal(err)
	}
	if hrefs != "# # "+srv.URL+"/cjk.html" {
		t.Errorf("recent page hrefs = %q", hrefs)
	}
}

// A rebuild can affect the search index, the current chapter or the book
// shell independently. Ignore a response that raced with a new edit.
func TestSiteLiveReloadPreservesArticleAndUpdatesMenu(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	build := func(title, text string) {
		gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
		gen.AddChapter(SiteChapter{Title: "Start", Filename: "start.html", Content: "<h1>Start</h1>"})
		gen.AddChapter(SiteChapter{Title: "Read", Filename: "guide/read.html", Content: "<h1>Read</h1><p>Stay here.</p>"})
		gen.AddChapter(SiteChapter{Title: title, Filename: "other.html", Content: "<h1>" + title + "</h1><p>" + text + "</p>"})
		if err := gen.Generate(dir); err != nil {
			t.Fatal(err)
		}
	}
	build("Other", "original")
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	var deferred, kept, inPlace bool
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/start.html"),
		chromedp.WaitReady(chromedp.CSS("#reader-bookmark")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.nav-chapter[data-file="guide/read.html"]').click()`),
		chromedp.Poll[chromedp.Void](`location.pathname === '/guide/read.html' && !!document.querySelector('.content p')`),
		chromedp.Evaluate[chromedp.Void](`window.paragraph = document.querySelector('.content p'); openSearch('original')`),
		chromedp.Poll[chromedp.Void](`!!document.querySelector('.search-result')`),
	); err != nil {
		t.Fatal(err)
	}
	build("Other", "different")
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`window.__mdpressLiveReload()`, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		chromedp.Poll[chromedp.Void](`!!document.querySelector('.search-empty')`),
		evalInto(`window.paragraph === document.querySelector('.content p')`, &kept),
	); err != nil {
		t.Fatal(err)
	}
	if !kept {
		t.Fatal("editing a different chapter discarded the current article")
	}
	build("Renamed", "different")
	if err := chromedp.Do(ctx,
		evalInto(`(async()=> {
			let active = false, held = false;
			window.__mdpressEditorActive = () => active;
			document.addEventListener('editor-preview-reload', e => held = e.detail.type === 'reload');
			const pending = window.__mdpressLiveReload();
			active = true;
			await pending;
			active = false;
			return held && window.paragraph.isConnected;
		})()`, &deferred, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		// A renamed chapter changes only the menu, which is put in place.
		chromedp.Evaluate[chromedp.Void](`document.body.dataset.beforeReload = 'true'`),
		chromedp.Evaluate[chromedp.Void](`window.__mdpressLiveReload()`, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		chromedp.Poll[chromedp.Void](`document.querySelector('.nav-chapter[data-file="other.html"]')?.textContent === 'Renamed'`),
		evalInto(`document.body.dataset.beforeReload === 'true' &&
			document.querySelector('.nav-chapter[data-file="guide/read.html"]').getAttribute('aria-current') === 'page'`, &inPlace),
	); err != nil {
		t.Fatal(err)
	}
	if !deferred {
		t.Fatal("chapter refresh overwrote an editor opened during the request")
	}
	if !inPlace {
		t.Fatal("renaming a chapter reloaded the page instead of updating the menu in place")
	}
}
