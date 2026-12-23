package cmd

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// Code in a dark code theme is readable in every color mode of the page, and
// keeps its ground when it is opened to be edited. A light theme keeps the
// page's own colors.
func TestServeCodeThemeInEveryMode(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	ready := chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected' && document.readyState === 'complete'`, chromedp.WithPollingTimeout(8*time.Second))
	for _, theme := range []struct{ name, ground string }{{"dracula", "rgb(40, 42, 54)"}, {"github", ""}} {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "book.yaml"), "book:\n  title: Code\nchapters:\n  - title: Code\n    file: a.md\nstyle:\n  code_theme: "+theme.name+"\n")
		writeTestFile(t, filepath.Join(root, "a.md"), "# Code\n\n```go {hl_lines=[2]}\npackage main\nimport \"fmt\"\nfunc main() { fmt.Println(\"text\", 1) }\n```\n\n```\nNo language.\n```\n")
		url := startBrowserPreview(t, root, true)
		for _, mode := range []string{"light", "warm", "dark"} {
			type look struct {
				Mode, Ground, Plain string
				Contrast            float64
				Word                string
			}
			if err := chromedp.Do(ctx,
				chromedp.EmulateViewport(1200, 900), chromedp.Navigate(url), ready,
				chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`localStorage.setItem('mdpress-theme', %q)`, mode)), chromedp.Reload(),
				ready,
			); err != nil {
				t.Fatal(err)
			}
			read, err := chromedp.Run(ctx, chromedp.Evaluate[look](`(() => {
				const canvas = document.createElement('canvas').getContext('2d', {willReadFrequently: true});
				const over = colors => { canvas.clearRect(0, 0, 1, 1); for (const color of colors) { canvas.fillStyle = color; canvas.fillRect(0, 0, 1, 1); } return [...canvas.getImageData(0, 0, 1, 1).data].slice(0, 3); };
				const light = rgb => { const [r, g, b] = rgb.map(v => (v /= 255) <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4); return .2126 * r + .7152 * g + .0722 * b; };
				const [code, plain] = document.querySelectorAll('#main-content pre'), out = {contrast: 99};
				for (const el of document.querySelectorAll('#main-content pre *')) {
					if (![...el.childNodes].some(node => node.nodeType === 3 && node.data.trim())) continue;
					const behind = [];
					for (let box = el; box; box = box.parentElement) behind.unshift(getComputedStyle(box).backgroundColor);
					const a = light(over(behind)), b = light(over([...behind, getComputedStyle(el).color]));
					const contrast = (Math.max(a, b) + .05) / (Math.min(a, b) + .05);
					if (contrast < out.contrast) Object.assign(out, {contrast, word: el.textContent});
				}
				return {...out, mode: document.documentElement.dataset.theme || 'light', ground: getComputedStyle(code).backgroundColor, plain: getComputedStyle(plain).backgroundColor};
			})()`))
			if err != nil {
				t.Fatal(err)
			}
			if read.Mode != mode || read.Contrast < 3.5 || read.Ground != read.Plain || theme.ground != "" && read.Ground != theme.ground {
				t.Errorf("%s, %s: %+v", theme.name, mode, read)
			}
			if err := chromedp.Do(ctx,
				chromedp.Click(chromedp.CSS(`#main-content pre .nf`)),
				chromedp.Poll[chromedp.Void](passageOpen, chromedp.WithPollingTimeout(8*time.Second)),
			); err != nil {
				t.Fatal(err)
			}
			opened, err := chromedp.Run(ctx, chromedp.Evaluate[string](`getComputedStyle(document.querySelector('.mdpress-inline-code .cm-editor')).backgroundColor`))
			if err != nil {
				t.Fatal(err)
			}
			if opened != read.Ground {
				t.Errorf("%s, %s: the ground is %s while reading and %s while editing", theme.name, mode, read.Ground, opened)
			}
		}
	}
}
