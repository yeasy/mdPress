// chapter_title_checks.go validates chapter numbering and title consistency
// between SUMMARY.md and the chapters' own headings.
package cmd

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/internal/markdown"
)

var (
	decimalTitleSequencePattern = regexp.MustCompile(`^\s*(\d+(?:\.\d+)*)(?:\s*[.)、．:：）-]\s*|\s+|$)`)
	chineseTitleSequencePattern = regexp.MustCompile(`^\s*第\s*([一二三四五六七八九十百零〇两\d]+)\s*([章节篇部卷])`)
	englishTitleSequencePattern = regexp.MustCompile(`^\s*(?:Chapter|CHAPTER)\s+(\d+(?:\.\d+)*)\b`)
)

type chapterHeadingRecord struct {
	File         string
	SummaryTitle string
	Heading      markdown.HeadingInfo
}

type chapterHeadingWarning struct {
	File       string
	Diagnostic markdown.Diagnostic
}

func validateChapterTitleSequence(summaryTitle string, headings []markdown.HeadingInfo) *markdown.Diagnostic {
	if summaryTitle == "" || len(headings) == 0 {
		return nil
	}

	actual := headings[0]
	expectedSeq, expectedHas := extractTitleSequence(summaryTitle)
	actualSeq, actualHas := extractTitleSequence(actual.Text)
	if !expectedHas || !actualHas {
		return nil
	}
	if expectedSeq == actualSeq {
		return nil
	}

	line, column := actual.Line, actual.Column
	if line <= 0 {
		line = 1
	}
	if column <= 0 {
		column = 1
	}

	return &markdown.Diagnostic{
		Rule:   "chapter-title-sequence",
		Line:   line,
		Column: column,
		Message: fmt.Sprintf("summary title numbering does not match the chapter heading: summary=%q, heading=%q",
			summaryTitle, actual.Text),
	}
}

// compatibleTitleStyles reports whether two numbering styles can coexist
// without triggering a style-mismatch warning.  Chinese technical books
// commonly use Chinese ordinals for top-level chapters (第一章, 第二章) and
// Arabic decimals for sections (1.1, 2.3), so "chinese" + "arabic" is a
// natural pairing that should not be flagged.
func compatibleTitleStyles(a, b string) bool {
	if a == b {
		return true
	}
	if a == "none" || b == "none" {
		return true
	}
	// Chinese chapter-level + Arabic section-level is standard practice.
	if (a == "chinese" && b == "arabic") || (a == "arabic" && b == "chinese") {
		return true
	}
	return false
}

// commonRecurringSectionTitles lists short generic headings that naturally
// appear in every chapter of a book (e.g. "Chapter Summary", "Introduction", "Conclusion").
// These are excluded from the duplicate-title check because flagging them
// produces only false positives in multi-chapter books.
var commonRecurringSectionTitles = map[string]bool{
	// Chinese
	"本章小结": true, "小结": true, "总结": true, "简介": true, "介绍": true,
	"概述": true, "参考资料": true, "参考文献": true, "习题": true, "练习": true,
	"思考题": true, "延伸阅读": true, "本章总结": true, "章节总结": true,
	// English
	"summary": true, "introduction": true, "overview": true,
	"conclusion": true, "references": true, "exercises": true,
	"further reading": true, "chapter summary": true,
}

