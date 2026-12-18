package build

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/toc"
)

// labels lists what each heading shows before its title: a chapter ordinal
// as "#3", a section number as written.
func labels(numbers []headingNumber) []string {
	out := make([]string, len(numbers))
	for i, number := range numbers {
		switch {
		case number.Chapter > 0:
			out[i] = "#" + strconv.Itoa(number.Chapter)
		default:
			out[i] = number.Label
		}
	}
	return out
}

func checkLabels(t *testing.T, headings []toc.HeadingInfo, opts numberingOptions, want []string) []headingNumber {
	t.Helper()
	numbers := numberBookHeadings(headings, opts)
	got := labels(numbers)
	for i := range headings {
		if got[i] != want[i] {
			t.Errorf("%q is numbered %q, want %q", headings[i].Text, got[i], want[i])
		}
	}
	return numbers
}

func bookOptions() numberingOptions {
	return numberingOptions{Chapters: true, Sections: config.SectionNumbersAuto, Outline: true, Depth: 3}
}

// A book written without numbers is numbered: chapters, the chapters nested
// under them, and the headings inside, down to the configured depth. Front
// and back matter stand outside the count, and so does everything in them.
// A chapter's closing summary is listed bare, as a heading or a page.
func TestNumberBookHeadingsNumbersAnUnnumberedBook(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "My Book", Chapter: true, SourceFile: "README.md"},
		{Level: 2, Text: "About", Subheading: true},
		{Level: 1, Text: "前言", Chapter: true},
		{Level: 2, Text: "致读者", Subheading: true},
		{Level: 1, Text: "Getting started", Chapter: true},
		{Level: 2, Text: "Background", Subheading: true},
		{Level: 3, Text: "Details", Subheading: true},
		{Level: 4, Text: "Finer details", Subheading: true},
		{Level: 2, Text: "2024 in review", Subheading: true},
		{Level: 2, Text: "Left out", Subheading: true},
		{Level: 3, Text: "Below a heading that was left out", Subheading: true},
		{Level: 2, Text: "Going deeper", Subheading: true},
		{Level: 2, Text: "Summary", Subheading: true},
		{Level: 1, Text: "Advanced", Chapter: true},
		{Level: 2, Text: "In this chapter", Subheading: true},
		{Level: 2, Text: "Install"},
		{Level: 3, Text: "Download", Subheading: true},
		{Level: 4, Text: "Verify", Subheading: true},
		{Level: 2, Text: "Configure"},
		{Level: 4, Text: "A deep heading right under the title", Subheading: true},
		{Level: 2, Text: "本章小结"},
		{Level: 3, Text: "Below the chapter summary", Subheading: true},
		{Level: 1, Text: "Appendix A", Chapter: true},
		{Level: 2, Text: "Terms", Subheading: true},
	}
	opts := bookOptions()
	opts.Unnumbered = map[int]bool{9: true}
	numbers := checkLabels(t, headings, opts, []string{
		"", "", "", "",
		"#1", "1.1", "1.1.1", "", "1.2", "", "", "1.3", "",
		"#2", "2.1", "2.2", "2.2.1", "", "2.3", "2.3.1", "", "",
		"", "",
	})
	if numbers[4].Ref != "1" || numbers[6].Ref != "1.1.1" || numbers[9].Ref != "" {
		t.Errorf("cross-reference numbers = %q, %q, %q; want 1, 1.1.1 and none", numbers[4].Ref, numbers[6].Ref, numbers[9].Ref)
	}
}

