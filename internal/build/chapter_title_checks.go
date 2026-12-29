// chapter_title_checks.go validates chapter numbering and title consistency
// between SUMMARY.md and the chapters' own headings.
package build

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/internal/markdown"
)

var (
	DecimalTitleSequencePattern = regexp.MustCompile(`^\s*(\d+(?:\.\d+)*)(?:\s*[.)、．:：）-]\s*|\s+|$)`)
	chineseTitleSequencePattern = regexp.MustCompile(`^\s*第\s*([一二三四五六七八九十百零〇两\d]+)\s*([章节篇部卷])`)
	EnglishTitleSequencePattern = regexp.MustCompile(`^\s*(?:Chapter|CHAPTER)\s+(\d+(?:\.\d+)*)\b`)
)

type chapterHeadingRecord struct {
	Depth        int
	File         string
	SummaryTitle string
	Heading      markdown.HeadingInfo
}

type chapterHeadingWarning struct {
	File       string
	Diagnostic markdown.Diagnostic
}

func ValidateChapterTitleSequence(summaryTitle string, headings []markdown.HeadingInfo) *markdown.Diagnostic {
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

// Chinese ordinals and plain numbers can also coexist at one level.
func compatibleTitleStyles(a, b string) bool {
	return a == b || a == "none" || b == "none" ||
		a == "chinese" && b == "arabic" || a == "arabic" && b == "chinese"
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

	// A book may use "Chapter 1", "1.1" and "1.1.1" even when each
	// heading starts its own file. Compare only peers in the numbering.
	type level struct{ outline, numbering int }
	styles := make(map[level]string)
	for _, record := range records {
		title := record.Heading.Text
		style, number := titleNumbering(title)
		if style == "none" {
			continue
		}
		depth := level{record.Depth, strings.Count(number, ".")}
		primary := styles[depth]
		if primary == "" {
			styles[depth] = style
			continue
		}
		if !compatibleTitleStyles(primary, style) {
			warnings = append(warnings, chapterHeadingWarning{
				File: record.File,
				Diagnostic: markdown.Diagnostic{
					Rule:    "book-title-style",
					Line:    max(record.Heading.Line, 1),
					Column:  max(record.Heading.Column, 1),
					Message: describeTitleStyleMismatch(primary, title),
				},
			})
		}
	}

	// A SUMMARY title differing from the file's first heading is not
	// reported. A short sidebar label over a longer page heading ("FAQ" over
	// "Frequently Asked Questions") is the normal shape of a docs site,
	// GitBook defines the link text as independent of the page, and the
	// SUMMARY title wins by a documented rule. validate dropped this warning
	// in v0.8.3 for that reason; the build kept printing it, 15 times on this
	// project's own manual, burying the warnings that mattered.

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

func titleNumbering(title string) (style, number string) {
	if m := DecimalTitleSequencePattern.FindStringSubmatch(title); m != nil {
		return "arabic", m[1]
	}
	if m := EnglishTitleSequencePattern.FindStringSubmatch(title); m != nil {
		return "english", m[1]
	}
	if m := chineseTitleSequencePattern.FindStringSubmatch(title); m != nil {
		return "chinese", m[1]
	}
	return "none", ""
}

func extractTitleSequence(title string) (string, bool) {
	style, number := titleNumbering(title)
	if style == "chinese" {
		value := ParseChineseOrdinal(number)
		if value <= 0 && !strings.ContainsAny(number, "零〇0") {
			return "", false
		}
		return strconv.Itoa(value), true
	}
	return number, number != ""
}

func TitleSequenceStyle(title string) string {
	style, _ := titleNumbering(title)
	return style
}

func describeTitleStyleMismatch(primaryStyle, title string) string {
	currentStyle := TitleSequenceStyle(title)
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
	if matches := DecimalTitleSequencePattern.FindStringSubmatchIndex(title); matches != nil {
		title = strings.TrimSpace(title[matches[1]:])
	} else if matches := EnglishTitleSequencePattern.FindStringSubmatchIndex(title); matches != nil {
		title = strings.TrimSpace(title[matches[1]:])
	} else if matches := chineseTitleSequencePattern.FindStringSubmatchIndex(title); matches != nil {
		title = strings.TrimSpace(title[matches[1]:])
	}
	title = strings.TrimLeft(title, ":-：.、)） \t")
	return strings.Join(strings.Fields(title), " ")
}

func ParseChineseOrdinal(raw string) int {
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
