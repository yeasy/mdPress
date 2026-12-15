package mermaid

import (
	"fmt"
	"strings"
	"testing"
)

func TestPrintFlowchartUsesPageScale(t *testing.T) {
	for _, tc := range []struct {
		name, source, original, alternate string
		draws                             int64
		change                            bool
	}{
		{"timeline", "graph LR\n A-->B", "1790 103", "265 874", 2, true},
		{"semicolon", "flowchart LR; A-->B", "1600 160", "420 500", 2, true},
		{"legible", "graph LR\n A-->B", "800 100", "200 400", 1, false},
		{"height limited", "graph LR\n A-->B", "500 2200", "400 1200", 1, false},
		{"vertical", "flowchart TD\n A-->B", "1600 160", "420 500", 1, false},
		{"other", "sequenceDiagram\n A->>B: LR", "1790 100", "400 200", 1, false},
		{"tall alternative", "graph LR\n A-->B", "1500 100", "260 2900", 2, false},
		{"small gain", "graph LR\n A-->B", "1400 120", "1300 200", 2, false},
		{"no viewBox", "graph LR\n A-->B", "invalid", "260 500", 1, false},
		{"invalid alternative", "graph LR\n A-->B", "1800 100", "invalid", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetCaches(t)
			ff := &fakeFactory{svg: func(id, source string) string {
				size := tc.original
				if source != tc.source {
					if source != strings.Replace(tc.source, "LR", "TD", 1) {
						t.Fatalf("unexpected source %q", source)
					}
					size = tc.alternate
				}
				return fmt.Sprintf(`<svg id="%s" viewBox="0 0 %s"><text>AI timeline</text></svg>`, id, size)
			}}
			layout := NewPrintLayout(170, 237)
			r := New(Options{NewEngine: ff.New, Print: layout})
			defer r.Close()
			res, err := r.RenderHTML(t.Context(), chapterHTML(tc.source), "book")
			if err != nil {
				t.Fatal(err)
			}
			if ff.calls.Load() != tc.draws || !strings.Contains(res.HTML, tc.original) {
				t.Fatalf("renders %d, base %s", ff.calls.Load(), res.HTML)
			}
			replace := layout.Replacer()
			if tc.change != (replace != nil) {
				t.Fatalf("print replacement should be %t", tc.change)
			}
			if tc.change {
				got := replace.Replace(res.HTML)
				if !strings.Contains(got, tc.alternate) || !strings.Contains(got, DiagramID("book", 0)) || !strings.Contains(got, "AI timeline") {
					t.Fatal(got)
				}
				// Reusing the same rendered sources on a very short sheet must
				// reconsider the fit without drawing either SVG again.
				short := NewPrintLayout(170, 15)
				reuse := New(Options{NewEngine: ff.New, Print: short})
				defer reuse.Close()
				next, err := reuse.RenderHTML(t.Context(), chapterHTML(tc.source), "book")
				if err != nil || short.Replacer() != nil || res.HTML != next.HTML || ff.calls.Load() != tc.draws {
					t.Fatal("layout selection leaked through cache")
				}
			}
		})
	}
}
