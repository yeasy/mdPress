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

func TestTitleStylesCompareNumberingPeers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		titles []string
		warn   string
	}{
		{"chapter then sections", []string{"Chapter 1 Design", "1.1 Layout", "1.1.1 Tables", "CHAPTER 2 Testing", "2.1 Cases"}, ""},
		{"sections before chapters", []string{"1.1 Layout", "Chapter 2 Testing", "2.1 Cases"}, ""},
		{"mixed chapters", []string{"1.1 Layout", "Chapter 2 Testing", "3 Delivery"}, "3 Delivery"},
		{"mixed sections", []string{"Chapter 1 Design", "1.1 Layout", "Chapter 1.2 Tables"}, "Chapter 1.2 Tables"},
		{"mixed languages", []string{"1.1 Layout", "第一章 设计", "Chapter 2 Testing"}, "Chapter 2 Testing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var records []chapterHeadingRecord
			for _, title := range tc.titles {
				records = append(records, chapterHeadingRecord{File: title, Heading: markdown.HeadingInfo{Text: title}})
			}
			var found []string
			for _, w := range validateBookTitleConsistency(records) {
				if w.Diagnostic.Rule == "book-title-style" {
					found = append(found, w.File)
				}
			}
			if tc.warn == "" && len(found) != 0 || tc.warn != "" && (len(found) != 1 || found[0] != tc.warn) {
				t.Fatalf("expected warning for %q, got %v", tc.warn, found)
			}
		})
	}
}

func TestTitleStylesAllowLocalNumberingInNestedOutlines(t *testing.T) {
	warnings := validateBookTitleConsistency([]chapterHeadingRecord{
		{File: "ch1.md", Heading: markdown.HeadingInfo{Text: "Chapter 1 Design"}},
		{File: "a.md", Depth: 1, Heading: markdown.HeadingInfo{Text: "1. Colors"}},
		{File: "b.md", Depth: 1, Heading: markdown.HeadingInfo{Text: "2. Layout"}},
		{File: "ch2.md", Heading: markdown.HeadingInfo{Text: "Chapter 2 Testing"}},
	})
	if len(warnings) > 0 {
		t.Fatalf("nested sections: %v", warnings)
	}
}
