package output

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestSiteTypography: small things that make a page hard on the eyes. A table
// ran out of the page, a caption stood as near to the next paragraph as to its
// table, a note or inline code pushed two lines apart, and a word of Chinese
// had the English around it justified.
func TestSiteTypography(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	const cell = "收齐本轮回单，按单号去重，分别满足单次对账和所属波次的门槛"
	gen.AddChapter(SiteChapter{Title: "排版", Filename: "type.html",
		Content: `<h1>排版</h1><p id="note">` + strings.Repeat("任何可能出错的事情最终都会出错<sup><a href=\"#n\">1</a></sup>，请运行<code>kubectl</code>检查。", 6) + `</p>
			<table><thead><tr><th>记录</th><th>决定</th><th>条件</th></tr></thead><tbody><tr><td id="label">存量系统</td><td>` + cell + `</td><td>` + cell + `</td></tr><tr><td><code>go.sum</code></td><td>甲</td><td>乙</td></tr></tbody></table>
			<p class="caption">表 1-1 发布交接中的决策</p><p id="after">这批订单验证了新版程序。</p>
			<p id="english">On web pages a word such as 数据 stays whole at the end of a line, and the English around it keeps the same space between its words as in any other paragraph of the book, however long it is.</p>
			<p id="pairs">先升级账本（ledger），再升级钱包（wallet）。两步之间至少观察一小时。</p>`})
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	var faults string
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1000, 900), chromedp.Navigate(srv.URL+"/type.html"),
		chromedp.WaitReady(chromedp.CSS("#note.phrase-set")),
		evalInto(`(() => {
			const found = [], box = id => document.querySelector(id).getBoundingClientRect();
			const note = document.getElementById('note'), line = parseFloat(getComputedStyle(note).lineHeight);
			const lines = note.getBoundingClientRect().height / line;
			if (Math.abs(lines - Math.round(lines)) > .05) found.push('uneven lines: ' + lines);
			const table = document.querySelector('.table-scroll');
			if (table.scrollWidth > table.clientWidth + 1) found.push('a table is cut off: ' + table.scrollWidth + ' > ' + table.clientWidth);
			if (box('#label').height && document.querySelector('#label.phrase-wrapped')) found.push('a short label may break');
			const caption = box('p.caption'), above = caption.top - box('.table-scroll').bottom, below = box('#after').top - caption.bottom;
			if (above * 2 > below) found.push('caption: ' + above + 'px above, ' + below + 'px below');
			// Rows have a rule between them, columns none, and code there no ground of its own.
			const last = getComputedStyle(document.querySelector('td:has(code)')), first = getComputedStyle(document.querySelector('#label'));
			if (parseFloat(last.borderLeftWidth) + parseFloat(last.borderRightWidth) || !parseFloat(first.borderBottomWidth)) found.push('rules between columns, or none between rows');
			const clear = 'rgba(0, 0, 0, 0)', ground = el => getComputedStyle(el).backgroundColor;
			if (ground(document.querySelector('td:has(code)')) !== clear || ground(document.querySelector('td code')) !== clear) found.push('a tinted row or code in a table');
			if (ground(note.querySelector('code')) === clear) found.push('code in the text has no ground');
			if (getComputedStyle(document.getElementById('english')).textAlign === 'justify') found.push('English is justified');
			// Chrome closes up two marks of punctuation by itself.
			if (CSS.supports('text-spacing-trim', 'trim-start') && document.querySelector('.phrase-pair')) found.push('punctuation closed up twice');
			return found.join('; ');
		})()`, &faults)); err != nil {
		t.Fatal(err)
	}
	if faults != "" {
		t.Error(faults)
	}
}

// The reader's choice of spacing holds on the next page, shows in the menu, and
// keeps the text at the top of the window where it was.
func TestSiteSpacingChoice(t *testing.T) {
	ctx := newBrowser(t)
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "手册", Language: "zh-CN"})
	for _, name := range []string{"one", "two"} {
		gen.AddChapter(SiteChapter{Title: name, Filename: name + ".html",
			Content: `<h1>章</h1>` + strings.Repeat("<p>"+strings.Repeat("读者可以选择行与行之间的距离。", 8)+"</p>", 40)})
	}
	if err := gen.Generate(dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	const state = `(() => {
		const active = [...document.querySelectorAll('.spacing-toggle button[aria-pressed="true"]')].map(button => button.dataset.spacing).join();
		const content = getComputedStyle(document.getElementById('main-content'));
		return active + ' ' + (parseFloat(content.lineHeight) / parseFloat(content.fontSize)).toFixed(2);
	})()`
	choose := func(name string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`document.querySelector('.spacing-toggle [data-spacing="` + name + `"]').click()`)
	}
	var first, relaxed, next, compact, standard, moved string
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1000, 900), chromedp.Navigate(srv.URL+"/one.html"), evalInto(state, &first),
		evalInto(`(() => {
			scrollTo({ top: 1500, behavior: 'instant' });
			const edge = document.querySelector('.page-header').getBoundingClientRect().bottom;
			const at = [...document.querySelectorAll('#main-content > p')].find(p => p.getBoundingClientRect().bottom > edge);
			const share = () => { const box = at.getBoundingClientRect(); return (edge - box.top) / box.height; }, before = share();
			document.querySelector('.spacing-toggle [data-spacing="relaxed"]').click();
			return Math.abs(share() - before) < .1 ? '' : before + ' of the paragraph was above the edge, now ' + share();
		})()`, &moved),
		evalInto(state, &relaxed), chromedp.Navigate(srv.URL+"/two.html"), evalInto(state, &next),
		choose("compact"), evalInto(state, &compact), choose("standard"), evalInto(state, &standard)); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join([]string{first, relaxed, next, compact, standard}, "; "),
		"standard 1.70; relaxed 2.01; relaxed 2.01; compact 1.57; standard 1.70"; got != want {
		t.Errorf("spacing: got %q, want %q", got, want)
	}
	if moved != "" {
		t.Error(moved)
	}
}