// A book whose author numbered every level is left exactly as written in auto mode:
// its unnumbered headings ("Summary") are unnumbered on purpose. References
// print the numbers the author wrote.
func TestNumberBookHeadingsLeavesAHandNumberedBookAlone(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "前言", Chapter: true, SourceFile: "README.md"},
		{Level: 1, Text: "第一章 概论", Chapter: true},
		{Level: 2, Text: "本章内容", Subheading: true},
		{Level: 2, Text: "1.1 什么是发布工程"},
		{Level: 3, Text: "1.1.1 定义", Subheading: true},
		{Level: 3, Text: "1.1.2 范围", Subheading: true},
		{Level: 3, Text: "延伸阅读", Subheading: true},
		{Level: 2, Text: "1.2 生命周期"},
		{Level: 1, Text: "第二章 构建", Chapter: true},
		{Level: 2, Text: "2.1 编译"},
		{Level: 3, Text: "1. 安装", Subheading: true},
		{Level: 3, Text: "2. 运行", Subheading: true},
	}
	numbers := checkLabels(t, headings, bookOptions(), make([]string, len(headings)))
	for at, want := range map[int]string{1: "1", 3: "1.1", 5: "1.1.2", 7: "1.2", 9: "2.1", 6: "", 10: ""} {
		if numbers[at].Ref != want {
			t.Errorf("%q is referred to as %q, want %q", headings[at].Text, numbers[at].Ref, want)
		}
	}

	// Asked to number anyway, the gaps are filled and the count goes on from
	// what the author wrote. A list-like "1. 安装" stays as it is.
	opts := bookOptions()
	opts.Sections = config.SectionNumbersOn
	checkLabels(t, headings, opts, []string{"", "", "1.1", "", "", "", "1.1.3", "", "", "", "", ""})
}

// An author who numbers the sections and leaves the level below bare gets
// numbers there, following the written ones. Sections left bare among the
// numbered ones stay bare, with everything under them.
func TestNumberBookHeadingsGoesOnBelowTheAuthorsNumbers(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "第三章：意图", Chapter: true},
		{Level: 2, Text: "3.1 需求"},
		{Level: 2, Text: "3.4 需求变更"},
		{Level: 3, Text: "常见变更事故", Subheading: true},
		{Level: 3, Text: "合理的流程", Subheading: true},
		{Level: 2, Text: "延伸阅读"},
		{Level: 3, Text: "书籍", Subheading: true},
		{Level: 2, Text: "本章小结"},
		{Level: 1, Text: "第四章：架构", Chapter: true},
		{Level: 2, Text: "4.1 边界"},
		{Level: 3, Text: "划分", Subheading: true},
	}
	numbers := checkLabels(t, headings, bookOptions(), []string{"", "", "", "3.4.1", "3.4.2", "", "", "", "", "", "4.1.1"})
	if numbers[3].Ref != "3.4.1" || numbers[5].Ref != "" || numbers[6].Ref != "" {
		t.Errorf("cross-reference numbers = %q, %q, %q; want 3.4.1 and none", numbers[3].Ref, numbers[5].Ref, numbers[6].Ref)
	}
	off := bookOptions()
	off.Sections = config.SectionNumbersOff
	checkLabels(t, headings, off, make([]string, len(headings)))
}

// Numbers written only below the sections leave the sections bare: "1.1"
// over the author's own "1.1" would name two things.
func TestNumberBookHeadingsAddsNothingAboveTheAuthorsNumbers(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "Start", Chapter: true},
		{Level: 2, Text: "Basics", Subheading: true},
		{Level: 3, Text: "1.1 Setup", Subheading: true},
		{Level: 3, Text: "1.2 Run", Subheading: true},
	}
	checkLabels(t, headings, bookOptions(), []string{"#1", "", "", ""})
}

// A few numbered steps in a book without section numbers change nothing.
func TestNumberBookHeadingsIgnoresAFewWrittenSteps(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "Start", Chapter: true},
		{Level: 2, Text: "Basics", Subheading: true},
		{Level: 3, Text: "1. Install", Subheading: true},
		{Level: 2, Text: "Use", Subheading: true},
		{Level: 2, Text: "Tune", Subheading: true},
		{Level: 2, Text: "Extend", Subheading: true},
		{Level: 2, Text: "Debug", Subheading: true},
	}
	checkLabels(t, headings, bookOptions(), []string{"#1", "1.1", "", "1.2", "1.3", "1.4", "1.5"})
}

