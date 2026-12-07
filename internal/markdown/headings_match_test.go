package markdown

import (
	"reflect"
	"testing"
)

// TestHeadingsMatchesParse pins Headings to the ids and labels Parse reports,
// since the Typst writer relies on Headings to link the same anchors the HTML
// output carries.
func TestHeadingsMatchesParse(t *testing.T) {
	src := []byte("---\ntitle: x\n---\n# Intro\n\n## Intro\n\n## 归纳法与机器学习\n\n" +
		"## Custom {#my-id}\n\n## Energy $E=mc^2$\n\nSetext\n------\n\n```\n# not a heading\n```\n")
	for _, opts := range [][]ParserOption{nil, {WithAllowHTML(false)}, {WithWikiLinks()}} {
		p := NewParser(opts...)
		_, want, err := p.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Headings(src); !reflect.DeepEqual(got, want) {
			t.Errorf("Headings = %+v\nParse    = %+v", got, want)
		}
	}
}
