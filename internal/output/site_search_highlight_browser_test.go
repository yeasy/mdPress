package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
)

func TestSiteSearchShowsActualChinesePassage(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "前言", Filename: "intro.html",
		Content: "<p>局部修复。</p><p>最优方案。</p><p>最优的局部修复。</p><p>局部" +
			strings.Repeat("概念", 10) + "最优。</p><p><code>C#</code> <code>cfg：value</code> <code>变量名</code></p>"})
	gen.AddChapter(SiteChapter{Title: "介绍", Filename: "guide.html",
		Content: "<p>先说局部。</p>" + strings.Repeat("<p>正文。</p>", 80) +
			`<p id="landing">谨防局部的<strong>最优</strong>解。</p>` + strings.Repeat("<p>附录。</p>", 40)})
	gen.AddChapter(SiteChapter{Title: "GitOps 与部署：一次构建，到处运行", Filename: "ops.html",
		Content: "<h1>GitOps 与部署：一次构建，到处运行</h1><p>操作步骤。</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	for _, q := range []string{"“局部最优”", "C++", "cfg:value", "变量()", "“GitOps与部署:一次构建,到处运行”"} {
		if got := runSearch(t, ctx, srv.URL+"/intro.html", q); len(got.Hits) != 0 {
			t.Errorf("unexpected matches for %q: %v", q, got.Hits)
		}
	}
	for _, q := range []string{"局部最优", "GitOps与部署:一次构建,到处运行"} {
		got := runSearch(t, ctx, srv.URL+"/intro.html", q)
		if len(got.Hits) != 1 || !strings.Contains(got.Empty, "近似") {
			t.Fatalf("%q should point to one nearby passage: %+v", q, got)
		}
		want := "GitOps 与部署：一次构建，到处运行"
		if q == "局部最优" {
			want = "局部的最优"
			if !strings.Contains(got.Hits[0].Snippet, "<mark>"+want+"</mark>") {
				t.Fatalf("snippet %q does not identify the actual words", got.Hits[0].Snippet)
			}
		}
		var selected string
		// On WebKit a delayed layout below the first screen can pull the
		// result back out of view. Check the destination when the page turns.
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](`document.addEventListener('reader-page-change', () => {
				const hit = document.getElementById('landing');
				window.hiddenOnArrival = hit && !hit.getClientRects().length;
			}, {once: true})`),
			chromedp.Click(chromedp.CSS(".search-result")),
			waitUntil(`!!document.querySelector('.search-jump-notice')`),
			evalInto(`(() => {
				if (window.hiddenOnArrival) throw Error('chapter layout deferred past the search jump');
				const range = CSS.highlights.get('mdpress-search-current')?.values().next().value;
				if (!range || range.getBoundingClientRect().top < 40 || range.getBoundingClientRect().bottom > innerHeight)
					throw Error('missing highlight');
				return range.toString() + '|' + document.querySelector('.search-jump-notice').textContent;
			})()`, &selected),
		); err != nil || selected != want+"|已定位到："+want {
			t.Fatalf("%q selected %q: %v", q, selected, err)
		}
	}
}

