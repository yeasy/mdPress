package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/internal/browsertest"
)

func TestQuickstartBlankBrowser(t *testing.T) {
	restoreGlobalFlags(t)
	root := filepath.Join(t.TempDir(), "New book")
	rootCmd.SetArgs([]string{"quickstart", root, "--blank"})
	var err error
	output := captureStdout(t, func() { err = rootCmd.Execute() })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, shellQuote(os.Args[0])+" serve --edit --open "+shellQuote(root)) {
		t.Errorf("blank book has no usable preview instructions: %s", output)
	}
	address := startBrowserPreview(t, root, true)
	ctx, cancel := context.WithTimeout(newServeBrowser(t), 20*time.Second)
	defer cancel()
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(320, 640),
		chromedp.Navigate(address),
		chromedp.WaitReady(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Evaluate[chromedp.Void](`(() => {
			const title = document.querySelector('.chapter-location');
			if (title.offsetWidth < 36 || document.documentElement.scrollWidth > innerWidth) throw Error("chapter menu squeezed out");
			if (document.getElementById('main-content').offsetWidth < innerWidth - 1) throw Error("blank chapter collapsed");
			if (document.querySelector('.page-nav').offsetHeight) throw Error("empty navigation visible");
			if (!document.querySelector('.mdpress-start-writing')) throw Error("no entry point in blank chapter");
		})()`),
		chromedp.Click(chromedp.CSS(".mdpress-start-writing")),
		chromedp.Poll[chromedp.Void](`document.activeElement.matches('.mdpress-chapter-source-input:read-write')`),
		browsertest.Keys("First paragraph."),
		chromedp.Click(chromedp.CSS(".mdpress-source-toggle")),
		chromedp.Poll[chromedp.Void](`document.querySelector('p[data-mdpress-inline]')?.textContent === 'First paragraph.' &&
			!document.querySelector('.mdpress-start-writing')`),
	); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "chapter.md")); err != nil || strings.TrimSpace(string(got)) != "# Chapter 1\n\nFirst paragraph." {
		t.Fatalf("first paragraph written incorrectly: %q, %v", got, err)
	}
}

func TestServeEditorRequiresLocalPreview(t *testing.T) {
	t.Run("network binding", func(t *testing.T) {
		err := executeServe(context.Background(), t.TempDir(), serveOptions{Host: "0.0.0.0", Edit: true})
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Fatalf("expected local bind error, got %v", err)
		}
	})
	t.Run("remote book", func(t *testing.T) {
		err := executeServe(context.Background(), "https://github.com/yeasy/mdPress", serveOptions{Host: "127.0.0.1", Edit: true})
		if err == nil || !strings.Contains(err.Error(), "local book directory") {
			t.Fatalf("expected local source error, got %v", err)
		}
	})
}
