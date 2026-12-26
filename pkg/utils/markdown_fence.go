package utils

import (
	"regexp"
	"strings"
)

// fencePattern matches a fenced code block delimiter: three or more backticks
// or tildes, indented by at most three spaces, per CommonMark.
var fencePattern = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")

// FenceTracker follows fenced-code-block state across the lines of one file.
// The zero value is ready to use and starts outside any block.
type FenceTracker struct {
	// marker is the run of characters that opened the current block, or ""
	// when outside one.
	marker string
}

// InCode reports whether line belongs to a fenced code block, and advances the
// tracker. Fence delimiters themselves count as code, so a caller can simply
// skip every line for which this returns true.
func (f *FenceTracker) InCode(line string) bool {
	m := fencePattern.FindStringSubmatch(line)
	if m == nil {
		return f.marker != ""
	}
	delimiter, info := m[1], m[2]

	if f.marker == "" {
		// Backticks in the info string make this an inline span or
		// ordinary text, not the start of a fenced block.
		if delimiter[0] == '`' && strings.ContainsRune(info, '`') {
			return false
		}
		f.marker = delimiter
		return true
	}
	// A closing fence must use the same character, be at least as long, and
	// carry no info string; otherwise it is content inside the block.
	if delimiter[0] == f.marker[0] &&
		len(delimiter) >= len(f.marker) &&
		strings.TrimSpace(info) == "" {
		f.marker = ""
	}
	return true
}

// Heading reads an ATX heading outside code. Call it for every line of
// the document so that opening and closing fences remain paired.
func (f *FenceTracker) Heading(line string) (int, string) {
	if f.InCode(line) {
		return 0, ""
	}
	start := strings.TrimLeft(line, " ")
	if len(line)-len(start) > 3 || !strings.HasPrefix(start, "#") {
		return 0, ""
	}
	title := strings.TrimLeft(start, "#")
	level := len(start) - len(title)
	if level > 6 || (title != "" && title[0] != ' ' && title[0] != '\t') {
		return 0, ""
	}
	return level, strings.TrimSpace(title)
}
