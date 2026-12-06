// summary.go parses chapter structure from SUMMARY.md.
// SUMMARY.md uses Markdown link lists to define chapter order in a GitBook-compatible format.
//
// Format example:
//
//	# Summary
//
//	* [Preface](preface.md)
//	* [Chapter 1](chapter01/README.md)
//	  * [Section 1.1](chapter01/section01.md)
//	* [Chapter 2](chapter02/README.md)
package config

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// uriSchemePattern recognizes a link to a web page or other resource rather
// than a chapter file ("https://…", "mailto:…"). Two or more scheme
// characters, so a Windows drive letter is not mistaken for one.
var uriSchemePattern = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.\-]+:|//)`)

// isSummaryTitle reports whether a level-1 SUMMARY.md heading is the file's
// conventional self-title rather than a part label. Other h1 labels are kept:
// mdBook books use "# Part One" headings for numbered parts.
func isSummaryTitle(label string) bool {
	switch strings.ToLower(label) {
	case "summary", "table of contents", "contents", "toc":
		return true
	case "目录", "目次", "차례", "목차":
		return true
	}
	return false
}

// ParseSummary parses chapter definitions from SUMMARY.md.
// Nesting is expressed with indentation: two spaces or one tab per level.
func ParseSummary(path string) ([]ChapterDef, error) {
	// Limit file size to guard against malformed or malicious inputs.
	// Check size via os.Stat before reading to avoid loading large files into memory.
	const maxSummarySize = 10 * 1024 * 1024 // 10MB
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to stat SUMMARY.md: %w", err)
	}
	if info.Size() > int64(maxSummarySize) {
		return nil, fmt.Errorf("SUMMARY.md is too large (%d bytes; max allowed is %d bytes)", info.Size(), maxSummarySize)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open SUMMARY.md: %w", err)
	}
	defer f.Close() //nolint:errcheck

	chapters, err := parseSummaryReader(io.LimitReader(f, int64(maxSummarySize)+1), nil)
	if err != nil {
		return nil, err
	}
	resolveFolderChapters(filepath.Dir(path), chapters)

	// Detect silent truncation from LimitReader: if we consumed exactly the
	// limit, the file may have grown between Stat and Open (TOCTOU).
	var probe [1]byte
	if _, readErr := io.ReadFull(io.LimitReader(f, 1), probe[:]); readErr == nil {
		return nil, fmt.Errorf("SUMMARY.md exceeds size limit (%d bytes)", maxSummarySize)
	}

	return chapters, nil
}

func parseSummaryReader(r io.Reader, onChapter func(line, indent int)) ([]ChapterDef, error) {
	var chapters []ChapterDef
	// Track nesting with a stack of (indent, *[]ChapterDef).
	type stackFrame struct {
		indent int
		list   *[]ChapterDef
	}
	stack := []stackFrame{{indent: -1, list: &chapters}}
	// Group label from the most recent heading, pending attachment to the next
	// chapter parsed.
	pendingSection := ""
	// Chapter files listed so far, by cleaned path.
	seenFiles := make(map[string]bool)

	// Belt-and-suspenders: also limit the reader to guard against TOCTOU
	// races where the file could grow between Stat and Open.
	scanner := bufio.NewScanner(r)
	lineNum := 0
	for scanner.Scan() {
		line := scanner.Text()
		lineNum++

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// A heading groups the chapters that follow it. GitBook and HonKit use
		// "## Part I" this way, and dropping them collapsed a structured book
		// into one flat, unscannable sidebar. The label is held here and
		// attached to the next chapter parsed.
		if strings.HasPrefix(trimmed, "#") {
			label := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			// "# Summary" (or a localized equivalent) is the document's own
			// title — the GitBook and mdBook convention — not a part label;
			// treating it as one stamped "Summary" over the first group of
			// chapters in the sidebar, the ePub nav and the PDF contents.
			if label != "" && (!strings.HasPrefix(trimmed, "# ") || !isSummaryTitle(label)) {
				pendingSection = label
			}
			continue
		}

		// Parse indentation depth.
		indent := countIndent(line)

		// Only accept list items whose primary content is a single link.
		// This skips prose lines that happen to contain inline links
		// (e.g., navigation guides like "* `A轨`：从 [第一章](…) → …").
		title, dest, ok := parseSummaryItem(trimmed)
		if !ok {
			// Lines with a list marker but no direct link may be navigation
			// prose or a formatting issue — skip silently.
			continue
		}
		file, fragment, external := splitSummaryDestination(dest)

		// Skip entries that add no chapter file, keeping the pending label so
		// it lands on the next real chapter instead of being lost here:
		//   - anchor-only links such as #introduction;
		//   - links to web pages;
		//   - links into a chapter already listed ("ch1.md#install" under
		//     "ch1.md"), which GitBook uses to list a chapter's sections. The
		//     chapter is rendered once; the section is reached through the
		//     chapter's own headings. Entries nested under such a link attach
		//     to the enclosing chapter.
		if file == "" || external || (fragment != "" && seenFiles[summaryFileKey(file)]) {
			continue
		}
		seenFiles[summaryFileKey(file)] = true
		if onChapter != nil {
			onChapter(lineNum, indent)
		}
		section := pendingSection
		pendingSection = ""

		ch := ChapterDef{
			Title:   title,
			File:    file,
			Section: section,
		}

		// Pop the stack until the parent indent is smaller.
		for len(stack) > 1 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}

		// Append to the current nesting level.
		parent := stack[len(stack)-1].list
		*parent = append(*parent, ch)

		// Push the current entry sections to support nested children.
		newEntry := &(*parent)[len(*parent)-1]
		stack = append(stack, stackFrame{indent: indent, list: &newEntry.Sections})
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read SUMMARY.md: %w", err)
	}

	return chapters, nil
}

