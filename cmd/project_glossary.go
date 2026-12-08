package cmd

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/output"
)

// isGlossaryNote reports whether a project note is the project's glossary.
func isGlossaryNote(file string) bool {
	name := strings.ToLower(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)))
	switch name {
	case "glossary", "术语表", "术语", "词汇表", "名词解释":
		return true
	}
	return false
}

var (
	glossaryBoldEntry    = regexp.MustCompile(`^\s*(?:[-*+]\s+)?\*\*(.+?)\*\*(.*)$`)
	glossaryTableRule    = regexp.MustCompile(`^\|?\s*:?-{2,}:?\s*(?:\|\s*:?-{2,}:?\s*)*\|?\s*$`)
	glossaryTermHeader   = regexp.MustCompile(`(?i)^(?:术语|名词|名称|词条|概念|关键词|term|terms|name|concept|keyword|word)$`)
	glossaryMeaning      = regexp.MustCompile(`(?i)^(?:释义|定义|含义|说明|解释|描述|简介|definition|meaning|description|explanation)$`)
	glossaryLetter       = regexp.MustCompile(`^(?:\p{Lu}|\p{Lu}\s*[-–—~]\s*\p{Lu}|[0-9]|#|符号|数字|其他|Symbols|Numbers|Other)$`)
	glossaryLink         = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	glossaryWikiLink     = regexp.MustCompile(`\[\[(?:[^\]|]*\|)?([^\]]*)\]\]`)
	glossaryEmphasis     = regexp.MustCompile("\\*\\*|__|`|~~")
	glossaryParenthetic  = regexp.MustCompile(`\s*(?:（[^（）]*）|\([^()]*\))\s*$`)
	glossaryLeadingParen = regexp.MustCompile(`^\s*(?:（[^（）]*）|\([^()]*\))`)
	glossarySeparator    = regexp.MustCompile(`^\s*(?:——|—|–|：|:|-|=)\s*`)
)

