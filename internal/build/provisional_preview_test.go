package build

import (
	"testing"

	"github.com/yeasy/mdpress/internal/renderer"
)

func TestProvisionalPreview(t *testing.T) {
	chapter := func(html string) []renderer.ChapterHTML { return []renderer.ChapterHTML{{Content: html}} }
	for name, tc := range map[string]struct {
		book builtBook
		want bool
	}{
		"complete":           {builtBook{Chapters: chapter(`<img src="a.png"><img src="data:image/png;base64,AA==">`)}, false},
		"image not fetched":  {builtBook{Chapters: chapter(`<p><img alt="x" src="https://example.com/a.png"></p>`)}, true},
		"remote link":        {builtBook{Chapters: chapter(`<a href="https://example.com/a.png">a</a>`)}, false},
		"diagram not drawn":  {builtBook{Issues: []projectIssue{{Rule: "mermaid-not-prerendered"}}}, true},
		"diagram failed":     {builtBook{Issues: []projectIssue{{Rule: "plantuml-render-failed"}}}, true},
		"long heading (own)": {builtBook{Issues: []projectIssue{{Rule: "heading-too-long"}}}, false},
	} {
		if got := tc.book.provisional(); got != tc.want {
			t.Errorf("%s: provisional = %v, want %v", name, got, tc.want)
		}
	}
}
