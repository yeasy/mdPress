package cmd

import (
	"bytes"
	"context"
	"encoding/base64"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/server"
)

func TestServePreviewBuildCommand(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "Book One.html")
	writeTestFile(t, output, "old")
	req := build.ProjectRequest{
		Source: "-a book", SubDir: "first part", Summary: "book's outline.md",
		Config: build.ConfigFile{Path: "custom config.yaml", Explicit: true},
	}
	command, target := previewBuildCommand(req, output, "abc123")
	if target != filepath.Join(dir, "Book One-2.html") {
		t.Errorf("earlier book would be overwritten: %s", target)
	}
	for _, part := range []string{
		"build --format html --strict",
		"--expect-digest=abc123",
		"--summary " + shellQuote(req.Summary),
		"--config " + shellQuote(req.Config.Path),
		"--subdir " + shellQuote(req.SubDir),
		"--output " + shellQuote(target),
		"-- " + shellQuote(req.Source),
	} {
		if !strings.Contains(command, part) {
			t.Errorf("command %q missing %q", command, part)
		}
	}
}

func TestServeWithoutPlugins(t *testing.T) {
	restoreGlobalFlags(t)
	if err := serveCmd.ParseFlags([]string{"--edit", "--no-plugins"}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	req := build.ProjectRequest{Source: root, Trust: commandTrustFlags()}
	if !req.Trust.NoPlugins {
		t.Fatal("serve did not disable project plugins")
	}
	path := filepath.Join(root, "book.yaml")
	writeTestFile(t, path, "book: {title: Manual}\nchapters: [one.md]\nplugins: [{name: example, path: ./missing-plugin}]\n")
	writeTestFile(t, filepath.Join(root, "one.md"), "# Intro\n\nSaved paragraph.\n")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	review, err := reviewHTMLDownload(t.Context(), cfg, path, req, slog.New(slog.DiscardHandler))
	if err != nil || review.HTML == nil || review.HTML.Render == nil || !strings.Contains(review.HTML.Command, "--no-plugins") {
		t.Fatalf("plugin-free download and command: %+v, %v", review, err)
	}
	if data, err := review.HTML.Render(); err != nil || !bytes.Contains(data, []byte("Saved paragraph.")) {
		t.Fatalf("plugin-free reader copy: %v", err)
	}
	req.Trust.NoPlugins = false
	review, err = reviewHTMLDownload(t.Context(), cfg, path, req, slog.New(slog.DiscardHandler))
	if err != nil || review.HTML == nil || review.HTML.Render != nil || strings.Contains(review.HTML.Command, "--no-plugins") {
		t.Fatalf("ordinary preview must leave plugins to the terminal build: %+v, %v", review, err)
	}
	if err := serveCmd.ParseFlags([]string{"--allow-plugins"}); err != nil {
		t.Fatal(err)
	}
	if err := serveCmd.ValidateFlagGroups(); err == nil || !strings.Contains(err.Error(), "no-plugins") {
		t.Fatalf("conflicting plugin flags accepted: %v", err)
	}
}

func TestServePreviewCommandPinsReviewedAttachments(t *testing.T) {
	dir := t.TempDir()
	path, chapter := filepath.Join(dir, "book.yaml"), filepath.Join(dir, "one.md")
	writeTestFile(t, path, "book: {title: Book, author: Alice}\nchapters: [one.md]\n")
	writeTestFile(t, chapter, "# Intro\n")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	check := func() *server.HTMLDownload {
		t.Helper()
		review, err := reviewHTMLDownload(t.Context(), cfg, path, build.ProjectRequest{Source: dir}, slog.New(slog.DiscardHandler))
		if err != nil || review.HTML == nil {
			t.Fatalf("review: %+v, %v", review, err)
		}
		return review.HTML
	}
	download := check()
	flag := "--expect-digest=" + download.Revision
	if download.Revision == "" || !strings.Contains(download.Command, flag) {
		t.Fatalf("review missing from command: %s", download.Command)
	}
	args := []string{"--format", "html", "--strict", flag, dir}
	if _, err := runDelivery(t, args...); err != nil {
		t.Fatalf("reviewed copy: %v", err)
	}
	before, err := os.ReadFile(download.Output)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "new.pdf"), "new file")
	writeTestFile(t, chapter, "# Intro\n\n[Added](new.pdf)\n")
	if _, err := runDelivery(t, args...); err == nil || !strings.Contains(err.Error(), "since review") {
		t.Fatalf("stale command accepted new attachment: %v", err)
	}
	if after, err := os.ReadFile(download.Output); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("previous export was changed: %v", err)
	}
	cfg.PlantUML.Server = "https://example.invalid"
	if cli := check(); cli.Render != nil || !strings.Contains(cli.Command, "--expect-digest=") {
		t.Fatalf("single-language terminal export lost review: %+v", cli)
	}
	cfg.LangsFile = filepath.Join(dir, "LANGS.md")
	writeTestFile(t, cfg.LangsFile, "* [English](.)\n* [中文](zh/)\n")
	if cli := check(); !cli.Multilingual || cli.Render != nil || strings.Contains(cli.Command, "--expect-digest") {
		t.Fatalf("single-language digest used for all languages: %+v", cli)
	}
}

