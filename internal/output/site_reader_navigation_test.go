package output

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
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
		chromedp.Poll[chromedp.Void](`!!document.querySelector(".main-body > .page-toc")`),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const main = document.querySelector(".main");
			const button = document.querySelector(".chapter-location");
			const header = document.querySelector(".page-header");
			const height = header.offsetHeight;
			main.style.maxWidth = "500px";
			button.click();
			if (!document.querySelector(".chapter-menu .page-toc a")?.getClientRects().length) {
				throw new Error("the first click after resizing lost the outline");
			}
			button.click();
			main.style.maxWidth = "";
			if (header.offsetHeight !== height) {
				throw new Error("the outline expanded the toolbar while moving back to the wide layout");
			}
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
		chromedp.Poll[chromedp.Void](`document.querySelector(".chapter-menu .page-toc a")?.getClientRects().length > 0`),
		evalInto(`document.querySelector(".chapter-location span").textContent === "Install" &&
document.querySelector(".page-breadcrumb a").pathname === "/book/index.html" &&
document.getElementById(document.querySelector(".chapter-location").getAttribute("aria-controls")).matches(".chapter-menu") &&
document.getElementById(document.querySelector(".sidebar-toggle").getAttribute("aria-controls")).matches(".sidebar")`, &menu),
		chromedp.Click(chromedp.CSS(".chapter-menu .page-toc a")),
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

