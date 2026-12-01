package server

import (
	"bytes"
	"cmp"
	"slices"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/variables"
)

// editorSection returns an original byte range, including the section heading
// and its descendants. The empty ID selects the entire chapter.
func editorSection(src []byte, id string) (start, end int, ok bool) {
	if id == "" {
		return 0, len(src), true
	}

	// The chapter loader normalizes both CRLF and lone CR to LF before parsing.
	// Keep the original line starts so edits preserve all surrounding bytes.
	lf := src
	if bytes.IndexByte(src, '\r') >= 0 {
		lf = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
		lf = bytes.ReplaceAll(lf, []byte("\r"), []byte("\n"))
	}
	if bytes.Contains(lf, []byte("{{")) {
		// An expansion can create new headings or change duplicate ID suffixes
		// anywhere in the document. Without its build configuration we cannot
		// prove which original heading the rendered ID denotes.
		expanded, unknown := variables.ExpandWithUnknown(lf, &config.BookConfig{})
		if len(unknown) != 0 || !bytes.Equal(lf, expanded) {
			return 0, 0, false
		}
	}
	headings := markdown.NewParser().SourceHeadings(lf)
	// Footnote definitions may be relocated to the end of the parsed AST.
	slices.SortStableFunc(headings, func(a, b markdown.SourceHeading) int { return cmp.Compare(a.Line, b.Line) })
	target := slices.IndexFunc(headings, func(h markdown.SourceHeading) bool { return h.ID == id })
	if target < 0 {
		return 0, 0, false
	}

	// The UTF-8 BOM belongs to the file and stays ahead of a first-line heading.
	lineStarts := []int{len(src) - len(bytes.TrimPrefix(src, []byte("\xef\xbb\xbf")))}
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\r':
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
		case '\n':
		default:
			continue
		}
		lineStarts = append(lineStarts, i+1)
	}
	h := headings[target]
	end = len(src)
	for _, next := range headings[target+1:] {
		if next.Level <= h.Level {
			end = lineStarts[next.Line-1]
			break
		}
	}
	return lineStarts[h.Line-1], end, true
}
