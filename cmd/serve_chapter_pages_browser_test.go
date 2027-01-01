package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// chapterSetup finds the words of a chapter whose sections are read on in two
// facing pages.
const chapterSetup = `(() => {
	window.sectionOf = file => mdpress.sections.all.find(section => mdpress.sections.file(section).endsWith(file));
	window.reading = () => mdpress.sections.file(document.querySelector('#main-content'));
	// Where a word stands on these pages: a point on its second letter.
	window.spot = (word, file) => {
		const walker = document.createTreeWalker(file ? sectionOf(file) : document.querySelector('#mdpress-leaves'), NodeFilter.SHOW_TEXT), range = document.createRange();
		while (walker.nextNode()) {
			const node = walker.currentNode, at = node.data.indexOf(word);
			if (at < 0 || node.parentElement.closest('.page-nav')) continue;
			range.setStart(node, at + 1); range.setEnd(node, at + 2);
			const box = range.getBoundingClientRect();
			return [box.left + 1, box.top + box.height / 2];
		}
		return null;
	};
	return mdpress.sections.all.map(mdpress.sections.file).join();
})()`

// chapterBook writes a chapter of an introduction and three short sections,
// in one folder or in several, and opens it at the introduction.
func chapterBook(t *testing.T, ctx context.Context, folders bool) string {
	t.Helper()
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	names := []string{"ch/README.md", "ch/a.md", "ch/b.md", "ch/c.md"}
	if folders {
		names = []string{"ch/README.md", "ch/one/a.md", "ch/two/b.md", "ch/three/c.md"}
	}
	writeTestFile(t, filepath.Join(root, "SUMMARY.md"), fmt.Sprintf(
		"# Summary\n\n* [Chapter](%s)\n  * [Alpha](%s)\n  * [Beta](%s)\n  * [Gamma](%s)\n", names[0], names[1], names[2], names[3]))
	for i, name := range names {
		title := []string{"Chapter", "Alpha", "Beta", "Gamma"}[i]
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(root, name), "# "+title+"\n\n"+title+"-first words of a paragraph that goes on for a while, so that it takes up more than one line of the page.\n\n"+
			"## Details\n\n"+title+"-second words with **strong text** and a [link](#details).\n\n"+title+"-third words[^1] end it.\n\n[^1]: "+title+"-note text.\n")
	}
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url+"/"+strings.TrimSuffix(names[1], ".md")+".html"),
		browsertest.ReloadUntil(twoPagesReady+` && mdpress.sections.all.length === 4`),
		chromedp.Sleep(200*time.Millisecond), chromedp.Evaluate[chromedp.Void](pagesSetup), chromedp.Evaluate[chromedp.Void](chapterSetup)); err != nil {
		t.Fatal(err)
	}
	return root
}

func eval[T any](t *testing.T, ctx context.Context, script string) T {
	t.Helper()
	value, err := chromedp.Run(ctx, chromedp.Evaluate[T](script))
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
	return value
}

func clickWord(t *testing.T, ctx context.Context, word string, file ...string) [2]float64 {
	t.Helper()
	at := eval[[]float64](t, ctx, fmt.Sprintf(`spot(%q, %q)`, word, strings.Join(file, "")))
	if len(at) != 2 || at[0] < 0 || at[0] > 1440 {
		t.Fatalf("%s is not on these pages: %v", word, at)
	}
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1])); err != nil {
		t.Fatal(err)
	}
	return [2]float64{at[0], at[1]}
}

func waitFor(t *testing.T, ctx context.Context, what, script string) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](script, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
		state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`JSON.stringify([location.pathname, reading(), document.activeElement.className, [...document.querySelectorAll('.mdpress-inline-status')].map(e => e.textContent), [...document.querySelectorAll('.mdpress-inline-edit')].map(e => e.textContent.slice(0, 30))])`))
		t.Fatalf("%s: %v %s", what, err, state)
	}
}

// editingIn tells whether the open passage is in a section and has a word.
func editingIn(file, word string) string {
	return fmt.Sprintf(`%s && document.activeElement.closest('.content') === sectionOf(%q) && document.activeElement.textContent.includes(%q) && reading().endsWith(%q)`,
		passageOpen, file, word, file)
}

