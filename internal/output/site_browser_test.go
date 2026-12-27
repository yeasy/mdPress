package output

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
	"github.com/yeasy/mdpress/internal/pdf"
)

// The search assertions elsewhere in this package read the generated JavaScript
// as text, which cannot tell whether the code actually behaves. These tests run
// a generated site in the same headless Chrome the PDF backend already needs,
// and drive the real search box. They skip when Chrome is absent.

type siteSnippet struct {
	Href    string `json:"href"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

type searchProbe struct {
	Status string        `json:"status"`
	Titles []string      `json:"titles"`
	Empty  string        `json:"empty"`
	Hits   []siteSnippet `json:"hits"`
}

// crossDepthProbePNG is a minimal valid 1x1 PNG used as a loadable content image.
var crossDepthProbePNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xDE, 0x00, 0x00, 0x00,
	0x0C, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9C, 0x63, 0xF8, 0xFF, 0xFF, 0x3F,
	0x00, 0x05, 0xFE, 0x02, 0xFE, 0x0D, 0xEF, 0x46, 0xB8, 0x00, 0x00, 0x00,
	0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE, 0x42, 0x60, 0x82,
}

// browserTestSite generates the fixture book used by the browser tests.
func browserTestSite(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Search Test", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title:    "Intro",
		Filename: "intro.html",
		Content: `<h1>Intro</h1><p>This chapter contains the unique word zorbulax ` +
			`and a phrase "quick brown fox".</p><h2>Sub heading one</h2><p>Body text.</p>`,
	})
	gen.AddChapter(SiteChapter{
		Title:    "中文章节",
		Filename: "cjk.html",
		Content:  `<h1>中文章节</h1><p>这是一个中文章节，包含关键词 数据库 和 索引。</p>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	return dir
}

// newBrowser returns a headless Chrome context, skipping the test when no
// browser is installed.
func newBrowser(t *testing.T) context.Context {
	t.Helper()
	if testing.Short() {
		t.Skip("browser test skipped in -short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chrome/Chromium not available: %v", err)
	}
	opts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	if executable := os.Getenv("MDPRESS_CHROME_PATH"); executable != "" {
		opts = append(opts, chromedp.ExecPath(executable))
	} else if executable := os.Getenv("CHROME_BIN"); executable != "" {
		opts = append(opts, chromedp.ExecPath(executable))
	}
	opts = append(opts, chromedp.Flag("disable-component-update", true))
	// A reader with a mouse, also on a Linux machine that has none.
	opts = append(opts, chromedp.Flag("blink-settings",
		"primaryHoverType=2,availableHoverTypes=2,primaryPointerType=4,availablePointerTypes=4"))
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(),
		append(opts, chromedp.Flag("allow-file-access-from-files", false))...)
	t.Cleanup(cancelAlloc)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	t.Cleanup(cancelBrowser)
	timeoutCtx, cancelTimeout := context.WithTimeout(browserCtx, 90*time.Second)
	t.Cleanup(cancelTimeout)

	// Chrome being installed is not the same as Chrome being able to start.
	// A sandboxed CI environment — goreleaser's release runner among them —
	// has the binary but crashpad aborts the launch on missing cpufreq sysfs
	// files. That is an environment limitation, not a site regression, so
	// force the browser to start here (chromedp allocates it lazily on the
	// first Run) and skip on failure, rather than letting every individual
	// assertion below fail with "chrome failed to start". The probe runs on
	// timeoutCtx — the same context the test uses and whose cancel is deferred
	// to t.Cleanup — because chromedp ties the browser's lifetime to the
	// context of that first Run; a shorter-lived one would be canceled out
	// from under the test. A real launch means the failures that follow are
	// real.
	if err := chromedp.Do(timeoutCtx); err != nil {
		t.Skipf("Chrome is installed but would not start here: %v", err)
	}

	return timeoutCtx
}

// runSearch loads pageURL and types query into the site's own search box.
func runSearch(t *testing.T, ctx context.Context, pageURL, query string) searchProbe {
	t.Helper()
	quoted, err := json.Marshal(query)
	if err != nil {
		t.Fatalf("marshal query: %v", err)
	}
	const enterQuery = `(() => {
		window.openSearch();
		const input = document.querySelector('.search-input');
		input.value = %s;
		input.dispatchEvent(new Event('input', { bubbles: true }));
	})()`
	const readResults = `(() => {
		const results = document.querySelector('.search-results');
		const hits = Array.from(results.querySelectorAll('.search-result'), el => ({
			href: el.getAttribute('href'),
			title: el.querySelector('.search-result-title').textContent,
			snippet: el.querySelector('.search-result-snippet')?.innerHTML || ''
		}));
		return {
			status: document.querySelector('.search-status').textContent,
			titles: hits.map(hit => hit.title),
			empty: results.textContent,
			hits
		};
	})()`
	var probe searchProbe
	err = chromedp.Do(ctx,
		chromedp.Navigate(pageURL),
		chromedp.WaitReady(chromedp.CSS(".search-input")),
		chromedp.Evaluate[chromedp.Void](fmt.Sprintf(enterQuery, quoted)),
		// Recent pages remain visible but inert until this query finishes,
		// and the menu's titles show while the index is on its way.
		chromedp.Poll[chromedp.Void](`!document.querySelector('.search-results').inert &&
			document.querySelector('.search-status').textContent !== __ui.searchPending`),
		evalInto(readResults, &probe),
	)
	if err != nil {
		t.Fatalf("search for %q failed: %v", query, err)
	}
	return probe
}

// TestSiteSearchInBrowser exercises the query syntaxes the manual documents:
// a quoted phrase used to return nothing because the quote characters went
// into the substring search, and a CJK query typed the natural way — with no
// spaces — matched only when it happened to appear as one contiguous run.
func TestSiteSearchInBrowser(t *testing.T) {
	ctx := newBrowser(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(browserTestSite(t))))
	defer srv.Close()

	cases := []struct {
		query string
		want  string // expected chapter title, "" for no results
	}{
		{"zorbulax", "Intro"},
		{`"zorbulax"`, "Intro"},
		{`"quick brown fox"`, "Intro"},
		{`"Sub heading"`, "Intro"},
		{"数据库", "中文章节"},
		{"数据库索引", "中文章节"},
		{"数据库 索引", "中文章节"},
		{"nosuchwordanywhere", ""},
		{`"fox brown quick"`, ""},
	}
	for _, tc := range cases {
		probe := runSearch(t, ctx, srv.URL+"/intro.html", tc.query)
		if tc.want == "" {
			if len(probe.Titles) != 0 {
				t.Errorf("search %q should find nothing, got %v", tc.query, probe.Titles)
			}
			continue
		}
		var found bool
		for _, title := range probe.Titles {
			if title == tc.want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("search %q: want a result titled %q, got %v (status %q)",
				tc.query, tc.want, probe.Titles, probe.Status)
		}
	}
}

func siteFileURL(dir, page, fragment string) string {
	path := "/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(dir, page)), "/")
	return (&url.URL{Scheme: "file", Path: path, Fragment: fragment}).String()
}