// glossaryEntries reads the terms a glossary note defines, whichever of the
// common layouts it uses: a table with a term column, lines that open with a
// bold term ("**Term**: meaning"), or a heading per term. Each term keeps the
// topic heading it is filed under, so the Graph can show how terms group.
func glossaryEntries(content []byte, headings []markdown.HeadingInfo) []output.GlossaryEntry {
	lines := strings.Split(string(content), "\n")
	code := make([]bool, len(lines))
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			code[i] = true
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			code[i] = true
		}
	}
	// Headings carry 1-based lines; index them by 0-based line.
	headingAt := make(map[int]int, len(headings))
	for i, heading := range headings {
		if heading.Line > 0 {
			headingAt[heading.Line-1] = i
		}
	}
	section := func(line int) int { // the heading a line sits under, or -1
		for line >= 0 {
			if i, ok := headingAt[line]; ok {
				return i
			}
			line--
		}
		return -1
	}
	titleHeading := glossaryTitleHeading(headings)
	group := func(heading int) (string, string) {
		if heading < 0 {
			return "", ""
		}
		info := headings[heading]
		if heading == titleHeading || info.Level == 1 || glossaryLetter.MatchString(strings.TrimSpace(info.Text)) {
			return "", info.ID
		}
		return cleanGlossaryText(info.Text), info.ID
	}

	var entries []output.GlossaryEntry
	seen := make(map[string]bool)
	add := func(term, definition string, heading int) {
		term = glossaryTerm(term)
		key := strings.ToLower(term)
		if term == "" || seen[key] {
			return
		}
		seen[key] = true
		topic, anchor := group(heading)
		entries = append(entries, output.GlossaryEntry{Term: term, Definition: clip(cleanGlossaryText(definition), 280),
			Group: topic, Anchor: anchor})
	}

	for i := 0; i < len(lines); i++ {
		if code[i] {
			continue
		}
		if _, ok := headingAt[i]; ok {
			continue
		}
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "|") && i+1 < len(lines) && glossaryTableRule.MatchString(strings.TrimSpace(lines[i+1])) {
			header := glossaryCells(trimmed)
			termColumn, meaningColumn := -1, -1
			for column, cell := range header {
				name := cleanGlossaryText(cell)
				if termColumn < 0 && glossaryTermHeader.MatchString(name) {
					termColumn = column
				} else if meaningColumn < 0 && glossaryMeaning.MatchString(name) {
					meaningColumn = column
				}
			}
			heading := section(i)
			i += 2
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				if termColumn < 0 {
					continue
				}
				cells := glossaryCells(strings.TrimSpace(lines[i]))
				if termColumn >= len(cells) {
					continue
				}
				definition := ""
				if meaningColumn >= 0 && meaningColumn < len(cells) {
					definition = cells[meaningColumn]
				}
				add(cells[termColumn], definition, heading)
			}
			i--
			continue
		}
		if match := glossaryBoldEntry.FindStringSubmatch(lines[i]); match != nil {
			rest := glossaryLeadingParen.ReplaceAllString(match[2], "")
			rest = glossarySeparator.ReplaceAllString(rest, "")
			if strings.TrimSpace(rest) == "" {
				for j := i + 1; j < len(lines); j++ {
					next := strings.TrimSpace(lines[j])
					if next == "" {
						continue
					}
					if _, isHeading := headingAt[j]; !isHeading && !code[j] && !glossaryBoldEntry.MatchString(lines[j]) {
						rest = next
					}
					break
				}
			}
			add(match[1], rest, section(i))
		}
	}
	if len(entries) > 0 {
		return entries
	}

	// No table or bold entries: each heading with prose under it names a term.
	for index, heading := range headings {
		text := strings.TrimSpace(heading.Text)
		if index == titleHeading || heading.Level == 1 || glossaryLetter.MatchString(text) || heading.Line <= 0 {
			continue
		}
		definition := ""
		for j := heading.Line; j < len(lines); j++ {
			if _, next := headingAt[j]; next {
				break
			}
			if line := strings.TrimSpace(lines[j]); line != "" && !code[j] {
				definition = line
				break
			}
		}
		if definition == "" {
			continue
		}
		parent := -1
		for k := index - 1; k >= 0; k-- {
			if headings[k].Level < heading.Level {
				parent = k
				break
			}
		}
		term := glossaryTerm(text)
		key := strings.ToLower(term)
		if term == "" || seen[key] {
			continue
		}
		seen[key] = true
		topic, _ := group(parent)
		entries = append(entries, output.GlossaryEntry{Term: term, Definition: clip(cleanGlossaryText(definition), 280),
			Group: topic, Anchor: heading.ID})
	}
	return entries
}

// glossaryTitleHeading returns the index of the heading that titles the
// glossary page rather than naming a term or topic, or -1.
func glossaryTitleHeading(headings []markdown.HeadingInfo) int {
	if len(headings) == 0 {
		return -1
	}
	first := headings[0]
	if first.Level == 1 {
		return 0
	}
	peers := 0
	for _, heading := range headings[1:] {
		if heading.Level > first.Level {
			return 0
		}
		if heading.Level == first.Level {
			peers++
		}
	}
	if peers == 0 {
		return 0
	}
	return -1
}

func glossaryCells(row string) []string {
	row = strings.TrimPrefix(strings.TrimSuffix(row, "|"), "|")
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(row); i++ {
		switch {
		case row[i] == '\\' && i+1 < len(row) && row[i+1] == '|':
			cell.WriteByte('|')
			i++
		case row[i] == '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(row[i])
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

func cleanGlossaryText(text string) string {
	text = glossaryWikiLink.ReplaceAllString(text, "$1")
	text = glossaryLink.ReplaceAllString(text, "$1")
	text = glossaryEmphasis.ReplaceAllString(text, "")
	return strings.Join(strings.Fields(text), " ")
}

// glossaryTerm turns a glossary label into the term's name: links and
// emphasis go, as does a trailing gloss such as "（锁步发布）" or "(CI)".
func glossaryTerm(label string) string {
	term := cleanGlossaryText(label)
	if stripped := glossaryParenthetic.ReplaceAllString(term, ""); stripped != "" {
		term = stripped
	}
	term = strings.TrimRight(strings.TrimSpace(term), "：:")
	if term == "" || term == "—" || term == "-" || utf8.RuneCountInString(term) > 64 {
		return ""
	}
	return term
}

func clip(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}
