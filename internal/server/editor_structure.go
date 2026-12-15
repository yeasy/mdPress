package server

import (
	"bytes"
	"strings"
)

type editorStructure struct {
	Kind     string
	Anchor   string
	Neighbor string
}

type editorPatch struct {
	start, end int
	text       string
	caret      *int
}

func (s editorStructure) apply(src []byte, activeMarker string, active editorPatch) (editorPatch, error) {
	anchor, err := parseEditorBlock(s.Anchor)
	bom := len(src) - len(bytes.TrimPrefix(src, []byte(editorBOM)))
	if err != nil || anchor.continuation || (!strings.HasPrefix(activeMarker, "raw:") && activeMarker != s.Anchor) ||
		active.start < bom || anchor.offset != editorUTF16Length(editorPreviewSource(src[:active.start])) {
		return editorPatch{}, errEditorBlock
	}
	if s.Kind == "remove" {
		if s.Neighbor != "" || strings.TrimSpace(active.text) != "" {
			return editorPatch{}, errEditorBlock
		}
		return removeEditorParagraph(src, bom, active.start, active.end)
	}
	neighbor, err := parseEditorBlock(s.Neighbor)
	if err != nil || neighbor.continuation || neighbor.digest != anchor.digest {
		return editorPatch{}, errEditorBlock
	}

	// Only the active paragraph can change after the rendered markers were
	// read. Its start is fixed, while autosaves shift the following neighbor.
	from := neighbor.offset
	var gap int
	switch s.Kind {
	case "previous":
		gap = anchor.offset - (neighbor.offset + neighbor.length)
	case "next":
		gap = neighbor.offset - (anchor.offset + anchor.length)
		from = anchor.offset + editorUTF16Length(editorNormalizeLineEndings(src[active.start:active.end])) + gap
	default:
		return editorPatch{}, errEditorBlock
	}
	if gap < 2 {
		return editorPatch{}, errEditorBlock
	}
	start, end, err := editorUTF16Range(src, from, from+neighbor.length)
	if err != nil {
		return editorPatch{}, err
	}
	if s.Kind == "previous" {
		left := src[start:end]
		if end > active.start || !editorParagraphGap(src[end:active.start]) {
			return editorPatch{}, errEditorBlock
		}
		caret := editorUTF16Length(editorNormalizeLineEndings(left))
		return editorPatch{start: start, end: active.end, text: string(left) + active.text, caret: &caret}, nil
	}
	if start < active.end || !editorParagraphGap(src[active.end:start]) {
		return editorPatch{}, errEditorBlock
	}
	caret := editorUTF16Length(editorNormalizeLineEndings([]byte(active.text)))
	return editorPatch{start: active.start, end: end, text: active.text + string(src[start:end]), caret: &caret}, nil
}

func editorParagraphGap(src []byte) bool {
	return len(bytes.Trim(src, " \t\r\n")) == 0 && bytes.Count(editorNormalizeLineEndings(src), []byte("\n")) >= 2
}

func removeEditorParagraph(src []byte, bom, start, end int) (editorPatch, error) {
	const whitespace = " \t\r\n"
	tail := src[end:]
	if next := bytes.TrimLeft(tail, whitespace); len(next) > 0 {
		separator := tail[:len(tail)-len(next)]
		// A block on the line after its neighbor, as a list item is, goes
		// with that line break when a blank line follows it, so the blank
		// line still parts the blocks around it.
		if bytes.Count(separator, []byte("\n")) >= 2 && start > bom && src[start-1] == '\n' {
			lineBreak := 1
			if start-2 >= bom && src[start-2] == '\r' {
				lineBreak = 2
			}
			previous := src[bom : start-lineBreak]
			if line := previous[bytes.LastIndexByte(previous, '\n')+1:]; len(bytes.TrimSpace(line)) > 0 {
				return editorPatch{start: start - lineBreak, end: end}, nil
			}
		}
		// Drop the separator to the next paragraph, including complete blank
		// lines only. Retain the indentation of the next source line.
		lastBreak := bytes.LastIndexAny(separator, "\r\n")
		if lastBreak < 0 {
			return editorPatch{}, errEditorBlock
		}
		return editorPatch{start: start, end: end + lastBreak + 1}, nil
	}
	// At EOF, keep the terminal line endings and remove the preceding
	// separator without eating trailing spaces on the previous content line.
	prefix := src[bom:start]
	spaceStart := len(bytes.TrimRight(prefix, whitespace))
	if spaceStart > 0 {
		if firstBreak := bytes.IndexAny(prefix[spaceStart:], "\r\n"); firstBreak >= 0 {
			start = bom + spaceStart + firstBreak
		}
	}
	return editorPatch{start: start, end: end}, nil
}

func editorUTF16Length(src []byte) int {
	length := 0
	for _, r := range string(src) {
		length++
		if r > 0xffff {
			length++
		}
	}
	return length
}