// countIndent counts leading indentation, treating tabs as two spaces.
func countIndent(line string) int {
	indent := 0
	for _, ch := range line {
		switch ch {
		case ' ':
			indent++
		case '\t':
			indent += 2
		default:
			return indent
		}
	}
	return indent
}

// parseSummaryItem parses a SUMMARY.md line that is a list item holding
// exactly one inline link, "* [Title](destination)", and returns the link
// text and raw destination. Bullet ("*", "+", "-") and ordered ("1.", "1)")
// list markers are accepted, as in CommonMark.
func parseSummaryItem(line string) (title, dest string, ok bool) {
	rest, ok := cutListMarker(line)
	if !ok {
		return "", "", false
	}
	rest = cutLeadingIcon(rest)
	text, rest, ok := cutLinkText(rest)
	if !ok || strings.TrimSpace(text) == "" {
		return "", "", false
	}
	dest, rest, ok = cutLinkDestination(rest)
	if !ok || strings.TrimSpace(rest) != "" {
		return "", "", false
	}
	return strings.TrimSpace(text), dest, true
}

// cutListMarker strips a list marker and the whitespace after it.
func cutListMarker(line string) (string, bool) {
	i := 0
	switch {
	case line == "":
		return "", false
	case line[0] == '*' || line[0] == '+' || line[0] == '-':
		i = 1
	default:
		for i < len(line) && i < 9 && line[i] >= '0' && line[i] <= '9' {
			i++
		}
		if i == 0 || i >= len(line) || (line[i] != '.' && line[i] != ')') {
			return "", false
		}
		i++
	}
	if i >= len(line) || (line[i] != ' ' && line[i] != '\t') {
		return "", false
	}
	return strings.TrimLeft(line[i:], " \t"), true
}

// cutLeadingIcon drops an icon written before an entry's link, as in
// "- 📁 [Post](2026/post/)". Only symbols and the joiners and variation
// selectors that build emoji are dropped, so a prose line that merely
// contains a link still does not count as an entry.
func cutLeadingIcon(s string) string {
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSymbol(r) && r != '\u200d' && !unicode.Is(unicode.Variation_Selector, r) {
			break
		}
		i += size
	}
	if i == 0 {
		return s
	}
	rest := strings.TrimLeft(s[i:], " \t")
	if !strings.HasPrefix(rest, "[") {
		return s
	}
	return rest
}

// resolveFolderChapters points an entry that links to a folder at the
// chapter inside it: the folder's README.md or index.md, the Markdown file
// named like the folder (less a leading number), or its only Markdown file. A folder with none of these is left for the build to
// report. dir is the directory SUMMARY.md links are relative to.
func resolveFolderChapters(dir string, chapters []ChapterDef) {
	for i := range chapters {
		if file := folderChapter(dir, chapters[i].File); file != "" {
			chapters[i].File = file
		}
		resolveFolderChapters(dir, chapters[i].Sections)
	}
}

