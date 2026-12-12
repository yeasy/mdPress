package output

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/yeasy/mdpress/internal/browsertest"
)

// The home page and first chapter share annotations. Subsequent SPA swaps must
// update the reader's chapter identity even across directory depths.
func TestSiteReaderFollowsNavigation(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Version: "v2", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "Intro", Filename: "intro.html", Content: "<h1>Intro</h1><p>Start here.</p>"})
	gen.AddChapter(SiteChapter{Title: "Install", Filename: "guide/setup.html", Content: "<h1>Install</h1><h2 id='linux'>Linux</h2><p>Read this.</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.StripPrefix("/book", http.FileServer(http.Dir(dir))))
	defer srv.Close()
	var initial, next, small, menu bool
	var before, after int
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/book/"),
		chromedp.WaitReady(chromedp.CSS("#reader-bookmark")),
		evalInto(`mdpressReader.chapterId === "intro.html" && mdpressReader.version === "v2" && document.getElementById("reader-ask").hidden`, &initial),
		chromedp.Click(chromedp.CSS(".page-nav a.next")),
		chromedp.WaitReady(chromedp.CSS("#linux")),
		evalInto(`mdpressReader.chapterId === "guide/setup.html" && mdpressReader.chapterNumber === 2 &&
mdpressReader.headingFor(document.querySelector("#linux + p")).url === location.origin + "/book/guide/setup.html#linux"`, &next),
		chromedp.EmulateViewport(960, 800),
		evalInto(`parseInt(getComputedStyle(document.querySelector(".main-body")).gridTemplateColumns)`, &before),
		chromedp.EmulateViewport(961, 800),
		evalInto(`parseInt(getComputedStyle(document.querySelector(".main-body")).gridTemplateColumns)`, &after),
		// Resize and click in one task, before ResizeObserver is delivered.
		chromedp.EmulateViewport(1440, 800),
		chromedp.Poll[chromedp.Void](`!!document.querySelector(".main-body > #page-toc")`),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const main = document.querySelector(".main");
			const button = document.querySelector(".chapter-location");
			main.style.maxWidth = "500px";
			button.click();
			if (!document.querySelector("#chapter-menu #page-toc a")?.getClientRects().length) {
				throw new Error("the first click after resizing lost the outline");
			}
			button.click();
			main.style.maxWidth = "";
		})()`),
		chromedp.EmulateViewport(320, 800),
		chromedp.Evaluate[chromedp.Void](`(() => {
            const rect = document.querySelector(".chapter-location").getBoundingClientRect();
            const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
            if (!rect.width || rect.right > innerWidth || !hit?.closest(".chapter-location")) {
                throw new Error("chapter button not reachable after resize");
            }
        })()`),
		chromedp.Click(chromedp.CSS(".chapter-location")),
		chromedp.Poll[chromedp.Void](`document.querySelector("#chapter-menu #page-toc a")?.getClientRects().length > 0`),
		evalInto(`document.querySelector(".chapter-location span").textContent === "Install" &&
document.querySelector(".page-breadcrumb a").pathname === "/book/index.html" &&
document.getElementById(document.querySelector(".sidebar-toggle").getAttribute("aria-controls")).matches(".sidebar")`, &menu),
		chromedp.Click(chromedp.CSS("#chapter-menu #page-toc a")),
		chromedp.Poll[chromedp.Void](`location.hash === "#linux" && document.activeElement.id === "linux"`),
		chromedp.Click(chromedp.CSS(".sidebar-toggle")),
		chromedp.Evaluate[chromedp.Void](`(() => {
			document.querySelector('.sidebar.open .nav-chapter[aria-current="page"]').click();
			if (location.hash || document.querySelector('.sidebar.open') || !document.querySelector('.sidebar').inert) {
				throw Error("choosing the current chapter left a stale fragment or drawer");
			}
			history.back();
		})()`),
		chromedp.Poll[chromedp.Void](`location.hash === "#linux"`),
		chromedp.Click(chromedp.CSS("#reader-notes")),
		evalInto(`document.querySelector("#reader-panel").getAttribute("aria-modal") === "true" &&
