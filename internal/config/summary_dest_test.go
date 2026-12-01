package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writeSummaryContent(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "SUMMARY.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestParseSummaryLinkDestinations pins CommonMark link-destination parsing:
// titles, angle brackets, percent-encoding and backslash escapes are not part
// of the file path. Each used to be taken literally and stop the build with
// "references a missing file".
func TestParseSummaryLinkDestinations(t *testing.T) {
	path := writeSummaryContent(t, t.TempDir(), `# Summary

* [Titled](ch1.md "The first chapter")
* [Single](ch2.md 'Second')
* [Paren](ch3.md (Third))
* [Encoded](ch%204.md)
* [Angle](<path with spaces.md>)
* [Angle titled](<other file.md> "T")
* [Escaped \[x\]](dir\_a/ch5.md)
* [Parens](ch(6).md)
`)
	chapters, err := ParseSummary(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ title, file string }{
		{"Titled", "ch1.md"},
		{"Single", "ch2.md"},
		{"Paren", "ch3.md"},
		{"Encoded", "ch 4.md"},
		{"Angle", "path with spaces.md"},
		{"Angle titled", "other file.md"},
		{"Escaped [x]", "dir_a/ch5.md"},
		{"Parens", "ch(6).md"},
	}
	if len(chapters) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(chapters), len(want), chapters)
	}
	for i, w := range want {
		if chapters[i].Title != w.title || chapters[i].File != w.file {
			t.Errorf("chapter %d = {%q %q}, want {%q %q}", i, chapters[i].Title, chapters[i].File, w.title, w.file)
		}
	}
}

// TestParseSummaryFragments pins that a link into a chapter ("ch1.md#sec")
// names the file without its fragment, and that a fragment link to a chapter
// already listed does not add the chapter a second time; its children attach
// to the enclosing chapter.
func TestParseSummaryFragments(t *testing.T) {
	path := writeSummaryContent(t, t.TempDir(), `# Summary

* [Chapter 1](ch1.md)
  * [Section](ch1.md#sec)
    * [Sub](sub.md)
  * [Other](./ch1.md#other)
* [Chapter 2](ch2.md#top)
`)
	chapters, err := ParseSummary(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 || chapters[0].File != "ch1.md" || chapters[1].File != "ch2.md" {
		t.Fatalf("top level = %+v", chapters)
	}
	if len(chapters[0].Sections) != 1 || chapters[0].Sections[0].File != "sub.md" {
		t.Errorf("chapter 1 sections = %+v, want only sub.md", chapters[0].Sections)
	}
	if chapters[1].Title != "Chapter 2" {
		t.Errorf("chapter 2 title = %q", chapters[1].Title)
	}
}

// TestParseSummaryListMarkers pins that ordered list items ("1." and "1)")
// are chapters, like bullet items.
func TestParseSummaryListMarkers(t *testing.T) {
	path := writeSummaryContent(t, t.TempDir(), `# Summary

1. [One](one.md)
2) [Two](two.md)
10. [Ten](ten.md)
   1. [Ten.One](ten1.md)
* [Star](star.md)
+ [Plus](plus.md)
- [Dash](dash.md)
1.[NoSpace](nospace.md)
`)
	chapters, err := ParseSummary(path)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, ch := range chapters {
		files = append(files, ch.File)
	}
	want := []string{"one.md", "two.md", "ten.md", "star.md", "plus.md", "dash.md"}
	if len(files) != len(want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
	for i := range want {
		if files[i] != want[i] {
			t.Errorf("files = %v, want %v", files, want)
			break
		}
	}
	if len(chapters[2].Sections) != 1 || chapters[2].Sections[0].File != "ten1.md" {
		t.Errorf("ten sections = %+v", chapters[2].Sections)
	}
}

// TestParseSummarySkipsExternalLinks pins that a link to a web page is not a
// chapter file.
func TestParseSummarySkipsExternalLinks(t *testing.T) {
	path := writeSummaryContent(t, t.TempDir(), `# Summary

* [Home](https://example.com/)
* [Mail](mailto:a@example.com)
* [One](one.md)
`)
	chapters, err := ParseSummary(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 1 || chapters[0].File != "one.md" {
		t.Errorf("chapters = %+v, want only one.md", chapters)
	}
}

// TestDiscoverSummaryDestinations is the end-to-end form: a GitBook book
// whose SUMMARY.md uses fragments, titles and encoded paths builds.
func TestDiscoverSummaryDestinations(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"README.md", "ch1.md", "ch 2.md", "path with spaces.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeSummaryContent(t, dir, `# Summary

* [Intro](README.md)
* [One](ch1.md "Title")
  * [Sec](ch1.md#sec)
* [Two](ch%202.md)
* [Three](<path with spaces.md>)
`)
	cfg, err := Discover(context.Background(), dir)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(cfg.Chapters) != 4 {
		t.Errorf("chapters = %+v", cfg.Chapters)
	}
}
