package output

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// waitUntil waits for a condition in the page just opened. On a busy machine
// chromedp.Poll can still ask in the page before it, and fails: "Cannot find
// context with specified id".
func waitUntil(condition string) chromedp.Action[chromedp.Void] {
	return chromedp.Evaluate[chromedp.Void](`new Promise((done, fail) => {
		const start = Date.now();
		(function look() {
			if (`+condition+`) done();
			else if (Date.now() - start > 10000) fail(new Error('timed out'));
			else setTimeout(look, 20);
		})();
	})`, chromedp.EvalAwaitPromise)
}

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
		waitUntil(`document.readyState === 'complete' && document.documentElement.classList.contains('two-pages')`),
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

// A figure or table and its caption are on one page, wherever they come: the
// page of the text that leads up to them, or the one after. A table without a
// caption, or one longer than a page, goes on over the page.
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
			fmt.Fprintf(&b, `<div class="mermaid-diagram"><svg viewBox="0 0 600 %[1]d" width="600" height="%[1]d"><rect width="600" height="%[1]d"/></svg></div>%[2]s`, 300+i*12, caption)
		}
	}
	b.WriteString(`<p class="lead">长表如下。</p><table id="long"><tbody>` + strings.Repeat(row, 60) + `</tbody></table><p class="caption">表99 长表</p>`)
	see := openPages(t, b.String())
	const pages = `const content = document.getElementById('mdpress-leaves'), size = name => parseFloat(getComputedStyle(document.documentElement).getPropertyValue(name));
		const left = content.getBoundingClientRect().left - content.scrollLeft, page = rect => Math.floor((rect.left - left) / (size('--page-column') + size('--page-gap')) + .1);
		const on = el => [...new Set([...el.getClientRects()].map(page))];`
	if apart := see(`(() => { ` + pages + `
		return [...document.querySelectorAll('.lead')].slice(0, -1).filter(lead => {
			const [at] = on(lead), figure = [lead.nextElementSibling, lead.nextElementSibling.nextElementSibling].flatMap(on);
			const heading = lead.previousElementSibling;
			return new Set(figure).size > 1 || figure[0] < at || figure[0] > at + 1 || /^H\d/.test(heading.tagName) && on(heading)[0] !== at;
		}).map(lead => lead.textContent).join();
	})()`); apart != "" {
		t.Errorf("not on one page, or far from the text: %s", apart)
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

// A figure that does not fit on the rest of a page left up to half of it
// empty. The text after it fills the page, and the figure stands on the next.
func TestTextGoesOnPastAFigure(t *testing.T) {
	const figure = `<div class="mermaid-diagram"><svg viewBox="0 0 600 470" width="600" height="470"><rect width="600" height="470"/></svg></div><p class="caption">图%d 关系</p>`
	var b strings.Builder
	b.WriteString(`<h1 id="one">章</h1>`)
	for i := range 14 {
		b.WriteString(strings.Repeat("<p>"+strings.Repeat("一行文字。", 20)+"</p>", i*3%8+1))
		fmt.Fprintf(&b, `<p class="lead">关系如图%d 所示。</p>`+figure, i+1, i+1)
		if i%7 == 3 {
			b.WriteString(`<p class="points">上图画出了两种关系。</p>`)
		}
		b.WriteString(strings.Repeat("<p>"+strings.Repeat("后面的文字。", 16)+"</p>", 5))
		fmt.Fprintf(&b, `<h2 id="s%d">节</h2>`, i)
	}
	see := openPages(t, b.String())
	const look = `const leaves = document.getElementById('mdpress-leaves'), box = leaves.getBoundingClientRect();
		const size = name => parseFloat(getComputedStyle(document.documentElement).getPropertyValue(name)), tall = size('--page-tall');
		const page = rect => Math.floor((rect.left - box.left + leaves.scrollLeft) / (size('--page-column') + size('--page-gap')) + .1);
		const blocks = () => [...document.querySelectorAll('#main-content > :is(h1, h2, p, .mermaid-diagram)')];`
	if got := see(`(() => { ` + look + `
		const found = [], feet = [], drawn = blocks().flatMap(el => [...el.getClientRects()].map(rect => ({ el, rect, page: page(rect) })));
		for (const { rect, page } of drawn) feet[page] = Math.max(feet[page] || 0, rect.bottom - box.top);
		feet.slice(0, -1).forEach((foot, i) => { if (foot < tall * .7) found.push('page ' + (i + 1) + ' is empty from ' + (foot / tall).toFixed(2)); });
		if (feet.some(foot => foot > tall + 1)) found.push('something runs out of the page');
		drawn.forEach((one, i) => drawn.slice(i + 1).forEach(two => {
			if (one.page === two.page && one.rect.top < two.rect.bottom - 6 && two.rect.top < one.rect.bottom - 6) found.push(one.el.textContent.slice(0, 9) + ' lies on ' + two.el.textContent.slice(0, 9));
		}));
		let past = 0;
		for (const figure of document.querySelectorAll('.mermaid-diagram')) {
			const at = page(figure.getClientRects()[0]), top = figure.getClientRects()[0].top, caption = figure.nextElementSibling, next = caption.nextElementSibling;
			const before = el => { const rect = el.getClientRects()[0]; return page(rect) < at || page(rect) === at && rect.top < top; };
			if (page(caption.getClientRects()[0]) !== at) found.push('a caption is apart from its figure');
			if (!before(figure.previousElementSibling)) found.push('a figure comes before its text');
			if (before(next)) { past++; if (next.matches('.points')) found.push('text on the figure above it comes before it'); }
			let title = next;
			while (title && title.tagName !== 'H2') title = title.nextElementSibling;
			if (title && before(title)) found.push('a figure leaves its section');
		}
		if (past < 3) found.push('the text went past ' + past + ' figures');
		return [...new Set(found)].slice(0, 5).join('; ');
	})()`); got != "" {
		t.Error(got)
	}
	// Text that grows while it is written takes the figure along.
	if got := see(`(async () => { ` + look + `
		const wait = time => new Promise(done => setTimeout(done, time)), room = document.querySelector('.page-room');
		const figure = [...document.querySelectorAll('.page-afloat')].find(el => Math.abs(el.getBoundingClientRect().top - room.getBoundingClientRect().top) < 1);
		if (!figure) return 'no figure stands where its place is kept';
		const text = room.previousElementSibling;
		text.setAttribute('contenteditable', 'true');
		text.append('又写了一些文字。'.repeat(30));
		await wait(200);
		const off = figure.getBoundingClientRect().top - room.getBoundingClientRect().top;
		text.removeAttribute('contenteditable');
		await wait(900);
		return Math.abs(off) < 1 ? '' : 'the figure stayed behind by ' + off;
	})()`); got != "" {
		t.Error(got)
	}
	// One column has every figure in its place again.
	if got := see(`(async () => {
		mdpress.pages.set(false); mdpress.pages.changed(false);
		await new Promise(done => setTimeout(done, 100));
		const left = document.querySelectorAll('.page-room, .page-afloat, [style*="--page-x"]').length;
		const wrong = [...document.querySelectorAll('.mermaid-diagram')].filter(el => el.getBoundingClientRect().top < el.previousElementSibling.getBoundingClientRect().bottom - 1);
		return document.documentElement.classList.contains('two-pages') ? 'still two pages' : left || wrong.length ? left + ' marks left, ' + wrong.length + ' figures out of place' : '';
	})()`); got != "" {
		t.Error(got)
	}
}

// The preview puts a box around every drawing that can be edited. The pages are
// the same with it: it once made a drawing taller when the text went past it,
// and the next section, already sent to a new page, left most of one empty.
func TestBoxAroundADrawingMovesNothing(t *testing.T) {
	pages := func(before, after string) string {
		var b strings.Builder
		b.WriteString(`<h1 id="one">章</h1>`)
		for i := range 14 {
			b.WriteString(strings.Repeat("<p>"+strings.Repeat("一行文字。", 20)+"</p>", i*3%8+1))
			fmt.Fprintf(&b, `<p>关系如图%d 所示。</p>%s<div class="mermaid-diagram"><svg viewBox="0 0 600 470" width="600" height="470"><rect width="600" height="470"/></svg></div>%s<p class="caption">图%d 关系</p>`, i+1, before, after, i+1)
			b.WriteString(strings.Repeat("<p>"+strings.Repeat("后面的文字。", 16)+"</p>", 5))
		}
		return openPages(t, b.String())(`(() => {
			const leaves = document.getElementById('mdpress-leaves'), box = leaves.getBoundingClientRect();
			if (!leaves.querySelector('.page-afloat .mermaid-diagram, .mermaid-diagram.page-afloat')) return 'the text went past no drawing';
			return [...leaves.querySelectorAll('#main-content > :is(h1, p), .mermaid-diagram')].map(el => [...el.getClientRects()]
				.map(at => [at.left - box.left + leaves.scrollLeft, at.top - box.top, at.height].map(Math.round)).join(' / ')).join('\n');
		})()`)
	}
	built, preview := pages("", ""), pages(`<div data-mdpress-inline="ab:1:2">`, "</div>")
	if !strings.Contains(built, "\n") {
		t.Fatal(built)
	}
	was, is := strings.Split(built, "\n"), strings.Split(preview, "\n")
	for i := range min(len(was), len(is)) {
		if was[i] != is[i] {
			t.Fatalf("block %d of %d stands at %s, in a box at %s", i, len(was), was[i], is[i])
		}
	}
	if len(was) != len(is) {
		t.Errorf("%d blocks, in boxes %d: %s", len(was), len(is), preview)
	}
}

// One swipe sideways turns the pages once, whatever its momentum does, and
// scrolling up or down never does.
func TestOneSwipeTurnsOnce(t *testing.T) {
	see := openPages(t, `<h1 id="one">章</h1>`+strings.Repeat("<p>"+strings.Repeat("一行文字。", 30)+"</p>", 120))
	const swipes = `
		let turns = 0, clock = window.lastClock ||= 1e6;
		document.addEventListener('mdpress-page-turn', () => turns++);
		const real = performance.now.bind(performance);
		performance.now = () => clock;
		const send = (deltaX, after = 8, waited = 0, deltaY = 0) => {
			clock += after;
			const event = new WheelEvent('wheel', { deltaX, deltaY, bubbles: true, cancelable: true });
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
		{"scrolling between two swipes", `steps(60).forEach(step => send(step)); send(0, 500, 0, 60); steps(60).forEach(step => send(step))`, "2"},
		{"an even pull the page is slow to follow", `for (let i = 0; i < 20; i++) send(40, 40)`, "1"},
		{"back at once", `steps(60).slice(0, 30).forEach(step => send(step)); steps(60).forEach(step => send(-step))`, "2"},
		{"scrolling down", `steps(140).forEach(step => send(0, 8, 0, step)); for (let i = 0; i < 3; i++) send(0, 200, 0, 100)`, "0"},
		{"scrolling down with a hand that drifts", `steps(60).forEach((step, i) => i % 5 ? send(step * .4, 8, 0, step) : send(12, 8, 0, 4))`, "0"},
		{"a swipe that ends downwards", `steps(60).forEach((step, i) => send(step, 8, 0, i > 30 && i % 20 < 19 ? step * 2 : 0))`, "1"},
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

// TestPagesAreDividedOnce: without room for the footer on the last page, its
// absence was taken for a change, and the chapter was divided into pages again
// and again, which made turning stutter.
func TestPagesAreDividedOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<h1 id="one">章</h1>`)
	b.WriteString(strings.Repeat("<p>一行文字。</p>", 30))
	run := openPages(t, b.String()+`<div id="end"></div>`)
	got := run(`(async () => {
		const leaves = document.getElementById('mdpress-leaves'), end = document.getElementById('end');
		const wait = time => new Promise(done => setTimeout(done, time));
		let divided = 0, full = 0;
		// One line is level with the page numbers. This many reach into the page.
		document.querySelector('.page-foot').innerHTML = '页脚<br>'.repeat(6);
		new MutationObserver(changes => { divided += changes.filter(change => change.target.matches('.content') && /page-measure/.test(change.oldValue)).length; })
			.observe(leaves, { subtree: true, attributes: true, attributeOldValue: true, attributeFilter: ['class'] });
		for (let i = 0; i < 45; i++) {
			const p = document.createElement('p');
			p.textContent = '一行文字。';
			end.before(p);
			mdpress.pages.changed();
			await wait(40);
			if (!document.documentElement.classList.contains('page-full')) continue;
			full++;
			// A picture that arrives has the pages looked at once more.
			end.style.height = '3px';
			await wait(150);
			end.style.height = '';
			await wait(150);
			// A busy browser is late with that. It comes to rest, unless each look calls for the next.
			let looks = 0;
			do { divided = 0; await wait(400); } while (divided > 1 && ++looks < 10);
			if (divided > 1) return 'still divided ' + divided + ' times with nothing changed';
			if (full > 1) break;
		}
		return full ? '' : 'the footer always had room';
	})()`)
	if got != "" {
		t.Error(got)
	}
}

