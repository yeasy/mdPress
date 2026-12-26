package output

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

func hostedTestSite(t *testing.T, dir string, meta SiteMeta, root string) {
	t.Helper()
	gen := NewSiteGenerator(meta)
	gen.BookRoot = root
	gen.AddChapter(SiteChapter{Title: meta.Title, Filename: "index.html", SourcePath: "README.md", Content: `<h1>Home</h1><p>Welcome.</p>`})
	gen.AddChapter(SiteChapter{
		Title: "Serve", Number: "1", Filename: "serve/index.html", SourcePath: "serve/README.md",
		Content: `<h1>Serve</h1><p>How to serve.</p>`,
		Children: []SiteChapter{{
			Title: "Grip </script>", Filename: "serve/grip.html", SourcePath: "serve/grip.md", Content: `<h1>Grip</h1><p>How to hold it.</p>`,
		}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
}

func TestSiteInfoDescribesTheBook(t *testing.T) {
	dir := t.TempDir()
	root := brandingBookRoot(t, "cover.png")
	hostedTestSite(t, dir, SiteMeta{
		Title: "Court", Author: "Ann", Language: "en-US", Version: "2", Cover: "cover.png", SiteURL: "https://example.com/court",
	}, root)
	var info SiteInfo
	if err := json.Unmarshal([]byte(readSiteFile(t, dir, SiteInfoFile)), &info); err != nil {
		t.Fatal(err)
	}
	if info.Title != "Court" || info.Author != "Ann" || info.Language != "en-US" || info.Version != "2" || info.URL != "https://example.com/court/" {
		t.Errorf("book = %+v", info)
	}
	if _, err := os.Stat(filepath.Join(dir, info.Cover)); err != nil || info.Cover == "" {
		t.Errorf("cover %q: %v", info.Cover, err)
	}
	want := []SiteInfoPage{
		{Path: "index.html", Title: "Court", Source: "README.md", URL: "https://example.com/court/"},
		{Path: "serve/index.html", Title: "Serve", Number: "1", Source: "serve/README.md", URL: "https://example.com/court/serve/index.html"},
		{Path: "serve/grip.html", Title: "Grip </script>", Source: "serve/grip.md", URL: "https://example.com/court/serve/grip.html"},
	}
	if fmt.Sprint(info.Pages) != fmt.Sprint(want) {
		t.Errorf("pages = %+v", info.Pages)
	}
	if !strings.Contains(readSiteFile(t, dir, "serve/grip.html"), `property="og:image" content="https://example.com/court/`+info.Cover) {
		t.Error("the cover should stand in for a logo on social cards")
	}
}

func TestSiteStructuredData(t *testing.T) {
	dir := t.TempDir()
	hostedTestSite(t, dir, SiteMeta{Title: "Court", Author: "Ann", Language: "en-US", SiteURL: "https://example.com/court/"}, "")
	read := func(page string) []map[string]any {
		var values []map[string]any
		for _, m := range regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`).FindAllStringSubmatch(readSiteFile(t, dir, page), -1) {
			var value map[string]any
			if err := json.Unmarshal([]byte(m[1]), &value); err != nil {
				t.Fatalf("%s: %v", page, err)
			}
			values = append(values, value)
		}
		return values
	}
	home := read("index.html")
	if len(home) != 1 || home[0]["@type"] != "Book" || home[0]["url"] != "https://example.com/court/" {
		t.Errorf("home = %v", home)
	}
	page := read("serve/grip.html")
	if len(page) != 2 || page[0]["@type"] != "Chapter" || page[0]["description"] == "" || page[1]["@type"] != "BreadcrumbList" {
		t.Fatalf("page = %v", page)
	}
	var trail []string
	for _, item := range page[1]["itemListElement"].([]any) {
		trail = append(trail, item.(map[string]any)["item"].(string))
	}
	if got := strings.Join(trail, " "); got != "https://example.com/court/ https://example.com/court/serve/index.html https://example.com/court/serve/grip.html" {
		t.Errorf("breadcrumbs = %s", got)
	}

	dir = t.TempDir()
	hostedTestSite(t, dir, SiteMeta{Title: "Court"}, "")
	if strings.Contains(readSiteFile(t, dir, "index.html"), "ld+json") {
		t.Error("structured data needs the site's public address")
	}
}

func TestSitePlacesForTheHost(t *testing.T) {
	dir := t.TempDir()
	hostedTestSite(t, dir, SiteMeta{
		Title: "Court", HeadHTML: `<link rel="stylesheet" href="/host.css">`, SidebarHTML: `<a href="/books/">Books</a>`, MenuHTML: `<a class="host" href="/pdf">PDF</a>`,
	}, "")
	for _, name := range []string{"index.html", "serve/grip.html"} {
		page := readSiteFile(t, dir, name)
		for _, want := range []string{
			`<link rel="stylesheet" href="/host.css">` + "\n</head>",
			`<a href="/books/">Books</a>`, `<a class="host" href="/pdf">PDF</a>`,
		} {
			if strings.Count(page, want) != 1 {
				t.Errorf("%s should carry %s once", name, want)
			}
		}
		if strings.Index(page, `href="/books/"`) > strings.Index(page, "sidebar-home-link") {
			t.Error("the host's sidebar markup should come above the book's title")
		}
	}
}

// longTestSite generates a book whose menu is long enough to be shared.
func longTestSite(t *testing.T, dir, title string) {
	t.Helper()
	gen := NewSiteGenerator(SiteMeta{Title: title, Language: "en-US", SiteURL: "https://example.com/" + title})
	gen.AddChapter(SiteChapter{Title: "Preface", Filename: "index.html", Content: `<h1>Preface</h1><p>Start.</p>`})
	for part := range 12 {
		chapter := SiteChapter{
			Title: fmt.Sprintf("Part %d", part), Filename: fmt.Sprintf("p%d/index.html", part),
			Content: fmt.Sprintf(`<h1>Part %d</h1><p>Opening.</p>`, part),
		}
		for page := range 12 {
			chapter.Children = append(chapter.Children, SiteChapter{
				Title: fmt.Sprintf("Section %d-%d", part, page), Filename: fmt.Sprintf("p%d/s%d.html", part, page),
				Content: fmt.Sprintf(`<h1>Section %d-%d</h1><p>Text %d of %s.</p>`, part, page, page, title),
			})
		}
		gen.AddChapter(chapter)
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
}

// Every page of a flat book lists all of it, for readers without scripts, so
// there is nothing to share.
func TestFlatMenuIsNotSharedAsWell(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Flat", Language: "en-US"})
	for i := range 200 {
		gen.AddChapter(SiteChapter{Title: fmt.Sprintf("Chapter %d", i), Filename: fmt.Sprintf("c%d.html", i), Content: fmt.Sprintf("<h1>Chapter %d</h1>", i)})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	if page := readSiteFile(t, dir, "c3.html"); strings.Contains(page, "data-contents=") || !strings.Contains(page, "Chapter 199<") {
		t.Error("a page of a flat book should have the whole menu and no other")
	}
	if shared, _ := filepath.Glob(filepath.Join(dir, "assets", "contents-*.js")); len(shared) > 0 {
		t.Errorf("a flat menu was written once more: %v", shared)
	}
}

func TestSiteSharesALongMenu(t *testing.T) {
	dir := t.TempDir()
	longTestSite(t, dir, "Long")
	page := readSiteFile(t, dir, "p3/s4.html")
	if !strings.Contains(page, `data-contents="../assets/contents-`) {
		t.Fatal("a long menu should be shared between pages")
	}
	if !strings.Contains(page, "Section 3-11") || strings.Contains(page, "Section 4-1<") || !strings.Contains(page, "Part 4<") {
		t.Error("a page should list every part, and the sections of its own part only")
	}

	ctx := newBrowser(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	for _, root := range []string{srv.URL + "/", siteFileURL(dir, "", "")} {
		var rows int
		var active, opened string
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(1400, 900),
			chromedp.Navigate(strings.TrimSuffix(root, "/")+"/p3/s4.html"),
			chromedp.Poll[chromedp.Void](`!document.querySelector('.sidebar-nav [data-lazy]')`),
			evalInto(`document.querySelectorAll('.sidebar-nav .nav-chapter').length`, &rows),
			evalInto(`document.querySelector('.sidebar-nav .nav-chapter.active').textContent`, &active),
			chromedp.Evaluate[chromedp.Void](`document.querySelector('.nav-group[data-group-file="p7/index.html"] .nav-toggle').click()`),
			evalInto(`(() => {
				const link = document.querySelector('.nav-group[data-group-file="p7/index.html"].expanded [data-file="p7/s2.html"]');
				return link ? link.href : '';
			})()`, &opened),
		); err != nil {
			t.Fatal(err)
		}
		if rows != 157 || active != "Section 3-4" || !strings.HasSuffix(opened, "/p7/s2.html") || strings.Contains(opened, "p3") {
			t.Errorf("%s: %d rows, active %q, opened %q", root, rows, active, opened)
		}
	}
}

// Moving between chapters keeps the head in step, whichever of x/ and
// x/index.html a link names, and shows the address the page is published at.
func TestSiteNavigationUpdatesTheHead(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	hostedTestSite(t, dir, SiteMeta{Title: "Court", Language: "en-US", SiteURL: "https://example.com/"}, "")
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	var got, back string
	state := `[window.kept, location.pathname, document.querySelector('link[rel=canonical]').href,
		document.querySelectorAll('link[rel=canonical]').length, document.querySelector('meta[name=description]').content,
		JSON.parse(document.querySelector('script[type="application/ld+json"]').textContent)['@type'],
		document.querySelector('.nav-chapter.active')?.dataset.file].join('|')`
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/serve/grip.html"),
		chromedp.Evaluate[chromedp.Void](`window.kept = 'same document'; window.__mdpressNavigate('../serve/')`),
		chromedp.Poll[chromedp.Void](`document.querySelector('.content h1').textContent.startsWith('Serve')`),
		evalInto(state, &got),
		chromedp.Evaluate[chromedp.Void](`window.__mdpressNavigate('../index.html')`),
		chromedp.Poll[chromedp.Void](`document.querySelector('.content h1').textContent.startsWith('Home')`),
		evalInto(state, &back),
	); err != nil {
		t.Fatal(err)
	}
	if got != "same document|/serve/index.html|https://example.com/serve/index.html|1|Serve How to serve.|Chapter|serve/index.html" {
		t.Errorf("chapter: %s", got)
	}
	if !strings.HasPrefix(back, "same document|/|https://example.com/|1|") || !strings.Contains(back, "|Book|") {
		t.Errorf("home: %s", back)
	}
}

// A book's other language can be published below it. A link there opens that
// book whole instead of showing its page inside this one.
func TestSiteLeavesForASiteBelowIt(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Outer", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "Outer", Filename: "index.html", Content: `<h1>Outer</h1><p><a id="go" href="en/serve/grip.html">English</a></p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	hostedTestSite(t, filepath.Join(dir, "en"), SiteMeta{Title: "Inner", Language: "en-US"}, "")
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	var got string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/"),
		chromedp.Evaluate[chromedp.Void](`window.kept = true; document.getElementById('go').click()`),
		chromedp.WaitReady(chromedp.CSS(`[data-reader-chapter="serve/grip.html"]`)),
		evalInto(`window.kept ? 'the page it left' : document.querySelector('.sidebar-home-link').textContent`, &got),
	); err != nil {
		t.Fatal(err)
	}
	if got != "Inner" {
		t.Errorf("menu of %q", got)
	}
}

// The menu's titles answer a search while the index is still loading, and a
// result being chosen is not pulled away when the index arrives.
func TestSiteSearchStartsWithTheMenu(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	longTestSite(t, dir, "Long")
	release := make(chan struct{})
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search-index.json" {
			<-release
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	state := `document.querySelector('.search-status').textContent + '|' +
		document.querySelector('.search-active .search-result-title').textContent`
	var early, late string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/p3/s4.html"),
		chromedp.Poll[chromedp.Void](`!document.querySelector('.sidebar-nav [data-lazy]')`),
		chromedp.Evaluate[chromedp.Void](`(() => {
			window.openSearch();
			const input = document.querySelector('.search-input');
			input.value = 'section 5-';
			input.dispatchEvent(new Event('input', { bubbles: true }));
		})()`),
		chromedp.Poll[chromedp.Void](`document.querySelectorAll('.search-result').length > 2`),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.search-input').dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }))`),
		evalInto(state, &early),
	); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := chromedp.Do(ctx,
		chromedp.Poll[chromedp.Void](`document.querySelector('.search-status').textContent !== __ui.searchPending`),
		evalInto(state, &late),
	); err != nil {
		t.Fatal(err)
	}
	if early != "Searching the full text…|Section 5-1" || !strings.HasSuffix(late, "results|Section 5-1") {
		t.Errorf("early %q, late %q", early, late)
	}
}