func validateBookTitleConsistency(records []chapterHeadingRecord) []chapterHeadingWarning {
	if len(records) < 2 {
		return nil
	}

	warnings := make([]chapterHeadingWarning, 0)

	// Collect all styles present in the book.
	primaryStyle := ""
	for _, record := range records {
		style := titleSequenceStyle(record.Heading.Text)
		if style != "none" {
			primaryStyle = style
			break
		}
	}

	if primaryStyle != "" {
		for _, record := range records {
			style := titleSequenceStyle(record.Heading.Text)
			if compatibleTitleStyles(primaryStyle, style) {
				continue
			}
			warnings = append(warnings, chapterHeadingWarning{
				File: record.File,
				Diagnostic: markdown.Diagnostic{
					Rule:    "book-title-style",
					Line:    max(record.Heading.Line, 1),
					Column:  max(record.Heading.Column, 1),
					Message: describeTitleStyleMismatch(primaryStyle, record.Heading.Text),
				},
			})
		}
	}

	// SUMMARY vs file heading mismatch: warn when the SUMMARY.md title
	// differs from the first heading in the Markdown file.
	for _, record := range records {
		if record.SummaryTitle == "" || record.Heading.Text == "" {
			continue
		}
		summaryNorm := normalizeChapterTitle(record.SummaryTitle)
		headingNorm := normalizeChapterTitle(record.Heading.Text)
		if summaryNorm != "" && headingNorm != "" && summaryNorm != headingNorm {
			warnings = append(warnings, chapterHeadingWarning{
				File: record.File,
				Diagnostic: markdown.Diagnostic{
					Rule:   "book-title-mismatch",
					Line:   max(record.Heading.Line, 1),
					Column: max(record.Heading.Column, 1),
					Message: fmt.Sprintf("SUMMARY title %q differs from file heading %q (SUMMARY title takes precedence)",
						record.SummaryTitle, record.Heading.Text),
				},
			})
		}
	}

	// Duplicate title detection: use directory-scoped keys so that
	// "chapter01/Chapter Summary" and "chapter02/Chapter Summary" are treated as distinct.
	// Also skip common recurring section titles entirely.
	seenTitles := make(map[string]chapterHeadingRecord)
	for _, record := range records {
		normalized := normalizeChapterTitle(record.Heading.Text)
		if normalized == "" {
			continue
		}

		// Skip common section headings that naturally repeat across chapters.
		if commonRecurringSectionTitles[strings.ToLower(normalized)] {
			continue
		}

		// Scope by the top-level directory so that "ch01/intro" and "ch02/intro"
		// don't collide.  Files at the root level use "" as their scope.
		scope := ""
		if idx := strings.IndexAny(record.File, "/\\"); idx >= 0 {
			scope = record.File[:idx]
		}
		key := scope + "\x00" + normalized

		if prev, ok := seenTitles[key]; ok {
			warnings = append(warnings, chapterHeadingWarning{
				File: record.File,
				Diagnostic: markdown.Diagnostic{
					Rule:   "book-title-duplicate",
					Line:   max(record.Heading.Line, 1),
					Column: max(record.Heading.Column, 1),
					Message: fmt.Sprintf("possible duplicate chapter title: current title %q normalizes to the same value as %q in %s",
						record.Heading.Text, prev.Heading.Text, prev.File),
				},
			})
			continue
		}
		seenTitles[key] = record
	}

	return warnings
}

func extractTitleSequence(title string) (string, bool) {
	if matches := decimalTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		return matches[1], true
	}
	if matches := englishTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		return matches[1], true
	}
	if matches := chineseTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 3 {
		value := parseChineseOrdinal(matches[1])
		if value > 0 || strings.ContainsAny(matches[1], "零〇0") {
			return strconv.Itoa(value), true
		}
	}
	return "", false
}

func titleSequenceStyle(title string) string {
	if matches := decimalTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		return "arabic"
	}
	if matches := englishTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		return "english"
	}
	if matches := chineseTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 3 {
		return "chinese"
	}
	return "none"
}

func describeTitleStyleMismatch(primaryStyle, title string) string {
	currentStyle := titleSequenceStyle(title)
	switch {
	case currentStyle == "none":
		return fmt.Sprintf("inconsistent chapter numbering style: earlier chapters use %s numbering, but %q has no numbering", titleStyleLabel(primaryStyle), title)
	case currentStyle != primaryStyle:
		return fmt.Sprintf("inconsistent chapter numbering style: earlier chapters use %s numbering, but %q uses %s numbering",
			titleStyleLabel(primaryStyle), title, titleStyleLabel(currentStyle))
	default:
		return ""
	}
}

func titleStyleLabel(style string) string {
	switch style {
	case "arabic":
		return "Arabic"
	case "english":
		return "English chapter"
	case "chinese":
		return "Chinese chapter"
	default:
		return "unnumbered"
	}
}

func normalizeChapterTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	if matches := decimalTitleSequencePattern.FindStringSubmatchIndex(title); matches != nil {
		title = strings.TrimSpace(title[matches[1]:])
	} else if matches := englishTitleSequencePattern.FindStringSubmatchIndex(title); matches != nil {
		title = strings.TrimSpace(title[matches[1]:])
	} else if matches := chineseTitleSequencePattern.FindStringSubmatchIndex(title); matches != nil {
		title = strings.TrimSpace(title[matches[1]:])
	}
	title = strings.TrimLeft(title, ":-：.、)） \t")
	return strings.Join(strings.Fields(title), " ")
}

func parseChineseOrdinal(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if value, err := strconv.Atoi(raw); err == nil {
		return value
	}

	digits := map[rune]int{
		'零': 0, '〇': 0,
		'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5,
		'六': 6, '七': 7, '八': 8, '九': 9,
	}
	units := map[rune]int{'十': 10, '百': 100}

	total := 0
	current := 0
	for _, r := range raw {
		if value, ok := digits[r]; ok {
			current = value
			continue
		}
		unit, ok := units[r]
		if !ok {
			return 0
		}
		if current == 0 {
			current = 1
		}
		total += current * unit
		current = 0
	}
	total += current
	return total
}