document.getElementById("main-content").inert && document.documentElement.scrollWidth <= window.innerWidth`, &small),
	); err != nil {
		t.Fatal(err)
	}
	if !menu || after < before {
		t.Fatalf("chapter menu=%t, reading column shrank from %d to %d", menu, before, after)
	}
	if !initial || !next || !small {
		t.Fatalf("reader states: home=%v, nested=%v, mobile=%v", initial, next, small)
	}
}

func TestSiteReaderPanelOwnsShortcuts(t *testing.T) {
	ctx := newBrowser(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(browserTestSite(t))))
	defer srv.Close()
	for _, width := range []int64{390, 1400} {
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(width, 800),
			chromedp.Navigate(srv.URL+"/intro.html"),
			chromedp.Click(chromedp.CSS("#reader-notes")),
			// Observe even a navigation that has not finished loading yet.
			chromedp.Evaluate[chromedp.Void](`document.querySelector('.page-nav .next').onclick = e => {
				e.preventDefault(); document.body.dataset.turned = 'yes';
			}`),
			browsertest.Keys(kb.ArrowRight+"/"),
			chromedp.Evaluate[chromedp.Void](`(() => {
				if (document.body.dataset.turned || document.querySelector('dialog[open]')) {
					throw Error("a shortcut escaped the notes panel");
				}
			})()`),
			browsertest.Keys(kb.Escape),
			chromedp.Evaluate[chromedp.Void](`(() => {
				if (!document.getElementById('reader-panel').hidden || document.activeElement.id !== 'reader-notes' ||
					document.body.classList.contains('sidebar-collapsed')) throw Error("Escape did not dismiss just the panel");
				document.querySelector('.page-nav .next').onclick = null;
			})()`),
			browsertest.Keys(kb.ArrowRight),
			chromedp.Poll[chromedp.Void](`location.pathname === '/cjk.html'`),
		); err != nil {
			t.Fatalf("reader shortcuts at width %d: %v", width, err)
		}
	}
}

// An aborted request's finally handler may run after another click. Let the
// first request settle during the second, then release the second last.
func TestSiteNavigationLatestClickAndHistory(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	for _, name := range []string{"intro", "a", "b", "nested/c"} {
		gen.AddChapter(SiteChapter{Title: name, Filename: name + ".html", Content: "<h1>" + name + "</h1>"})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var last, home bool
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/"),
		chromedp.WaitReady(chromedp.CSS("#reader-bookmark")),
		chromedp.Evaluate[chromedp.Void](`(async () => {
			const original = window.fetch, release = {};
			const tick = () => new Promise(requestAnimationFrame);
			const click = name => document.querySelector('.nav-chapter[data-file="'+name+'.html"]').click();
			// Ignore the signal: even a response already delivered to the parser
			// must never commit after another click.
			window.fetch = url => new Promise(resolve => {
				const name = new URL(url).pathname.slice(1, -5);
				release[name] = () => resolve({ok:true, text:async () => '<title>'+name+'</title><div class="content"><h1>'+name+'</h1></div>'});
			});
			click('a'); click('b');
			release.a(); await tick();
			click('nested/c'); release['nested/c'](); await tick();
			release.b(); await tick();
			window.fetch = original;
		})()`, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		evalInto(`location.pathname === '/nested/c.html' && document.title === 'nested/c' &&
			document.querySelector('.content h1').textContent === 'nested/c'`, &last),
	); err != nil {
		t.Fatal(err)
	}
	if !last {
		t.Fatal("a superseded navigation replaced the last click")
	}
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`history.back()`),
		chromedp.Poll[chromedp.Void](`location.pathname === '/' && document.querySelector('.content h1').textContent === 'intro'`),
		evalInto(`document.querySelector('.nav-chapter[aria-current="page"]')?.dataset.file === 'intro.html'`, &home),
		chromedp.Evaluate[chromedp.Void](`history.forward()`),
		chromedp.Poll[chromedp.Void](`location.pathname === '/nested/c.html' && document.title === 'nested/c'`),
	); err != nil {
		t.Fatal(err)
	}
	if !home {
		t.Fatal("back to the index alias lost the first chapter highlight")
	}
}