// Pages listed before the author's first numbered chapter come before the
// chapters. A chapter the author left bare among numbered ones is counted.
func TestNumberBookHeadingsFollowsTheAuthorsChapterCount(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "中文版简介", Chapter: true},
		{Level: 1, Text: "English Introduction", Chapter: true},
		{Level: 1, Text: "第 1 章 - 背景知识", Chapter: true},
		{Level: 2, Text: "起源", Subheading: true},
		{Level: 1, Text: "学习路径", Chapter: true},
		{Level: 2, Text: "入门", Subheading: true},
	}
	checkLabels(t, headings, bookOptions(), []string{"", "", "", "1.1", "#2", "2.1"})
}

// A collection that numbers its articles from one again in every part keeps
// those numbers. Its sections take none unless asked for, and then follow them.
func TestNumberBookHeadingsRestartsInANewPart(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: DisplayTitle("30_智能的半衰期"), Chapter: true, Section: "2026"},
		{Level: 2, Text: "衰减", Subheading: true},
		{Level: 1, Text: DisplayTitle("32_AI的突破"), Chapter: true},
		{Level: 2, Text: "一、献祭", Subheading: true},
		{Level: 2, Text: "尾声", Subheading: true},
		{Level: 1, Text: DisplayTitle("01_设计思路"), Chapter: true, Section: "2024"},
		{Level: 2, Text: "起点", Subheading: true},
		{Level: 2, Text: "过程", Subheading: true},
		{Level: 2, Text: "终点", Subheading: true},
		{Level: 2, Text: "回看", Subheading: true},
	}
	checkLabels(t, headings, bookOptions(), make([]string, len(headings)))
	opts := bookOptions()
	opts.Sections = config.SectionNumbersOn
	checkLabels(t, headings, opts, []string{"", "30.1", "", "", "32.2", "", "1.1", "1.2", "1.3", "1.4"})
}

// Parts alone do not make a collection: a book whose chapter numbers run on
// through its parts keeps its section numbers.
func TestNumberBookHeadingsRunsOnThroughParts(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "About this edition", Chapter: true},
		{Level: 1, Text: "1. Start", Chapter: true, Section: "Part one"},
		{Level: 2, Text: "Setup", Subheading: true},
		{Level: 1, Text: "2. Build", Chapter: true, Section: "Part two"},
		{Level: 2, Text: "Tools", Subheading: true},
	}
	checkLabels(t, headings, bookOptions(), []string{"", "", "1.1", "", "2.1"})
}

func TestDisplayTitle(t *testing.T) {
	for title, want := range map[string]string{
		"30_智能的半衰期":    "30 智能的半衰期",
		"05_ASK 1.0":   "05 ASK 1.0",
		"1__Install":   "1 Install",
		"10_000 users": "10_000 users",
		"2024_review":  "2024_review",
		"snake_case":   "snake_case",
		"3.2 Sections": "3.2 Sections",
		"30_":          "30_",
		"第三章 a_b":      "第三章 a_b",
	} {
		if got := DisplayTitle(title); got != want {
			t.Errorf("displayTitle(%q) = %q, want %q", title, got, want)
		}
	}
}

// A folder of notes is not a book: nothing is numbered unless asked for.
// With numbering off, chapters still take their labels.
func TestNumberBookHeadingsModes(t *testing.T) {
	headings := []toc.HeadingInfo{
		{Level: 1, Text: "First", Chapter: true},
		{Level: 2, Text: "One", Subheading: true},
		{Level: 3, Text: "Two", Subheading: true},
		{Level: 4, Text: "Three", Subheading: true},
	}
	folder := numberingOptions{Sections: config.SectionNumbersAuto, Depth: 3}
	checkLabels(t, headings, folder, []string{"", "", "", ""})
	folder.Sections = config.SectionNumbersOn
	checkLabels(t, headings, folder, []string{"", "1.1", "1.1.1", ""})

	off := bookOptions()
	off.Sections = config.SectionNumbersOff
	checkLabels(t, headings, off, []string{"#1", "", "", ""})

	deep := bookOptions()
	deep.Depth = 2
	checkLabels(t, headings, deep, []string{"#1", "1.1", "", ""})
	deep.Depth = 4
	checkLabels(t, headings, deep, []string{"#1", "1.1", "1.1.1", "1.1.1.1"})
}

