package build

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/internal/pdf"
)

// buildLanguages builds a project of the given languages, each a map of
// Markdown files, and returns the output root.
func buildLanguages(t *testing.T, siteURL string, formats []string, languages ...[3]any) string {
	t.Helper()
	root := t.TempDir()
	list := "# Languages\n\n"
	for _, language := range languages {
		dir, name, files := language[0].(string), language[1].(string), language[2].([][2]string)
		list += "* [" + name + "](" + dir + "/)\n"
		config := "book:\n  title: \"" + name + " Book\"\n"
		if siteURL != "" {
			config += "output:\n  site_url: " + siteURL + "/" + dir + "\n"
		}
		config += "chapters:\n"
		for _, file := range files {
			title, _, _ := strings.Cut(strings.TrimPrefix(file[1], "# "), "\n")
			config += "  - title: \"" + title + "\"\n    file: " + file[0] + "\n"
			path := filepath.Join(root, dir, filepath.FromSlash(file[0]))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, path, file[1])
		}
		writeTestFile(t, filepath.Join(root, dir, "book.yaml"), config)
	}
	writeTestFile(t, filepath.Join(root, "LANGS.md"), list)
	langs, err := i18n.ParseLangsFile(filepath.Join(root, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "_book")
	if err := buildMultilingualTree(context.Background(), root, localResources(), langs, "", formats, out, slog.New(slog.DiscardHandler), nil); err != nil {
		t.Fatalf("build: %v", err)
	}
	return out
}

func section(title, filler string) string {
	return "## " + title + "\n\n" + strings.Repeat(filler+"\n\n", 14)
}

var (
	englishBook = [3]any{"en", "English", [][2]string{
		{"README.md", "# Intro\n\nHello.\n"},
		{"guide/README.md", "# Guide\n\nStart.\n"},
		{"guide/setup.md", "# Setup\n\n" + section("First step", "Words.") + section("Second step", "Words.") + section("Third step", "Words.")},
	}}
	chineseBook = [3]any{"zh", "中文", [][2]string{
		{"README.md", "# 简介\n\n你好。\n"},
		{"guide/README.md", "# 指南\n\n开始。\n"},
		{"guide/setup.md", "# 安装\n\n" + section("第一步", "比英文更长的一段正文。") + section("第二步", "正文。") + section("第三步", "正文。")},
		{"guide/extra.md", "# 补充\n\n只有中文。\n"},
		{"notes/extra.md", "# 附注\n\n只有中文。\n"},
	}}
)

func languageHref(t *testing.T, page, class string) string {
	t.Helper()
	body, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`class="` + class + `"[^>]*? ?href="([^"]*)"|<nav class="` + class + `"[^>]*>.*?<a href="([^"]*)"`).FindSubmatch(body)
	if m == nil {
		t.Fatalf("%s has no %s", page, class)
	}
	href := string(m[1]) + string(m[2])
	if _, err := os.Stat(filepath.Join(filepath.Dir(page), filepath.FromSlash(href))); err != nil {
		t.Errorf("%s: %s does not resolve: %v", page, href, err)
	}
	return href
}

// The switch opens the same page in the other language, else the opening page
// of its chapter, else the home page. A site links to a site and a single-file
// HTML to a single-file HTML, though both exist.
func TestLanguageSwitchOpensTheSamePage(t *testing.T) {
	out := buildLanguages(t, "", []string{"site", "html"}, englishBook, chineseBook)
	for _, tt := range []struct{ page, class, want string }{
		{"zh/index.html", "header-language", "../en/index.html"},
		{"zh/guide/setup.html", "header-language", "../../en/guide/setup.html"},
		{"en/guide/setup.html", "header-language", "../../zh/guide/setup.html"},
		{"zh/guide/setup.html", "header-languages", "../../en/guide/setup.html"},
		{"zh/guide/extra.html", "header-language", "../../en/guide/index.html"},
		{"zh/notes/extra.html", "header-language", "../../en/index.html"},
		{"zh/中文-Book.html", "toolbar-btn toolbar-language", "../en/English-Book.html"},
		{"zh/404.html", "notfound-language", "../en/index.html"},
	} {
		if got := languageHref(t, filepath.Join(out, filepath.FromSlash(tt.page)), tt.class); got != tt.want {
			t.Errorf("%s: %s leads to %q, want %q", tt.page, tt.class, got, tt.want)
		}
	}
	page, err := os.ReadFile(filepath.Join(out, "zh", "guide", "setup.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`title="English" aria-label="English">EN</a>`, `aria-label="语言"><a href="../../en/guide/setup.html"`, `<span lang="zh-CN" aria-current="true">中文</span>`} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page lacks %s", want)
		}
	}
	if strings.Contains(string(page), "mdpress-language-link") || strings.Contains(string(page), `hreflang="en-US" href`) {
		t.Error("a slot was left behind, or alternates were declared without site_url")
	}
}