func TestSiteSearchRanksExactChinesePhrases(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "数据库与索引", Filename: "intro.html", Content: "<p>数据库有多种索引。</p>"})
	gen.AddChapter(SiteChapter{Title: "手册", Filename: "guide.html",
		Content: `<h2 id="first">概述</h2><p>准备工作。</p><h2 id="second">原理</h2>` +
			strings.Repeat("<p>正文。</p>", 80) + `<p>如何建立数据库索引。Use the command line.</p>` + strings.Repeat("<p>附录。</p>", 40),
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
	// The result links to the section. Its matching text can be several
	// screens below that heading. The quotes themselves must not be painted.
	for _, query := range []string{"“数据库索引”", `"command line"`} {
		runSearch(t, ctx, srv.URL+"/index.html", query)
		if err := chromedp.Do(ctx,
			chromedp.Click(chromedp.CSS(".search-result")),
			chromedp.Poll[chromedp.Void](`(() => {
				const range = [...(CSS.highlights.get('mdpress-search-current') || [])][0];
				if (range?.toString() !== "`+strings.Trim(query, "“”\"")+`") return false;
				const box = range.getBoundingClientRect();
				return box.top > document.querySelector('.page-header').getBoundingClientRect().bottom && box.bottom < innerHeight;
			})()`),
		); err != nil {
			t.Fatalf("%q did not reach the matching phrase: %v", query, err)
		}
	}
}

func TestSiteSearchChapterBeforeSectionAndFindsTail(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "附录", Filename: "appendix.html",
		Content:  `<h2 id="help">故障排查</h2><p>常见问题。</p>`,
		Headings: []SiteNavHeading{{Title: "故障排查", ID: "help"}}})
	gen.AddChapter(SiteChapter{Title: "故障排查", Number: "第二章", Filename: "help.html",
		Content: `<h2 id="setup">安装</h2>` + strings.Repeat("<p>Read the complete manual. </p>", 2100) +
			`<p>tailMarker9218</p>`, Headings: []SiteNavHeading{{Title: "安装", ID: "setup"}}})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	for _, tc := range []struct{ query, want string }{
		{"故障排查", "help.html"}, {"第二章 故障排查", "help.html"}, {"“故障排查”", "help.html"},
		{"tailMarker9218", "help.html#setup"},
	} {
		got := runSearch(t, ctx, srv.URL+"/index.html", tc.query)
		if len(got.Hits) == 0 || !strings.HasSuffix(got.Hits[0].Href, tc.want) {
			t.Errorf("first result for %q should point to %s, got %+v", tc.query, tc.want, got.Hits)
		}
	}
}

