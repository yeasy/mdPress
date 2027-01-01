package cmd

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// shelfOf makes a folder with the books "go" and "rust", and notes that are
// not a book.
func shelfOf(t *testing.T) string {
	t.Helper()
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	root := t.TempDir()
	for file, text := range map[string]string{
		"go/book.yaml":   "book:\n  title: Learning Go\n  author: Ann\n",
		"go/SUMMARY.md":  "# Contents\n\n* [Start](README.md)\n* [Types](types.md)\n* [Errors](errors.md)\n* [Tests](tests.md)\n",
		"go/README.md":   "# Start\n\nHello.\n",
		"go/types.md":    "# Types\n\nAll about types.\n",
		"go/errors.md":   "# Errors\n\nAll about errors.\n",
		"go/tests.md":    "# Tests\n\nAll about tests.\n",
		"rust/book.yaml": "book:\n  title: Learning Rust\n  author: Bob\nchapters:\n  - title: One\n    file: one.md\n",
		"rust/one.md":    "# One\n\nHello.\n",
		"notes/todo.md":  "# To do\n",
	} {
		file = filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func exists(path ...string) bool {
	_, err := os.Stat(filepath.Join(path...))
	return err == nil
}

// The way a reader goes: from the shelf to a book, on to a chapter, back to the
// shelf, and to the same chapter again.
func TestShelfInBrowser(t *testing.T) {
	browser := newServeBrowser(t)
	root := shelfOf(t)
	address := startBrowserPreview(t, root, true)
	ctx, cancel := context.WithTimeout(browser, time.Minute)
	defer cancel()

	do := func(name string, action chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, action); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// A poll in the page ends with the page; this one goes on in the next.
	until := func(name, js string) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(25 * time.Millisecond) {
			done, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`Boolean(`+js+`)`))
			if done {
				return
			}
			if time.Now().After(deadline) {
				page, _ := chromedp.Run(browser, chromedp.Evaluate[string](`location.href + "\n" + document.body.innerText.slice(0, 800)`))
				t.Fatalf("%s: %v\n%s", name, err, page)
			}
		}
	}

	if err := chromedp.Do(ctx, chromedp.EmulateViewport(1280, 800), chromedp.Navigate(address)); err != nil {
		t.Fatal(err)
	}
	until("open the shelf", `document.querySelectorAll('.book').length === 2 && document.querySelector('#reading').hidden`)
	do("search", chromedp.Evaluate[chromedp.Void](`(() => {
		const input = document.querySelector('#search');
		input.value = 'GO learn';
		input.dispatchEvent(new Event('input'));
	})()`))
	until("search", `[...document.querySelectorAll('.book')].filter(book => book.offsetParent).map(book => book.dataset.id).join() === 'go'`)
	do("open the book", chromedp.Click(chromedp.CSS(`.book[data-id="go"]`)))
	until("open the book", `location.pathname === '/go/' && document.querySelector('.mdpress-shelf-link') && !document.documentElement.matches(':active-view-transition')`)
	do("turn to a chapter", chromedp.Click(chromedp.CSS(`.sidebar-nav a[data-file="types.html"]`)))
	until("turn to a chapter", `location.pathname === '/go/types.html' && document.querySelector('#main-content').textContent.includes('All about types')`)
	until("connect", `document.querySelector('#mdpress-serve-tools')?.dataset.ws === 'connected'`)
	until("offer to edit", `document.querySelector('.mdpress-edit-chapter, [data-mdpress-inline]')`)

	// The book follows its files below the shelf too.
	if err := os.WriteFile(filepath.Join(root, "go", "types.md"), []byte("# Types\n\nAll about interfaces.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	until("see an edit", `document.querySelector('#main-content').textContent.includes('All about interfaces')`)

	do("go back", chromedp.Click(chromedp.CSS(`.mdpress-shelf-link`)))
	until("go back", `location.pathname === '/' && document.querySelector('#reading .last .title')?.textContent === 'Learning Go'`)
	until("see the chapter", `document.querySelector('#reading .chapter').textContent === 'Types'`)
	until("see the progress", `document.querySelector('.book[data-id="go"] .meta').textContent === '50% read' && document.querySelector('.book[data-id="rust"] .bar').hidden`)
	until("arrive", `!document.documentElement.matches(':active-view-transition')`)
	do("read on", chromedp.Click(chromedp.CSS(`#reading .button`)))
	until("read on", `location.pathname === '/go/types.html'`)

	if exists(root, "go", "_book") || exists(root, "rust", "_book") {
		t.Error("looking at the shelf wrote into the books")
	}
}

// Part of the site is written before the second language fails. It must not
// keep the book closed once the chapter is there.
func TestShelfBookOpensOnceItIsFixed(t *testing.T) {
	root := shelfOf(t)
	book, site := filepath.Join(root, "go"), filepath.Join(t.TempDir(), "sites", "go")
	if err := os.RemoveAll(book); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string, mode os.FileMode) {
		t.Helper()
		file := filepath.Join(book, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(file, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("LANGS.md", "* [English](en/)\n* [中文](zh/)\n", 0o600)
	for _, language := range []string{"en", "zh"} {
		write(language+"/SUMMARY.md", "* [One](one.md)\n", 0o600)
		write(language+"/one.md", "# One\n", 0o600)
	}
	if err := os.Chmod(filepath.Join(book, "zh", "one.md"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(filepath.Join(book, "zh", "one.md")); err == nil {
		t.Skip("this user can read every file")
	}
	logger := slog.New(slog.DiscardHandler)
	if _, err := openShelfBook(t.Context(), book, site, serveOptions{Host: "127.0.0.1"}, logger); err == nil {
		t.Fatal("a book with an unreadable chapter opens")
	}
	if exists(site) {
		t.Error("part of a site is left")
	}
	if err := os.Chmod(filepath.Join(book, "zh", "one.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	opened, err := openShelfBook(t.Context(), book, site, serveOptions{Host: "127.0.0.1"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	opened.Close()
}