func folderChapter(dir, file string) string {
	if file == "" || strings.HasSuffix(strings.ToLower(file), ".md") || strings.HasSuffix(strings.ToLower(file), ".markdown") {
		return ""
	}
	folder := filepath.Join(dir, filepath.FromSlash(file))
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return ""
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return ""
	}
	var markdown []string
	for _, entry := range entries {
		name := entry.Name()
		lower := strings.ToLower(name)
		if entry.IsDir() || strings.HasPrefix(name, ".") ||
			(!strings.HasSuffix(lower, ".md") && !strings.HasSuffix(lower, ".markdown")) {
			continue
		}
		markdown = append(markdown, name)
	}
	pick := ""
	for _, preferred := range []string{"readme.md", "index.md"} {
		for _, name := range markdown {
			if strings.ToLower(name) == preferred {
				pick = name
				break
			}
		}
		if pick != "" {
			break
		}
	}
	if pick == "" {
		// A folder holding a post and its translation names the post after
		// itself: "07_Title/Title.md" beside "07_Title/Title_en.md".
		folderName := strings.TrimLeft(filepath.Base(folder), "0123456789")
		folderName = strings.TrimLeft(folderName, "_-. ")
		for _, name := range markdown {
			if strings.EqualFold(strings.TrimSuffix(name, filepath.Ext(name)), folderName) {
				pick = name
				break
			}
		}
	}
	if pick == "" && len(markdown) == 1 {
		pick = markdown[0]
	}
	if pick == "" {
		return ""
	}
	return path.Join(strings.TrimSuffix(filepath.ToSlash(file), "/"), pick)
}

// cutLinkText parses "[text]" at the start of s, allowing balanced brackets
// and backslash escapes inside, and returns the unescaped text and the rest.
func cutLinkText(s string) (text, rest string, ok bool) {
	if !strings.HasPrefix(s, "[") {
		return "", "", false
	}
	var b strings.Builder
	depth := 0
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]):
			i++
			b.WriteByte(s[i])
			continue
		case c == '[':
			depth++
		case c == ']':
			if depth == 0 {
				return b.String(), s[i+1:], true
			}
			depth--
		}
		b.WriteByte(c)
	}
	return "", "", false
}

// cutLinkDestination parses "(destination "optional title")" at the start of
// s following CommonMark: the destination is either <…> (which may contain
// spaces) or a run of non-space characters with balanced parentheses, and
// backslash escapes are resolved. The title is dropped. It returns the
// destination and the text after the closing parenthesis.
func cutLinkDestination(s string) (dest, rest string, ok bool) {
	if !strings.HasPrefix(s, "(") {
		return "", "", false
	}
	i := skipSpaces(s, 1)
	var b strings.Builder
	if i < len(s) && s[i] == '<' {
		for i++; ; i++ {
			if i >= len(s) || s[i] == '<' {
				return "", "", false
			}
			if s[i] == '>' {
				i++
				break
			}
			if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
				i++
			}
			b.WriteByte(s[i])
		}
	} else {
		depth := 0
	scan:
		for ; i < len(s); i++ {
			switch c := s[i]; {
			case c == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]):
				i++
			case c == ' ' || c == '\t':
				break scan
			case c == '(':
				depth++
			case c == ')':
				if depth == 0 {
					break scan
				}
				depth--
			}
			b.WriteByte(s[i])
		}
	}
	i = skipSpaces(s, i)
	if i < len(s) && (s[i] == '"' || s[i] == '\'' || s[i] == '(') {
		closer := s[i]
		if closer == '(' {
			closer = ')'
		}
		for i++; i < len(s) && s[i] != closer; i++ {
			if s[i] == '\\' {
				i++
			}
		}
		if i >= len(s) {
			return "", "", false
		}
		i = skipSpaces(s, i+1)
	}
	if i >= len(s) || s[i] != ')' {
		return "", "", false
	}
	return b.String(), s[i+1:], true
}

func skipSpaces(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func isASCIIPunct(c byte) bool {
	return strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", c) >= 0
}

// splitSummaryDestination splits a link destination into the chapter file it
// names and the fragment after '#'. The file is percent-decoded
// ("ch%202.md" names "ch 2.md"); a query string is dropped. external reports
// a link to a web page or other non-file resource.
func splitSummaryDestination(dest string) (file, fragment string, external bool) {
	dest = strings.TrimSpace(dest)
	if uriSchemePattern.MatchString(dest) {
		return "", "", true
	}
	file, fragment, _ = strings.Cut(dest, "#")
	file, _, _ = strings.Cut(file, "?")
	if decoded, err := url.PathUnescape(file); err == nil {
		file = decoded
	}
	return file, fragment, false
}

// summaryFileKey identifies a chapter file for de-duplication, so "./ch1.md"
// and "ch1.md" are the same chapter.
func summaryFileKey(file string) string {
	return path.Clean(file)
}