func TestSiteDrawerKeepsFirstClickAfterResize(t *testing.T) {
	ctx := newBrowser(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(browserTestSite(t))))
	defer srv.Close()
	// Resizing the frame and clicking in one task puts the tap before the
	// media query change event, even on fast machines.
	const probe = `(async () => {
		const frame = document.createElement('iframe');
		frame.width = '1024';
		frame.src = 'intro.html';
		await new Promise(resolve => {
			frame.onload = resolve;
			document.body.replaceChildren(frame);
		});
		const doc = frame.contentDocument;
		const paint = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
		await paint();
		frame.width = '375';
		const button = doc.querySelector('.sidebar-toggle');
		if (!button.getClientRects().length) throw Error('phone layout not applied');
		button.click();
		await paint();
		return !!doc.querySelector('.sidebar.open:not([inert])');
	})()`
	var open bool
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/intro.html"),
		evalInto(probe, &open, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
	); err != nil {
		t.Fatal(err)
	}
	if !open {
		t.Fatal("entering phone layout must not close a drawer opened after resizing")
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

func TestSiteReaderToolsToggleTheirPanel(t *testing.T) {
	ctx := newBrowser(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(browserTestSite(t))))
	defer srv.Close()
	expect := func(step, title string, notes, settings bool) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`(() => {
			const panel = document.getElementById('reader-panel');
			const title = panel.hidden ? '' : document.getElementById('reader-panel-title').textContent;
			const open = id => document.getElementById(id).getAttribute('aria-expanded');
			const got = [title, open('reader-notes'), open('reader-settings')].join('|');
			if (got !== %q) throw Error(%q + got);
		})()`, fmt.Sprintf("%s|%t|%t", title, notes, settings), step+": "))
	}
	notes := chromedp.Click(chromedp.CSS("#reader-notes"))
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1400, 800),
		chromedp.Navigate(srv.URL+"/intro.html"),
		expect("before any click", "", false, false),
		notes,
		expect("first click", "My notes", true, false),
		notes,
		expect("second click", "", false, false),
		chromedp.Evaluate[chromedp.Void](`(() => {
			if (document.activeElement.id !== 'reader-notes') throw Error('closing moved the focus off the button');
			window.mdpressReader.openPanel('Another view');
		})()`),
		// A view that no button stands for: the button shows the notes.
		expect("another view", "Another view", false, false),
		notes,
		expect("from another view", "My notes", true, false),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('reader-settings').click()`),
		// The assistant's own script arrives first.
		chromedp.Poll[chromedp.Void](`document.getElementById('reader-settings').getAttribute('aria-expanded') === 'true'`, chromedp.WithPollingTimeout(8*time.Second)),
		expect("another tool", "Reading assistant settings", false, true),
		notes,
		expect("back to the notes", "My notes", true, false),
		browsertest.Keys(kb.Escape),
		expect("Escape", "", false, false),
	); err != nil {
		t.Fatal(err)
	}
}

// The outline starts at the edge with the page's highest heading, below its
// own title, which leads back to the start of the page. Headings the size of
// the text stand closer to what follows them than to what comes before.
func TestSitePageOutlineAndSmallHeadings(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	filler := strings.Repeat("<p>Text.</p>", 40)
	gen.AddChapter(SiteChapter{Title: "Sections", Filename: "sections.html", Content: "<h1>Sections</h1><p>Text.</p><h3 id='one'>One</h3><p>Text.</p>" +
		"<h4 id='detail'>Detail</h4><p>Text.</p><h5 id='fine'>Fine</h5><p>Text.</p><h3 id='two'>Two</h3>" + filler})
	gen.AddChapter(SiteChapter{Title: "Parts", Filename: "parts.html", Content: "<h1>Parts</h1><h2 id='part'>Part</h2><h3 id='section'>Section</h3><h4 id='step'>Step</h4>" + filler})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	outline := func(want string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`(() => {
			const edge = el => el.getBoundingClientRect().left + parseFloat(getComputedStyle(el).paddingLeft) + parseFloat(getComputedStyle(el).borderLeftWidth);
			const title = edge(document.querySelector('.page-toc-header'));
			const got = [...document.querySelectorAll('.page-toc-nav a')].map(a => a.textContent + ' ' + Math.round((edge(a) - title) / 12)).join(', ');
			if (got !== %q) throw Error('outline: ' + got);
		})()`, want))
	}
	for _, width := range []int64{1440, 390} {
		open := chromedp.Evaluate[chromedp.Void](`document.querySelector('.chapter-location').getClientRects().length && document.querySelector('.chapter-location').click()`)
		if err := chromedp.Do(ctx,
			chromedp.EmulateViewport(width, 800),
			chromedp.Navigate(srv.URL+"/parts.html"), open,
			outline("Part 0, Section 1, Step 2"),
			chromedp.Navigate(srv.URL+"/sections.html"),
			chromedp.Evaluate[chromedp.Void](`(() => {
				const space = id => {
					const heading = document.getElementById(id), box = heading.getBoundingClientRect();
					return [box.top - heading.previousElementSibling.getBoundingClientRect().bottom, heading.nextElementSibling.getBoundingClientRect().top - box.bottom];
				};
				const text = getComputedStyle(document.querySelector('.content p'));
				for (const id of ['detail', 'fine']) {
					const style = getComputedStyle(document.getElementById(id)), [above, below] = space(id);
					if (style.fontSize !== text.fontSize || Number(style.fontWeight) < 600) throw Error(id + ' is ' + style.fontSize + ' ' + style.fontWeight);
					if (above < 2 * below) throw Error(id + ' has ' + above + ' above and ' + below + ' below');
				}
				if (getComputedStyle(document.getElementById('detail')).color !== text.color) throw Error('a level-four heading is fainter than the text');
			})()`),
			open,
			outline("One 0, Detail 1, Two 0"),
			chromedp.Click(chromedp.CSS(`.page-toc-nav a[href="#two"]`)),
			chromedp.Poll[chromedp.Void](`location.hash === '#two' && scrollY > 100`),
			open,
			chromedp.Click(chromedp.CSS(".page-toc-header")),
			chromedp.Poll[chromedp.Void](`!location.hash && scrollY === 0 && document.querySelector('.chapter-location').getAttribute('aria-expanded') === 'false'`,
				chromedp.WithPollingTimeout(8*time.Second)),
		); err != nil {
			t.Fatalf("width %d: %v", width, err)
		}
	}
}

func TestSiteShortcutList(t *testing.T) {
	ctx := newBrowser(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(browserTestSite(t))))
	defer srv.Close()
	const press = `(type, key, more) => document.body.dispatchEvent(new KeyboardEvent(type, Object.assign({key, bubbles:true, cancelable:true}, more)))`
	const shown = `(() => { const list = document.querySelector('.shortcut-list'); return !!list && !list.hidden; })()`
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1400, 800),
		chromedp.Navigate(srv.URL+"/intro.html"),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const press = `+press+`;
			press('keydown', '?');
			const list = document.querySelector('.shortcut-list');
			if (!list || list.hidden) throw Error('? did not open the shortcut list');
			const text = list.textContent;
			for (const want of ['Keyboard shortcuts', 'Search', 'Next', '\u2192', '?']) {
				if (!text.includes(want)) throw Error('the list lacks ' + want + ': ' + text);
			}
			press('keydown', 'Escape');
			if (!list.hidden) throw Error('Escape left the list open');
			// A chord through the modifier must never flash the list.
			const hold = /Mac/.test(navigator.platform) ? 'Meta' : 'Control';
			window.holdKey = hold;
			press('keydown', hold, {metaKey: hold === 'Meta', ctrlKey: hold === 'Control'});
			press('keydown', 'c', {metaKey: hold === 'Meta', ctrlKey: hold === 'Control'});
			press('keyup', hold);
		})()`),
		chromedp.Sleep(900*time.Millisecond),
		chromedp.Evaluate[chromedp.Void](`(() => {
			if (`+shown+`) throw Error('a chord opened the shortcut list');
			(`+press+`)('keydown', window.holdKey, {metaKey: window.holdKey === 'Meta', ctrlKey: window.holdKey === 'Control'});
		})()`),
		chromedp.Poll[chromedp.Void](shown, chromedp.WithPollingTimeout(3*time.Second)),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const press = `+press+`;
			press('keyup', window.holdKey);
			if (`+shown+`) throw Error('releasing the key left the list open');
			press('keydown', 'ArrowRight', {ctrlKey: true, altKey: true});
		})()`),
		chromedp.Poll[chromedp.Void](`location.pathname === '/cjk.html'`, chromedp.WithPollingTimeout(5*time.Second)),
	); err != nil {
		t.Fatalf("shortcut list: %v", err)
	}
}

func TestSiteHistoryReturnsToThePassageRead(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "History", Language: "en"})
	for _, name := range []string{"intro", "other"} {
		gen.AddChapter(SiteChapter{Title: name, Filename: name + ".html", Content: `<h1>` + name +
			`</h1><p style="height:900px"><a href="#more">Next section</a><a href="intro.html#old">Earlier edition</a></p>` +
			`<h2 id="more">More</h2><p style="height:3300px"><a name="old"></a>Text</p>`})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	if err := chromedp.Do(ctx,
		chromedp.Navigate(srv.URL+"/intro.html#more"),
		chromedp.WaitReady(chromedp.CSS("#reader-bookmark")),
		chromedp.Evaluate[chromedp.Void](`(async () => {
			const tick = () => new Promise(requestAnimationFrame);
			const move = async top => { scrollTo({top, behavior:'instant'}); await tick(); return scrollY; };
			const go = async (by, name, top) => {
				const popped = new Promise(resolve => addEventListener('popstate', resolve, {once:true}));
				history.go(by);
				await popped; await tick(); await tick();
				if (document.querySelector('.content h1').textContent !== name || Math.abs(scrollY-top) > 1)
					throw Error('Expected ' + name + ' at ' + top + ', reached ' + location.href + ' at ' + scrollY);
			};
			await document.fonts.ready;
			await tick();
			const first = await move(1650);
			// Revisit the same section while an earlier resize is pending,
			// then read past its heading before the next frame.
			window.dispatchEvent(new Event('resize'));
			document.querySelector('.content p a').click();
			const second = await move(2040);
			await tick(); await tick();
			if (Math.abs(scrollY-second) > 1) throw Error('Pending resize moved the reader from ' + second + ' to ' + scrollY);
			const changed = new Promise(resolve => document.addEventListener('reader-page-change', resolve, {once:true}));
			document.querySelector('.nav-chapter[data-file="other.html"]').click();
			await changed;
			const other = await move(470);
			if (first < 1600 || second < 2000 || other < 450) throw Error('page did not reach the test passages: ' + [first, second, other]);
			await go(-1, 'intro', second);
			await go(-1, 'intro', first);
			await go(1, 'intro', second);
			await go(1, 'other', other);
			document.querySelector('.content a[href="intro.html#old"]').click();
		})()`, func(p *runtime.EvaluateParams) { p.AwaitPromise = new(true) }),
		chromedp.Poll[chromedp.Void](`location.hash === '#old' && scrollY > 900`, chromedp.WithPollingTimeout(5*time.Second)),
	); err != nil {
		t.Fatal(err)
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

// Stopping the preview server right after a save used to replace the page with
// the browser's own error page.
func TestSiteLiveReloadKeepsThePageWhenTheServerStops(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	gen.AddChapter(SiteChapter{Title: "intro", Filename: "intro.html", Content: "<h1>intro</h1>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	if err := chromedp.Do(ctx, chromedp.Navigate(srv.URL+"/intro.html"), chromedp.WaitReady(chromedp.CSS("#reader-bookmark"))); err != nil {
		t.Fatal(err)
	}
	srv.CloseClientConnections()
	srv.Close()
	var title string
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`window.__mdpressLiveReload()`, chromedp.EvalAwaitPromise),
		chromedp.Sleep(500*time.Millisecond),
		evalInto(`document.querySelector('.content h1')?.textContent || ''`, &title),
	); err != nil {
		t.Fatal(err)
	}
	if title != "intro" {
		t.Errorf("the page was lost when the server stopped, heading %q", title)
	}
}

func TestSiteProgressShowsOnlyForSlowPages(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Manual", Language: "en"})
	for _, name := range []string{"intro", "ready", "slow"} {
		gen.AddChapter(SiteChapter{Title: name, Filename: name + ".html", Content: "<h1>" + name + "</h1>"})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var fast, slow bool
	if err := chromedp.Do(ctx,
		// The bar never shows under reduced motion, which some systems,
		// hosted macOS and Windows runners among them, turn on.
		chromedp.Func(func(c context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(c, t, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
				Features: []*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: "no-preference"}},
			})
			return err
		}),
		chromedp.Navigate(srv.URL+"/"),
		chromedp.WaitReady(chromedp.CSS("#reader-bookmark")),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const bar = document.querySelector('.route-progress');
			window.progressShown = false;
			new MutationObserver(() => { if (bar.classList.contains('is-active')) window.progressShown = true; })
				.observe(bar, {attributes:true});
		})()`),
	); err != nil {
		t.Fatal(err)
	}
	// A page that is already loaded opens without waiting, however busy the
	// machine is.
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`(async () => {
			const link = document.querySelector('.nav-chapter[data-file="ready.html"]');
			await window.__mdpressPreviewPage(new URL(link.href));
			link.click();
		})()`, chromedp.EvalAwaitPromise),
		chromedp.Poll[chromedp.Void](`document.querySelector('.content h1').textContent === 'ready'`),
		chromedp.Sleep(300*time.Millisecond),
		evalInto(`!window.progressShown`, &fast),
	); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`(() => {
			window.progressShown = false;
			const original = window.fetch;
			window.fetch = (...args) => new Promise(resolve => setTimeout(() => resolve(original(...args)), 400));
			document.querySelector('.nav-chapter[data-file="slow.html"]').click();
		})()`),
		chromedp.Poll[chromedp.Void](`location.pathname === '/slow.html' && document.querySelector('.content h1').textContent === 'slow'`),
		evalInto(`window.progressShown`, &slow),
	); err != nil {
		t.Fatal(err)
	}
	if !fast {
		t.Error("a page that was ready flashed the progress bar")
	}
	if !slow {
		t.Error("a page that kept the reader waiting showed no progress bar")
	}
}