// TestSiteSearchOverFileProtocol opens a site directly from disk, searches from
// a nested page, and follows the result to a heading on a different page.
func TestSiteSearchOverFileProtocol(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Offline Search", Language: "en-US"})
	gen.AddChapter(SiteChapter{Title: "Intro", Filename: "notes/deep/intro.html", Content: `<p>Intro text</p>`})
	gen.AddChapter(SiteChapter{
		Title:    "Reference",
		Filename: "reference/config.html",
		Content:  strings.Repeat(`<p>Long introduction</p>`, 75) + `<h2 id="数据库索引">数据库索引</h2><p>Unique body phrase</p>`,
		Headings: []SiteNavHeading{{Title: "数据库索引", ID: "数据库索引"}},
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	pageURL := siteFileURL(dir, "notes/deep/intro.html", "")

	probe := runSearch(t, ctx, pageURL, "unique body phrase")
	if len(probe.Titles) == 0 || probe.Titles[0] != "数据库索引" {
		t.Fatalf("file:// search didn't rank the matching section ahead of its chapter: %+v", probe)
	}
	var href string
	if err := chromedp.Do(ctx,
		chromedp.Click(chromedp.CSS(".search-result.search-active")),
		chromedp.WaitVisible(chromedp.CSS("#数据库索引")),
		evalInto("location.href", &href),
	); err != nil {
		t.Fatalf("open offline search result: %v", err)
	}
	want := siteFileURL(dir, "reference/config.html", "数据库索引")
	if href != want {
		t.Errorf("result opened %q, want %q", href, want)
	}
}

func TestSiteSearchOverFileProtocolMissingIndex(t *testing.T) {
	ctx := newBrowser(t)
	dir := browserTestSite(t)
	if err := os.Remove(filepath.Join(dir, "search-index.js")); err != nil {
		t.Fatal(err)
	}
	pageURL := siteFileURL(dir, "intro.html", "")
	probe := runSearch(t, ctx, pageURL, "zorbulax")
	if !strings.Contains(probe.Empty, "Search unavailable") || strings.Contains(probe.Empty, "No results") {
		t.Errorf("an incomplete site should show a search error, got %+v", probe)
	}
}

// TestSitePageLoadsSharedAssets checks that moving the stylesheet and the
// script out of every page into cacheable assets/ files did not break the page:
// the CSS has to apply and the script has to run, over http and from disk.
func TestSitePageLoadsSharedAssets(t *testing.T) {
	ctx := newBrowser(t)
	dir := browserTestSite(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	// The page itself must be small — the whole point of the split.
	page, err := os.ReadFile(filepath.Join(dir, "intro.html"))
	if err != nil {
		t.Fatalf("read intro.html: %v", err)
	}
	if len(page) > 40_000 {
		t.Errorf("intro.html is %d bytes; the shared assets should not be inlined", len(page))
	}

	const probeJS = `JSON.stringify({
      sidebar: getComputedStyle(document.querySelector('.sidebar')).position,
      search: typeof window.openSearch,
      active: (document.querySelector('.nav-item.active') || {}).textContent || ''
    })`
	for _, pageURL := range []string{
		srv.URL + "/intro.html",
		"file://" + filepath.ToSlash(filepath.Join(dir, "intro.html")),
	} {
		var raw string
		if err := chromedp.Do(ctx,
			chromedp.Navigate(pageURL),
			chromedp.WaitReady(chromedp.CSS(".sidebar")),
			chromedp.Sleep(500*time.Millisecond),
			evalInto(probeJS, &raw),
		); err != nil {
			t.Fatalf("load %s: %v", pageURL, err)
		}
		var state struct {
			Sidebar string `json:"sidebar"`
			Search  string `json:"search"`
			Active  string `json:"active"`
		}
		if err := json.Unmarshal([]byte(raw), &state); err != nil {
			t.Fatalf("decode probe %q: %v", raw, err)
		}
		if state.Sidebar != "fixed" {
			t.Errorf("%s: stylesheet did not apply (sidebar position %q)", pageURL, state.Sidebar)
		}
		if state.Search != "function" {
			t.Errorf("%s: shared script did not run (openSearch is %q)", pageURL, state.Search)
		}
		if state.Active != "Intro" {
			t.Errorf("%s: script did not receive the page's active file (active nav %q)", pageURL, state.Active)
		}
	}
}

// TestSiteSPACrossDepthImageResolves guards that a content image loads after an
// SPA navigation between pages at different directory depths. It is easy to
// assume the swap resolves the incoming page's relative image URLs against the
// previous page's base (the URL innerHTML is assigned under), which would 404 a
// "assets/pic.png" navigated to from a deeper page. In practice the browser
// defers the image load until after finalizeNavigation's pushState updates the
// base, so the image resolves against the target page and loads — this test
// pins that behavior (both directions, and under subdirectory hosting) so a
// future change to the swap ordering cannot silently break cross-depth images.
func TestSiteSPACrossDepthImageResolves(t *testing.T) {
	ctx := newBrowser(t)

	// clickJS clicks the sidebar link ending in %s, waits for the swapped-in
	// page's #probe image to settle, and reports whether it loaded. __spaMarker
	// survives a client-side swap but not a full reload, so it also proves the
	// swap path — not a fallback full navigation — is what ran.
	clickJS := func(linkSuffix string) string {
		return `(async function() {
      window.__spaMarker = 'alive';
      var link = document.querySelector('.sidebar a[href$="` + linkSuffix + `"]');
      if (!link) return JSON.stringify({ err: 'no-link' });
      link.click();
      var img = null;
      for (var i = 0; i < 100; i++) {
        img = document.getElementById('probe');
        if (img && img.complete && (img.naturalWidth > 0 || img.currentSrc)) break;
        await new Promise(function(r) { setTimeout(r, 50); });
      }
      if (!img) return JSON.stringify({ err: 'no-img' });
      return JSON.stringify({ natural: img.naturalWidth, currentSrc: img.currentSrc, spa: window.__spaMarker === 'alive' });
    })()`
	}

	// probe drives one navigation and returns the settled image state.
	type imageState struct {
		Natural    int    `json:"natural"`
		CurrentSrc string `json:"currentSrc"`
		SPA        bool   `json:"spa"`
		Err        string `json:"err"`
	}
	probe := func(t *testing.T, startURL, linkSuffix string) imageState {
		t.Helper()
		var raw string
		if err := chromedp.Do(ctx,
			chromedp.Navigate(startURL),
			chromedp.WaitReady(chromedp.CSS(".sidebar")),
			chromedp.Sleep(500*time.Millisecond),
			evalInto(clickJS(linkSuffix), &raw, func(p *runtime.EvaluateParams) {
				p.AwaitPromise = new(true)
			}),
		); err != nil {
			t.Fatalf("navigation failed: %v", err)
		}
		var res imageState
		if err := json.Unmarshal([]byte(raw), &res); err != nil {
			t.Fatalf("decode probe %q: %v", raw, err)
		}
		if res.Err != "" {
			t.Fatalf("probe error: %s", res.Err)
		}
		if !res.SPA {
			t.Fatal("navigation fell back to a full reload; the SPA swap path was not exercised")
		}
		return res
	}

	// buildSite writes a three-chapter book with a real root-level asset and one
	// chapter that carries the #probe image at imgSrc.
	buildSite := func(t *testing.T, imgChapter SiteChapter) string {
		t.Helper()
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{Title: "Depth", Language: "en-US"})
		gen.AddChapter(SiteChapter{Title: "Home", Filename: "home.html", Content: "<h1>Home</h1><p>home body.</p>"})
		gen.AddChapter(imgChapter)
		gen.AddChapter(SiteChapter{Title: "Deep", Filename: "part/deep.html", Content: "<h1>Deep</h1><p>deep body.</p>"})
		if err := gen.Generate(dir); err != nil {
			t.Fatalf("Generate failed: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "assets", "pic.png"), crossDepthProbePNG, 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	t.Run("deeper_to_shallower", func(t *testing.T) {
		dir := buildSite(t, SiteChapter{Title: "Root Image", Filename: "rootimg.html",
			Content: `<h1>Root Image</h1><img id="probe" src="assets/pic.png" alt="p">`})
		srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
		defer srv.Close()
		// Start deep (base .../part/), navigate to the root-depth image page.
		res := probe(t, srv.URL+"/part/deep.html", "rootimg.html")
		if strings.Contains(res.CurrentSrc, "/part/") {
			t.Errorf("image fetched from %q (the previous page's base), not root depth", res.CurrentSrc)
		}
		if res.Natural == 0 {
			t.Errorf("image did not load (naturalWidth=0, currentSrc=%q)", res.CurrentSrc)
		}
	})

	t.Run("shallower_to_deeper_subdir_hosting", func(t *testing.T) {
		dir := buildSite(t, SiteChapter{Title: "Deep Image", Filename: "part/deepimg.html",
			Content: `<h1>Deep Image</h1><img id="probe" src="../assets/pic.png" alt="p">`})
		// Serve under /repo/ to mimic GitHub Pages project hosting.
		mux := http.NewServeMux()
		mux.Handle("/repo/", http.StripPrefix("/repo/", http.FileServer(http.Dir(dir))))
		srv := httptest.NewServer(mux)
		defer srv.Close()
		// Start at the root page, navigate to the deep image page.
		res := probe(t, srv.URL+"/repo/home.html", "deepimg.html")
		if !strings.Contains(res.CurrentSrc, "/repo/assets/") {
			t.Errorf("image fetched from %q, want it under /repo/assets/ (the extra ../ was not clamped)", res.CurrentSrc)
		}
		if res.Natural == 0 {
			t.Errorf("image did not load (naturalWidth=0, currentSrc=%q)", res.CurrentSrc)
		}
	})
}

// TestSiteDarkModeHeadingContrast measures what a reader actually sees: h5 and
// h6 used to keep the light theme's near-black heading color on the dark
// background, 1.27:1, effectively invisible.
func TestSiteDarkModeHeadingContrast(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Headings", Language: "en-US"})
	// Every theme colors all six heading levels (internal/theme.ToCSS), which
	// is exactly what the dark overrides have to answer for. Without it the
	// headings just inherit the body color and the bug is invisible.
	gen.SetCSS(":root { --color-link: #004b76; }\nh1, h2, h3, h4, h5, h6 {\n  color: #12344D;\n  font-weight: 600;\n}\n")
	gen.AddChapter(SiteChapter{
		Title:    "Levels",
		Filename: "levels.html",
		Content: "<h1>One</h1><h2>Two</h2><h3>Three</h3>" +
			"<h4>Four</h4><h5>Five</h5><h6>Six</h6>",
	})
	gen.AddChapter(SiteChapter{Title: "Next", Filename: "next.html", Content: "<p>Next chapter</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const probeJS = `(function() {
      document.documentElement.setAttribute('data-theme', 'dark');
      var out = {};
      ['h1','h2','h3','h4','h5','h6'].forEach(function(tag) {
        var el = document.querySelector('.content ' + tag);
        out[tag] = el ? getComputedStyle(el).color : '';
      });
      out.bg = getComputedStyle(document.body).backgroundColor;
      const next = document.querySelector('.page-nav a.next');
      out.navBg = getComputedStyle(next).backgroundColor;
      for (const part of ['nav-title', 'nav-label']) {
        out[part] = getComputedStyle(next.querySelector('.' + part)).color;
      }
      return JSON.stringify(out);
    })()`
	var raw string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/levels.html"),
		chromedp.WaitReady(chromedp.CSS(".content h6")),
		evalInto(probeJS, &raw),
	); err != nil {
		t.Fatalf("load levels.html: %v", err)
	}
	var colors map[string]string
	if err := json.Unmarshal([]byte(raw), &colors); err != nil {
		t.Fatalf("decode probe %q: %v", raw, err)
	}
	bg := parseRGB(t, colors["bg"])
	for _, part := range []string{"nav-title", "nav-label"} {
		if ratio := contrastRatio(parseRGB(t, colors[part]), parseRGB(t, colors["navBg"])); ratio < 4.5 {
			t.Errorf("dark chapter navigation %s contrast %.2f:1, use the dark palette for the label and title", part, ratio)
		}
	}
	for _, tag := range []string{"h1", "h2", "h3", "h4", "h5", "h6"} {
		fg := parseRGB(t, colors[tag])
		if ratio := contrastRatio(fg, bg); ratio < 4.5 {
			t.Errorf("dark mode %s: %s on %s is %.2f:1, below the WCAG AA minimum of 4.5:1",
				tag, colors[tag], colors["bg"], ratio)
		}
	}
}

// parseRGB converts a computed color into the hex form the
// contrast helpers in site_a11y_test.go expect.
func parseRGB(t *testing.T, css string) string {
	t.Helper()
	open := strings.Index(css, "(")
	closeIdx := strings.Index(css, ")")
	if open < 0 || closeIdx < open {
		t.Fatalf("unexpected computed color %q", css)
	}
	// A mixed color computes to "color(srgb r g b)", from 0 to 1.
	if channels := strings.Fields(css[open+1 : closeIdx]); len(channels) == 4 && channels[0] == "srgb" {
		hex := "#"
		for _, c := range channels[1:] {
			v, err := strconv.ParseFloat(c, 64)
			if err != nil {
				t.Fatalf("unexpected computed color %q: %v", css, err)
			}
			hex += fmt.Sprintf("%02x", int(math.Round(v*255)))
		}
		return hex
	}
	parts := strings.Split(css[open+1:closeIdx], ",")
	if len(parts) < 3 {
		t.Fatalf("unexpected computed color %q", css)
	}
	hex := "#"
	for _, p := range parts[:3] {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			t.Fatalf("unexpected computed color %q: %v", css, err)
		}
		hex += string("0123456789abcdef"[v>>4]) + string("0123456789abcdef"[v&0xf])
	}
	return hex
}

// TestSiteEscapeAndMobileSidebarStateTrap pins two coupled sidebar-state
// defects. Pressing Escape to close the search overlay used to fall through to
// the document-level handler, which collapsed the sidebar and persisted that
// choice to localStorage; on a phone that persisted flag then pinned the
// drawer off-screen forever, because body.sidebar-collapsed's
// translateX(-100%) outranks .sidebar.open — the reader got the dark backdrop
// with no sidebar and no way out.
func TestSiteEscapeAndMobileSidebarStateTrap(t *testing.T) {
	ctx := newBrowser(t)
	dir := browserTestSite(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const escProbe = `(async function() {
      try { localStorage.clear(); } catch (e) {}
      window.openSearch();
      var input = document.querySelector('.search-input');
      input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      await new Promise(function(r) { setTimeout(r, 150); });
      var ls = null;
      try { ls = localStorage.getItem('mdpress-sidebar-collapsed:/'); } catch (e) {}
      return JSON.stringify({
        collapsed: document.body.classList.contains('sidebar-collapsed'),
        persisted: ls
      });
    })()`
	var raw string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.WaitReady(chromedp.CSS(".search-input")),
		evalInto(escProbe, &raw, func(p *runtime.EvaluateParams) {
			p.AwaitPromise = new(true)
		}),
	); err != nil {
		t.Fatalf("escape probe failed: %v", err)
	}
	var esc struct {
		Collapsed bool    `json:"collapsed"`
		Persisted *string `json:"persisted"`
	}
	if err := json.Unmarshal([]byte(raw), &esc); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if esc.Collapsed || (esc.Persisted != nil && *esc.Persisted == "1") {
		t.Errorf("closing search with Escape collapsed the sidebar (collapsed=%v persisted=%v)", esc.Collapsed, esc.Persisted)
	}

	// Mobile: with the trap state pre-seeded, opening the drawer must clear it.
	const mobileProbe = `(async function() {
      try { localStorage.setItem('mdpress-sidebar-collapsed:/', '1'); } catch (e) {}
      document.body.classList.add('sidebar-collapsed');
      document.querySelector('.sidebar-toggle').click();
      await new Promise(function(r) { setTimeout(r, 350); });
      var sb = document.querySelector('.sidebar');
      var x = new DOMMatrixReadOnly(getComputedStyle(sb).transform).m41;
      return JSON.stringify({ open: sb.classList.contains('open'), x: x,
        collapsed: document.body.classList.contains('sidebar-collapsed') });
    })()`
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(375, 812),
		chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.WaitReady(chromedp.CSS(".sidebar-toggle")),
		evalInto(mobileProbe, &raw, func(p *runtime.EvaluateParams) {
			p.AwaitPromise = new(true)
		}),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatalf("mobile probe failed: %v", err)
	}
	var mob struct {
		Open      bool    `json:"open"`
		X         float64 `json:"x"`
		Collapsed bool    `json:"collapsed"`
	}
	if err := json.Unmarshal([]byte(raw), &mob); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if !mob.Open {
		t.Fatal("tapping the toggle did not mark the drawer open")
	}
	if mob.X < 0 {
		t.Errorf("drawer is open but still translated off-screen (x=%v, sidebar-collapsed=%v)", mob.X, mob.Collapsed)
	}
}

// TestSiteProseMeasureIsCapped pins the reading measure on wide screens. The
// content column grows to 1200px at 1920px viewports, and prose used to grow
// with it — ~158 characters per line, double the readable range — while the
// print-point theme size rendered body text at 14.7px. Prose now holds ~66ch;
// tables, code blocks and figures keep the full column, which is what
// actually benefits from the width.
func TestSiteProseMeasureIsCapped(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Measure", Language: "en-US"})
	long := strings.Repeat("Lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod. ", 8)
	gen.AddChapter(SiteChapter{
		Title: "One", Filename: "one.html",
		Content: `<h1>One</h1><p id="probe">` + long + `</p><pre><code>` + strings.Repeat("wide ", 60) + `</code></pre>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var raw string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1920, 1000),
		chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.WaitReady(chromedp.CSS("#probe")),
		evalInto(`JSON.stringify({
			p: document.getElementById('probe').getBoundingClientRect().width,
			pre: document.querySelector('.content pre').getBoundingClientRect().width
		})`, &raw),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	var r struct{ P, Pre float64 }
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if r.P > 850 {
		t.Errorf("prose measure is uncapped on a wide viewport: %.0fpx", r.P)
	}
	if r.Pre <= r.P+50 {
		t.Errorf("code blocks should keep the full column width (pre=%.0fpx, prose=%.0fpx)", r.Pre, r.P)
	}
}

// Code, tables and pictures share the edges of the text. What does not fit
// grows to both sides, so everything stays on one axis.
func TestSiteBlocksShareTheEdgesOfTheText(t *testing.T) {
	ctx := newBrowser(t)
	for _, lang := range []string{"zh-CN", "en"} {
		dir := t.TempDir()
		gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: lang})
		cells := func(cell string) string { return `<tr>` + strings.Repeat(`<td>`+cell+`</td>`, 4) + `</tr>` }
		gen.AddChapter(SiteChapter{
			Title: "One", Filename: "one.html",
			Content: `<h1>One</h1><p id="text">` + strings.Repeat("A line of text. ", 40) + `</p>
				<pre class="same"><code>short</code></pre>
				<table class="same"><tbody>` + cells("a cell of several words that can wrap onto other lines") + `</tbody></table>
				<blockquote class="same"><p>Quoted.</p></blockquote>
				<pre class="wide"><code>` + strings.Repeat("0123456789", 11) + `</code></pre>
				<table class="wide"><tbody>` + cells(strings.Repeat("x", 30)) + `</tbody></table>
				<p class="caption">Table 1 Words</p>`,
		})
		if err := gen.Generate(dir); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
		defer srv.Close()

		const faults = `(() => {
			const box = el => (el.closest('.code-wrapper, .table-scroll') || el).getBoundingClientRect(), found = [];
			const text = box(document.getElementById('text')), column = document.getElementById('main-content').getBoundingClientRect();
			for (const el of document.querySelectorAll('.content > h1, .same, .wide, .caption, .page-nav')) {
				const own = box(el), name = el.tagName + '.' + el.className + ' ' + own.width + ' beside ' + text.width;
				if (!own.width) continue;
				if (Math.abs(own.left + own.right - text.left - text.right) > 1.5) found.push('off center: ' + name);
				if (el.matches('h1, .same, .page-nav') && Math.abs(own.width - text.width) > 1) found.push('not as wide: ' + name);
				if (el.matches('.wide') && (own.width < text.width + 20 || own.right > column.right)) found.push('did not grow: ' + name);
			}
			if (document.documentElement.scrollWidth > innerWidth) found.push('the page scrolls sideways');
			return found.join('; ');
		})()`
		var got string
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(1920, 1000),
			chromedp.Navigate(srv.URL+"/one.html"),
			chromedp.WaitReady(chromedp.CSS(".table-scroll")),
			evalInto(faults, &got),
		); err != nil {
			t.Fatal(err)
		}
		if got != "" {
			t.Errorf("%s: %s", lang, got)
		}
	}
}

