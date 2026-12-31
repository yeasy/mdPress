package cmd

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/browsertest"
)

// fadeWatch notes, on every frame, what is fading: the old text, and how much
// of the new text and of the text before it can be seen. The first look is as
// the fade starts, since a busy machine draws the first frame much later.
const fadeWatch = `(() => {
	window.fades = [];
	const block = text => [...document.querySelectorAll('#main-content > *')].find(el => el.textContent.startsWith(text));
	const opacity = el => el ? +getComputedStyle(el).opacity : -1;
	// Where a block and its text are.
	const place = el => {
		const range = document.createRange();
		range.selectNodeContents(el);
		return [el.getBoundingClientRect(), range.getBoundingClientRect()].map(r => [r.left, r.top, r.width, r.height].map(Math.round).join()).join('/');
	};
	const words = el => [el, ...el.querySelectorAll('*')].filter(el => !el.closest('button'))
		.flatMap(el => [...el.childNodes].filter(n => n.nodeType === 3 && n.data.trim()).map(n => n.data.trim())).join(' ');
	window.belowAt = block('Below').getBoundingClientRect().top;
	window.placesBefore = Object.fromEntries([...document.querySelectorAll('#main-content > *')].map(el => [words(el), place(el)]));
	window.belowMoved = () => block('Below').getBoundingClientRect().top - belowAt;
	const look = () => {
		if (` + fading + `) {
			const old = document.querySelector('.mdpress-fade');
			const shown = old ? [...old.querySelectorAll('.content > *')].filter(el => getComputedStyle(el).visibility === 'visible') : [];
			fades.push({old: shown.map(words).join('|'),
				places: shown.map(place).join(' '), ids: old ? old.querySelectorAll('[id]').length : 0,
				changed: opacity(block('Changed')), above: opacity(block('Above')), below: opacity(block('Below')),
				belowMoved: belowMoved()});
		}
	};
	const animate = Element.prototype.animate;
	let started = false;
	Element.prototype.animate = function(...args) {
		if (!started) queueMicrotask(look);
		started = true;
		return animate.apply(this, args);
	};
	const note = () => { look(); requestAnimationFrame(note); };
	note();
})()`

type fadeFrame struct {
	Old, Places           string
	Changed, Above, Below float64
	BelowMoved            float64
	IDs                   int
}

