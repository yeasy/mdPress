package cmd

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/toc"
)

// headingNumber is what one heading of the book shows before its title.
type headingNumber struct {
	// Chapter is the ordinal of a generated chapter label ("Chapter 3"), or 0
	// when the heading takes none.
	Chapter int
	// Label is a generated section number ("3.2"), empty when none is added.
	Label string
	// Ref is the number a cross-reference prints for the heading, whether it
	// was generated or written by the author. Empty when it has neither.
	Ref string
}

// numberingOptions selects which numbers a book's headings take.
type numberingOptions struct {
	// Chapters adds a label to top-level chapters that carry no number.
	Chapters bool
	// Sections is config.SectionNumbersAuto, On or Off.
	Sections string
	// Outline is true when the book lists its chapters (book.yaml,
	// SUMMARY.md). A plain folder of notes is not numbered in auto mode.
	Outline bool
	// Depth is the deepest level numbered, counting the chapter as level 1.
	Depth int
	// Unnumbered marks, by index, headings the author excluded.
	Unnumbered map[int]bool
}

// A heading that opens with a list-like number ("1. Install", "2) Run") is
// numbered by its author. One that opens with a bare number above 99 ("2024
// in review") only starts with a figure.
var writtenStepNumber = regexp.MustCompile(`^\s*(\d{1,3})(\s*[.)、．:：）]\s*|\s+)\S`)

// A chapter's closing summary stands outside the count, as a page of its own
// or as a heading: books list it bare ("本章小结"), not as "1.6 本章小结".
var chapterSummaryTitle = regexp.MustCompile(`^\s*(?:本章小结|本章总结|本章回顾|小结|(?i:(?:chapter\s+)?summary|recap))\s*$`)

// A title copied from a file name keeps the underscore after its number:
// "30_智能的半衰期", "02_Install". A figure such as "10_000 users" is not one.
var fileNameNumber = regexp.MustCompile(`^\s*(\d{1,3})_+\s*([^\s\d_].*)$`)

// displayTitle returns a chapter title as readers see it. A number taken over
// from a file name is the author's own, so it is kept, without the underscore.
func displayTitle(title string) string {
	return fileNameNumber.ReplaceAllString(title, "$1 $2")
}

// "一、" and "二." open a section the way "第一节" does.
var chineseListOrdinal = regexp.MustCompile(`^\s*([一二三四五六七八九十百]+)\s*[、.．]\s*\S`)

var chineseSectionOrdinal = regexp.MustCompile(`^\s*第\s*([一二三四五六七八九十百千零〇两\d]+)\s*节`)

// writtenSectionNumber reports whether a section heading carries a number its
// author wrote. parts is that number split at its dots, or nil when the
// number does not say where the section stands ("1. Install").
func writtenSectionNumber(text string) (parts []int, written bool) {
	for _, pattern := range []*regexp.Regexp{chineseSectionOrdinal, chineseListOrdinal} {
		if match := pattern.FindStringSubmatch(text); match != nil {
			if value := parseChineseOrdinal(match[1]); value > 0 {
				return []int{value}, true
			}
			return nil, true
		}
	}
	if match := decimalTitleSequencePattern.FindStringSubmatch(text); len(match) >= 2 && strings.Contains(match[1], ".") {
		for _, field := range strings.Split(match[1], ".") {
			value, err := strconv.Atoi(field)
			if err != nil {
				return nil, true
			}
			parts = append(parts, value)
		}
		return parts, true
	}
	if match := writtenStepNumber.FindStringSubmatch(text); match != nil {
		value, err := strconv.Atoi(match[1])
		return nil, err == nil && (strings.TrimSpace(match[2]) != "" || value <= 99)
	}
	return nil, false
}

// chapterOrdinals gives every top-level chapter its place among the chapters,
// leaving 0 for the pages around them: the title page, front and back matter.
// bare marks chapters whose title carries no number of its own. A number the
// author wrote is kept, and the count goes on from it. Numbers that start
// again in a new part of the book, such as a year of articles, restart it,
// and restarts reports that they did.
func chapterOrdinals(headings []toc.HeadingInfo) (ordinal []int, bare []bool, restarts bool) {
	ordinal = make([]int, len(headings))
	bare = make([]bool, len(headings))
	next := 1
	// Chapters counted so far, until the author's own numbering is seen.
	var counted []int
	written, newPart := false, false
	for i, heading := range headings {
		if heading.Chapter && heading.Section != "" {
			newPart = true
		}
		if !heading.Chapter || isNonChapterPage(heading) {
			continue
		}
		// Recognize leading front matter without advancing the chapter counter.
		if next == 1 {
			switch strings.ToLower(strings.TrimSpace(heading.Text)) {
			case "preface", "foreword", "前言", "序言", "序":
				continue
			}
		}
		if seq, ok := extractTitleSequence(heading.Text); ok {
			root, _, _ := strings.Cut(seq, ".")
			if value, err := strconv.Atoi(root); err == nil && value <= math.MaxInt-len(headings) {
				// The author's first number starts below our count: the
				// pages counted before it ("About this edition") come
				// before the chapters, they are not chapters.
				if !written && value < next {
					for _, earlier := range counted {
						ordinal[earlier], bare[earlier] = 0, false
					}
					next = value
				}
				if newPart {
					restarts = restarts || written && value < next
					next = value
				}
				next = max(next, value)
			}
			written = true
		} else if writtenChapterNumber.MatchString(heading.Text) {
			written = true
		} else {
			bare[i] = true
		}
		newPart = false
		ordinal[i] = next
		next++
		if !written {
			counted = append(counted, i)
		}
	}
	return ordinal, bare, restarts
}