func TestServeReviewReaderCopy(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "chapter.md")
	writeTestFile(t, filepath.Join(root, "book.yaml"), "book: {title: Manual, author: Alice}\nchapters: [chapter.md]\n")
	writeTestFile(t, file, "# Intro\n\n[Original](original.pdf) and [Citation](source.pdf#page=3 \"mdpress:source\").\n")
	writeTestFile(t, filepath.Join(root, "original.pdf"), "include file")
	writeTestFile(t, filepath.Join(root, "source.pdf"), "source only")
	writeTestFile(t, filepath.Join(root, "Manual.html"), "existing")
	path := filepath.Join(root, "book.yaml")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	req := build.ProjectRequest{Source: root}
	review, err := reviewHTMLDownload(t.Context(), cfg, path, req, slog.New(slog.DiscardHandler))
	if err != nil || review.HTML == nil || review.HTML.Render == nil {
		t.Fatalf("review: %+v, %v", review, err)
	}
	html := review.HTML
	if strings.Join(html.Attachments, ",") != "original.pdf" || strings.Join(html.Sources, ",") != "source.pdf" || html.Revision == "" {
		t.Fatalf("wrong download plan: %+v", html)
	}
	rendered, err := html.Render()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), base64.StdEncoding.EncodeToString([]byte("include file"))) ||
		strings.Contains(string(rendered), base64.StdEncoding.EncodeToString([]byte("source only"))) ||
		strings.Contains(string(rendered), "source.pdf") {
		t.Error("downloaded originals differed from review")
	}
	if before, err := os.ReadFile(filepath.Join(root, "Manual.html")); err != nil || string(before) != "existing" {
		t.Fatalf("previous export was changed: %v", err)
	}
	if _, err := os.Stat(html.Output); !os.IsNotExist(err) {
		t.Fatalf("preview wrote CLI output: %v", err)
	}
	writeTestFile(t, file, "# Intro\n\n[Broken](absent.md)\n")
	next, err := reviewHTMLDownload(t.Context(), cfg, path, req, slog.New(slog.DiscardHandler))
	if err != nil || next.HTML != nil || len(next.Issues) == 0 {
		t.Fatalf("broken manuscript offered for download: %+v, %v", next, err)
	}
}

func TestServeDownloadBrowser(t *testing.T) {
	restoreGlobalFlags(t)
	root, downloads := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(root, "book.yaml"), "book: {title: Manual, author: Alice, language: zh-CN}\nchapters: [one.md,two.md]\n")
	writeTestFile(t, filepath.Join(root, "one.md"), "# 第一章\n\nOriginal.\n")
	writeTestFile(t, filepath.Join(root, "two.md"), "# 第二章\n\nSecond chapter.\n")
	address := startBrowserPreview(t, root, true)
	ctx, cancel := context.WithTimeout(newServeBrowser(t), 40*time.Second)
	defer cancel()
	if _, err := chromedp.Call(ctx, browser.SetDownloadBehavior, browser.SetDownloadBehaviorParams{Behavior: browser.SetDownloadBehaviorBehaviorAllow, DownloadPath: downloads}); err != nil {
		t.Fatal(err)
	}
	click := func(s string) chromedp.Action[chromedp.Void] { return chromedp.Click(chromedp.CSS(s)) }
	check := func(actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		for i, action := range actions {
			if err := chromedp.Do(ctx, action); err != nil {
				state, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector('#mdpress-publish-check-dialog')?.innerText || document.body.innerText.slice(0,160)`))
				t.Fatalf("step %d: %v; %s", i, err, state)
			}
		}
	}
	check(chromedp.EmulateViewport(1280, 800), chromedp.Navigate(address),
		click(".header-more-btn"), click("#mdpress-publish-check-trigger"),
		chromedp.Poll[chromedp.Void](`document.querySelector('.publish-check-download')?.innerText === '下载单文件网页'`),
		chromedp.Evaluate[chromedp.Void](`if (!document.querySelector('.publish-check-export code').textContent.includes('build --format html --strict')) throw Error('missing command')`))
	// Change source after approval, before any rebuilt preview can be relied on.
	writeTestFile(t, filepath.Join(root, "one.md"), "# 第一章\n\nLatest saved text.\n")
	check(click(".publish-check-download"),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-publish-check-feedback').textContent.includes('书稿有变化')`),
		click(".publish-check-rerun"),
		chromedp.Poll[chromedp.Void](`!document.querySelector('.publish-check-download').hidden`),
		chromedp.EmulateViewport(320, 640),
		chromedp.Evaluate[chromedp.Void](`document.documentElement.dataset.theme='dark'; document.querySelector('.publish-check-export details:last-child').open=true;`),
		chromedp.Evaluate[chromedp.Void](`if ([...document.querySelectorAll('#mdpress-publish-check-dialog, .publish-check-results')].some(e => e.scrollWidth > e.clientWidth+1)) throw Error('overflow')`),
		click(".publish-check-download"),
		chromedp.Poll[chromedp.Void](`document.querySelector('#mdpress-publish-check-feedback').dataset.state === 'done'`))
	path := filepath.Join(downloads, "Manual.html")
	if !waitForFile(t, path, 10*time.Second) {
		t.Fatal("no download")
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "Latest saved text.") || !strings.Contains(string(data), "Second chapter.") ||
		strings.Contains(string(data), "data-mdpress-inline=") || strings.Contains(string(data), "/__mdpress_") {
		t.Fatalf("expected a reader copy of both saved chapters, %d bytes: %v", len(data), err)
	}
	fileURL := &url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/")}
	check(chromedp.Navigate(fileURL.String()),
		chromedp.Poll[chromedp.Void](`document.body.textContent.includes('Latest saved text.') && !document.querySelector('#mdpress-publish-check-trigger')`))
}
