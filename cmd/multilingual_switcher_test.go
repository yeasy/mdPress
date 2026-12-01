package cmd

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/pdf"
)

// switcherLinkPattern captures the href of the switcher's link to a language.
func switcherLink(t *testing.T, page, language string) string {
	t.Helper()
	body, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`<nav class="mdpress-lang-switcher".*?<a href="([^"]*)">` + regexp.QuoteMeta(language) + `</a>`).FindSubmatch(body)
	if m == nil {
		t.Fatalf("%s has no switcher link to %s", page, language)
	}
	return string(m[1])
}

// TestLanguageSwitcherStaysWithinTheOutputKind builds a two-language project
// as both a site and a single-file HTML into the same output root. The zh
// site's switcher used to link to the English single-file HTML
// (../en/<Book>.html), throwing the reader out of the site, because the
// single-file HTML was preferred everywhere once it existed.
func TestLanguageSwitcherStaysWithinTheOutputKind(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "LANGS.md"), "# Languages\n\n* [English](en/)\n* [中文](zh/)\n")
	for _, lang := range []struct{ dir, title string }{{"en", "English Book"}, {"zh", "Chinese Book"}} {
		if err := os.MkdirAll(filepath.Join(root, lang.dir, "guide"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(root, lang.dir, "book.yaml"),
			"book:\n  title: \""+lang.title+"\"\nchapters:\n  - title: Intro\n    file: README.md\n  - title: Guide\n    file: guide/setup.md\n")
		writeTestFile(t, filepath.Join(root, lang.dir, "README.md"), "# Intro\n\nHello.\n")
		writeTestFile(t, filepath.Join(root, lang.dir, "guide", "setup.md"), "# Guide\n\nSetup.\n")
	}
	langs, err := i18n.ParseLangsFile(filepath.Join(root, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}

	quiet = true
	out := filepath.Join(root, "_book")
	if err := buildMultilingualTree(context.Background(), root, langs, []string{"site", "html"}, out, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatalf("build: %v", err)
	}

	if got := switcherLink(t, filepath.Join(out, "zh", "index.html"), "English"); got != "../en/index.html" {
		t.Errorf("zh site index links English to %q, want the English site ../en/index.html", got)
	}
	if got := switcherLink(t, filepath.Join(out, "zh", "guide", "setup.html"), "English"); got != "../../en/index.html" {
		t.Errorf("nested zh site page links English to %q, want ../../en/index.html", got)
	}
	if got := switcherLink(t, filepath.Join(out, "zh", "Chinese-Book.html"), "English"); got != "../en/English-Book.html" {
		t.Errorf("zh single-file HTML links English to %q, want the English single-file HTML", got)
	}

	t.Run("narrow screens", func(t *testing.T) {
		if testing.Short() {
			t.Skip("browser test skipped in short mode")
		}
		if err := pdf.CheckChromiumAvailable(); err != nil {
			t.Skipf("Chrome/Chromium unavailable: %v", err)
		}
		browser, closeBrowser := chromedp.NewContext(t.Context())
		defer closeBrowser()
		ctx, cancel := context.WithTimeout(browser, 30*time.Second)
		defer cancel()
		if err := chromedp.Do(ctx); err != nil {
			t.Skipf("Chrome/Chromium failed to start: %v", err)
		}
		server := httptest.NewServer(http.FileServer(http.Dir(out)))
		defer server.Close()
		for _, path := range []string{"/zh/guide/setup.html", "/zh/Chinese-Book.html"} {
			type layoutProbe struct {
				Document int  `json:"document"`
				Prose    int  `json:"prose"`
				Banner   bool `json:"banner"`
			}
			if err := chromedp.Do(ctx, chromedp.EmulateViewport(320, 800), chromedp.Navigate(server.URL+path)); err != nil {
				t.Fatalf("load %s: %v", path, err)
			}
			layout, err := chromedp.Run(ctx, chromedp.Evaluate[layoutProbe](`(() => ({
					document: document.documentElement.scrollWidth,
					prose: document.querySelector('#main-content').clientWidth,
					banner: !!document.querySelector('#main-content > .mdpress-lang-switcher')
				}))()`))
			if err != nil {
				t.Fatalf("inspect %s: %v", path, err)
			}
			if layout.Document != 320 || layout.Prose < 280 || !layout.Banner {
				t.Errorf("%s at 320px: layout %+v; want no overflow, readable prose, and switcher inside main", path, layout)
			}
		}
	})
}
