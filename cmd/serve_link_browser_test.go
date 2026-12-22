package cmd

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/yeasy/mdpress/internal/browsertest"
)

func TestServeEditableLinksBrowser(t *testing.T) {
	browser := newServeBrowser(t)
	restoreGlobalFlags(t)
	quiet = true

	// Another site opens in a tab of its own, which the test sees arrive here.
	opened := make(chan string, 16)
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case opened <- r.URL.Path:
		default:
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, "<title>External documentation</title><h1 id='external-destination'>External documentation</h1>")
	}))
	t.Cleanup(external.Close)

	const localParagraph = "Please [Lantern](#here) is the chapter anchor.\nThis is the second source line."
	const crossParagraph = "Review [Compass](other.md#there) in the other chapter."
	externalParagraph := "Find [Manual](" + external.URL + "/manual) on the external site."
	original := "# Chapter\n\n## Passage\n\n" + localParagraph + "\n\n" + crossParagraph + "\n\n" +
		externalParagraph + "\n\n## Here\n\nWithin this chapter.\n"
	const passage = "#main-content #passage + p"
	modifier := chromedp.ModifierCtrl
	if runtime.GOOS == "darwin" {
		// A physical Control-click on macOS is dispatched as a context-menu gesture.
		modifier = chromedp.ModifierMeta
	}
	links := []struct {
		name, label, raw, href, destination string
		modifier                            chromedp.Modifier
	}{
		{"chapter anchor", "Lantern", "#here", "#here", "/chapter.html#here", modifier},
		{"cross-chapter link", "Compass", "other.md#there", "other.html#there", "/other.html#there", modifier},
		{"external link", "Manual", external.URL + "/manual", external.URL + "/manual", external.URL + "/manual", modifier},
	}
	start := func(t *testing.T, edit bool) (context.Context, string, string) {
		t.Helper()
		for len(opened) > 0 {
			<-opened
		}
		root := t.TempDir()
		source := filepath.Join(root, "chapter.md")
		writeTestFile(t, source, original)
		writeTestFile(t, filepath.Join(root, "other.md"), "# Other chapter\n\n## There\n\nCross-chapter destination.\n")
		writeTestFile(t, filepath.Join(root, "book.yaml"), "book:\n  title: Link editing\n  language: en\nchapters:\n  - title: Chapter\n    file: chapter.md\n  - title: Other\n    file: other.md\n")
		address := startBrowserPreview(t, root, edit)
		tab, closeTab := chromedp.NewContext(browser)
		t.Cleanup(closeTab)
		ctx, cancel := context.WithTimeout(tab, 30*time.Second)
		t.Cleanup(cancel)
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 800),
			chromedp.Navigate(address+"/chapter.html"), chromedp.WaitVisible(chromedp.CSS(passage)),
			chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`),
		); err != nil {
			t.Fatalf("open the fixture chapter in the browser: %v", err)
		}
		return ctx, address, source
	}

	assertPage := func(destination string) chromedp.Action[chromedp.Void] {
		check := chromedp.Poll[chromedp.Void](fmt.Sprintf(`location.href === %q`, destination),
			chromedp.WithPollingTimeout(6*time.Second))
		if strings.HasPrefix(destination, external.URL+"/") {
			// The original page context is discarded during the full navigation.
			return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
				if _, err := chromedp.WaitVisible(chromedp.CSS("#external-destination"))(ctx, target); err != nil {
					return err
				}
				_, err := check(ctx, target)
				return err
			})
		}
		return check
	}
	// openedInNewTab waits for the external page to load in another tab while
	// the preview stays on its chapter.
	openedInNewTab := func(address string) chromedp.Action[chromedp.Void] {
		return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			select {
			case path := <-opened:
				if path != "/manual" {
					return fmt.Errorf("opened %s, want /manual", path)
				}
			case <-time.After(6 * time.Second):
				return fmt.Errorf("the external link did not open in a new tab")
			case <-ctx.Done():
				return ctx.Err()
			}
			_, err := assertPage(address+"/chapter.html")(ctx, target)
			return err
		})
	}
	const editorFocused = `document.activeElement?.matches('.mdpress-inline-edit .cm-content')`
	readyToEdit := func(markdown string) chromedp.Action[chromedp.Void] {
		return chromedp.Poll[chromedp.Void](fmt.Sprintf(`%s && document.activeElement.textContent.includes(%q)`, editorFocused, markdown),
			chromedp.WithPollingTimeout(6*time.Second))
	}
	holdSource := func(method string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`(() => {
			const fetchSource = window.fetch;
			window.fetch = async (...args) => {
				const url = new URL(args[0], location.href);
				if (url.pathname === '/__mdpress_edit' && url.searchParams.has('block') &&
					(args[1]?.method || 'GET') === %q) {
					await new Promise(resolve => { window.releaseLinkTestSource = resolve; });
				}
				return fetchSource(...args);
			};
		})()`, method))
	}
	waitForHeldSource := chromedp.Poll[chromedp.Void](`typeof window.releaseLinkTestSource === 'function'`,
		chromedp.WithPollingTimeout(4*time.Second))
	releaseHeldSource := chromedp.Evaluate[chromedp.Void](`window.releaseLinkTestSource()`)

	for _, link := range links {
		t.Run("single click edits "+link.name, func(t *testing.T) {
			ctx, address, _ := start(t, true)
			point := linkTextPoint(t, ctx, fmt.Sprintf(`#main-content a[href=%q]`, link.href), 4)
			markdown := "[" + link.label + "](" + link.raw + ")"
			if err := chromedp.Do(ctx, point.click(1, 0), readyToEdit(markdown),
				assertPage(address+"/chapter.html"),
				browsertest.Keys("X"),
			); err != nil {
				t.Fatalf("edit the clicked link without navigating: %v", err)
			}
			changed := "[" + link.label[:4] + "X" + link.label[4:] + "](" + link.raw + ")"
			waitForLinkTestSource(t, ctx, strings.Replace(original, markdown, changed, 1))
		})
		t.Run("modified click opens "+link.name, func(t *testing.T) {
			ctx, address, _ := start(t, true)
			destination := link.destination
			if strings.HasPrefix(destination, "/") {
				destination = address + destination
			}
			point := linkTextPoint(t, ctx, fmt.Sprintf(`#main-content a[href=%q]`, link.href), 4)
			follow := assertPage(destination)
			if link.name == "external link" {
				follow = openedInNewTab(address)
			}
			if err := chromedp.Do(ctx, point.click(1, link.modifier), follow); err != nil {
				t.Fatalf("follow the intended URL with click modifier %d: %v", link.modifier, err)
			}
		})
	}

	// The build links figure references and glossary terms the author wrote as
	// plain words. They edit like the words around them.
	startBuiltLinks := func(t *testing.T, edit bool) (context.Context, string, string) {
		t.Helper()
		root := t.TempDir()
		text := "# Chapter\n\n先看表 1-1，再谈 Lantern 的用法。\n\n*表1-1 示例数据*\n\n| A | B |\n|---|---|\n| 1 | 2 |\n"
		writeTestFile(t, filepath.Join(root, "chapter.md"), text)
		writeTestFile(t, filepath.Join(root, "GLOSSARY.md"), "# Glossary\n\n## Lantern\n\nA light to carry.\n")
		writeTestFile(t, filepath.Join(root, "book.yaml"), "book:\n  title: Built links\n  language: zh-CN\nchapters:\n  - title: Chapter\n    file: chapter.md\n")
		address := startBrowserPreview(t, root, edit)
		tab, closeTab := chromedp.NewContext(browser)
		t.Cleanup(closeTab)
		ctx, cancel := context.WithTimeout(tab, 30*time.Second)
		t.Cleanup(cancel)
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 800),
			chromedp.Navigate(address+"/chapter.html"),
			chromedp.WaitVisible(chromedp.CSS(`#main-content a.figure-ref`)),
			chromedp.WaitVisible(chromedp.CSS(`#main-content a.glossary-term`)),
			chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`),
		); err != nil {
			t.Fatalf("open the chapter with built links: %v", err)
		}
		return ctx, address, text
	}
	for _, link := range []struct {
		name, selector, typed, word, replaced string
		offset                                int
	}{
		{"figure reference", "#main-content a.figure-ref", "先看表X 1-1", "表", "先看图 1-1", 1},
		{"glossary term", "#main-content a.glossary-term", "LantXern", "Lantern", "再谈 图 的", 4},
	} {
		t.Run("single click edits a "+link.name, func(t *testing.T) {
			ctx, address, text := startBuiltLinks(t, true)
			point := linkTextPoint(t, ctx, link.selector, link.offset)
			cursor, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`getComputedStyle(document.querySelector(%q)).cursor`, link.selector)))
			if err != nil || cursor != "text" {
				t.Fatalf("the link should show a text cursor: %q, error=%v", cursor, err)
			}
			if err := chromedp.Do(ctx, point.click(1, 0), readyToEdit("Lantern"),
				assertPage(address+"/chapter.html"), browsertest.Keys("X")); err != nil {
				t.Fatalf("edit the clicked words without navigating: %v", err)
			}
			plain := strings.Replace(link.typed, "X", "", 1)
			waitForLinkTestSource(t, ctx, strings.Replace(text, plain, link.typed, 1))
		})
		for _, mounted := range []bool{false, true} {
			t.Run(fmt.Sprintf("double click selects a word of a %s, editor open %t", link.name, mounted), func(t *testing.T) {
				ctx, address, text := startBuiltLinks(t, true)
				point := linkTextPoint(t, ctx, link.selector, link.offset)
				// The second click lands on the page while the source is held,
				// or else in the editor the first one opened.
				clicks := []chromedp.Action[chromedp.Void]{holdSource("GET"), point.click(1, 0), waitForHeldSource, point.click(2, 0), releaseHeldSource}
				if mounted {
					clicks = []chromedp.Action[chromedp.Void]{point.click(1, 0), readyToEdit("Lantern"), point.click(2, 0)}
				}
				if err := chromedp.Do(ctx, clicks...); err != nil {
					t.Fatalf("double click the link: %v", err)
				}
				if err := chromedp.Do(ctx, chromedp.Poll[chromedp.Void](editorFocused+` &&
						Boolean(document.activeElement.closest('.cm-editor').querySelector('.cm-selectionBackground'))`, chromedp.WithPollingTimeout(5*time.Second)),
					assertPage(address+"/chapter.html"), browsertest.Keys("图")); err != nil {
					t.Fatalf("replace the double-clicked word: %v", err)
				}
				waitForLinkTestSource(t, ctx, strings.Replace(text, strings.Replace(link.replaced, "图", link.word, 1), link.replaced, 1))
			})
		}
		t.Run("modified click opens a "+link.name, func(t *testing.T) {
			ctx, _, _ := startBuiltLinks(t, true)
			href, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`document.querySelector(%q).href`, link.selector)))
			if err != nil {
				t.Fatal(err)
			}
			point := linkTextPoint(t, ctx, link.selector, link.offset)
			if err := chromedp.Do(ctx, point.click(1, modifier), assertPage(href)); err != nil {
				t.Fatalf("follow the built link: %v", err)
			}
		})
		t.Run("a read-only click opens a "+link.name, func(t *testing.T) {
			ctx, _, _ := startBuiltLinks(t, false)
			href, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`document.querySelector(%q).href`, link.selector)))
			if err != nil {
				t.Fatal(err)
			}
			point := linkTextPoint(t, ctx, link.selector, link.offset)
			if err := chromedp.Do(ctx, point.click(1, 0), assertPage(href)); err != nil {
				t.Fatalf("follow the built link: %v", err)
			}
		})
	}

	for _, selection := range []struct {
		name, want string
		clicks     int64
	}{
		{"double click replaces only the link label", strings.Replace(original, "Lantern", "Replacement", 1), 2},
		{"triple click replaces the entire linked paragraph", strings.Replace(original, localParagraph, "Replacement", 1), 3},
	} {
		t.Run(selection.name, func(t *testing.T) {
			ctx, _, _ := start(t, true)
			point := linkTextPoint(t, ctx, `#main-content a[href="#here"]`, 4)
			if err := chromedp.Do(ctx, holdSource("GET"), point.click(1, 0), waitForHeldSource, point.click(2, 0)); err != nil {
				t.Fatalf("begin selection before the link editor mounts: %v", err)
			}
			if selection.clicks == 3 {
				if err := chromedp.Do(ctx, point.click(3, 0)); err != nil {
					t.Fatalf("triple click the link: %v", err)
				}
			}
			if err := chromedp.Do(ctx, releaseHeldSource,
				chromedp.Poll[chromedp.Void](editorFocused+` &&
					Boolean(document.activeElement.closest('.cm-editor').querySelector('.cm-selectionBackground')) &&
					document.querySelector('.reader-selection-tools')?.hidden`, chromedp.WithPollingTimeout(5*time.Second)),
				browsertest.Keys("Replacement"),
			); err != nil {
				t.Fatalf("type into the focused selection without opening the notes toolbar: %v", err)
			}
			waitForLinkTestSource(t, ctx, selection.want)
		})
	}

	t.Run("double click the first letter after the link editor mounts", func(t *testing.T) {
		ctx, _, _ := start(t, true)
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`(() => {
			const link = document.querySelector('#main-content a[href="#here"]');
			const left = link.getBoundingClientRect().left;
			link.style.position = 'relative';
			link.style.left = (Math.floor(left) + .25 - left) + 'px';
		})()`)); err != nil {
			t.Fatalf("position the link on a fractional pixel: %v", err)
		}
		point := linkTextPoint(t, ctx, `#main-content a[href="#here"]`, 0)
		if err := chromedp.Do(ctx, point.click(1, 0), readyToEdit("[Lantern](#here)"),
			point.click(2, 0), browsertest.Keys("Replacement"),
		); err != nil {
			t.Fatalf("double click the original first-letter position after the editor opens: %v", err)
		}
		waitForLinkTestSource(t, ctx, strings.Replace(original, "Lantern", "Replacement", 1))
	})

	t.Run("a later double click selects the new word", func(t *testing.T) {
		ctx, _, _ := start(t, true)
		if err := chromedp.Do(ctx, chromedp.EmulateViewport(410, 800)); err != nil {
			t.Fatal(err)
		}
		link := linkTextPoint(t, ctx, `#main-content a[href="#here"]`, 0)
		if err := chromedp.Do(ctx, link.click(1, 0), readyToEdit("[Lantern](#here)")); err != nil {
			t.Fatal(err)
		}
		word := linkTextPoint(t, ctx, ".mdpress-inline-edit .cm-line", 3)
		if err := chromedp.Do(ctx, word.click(1, 0), word.click(2, 0), browsertest.Keys("Try")); err != nil {
			t.Fatal(err)
		}
		waitForLinkTestSource(t, ctx, strings.Replace(original, "Please", "Try", 1))
	})

	const crossLink = `#main-content a[href="other.html#there"]`
	focusLink := chromedp.Focus(chromedp.CSS(crossLink))
	previewLoaded := chromedp.Poll[chromedp.Void](`document.querySelector('#reader-preview:not([hidden])')?.textContent.includes('Cross-chapter destination.')`,
		chromedp.WithPollingTimeout(5*time.Second))
	t.Run("editing the previewed link dismisses its card", func(t *testing.T) {
		ctx, address, _ := start(t, true)
		point := linkTextPoint(t, ctx, crossLink, 4)
		if err := chromedp.Do(ctx, chromedp.MouseEvent(chromedp.MouseMoved, point.X, point.Y), previewLoaded,
			assertPage(address+"/chapter.html")); err != nil {
			t.Fatalf("preview the editable link on hover before clicking to edit: %v", err)
		}
		// Keep focus inside the card on mouse-down, as some browsers do for links.
		// Hold the source response so mounting the editor cannot dismiss the card for us.
		if err := chromedp.Do(ctx, focusLink, browsertest.Keys(kb.Tab), browsertest.Keys(kb.Enter),
			previewLoaded, holdSource("GET"),
			chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`document.querySelector(%q)
				.addEventListener('mousedown', event => event.preventDefault(), {once:true})`, crossLink)),
			point.click(1, 0), waitForHeldSource, assertPage(address+"/chapter.html"),
		); err != nil {
			t.Fatalf("click the previewed link to start editing: %v", err)
		}
		cardClosed, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.querySelector('#reader-preview').hidden`))
		if err != nil || !cardClosed {
			t.Fatalf("the click must dismiss the preview before the editor mounts: hidden=%t, error=%v", cardClosed, err)
		}
		if err := chromedp.Do(ctx, chromedp.MouseEvent(chromedp.MouseMoved, 4, 4),
			chromedp.MouseEvent(chromedp.MouseMoved, point.X, point.Y)); err != nil {
			t.Fatalf("return the mouse to the link while the editor loads: %v", err)
		}
		cardClosed, err = chromedp.Run(ctx, chromedp.Evaluate[bool](`new Promise(resolve => setTimeout(() =>
			resolve(document.querySelector('#reader-preview').hidden), 1200))`, chromedp.EvalAwaitPromise))
		if err != nil || !cardClosed {
			t.Fatalf("the preview must stay closed while the editor loads: hidden=%t, error=%v", cardClosed, err)
		}
		if err := chromedp.Do(ctx, releaseHeldSource, readyToEdit("[Compass](other.md#there)"),
			assertPage(address+"/chapter.html"),
		); err != nil {
			t.Fatalf("open the link editor in the current chapter: %v", err)
		}
	})

	t.Run("the preview title navigates to the referenced section", func(t *testing.T) {
		ctx, address, _ := start(t, true)
		if err := chromedp.Do(ctx, focusLink, browsertest.Keys(kb.Tab), browsertest.Keys(kb.Enter), previewLoaded,
			chromedp.Click(chromedp.CSS("#reader-preview h3 .reader-preview-open")),
			assertPage(address+"/other.html#there"),
		); err != nil {
			t.Fatalf("open the card with its button, then follow the preview title: %v", err)
		}
	})

	t.Run("read-only links preview after dwelling and navigate on click", func(t *testing.T) {
		ctx, address, _ := start(t, false)
		point := linkTextPoint(t, ctx, crossLink, 4)
		if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`(() => {
			const card = document.querySelector('#reader-preview');
			document.querySelector(%q).addEventListener('pointerover', () => {
				const started = performance.now();
				const observer = new MutationObserver(() => {
					if (card.hidden) return;
					window.previewWait = performance.now() - started;
					observer.disconnect();
				});
				observer.observe(card, {attributes:true, attributeFilter:['hidden']});
			}, {once:true});
		})()`, crossLink)), chromedp.MouseEvent(chromedp.MouseMoved, point.X, point.Y),
			chromedp.WaitVisible(chromedp.CSS("#reader-preview")), assertPage(address+"/chapter.html"),
		); err != nil {
			t.Fatalf("hover and preview a read-only link without navigating: %v", err)
		}
		dwell, err := chromedp.Run(ctx, chromedp.Evaluate[float64](`window.previewWait`))
		if err != nil || dwell < 900 {
			t.Fatalf("the preview should wait about one second: dwell=%.0f ms, error=%v", dwell, err)
		}
		if err := chromedp.Do(ctx, point.click(1, 0), assertPage(address+"/other.html#there")); err != nil {
			t.Fatalf("follow the read-only link directly: %v", err)
		}
	})

	for _, link := range links {
		t.Run("save pending draft before opening "+link.name, func(t *testing.T) {
			ctx, address, _ := start(t, true)
			dest := link.destination
			if strings.HasPrefix(dest, "/") {
				dest = address + dest
			}
			changed := "[" + link.label[:4] + "X" + link.label[4:] + "](" + link.raw + ")"
			// Edit between the letters so the link target remains in an active editor.
			from := linkTextPoint(t, ctx, fmt.Sprintf(`#main-content a[href=%q]`, link.href), 4)
			if link.name == "external link" {
				// Another site opens in a new tab, so the chapter and its draft
				// stay open here, unsaved, as they were.
				if err := chromedp.Do(ctx, from.click(1, 0), readyToEdit("["+link.label+"]("+link.raw+")"),
					browsertest.Keys("X"),
				); err != nil {
					t.Fatalf("leave a draft in the same paragraph as the link: %v", err)
				}
				target := linkTextPoint(t, ctx, fmt.Sprintf(`.mdpress-inline-edit [data-link-target=%q]`, link.raw), 2)
				if err := chromedp.Do(ctx, target.click(1, link.modifier), openedInNewTab(address),
					chromedp.Poll[chromedp.Void](fmt.Sprintf(`document.querySelector('.mdpress-inline-edit .cm-content')?.textContent.includes(%q)`, changed),
						chromedp.WithPollingTimeout(4*time.Second)),
				); err != nil {
					t.Fatalf("open the external link beside the draft: %v", err)
				}
				return
			}
			if err := chromedp.Do(ctx, holdSource("PUT"), from.click(1, 0), readyToEdit("["+link.label+"]("+link.raw+")"),
				browsertest.Keys("X"),
			); err != nil {
				t.Fatalf("leave a draft in the same paragraph as the link: %v", err)
			}
			target := linkTextPoint(t, ctx, fmt.Sprintf(`.mdpress-inline-edit [data-link-target=%q]`, link.raw), 2)
			if err := chromedp.Do(ctx, target.click(1, link.modifier), waitForHeldSource,
				assertPage(address+"/chapter.html"),
			); err != nil {
				t.Fatalf("keep the original chapter open until the save is acknowledged: %v", err)
			}
			if err := chromedp.Do(ctx, releaseHeldSource, assertPage(dest)); err != nil {
				t.Fatalf("follow the link once the draft is saved: %v", err)
			}
			want := strings.Replace(original, "["+link.label+"]("+link.raw+")", changed, 1)
			waitForLinkTestSource(t, ctx, want)
		})
	}

	t.Run("retained draft survives navigation and return", func(t *testing.T) {
		ctx, address, _ := start(t, true)
		from := linkTextPoint(t, ctx, `#main-content a[href="#here"]`, 4)
		if err := chromedp.Do(ctx, from.click(1, 0), readyToEdit("[Lantern](#here)"),
			browsertest.Keys("X"), browsertest.Keys(kb.Escape),
			chromedp.Poll[chromedp.Void](`!document.querySelector('.mdpress-inline-edit')`, chromedp.WithPollingTimeout(4*time.Second)),
		); err != nil {
			t.Fatalf("leave a draft in this tab without saving: %v", err)
		}
		waitForLinkTestSource(t, ctx, original)
		to := linkTextPoint(t, ctx, `#main-content a[href="other.html#there"]`, 4)
		if err := chromedp.Do(ctx, to.click(1, modifier), assertPage(address+"/other.html#there"),
			chromedp.NavigateBack(), assertPage(address+"/chapter.html"),
			chromedp.WaitVisible(chromedp.CSS(`#main-content a[href="#here"]`)),
		); err != nil {
			t.Fatalf("follow the link and return to the draft chapter: %v", err)
		}
		from = linkTextPoint(t, ctx, `#main-content a[href="#here"]`, 4)
		if err := chromedp.Do(ctx, from.click(1, 0), readyToEdit("[LantXern](#here)")); err != nil {
			t.Fatalf("recover the same unsaved link draft on return: %v", err)
		}
	})

	t.Run("save conflict keeps draft and cancels navigation", func(t *testing.T) {
		ctx, address, source := start(t, true)
		from := linkTextPoint(t, ctx, `#main-content a[href="#here"]`, 4)
		if err := chromedp.Do(ctx, holdSource("PUT"), from.click(1, 0), readyToEdit("[Lantern](#here)"),
			browsertest.Keys("X"),
		); err != nil {
			t.Fatalf("start an unsaved link edit: %v", err)
		}
		// Ask to follow a link in a different paragraph, then force a real source revision conflict.
		to := linkTextPoint(t, ctx, `#main-content a[href="other.html#there"]`, 4)
		if err := chromedp.Do(ctx, to.click(1, modifier), waitForHeldSource); err != nil {
			t.Fatalf("start saving the draft before navigating across chapters: %v", err)
		}
		otherEdit := strings.Replace(original, "This is the second source line.", "The chapter was updated on disk.", 1)
		writeTestFile(t, source, otherEdit)
		if err := chromedp.Do(ctx, releaseHeldSource,
			chromedp.Poll[chromedp.Void](`document.querySelector('.mdpress-inline-tools')?.textContent.includes('Copy draft') &&
				document.querySelector('.mdpress-inline-edit .cm-content')?.textContent.includes('LantXern')`, chromedp.WithPollingTimeout(6*time.Second)),
			assertPage(address+"/chapter.html"),
		); err != nil {
			t.Fatalf("a conflicting edit should keep the browser draft and current chapter: %v", err)
		}
		waitForLinkTestSource(t, ctx, otherEdit)
	})
}