// numberBookHeadings numbers the book's headings, given in reading order: a
// chapter's own entry (Subheading false) followed by the headings inside it.
// A chapter nested under another in the outline is a section of it.
//
// Headings the author numbered are left as written and the count goes on
// from them. Auto mode looks at each level of a book numbered by hand on its
// own. Where its author numbers the sections, the bare ones among them ("Summary", "Further reading") are
// bare on purpose, and so is all that stands below those. The subsections of
// "3.4" still become "3.4.1" if the author numbered none. A collection whose
// chapter numbers start again in a later part, such as a blog with its
// articles numbered by year, takes no section numbers: each article stands
// alone, and "1.1" would name a section in several of them.
func numberBookHeadings(headings []toc.HeadingInfo, opts numberingOptions) []headingNumber {
	numbers := make([]headingNumber, len(headings))
	ordinal, bare, restarts := chapterOrdinals(headings)

	// A chapter that has chapters of its own under it is an introduction to
	// them: they are its sections, and its own headings stay unnumbered.
	introduces := make([]bool, len(headings))
	last := map[int]int{}
	for i, heading := range headings {
		if heading.Subheading {
			continue
		}
		if parent, ok := last[heading.Level-1]; ok {
			introduces[parent] = true
		}
		last[heading.Level] = i
		for level := range last {
			if level > heading.Level {
				delete(last, level)
			}
		}
	}

	type open struct {
		level int
		index int
		// counted is false below a heading that stands outside the count.
		counted bool
	}
	var (
		stack   []open
		counts  = map[int]int{} // by depth, the chapter being 1
		chapter int
		intro   bool
		// Sections at each depth the author numbered, and all of them.
		byHand, total = map[int]int{}, map[int]int{}
		// Where a generated number stands: its depth and the heading above it.
		depths  = make([]int, len(headings))
		parents = make([]int, len(headings))
	)
	for i, heading := range headings {
		if heading.Chapter {
			chapter = ordinal[i]
			stack = append(stack[:0], open{level: heading.Level, index: i, counted: true})
			clear(counts)
			intro = introduces[i]
			if chapter > 0 {
				numbers[i].Ref = strconv.Itoa(chapter)
				if bare[i] && opts.Chapters {
					numbers[i].Chapter = chapter
				}
			}
			continue
		}
		if chapter == 0 || len(stack) == 0 {
			continue
		}
		if heading.Subheading && intro {
			continue
		}
		for len(stack) > 1 && stack[len(stack)-1].level >= heading.Level {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		stack = append(stack, open{level: heading.Level, index: i})
		depth := len(stack)
		if !heading.Subheading {
			intro = introduces[i]
		}
		if !parent.counted || depth > opts.Depth || opts.Unnumbered[i] || chapterSummaryTitle.MatchString(heading.Text) {
			continue
		}
		for deeper := range counts {
			if deeper > depth {
				delete(counts, deeper)
			}
		}
		total[depth]++
		if parts, written := writtenSectionNumber(heading.Text); written {
			byHand[depth]++
			// "3.2" two levels down in chapter 3, or "第二节": the count
			// goes on from it. Any other number is left alone, with nothing
			// counted below it.
			switch {
			case len(parts) == depth && parts[0] == chapter:
				counts[depth] = parts[depth-1]
			case len(parts) == 1 && depth == 2:
				counts[depth] = parts[0]
			default:
				continue
			}
			stack[len(stack)-1].counted = true
			numbers[i].Ref = sectionLabel(chapter, counts, depth)
			continue
		}
		depths[i], parents[i] = depth, parent.index
		counts[depth]++
		stack[len(stack)-1].counted = true
		numbers[i].Label = sectionLabel(chapter, counts, depth)
		numbers[i].Ref = numbers[i].Label
	}

	// The deepest level the author numbers: nothing is added at it or above.
	// Numbers on the sections over "1.1 Setup" could repeat that "1.1". A few
	// written numbers in a book that has hardly any do not count.
	authored, written, sections := 0, 0, 0
	for depth, all := range total {
		written += byHand[depth]
		sections += all
		if byHand[depth]*5 >= all {
			authored = max(authored, depth)
		}
	}
	if written*5 < sections {
		authored = 0
	}
	auto := opts.Sections == config.SectionNumbersAuto && opts.Outline && !restarts
	for i := range numbers {
		if numbers[i].Label == "" || opts.Sections == config.SectionNumbersOn {
			continue
		}
		// A parent that shows no number leaves its sections without one.
		if parent := parents[i]; !auto || depths[i] <= authored || numbers[parent].Ref == "" {
			numbers[i].Label, numbers[i].Ref = "", ""
		}
	}
	return numbers
}

// sectionLabel joins a chapter number and the counts below it, down to
// depth: "3.2.1".
func sectionLabel(chapter int, counts map[int]int, depth int) string {
	var label strings.Builder
	label.WriteString(strconv.Itoa(chapter))
	for level := 2; level <= depth; level++ {
		label.WriteByte('.')
		label.WriteString(strconv.Itoa(counts[level]))
	}
	return label.String()
}