// On a phone, what is wider than the page scrolls inside its own block and
// never makes the whole page move sideways.
func TestSiteWideBlocksDoNotWidenAPhonePage(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "en"})
	long := strings.Repeat("0123456789", 8)
	gen.AddChapter(SiteChapter{
		Title: "One", Filename: "one.html",
		// The formula as KaTeX lays it out; the button as for a link's preview.
		Content: `<h1>One</h1>
			<p><span class="katex-display" style="display:block"><span class="katex wide" style="display:block; white-space:nowrap">` + long + `</span></span></p>
			<table><tbody><tr><td>` + long + `</td><td>` + long + `<button style="position:absolute">Preview</button></td></tr></tbody></table>
			<pre><code>` + long + `</code></pre>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var page float64
	var scrolls bool
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(390, 844),
		chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.WaitReady(chromedp.CSS(".table-scroll")),
		evalInto(`document.documentElement.scrollWidth`, &page),
		evalInto(`[...document.querySelectorAll('.katex.wide, .table-scroll, .content pre')].every(el => {
			el.scrollLeft = 40;
			return el.scrollLeft === 40;
		})`, &scrolls),
	); err != nil {
		t.Fatal(err)
	}
	if page > 390 {
		t.Errorf("the page is %.0fpx wide on a 390px phone", page)
	}
	if !scrolls {
		t.Error("a wide block does not scroll")
	}
}

// Chinese lines stop at 44 characters, wider than the Latin measure and still
// short enough to find the start of the next line.
func TestSiteChineseProseUsesAWiderMeasure(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "阅读测试", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{
		Title: "正文", Filename: "one.html",
		Content: `<h1>正文</h1><p>` + strings.Repeat("这是一段用来检查阅读宽度的正文。", 16) +
			`</p><pre><code>` + strings.Repeat("wide ", 60) + `</code></pre>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const probe = `({
		prose: document.querySelector('.content > p').getBoundingClientRect().width,
		heading: document.querySelector('.content > h1').getBoundingClientRect().width,
		code: document.querySelector('.content pre').getBoundingClientRect().width,
		page: document.documentElement.scrollWidth
	})`
	var desktop, mobile struct{ Prose, Heading, Code, Page float64 }
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1920, 1000),
		chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.WaitReady(chromedp.CSS(".content > p")),
		evalInto(probe, &desktop),
		chromedp.EmulateViewport(375, 812),
		chromedp.Navigate(srv.URL+"/one.html?mobile"),
		chromedp.WaitReady(chromedp.CSS(".content > p")),
		evalInto(probe, &mobile),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	if desktop.Prose < 680 || desktop.Prose > 740 || desktop.Heading != desktop.Prose {
		t.Errorf("Chinese prose and headings should share a wider capped measure: %+v", desktop)
	}
	if desktop.Code <= desktop.Prose {
		t.Errorf("code should keep the full column width: %+v", desktop)
	}
	if mobile.Page > 375 || mobile.Prose < 330 || mobile.Prose != mobile.Heading {
		t.Errorf("Chinese chapter should fit the mobile viewport: %+v", mobile)
	}
}

