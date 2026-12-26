package output

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// TestSiteMathRenderedAtBuildTime: the site used to load KaTeX and its
// auto-render script from jsDelivr in the reader's browser, so an offline or
// strict-CSP reader saw raw LaTeX. Formulas are now typeset during the build
// and the stylesheet and fonts they need ship with the site.
func TestSiteMathRenderedAtBuildTime(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Math", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Algebra", Filename: "algebra.html",
		Content: `<p>Energy <span class="math math-inline">$E = mc^2$</span> is conserved.</p>`})
	gen.AddChapter(SiteChapter{Title: "Prose", Filename: "guide/prose.html", Content: `<p>No formulas.</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	page := readSiteFile(t, dir, "algebra.html")
	if strings.Contains(page, `class="math math-inline"`) || !strings.Contains(page, `class="katex"`) {
		t.Error("the formula should arrive as KaTeX markup")
	}
	link := regexp.MustCompile(`<link rel="stylesheet" href="([^"]*katex[^"]*)">`).FindStringSubmatch(page)
	if link == nil {
		t.Fatal("pages must link the packaged KaTeX stylesheet")
	}
	css := readSiteFile(t, dir, link[1])
	for _, m := range regexp.MustCompile(`url\((fonts/[^)]+)\)`).FindAllStringSubmatch(css, -1) {
		if _, err := os.Stat(filepath.Join(dir, filepath.Dir(link[1]), m[1])); err != nil {
			t.Errorf("stylesheet references %s, which the site does not ship", m[1])
		}
	}
	// A nested page links the same file by a relative path.
	nested := readSiteFile(t, dir, "guide/prose.html")
	if !strings.Contains(nested, `href="../`+link[1]+`"`) {
		t.Errorf("nested page should link ../%s", link[1])
	}

	bundle := readSiteBundle(t, dir, "algebra.html")
	for _, banned := range []string{"katex.min.js", "auto-render", "renderMathInElement", "ensureKaTeX"} {
		if strings.Contains(bundle, banned) {
			t.Errorf("the site still loads KaTeX in the browser (%s)", banned)
		}
	}

	// The search index carries the words, not LaTeX or KaTeX's glyph soup.
	data, err := os.ReadFile(filepath.Join(dir, "search-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index []searchEntry
	if err := json.Unmarshal(data, &index); err != nil {
		t.Fatal(err)
	}
	if index[0].Text != "Energy is conserved." {
		t.Errorf("search text = %q, want the prose without the formula", index[0].Text)
	}
}

// TestSiteWithoutMathShipsNoKaTeX keeps the cost where the math is.
func TestSiteWithoutMathShipsNoKaTeX(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Plain", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Prose", Filename: "prose.html", Content: `<p>No formulas.</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if strings.Contains(readSiteFile(t, dir, "prose.html"), "katex") {
		t.Error("a book without math must not link KaTeX")
	}
	if _, err := os.Stat(filepath.Join(dir, siteKaTeXDir)); !os.IsNotExist(err) {
		t.Error("a book without math must not ship KaTeX assets")
	}
}

// TestSiteMathFontsLoadInBrowser checks the packaged stylesheet and fonts
// really lay a formula out, served over HTTP the way a host serves the site.
func TestSiteMathFontsLoadInBrowser(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Math", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Algebra", Filename: "algebra.html",
		Content: `<p><span class="math math-display">$$\int_0^1 x^2\,dx = \frac{1}{3}$$</span></p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	var raw string
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/algebra.html"),
		chromedp.WaitReady(chromedp.CSS(".katex")),
		evalInto(`document.fonts.ready.then(function() {
			var box = document.querySelector('.katex-display').getBoundingClientRect();
			var loaded = [];
			document.fonts.forEach(function(f) { if (f.status === 'loaded') loaded.push(f.family); });
			return JSON.stringify({h: box.height, fonts: loaded.join(',')});
		})`, &raw, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
	); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !strings.Contains(raw, "KaTeX_Main") || !strings.Contains(raw, "KaTeX_Size") {
		t.Errorf("KaTeX fonts did not load from the site's own assets: %s", raw)
	}
}

func TestSiteInlineFormulaFitsAfterResize(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "计算题", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "公式", Filename: "math.html",
		Content: `<p>公式 <span class="math math-inline">$\mathrm{abcdefghijklmnopqrstuvwxyz}$</span>。</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	fits := func(wide string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](`(() => {
			const formula = document.querySelector('.katex');
			return document.fonts.status === 'loaded' && formula?.classList.contains('katex-wide') === ` + wide + ` &&
				document.documentElement.scrollWidth <= document.documentElement.clientWidth;
		})()`)
	}
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(375, 812),
		chromedp.Navigate(srv.URL+"/math.html"), fits("false"),
		chromedp.Evaluate[chromedp.Void](`for (let i = 0; i < 4; i++) document.querySelector('[data-text-step="1"]').click()`),
		fits("true"),
		chromedp.EmulateViewport(812, 375), fits("false"),
		chromedp.EmulateViewport(375, 812), fits("true"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.text-size-now').click()`), fits("false"),
	); err != nil {
		t.Fatal(err)
	}
}

func TestStripKaTeX(t *testing.T) {
	in := `<p>a <span class="katex"><span class="katex-mathml"><math><mi>x</mi></math></span><span class="katex-html"><span class="mord">x</span></span></span> b</p>`
	if got := stripKaTeX(in); got != `<p>a   b</p>` {
		t.Errorf("stripKaTeX = %q", got)
	}
}
