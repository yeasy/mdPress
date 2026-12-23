package output

import (
	"fmt"
	"testing"
)

func TestChapterSections(t *testing.T) {
	page := func(file string, children ...SiteChapter) SiteChapter {
		return SiteChapter{Title: file, Filename: file, Children: children}
	}
	many := page("many")
	for i := range maxChapterSections {
		many.Children = append(many.Children, page(fmt.Sprintf("m%d", i)))
	}
	got := chapterSections([]SiteChapter{
		page("preface"),
		page("c1", page("1.1"), page("1.2", page("1.2.1")), page("1.3")),
		page("part", page("c2", page("2.1")), page("c3", page("3.1"))),
		many,
	})
	want := map[string]string{
		"c2": `["c2","2.1"]`, "2.1": `["c2","2.1"]`, "c3": `["c3","3.1"]`, "3.1": `["c3","3.1"]`,
	}
	for _, file := range []string{"c1", "1.1", "1.2", "1.2.1", "1.3"} {
		want[file] = `["c1","1.1","1.2","1.2.1","1.3"]`
	}
	if len(got) != len(want) {
		t.Errorf("%d pages share a chapter, want %d: %v", len(got), len(want), got)
	}
	for file, list := range want {
		if got[file] != list {
			t.Errorf("%s: %q, want %q", file, got[file], list)
		}
	}
}
