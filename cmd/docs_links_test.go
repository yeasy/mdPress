package cmd

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/markdown"
)

// The manual's strict build checks links between chapters. Readers on GitHub
// also follow links and images from the READMEs, command guides and contributor
// pages, which are outside either book's chapter list.
func TestDocumentedLocalLinksExist(t *testing.T) {
	files := append(collectDocFiles(t), "../CONTRIBUTING.md", "../CONTRIBUTING_zh.md", "../desktop/macos/README.md")
	parser := markdown.NewParser()
	anchorsByFile := make(map[string]map[string]bool)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, ref := range parser.MoveReferences(data) {
			link, err := url.Parse(ref.Destination)
			if err != nil {
				t.Errorf("%s:%d: invalid link %q: %v", file, ref.Line, ref.Destination, err)
				continue
			}
			if link.Scheme != "" || link.Host != "" || (link.Path == "" && link.Fragment == "") || strings.HasPrefix(link.Path, "/") {
				continue
			}
			target := file
			if link.Path != "" {
				target = filepath.Join(filepath.Dir(file), filepath.FromSlash(link.Path))
			}
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s:%d: link to %q: %v", file, ref.Line, ref.Destination, err)
				continue
			}
			if link.Fragment == "" || filepath.Ext(target) != ".md" {
				continue
			}
			anchors := anchorsByFile[target]
			if anchors == nil {
				content, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				anchors = make(map[string]bool)
				for _, heading := range parser.SourceHeadings(content) {
					anchors[heading.ID] = true
				}
				_, named := parser.SourceReferences(content)
				for _, id := range named {
					anchors[id] = true
				}
				anchorsByFile[target] = anchors
			}
			if !anchors[link.Fragment] {
				t.Errorf("%s:%d: missing anchor in %q", file, ref.Line, ref.Destination)
			}
		}
	}
}
