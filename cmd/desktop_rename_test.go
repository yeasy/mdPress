package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runChapterRename(t *testing.T, dir, file, title string) (*chapterRenameResult, error) {
	t.Helper()
	request, _ := json.Marshal(chapterRenameRequest{File: file, Title: title})
	var output bytes.Buffer
	if err := runDesktopPublish(context.Background(), dir, "rename-chapter", bytes.NewReader(request), &output); err != nil {
		return nil, err
	}
	var result chapterRenameResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return &result, nil
}

func readProjectFile(t *testing.T, dir, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRenameChapterRenamesFolderPostAndLinks(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"SUMMARY.md": "# 文章目录\n\n## 2026 (2 篇)\n\n" +
			"- 📁 [01_First post](2026/01_First%20post/)\n" +
			"- 📁 [02_如何看待AI？](2026/02_%E5%A6%82%E4%BD%95%E7%9C%8B%E5%BE%85AI%EF%BC%9F/)\n",
		"2026/01_First post/First post.md": "# First\n\nSee [the other](../02_如何看待AI？/如何看待AI？.md#top) and ![x](img.png).\n",
		"2026/01_First post/img.png":       "png",
		"2026/02_如何看待AI？/如何看待AI？.md":       "# Second\n\n![chart](chart.png)\n\nBack to [first](../01_First%20post/First%20post.md).\n",
		"2026/02_如何看待AI？/如何看待AI？_en.md":    "# Second (en)\n",
		"2026/02_如何看待AI？/chart.png":        "png",
	})
	result, err := runChapterRename(t, dir, "2026/02_如何看待AI？/如何看待AI？.md", "02_AI 的密码学突破")
	if err != nil {
		t.Fatal(err)
	}
	if result.File != "2026/02_AI 的密码学突破/AI 的密码学突破.md" || len(result.Renamed) != 2 {
		t.Fatalf("unexpected result: %+v", result)
	}
	summary := readProjectFile(t, dir, "SUMMARY.md")
	if !strings.Contains(summary, "- 📁 [02_AI 的密码学突破](2026/02_AI%20%E7%9A%84%E5%AF%86%E7%A0%81%E5%AD%A6%E7%AA%81%E7%A0%B4/)\n") ||
		!strings.Contains(summary, "- 📁 [01_First post](2026/01_First%20post/)\n") {
		t.Fatalf("unexpected SUMMARY.md:\n%s", summary)
	}
	if got := readProjectFile(t, dir, "2026/01_First post/First post.md"); !strings.Contains(got,
		"[the other](../02_AI%20%E7%9A%84%E5%AF%86%E7%A0%81%E5%AD%A6%E7%AA%81%E7%A0%B4/AI%20%E7%9A%84%E5%AF%86%E7%A0%81%E5%AD%A6%E7%AA%81%E7%A0%B4.md#top)") ||
		!strings.Contains(got, "![x](img.png)") {
		t.Fatalf("link into the renamed post was not updated:\n%s", got)
	}
	if got := readProjectFile(t, dir, result.File); !strings.Contains(got, "![chart](chart.png)") ||
		!strings.Contains(got, "[first](../01_First%20post/First%20post.md)") {
		t.Fatalf("the post's own links changed:\n%s", got)
	}
	for _, file := range []string{"2026/02_AI 的密码学突破/chart.png", "2026/02_AI 的密码学突破/如何看待AI？_en.md"} {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			t.Fatalf("%s did not move with its folder: %v", file, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "2026/02_如何看待AI？")); !os.IsNotExist(err) {
		t.Fatalf("old folder still exists: %v", err)
	}
}

func TestRenameChapterKeepsFilesNotNamedAfterTitle(t *testing.T) {
	dir := t.TempDir()
	const chapter = "# Intro\n"
	writeProject(t, dir, map[string]string{
		"SUMMARY.md": "# Summary\n\n* [Introduction](intro.md)\n  * [setup](setup.md \"Setup\")\n",
		"intro.md":   chapter,
		"setup.md":   "# Setup\n\n[Intro](intro.md)\n",
	})
	result, err := runChapterRename(t, dir, "intro.md", "Getting [Started]")
	if err != nil {
		t.Fatal(err)
	}
	if result.File != "intro.md" || len(result.Renamed) != 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if got := readProjectFile(t, dir, "SUMMARY.md"); got != "# Summary\n\n* [Getting \\[Started\\]](intro.md)\n  * [setup](setup.md \"Setup\")\n" {
		t.Fatalf("unexpected SUMMARY.md:\n%s", got)
	}

	// A file named after its title follows the new title.
	result, err = runChapterRename(t, dir, "setup.md", "install")
	if err != nil {
		t.Fatal(err)
	}
	if result.File != "install.md" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if got := readProjectFile(t, dir, "SUMMARY.md"); !strings.Contains(got, "  * [install](install.md \"Setup\")\n") {
		t.Fatalf("unexpected SUMMARY.md:\n%s", got)
	}
	if got := readProjectFile(t, dir, "intro.md"); got != chapter {
		t.Fatalf("intro.md changed: %q", got)
	}
}