func TestLanguageAlternates(t *testing.T) {
	out := buildLanguages(t, "https://example.com/book", []string{"site"}, englishBook, chineseBook)
	for _, tt := range []struct {
		page         string
		want, forbid []string
	}{
		{"zh/guide/setup.html", []string{
			`hreflang="en-US" href="https://example.com/book/en/guide/setup.html"`,
			`hreflang="zh-CN" href="https://example.com/book/zh/guide/setup.html"`,
		}, []string{"x-default"}},
		{"en/index.html", []string{
			`hreflang="en-US" href="https://example.com/book/en/"`, `hreflang="zh-CN" href="https://example.com/book/zh/"`,
			`hreflang="x-default" href="https://example.com/book/"`,
		}, nil},
		{"index.html", []string{`hreflang="x-default" href="https://example.com/book/"`, `hreflang="zh-CN" href="https://example.com/book/zh/"`}, nil},
		{"zh/guide/extra.html", nil, []string{`rel="alternate"`}},
	} {
		body, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(tt.page)))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range tt.want {
			if !strings.Contains(string(body), want) {
				t.Errorf("%s lacks %s", tt.page, want)
			}
		}
		for _, forbid := range tt.forbid {
			if strings.Contains(string(body), forbid) {
				t.Errorf("%s should not contain %s", tt.page, forbid)
			}
		}
	}
}

func TestLanguageShortName(t *testing.T) {
	link := func(language string) languageLink {
		return languageLink{languageBuildSummary: languageBuildSummary{Name: "Name", Language: language}, href: language}
	}
	for _, tt := range []struct{ language, other, want string }{
		{"zh-CN", "en-US", "中"}, {"en-US", "zh-CN", "EN"}, {"ja-JP", "en", "日"}, {"ko", "en", "한"}, {"fr-FR", "en", "FR"},
		{"zh-CN", "zh-TW", "简"}, {"zh-TW", "zh-CN", "繁"}, {"zh-Hant", "zh-Hans", "繁"}, {"", "en", "Name"},
	} {
		if got := languageShortName(link(tt.language), []languageLink{link(tt.language), link(tt.other)}); got != tt.want {
			t.Errorf("%s beside %s = %q, want %q", tt.language, tt.other, got, tt.want)
		}
	}
}

func TestLanguageSwitchInTheBrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("browser test skipped in short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chrome/Chromium unavailable: %v", err)
	}
	out := buildLanguages(t, "", []string{"site", "html"}, englishBook, chineseBook)
	french := [3]any{"fr", "Français", [][2]string{{"README.md", "# Intro\n\nBonjour.\n"}}}
	three := buildLanguages(t, "", []string{"site"}, englishBook, chineseBook, french)
	browser, closeBrowser := chromedp.NewContext(t.Context())
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(browser, 60*time.Second)
	defer cancel()
	if err := chromedp.Do(ctx); err != nil {
		t.Skipf("Chrome/Chromium failed to start: %v", err)
	}
	server := httptest.NewServer(http.FileServer(http.Dir(out)))
	defer server.Close()
	many := httptest.NewServer(http.FileServer(http.Dir(three)))
	defer many.Close()

	speak := func(languages string) chromedp.Action[chromedp.Void] {
		return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			_, err := cdp.Call(ctx, target, emulation.SetUserAgentOverride, emulation.SetUserAgentOverrideParams{UserAgent: "test", AcceptLanguage: languages})
			return err
		})
	}
	// A redirect replaces the page a poll runs in, so ask again from outside.
	opened := func(path string) chromedp.Action[chromedp.Void] {
		return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			deadline := time.Now().Add(5 * time.Second)
			for {
				ready, err := chromedp.Evaluate[bool](`document.readyState === 'complete' && location.pathname === '`+path+`'`)(ctx, target)
				if err == nil && ready {
					return nil
				}
				if time.Now().After(deadline) {
					return fmt.Errorf("%s did not open: %v", path, err)
				}
				time.Sleep(25 * time.Millisecond)
			}
		})
	}
	run := func(step string, actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, actions...); err != nil {
			var where string
			where, _ = chromedp.Run(ctx, chromedp.Evaluate[string](`location.href + ' ' + scrollY`))
			t.Fatalf("%s: %v (at %s)", step, err, where)
		}
	}
	shown := func(selector string) string {
		return `(document.querySelector('` + selector + `')?.getClientRects().length > 0)`
	}

	run("first visit in a Chinese browser", chromedp.EmulateViewport(1200, 800), speak("zh-TW,en"), chromedp.Navigate(server.URL+"/"), opened("/zh/"))
	run("first visit in a German browser", speak("de"), chromedp.Navigate(server.URL+"/"), opened("/en/"))
	run("the list of outputs", chromedp.Navigate(server.URL+"/?list#languages"),
		chromedp.Sleep(200*time.Millisecond), opened("/"))

	// Reproduce the automatic scroll adjustment after a translated page
	// lays out its text but before load. A change in scrollY alone does not
	// indicate reader input.
	target := filepath.Join(out, "zh", "guide", "setup.html")
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	adjusted := strings.Replace(string(data), "</body>", `<script>
    document.addEventListener("DOMContentLoaded", function () {
      if (scrollY > 100) window.scrollTo({top: 0, behavior: "instant"});
    });
    </script></body>`, 1)
	if err := os.WriteFile(target, []byte(adjusted), 0600); err != nil {
		t.Fatal(err)
	}
	// Reach the page without loading it, then switch from its second section.
	run("switch keeps the page and the section",
		chromedp.Navigate(server.URL+"/en/index.html"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('.sidebar-nav a[data-file="guide/setup.html"]').click()`),
		// The rest of a chapter just opened is laid out a frame later. A script
		// that scrolls before that is stopped short of the section.
		chromedp.Poll[chromedp.Void](`location.pathname === '/en/guide/setup.html' && !!document.querySelector('#second-step') && !document.querySelector('.page-rest')`),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#second-step').scrollIntoView({behavior: 'instant'})`),
		chromedp.Click(chromedp.CSS(".header-language")),
		opened("/zh/guide/setup.html"),
		chromedp.Poll[chromedp.Void](`(() => {
			const top = document.querySelectorAll('.content h2')[1].getBoundingClientRect().top;
			return scrollY > 100 && top > 0 && top < 200;
		})()`, chromedp.WithPollingTimeout(5*time.Second)))
	run("the choice outlasts the browser's language", chromedp.Navigate(server.URL+"/"), opened("/zh/"))
	run("a shared link stays in its language", chromedp.Navigate(server.URL+"/en/guide/setup.html"), opened("/en/guide/setup.html"))

	for _, tt := range []struct {
		name, url  string
		width      int64
		link, menu bool
	}{
		{"two languages, wide", server.URL + "/zh/guide/setup.html", 1200, true, false},
		{"two languages, phone", server.URL + "/zh/guide/setup.html", 320, false, true},
		{"three languages, wide", many.URL + "/zh/guide/setup.html", 1200, false, true},
	} {
		run(tt.name, chromedp.EmulateViewport(tt.width, 800), chromedp.Navigate(tt.url),
			chromedp.Evaluate[chromedp.Void](`document.querySelector('.header-more-btn').click()`))
		type probe struct{ Link, Menu, Fits bool }
		got, err := chromedp.Run(ctx, chromedp.Evaluate[probe](`({Link: `+shown(".header-language")+`, Menu: `+shown(".header-languages")+`,
			Fits: document.documentElement.scrollWidth <= innerWidth})`))
		if err != nil || got.Link != tt.link || got.Menu != tt.menu || !got.Fits {
			t.Errorf("%s: %+v, %v; want link %v, menu %v and no overflow", tt.name, got, err, tt.link, tt.menu)
		}
	}
	run("single-file HTML on a phone", chromedp.Navigate(server.URL+"/zh/中文-Book.html"),
		chromedp.Poll[chromedp.Void](shown(".toolbar-language")+` && document.documentElement.scrollWidth <= innerWidth`, chromedp.WithPollingTimeout(3*time.Second)))
}