// TestPagesKeepLinesLevel: captions and headings are drawn nearer to what they
// belong to, and the text on both pages stays on the same lines.
func TestPagesKeepLinesLevel(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<h1 id="one">章</h1>`)
	row := "<tr><td>甲</td><td>乙</td></tr>"
	for i := range 12 {
		b.WriteString(strings.Repeat("<p class=\"text\">一行文字。</p>", i*5%7+2))
		fmt.Fprintf(&b, `<h2 id="s%d">节</h2><p class="text">正文。</p><table><tbody>%s</tbody></table><p class="caption">表%d 取舍</p><p class="text">正文。</p>`, i, strings.Repeat(row, i%4+2), i+1)
		b.WriteString(`<pre><code><span class="line">` + strings.Repeat("word ", 40) + "\n</span></code></pre>")
		b.WriteString(`<p><img alt="" width="600" height="131" src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='600' height='131'/%3E"></p><p class="text">正文。</p>`)
		b.WriteString(`<p class="text">分两步。</p><ul class="steps"><li>先升级账本。</li><li>再升级钱包。</li></ul><p class="text">正文。</p>`)
	}
	got := openPages(t, b.String())(`(() => {
		const leaves = document.getElementById('mdpress-leaves'), top = leaves.getBoundingClientRect().top, found = [];
		const line = parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--page-line'));
		for (const p of leaves.querySelectorAll('p.text')) {
			const off = (p.getClientRects()[0].top - top) / line;
			if (Math.abs(off - Math.round(off)) > .05) found.push('off the lines by ' + (off - Math.round(off)).toFixed(2));
		}
		let near = 0;
		for (const caption of leaves.querySelectorAll('p.caption')) {
			const box = caption.getClientRects()[0], table = caption.previousElementSibling.getBoundingClientRect(), next = caption.nextElementSibling.getClientRects()[0];
			if (Math.abs(next.left - box.left) > box.width) continue;
			near++;
			if (box.top - table.bottom > line * 1.1 || next.top - box.bottom < line * .3) found.push('caption: ' + (box.top - table.bottom) + ' above, ' + (next.top - box.bottom) + ' below');
		}
		if (!near) found.push('no caption has text below it');
		// A list follows its text at once, and a line stays free below it.
		let lists = 0;
		for (const list of leaves.querySelectorAll('.steps')) {
			const box = list.getClientRects()[0], before = list.previousElementSibling.getClientRects()[0], next = list.nextElementSibling.getClientRects()[0];
			if (list.getClientRects().length > 1 || before.left > box.left || next.left - box.left > box.width || before.left < box.left - box.width) continue;
			lists++;
			if (Math.abs(box.top - before.bottom) > 1 || Math.abs(next.top - box.bottom - line) > 1) found.push('list: ' + (box.top - before.bottom) + ' above, ' + (next.top - box.bottom) + ' below');
		}
		if (!lists) found.push('no list has text below it');
		const code = leaves.querySelector('pre .line');
		if (parseFloat(getComputedStyle(code).textIndent) >= 0) found.push('code that goes on below looks like a new line');
		return found.slice(0, 4).join('; ');
	})()`)
	if got != "" {
		t.Error(got)
	}
}

