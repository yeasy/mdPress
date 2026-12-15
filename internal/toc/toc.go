// Package toc generates and renders tables of contents.
// It builds a hierarchical structure from headings and renders HTML navigation.
package toc

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
)

// HeadingInfo stores heading metadata parsed from Markdown.
type HeadingInfo struct {
	Level int    // Heading level from 1 to 6.
	Text  string // Heading text.
	ID    string // Unique heading identifier, typically used as an anchor.
	// Section is the SUMMARY.md part heading this chapter starts, carried on
	// the chapter's own top-level entry. The printed contents renders it as
	// an unlinked group label; it used to be dropped, flattening a grouped
	// book into one undifferentiated list.
	Section string
	// Chapter marks a top-level authored chapter. Number is its generated label's ordinal.
	Chapter bool
	Number  int
	// Label is a section number added before the title ("1.2"), empty when
	// the heading takes none or carries one of its own.
	Label string
	// Ungrouped ends the preceding part, for example before a generated glossary.
	Ungrouped bool
	// The print renderer uses the owning chapter to resolve colliding heading IDs.
	SourceChapter string
	// SourceFile is the chapter's Markdown file relative to the book root, as
	// SUMMARY.md lists it. Chapter numbering uses it to tell the book's own
	// root README, its title page, from a chapter.
	SourceFile string
	Subheading bool
}

// TOCEntry represents one node in the TOC tree.
type TOCEntry struct {
	Level         int
	Title         string
	ID            string
	Section       string
	Chapter       bool
	Number        int
	Label         string
	Ungrouped     bool
	SourceChapter string
	Subheading    bool
	PageNum       int
	Children      []TOCEntry
}

// Generator builds hierarchical TOC trees from flat heading lists.
type Generator struct {
	// language selects the table title and chapter labels.
	language string
}

// NewGenerator creates a new TOC generator that renders an English heading.
func NewGenerator() *Generator {
	return &Generator{}
}

// NewGeneratorForLanguage creates a TOC generator whose rendered heading is
// written in the book's language.
func NewGeneratorForLanguage(language string) *Generator {
	return &Generator{language: language}
}

// contentsHeadings maps a base language code to the wording of the TOC page
// heading. A printed table of contents that carries no heading at all reads as
// a stray list of links, so one is always rendered; unknown languages fall
// back to English, matching the default language in book.yaml.
var contentsHeadings = map[string]string{
	"en": "Contents",
	"zh": "目录",
	"ja": "目次",
	"ko": "목차",
	"fr": "Sommaire",
	"de": "Inhalt",
	"es": "Índice",
	"pt": "Sumário",
	"it": "Indice",
	"ru": "Содержание",
}

// contentsHeading returns the localized "Contents" wording for language.
func contentsHeading(language string) string {
	if heading, ok := contentsHeadings[baseLanguage(language)]; ok {
		return heading
	}
	return contentsHeadings["en"]
}

func baseLanguage(language string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(language)), "-")
	return base
}

var chapterLabelFormats = map[string]string{
	"ja": "第%d章", "ko": "제%d장", "fr": "Chapitre %d", "de": "Kapitel %d",
	"es": "Capítulo %d", "pt": "Capítulo %d", "it": "Capitolo %d", "ru": "Глава %d",
}

// ChapterLabel returns the label a generated chapter number is shown with,
// in the book's language: "Chapter 3", "第三章".
func ChapterLabel(language string, number int) string {
	return chapterLabel(language, number)
}

func chapterLabel(language string, number int) string {
	base := baseLanguage(language)
	if base == "zh" {
		return "第" + chineseNumber(number) + "章"
	}
	if format := chapterLabelFormats[base]; format != "" {
		return fmt.Sprintf(format, number)
	}
	return "Chapter " + strconv.Itoa(number)
}

func chineseNumber(number int) string {
	if number >= 10000 {
		return strconv.Itoa(number)
	}
	digits := []rune("零一二三四五六七八九")
	units := []rune("十百千")
	var label strings.Builder
	pendingZero := false
	divisor := 1000
	for place := 3; place >= 0; place-- {
		digit := number / divisor
		number %= divisor
		divisor /= 10
		if digit == 0 {
			pendingZero = label.Len() > 0
			continue
		}
		if pendingZero {
			label.WriteRune(digits[0])
			pendingZero = false
		}
		if digit != 1 || place != 1 || label.Len() > 0 {
			label.WriteRune(digits[digit])
		}
		if place > 0 {
			label.WriteRune(units[place-1])
		}
	}
	return label.String()
}

// Generate builds a hierarchical TOC tree from document-order headings.
func (g *Generator) Generate(headings []HeadingInfo) []TOCEntry {
	if len(headings) == 0 {
		return []TOCEntry{}
	}

	// Track nesting with a pointer stack to avoid losing child references.
	var stack []*TOCEntry
	var root []*TOCEntry

	for _, heading := range headings {
		entry := &TOCEntry{
			Level:         heading.Level,
			Title:         heading.Text,
			ID:            heading.ID,
			Section:       heading.Section,
			Chapter:       heading.Chapter,
			Number:        heading.Number,
			Label:         heading.Label,
			Ungrouped:     heading.Ungrouped,
			SourceChapter: heading.SourceChapter,
			Subheading:    heading.Subheading,
			Children:      []TOCEntry{},
		}

		// Pop until the parent level is lower than the current entry level.
		for len(stack) > 0 && stack[len(stack)-1].Level >= entry.Level {
			stack = stack[:len(stack)-1]
		}

		if len(stack) == 0 {
			root = append(root, entry)
		} else {
			parent := stack[len(stack)-1]
			parent.Children = append(parent.Children, *entry)
			// Re-point to the appended child entry stored inside parent.Children.
			entry = &parent.Children[len(parent.Children)-1]
		}

		stack = append(stack, entry)
	}

	// Convert the root pointer slice back into values.
	result := make([]TOCEntry, len(root))
	for i, r := range root {
		result[i] = *r
	}
	return result
}

