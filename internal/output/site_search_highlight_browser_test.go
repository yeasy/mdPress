package output

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// siteSnippetProbeJS returns the rendered snippet HTML and href of every result.
const siteSnippetProbeJS = `(async function() {
  var input = document.querySelector('.search-input');
  window.openSearch();
  input.value = %s;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  await new Promise(function(r) { setTimeout(r, 600); });
  return JSON.stringify(Array.prototype.map.call(
    document.querySelectorAll('.search-results .search-result'),
    function(el) {
      var s = el.querySelector('.search-result-snippet');
      return { href: el.getAttribute('href'), title: el.querySelector('.search-result-title').textContent, snippet: s ? s.innerHTML : '' };
    }));
})()`

type siteSnippet struct {
	Href    string `json:"href"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

func TestSiteSearchRanksExactChinesePhrases(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "数据库与索引", Filename: "intro.html", Content: "<p>数据库有多种索引。</p>"})
	gen.AddChapter(SiteChapter{Title: "手册", Filename: "guide.html",
		Content:  `<h2 id="first">概述</h2><p>准备工作。</p><h2 id="second">原理</h2><p>如何建立数据库索引。</p>`,
		Headings: []SiteNavHeading{{Title: "概述", ID: "first"}, {Title: "原理", ID: "second"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	for _, query := range []string{"数据库索引", `"数据库索引"`, "“数据库索引”"} {
		results := runSearch(t, ctx, srv.URL+"/index.html", query)
		want := "原理"
		if query == "数据库索引" {
			want += ",数据库与索引"
		}
		if got := strings.Join(results.Titles, ","); got != want {
			t.Errorf("%q ranked %q, want %q", query, got, want)
		}
	}
	// The page is still useful when no single section covers all terms.
	for _, query := range []string{"准备工作 数据库索引", "手册"} {
		if got := runSearch(t, ctx, srv.URL+"/index.html", query); strings.Join(got.Titles, ",") != "手册" {
			t.Errorf("%q should find the chapter once, got %v", query, got.Titles)
		}
	}
}

func TestSiteSearchRecoversOnReopen(t *testing.T) {
	ctx := newBrowser(t)
	files := http.FileServer(http.Dir(browserTestSite(t)))
	var loads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search-index.json" && loads.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.Click(chromedp.CSS(".header-search-btn")),
		browsertest.Keys("z"),
		chromedp.Poll[chromedp.Void](`document.querySelector('.search-results').textContent.includes('Search unavailable')`),
		browsertest.Keys("or"),
		chromedp.Poll[chromedp.Void](`!document.querySelector('.search-results').inert`),
		chromedp.Click(chromedp.CSS(".search-esc")),
		chromedp.Click(chromedp.CSS(".header-search-btn")),
		browsertest.Keys("zorbulax"),
		chromedp.Poll[chromedp.Void](`document.querySelector('.search-results:not([inert]) mark')?.textContent === 'zorbulax'`),
	); err != nil || loads.Load() != 2 {
		t.Fatalf("want one index load per opening, got %d: %v", loads.Load(), err)
	}
}

// TestSiteSearchHighlightKeepsEntities: the site highlighted matches in the
// already-escaped snippet, so searching "amp" marked the inside of "&amp;".
// It also checks a heading record rebuilt from the compact index links to
// its section and carries the snippet under the heading.
func TestSiteSearchHighlightKeepsEntities(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Highlight", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title: "Kitchen", Filename: "kitchen.html",
		Content: `<h1>Kitchen</h1><p>Salt &amp; pepper make an example.</p>` +
			`<h2 id="spices">Spices</h2><p>Cumin is quixotically fragrant.</p>`,
		Headings: []SiteNavHeading{{Title: "Spices", ID: "spices"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	probe := func(query string) []siteSnippet {
		quoted, _ := json.Marshal(query)
		var raw string
		if err := chromedp.Do(ctx,
			chromedp.Navigate(srv.URL+"/kitchen.html"),
			chromedp.WaitReady(chromedp.CSS(".search-input")),
			evalInto(strings.Replace(siteSnippetProbeJS, "%s", string(quoted), 1), &raw,
				func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		); err != nil {
			t.Fatalf("search %q: %v", query, err)
		}
		var out []siteSnippet
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("decode %q: %v", raw, err)
		}
		return out
	}

	results := probe("amp")
	if len(results) == 0 {
		t.Fatal("want results for amp")
	}
	for _, r := range results {
		if strings.Contains(r.Snippet, "&<mark>") || strings.Contains(r.Snippet, "<mark>amp</mark>;") {
			t.Errorf("highlight broke an entity: %s", r.Snippet)
		}
	}
	if !strings.Contains(results[0].Snippet, "&amp; pepper") || !strings.Contains(results[0].Snippet, "ex<mark>amp</mark>le") {
		t.Errorf("snippet should keep the ampersand and mark the real match: %s", results[0].Snippet)
	}

	var heading *siteSnippet
	hits := probe("quixotically")
	for i := range hits {
		if hits[i].Title == "Spices" {
			heading = &hits[i]
			break
		}
	}
	if heading == nil {
		t.Fatal("the Spices heading record should match text under it")
	}
	if !strings.HasSuffix(heading.Href, "kitchen.html#spices") {
		t.Errorf("heading result should link to its section, got %q", heading.Href)
	}
	if !strings.Contains(heading.Snippet, "<mark>quixotically</mark>") {
		t.Errorf("heading snippet should come from under the heading: %s", heading.Snippet)
	}
}

// Exercise the journey from a different chapter. A correct URL alone does not
// prove the router scrolled a percent-encoded heading into the reader's view.
func TestSiteMobileSearchOpensChineseSection(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "首页", Filename: "intro.html", Content: "<h1>首页</h1>"})
	gen.AddChapter(SiteChapter{
		Title: "预览", Filename: "preview.html",
		Content: "<h1>预览</h1>" + strings.Repeat("<p>正文。</p>", 90) +
			`<h2 id="发布前检查">发布前检查</h2><p>检查遗漏的章节。</p>` + strings.Repeat("<p>附录。</p>", 40),
		Headings: []SiteNavHeading{{Title: "发布前检查", ID: "发布前检查"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(390, 844),
		chromedp.Navigate(srv.URL+"/index.html"),
		chromedp.WaitReady(chromedp.CSS(".sidebar[inert]")),
		chromedp.Click(chromedp.CSS(".sidebar-toggle")),
		chromedp.WaitReady(chromedp.CSS(".sidebar.open:not([inert])")),
		chromedp.Evaluate[chromedp.Void](`(() => {
			if (!document.activeElement.matches('.sidebar-close') || !document.querySelector('main').inert ||
				getComputedStyle(document.querySelector('.sidebar-toggle')).visibility !== 'hidden' ||
				!document.querySelector('.sidebar .theme-toggle')) throw Error("drawer obscured or unfocused");
		})()`),
		chromedp.Poll[chromedp.Void](`document.querySelector('.sidebar').getBoundingClientRect().left === 0`),
		chromedp.Click(chromedp.CSS(".sidebar-close")),
		chromedp.WaitReady(chromedp.CSS(".sidebar[inert]")),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.sidebar-toggle') && !document.querySelector('main').inert`),
		chromedp.Click(chromedp.CSS(".header-search-btn")),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.search-input') && !!document.querySelector('dialog.search-inline:modal')`),
		browsertest.Keys("\t"),
		chromedp.Poll[chromedp.Void](`document.activeElement.classList.contains('search-esc')`),
		browsertest.Keys("\t"),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.search-input')`),
		chromedp.Click(chromedp.CSS(".search-esc")),
		chromedp.WaitNotPresent(chromedp.CSS("dialog.search-inline[open]")),
		chromedp.Click(chromedp.CSS(".header-search-btn")),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.search-input')`),
		browsertest.Keys("发布前检查"),
		// Typing can span several frames. Only the completed query is clickable.
		chromedp.Click(chromedp.CSS(".search-results:not([inert]) .search-result[href*='#']")),
		chromedp.WaitVisible(chromedp.CSS(".search-jump-notice")),
		chromedp.Poll[chromedp.Void](`(() => {
		  const heading = document.getElementById("发布前检查");
		  if (!heading || document.activeElement !== heading) return false;
		  const rect = heading.getBoundingClientRect();
		  return rect.top >= document.querySelector(".page-header").getBoundingClientRect().bottom - 1 && rect.bottom < innerHeight;
		})()`),
	); err != nil {
		var state string
		_ = chromedp.Do(ctx, evalInto(`JSON.stringify({href:location.href,focus:document.activeElement.id||document.activeElement.className,modal:document.querySelector("dialog.search-inline").open,query:document.querySelector(".search-input").value,heading:document.getElementById("发布前检查")?.getBoundingClientRect().top})`, &state))
		t.Fatalf("%v (state %s)", err, state)
	}
}

func TestDesktopSearchToolbarTogglesSearch(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Reader", Language: "en-US"})
	gen.ReadingPreview = true
	gen.AddChapter(SiteChapter{Title: "Chapter", Filename: "chapter.html", Content: "<h1>Chapter</h1>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/index.html"),
		chromedp.Evaluate[chromedp.Void](`window.__mdpressFindInBook(true)`),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.search-input') && !!document.querySelector('dialog.search-inline:modal')`),
		browsertest.Keys("chapter"),
		chromedp.Click(chromedp.CSS(".search-status")),
		chromedp.Evaluate[chromedp.Void](`window.__mdpressFindInBook(false)`),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.search-input') && document.activeElement.value === 'chapter'`),
		chromedp.Evaluate[chromedp.Void](`window.__mdpressFindInBook(true)`),
		chromedp.WaitNotPresent(chromedp.CSS("dialog.search-inline[open]")),
		chromedp.Evaluate[chromedp.Void](`window.__mdpressFindInBook(true)`),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.search-input')`),
		browsertest.Keys("\x1b"),
		chromedp.WaitNotPresent(chromedp.CSS("dialog.search-inline[open]")),
	); err != nil {
		t.Fatal(err)
	}
}
