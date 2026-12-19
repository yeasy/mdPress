package build

import (
	"testing"

	"github.com/yeasy/mdpress/internal/markdown"
)

// A short SUMMARY label over a longer page heading is the normal shape of a
// docs site. validate accepts it; the build must not warn about it either.
func TestBuildDoesNotWarnAboutSummaryLabels(t *testing.T) {
	warnings := validateBookTitleConsistency([]chapterHeadingRecord{
		{File: "faq.md", SummaryTitle: "FAQ", Heading: markdown.HeadingInfo{Text: "Frequently Asked Questions", Line: 1, Column: 1}},
	})
	for _, w := range warnings {
		if w.Diagnostic.Rule == "book-title-mismatch" {
			t.Errorf("unexpected label warning: %+v", w)
		}
	}
}