func TestWrittenSectionNumber(t *testing.T) {
	for title, want := range map[string]bool{
		"1.2 Lifecycle": true, "1.2.3. Deep": true, "第三节 部署": true, "1. Install": true,
		"2) Run": true, "3 Tips": true, "12、总结": true,
		"2024 in review": false, "Background": false, "3D printing": false, "100 days": false, "7": false,
	} {
		if _, written := writtenSectionNumber(title); written != want {
			t.Errorf("writtenSectionNumber(%q) = %v, want %v", title, written, want)
		}
	}
}

// The numbers reach every place a reader meets a title, and none of them is
// written into the heading's id or the Markdown.
func TestBuildNumbersHeadingsEverywhere(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), `book:
  title: Numbers
chapters:
  - {title: Numbers, file: README.md}
  - {title: Start, file: start.md}
  - title: Advanced
    file: advanced.md
    sections:
      - {title: Install, file: install.md}
output:
  formats: [site, html, epub]
`)
	writeTestFile(t, filepath.Join(dir, "README.md"), "# Numbers\n\n## About\n")
	writeTestFile(t, filepath.Join(dir, "start.md"), "# Start\n\n## Background\n\nSee {{ref:deeper}}.\n\n### Details\n\n## Left out {.unnumbered}\n\n## Deeper\n")
	writeTestFile(t, filepath.Join(dir, "advanced.md"), "# Advanced\n\n## In this chapter\n")
	writeTestFile(t, filepath.Join(dir, "install.md"), "# Install\n\n## Download\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(dir, "site")
	if err := executeBuildForConfig(t.Context(), cfg, localResources(), []string{"html", "site", "epub"}, filepath.Join(dir, "out"), site, discardLogger()); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	start := read(filepath.Join(site, "start.html"))
	for _, want := range []string{
		`<span class="heading-number">Chapter 1 </span>Start</h1>`,
		`id="background"><span class="heading-number">1.1 </span>Background</h2>`,
		`id="details"><span class="heading-number">1.1.1 </span>Details</h3>`,
		`id="left-out">Left out</h2>`,
		`id="deeper"><span class="heading-number">1.2 </span>Deeper</h2>`,
		`class="ref-section">§1.2</a>`,
		`>Chapter 1 Start</a>`,
		`>Chapter 2 Advanced</a>`,
		`>2.2 Install</a>`,
		`<span class="nav-title">Chapter 2 Advanced</span>`,
	} {
		if !strings.Contains(start, want) {
			t.Errorf("the site page lacks %s", want)
		}
	}
	if strings.Contains(read(filepath.Join(site, "index.html")), `class="heading-number"`) {
		t.Error("the title page must stay unnumbered")
	}
	// A chapter with chapters under it numbers its own sections like any
	// other, and the chapters under it go on from them.
	if !strings.Contains(read(filepath.Join(site, "advanced.html")), `<span class="heading-number">2.1 </span>In this chapter`) {
		t.Error("a chapter's own sections must be numbered when chapters are nested under it")
	}
	single := read(filepath.Join(dir, "out.html"))
	for _, want := range []string{
		`<h1 class="chapter-title"><span class="heading-number">Chapter 2 </span>Advanced</h1>`,
		`<h1 class="chapter-title"><span class="heading-number">2.2 </span>Install</h1>`,
		`>1.1.1 Details</a>`,
		`<div class="nav-title">2.2 Install</div>`,
	} {
		if !strings.Contains(single, want) {
			t.Errorf("the single HTML file lacks %s", want)
		}
	}
}
