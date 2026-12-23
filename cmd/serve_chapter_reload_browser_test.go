package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// A saved file shows in two facing pages also when it is another section of the
// chapter than the one being read, and so does a section added to the chapter.
func TestServeRebuildsSectionsOnTwoPages(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) { writeTestFile(t, filepath.Join(root, name), text) }
	paragraph := strings.Repeat("节与节之间不留空白，读者一路读下去。", 6) + "\n\n"
	const contents = "# Summary\n\n- [序](README.md)\n- [甲](one/README.md)\n  - [甲一](one/a.md)\n"
	write("SUMMARY.md", contents+"  - [甲二](one/b.md)\n")
	write("README.md", "# 序\n\n"+paragraph)
	write("one/README.md", "# 甲\n\n"+paragraph)
	write("one/a.md", "# 甲一\n\n"+paragraph+"原来的一段。\n\n"+paragraph)
	write("one/b.md", "# 甲二\n\n"+strings.Repeat(paragraph, 5))
	url := startBrowserPreview(t, root, true)
	shows := func(step, expression string) {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](expression, chromedp.WithPollingTimeout(8*time.Second))); err != nil {
			got, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.getElementById('mdpress-leaves').textContent`))
			t.Fatalf("%s: %v: %s", step, err, got)
		}
	}
	const files = `mdpress.sections.all.map(el => mdpress.sections.file(el) + (el.id === 'main-content' ? '*' : '')).join(' ')`
	if err := chromedp.Do(ctx, openTwoPages(t, url+"/one/index.html"), browsertest.ReloadUntil(twoPagesReady+` && mdpress.sections.all.length === 3`)); err != nil {
		t.Fatal(err)
	}
	shows("the chapter", files+` === 'one/index.html* one/a.html one/b.html'`)
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`window.kept = mdpress.sections.all[1].querySelector('p')`)); err != nil {
		t.Fatal(err)
	}
	write("one/a.md", "# 甲一\n\n"+paragraph+"改过的一段。\n\n"+paragraph)
	shows("another section saved", `mdpress.sections.all[1].textContent.includes('改过的一段。') && kept.isConnected`)
	write("one/README.md", "# 甲\n\n新的开头。\n\n"+paragraph)
	shows("this section saved", `document.getElementById('main-content').textContent.includes('新的开头。') && kept.isConnected`)
	write("one/c.md", "# 甲三\n\n"+paragraph)
	write("SUMMARY.md", contents+"  - [甲三](one/c.md)\n  - [甲二](one/b.md)\n")
	shows("a section added", files+` === 'one/index.html* one/a.html one/c.html one/b.html'`)
}
