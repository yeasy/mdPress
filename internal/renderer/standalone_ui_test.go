package renderer

import (
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/i18n"
)

func renderStandaloneLang(t *testing.T, lang string) string {
	t.Helper()
	cfg := newTestConfig()
	cfg.Book.Language = lang
	r, err := NewStandaloneHTMLRenderer(cfg, newTestTheme(t))
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Render(&RenderParts{ChaptersHTML: []ChapterHTML{
		{Title: "A", ID: "a", Content: "<p>a</p>"},
		{Title: "B", ID: "b", Content: "<p>b</p>"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestStandaloneUIIsLocalized: the single-file HTML's interface was English
// whatever the book's language.
func TestStandaloneUIIsLocalized(t *testing.T) {
	zh := renderStandaloneLang(t, "zh-CN")
	for _, want := range []string{"下一章 →", "← 上一章", "本页目录", `placeholder="搜索文档…（按 ESC 关闭）"`, `aria-label="回到顶部"`, `results: "%d 个结果"`} {
		if !strings.Contains(zh, want) {
			t.Errorf("Chinese book is missing %q", want)
		}
	}
	for _, english := range []string{"Next chapter →", "On this page", "Search documents...", "No results found", "' results'", "'Copy code'"} {
		if strings.Contains(zh, english) {
			t.Errorf("Chinese book still shows English UI %q", english)
		}
	}
	en := renderStandaloneLang(t, "en-US")
	if !strings.Contains(en, "Next chapter →") || !strings.Contains(en, "On this page") {
		t.Error("English book should keep the English labels")
	}
	if got := i18n.UIFor("pt-BR"); got.Search != "Search" {
		t.Error("an untranslated language falls back to English")
	}
}

// TestStandaloneHasSkipLink: keyboard and screen-reader users had to tab
// through the toolbar and the whole sidebar to reach the text.
func TestStandaloneHasSkipLink(t *testing.T) {
	out := renderStandaloneLang(t, "en")
	_, body, found := strings.Cut(out, "<body>")
	if !found {
		t.Fatal("no <body>")
	}
	first := strings.TrimSpace(body)
	if !strings.HasPrefix(first, `<a href="#main-content" class="skip-link">Skip to content</a>`) {
		t.Errorf("the skip link must be the first focusable element:\n%.200s", first)
	}
	if !strings.Contains(out, `<main id="main-content" tabindex="-1">`) {
		t.Error("the skip link target must be focusable")
	}
	if !strings.Contains(out, ".skip-link:focus") {
		t.Error("the skip link needs its reveal-on-focus style")
	}
}