// The languages of a project can share images kept beside LANGS.md, in a whole
// build and on their own, while anything above that stays out of reach.
func TestLanguagesShareImages(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "book")
	for _, dir := range []string{"book/images", "book/en/guide", "book/drafts"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const picture = `<svg xmlns="http://www.w3.org/2000/svg"/>`
	writeTestFile(t, filepath.Join(project, "images", "court.svg"), picture)
	writeTestFile(t, filepath.Join(root, "private.svg"), picture+"<!-- private -->")
	writeTestFile(t, filepath.Join(project, "LANGS.md"), "* [English](en/)\n")
	writeTestFile(t, filepath.Join(project, "en", "book.yaml"), "book:\n  title: Book\nchapters:\n  - title: Guide\n    file: guide/setup.md\n")
	writeTestFile(t, filepath.Join(project, "en", "guide", "setup.md"), "# Guide\n\n![Court](../../images/court.svg)\n\n![Private](../../../private.svg)\n")

	cfg, err := config.Discover(t.Context(), filepath.Join(project, "en"))
	if err != nil {
		t.Fatal(err)
	}
	if got := imageRoot(cfg); got != project {
		t.Fatalf("image root of a listed language = %q, want %q", got, project)
	}
	out := filepath.Join(root, "site")
	if err := executeBuildForConfig(t.Context(), cfg, localResources(), []string{"site"}, out, out, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(out, "guide", "setup.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `src="../assets/img-`) || !strings.Contains(string(page), `private.svg"`) {
		t.Errorf("the shared image should be published and the one outside left alone: %s", regexp.MustCompile(`<img[^>]*>`).FindAll(page, -1))
	}

	writeTestFile(t, filepath.Join(project, "drafts", "book.yaml"), "book:\n  title: Draft\nchapters:\n  - title: A\n    file: a.md\n")
	writeTestFile(t, filepath.Join(project, "drafts", "a.md"), "# A\n")
	draft, err := config.Discover(t.Context(), filepath.Join(project, "drafts"))
	if err != nil {
		t.Fatal(err)
	}
	if got := imageRoot(draft); got != draft.BaseDir() {
		t.Errorf("image root of an unlisted folder = %q, want its own folder", got)
	}
}

func executeMultilingualBuildQuietly(t *testing.T, cfg *config.BookConfig, formats []string) error {
	t.Helper()
	langs, langErr, err := projectLanguages(cfg)
	if langErr != nil {
		t.Fatal(langErr)
	}
	if err != nil {
		return err
	}
	return executeMultilingualBuild(t.Context(), cfg.BaseDir(), localResources(), langs, cfg.Output.DefaultLanguage, formats, "", nil, slog.New(slog.DiscardHandler))
}

// A host's overlay reaches every language, with each one's own address, and
// the root site.json lists the languages.
func TestMultilingualOverlayAndSiteInfo(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("LANGS.md", "* [English](en/)\n* [中文](zh/)\n")
	write("book.json", `{"title": "Court", "author": "Ada"}`)
	write("zh/book.json", `{"author": "林"}`)
	for lang, title := range map[string]string{"en": "Court", "zh": "球场"} {
		write(lang+"/README.md", "# "+title+"\n\nText.\n")
		write(lang+"/SUMMARY.md", "* ["+title+"](README.md)\n")
	}
	write("hosting.yaml", "output:\n  site_url: https://example.com/court/\n  menu_html: <a href=\"/books/\">Books</a>\n"+
		"languages:\n  zh:\n    output:\n      menu_html: <a href=\"/zh/books/\">书架</a>\n")
	overlay, err := config.LoadOverlay(filepath.Join(dir, "hosting.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	langs, err := i18n.ParseLangsFile(filepath.Join(dir, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := executeMultilingualBuild(t.Context(), dir, localResources(), langs, "", []string{"site"}, out, overlay, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for lang, shelf := range map[string]string{"en": `<a href="/books/">Books</a>`, "zh": `<a href="/zh/books/">书架</a>`} {
		page := read(lang + "/index.html")
		if !strings.Contains(page, shelf) || !strings.Contains(page, `<link rel="canonical" href="https://example.com/court/`+lang+`/">`) {
			t.Errorf("%s: the overlay was not applied", lang)
		}
		author := map[string]string{"en": "Ada", "zh": "林"}[lang]
		if !strings.Contains(page, `<meta name="author" content="`+author+`">`) {
			t.Errorf("%s: want author %s", lang, author)
		}
	}
	home := read("index.html")
	for _, want := range []string{"<title>Court · 球场</title>", `<p><a href="en/index.html">Court</a></p>`, `<p><a href="zh/index.html">球场</a></p>`} {
		if !strings.Contains(home, want) {
			t.Errorf("landing page lacks %s", want)
		}
	}
	for name, want := range map[string]string{"site.json": "en/ zh/", "en/site.json": "./ ../zh/", "zh/site.json": "../en/ ./"} {
		var info output.SiteInfo
		if err := json.Unmarshal([]byte(read(name)), &info); err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, language := range info.Languages {
			paths = append(paths, language.Path)
			if dir := strings.Trim(language.Path, "./"); dir != "" && language.URL != "https://example.com/court/"+dir+"/" {
				t.Errorf("%s: %s is at %q", name, language.Path, language.URL)
			}
		}
		if got := strings.Join(paths, " "); got != want || (len(info.Pages) == 0) != (name == "site.json") {
			t.Errorf("%s: languages %q, %d pages", name, got, len(info.Pages))
		}
	}
}

// A book gains a language without moving: it stays beside LANGS.md, at its
// own address, with the other language in a folder below.
func TestLanguageBesideLangsFile(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"LANGS.md":          "* [English](en/)\n* [中文](.)\n",
		"README.md":         "# 简介\n\n你好。\n",
		"guide/setup.md":    "# 安装\n\n正文。\n",
		"en/README.md":      "# Intro\n\nHello.\n",
		"en/guide/setup.md": "# Setup\n\nWords.\n",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, file, content)
	}
	out := filepath.Join(root, "_book")
	logger := slog.New(slog.DiscardHandler)
	cfg, err := config.Discover(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if files := config.FlattenChapters(cfg.Chapters); len(files) != 2 {
		t.Fatalf("the book beside LANGS.md should have its own two chapters, got %v", files)
	}
	if NeedsLanguageFolder(cfg) {
		t.Error("the book beside LANGS.md can be checked and edited itself")
	}
	check := func() {
		t.Helper()
		for page, want := range map[string]string{
			"index.html":          "en/index.html",
			"guide/setup.html":    "../en/guide/setup.html",
			"en/index.html":       "../index.html",
			"en/guide/setup.html": "../../guide/setup.html",
		} {
			if got := languageHref(t, filepath.Join(out, filepath.FromSlash(page)), "header-language"); got != want {
				t.Errorf("%s leads to %q, want %q", page, got, want)
			}
		}
		index, err := os.ReadFile(filepath.Join(out, "search-index.json"))
		if err != nil || strings.Contains(string(index), "Hello") {
			t.Errorf("the search of one language should not find the other: %v", err)
		}
	}
	if err := executeMultilingualBuildQuietly(t, cfg, []string{"site"}); err != nil {
		t.Fatal(err)
	}
	check()

	// A second site build keeps an export saved in another language's folder.
	export := filepath.Join(out, "en", "Manual.pdf")
	writeTestFile(t, export, "%PDF-")
	if err := executeMultilingualBuildQuietly(t, cfg, []string{"site"}); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err := os.Stat(export); err != nil {
		t.Errorf("the export should survive: %v", err)
	}

	// The preview edits the book beside LANGS.md.
	preview := filepath.Join(t.TempDir(), "preview")
	built, err := BuildPreview(t.Context(), cfg, Resources{Trust: LocalTrust()}, preview, logger, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(built.EditablePages) != 2 || built.EditablePages["guide/setup.html"] == "" {
		t.Errorf("editable pages = %v", built.EditablePages)
	}
	out = preview
	check()
}
