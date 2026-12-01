package output

import (
	"regexp"
	"strings"
	"testing"
)

// TestSiteURLsAgreeOnEncoding: a CJK or spaced page name was declared three
// ways — the canonical href percent-encoded by html/template, og:url and the
// sitemap <loc> as raw UTF-8 — so crawlers saw three different URLs for one
// page. All three are now the same RFC 3986 (uppercase-hex) string.
func TestSiteURLsAgreeOnEncoding(t *testing.T) {
	dir := t.TempDir()
	gen := NewSiteGenerator(SiteMeta{Title: "Book", Language: "zh-CN", SiteURL: "https://example.com/docs"})
	gen.AddChapter(SiteChapter{Title: "前言", Filename: "preface.html", Content: "<p>欢迎</p>"})
	gen.AddChapter(SiteChapter{Title: "指南", Filename: "用户 指南/第一章.html", Content: "<p>正文</p>"})
	if err := gen.Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	const want = "https://example.com/docs/%E7%94%A8%E6%88%B7%20%E6%8C%87%E5%8D%97/%E7%AC%AC%E4%B8%80%E7%AB%A0.html"
	page := readSiteFile(t, dir, "用户 指南/第一章.html")
	if !strings.Contains(page, `<link rel="canonical" href="`+want+`">`) {
		t.Errorf("canonical should be %s:\n%s", want, regexp.MustCompile(`<link rel="canonical"[^>]*>`).FindString(page))
	}
	if !strings.Contains(page, `<meta property="og:url" content="`+want+`">`) {
		t.Errorf("og:url should be %s:\n%s", want, regexp.MustCompile(`<meta property="og:url"[^>]*>`).FindString(page))
	}
	sitemap := readSiteFile(t, dir, "sitemap.xml")
	if !strings.Contains(sitemap, "<loc>"+want+"</loc>") {
		t.Errorf("sitemap <loc> should be %s:\n%s", want, sitemap)
	}
	if regexp.MustCompile(`%(?:[0-9][a-f]|[a-f][0-9a-f])`).MatchString(sitemap + canonicalTags(page)) {
		t.Error("percent-encoding must use uppercase hex (RFC 3986 §6.2.2.1)")
	}
}

// canonicalTags returns the canonical link and og:url tags of a page.
func canonicalTags(page string) string {
	return strings.Join(regexp.MustCompile(`<link rel="canonical"[^>]*>|<meta property="og:url"[^>]*>`).FindAllString(page, -1), "\n")
}

func TestEscapeURLPath(t *testing.T) {
	cases := map[string]string{
		"a/b.html":            "a/b.html",
		"user guide/x.html":   "user%20guide/x.html",
		"user%20guide/x.html": "user%20guide/x.html", // not double-encoded
		"数据/索引.html":          "%E6%95%B0%E6%8D%AE/%E7%B4%A2%E5%BC%95.html",
		"a#b?c.html":          "a%23b%3Fc.html",
	}
	for in, want := range cases {
		if got := escapeURLPath(in); got != want {
			t.Errorf("escapeURLPath(%q) = %q, want %q", in, got, want)
		}
	}
}