// Some Macs draw the ideographs of the system font wider than 1em. A line of
// 44 characters still fits there, and no line holds 45 anywhere.
func TestSiteLineHolds44CharactersOfAnyWidth(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "阅读测试", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{
		Title: "正文", Filename: "one.html",
		Content: `<h1>正文</h1><p>` + strings.Repeat("国", 44) + `</p><p>` + strings.Repeat("国", 45) + `</p>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const lines = `(async () => {
		document.body.style.letterSpacing = SPACING;
		const paragraphs = [...document.querySelectorAll('.content > p')], range = document.createRange();
		// The ruler can change the column width during resize delivery. Wait
		// for the current width and the line breaks queued for it by phrases.js.
		await new Promise(done => {
			new ResizeObserver(([entry], observer) => {
				if (entry.borderBoxSize[0].inlineSize !== entry.target.getBoundingClientRect().width) return;
				observer.disconnect();
				requestAnimationFrame(done);
			}).observe(paragraphs[0]);
		});
		const lines = paragraphs.map(p => {
			range.selectNodeContents(p);
			return new Set([...range.getClientRects()].map(r => Math.round(r.top))).size;
		});
		range.selectNodeContents(paragraphs[0]);
		const width = range.getBoundingClientRect().width / 44 / parseFloat(getComputedStyle(paragraphs[0]).fontSize);
		return [...lines, width > .99 ? 1 : 0];
	})()`
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1920, 1000),
		chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.WaitReady(chromedp.CSS(".content > p")),
	); err != nil {
		t.Fatalf("open: %v", err)
	}
	// 0.3px is what such a Mac adds at 16px.
	for _, spacing := range []string{"'0.3px'", "''"} {
		var got []int
		if err := chromedp.Do(ctx, evalInto(strings.Replace(lines, "SPACING", spacing, 1), &got,
			func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) })); err != nil {
			t.Fatalf("spacing %s: %v", spacing, err)
		}
		// Without a Chinese font the box drawn for each character is narrower,
		// and more of them fit.
		if len(got) == 3 && got[0] == 1 && got[1] == 1 && got[2] == 0 {
			t.Skip("no Chinese font on this machine")
		}
		if len(got) != 3 || got[0] != 1 || got[1] != 2 {
			t.Errorf("letter spacing %s: 44 and 45 characters take %v lines, want [1 2 1]", spacing, got)
		}
	}
}

// A long chapter shows its first screens before the rest of it is laid out.
// The rest follows at once, and a jump into it still lands on its target.
func TestSiteLongChapterComesInWhole(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "长章", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "首章", Filename: "one.html", Content: "<h1>首章</h1><p>开头。</p>"})
	long := "<h1>长章</h1>" + strings.Repeat("<p>"+strings.Repeat("这是很长的一段正文。", 30)+"</p>", 80) +
		`<h2 id="late">后面的一节</h2><pre><code>` + strings.Repeat("wide ", 200) + "</code></pre>" +
		strings.Repeat("<p>"+strings.Repeat("这是很长的一段正文。", 30)+"</p>", 20)
	gen.AddChapter(SiteChapter{Title: "长章", Filename: "two.html", Content: long})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const turn = `(async () => {
		const main = document.querySelector('.content'), result = { held: false };
		new MutationObserver(() => { if (main.querySelector('.page-rest')) result.held = true; })
			.observe(main, { subtree: true, childList: true, attributes: true, attributeFilter: ['class'] });
		window.sameDocument = true;
		window.__mdpressNavigate(ADDRESS);
		while (!main.querySelector('#late') || main.querySelector('.page-rest')) await new Promise(done => setTimeout(done, 10));
		// The page may still be scrolling to its section.
		for (let at = NaN; at !== scrollY; ) { at = scrollY; await new Promise(done => setTimeout(done, 300)); }
		const late = main.querySelector('#late').getBoundingClientRect();
		result.same = window.sameDocument === true;
		result.late = late.top;
		result.high = late.height;
		result.scrolls = main.querySelector('pre').tabIndex === 0;
		result.window = innerHeight;
		return result;
	})()`
	var start, jump struct {
		Held, Same, Scrolls bool
		Late, High, Window  float64
	}
	await := func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1200, 800),
		chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.WaitReady(chromedp.CSS(".page-nav a.next")),
		evalInto(strings.Replace(turn, "ADDRESS", "'two.html'", 1), &start, await),
		chromedp.Navigate(srv.URL+"/one.html?again"),
		chromedp.WaitReady(chromedp.CSS(".page-nav a.next")),
		evalInto(strings.Replace(turn, "ADDRESS", "'two.html#late'", 1), &jump, await),
	); err != nil {
		t.Fatalf("turn: %v", err)
	}
	if !start.Held || !start.Same || !start.Scrolls || start.High == 0 || start.Late < 3*start.Window {
		t.Errorf("a chapter from its start should hold its later blocks, then lay them all out: %+v", start)
	}
	if !jump.Same || !jump.Scrolls || jump.Late < 0 || jump.Late > jump.Window/2 {
		t.Errorf("a jump should land on its section: %+v", jump)
	}
}

// A chapter whose link the reader points at is parsed, and its words marked,
// before the click. It must end up the same page as one that was not.
func TestSitePreparedChapterIsTheSamePage(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "预备", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "首章", Filename: "one.html", Content: "<h1>首章</h1><p>开头。</p>"})
	line := "这是第一屏里需要分词的一段正文，使用 mdPress 与上下文。"
	gen.AddChapter(SiteChapter{Title: "长章", Filename: "two.html", Content: `<h1 id="top">预备好的章节标题文字</h1>` +
		`<p lang="ja">この文章は日本語で書かれているので、ここでは区切らない。</p>` +
		"<ul><li><p>" + line + "</p></li><li>" + line + "<code>a b</code></li></ul>" +
		"<table><tr><td>" + strings.Repeat("没有标点的很长一格", 5) + "</td><td><p>" + line + "</p></td></tr></table>" +
		"<pre><code>x</code></pre>" + strings.Repeat("<p>"+strings.Repeat(line, 6)+"</p>", 40) +
		`<h2 id="late">后面的一节标题文字</h2><p>` + line + "</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const turn = `(async () => {
		const main = document.querySelector('.content'), wait = ms => new Promise(done => setTimeout(done, ms));
		const result = { prepared: 0, clicked: 0 }, swap = main.replaceChildren;
		main.replaceChildren = function(page) { result.prepared = page.querySelectorAll('.phrase-wrapped').length; return swap.apply(this, arguments); };
		main.addEventListener('click', () => result.clicked++);
		const link = document.querySelector('.page-nav a.next');
		if (POINT) {
			link.dispatchEvent(new MouseEvent('mouseover', { bubbles: true }));
			// Hover schedules preparation after the fetch. A click before
			// then legitimately opens a fresh chapter, even on localhost.
			const chapter = await window.__mdpressPreviewPage(new URL(link.href));
			const start = Date.now();
			while (!chapter.prepared) {
				if (Date.now() - start > 10000) throw Error('hover did not prepare the next chapter');
				await wait(10);
			}
		}
		link.click();
		main.click(); // The old chapter takes no clicks any more.
		result.away = result.clicked;
		while (!main.querySelector('#late') || main.querySelector('.page-rest')) await wait(10);
		// The words of the last paragraph are marked last, after a while on a busy machine.
		while (!main.querySelector('#late + .phrase-wrapped')) await wait(10);
		for (let page = ''; page !== main.innerHTML; await wait(500)) page = main.innerHTML;
		result.active = document.querySelector('.toc-link.toc-active')?.textContent || '';
		result.page = main.innerHTML;
		return result;
	})()`
	type page struct {
		Prepared, Away int
		Active, Page   string
	}
	var fresh, ready page
	await := func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }
	for point, to := range map[string]*page{"false": &fresh, "true": &ready} {
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(1200, 800),
			chromedp.Navigate(srv.URL+"/one.html?"+point),
			chromedp.WaitReady(chromedp.CSS(".page-nav a.next")),
			evalInto(strings.Replace(turn, "POINT", point, 1), to, await),
		); err != nil {
			t.Fatalf("turn: %v", err)
		}
	}
	if fresh.Prepared != 0 || ready.Prepared == 0 {
		t.Errorf("only the chapter pointed at should be prepared: %d and %d blocks", fresh.Prepared, ready.Prepared)
	}
	if fresh.Page != ready.Page || !strings.Contains(ready.Page, "phrase-wrapped") {
		t.Errorf("a prepared chapter differs:\n%s\n--- from\n%s", ready.Page, fresh.Page)
	}
	if ready.Away != 1 || fresh.Away != 1 { // The link's own click is one.
		t.Errorf("the chapter being left took a click: %d and %d", fresh.Away, ready.Away)
	}
	if ready.Active != "" || fresh.Active != "" {
		t.Errorf("no section has been reached yet, but %q and %q are marked", fresh.Active, ready.Active)
	}
}

// TestSiteSidebarScrollsToActiveOnLoad reproduces the fresh-load race: the
// nav-activation pass runs from the bottom-of-body script, which can execute
// before the external stylesheet has applied, so scrollIntoView computed the
// active item's position against unstyled layout and the sidebar stayed at
// scrollTop 0 with the highlight far below the fold. SPA navigation — running
// against settled layout — always scrolled correctly. The stylesheet is
// deliberately delayed here to force that ordering deterministically.
func TestSiteSidebarScrollsToActiveOnLoad(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Deep Nav", Language: "en-US"})
	for i := 1; i <= 80; i++ {
		gen.AddChapter(SiteChapter{
			Title:    fmt.Sprintf("Chapter %02d", i),
			Filename: fmt.Sprintf("ch%02d.html", i),
			Content:  fmt.Sprintf("<h1>Chapter %02d</h1><p>Body.</p>", i),
		})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".css") {
			time.Sleep(300 * time.Millisecond)
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()

	var raw string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(srv.URL+"/ch70.html"),
		chromedp.WaitReady(chromedp.CSS("body")),
		evalInto(`new Promise(function(resolve) {
			function probe() {
				// Give the load handler a frame to run after the load event.
				setTimeout(function() {
					var sb = document.querySelector('.sidebar');
					var active = document.querySelector('.nav-item.active');
					var sbRect = sb.getBoundingClientRect();
					var aRect = active ? active.getBoundingClientRect() : null;
					resolve(JSON.stringify({
						scrollTop: sb.scrollTop,
						visible: aRect !== null && aRect.top >= sbRect.top && aRect.bottom <= sbRect.bottom
					}));
				}, 100);
			}
			if (document.readyState === 'complete') { probe(); }
			else { window.addEventListener('load', probe); }
		})`, &raw, func(p *runtime.EvaluateParams) {
			p.AwaitPromise = new(true)
		}),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	var r struct {
		ScrollTop float64
		Visible   bool
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if r.ScrollTop == 0 || !r.Visible {
		t.Errorf("active sidebar item is not in view after initial load (scrollTop=%.0f, visible=%v)", r.ScrollTop, r.Visible)
	}
}

// TestSiteWideTablesScrollOnMobile: cells carried word-break:break-word, so on
// a phone a table wider than the viewport crushed its columns and broke
// identifiers character by character instead of scrolling. Tables are now
// wrapped in an overflow container; the long token must stay on one line and
// the page itself must not overflow sideways.
func TestSiteWideTablesScrollOnMobile(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Tables", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title: "Wide", Filename: "wide.html",
		Content: `<h1>Wide</h1><table><tr><th>Setting</th><th>Description</th></tr>` +
			`<tr><td id="tok">EnableExperimentalCrossReferenceResolutionStrategy</td>` +
			`<td>Turns on the very long experimental resolver flag documented here.</td></tr></table>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var raw string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(375, 812, chromedp.EmulateScale(1)),
		chromedp.Navigate(srv.URL+"/wide.html"),
		chromedp.WaitReady(chromedp.CSS("#tok")),
		evalInto(`(function() {
			var td = document.getElementById('tok');
			var wrap = td.closest('.table-scroll');
			// Count the line boxes the identifier occupies: an unbroken token
			// is exactly one; the old word-break:break-word shredded it into
			// several. (The cell's own height is useless here — the row is as
			// tall as its tallest sibling cell.)
			var range = document.createRange();
			range.selectNodeContents(td);
			var lines = range.getClientRects().length;
			return JSON.stringify({
				wrapped: wrap !== null,
				scrolls: wrap !== null && wrap.scrollWidth > wrap.clientWidth + 1,
				region: wrap !== null && wrap.tabIndex === 0 && wrap.getAttribute('role') === 'region' &&
					wrap.getAttribute('aria-label') === 'Table 1',
				shredded: lines > 1,
				pageOverflow: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1
			});
		})()`, &raw),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	var r struct{ Wrapped, Scrolls, Region, Shredded, PageOverflow bool }
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if !r.Wrapped || !r.Scrolls {
		t.Errorf("wide table should scroll inside a wrapper (wrapped=%v, scrolls=%v)", r.Wrapped, r.Scrolls)
	}
	if !r.Region {
		t.Error("a table that scrolls sideways should be a named, keyboard-focusable region")
	}
	if r.Shredded {
		t.Error("long identifier in a table cell is still broken character by character")
	}
	if r.PageOverflow {
		t.Error("wide table overflows the page instead of its own container")
	}
}

// TestSiteContentIsKeyboardAndScreenReaderReachable covers what axe-core
// reported on the example book: a heading's permalink took the focus while
// hidden from assistive technology, a code block that scrolled could not be
// reached from the keyboard, task list checkboxes had no name, and the page
// outline spelled a footnote marker into its heading ("Notes1").
func TestSiteContentIsKeyboardAndScreenReaderReachable(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Reach", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title: "Reach", Filename: "reach.html",
		Content: `<h1>Reach</h1><h2 id="notes">Notes<sup id="fnref:1"><a href="#fn:1" class="footnote-ref" role="doc-noteref">1</a></sup></h2>` +
			`<p>See <a href="#notes">the notes</a>.</p>` +
			`<ul><li><input checked="" disabled="" type="checkbox"> Install mdpress</li></ul>` +
			`<pre id="short"><code>ok</code></pre>` +
			`<pre id="wide"><code>` + strings.Repeat("wide_identifier_", 40) + `</code></pre>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var raw string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/reach.html"),
		chromedp.WaitReady(chromedp.CSS("#notes .header-anchor")),
		evalInto(`(function() {
			var anchor = document.querySelector('#notes .header-anchor');
			var wide = document.getElementById('wide'), short = document.getElementById('short');
			var link = getComputedStyle(document.querySelector('.content p a'));
			return JSON.stringify({
				anchorHidden: anchor.getAttribute('aria-hidden'),
				anchorLabel: anchor.getAttribute('aria-label'),
				toc: Array.from(document.querySelectorAll('.page-toc-nav a')).map(function(a) { return a.textContent; }),
				checkbox: document.querySelector('.content li > input').getAttribute('aria-label'),
				wide: [wide.tabIndex, wide.getAttribute('role'), wide.getAttribute('aria-label')],
				shortFocusable: short.hasAttribute('tabindex'),
				underline: link.textDecorationLine
			});
		})()`, &raw),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	var r struct {
		AnchorHidden, AnchorLabel, Checkbox, Underline string
		TOC                                            []string
		Wide                                           []any
		ShortFocusable                                 bool
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if r.AnchorHidden != "" || r.AnchorLabel != "Link to this section" {
		t.Errorf("heading permalink: aria-hidden=%q aria-label=%q, want a labeled, visible anchor", r.AnchorHidden, r.AnchorLabel)
	}
	if len(r.TOC) != 1 || r.TOC[0] != "Notes" {
		t.Errorf("page outline = %q, want [Notes] without the footnote number", r.TOC)
	}
	if r.Checkbox != "Install mdpress" {
		t.Errorf("task checkbox label = %q, want the item's text", r.Checkbox)
	}
	if fmt.Sprint(r.Wide) != "[0 region Code block 2]" {
		t.Errorf("wide code block = %v, want a focusable region named \"Code block 2\"", r.Wide)
	}
	if r.ShortFocusable {
		t.Error("a code block that does not scroll should not be a tab stop")
	}
	if r.Underline != "underline" {
		t.Errorf("body link text-decoration-line = %q, want underline so it is not told apart by color alone", r.Underline)
	}
}

// TestSiteDarkModeMermaidIsNotAWhiteBlock: a diagram drawn at build time for
// a white page used to sit on a white card in dark mode, the brightest thing
// on the screen. It now keeps the page's background and turns its colors
// around; a PlantUML diagram, whose authored colors may matter, keeps the card.
func TestSiteDarkModeMermaidIsNotAWhiteBlock(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Diagrams", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title: "Diagrams", Filename: "diagrams.html",
		Content: `<h1>Diagrams</h1><div class="mermaid-diagram"><svg id="m" viewBox="0 0 10 10" width="10" height="10"><rect width="10" height="10" fill="#ececff"/></svg></div>` +
			`<div class="plantuml-diagram"><svg id="p" viewBox="0 0 10 10" width="10" height="10"></svg></div>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var raw string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/diagrams.html"),
		chromedp.WaitReady(chromedp.CSS("#m")),
		evalInto(`(function() {
			document.documentElement.setAttribute('data-theme', 'dark');
			var m = getComputedStyle(document.getElementById('m')), p = getComputedStyle(document.getElementById('p'));
			return JSON.stringify({mermaidBackground: m.backgroundColor, mermaidFilter: m.filter, plantumlBackground: p.backgroundColor});
		})()`, &raw),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	var r struct{ MermaidBackground, MermaidFilter, PlantumlBackground string }
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if r.MermaidBackground != "rgba(0, 0, 0, 0)" || !strings.Contains(r.MermaidFilter, "invert") {
		t.Errorf("dark Mermaid diagram: background %s, filter %q; want transparent and inverted", r.MermaidBackground, r.MermaidFilter)
	}
	if r.PlantumlBackground != "rgb(255, 255, 255)" {
		t.Errorf("dark PlantUML diagram background = %s, want its white card", r.PlantumlBackground)
	}
}

// TestSiteTableKeepsCJKPhrasesWhole: Chinese may break between any two
// characters, so automatic table layout squeezed a column of two-character
// labels to one character per line and split inline code such as 存款服务
// across lines. Short phrases and code now stay whole; a cell with more than a
// short label breaks between words. Safari ends no line after a comma there, so
// such a table ran out of the page.
func TestSiteTableKeepsCJKPhrasesWhole(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "表格", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{
		Title: "表格", Filename: "cjk.html",
		Content: `<h1>表格</h1><table><tr><th>阶段</th><th>做什么</th><th>要回答的问题</th></tr>` +
			`<tr><td id="label">规划</td><td>合入代码，构建制品，分析影响范围</td>` +
			`<td>这次部署哪份镜像、用哪份配置？除了 <code id="code">存款服务</code>，夜里补发交易的定时任务也会来记账吗？</td></tr>` +
			`<tr><td>收尾</td><td>清理旧代码、旧开关和旧数据结构</td>` +
			`<td id="long">很长的无标点中文单元格内容测试一下表格在窄屏的时候会不会被撑得非常宽</td></tr></table>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var raw string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1000, 900, chromedp.EmulateScale(1)),
		chromedp.Navigate(srv.URL+"/cjk.html"),
		chromedp.WaitReady(chromedp.CSS("#label")),
		evalInto(`(function() {
			function lines(el) {
				var range = document.createRange();
				range.selectNodeContents(el);
				var tops = {};
				Array.prototype.forEach.call(range.getClientRects(), function(r) { tops[Math.round(r.top)] = true; });
				return Object.keys(tops).length;
			}
			return JSON.stringify({
				label: lines(document.getElementById('label')),
				code: lines(document.getElementById('code')),
				longRun: document.getElementById('long').classList.contains('cell-long-run'),
				labelRun: document.getElementById('label').classList.contains('cell-long-run')
			});
		})()`, &raw),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	var r struct {
		Label, Code       int
		LongRun, LabelRun bool
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if r.Label != 1 {
		t.Errorf("two-character label spans %d lines, want 1", r.Label)
	}
	if r.Code != 1 {
		t.Errorf("inline code in a table cell spans %d lines, want 1", r.Code)
	}
	if !r.LongRun || r.LabelRun {
		t.Errorf("only a cell with more than a short label should break between words (long=%v, label=%v)", r.LongRun, r.LabelRun)
	}
}

// TestSiteCopyButtonKeyboardAndFallback covers two silent failures: the copy
// button was hover-revealed only, so a keyboard user tabbing onto it focused
// an invisible control; and when navigator.clipboard.writeText rejected (as it
// does without clipboard permission — headless Chrome included), the catch
// swallowed the error and the click did nothing. Focus must reveal the button
// and a click must reach the "Copied" state via the legacy fallback.
func TestSiteCopyButtonKeyboardAndFallback(t *testing.T) {
	ctx := newBrowser(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(browserTestSiteWithCode(t))))
	defer srv.Close()

	// Real key presses and clicks (CDP input events) rather than script
	// calls: :focus-visible needs genuine keyboard input, and the legacy
	// execCommand fallback needs user activation.
	var hidden, focused, raw string
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(srv.URL+"/code.html"),
		chromedp.WaitReady(chromedp.CSS(".copy-btn")),
		evalInto(`getComputedStyle(document.querySelector('.copy-btn')).opacity`, &hidden),
		// Force the modern clipboard API to refuse, as it does under a
		// permissions policy or an unfocused document, so the click below
		// exercises the execCommand fallback rather than the happy path.
		chromedp.Evaluate[chromedp.Void](`void Object.defineProperty(navigator.clipboard, 'writeText', {
			value: function() { return Promise.reject(new Error('denied')); }
		})`),
	); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	for i := 0; i < 40; i++ {
		var onButton bool
		if err := chromedp.Do(ctx,
			browsertest.Keys("\t"),
			evalInto(`document.activeElement !== null && document.activeElement.classList.contains('copy-btn')`, &onButton),
		); err != nil {
			t.Fatalf("tabbing failed: %v", err)
		}
		if onButton {
			break
		}
		if i == 39 {
			t.Fatal("never reached the copy button by keyboard")
		}
	}
	if err := chromedp.Do(ctx,
		// Wait out the opacity transition instead of sleeping a fixed time —
		// a slow CI runner read 0.85 mid-transition with a flat sleep.
		evalInto(`new Promise(function(resolve) {
			var btn = document.querySelector('.copy-btn');
			var start = Date.now();
			(function check() {
				var o = getComputedStyle(btn).opacity;
				if (o === '1' || Date.now() - start > 3000) return resolve(o);
				setTimeout(check, 50);
			})();
		})`, &focused, func(p *runtime.EvaluateParams) {
			p.AwaitPromise = new(true)
		}),
		chromedp.Click(chromedp.CSS(".copy-btn")),
		chromedp.Sleep(400*time.Millisecond),
		evalInto(`JSON.stringify({
			copied: document.querySelector('.copy-btn').classList.contains('copied'),
			label: document.querySelector('.copy-btn').textContent
		})`, &raw),
		chromedp.EmulateViewport(0, 0),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	var r struct {
		Label  string
		Copied bool
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if hidden != "0" {
		t.Errorf("copy button should be hidden until hover/focus, opacity=%s", hidden)
	}
	if focused != "1" {
		t.Errorf("keyboard focus should reveal the copy button, opacity=%s", focused)
	}
	if !r.Copied {
		t.Errorf("click did not reach the copied state (label=%q) — clipboard rejection must fall back", r.Label)
	}
}

func browserTestSiteWithCode(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Code", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title: "Code", Filename: "code.html",
		Content: `<h1>Code</h1><pre><code>echo hello world</code></pre>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	return dir
}

// TestSitePrintLinksAreUnderlined: in print, every color is forced to black —
// including links — so the underline is the only thing marking a link on
// paper. The print rule used a bare element selector that .content a's
// screen-mode `text-decoration: none` outranked, leaving printed links
// indistinguishable from body text (and the old blue color rule was dead for
// the same reason: the global black !important always won).
func TestSitePrintLinksAreUnderlined(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Print", Language: "en-US"})
	gen.AddChapter(SiteChapter{
		Title: "Links", Filename: "links.html",
		Content: `<h1>Links</h1><p><a id="ext" href="https://example.com">external</a></p>`,
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var raw string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/links.html"),
		chromedp.WaitReady(chromedp.CSS("#ext")),
		chromedp.Func(func(c context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(c, t, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: "print"})
			return err
		}),
		evalInto(`JSON.stringify({
			color: getComputedStyle(document.getElementById('ext')).color,
			deco: getComputedStyle(document.getElementById('ext')).textDecorationLine
		})`, &raw),
		chromedp.Func(func(c context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(c, t, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{})
			return err
		}),
	); err != nil {
		t.Fatalf("probe failed: %v", err)
	}
	var r struct{ Color, Deco string }
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	if r.Color != "rgb(0, 0, 0)" {
		t.Errorf("printed links should be black like the rest of the page, got %s", r.Color)
	}
	if r.Deco != "underline" {
		t.Errorf("printed links must be underlined to be recognizable, got %q", r.Deco)
	}
}

func TestDesktopContentsStaysOpenWhileReading(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Reader", Language: "en-US"})
	gen.ReadingPreview = true
	gen.AddChapter(SiteChapter{
		Title:    "First",
		Filename: "first.html",
		Content: "<h1 id=\"first\">First</h1>" + strings.Repeat("<p>A paragraph above the second section.</p>", 28) +
			"<h2 id=\"section\">Second section</h2>" + strings.Repeat("<p>A paragraph below the heading.</p>", 28),
	})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}

	const probe = `(() => {
	  const sidebar = document.querySelector('.sidebar');
	  const toggle = document.querySelector('.sidebar-toggle');
	  const article = document.getElementById('main-content');
	  const section = document.querySelector('.main-body > .page-toc a[href="#section"]');
	  if (sidebar.inert || !section || getComputedStyle(document.querySelector('.page-header')).display !== 'none' ||
	      sidebar.getBoundingClientRect().right > article.getBoundingClientRect().left) {
	    return 'the preview should start with docked book contents and a page outline';
	  }
	  article.focus();
	  article.click();
	  section.click();
	  const heading = document.getElementById('section').getBoundingClientRect();
	  if (sidebar.inert || location.hash !== '#section' || heading.top < 0 || heading.top >= 32) {
	    return 'heading navigation should jump without hiding book contents';
	  }
	  sidebar.querySelector('.sidebar-close').focus();
	  document.activeElement.dispatchEvent(new KeyboardEvent('keydown', {key:'Escape', bubbles:true}));
	  if (!sidebar.inert || document.activeElement !== article) {
	    return 'explicitly hiding contents should return focus to the article';
	  }
	  toggle.click();
	  return !sidebar.inert && sidebar.contains(document.activeElement) ? '' : 'opening contents should focus the sidebar';
	})()`
	const compactProbe = `(() => {
	  const sidebar = document.querySelector('.sidebar');
	  const outline = document.querySelector('.page-toc');
	  const details = document.querySelector('.reader-page-outline');
	  if (sidebar.inert || !sidebar.contains(outline) || !details.hidden) {
	    return 'compact window should place headings below the current chapter';
	  }
	  sidebar.querySelector('.sidebar-close').click();
	  if (!sidebar.inert || !details.contains(outline) || details.hidden) {
	    return 'compact window should keep a page outline when book contents are closed';
	  }
	  details.open = true;
	  details.querySelector('a').click();
	  return !details.open && location.hash === '#section' ? '' : 'compact outline should jump to the heading';
	})()`
	var failure string
	page := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(dir, "first.html"))}).String()
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate(page),
		chromedp.WaitReady(chromedp.CSS(".main-body > .page-toc a")),
		evalInto(probe, &failure),
	); err != nil {
		t.Fatal(err)
	}
	if failure != "" {
		t.Fatal(failure)
	}
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(740, 720),
		chromedp.WaitReady(chromedp.CSS(".sidebar .page-toc a")),
		evalInto(compactProbe, &failure),
	); err != nil {
		t.Fatal(err)
	}
	if failure != "" {
		t.Fatal(failure)
	}
	const nativeSidebar = `(() => {
	  function markDocument() { document.documentElement.setAttribute('data-native-sidebar', ''); }
	  if (document.documentElement) {
	    markDocument();
	  } else {
	    new MutationObserver((_, observer) => {
	      if (!document.documentElement) return;
	      markDocument();
	      observer.disconnect();
	    }).observe(document, {childList: true});
	  }
	})();`
	const nativeProbe = `(() => {
	  const sidebar = document.querySelector('.sidebar');
	  const details = document.querySelector('.reader-page-outline');
	  if (!sidebar.inert || getComputedStyle(sidebar).display !== 'none' ||
	      getComputedStyle(document.querySelector('.main')).marginLeft !== '0px') {
	    return 'the native window should reserve no space for the web sidebar';
	  }
	  const focused = document.activeElement;
	  focused.dispatchEvent(new KeyboardEvent('keydown', {key:'Escape', bubbles:true}));
	  if (document.activeElement !== focused || document.body.classList.contains('sidebar-collapsed')) {
	    return 'the hidden web sidebar should neither handle Escape nor move focus';
	  }
	  if (details.hidden) return 'the native window should still offer a page outline at compact widths';
	  if (!details.querySelector('summary').textContent.trim()) return 'the closed page outline should have a name';
	  details.open = true;
	  details.querySelector('a').click();
	  return !details.open && location.hash === '#section' ? '' : 'the native window page outline should jump to the heading';
	})()`
	if err := chromedp.Do(ctx,
		chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			_, err := cdp.Call(ctx, target, cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: nativeSidebar})
			return err
		}),
		chromedp.Navigate(page),
		chromedp.WaitReady(chromedp.CSS(".reader-page-outline .page-toc a")),
		evalInto(nativeProbe, &failure),
	); err != nil {
		t.Fatal(err)
	}
	if failure != "" {
		t.Fatal(failure)
	}
}