// Printing waits for the pictures below the fold and opens folded passages,
// and says so when a picture cannot be loaded. Asked again, it prints anyway.
func TestSitePrintsTheWholeChapter(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Print", Language: "en-US"})
	gen.AddChapter(SiteChapter{Title: "Whole", Filename: "index.html", Content: `<h1>Whole</h1><div style="height:9000px"></div>
		<details id="fold"><summary>More</summary>Folded</details><img loading="lazy" src="/late.svg" alt="Late">`})
	gen.AddChapter(SiteChapter{Title: "Broken", Filename: "broken.html", Content: `<h1>Broken</h1><img loading="lazy" src="/none.svg" alt="None">`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/late.svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`))
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	const stub = `window.printed = []; window.print = () => {
		window.dispatchEvent(new Event('beforeprint'));
		window.printed.push([document.querySelector('.content img').naturalWidth, document.getElementById('fold')?.open].join(' '));
		window.dispatchEvent(new Event('afterprint'));
	}`
	const press = `document.dispatchEvent(new KeyboardEvent('keydown', { key: 'p', ctrlKey: true, bubbles: true, cancelable: true }))`
	var printed, failed string
	var folded bool
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1200, 800),
		chromedp.Navigate(srv.URL+"/"),
		chromedp.Evaluate[chromedp.Void](stub),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('mdpress-print').click()`),
		chromedp.Poll[chromedp.Void](`window.printed.length === 1`),
		evalInto(`window.printed.join()`, &printed),
		evalInto(`!document.getElementById('fold').open`, &folded),
		chromedp.Navigate(srv.URL+"/broken.html"),
		chromedp.Evaluate[chromedp.Void](stub),
		chromedp.Evaluate[chromedp.Void](press),
		chromedp.Poll[chromedp.Void](`document.body.innerText.includes(__ui.printFailed)`),
		evalInto(`String(window.printed.length)`, &failed),
		chromedp.Evaluate[chromedp.Void](press),
		chromedp.Poll[chromedp.Void](`window.printed.length === 1`),
	); err != nil {
		t.Fatal(err)
	}
	if printed != "10 true" || !folded || failed != "0" {
		t.Errorf("printed %q, folded again %v, printed with a missing picture %s", printed, folded, failed)
	}
}