func TestSiteSearchReachesSectionBeyondHighlightLimit(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "首页", Filename: "intro.html", Content: "<p>首页。</p>"})
	// Before the chosen section, 索引 occurs 399 times and 数据库 400.
	filler := strings.Repeat("<p>正文。</p>", 65)
	gen.AddChapter(SiteChapter{Title: "手册", Filename: "guide.html",
		Content: `<h2 id="first">概述</h2>` + strings.Repeat("<p>"+strings.Repeat("数据库索引，", 19)+"</p>", 21) + "<p>数据库。</p>" +
			`<h2 id="second">原理</h2>` + filler + `<p id="second-hit">数据库索引。</p>` +
			`<h2 id="third">实践</h2>` + filler + `<p id="third-hit">数据库。</p>` + filler,
		Headings: []SiteNavHeading{{Title: "概述", ID: "first"}, {Title: "原理", ID: "second"}, {Title: "实践", ID: "third"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	visible := func(section string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](`(() => {
			const matches = CSS.highlights.get('mdpress-search');
			const range = [...(CSS.highlights.get('mdpress-search-current') || [])][0];
			if (!range || matches?.size !== 400 || !matches.has(range) ||
				!document.getElementById('`+section+`-hit')?.contains(range.startContainer)) return false;
			const box = range.getBoundingClientRect();
			return box.top > document.querySelector('.page-header').getBoundingClientRect().bottom && box.bottom < innerHeight;
		})()`, chromedp.WithPollingTimeout(8*time.Second))
	}
	for _, tc := range []struct{ page, query, section string }{
		{"index.html", "索引", "second"},
		{"guide.html", "数据库", "third"},
		{"index.html", "数据库", "second"},
	} {
		runSearch(t, ctx, srv.URL+"/"+tc.page, tc.query)
		if err := chromedp.Do(ctx,
			chromedp.Click(chromedp.CSS(`.search-result[href$="#`+tc.section+`"]`)),
			visible(tc.section),
		); err != nil {
			t.Fatalf("%q did not reach %s from %s: %v", tc.query, tc.section, tc.page, err)
		}
	}
	if err := chromedp.Do(ctx,
		browsertest.Keys("n"), visible("third"),
		browsertest.Keys("N"), visible("second"),
	); err != nil {
		t.Fatalf("stepping between sections: %v", err)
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

	pageURL := srv.URL + "/kitchen.html"
	results := runSearch(t, ctx, pageURL, "amp").Hits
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
	hits := runSearch(t, ctx, pageURL, "quixotically").Hits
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
				!document.querySelector('.header-more-menu > .theme-toggle')) throw Error("drawer obscured or unfocused");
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
		chromedp.Evaluate[chromedp.Void](`(() => {
			const notice = document.querySelector('.chapter-location .search-jump-notice');
			// The transformed chapter chevron paints over an unlayered notice.
			if (!notice || !(Number(getComputedStyle(notice).zIndex) > 0) ||
				notice.getBoundingClientRect().right > document.querySelector('.header-search-btn').getBoundingClientRect().left) {
				throw Error('search feedback overlaps the chapter arrow or controls');
			}
		})()`),
		chromedp.Poll[chromedp.Void](`(() => {
		  const heading = document.getElementById("发布前检查");
		  if (!heading || document.activeElement !== heading) return false;
		  const rect = heading.getBoundingClientRect();
		  // The words searched for are painted where they occur, and the
		  // heading that took the focus shows no ring.
		  const painted = [...(CSS.highlights.get("mdpress-search") || [])].map(range => range.toString());
		  return rect.top >= document.querySelector(".page-header").getBoundingClientRect().bottom - 1 && rect.bottom < innerHeight &&
		    painted.length > 0 && painted.every(text => text === "发布前检查") && getComputedStyle(heading).outlineStyle === "none";
		})()`),
		// n steps through the matches, marking the one it stands on.
		browsertest.Keys("n"),
		chromedp.Poll[chromedp.Void](`[...(CSS.highlights.get("mdpress-search-current") || [])].length === 1`),
		browsertest.Keys("\x1b"),
		chromedp.Poll[chromedp.Void](`!CSS.highlights.has("mdpress-search") && !CSS.highlights.has("mdpress-search-current")`),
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

// A note splits a passage into separate text nodes. The query that found
// the passage before the note was saved must still land on those words.
func TestSiteSearchAcrossMarksAndFormatting(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "首页", Filename: "intro.html", Content: "<p>首页。</p>"})
	gen.AddChapter(SiteChapter{Title: "正文", Filename: "guide.html",
		Content: `<h2 id="guide">使用说明</h2>` + strings.Repeat("<p>正文。</p>", 85) +
			`<p id="note">建立数据库索引。</p><p>检索<a href="#guide">技术</a><strong>原<em>理</em></strong>。</p>` +
			"<p>Use <strong>command</strong>\n  <code>line</code> here.</p>" +
			`<p>boundary</p> <p>test</p>` + strings.Repeat("<p>附录。</p>", 35) +
			`<p id="hard">command<br>line</p>` + "<p id=\"soft\">command\n  line</p>",
		Headings: []SiteNavHeading{{Title: "使用说明", ID: "guide"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	// Select the first three characters of the search phrase and save a note.
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/guide.html"),
		chromedp.WaitReady(chromedp.CSS(".reader-selection-tools")),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const p = document.getElementById('note');
			p.scrollIntoView({block:'center', behavior:'instant'});
			const r = document.createRange();
			r.setStart(p.firstChild, 2); r.setEnd(p.firstChild, 5);
			getSelection().removeAllRanges(); getSelection().addRange(r);
		})()`),
		chromedp.Click(chromedp.CSS(".reader-selection-tools [data-action=note]")),
		waitUntil(`document.activeElement.matches('.reader-note-input')`),
		browsertest.Keys("说明"),
		chromedp.Click(chromedp.CSS(".reader-note-bubble .reader-primary")),
		waitUntil(`document.querySelector('#note mark.note-end')?.textContent === '数据库'`),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const runs = mdpress.textRuns(document.getElementById('note'), {
				acceptNode: n => n.parentElement.closest('mark') ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT
			});
			if (runs.map(r => r.text).join('|') !== '建立|索引。') throw Error('ignored the text filter');
		})()`),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages','2')`),
	); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int64{390, 1500} {
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(width, 850)); err != nil {
			t.Fatal(err)
		}
		for _, term := range []string{"数据库索引", "技术原理", "command line"} {
			hits := runSearch(t, ctx, srv.URL+"/intro.html", "“"+term+"”").Hits
			if len(hits) != 1 || !strings.HasSuffix(hits[0].Href, "#guide") || !strings.Contains(hits[0].Snippet, "<mark>"+term+"</mark>") {
				t.Errorf("width %d search %q: %v", width, term, hits)
				continue
			}
			var got struct {
				Text, Note     string
				Visible, Pages bool
			}
			if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(".search-result")),
				waitUntil(`location.hash === '#guide' && !!document.querySelector('.search-jump-notice')`),
				evalInto(`(() => {
					const range = [...(CSS.highlights.get('mdpress-search-current') || [])][0];
					const box = range?.getBoundingClientRect();
					const view = mdpress.pages.active ? document.querySelector('#mdpress-leaves').getBoundingClientRect() : {left:0, right:innerWidth};
					return {text:range?.toString().replace(/\s+/g,' '), note:document.querySelector('#note mark.note-end')?.textContent,
						pages:mdpress.pages.active, visible:!!box && box.left >= view.left-1 && box.right <= view.right+1 &&
							box.top >= document.querySelector('.page-header').getBoundingClientRect().bottom-1 && box.bottom <= innerHeight};
				})()`, &got)); err != nil {
				t.Fatal(err)
			}
			if got.Text != term || got.Note != "数据库" || !got.Visible || got.Pages != (width == 1500) {
				t.Errorf("width %d search %q landed on %+v", width, term, got)
			}
			if term == "command line" {
				// The same phrase across a forced break and a soft newline.
				for _, id := range []string{"hard", "soft"} {
					if err := chromedp.Do(ctx, browsertest.Keys("n"), waitUntil(`(() => {
						const r = [...CSS.highlights.get('mdpress-search-current')][0];
						if (CSS.highlights.get('mdpress-search').size !== 3 ||
							!document.getElementById('`+id+`').contains(r.commonAncestorContainer)) return false;
						const box = r.getBoundingClientRect();
						return box.top > 0 && box.bottom <= innerHeight && box.left > 0 && box.right <= innerWidth;
					})()`)); err != nil {
						t.Fatalf("width %d: next match at %s break: %v", width, id, err)
					}
				}
			}
		}
	}
	if hits := runSearch(t, ctx, srv.URL+"/intro.html", `"boundary test"`).Hits; len(hits) != 0 {
		t.Errorf("quoted phrase crossed a paragraph break: %v", hits)
	}
}

