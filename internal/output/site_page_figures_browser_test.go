package output

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// openPages serves one chapter and opens it as two facing pages.
func openPages(t *testing.T, content string) func(expression string) string {
	t.Helper()
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "章", Filename: "one.html", Content: content})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1500, 900), chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`), chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.Poll[chromedp.Void](`document.readyState === 'complete' && document.documentElement.classList.contains('two-pages')`,
			chromedp.WithPollingTimeout(10*time.Second)),
		chromedp.Sleep(300*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	return func(expression string) string {
		t.Helper()
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](expression, chromedp.EvalAwaitPromise))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
}

// A figure or table, its caption and the text that leads up to it are on one
// page, wherever they come. A table without a caption, or one longer than a
// page, goes on over the page.
func TestFigureStaysWithItsText(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<h1 id="one">章</h1>`)
	row := "<tr><td>甲</td><td>乙</td></tr>"
	for i := range 24 {
		b.WriteString(strings.Repeat("<p>一行文字。</p>", i*5%17+1))
		if i%4 == 0 {
			fmt.Fprintf(&b, `<h2 id="s%d">节</h2>`, i)
		}
		fmt.Fprintf(&b, `<p class="lead">第 %d 处的取舍见图表。</p>`, i)
		caption := fmt.Sprintf(`<p class="caption"><em>表%d 取舍</em></p>`, i+1)
		table := "<table><tbody>" + strings.Repeat(row, i%6+3) + "</tbody></table>"
		switch i % 3 {
		case 0:
			b.WriteString(table + caption)
		case 1:
			b.WriteString(caption + table)
		default:
			b.WriteString(`<div class="mermaid-diagram"><svg viewBox="0 0 600 420" width="600" height="420"><rect width="600" height="420"/></svg></div>` + caption)
		}
	}
	b.WriteString(`<p class="lead">长表如下。</p><table id="long"><tbody>` + strings.Repeat(row, 60) + `</tbody></table><p class="caption">表99 长表</p>`)
	see := openPages(t, b.String())
	const pages = `const content = document.getElementById('mdpress-leaves'), size = name => parseFloat(getComputedStyle(document.documentElement).getPropertyValue(name));
		const left = content.getBoundingClientRect().left - content.scrollLeft, page = rect => Math.floor((rect.left - left) / (size('--page-column') + size('--page-gap')) + .1);
		const on = el => [...new Set([...el.getClientRects()].map(page))];`
	if apart := see(`(() => { ` + pages + `
		return [...document.querySelectorAll('.lead')].slice(0, -1).filter(lead => {
			const group = [lead, lead.nextElementSibling, lead.nextElementSibling.nextElementSibling];
			if (/^H\d/.test(lead.previousElementSibling.tagName)) group.push(lead.previousElementSibling);
			return new Set(group.flatMap(on)).size > 1;
		}).map(lead => lead.textContent).join();
	})()`); apart != "" {
		t.Errorf("on more than one page: %s", apart)
	}
	if long := see(`(() => { ` + pages + `
		const table = document.getElementById('long'), box = table.closest('.table-scroll') || table;
		return [on(box).length > 1, on(box.previousElementSibling).at(-1) === on(box)[0]].join();
	})()`); long != "true,true" {
		t.Errorf("a table longer than a page goes on over it, after its text: %s", long)
	}
	// A picture drawn smaller is no change to divide the pages for again.
	if again := see(`(async () => {
		const content = document.getElementById('mdpress-leaves'), small = document.querySelectorAll('[style*="--page-shrink"]').length;
		let changes = 0;
		const watch = new MutationObserver(list => { changes += list.length; });
		watch.observe(content, { attributes: true, subtree: true });
		await new Promise(done => setTimeout(done, 600));
		return [small > 0, changes].join();
	})()`); again != "true,0" {
		t.Errorf("pictures drawn smaller, changes to a page at rest: %s", again)
	}
}

// One swipe turns the pages once, whatever its momentum does.
func TestOneSwipeTurnsOnce(t *testing.T) {
	see := openPages(t, `<h1 id="one">章</h1>`+strings.Repeat("<p>"+strings.Repeat("一行文字。", 30)+"</p>", 120))
	const swipes = `
		let turns = 0, clock = window.lastClock ||= 1e6;
		document.addEventListener('mdpress-page-turn', () => turns++);
		const real = performance.now.bind(performance);
		performance.now = () => clock;
		const send = (deltaX, after = 8, waited = 0) => {
			clock += after;
			const event = new WheelEvent('wheel', { deltaX, bubbles: true, cancelable: true });
			Object.defineProperty(event, 'timeStamp', { value: clock - waited });
			document.querySelector('#main-content p').dispatchEvent(event);
		};
		// The finger speeds up, then the momentum runs down, in whole steps.
		const steps = (peak, fall = .965) => {
			const list = [];
			for (let i = 1; i <= 8; i++) list.push(peak * i / 8);
			for (let speed = peak; speed > 1; speed *= fall) list.push(Math.round(speed));
			return list;
		};
		const count = act => { turns = 0; act(); window.lastClock = clock += 1000; const result = turns; mdpress.pages.top = 0; return result; };`
	for _, tt := range []struct{ name, act, want string }{
		{"a light swipe", `steps(30).forEach(step => send(step))`, "1"},
		{"a swipe", `steps(60).forEach(step => send(step))`, "1"},
		{"a strong swipe", `steps(140).forEach(step => send(step))`, "1"},
		{"a long pull", `for (let i = 0; i < 150; i++) send(20 + i % 7)`, "1"},
		// The page was busy: what came in the meantime is late, and some of it is put together.
		{"a swipe the page was busy in", `steps(60).forEach((step, i) => i === 30 ? send(step, 230, 222) : i === 31 ? send(step * 9, 1, 0) : send(step))`, "1"},
		{"three swipes, each in the momentum of the last", `for (let i = 0; i < 3; i++) steps(60, .93).slice(0, 45).forEach(step => send(step))`, "3"},
		{"back at once", `steps(60).slice(0, 30).forEach(step => send(step)); steps(60).forEach(step => send(-step))`, "2"},
		{"three notches", `for (let i = 0; i < 3; i++) send(100, 200)`, "3"},
	} {
		if got := see(`(() => { ` + swipes + ` try { return String(count(() => { ` + tt.act + ` })); } finally { performance.now = real; } })()`); got != tt.want {
			t.Errorf("%s turned the pages %s times, want %s", tt.name, got, tt.want)
		}
	}
	// A turn is done at once.
	if at := see(`(() => { const content = document.getElementById('mdpress-leaves'); mdpress.pages.top = 0; mdpress.pages.turn(1);
		const now = content.scrollLeft; return String(now > content.clientWidth * .9); })()`); at != "true" {
		t.Error("the pages take time to turn")
	}
}