// RenderHTML renders the TOC tree as nested HTML navigation.
func (g *Generator) RenderHTML(entries []TOCEntry) string {
	if len(entries) == 0 {
		return ""
	}

	var buf strings.Builder
	buf.WriteString(`<nav class="toc">` + "\n")
	fmt.Fprintf(&buf, "  <h1 class=\"toc-title\">%s</h1>\n", utils.EscapeHTML(contentsHeading(g.language)))
	g.renderEntries(&buf, entries, "toc-list", "  ")
	buf.WriteString(`</nav>` + "\n")

	return buf.String()
}

// PageSlotAttr marks the element that holds an entry's printed page number.
// The PDF generator prints the document once to learn which page each anchor
// landed on, then fills these slots in and prints again — the slot is left
// empty and reserved on the first pass so that filling it in cannot change the
// layout, and therefore cannot invalidate the very page numbers being written.
const PageSlotAttr = "data-toc-page"

const (
	// ChapterTargetAttr marks a link to the unique chapter container.
	ChapterTargetAttr = "data-toc-chapter"
	// SubheadingTargetAttr gives the owner of a raw heading ID.
	SubheadingTargetAttr = "data-toc-subheading"
)

func (g *Generator) renderEntries(buf *strings.Builder, entries []TOCEntry, listClass, indent string) {
	fmt.Fprintf(buf, "%s<ul class=\"%s\">\n", indent, listClass)
	itemIndent := indent + "  "
	for i := 0; i < len(entries); {
		entry := entries[i]
		// A SUMMARY may start with its own localized Contents label.
		if listClass == "toc-list" && i == 0 && strings.EqualFold(strings.TrimSpace(entry.Section), contentsHeading(g.language)) {
			entry.Section = ""
		}
		if listClass == "toc-list" && entry.Section != "" {
			end := i + 1
			for end < len(entries) && entries[end].Section == "" && !entries[end].Ungrouped {
				end++
			}
			fmt.Fprintf(buf, "%s<li class=\"toc-section\"><span class=\"toc-section-title\">%s</span>\n", itemIndent, utils.EscapeHTML(entry.Section))
			g.renderEntries(buf, entries[i:end], "toc-part-entries", itemIndent+"  ")
			fmt.Fprintf(buf, "%s</li>\n", itemIndent)
			i = end
			continue
		}
		g.renderEntry(buf, entry, itemIndent)
		i++
	}
	fmt.Fprintf(buf, "%s</ul>\n", indent)
}

func (g *Generator) renderEntry(buf *strings.Builder, entry TOCEntry, indent string) {
	item := "<li>"
	if entry.Chapter {
		item = `<li class="toc-chapter">`
	}
	id := utils.EscapeAttr(entry.ID)
	fmt.Fprintf(buf, `%s%s<a href="#%s">`, indent, item, id)
	if entry.Number > 0 {
		fmt.Fprintf(buf, `<span class="toc-entry-number">%s</span> `, utils.EscapeHTML(chapterLabel(g.language, entry.Number)))
	} else if entry.Label != "" {
		fmt.Fprintf(buf, `<span class="toc-entry-number">%s</span> `, utils.EscapeHTML(entry.Label))
	}
	buf.WriteString(`<span class="toc-entry-title"`)
	if entry.SourceChapter != "" {
		attr := ChapterTargetAttr
		if entry.Subheading {
			attr = SubheadingTargetAttr
		}
		fmt.Fprintf(buf, ` %s="%s"`, attr, utils.EscapeAttr(entry.SourceChapter))
	}
	page := ""
	if entry.PageNum > 0 {
		page = strconv.Itoa(entry.PageNum)
	}
	fmt.Fprintf(buf, `>%s</span><span class="toc-leader"></span><span class="toc-pageno" %s="%s">%s</span></a>`, utils.EscapeHTML(entry.Title), PageSlotAttr, id, page)
	if len(entry.Children) > 0 {
		buf.WriteByte('\n')
		g.renderEntries(buf, entry.Children, "toc-subentries", indent+"  ")
		buf.WriteString(indent)
	}
	buf.WriteString("</li>\n")
}

// getEntry performs a depth-first lookup by entry ID.
func getEntry(entries []TOCEntry, id string) *TOCEntry {
	for i := range entries {
		if entries[i].ID == id {
			return &entries[i]
		}
		if found := getEntry(entries[i].Children, id); found != nil {
			return found
		}
	}
	return nil
}

// flattenToList flattens the TOC tree into a linear list while preserving order.
func flattenToList(entries []TOCEntry) []TOCEntry {
	var result []TOCEntry

	var flatten func([]TOCEntry)
	flatten = func(children []TOCEntry) {
		for _, entry := range children {
			result = append(result, TOCEntry{
				Level:   entry.Level,
				Title:   entry.Title,
				ID:      entry.ID,
				PageNum: entry.PageNum,
			})
			flatten(entry.Children)
		}
	}

	flatten(entries)
	return result
}

// CountEntries returns the total number of TOC entries, including descendants.
func CountEntries(entries []TOCEntry) int {
	count := len(entries)
	for _, entry := range entries {
		count += CountEntries(entry.Children)
	}
	return count
}
