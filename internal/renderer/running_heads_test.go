package renderer

import (
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

func renderHeadFixture(t *testing.T, cfg *config.BookConfig) string {
	t.Helper()
	r, err := NewHTMLRenderer(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	html, err := r.Render(&RenderParts{
		CoverHTML: "<p>Cover</p>", TOCHTML: "<p>Contents</p>",
		ChaptersHTML: []ChapterHTML{
			{ID: "intro", Number: "1", Title: "Introduction"},
			{ID: "detail", Depth: 1, Title: "Details"},
			{ID: "more", Depth: 2, Title: "More"},
			{ID: "next", Title: "部署 AI"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return html
}

func TestRunningHeadsFollowChapters(t *testing.T) {
	html := renderHeadFixture(t, newTestConfig())
	for _, want := range []string{
		`id="intro" style="page: mdpress-1"`,
		`id="detail" data-subchapter style="page: mdpress-1"`,
		`id="more" data-subchapter style="page: mdpress-1"`,
		`id="next" style="page: mdpress-2"`,
		`content: "测试图书"`, `content: "1 Introduction"`, `content: "部署 AI"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(html, "@page mdpress-") != 2 || strings.Count(html, "page: mdpress-") != 4 {
		t.Error("only chapters should define named pages, and only chapter content should select them")
	}
}

func TestRunningHeadsRespectConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*config.BookConfig)
	}{
		{"off", func(c *config.BookConfig) { c.Output.Header = false }},
		{"custom", func(c *config.BookConfig) { c.Style.Header.Right = "{title}" }},
		{"small top margin", func(c *config.BookConfig) { c.Output.MarginTop = "0.5cm" }},
		{"narrow body", func(c *config.BookConfig) { c.Output.MarginLeft = "19cm" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := newTestConfig()
			tc.edit(cfg)
			html := renderHeadFixture(t, cfg)
			if strings.Contains(html, "mdpress-1") || !strings.Contains(html, `id="detail" data-subchapter`) {
				t.Error("suppressing running heads must leave subchapter layout intact")
			}
		})
	}
}

func TestRunningHeadsEscapeAndShortenBookTitle(t *testing.T) {
	cfg := newTestConfig()
	cfg.Style.PageSize = "A5"
	cfg.Book.Title = `"</style>` + strings.Repeat("部署 W", 100)
	html := renderHeadFixture(t, cfg)
	if strings.Contains(html, `"</style>`) || strings.Contains(html, "ZgotmplZ") {
		t.Error("titles must be CSS string literals")
	}
	if !strings.Contains(html, "…") || !strings.Contains(html, strings.Repeat("部署 W", 100)) {
		t.Error("shorten only the running head and keep the full title in the document")
	}
}

func TestRunningHeadWordBreaks(t *testing.T) {
	for _, tc := range []struct {
		input, want string
	}{
		{"模型 AI\n部署", "模型 AI 部署"},
		{"计算模型与性能评估", "计算模型与性…"},
		{"Cloud computing", "Cloud…"},
		{"WMWMWMWMWMWM", "WMWMWM…"},
	} {
		if got := headLabel(tc.input, 7); got != tc.want {
			t.Errorf("headLabel(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestRunningHeadDoesNotRepeatBookName(t *testing.T) {
	cfg := newTestConfig()
	cfg.Book.Title = "部署 AI"
	if got := strings.Count(renderHeadFixture(t, cfg), `content: "部署 AI"`); got != 2 {
		t.Errorf("expected one book title per named page, got %d", got)
	}
}

func TestRunningHeadPunctuation(t *testing.T) {
	cfg := newTestConfig()
	cfg.Book.Title = "Book: A Guide"
	html := renderHeadFixture(t, cfg)
	if !strings.Contains(html, `content: "Book: A Guide"`) || strings.Contains(html, "ZgotmplZ") {
		t.Fatal("a colon in a printed title must not be treated as a URL scheme")
	}
}
