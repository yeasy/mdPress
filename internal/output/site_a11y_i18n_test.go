package output

import (
	"strings"
	"testing"
)

// TestSiteA11yLabelsAreLocalizedAndRoled: the sidebar's section toggles were
// labeled "Toggle section" in every language, the theme switcher's English
// aria-label sat on a role-less <div> (which assistive technology ignores),
// and nothing told a screen reader which sidebar link was the current page.
func TestSiteA11yLabelsAreLocalizedAndRoled(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "书", Language: "zh-CN"})
	gen.AddChapter(SiteChapter{Title: "第一章", Filename: "ch1.html", Content: "<p>一</p>",
		Children: []SiteChapter{{Title: "第一节", Filename: "ch1/s1.html", Content: "<p>节</p>"}}})
	gen.AddChapter(SiteChapter{Title: "第二章", Filename: "ch2.html", Content: "<p>二</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	page := readSiteFile(t, dir, "ch2.html")

	if strings.Contains(page, "Toggle section") || strings.Contains(page, "Theme switcher") {
		t.Error("a Chinese site must not carry English aria-labels")
	}
	if !strings.Contains(page, `aria-label="展开或折叠此章节"`) {
		t.Error("section toggles should be labeled in the book's language")
	}
	if !strings.Contains(page, `<div class="theme-toggle" role="group" aria-label="主题">`) {
		t.Error("the theme switcher needs a role for its label to be announced")
	}
	// The menu holds how the page looks, a line, then what to do with it.
	at := 0
	for _, item := range []string{`id="mdpress-more-menu"`, `class="theme-toggle"`, `class="spacing-toggle"`, `id="mdpress-pages"`, `id="mdpress-line-numbers"`, `id="mdpress-focus"`, `<hr>`, `id="mdpress-print"`} {
		next := strings.Index(page[at:], item)
		if next < 0 {
			t.Fatalf("%s is missing from the menu, or out of its place", item)
		}
		at += next
	}
	if !strings.Contains(page, `data-file="ch2.html" data-group-link="false" aria-current="page">第二章</a>`) {
		t.Error("the current page's sidebar link should carry aria-current=page")
	}
	if strings.Count(page, `aria-current="page"`) != 1 {
		t.Errorf("exactly one link is the current page, got %d", strings.Count(page, `aria-current="page"`))
	}

	// Client-side navigation moves aria-current with the page.
	bundle := readSiteBundle(t, dir, "ch2.html")
	if !strings.Contains(bundle, `link.setAttribute('aria-current', 'page')`) {
		t.Error("the site script must move aria-current on client-side navigation")
	}
}