func fileText(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A section beside the one being read is edited at the first click, where the
// click was, in its own file, and no text moves.
func TestServeEditSectionBeside(t *testing.T) {
	ctx := newServeBrowser(t)
	for _, folders := range []bool{false, true} {
		t.Run(fmt.Sprintf("folders=%v", folders), func(t *testing.T) {
			root := chapterBook(t, ctx, folders)
			a, b := "a.md", "b.md"
			if folders {
				a, b = "one/a.md", "two/b.md"
			}
			alpha, beta := fileText(t, root, "ch/"+a), fileText(t, root, "ch/"+b)
			// Becoming the section being read moves nothing.
			eval[chromedp.Void](t, ctx, `note(); mdpress.sections.enter(sectionOf('b.html'))`)
			if moved := eval[string](t, ctx, `reading().endsWith('b.html') ? moved() : reading()`); moved != "" {
				t.Errorf("entering a section moved %q", moved)
			}
			if count := eval[int](t, ctx, `sectionOf('b.html').querySelectorAll('.mdpress-edit-trigger, .mdpress-title-trigger').length`); count < 1 {
				t.Error("the section has no edit buttons")
			}
			eval[chromedp.Void](t, ctx, `mdpress.sections.enter(sectionOf('a.html')); note()`)
			at := clickWord(t, ctx, "Beta-second")
			waitFor(t, ctx, "open the passage", editingIn("b.html", "Beta-second"))
			if err := chromedp.Do(ctx, chromedp.Sleep(80*time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			if moved := eval[string](t, ctx, `moved()`); moved != "" {
				t.Errorf("opening a passage moved %q", moved)
			}
			if caret := eval[[2]float64](t, ctx, `caret()`); max(caret[0]-at[0], at[0]-caret[0]) > 14 || max(caret[1]-at[1], at[1]-caret[1]) > 14 {
				t.Errorf("clicked %v and the caret is at %v", at, caret)
			}
			if err := chromedp.Do(ctx, browsertest.Keys("ZQZ")); err != nil {
				t.Fatal(err)
			}
			waitFor(t, ctx, "type", editingIn("b.html", "ZQZ"))
			if err := chromedp.Do(ctx, pollSavedMarkdown(eval[string](t, ctx, `reading()`), "ZQZ", false, 8*time.Second), browsertest.Keys(kb.Escape)); err != nil {
				t.Fatal(err)
			}
			waitFor(t, ctx, "close the passage", passageClosed+` && sectionOf('b.html').textContent.includes('ZQZ')`)
			if fileText(t, root, "ch/"+a) != alpha || strings.Replace(fileText(t, root, "ch/"+b), "ZQZ", "", 1) != beta {
				t.Errorf("saved:\n%s\n%s", fileText(t, root, "ch/"+a), fileText(t, root, "ch/"+b))
			}
		})
	}
}

// With a passage open in one section, a click in another saves it to its own
// file and opens the passage clicked there. A rebuild in between leaves what is
// being written alone, and going back at once works too.
func TestServeEditFromSectionToSection(t *testing.T) {
	ctx := newServeBrowser(t)
	// Where the first edit is made: a paragraph is left at once, a heading
	// only when the book is rebuilt.
	for _, first := range []string{"Alpha-second", "Details"} {
		t.Run(first, func(t *testing.T) {
			root := chapterBook(t, ctx, false)
			alpha, beta := fileText(t, root, "ch/a.md"), fileText(t, root, "ch/b.md")
			clickWord(t, ctx, first, "a.html")
			waitFor(t, ctx, "open the first passage", editingIn("a.html", first))
			if err := chromedp.Do(ctx, browsertest.Keys("ZAZ")); err != nil {
				t.Fatal(err)
			}
			// On every frame, the words written and the place of the text after them.
			eval[chromedp.Void](t, ctx, `(() => {
				window.frames = new Set();
				requestAnimationFrame(function note() {
					frames.add(sectionOf('a.html').textContent.includes('ZAZ') + ' ' + spot('Beta-third').map(Math.round));
					requestAnimationFrame(note);
				});
			})()`)
			clickWord(t, ctx, "Beta-second")
			// Typed before the passage is there.
			if err := chromedp.Do(ctx, browsertest.Keys("ZB")); err != nil {
				t.Fatal(err)
			}
			waitFor(t, ctx, "open the second passage", editingIn("b.html", "ZB"))
			if err := chromedp.Do(ctx, browsertest.Keys("Z")); err != nil {
				t.Fatal(err)
			}
			waitFor(t, ctx, "keep the first words", editingIn("b.html", "ZBZ")+` && sectionOf('a.html').textContent.includes('ZAZ')`)
			if err := chromedp.Do(ctx, pollSavedMarkdown("ch/b.html", "ZBZ", false, 8*time.Second), chromedp.Sleep(900*time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			waitFor(t, ctx, "stay after the rebuild", editingIn("b.html", "ZBZ"))
			if frames := eval[[]string](t, ctx, `[...frames]`); len(frames) != 1 || !strings.HasPrefix(frames[0], "true") {
				t.Errorf("the pages did not stay still: %q", frames)
			}
			// Back in the first section, further down than what was added.
			clickWord(t, ctx, "Alpha-third")
			waitFor(t, ctx, "go back", editingIn("a.html", "Alpha-third"))
			if err := chromedp.Do(ctx, browsertest.Keys("ZCZ"), pollSavedMarkdown("ch/a.html", "ZCZ", false, 8*time.Second), browsertest.Keys(kb.Escape)); err != nil {
				t.Fatal(err)
			}
			waitFor(t, ctx, "close the passage", passageClosed+` && ['ZAZ', 'ZCZ'].every(word => sectionOf('a.html').textContent.includes(word)) && sectionOf('b.html').textContent.includes('ZBZ')`)
			without := strings.NewReplacer("ZAZ", "", "ZBZ", "", "ZCZ", "")
			if a, b := fileText(t, root, "ch/a.md"), fileText(t, root, "ch/b.md"); without.Replace(a) != alpha || without.Replace(b) != beta ||
				strings.Count(a, "ZAZ") != 1 || strings.Count(a, "ZCZ") != 1 || strings.Count(b, "ZBZ") != 1 {
				t.Errorf("saved:\n%s\n%s", a, b)
			}
			if unsaved := eval[bool](t, ctx, `!!document.querySelector('.mdpress-unsaved')`); unsaved {
				t.Error("some text was not saved")
			}
		})
	}
}

// After a save and the rebuild it causes, the section beside stands where it
// did and is edited at the right place at once.
func TestServeRebuildLeavesSectionBeside(t *testing.T) {
	ctx := newServeBrowser(t)
	root := chapterBook(t, ctx, false)
	beta := fileText(t, root, "ch/b.md")
	eval[chromedp.Void](t, ctx, `window.kept = [...sectionOf('b.html').children]`)
	clickWord(t, ctx, "Alpha-second")
	waitFor(t, ctx, "open the passage", editingIn("a.html", "Alpha-second"))
	eval[chromedp.Void](t, ctx, `note()`)
	if err := chromedp.Do(ctx, browsertest.Keys("Z"), pollSavedMarkdown("ch/a.html", "AZ", false, 8*time.Second), browsertest.Keys(kb.Escape)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, "rebuild", passageClosed+` && !document.querySelector('[data-mdpress-touched]') && sectionOf('a.html').textContent.includes('AZ')`)
	clickWord(t, ctx, "Beta-third")
	waitFor(t, ctx, "open the section beside", editingIn("b.html", "Beta-third"))
	if same := eval[bool](t, ctx, `kept.every(el => el.isConnected)`); !same {
		t.Error("the section beside was put in again")
	}
	if err := chromedp.Do(ctx, browsertest.Keys("ZQZ"), pollSavedMarkdown("ch/b.html", "ZQZ", false, 8*time.Second), browsertest.Keys(kb.Escape)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, "close the passage", passageClosed+` && sectionOf('b.html').textContent.includes('ZQZ')`)
	if saved := fileText(t, root, "ch/b.md"); strings.Replace(saved, "ZQZ", "", 1) != beta || !strings.Contains(saved, "BZQZeta-third") {
		t.Errorf("saved:\n%s", saved)
	}
}

// What is clicked beside an open edit does what it does within one page: free
// space ends the edit, a footnote is jumped to, and an edit that cannot be
// saved stays open.
func TestServeClickBesideOpenEdit(t *testing.T) {
	ctx := newServeBrowser(t)
	root := chapterBook(t, ctx, false)
	edit := func(at, word string) {
		t.Helper()
		clickWord(t, ctx, at)
		waitFor(t, ctx, "open the passage", editingIn("a.html", at))
		if err := chromedp.Do(ctx, browsertest.Keys(word)); err != nil {
			t.Fatal(err)
		}
	}
	edit("Alpha-second", "ZAZ")
	at := eval[[2]float64](t, ctx, `(() => { const box = sectionOf('b.html').querySelector('h2').getBoundingClientRect(); return [box.right - 4, box.top + 10]; })()`)
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1])); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, "end the edit", passageClosed+` && !document.querySelector('[data-mdpress-touched]') && sectionOf('a.html').textContent.includes('ZAZ')`)
	if saved := fileText(t, root, "ch/a.md"); strings.Count(saved, "ZAZ") != 1 {
		t.Errorf("saved:\n%s", saved)
	}

	edit("Alpha-first", "ZBZ")
	at = eval[[2]float64](t, ctx, `(() => { const box = sectionOf('b.html').querySelector('.footnote-ref').getBoundingClientRect(); return [box.left + box.width / 2, box.top + box.height / 2]; })()`)
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1])); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, "jump to the footnote", `reading().endsWith('b.html') && location.pathname.endsWith('/b.html') && location.hash.startsWith('#fn') && sectionOf('a.html').textContent.includes('ZBZ')`)
	waitFor(t, ctx, "show the saved words", passageClosed)
	if saved := fileText(t, root, "ch/a.md"); strings.Count(saved, "ZBZ") != 1 {
		t.Errorf("saved:\n%s", saved)
	}

	// Another program changes the file under the open passage.
	clickWord(t, ctx, "Alpha-third")
	waitFor(t, ctx, "open the passage", editingIn("a.html", "Alpha-third"))
	eval[chromedp.Void](t, ctx, `(() => { const send = window.fetch; window.fetch = (url, options) => options?.method === 'PUT' ? Promise.resolve(new Response('{"error":"changed"}', {status: 409})) : send(url, options); })()`)
	beta := fileText(t, root, "ch/b.md")
	if err := chromedp.Do(ctx, browsertest.Keys("ZCZ")); err != nil {
		t.Fatal(err)
	}
	clickWord(t, ctx, "Beta-second")
	waitFor(t, ctx, "report the conflict", `reading().endsWith('a.html') && !!document.querySelector('.mdpress-inline-status.is-error') && sectionOf('a.html').querySelector('.mdpress-inline-edit').textContent.includes('ZCZ')`)
	if fileText(t, root, "ch/b.md") != beta {
		t.Error("the other file was written")
	}
}