// TestTurnedPageStandsStill: a picture that arrives after the page is turned
// to finds its place kept, whichever way its width is given, and nothing on
// the page moves.
func TestTurnedPageStandsStill(t *testing.T) {
	ctx := newBrowser(t)
	src := `src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(encodedPNG(t, 900, 600)) + `"`
	var b strings.Builder
	b.WriteString(`<h1 id="one">章</h1>`)
	for i := range 24 {
		b.WriteString(strings.Repeat("<p>一行文字。</p>", i*5%11+4))
		b.WriteString([]string{
			`<div><img loading="lazy" ` + src + ` width="75%"></div>`, `<p><img loading="lazy" ` + src + ` alt="图"></p>`,
			`<p><img loading="lazy" ` + src + ` width="300"></p>`, `<p><img loading="lazy" ` + src + ` style="width: 60%"></p>`,
		}[i%4])
	}
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "章", Filename: "one.html", Content: b.String()})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	// The pictures are all one file, which a browser would fetch once.
	page, err := os.ReadFile(filepath.Join(dir, "one.html"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	page = regexp.MustCompile(`assets/img-\w+\.png`).ReplaceAllFunc(page, func(at []byte) []byte { n++; return fmt.Appendf(nil, "%s?%d", at, n) })
	if err := os.WriteFile(filepath.Join(dir, "one.html"), page, 0o644); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".png") {
			time.Sleep(120 * time.Millisecond)
		}
		files.ServeHTTP(w, r)
	}))
	defer srv.Close()
	var got string
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1500, 900), chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`), chromedp.Navigate(srv.URL+"/one.html"),
		waitUntil(`document.readyState === 'complete' && document.documentElement.classList.contains('two-pages')`)); err != nil {
		t.Fatal(err)
	}
	got, err = chromedp.Run(ctx, chromedp.Evaluate[string](`(async () => {
		const wait = time => new Promise(done => setTimeout(done, time));
		const text = () => [...document.querySelectorAll('#main-content > p')].map(p => { const box = p.getClientRects()[0]; return Math.round(box.left) + ',' + Math.round(box.top); }).join(' ');
		const pages = () => document.querySelectorAll('.page-folio')[1].textContent || document.querySelector('.page-folio').textContent;
		const all = [...document.querySelectorAll('#main-content img')], total = pages().split('/ ')[1];
		const late = all.filter(img => !img.complete).length, wide = document.querySelector('#main-content > p').clientWidth;
		for (let i = 0; i < 40; i++) {
			mdpress.pages.turn(1);
			const now = text(), at = pages();
			await wait(220);
			if (text() !== now) return 'page ' + at + ' moved after it was turned to';
			if (i && pages() === at && at.split(' / ')[0] === total) break;
		}
		if (pages().split('/ ')[1] !== total) return total + ' pages became ' + pages();
		// A busy browser can pass a page without drawing it, and leaves its lazy pictures for later.
		for (const img of all) if (!img.complete && img.getBoundingClientRect().right < 0) img.loading = 'eager';
		for (let i = 0; i < 100 && all.some(img => !img.naturalWidth); i++) await wait(50);
		const missing = all.filter(img => !img.naturalWidth);
		if (missing.length) return 'pictures never arrived: ' + (await Promise.all(missing.map(async (img, i) => [all.indexOf(img), img.loading, img.complete ? 'failed' : 'waiting',
			Math.round(img.getBoundingClientRect().left), i < 3 ? await fetch(img.src).then(answer => answer.status, String) : ''].join(' ')))).join('; ') + ' at ' + pages();
		const share = all.slice(0, 4).map(img => img.getBoundingClientRect().width);
		if (share.some((width, i) => width > [wide * .75, wide, 300, wide * .6][i] + 1 || !width)) return 'pictures are ' + share + ' wide in a column of ' + wide;
		if (all.some(img => { const box = img.getBoundingClientRect(); return Math.abs(box.width / box.height - 1.5) > .02; })) return 'a picture is out of proportion';
		return late > 10 ? '' : 'only ' + late + ' pictures were late';
	})()`, chromedp.EvalAwaitPromise))
	if err != nil || got != "" {
		t.Errorf("%s, %v", got, err)
	}
}

// TestPressedMarginHasNoRing: the margin that turns the pages is a button. A
// browser rings what was clicked at the next key press; only Tab asks for it.
func TestPressedMarginHasNoRing(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "章", Filename: "one.html", Content: `<h1 id="one">章</h1>` + strings.Repeat("<p>一行文字。</p>", 300)})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	const ring = `(() => { const at = document.activeElement, style = el => getComputedStyle(el).outlineStyle;
		return at.className + ' ' + at.matches(':focus-visible') + ' ' + style(at) + ' ' + (at.querySelector('svg') ? style(at.querySelector('svg')) : ''); })()`
	var pressed, tabbed string
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1500, 900), chromedp.Navigate(srv.URL+"/one.html"),
		chromedp.Evaluate[chromedp.Void](`localStorage.setItem('mdpress-pages', '2')`), chromedp.Navigate(srv.URL+"/one.html"),
		waitUntil(`document.readyState === 'complete' && document.documentElement.classList.contains('two-pages')`),
		chromedp.MouseClickXY(1480, 500), browsertest.Keys(kb.ArrowRight), evalInto(ring, &pressed),
		browsertest.Keys(kb.Tab, chromedp.ModifierShift), browsertest.Keys(kb.Tab), evalInto(ring, &tabbed)); err != nil {
		t.Fatal(err)
	}
	if pressed != "page-turn true none none" {
		t.Errorf("after a click and an arrow key: %q", pressed)
	}
	if tabbed != "page-turn true none solid" {
		t.Errorf("with the keyboard: %q", tabbed)
	}
}