// TestSoftGreen: the reader's choice holds from page to page, reaches what a
// book's theme colors, and is left again for the system's.
func TestSoftGreen(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "en"})
	gen.CSS = `:root { --color-background: #ffffff; --color-text: #111111; } body { background: #ffffff; } th { background: #ffffff; }`
	for _, name := range []string{"one", "two"} {
		gen.AddChapter(SiteChapter{Title: name, Filename: name + ".html",
			Content: `<h1>` + name + `</h1><pre><code>code</code></pre><table><thead><tr><th>A</th></tr></thead><tbody><tr><td>1</td></tr></tbody></table>`})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const colors = `['.main', '.content pre', '.content th'].map(at => getComputedStyle(document.querySelector(at)).backgroundColor).join(' | ')`
	var chosen, kept, left string
	if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.theme-toggle [data-theme="warm"]').click()`),
		evalInto(colors, &chosen),
		chromedp.Navigate(srv.URL+"/two.html"),
		evalInto(colors, &kept),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.theme-toggle [data-theme="light"]').click()`),
		evalInto(`document.documentElement.getAttribute('data-theme') || 'none'`, &left)); err != nil {
		t.Fatal(err)
	}
	if want := "rgb(234, 240, 223) | rgb(234, 240, 223) | rgb(213, 223, 196)"; chosen != want || kept != want {
		t.Errorf("soft green: %s, on the next page: %s, want %s", chosen, kept, want)
	}
	if left != "none" {
		t.Errorf("light mode after soft green leaves data-theme %q", left)
	}
}