type browserLinkPoint struct{ X, Y float64 }

func linkTextPoint(t *testing.T, ctx context.Context, selector string, offset int) browserLinkPoint {
	t.Helper()
	point, err := chromedp.Run(ctx, chromedp.Evaluate[browserLinkPoint](fmt.Sprintf(`(() => {
		const element = document.querySelector(%q);
		element.scrollIntoView({block:'center', behavior:'instant'});
		const text = document.createTreeWalker(element, NodeFilter.SHOW_TEXT).nextNode();
		const range = document.createRange();
		const offset = %d;
		range.setStart(text, Math.max(0, offset-1));
		range.setEnd(text, Math.max(1, offset));
		const glyph = range.getBoundingClientRect();
		return {x: offset ? glyph.right - 0.5 : glyph.left + 0.5, y: (glyph.top + glyph.bottom)/2};
	})()`, selector, offset)))
	if err != nil {
		t.Fatalf("locate the link text at %s: %v", selector, err)
	}
	return point
}

func (p browserLinkPoint) click(count int64, modifier chromedp.Modifier) chromedp.Action[chromedp.Void] {
	return chromedp.MouseClickXY(p.X, p.Y, func(e *input.DispatchMouseEventParams) {
		e.ClickCount, e.Modifiers = count, int64(modifier)
	})
}

func waitForLinkTestSource(t *testing.T, ctx context.Context, want string) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.PollFunction[chromedp.Void](`async (want) => {
		const response = await fetch('/__mdpress_edit?page=chapter.html', {
			headers: {'X-Mdpress-Editor':'1'}, cache:'no-store',
		});
		return response.ok && (await response.json()).text === want;
	}`, chromedp.WithPollingArgs(want), chromedp.WithPollingTimeout(6*time.Second))); err != nil {
		t.Fatalf("saved Markdown differs from the expected link text and target: %v", err)
	}
}
