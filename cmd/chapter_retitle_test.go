package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/server"
)

func discoverTestBook(t *testing.T, dir string) *config.BookConfig {
	t.Helper()
	cfg, err := config.Discover(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestRetitleChapterChangesSummaryAndHeading(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "02_spec"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "SUMMARY.md"), "# Summary\r\n\r\n* [序言](README.md)\r\n* [2.1 查清代码背后的产品决定](02_spec/2.1_exceptions.md)\r\n  * [Details](02_spec/details.md)\r\n")
	writeTestFile(t, filepath.Join(dir, "README.md"), "# 序言\n\nHello.\n")
	chapter := "---\ntitle: kept\n---\n\n## 2.1 查清代码背后的产品决定 {#decisions}\r\n\r\n正文。\r\n"
	writeTestFile(t, filepath.Join(dir, "02_spec", "2.1_exceptions.md"), chapter)
	writeTestFile(t, filepath.Join(dir, "02_spec", "details.md"), "Details without a heading.\n")
	cfg := discoverTestBook(t, dir)
	if !titlesEditable(cfg) {
		t.Fatal("a SUMMARY.md book should allow title edits")
	}

	if err := retitleChapter(cfg, "02_spec/2.1_exceptions.md", "2.1 查清代码背后的产品决定", " 2.1 先问清楚 [为什么] "); err != nil {
		t.Fatal(err)
	}
	if got, want := readProjectFile(t, dir, "SUMMARY.md"), "# Summary\r\n\r\n* [序言](README.md)\r\n* [2.1 先问清楚 \\[为什么\\]](02_spec/2.1_exceptions.md)\r\n  * [Details](02_spec/details.md)\r\n"; got != want {
		t.Errorf("SUMMARY.md =\n%q\nwant\n%q", got, want)
	}
	if got, want := readProjectFile(t, dir, "02_spec/2.1_exceptions.md"), "---\ntitle: kept\n---\n\n## 2.1 先问清楚 [为什么] {#decisions}\r\n\r\n正文。\r\n"; got != want {
		t.Errorf("chapter =\n%q\nwant\n%q", got, want)
	}

	// A chapter whose heading differs from its entry keeps the heading.
	if err := retitleChapter(cfg, "02_spec/details.md", "Details", "More details"); err != nil {
		t.Fatal(err)
	}
	if got := readProjectFile(t, dir, "02_spec/details.md"); got != "Details without a heading.\n" {
		t.Errorf("a chapter without the title heading changed: %q", got)
	}

	// The page showed a title that is no longer on disk.
	if err := retitleChapter(cfg, "README.md", "Preface", "Foreword"); !errors.Is(err, server.ErrTitleChanged) {
		t.Errorf("stale title: got %v, want ErrTitleChanged", err)
	}
	if got := readProjectFile(t, dir, "README.md"); got != "# 序言\n\nHello.\n" {
		t.Errorf("a stale retitle changed the chapter: %q", got)
	}
	for _, title := range []string{"", "   ", "two\nlines"} {
		if err := retitleChapter(cfg, "README.md", "序言", title); !errors.Is(err, server.ErrTitleUnsupported) {
			t.Errorf("title %q: got %v, want ErrTitleUnsupported", title, err)
		}
	}
	if err := retitleChapter(cfg, "unlisted.md", "Unlisted", "Listed"); !errors.Is(err, server.ErrTitleUnsupported) {
		t.Errorf("unlisted chapter: got %v, want ErrTitleUnsupported", err)
	}
}

func TestRetitleChapterFollowsDiscoveredHeadings(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.md"), "Setext Title\n============\n\nBody.\n")
	writeTestFile(t, filepath.Join(dir, "b.md"), "Just prose.\n")
	cfg := discoverTestBook(t, dir)
	if !titlesEditable(cfg) || cfg.OutlineFile != "" {
		t.Fatalf("expected a discovered book, outline %q", cfg.OutlineFile)
	}
	if err := retitleChapter(cfg, "a.md", "Setext Title", "New Title"); err != nil {
		t.Fatal(err)
	}
	if got := readProjectFile(t, dir, "a.md"); got != "New Title\n============\n\nBody.\n" {
		t.Errorf("a.md = %q", got)
	}
	if err := retitleChapter(cfg, "b.md", "B", "Bee"); !errors.Is(err, server.ErrTitleUnsupported) {
		t.Errorf("a chapter without a heading: got %v, want ErrTitleUnsupported", err)
	}
}

func TestRetitleChapterLeavesBookYAMLTitles(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book:\n  title: Book\nchapters:\n  - title: Intro\n    file: intro.md\n")
	writeTestFile(t, filepath.Join(dir, "intro.md"), "# Intro\n\nBody.\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if titlesEditable(cfg) {
		t.Error("book.yaml titles are not editable in the preview")
	}
	if err := retitleChapter(cfg, "intro.md", "Intro", "Start"); !errors.Is(err, server.ErrTitleUnsupported) {
		t.Errorf("got %v, want ErrTitleUnsupported", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "intro.md")); string(data) != "# Intro\n\nBody.\n" {
		t.Errorf("intro.md changed: %q", data)
	}
}

func TestRetitleLeadingHeading(t *testing.T) {
	for _, tc := range []struct{ name, source, from, want string }{
		{"closing marks", "# Old #\n", "Old", "# New #\n"},
		{"after blank lines", "\n\n## Old\nBody\n", "Old", "\n\n## New\nBody\n"},
		{"byte order mark", "\xef\xbb\xbf# Old\n", "Old", "\xef\xbb\xbf# New\n"},
		{"hash inside the title", "# C#\n", "C#", "# New\n"},
		{"a different first heading", "# Other\n\n# Old\n", "Old", ""},
		{"prose first", "Old\n", "Old", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := retitleLeadingHeading([]byte(tc.source), tc.from, "New")
			if ok != (tc.want != "") || string(got) != tc.want {
				t.Errorf("got %q, %v; want %q", got, ok, tc.want)
			}
		})
	}
}

// The page shows "30_智能" as "30 智能", so that is the title it sends back.
func TestRetitleChapterShownWithoutUnderscore(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "SUMMARY.md"), "# 目录\n\n- [30_智能](a.md)\n")
	writeTestFile(t, filepath.Join(dir, "a.md"), "# 智能\n\n正文。\n")
	cfg := discoverTestBook(t, dir)
	if err := retitleChapter(cfg, "a.md", "30 智能", "30 智能的半衰期"); err != nil {
		t.Fatal(err)
	}
	if got, want := readProjectFile(t, dir, "SUMMARY.md"), "# 目录\n\n- [30 智能的半衰期](a.md)\n"; got != want {
		t.Errorf("SUMMARY.md = %q, want %q", got, want)
	}
}
