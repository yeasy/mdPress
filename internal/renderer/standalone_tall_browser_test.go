package renderer

import (
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// The single-file HTML scrolls a pane rather than the window. A jump into the
// hidden part of a long code block opens it and lands on the line.
func TestStandaloneJumpOpensALongCodeBlock(t *testing.T) {
	ctx := newOfflineStandaloneBrowser(t)
	path := writeStandalone(t, "<pre><code>"+strings.Repeat("line\n", 79)+`<span id="target">target</span>`+"\n"+
		strings.Repeat("line\n", 20)+"</code></pre><p>"+strings.Repeat("More text. ", 2000)+"</p>")
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(1280, 800),
		chromedp.Navigate("file://"+path),
		chromedp.Poll[chromedp.Void](`document.querySelector('.code-block-wrapper.mdpress-folded .mdpress-unfold')?.textContent.includes('100')`),
		chromedp.Evaluate[chromedp.Void](`document.getElementById('target').scrollIntoView({block:'center', behavior:'instant'})`),
		chromedp.Poll[chromedp.Void](`(() => {
			const place = document.getElementById('target').getBoundingClientRect();
			return !document.querySelector('.mdpress-folded') && place.top > 0 && place.bottom < innerHeight;
		})()`),
	); err != nil {
		t.Fatalf("a jump into a folded code block: %v", err)
	}
}