// Lowercasing İ adds a combining dot. Offsets into that longer string
// cannot be used to slice excerpts or select text on the original page.
func TestSiteSearchKeepsUnicodeOffsets(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Home", Filename: "intro.html", Content: "<p>Welcome.</p>"})
	gen.AddChapter(SiteChapter{Title: "İstanbul: chapter title", Filename: "guide.html",
		Content: `<h1>İstanbul: chapter title</h1><h2 id="part">İstanbul: section title</h2>` +
			`<p>İstanbul: open the <strong>command</strong> line</p><p>İstanbul: use the <em>software</em> version now.</p>` +
			"<p>" + strings.Repeat("İ", 48) + ` 🚀 <b>İzmir</b> guide.</p>`,
		Headings: []SiteNavHeading{{Title: "İstanbul: section title", ID: "part"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	for i, term := range []string{"chapter title", "section title", "command line", "software version", "İzmir guide"} {
		hits := runSearch(t, ctx, srv.URL+"/intro.html", `"`+term+`"`).Hits
		if len(hits) != 1 || (i > 0 && !strings.HasSuffix(hits[0].Href, "#part")) {
			t.Errorf("search %q: %v", term, hits)
			continue
		}
		if i >= 2 && !strings.Contains(hits[0].Snippet, "<mark>"+term+"</mark>") {
			t.Errorf("missing %q in excerpt %q", term, hits[0].Snippet)
		}
		var got string
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(".search-result")),
			waitUntil(`location.pathname === '/guide.html' && !!document.getElementById('part')`),
			evalInto(`[...(CSS.highlights.get('mdpress-search-current') || [])][0]?.toString() || ''`, &got)); err != nil {
			t.Fatal(err)
		}
		if got != term {
			t.Errorf("search %q highlighted %q", term, got)
		}
	}
}

// The right page is not enough if a clipped table or code line still hides the words.
func TestSiteSearchRevealsWideContent(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Home", Filename: "intro.html", Content: "<p>Home</p>"})
	gen.AddChapter(SiteChapter{Title: "Details", Filename: "guide.html", Content: "<h1>Details</h1>" +
		"<pre><code>" + strings.Repeat("value = ", 35) + "finalflag</code></pre>" +
		`<div class="table-scroll"><table><tbody><tr>` + strings.Repeat("<td>identifier12345</td>", 12) +
		"<td>lastcolumn</td></tr></tbody></table></div>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	for _, term := range []string{"finalflag", "lastcolumn"} {
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(390, 844)); err != nil {
			t.Fatal(err)
		}
		runSearch(t, ctx, srv.URL+"/intro.html", term)
		const visible = `(() => {
			const hit = [...(CSS.highlights.get('mdpress-search-current') || [])][0];
			const pane = hit?.startContainer.parentElement.closest('pre, .table-scroll');
			if (!pane || !mdpress.pages.following || pane.scrollLeft <= 0) return false;
			const box = hit.getBoundingClientRect(), left = pane.getBoundingClientRect().left + pane.clientLeft;
			return box.width > 0 && box.left >= left - 1 && box.right <= left + pane.clientWidth + 1;
		})()`
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(".search-result")), waitUntil(visible),
			chromedp.Evaluate[chromedp.Void](pressTextSize), chromedp.Evaluate[chromedp.Void](`press('+'); press('+')`),
			chromedp.EmulateViewport(335, 780), waitUntil(visible)); err != nil {
			t.Fatalf("show %q inside its scrollable block: %v", term, err)
		}
		if term == "finalflag" {
			// The first rotation is still waiting for layout when a second
			// clamps scrollLeft and restores the original line width.
			if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
				const hit = [...CSS.highlights.get('mdpress-search-current')][0];
				const code = hit.startContainer.parentElement.closest('code');
				const pane = code.closest('pre'), left = pane.scrollLeft;
				window.dispatchEvent(new Event('resize'));
				code.style.fontSize = '7px';
				const clamped = pane.scrollLeft;
				code.style.removeProperty('font-size');
				window.dispatchEvent(new Event('resize'));
				if (clamped >= left || clamped <= 0 || pane.scrollLeft >= pane.scrollWidth - pane.clientWidth ||
					hit.getBoundingClientRect().left <= pane.getBoundingClientRect().right) {
					throw Error('expected reflow to leave the match offscreen');
				}
			})()`), waitUntil(visible)); err != nil {
				t.Fatalf("keep %q visible after automatic scroll clamping: %v", term, err)
			}
		}
		// A slow browser can still have the last resize to deliver. Between the
		// reader's scroll and its event, it would hide that the reader moved.
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))`, chromedp.EvalAwaitPromise)); err != nil {
			t.Fatal(err)
		}
		// The reader scrolls left during a resize. The deferred layout can
		// run before the browser delivers the scrollbar's scroll event.
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
				const hit = [...CSS.highlights.get('mdpress-search-current')][0];
				const pane = hit.startContainer.parentElement.closest('pre, .table-scroll');
				if (pane.matches('.table-scroll')) {
					const wheel = () => new WheelEvent('wheel', {bubbles:true, deltaX:-1200});
					document.querySelector('pre').dispatchEvent(wheel());
					if (!mdpress.pages.following) throw Error('unrelated scrolling lost the match');
					pane.dispatchEvent(wheel());
				}
				// A match just inside the frame can be completely covered by
				// a scrollbar. Check the inner edge before scrolling to the start.
				pane.style.borderRight = '20px solid transparent';
				pane.scrollLeft += hit.getBoundingClientRect().left - pane.getBoundingClientRect().right + 5;
				if (!mdpress.scrolledPast(pane, hit)) throw Error('match hidden behind the border');
				pane.style.removeProperty('border-right');
				window.dispatchEvent(new Event('resize'));
				// A second resize must not forget the scroll just delivered.
				pane.addEventListener('scroll', () => window.dispatchEvent(new Event('resize')), {once:true});
				pane.scrollLeft = 0;
			})()`),
			waitUntil(`!mdpress.pages.following`)); err != nil {
			t.Fatalf("stop following %q after scrolling away: %v", term, err)
		}
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`press('0')`),
			waitUntil(`[...CSS.highlights.get('mdpress-search-current')][0].getBoundingClientRect().left > innerWidth`)); err != nil {
			t.Fatalf("text size change pulled the reader back to %q: %v", term, err)
		}
	}
}
