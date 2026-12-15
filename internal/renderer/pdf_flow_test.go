package renderer

import (
	"strings"
	"testing"
)

func TestPrintReadingFlow(t *testing.T) {
	for _, tt := range []struct{ selector, rule string }{
		{".chapter[data-subchapter]", "break-before: auto"},
		{"p:lang(en)", "text-align: start"},
		{`.toc-pageno:empty::before`, `content: "0"`},
		{`.toc-pageno:empty::before`, "visibility: hidden"},
		{".toc-chapter:has(> .toc-subentries) > a", "break-after: avoid-page"},
		{".chapter-content > :has(+ p.caption)", "break-after: avoid-page"},
	} {
		_, rest, found := strings.Cut(htmlTemplate, tt.selector+" {")
		rule, _, _ := strings.Cut(rest, "}")
		if !found || !strings.Contains(rule, tt.rule) {
			t.Errorf("PDF %s should apply %s", tt.selector, tt.rule)
		}
	}
}