func TestRenameChapterRefusesTakenOrUnsafeNames(t *testing.T) {
	dir := t.TempDir()
	original := map[string]string{
		"SUMMARY.md":   "* [a](a.md)\n* [b](b.md)\n",
		"a.md":         "# A\n",
		"b.md":         "# B\n",
		"API/intro.md": "# Intro\n",
	}
	writeProject(t, dir, original)
	for _, title := range []string{"b", "../x", "API/CLI", "API/../CLI", ".hidden", "two\nlines", "  "} {
		if _, err := runChapterRename(t, dir, "a.md", title); err == nil {
			t.Errorf("accepted %q", title)
		}
	}
	for file, want := range original {
		if got := readProjectFile(t, dir, file); got != want {
			t.Fatalf("%s changed: %q", file, got)
		}
	}
}

func TestRenameChapterNeedsSummary(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"book.yaml": "book:\n  title: Handbook\nchapters:\n  - title: Intro\n    file: intro.md\n",
		"intro.md":  "# Intro\n",
	})
	if _, err := runChapterRename(t, dir, "intro.md", "Start"); err == nil {
		t.Fatal("renamed a chapter of a book.yaml outline")
	}
}

func TestRenameChapterRewritesOnlyWikiTargets(t *testing.T) {
	dir := t.TempDir()
	const front = "---\r\ntitle: '[[Old]]'\r\n---\r\n# Intro\r\n\r\n"
	const literal = "\x60[[Old]]\x60 and $[[Old]]$ and <!-- [[Old]] -->\r\n\r\n~~~md\r\n[[Old]]\r\n~~~\r\n"
	writeProject(t, dir, map[string]string{
		"SUMMARY.md": "* [Intro](README.md)\n* [Old](Old.md)\n",
		"Old.md":     "# Old\n\n## Part\n\n[[#Part]] and [[Old#Part]]\n",
		"README.md":  front + "$x$ [[Old]] and [[ Old#Part|old chapter ]] and [[./Old.md]] and [Old](Old.md)\r\n" + literal,
	})
	if _, err := runChapterRename(t, dir, "Old.md", "New"); err != nil {
		t.Fatal(err)
	}
	want := front + "$x$ [[New]] and [[ New#Part|old chapter ]] and [[./New.md]] and [Old](New.md)\r\n" + literal
	if got := readProjectFile(t, dir, "README.md"); got != want {
		t.Fatalf("edited the wrong bytes: %q", got)
	}
	if got := readProjectFile(t, dir, "New.md"); got != "# Old\n\n## Part\n\n[[#Part]] and [[New#Part]]\n" {
		t.Fatalf("self links: %q", got)
	}
}

func TestRenameChapterDisambiguatesWikiLinks(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"SUMMARY.md":      "* [Intro](README.md)\n* [Old](chapters/Old.md)\n* [Other](other/New.md)\n",
		"chapters/Old.md": "# Old\n", "other/New.md": "# Other\n",
		"README.md": "# Intro\n\n[[Old|a]] and [[New|b]]\n",
	})
	if _, err := runChapterRename(t, dir, "chapters/Old.md", "New"); err != nil {
		t.Fatal(err)
	}
	if got := readProjectFile(t, dir, "README.md"); got != "# Intro\n\n[[./chapters/New|a]] and [[./other/New|b]]\n" {
		t.Errorf("ambiguous destinations after rename: %q", got)
	}
}

func TestRenameChapterFollowsBookWikiLinksInSourceOrder(t *testing.T) {
	dir := t.TempDir()
	const note = "# Intro\n\nA [^1].\n\n[^1]: [[Old]]\n\nFinally [[Old#Part|quoted]].\n"
	const other = "# Independent example\n\n[[Old]]\n"
	writeProject(t, dir, map[string]string{
		"SUMMARY.md":         "* [Intro](README.md)\n* [Old](Old.md)\n",
		"Old.md":             "# Old\n\n## Part\n",
		"README.md":          note,
		"images/Old.md":      "# Picture credits\n",
		"examples/book.yaml": "book:\n  title: Example\n",
		"examples/intro.md":  other,
	})
	if _, err := runChapterRename(t, dir, "Old.md", "New"); err != nil {
		t.Fatal(err)
	}
	if got := readProjectFile(t, dir, "README.md"); got != strings.ReplaceAll(note, "[[Old", "[[New") {
		t.Fatalf("links in a published chapter: %q", got)
	}
	if got := readProjectFile(t, dir, "examples/intro.md"); got != other {
		t.Fatalf("changed a separate book: %q", got)
	}
}

func TestRenameChapterUsesWikiContentRoot(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"book.json":         `{"root":"./docs/"}`,
		"docs/SUMMARY.md":   "* [Intro](README.md)\n* [Old](guide/Old.md)\n",
		"docs/guide/Old.md": "# Old\n\n## Part\n",
		"docs/README.md":    "[[Old]] [[guide/Old#Part|quoted]] [[./guide/Old]]\n",
	})
	if _, err := runChapterRename(t, dir, "docs/guide/Old.md", "New"); err != nil {
		t.Fatal(err)
	}
	if got := readProjectFile(t, dir, "docs/README.md"); got != "[[New]] [[guide/New#Part|quoted]] [[./guide/New]]\n" {
		t.Fatal(got)
	}
}
