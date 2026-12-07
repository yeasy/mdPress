package config

import (
	"bytes"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// SummaryEntry is one chapter entry of a SUMMARY.md file.
type SummaryEntry struct {
	// Line is the entry's zero-based line in the file.
	Line  int
	Title string
	// Destination is the link's path as written, unescaped and relative to
	// the SUMMARY.md folder; a link to a folder keeps its trailing slash.
	Destination string
	// Chapter is the Markdown file the entry opens, relative to the same
	// folder: the destination itself, or the file chosen inside a folder.
	Chapter string
}

// SummaryEntries lists the chapter entries of a SUMMARY.md, in file order.
// dir is the folder its links are relative to; when empty, links to folders
// are not resolved to the chapter inside them.
func SummaryEntries(raw []byte, dir string) ([]SummaryEntry, error) {
	var rows []int
	chapters, err := parseSummaryReader(bytes.NewReader(raw), func(line, _ int) { rows = append(rows, line-1) })
	if err != nil {
		return nil, err
	}
	flat := FlattenChapters(chapters)
	if len(flat) != len(rows) {
		return nil, ErrOutlineConflict
	}
	entries := make([]SummaryEntry, len(flat))
	for i, chapter := range flat {
		entries[i] = SummaryEntry{Line: rows[i], Title: chapter.Title, Destination: chapter.File, Chapter: chapter.File}
		if dir == "" {
			continue
		}
		if file := folderChapter(dir, chapter.File); file != "" {
			entries[i].Chapter = file
		}
	}
	return entries, nil
}

// RetitleSummaryEntry replaces the link text of the entry on the given
// zero-based line, keeping its marker, icon, indentation and destination.
func RetitleSummaryEntry(raw []byte, line int, title string) ([]byte, error) {
	title = strings.TrimSpace(title)
	if title == "" || strings.ContainsAny(title, "\r\n\x00") {
		return nil, fmt.Errorf("%w: enter a title on one line", ErrOutlineUnsupported)
	}
	lines := strings.SplitAfter(string(raw), "\n")
	if line < 0 || line >= len(lines) {
		return nil, ErrOutlineConflict
	}
	text := lines[line]
	body := strings.TrimRight(text, "\r\n")
	start := len(body) - len(strings.TrimLeft(body, " \t"))
	item := strings.TrimSpace(body)
	rest, ok := cutListMarker(item)
	if !ok {
		return nil, ErrOutlineConflict
	}
	rest = cutLeadingIcon(rest)
	_, after, ok := cutLinkText(rest)
	if !ok {
		return nil, ErrOutlineConflict
	}
	open := start + len(item) - len(rest)
	closing := start + len(item) - len(after)
	escaped := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(title)
	lines[line] = text[:open] + "[" + escaped + "]" + text[closing:]
	updated := []byte(strings.Join(lines, ""))

	// The rewritten file must list the same chapters with only this title changed.
	before, err := SummaryEntries(raw, "")
	if err != nil {
		return nil, err
	}
	now, err := SummaryEntries(updated, "")
	if err != nil || len(now) != len(before) {
		return nil, ErrOutlineConflict
	}
	for i := range now {
		want := before[i]
		if want.Line == line {
			want.Title = title
		}
		if now[i] != want {
			return nil, ErrOutlineConflict
		}
	}
	return updated, nil
}

// TrimChapterNumber drops a leading number and its separator from a name,
// as a folder "07_Title" names its post "Title.md".
func TrimChapterNumber(name string) string {
	name = strings.TrimLeft(name, "0123456789")
	return strings.TrimLeft(name, "_-. ")
}

// IsSummaryFolderLink reports whether a SUMMARY.md destination names a
// folder rather than a Markdown file.
func IsSummaryFolderLink(destination string) bool {
	ext := strings.ToLower(path.Ext(strings.TrimSuffix(filepath.ToSlash(destination), "/")))
	return ext != ".md" && ext != ".markdown"
}