// Text that another program saved fades in over the old text, and the rest of
// the page neither fades nor moves.
func TestServeOutsideChangeFades(t *testing.T) {
	ctx := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true
	const before = "# Book\n\nAbove the change.\n\nChanged text, before.\n\nBelow the change.\n\n```go\nvar x = 1\n```\n\n| a | b |\n| - | - |\n| c | d |\n\n- one\n- two\n\n> quoted\n"
	root := t.TempDir()
	path := filepath.Join(root, "README.md")
	writeTestFile(t, path, before)
	url := startBrowserPreview(t, root, true)

	change := func(t *testing.T, source, shown string, setup ...chromedp.Action[chromedp.Void]) []fadeFrame {
		t.Helper()
		writeTestFile(t, path, before)
		actions := append([]chromedp.Action[chromedp.Void]{chromedp.EmulateViewport(1280, 900)}, setup...)
		actions = append(actions, chromedp.Navigate(url),
			browsertest.ReloadUntil(`document.querySelector('#main-content').textContent.includes('Changed text, before.') &&
				!/Between|after|three/.test(document.querySelector('#main-content').textContent) &&
				document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`),
			chromedp.Poll[chromedp.Void](columnFitsFont, chromedp.WithPollingTimeout(8*time.Second)),
			chromedp.Sleep(500*time.Millisecond),
			// The change back to the first text fades as well.
			chromedp.Poll[chromedp.Void](`!`+fading, chromedp.WithPollingTimeout(8*time.Second)),
			chromedp.Evaluate[chromedp.Void](fadeWatch))
		if err := chromedp.Do(ctx, actions...); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, path, source)
		if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.querySelector('#main-content').textContent.includes(%q)`, shown),
			chromedp.WithPollingTimeout(10*time.Second)), chromedp.Sleep(500*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		left, err := chromedp.Run(ctx, chromedp.Evaluate[bool](fading))
		if err != nil {
			t.Fatal(err)
		}
		if left {
			t.Error("the old text is still on the page")
		}
		frames, err := chromedp.Run(ctx, chromedp.Evaluate[[]fadeFrame](`fades`))
		if err != nil {
			t.Fatal(err)
		}
		return frames
	}
	motion := func(value string) chromedp.Action[chromedp.Void] {
		return chromedp.Func(func(c context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(c, t, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
				Features: []*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: value}},
			})
			return err
		})
	}

	t.Run("words", func(t *testing.T) {
		frames := change(t, strings.Replace(before, "before.", "after.", 1), "Changed text, after.", motion("no-preference"))
		if len(frames) == 0 {
			t.Fatal("the change showed at once")
		}
		first := frames[0]
		if first.Old != "Changed text, before." || first.IDs != 0 {
			t.Errorf("fading out %+v, want the old words only", first)
		}
		if first.Changed != 0 {
			t.Errorf("the new words start at %v", first.Changed)
		}
		for i, frame := range frames {
			if frame.Above != 1 || frame.Below != 1 {
				t.Fatalf("text that did not change faded: %+v", frame)
			}
			if i > 0 && frame.Changed < frames[i-1].Changed {
				t.Fatalf("the new words fade in and out: %+v", frames)
			}
		}
	})
	t.Run("moved", func(t *testing.T) {
		frames := change(t, strings.Replace(before, "Below", "Between.\n\nBelow", 1), "Between.", motion("no-preference"))
		if len(frames) == 0 {
			t.Fatal("the change showed at once")
		}
		first := frames[0]
		moved, err := chromedp.Run(ctx, chromedp.Evaluate[float64](`belowMoved()`))
		if err != nil {
			t.Fatal(err)
		}
		if first.Below != 1 || first.Changed != 1 || first.Old != "" {
			t.Errorf("text that only moved is faded: %+v", first)
		}
		if math.Abs(first.BelowMoved) > 1 || moved < 10 {
			t.Errorf("text below glides from its old place: %v to %v", first.BelowMoved, moved)
		}
		for i := 1; i < len(frames); i++ {
			if frames[i].BelowMoved < frames[i-1].BelowMoved-.1 {
				t.Errorf("text below goes back and forth: %+v", frames)
			}
		}
	})
	// Boxes with margins inside them, and tables wider than the text.
	t.Run("in place", func(t *testing.T) {
		frames := change(t, strings.NewReplacer("before.", "after.", "x = 1", "x = 2", "| c | d |", "| c | e |", "two", "three").Replace(before),
			"three", motion("no-preference"))
		if len(frames) == 0 {
			t.Fatal("the change showed at once")
		}
		was, err := chromedp.Run(ctx, chromedp.Evaluate[map[string]string](`placesBefore`))
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, text := range strings.Split(frames[0].Old, "|") {
			want = append(want, was[text])
		}
		if got := frames[0].Places; got != strings.Join(want, " ") || len(want) < 4 {
			t.Errorf("the old text %q fades out at\n%s\nwant\n%s", frames[0].Old, got, strings.Join(want, " "))
		}
	})
	t.Run("two pages", func(t *testing.T) {
		if err := chromedp.Do(ctx, openTwoPages(t, url+"/index.html")); err != nil {
			t.Fatal(err)
		}
		frames := change(t, strings.Replace(before, "before.", "after.", 1), "Changed text, after.", motion("no-preference"), chromedp.EmulateViewport(1500, 900))
		if len(frames) == 0 || frames[0].Old != "" || frames[0].Changed < .2 || frames[0].Above != 1 {
			t.Errorf("the new words fade in where they are: %+v", frames)
		}
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`localStorage.clear()`)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("reduced motion", func(t *testing.T) {
		if frames := change(t, strings.Replace(before, "before.", "after.", 1), "Changed text, after.", motion("reduce")); len(frames) != 0 {
			t.Errorf("faded for a reader who asked for less motion: %+v", frames)
		}
	})
}