// The pages can be turned during an edit. The section on them is the one being
// read once the edit is over.
func TestServeTurnDuringEdit(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "SUMMARY.md"), "# Summary\n\n* [Chapter](README.md)\n  * [Alpha](a.md)\n  * [Beta](b.md)\n")
	long := strings.Repeat("Words of a paragraph that goes on for a while, so that it takes up more than one line.\n\n", 60)
	writeTestFile(t, filepath.Join(root, "README.md"), "# Chapter\n\nChapter-first words.\n\n"+long)
	writeTestFile(t, filepath.Join(root, "a.md"), "# Alpha\n\nAlpha-first words.\n\n"+long)
	writeTestFile(t, filepath.Join(root, "b.md"), "# Beta\n\nBeta-first words.\n")
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url+"/a.html"),
		browsertest.ReloadUntil(twoPagesReady+` && mdpress.sections.all.length === 3`),
		chromedp.Sleep(200*time.Millisecond), chromedp.Evaluate[chromedp.Void](chapterSetup)); err != nil {
		t.Fatal(err)
	}
	first := eval[string](t, ctx, `reading()`)
	clickWord(t, ctx, "Alpha-first")
	waitFor(t, ctx, "open the passage", passageOpen)
	if err := chromedp.Do(ctx, browsertest.Keys("ZQZ"), pollSavedMarkdown("a.html", "ZQZ", false, 8*time.Second)); err != nil {
		t.Fatal(err)
	}
	eval[chromedp.Void](t, ctx, `document.activeElement.blur(); for (let i = 0; i < 30 && !mdpress.pages.shows(sectionOf('b.html')); i++) mdpress.pages.turn(1)`)
	if err := chromedp.Do(ctx, chromedp.Sleep(400*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if now := eval[string](t, ctx, `reading()`); now != first {
		t.Fatalf("turning the pages went on to %s", now)
	}
	eval[chromedp.Void](t, ctx, `window.shown = mdpress.sections.all.filter(mdpress.pages.shows).map(mdpress.sections.file)`)
	if err := chromedp.Do(ctx, browsertest.Keys(kb.Escape)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, "end the edit", passageClosed+` && sectionOf('a.html').textContent.includes('ZQZ')`)
	waitFor(t, ctx, "follow the pages", `mdpress.pages.shows(document.querySelector('#main-content')) && location.pathname.endsWith(reading())`)
}

// The Markdown source is that of the section being read, not of the chapter.
func TestServeSourceOfOneSection(t *testing.T) {
	ctx := newServeBrowser(t)
	root := chapterBook(t, ctx, false)
	alpha := fileText(t, root, "ch/a.md")
	clickWord(t, ctx, "Beta-second")
	waitFor(t, ctx, "open the passage", editingIn("b.html", "Beta-second"))
	eval[chromedp.Void](t, ctx, `document.querySelector('.mdpress-source-toggle').click()`)
	waitFor(t, ctx, "show the source", `document.querySelector('.mdpress-chapter-source-input')?.value.startsWith('# Beta') && !sectionOf('a.html')?.getClientRects().length`)
	// Closed as it was opened, it leads back to the same pages.
	eval[chromedp.Void](t, ctx, `document.querySelector('.mdpress-source-toggle').click()`)
	waitFor(t, ctx, "return to the pages", `document.documentElement.classList.contains('two-pages')`)
	if at := eval[[2]float64](t, ctx, `spot('Beta-second')`); at[0] < 0 || at[0] > 1440 {
		t.Errorf("the section is no longer on these pages: %v", at)
	}
	eval[chromedp.Void](t, ctx, `document.querySelector('.mdpress-source-toggle').click()`)
	waitFor(t, ctx, "show the source again", `document.querySelector('.mdpress-chapter-source-input')?.value.startsWith('# Beta') && !sectionOf('a.html')?.getClientRects().length`)
	if err := chromedp.Do(ctx, chromedp.SetValue(`textarea.mdpress-chapter-source-input`, "# Beta\n\nZQZ words.\n"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('textarea.mdpress-chapter-source-input').dispatchEvent(new Event('input', {bubbles: true}))`),
		pollSavedMarkdown("ch/b.html", "# Beta\n\nZQZ words.\n", true, 8*time.Second)); err != nil {
		t.Fatal(err)
	}
	eval[chromedp.Void](t, ctx, `document.querySelector('.mdpress-source-toggle').click()`)
	waitFor(t, ctx, "join the chapter again", `document.documentElement.classList.contains('two-pages') && mdpress.sections.all.length === 4 && reading().endsWith('b.html') && sectionOf('b.html').textContent.includes('ZQZ')`)
	if fileText(t, root, "ch/a.md") != alpha {
		t.Error("another section was written")
	}
	clickWord(t, ctx, "Alpha-second")
	waitFor(t, ctx, "edit another section", editingIn("a.html", "Alpha-second"))
}

// The pages can come back before the book is rebuilt, still with the text from
// before the edit. However far on the reader is in it, what was edited is in
// view once the rebuilt text arrives.
func TestServeCloseSourceBeforeRebuild(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "SUMMARY.md"), "# Summary\n\n* [Chapter](README.md)\n  * [Beta](b.md)\n  * [Gamma](c.md)\n")
	long := strings.Repeat("Words of a paragraph that goes on for pages. ", 200) + "\n"
	writeTestFile(t, filepath.Join(root, "README.md"), "# Chapter\n\nChapter-first words.\n")
	writeTestFile(t, filepath.Join(root, "b.md"), "# Beta\n\nBeta-first words.\n\n"+long)
	writeTestFile(t, filepath.Join(root, "c.md"), "# Gamma\n\nGamma-first words.\n\n"+long)
	url := startBrowserPreview(t, root, true)
	if err := chromedp.Do(ctx, openTwoPages(t, url+"/b.html"),
		browsertest.ReloadUntil(twoPagesReady+` && mdpress.sections.all.length === 3`),
		chromedp.Sleep(200*time.Millisecond), chromedp.Evaluate[chromedp.Void](chapterSetup)); err != nil {
		t.Fatal(err)
	}
	clickWord(t, ctx, "Beta-first")
	waitFor(t, ctx, "open the passage", editingIn("b.html", "Beta-first"))
	eval[chromedp.Void](t, ctx, `document.querySelector('.mdpress-source-toggle').click()`)
	waitFor(t, ctx, "show the source", `document.querySelector('.mdpress-chapter-source-input')?.value.startsWith('# Beta')`)
	eval[chromedp.Void](t, ctx, `(() => {
		const send = window.fetch, rebuilt = new Promise(resolve => { window.letIn = resolve; });
		window.fetch = async (url, options) => { if (new URL(url.url ?? url, location.href).pathname.endsWith('.html')) await rebuilt; return send(url, options); };
	})()`)
	if err := chromedp.Do(ctx, chromedp.SetValue(`textarea.mdpress-chapter-source-input`, "# Beta\n\nZQZ words.\n"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('textarea.mdpress-chapter-source-input').dispatchEvent(new Event('input', {bubbles: true}))`),
		pollSavedMarkdown("b.html", "# Beta\n\nZQZ words.\n", true, 8*time.Second)); err != nil {
		t.Fatal(err)
	}
	eval[chromedp.Void](t, ctx, `document.querySelector('.mdpress-source-toggle').click()`)
	waitFor(t, ctx, "show the pages with the former text", `document.documentElement.classList.contains('two-pages') && !sectionOf('b.html').textContent.includes('ZQZ')`)
	eval[chromedp.Void](t, ctx, `for (let i = 0; i < 2; i++) mdpress.pages.turn(1)`)
	eval[chromedp.Void](t, ctx, `window.letIn()`)
	waitFor(t, ctx, "take in the rebuilt text", `sectionOf('b.html').textContent.includes('ZQZ')`)
	if at := eval[[2]float64](t, ctx, `spot('ZQZ')`); at[0] < 0 || at[0] > 1440 || !strings.HasSuffix(eval[string](t, ctx, `reading()`), "b.html") {
		t.Errorf("the edited section is not on these pages: %v", at)
	}
}

// A title, and a passage left by the menu, are saved to the section they are
// in, though another is the one being read by then.
func TestServeLeaveSectionWhileSaving(t *testing.T) {
	ctx := newServeBrowser(t)
	root := chapterBook(t, ctx, false)
	beta := fileText(t, root, "ch/b.md")
	at := eval[[2]float64](t, ctx, `(() => { const box = sectionOf('a.html').querySelector('h1').getBoundingClientRect(); return [box.left + 80, box.top + box.height / 2]; })()`)
	if err := chromedp.Do(ctx, chromedp.MouseClickXY(at[0], at[1]),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-title-field')`, chromedp.WithPollingTimeout(8*time.Second)),
		browsertest.Keys("Renamed")); err != nil {
		t.Fatal(err)
	}
	clickWord(t, ctx, "Beta-second")
	waitFor(t, ctx, "open a passage beside the title", editingIn("b.html", "Beta-second")+` && sectionOf('a.html').querySelector('h1').textContent.includes('Renamed') && !document.querySelector('.mdpress-title-status')`)
	waitFor(t, ctx, "rename the section", `document.querySelector('.mdpress-title-field') === null`)
	if err := chromedp.Do(ctx, browsertest.Keys("ZQZ")); err != nil {
		t.Fatal(err)
	}
	eval[chromedp.Void](t, ctx, `[...document.querySelectorAll('.sidebar-nav a')].find(link => link.getAttribute('href').endsWith('a.html')).click()`)
	waitFor(t, ctx, "go to the section in the menu", `reading().endsWith('a.html') && sectionOf('b.html').textContent.includes('ZQZ')`)
	waitFor(t, ctx, "close the passage", passageClosed+` && sectionOf('b.html').textContent.includes('ZQZ')`)
	if saved := fileText(t, root, "ch/b.md"); strings.Replace(saved, "ZQZ", "", 1) != beta || !strings.Contains(saved, "ZQZ") {
		t.Errorf("saved:\n%s", saved)
	}
	if list, saved := fileText(t, root, "SUMMARY.md"), fileText(t, root, "ch/a.md"); !strings.Contains(list, "[Renamed]") || !strings.Contains(list, "[Beta]") || !strings.Contains(saved, "# Renamed") {
		t.Errorf("titles:\n%s\n%s", list, saved)
	}
}
