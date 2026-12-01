// code_ranges.go finds the lines of a Markdown document that belong to code
// blocks, so source-level rewrites (variable expansion, math tokenizing) can
// leave them alone.
package markdown

import (
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// blockStructureParser parses Markdown only to learn its block structure. It
// enables the block-level extensions the real parser uses — a footnote
// definition's indented continuation paragraph is footnote content, not an
// indented code block — and nothing that only affects rendering.
var blockStructureParser = goldmark.New(
	goldmark.WithExtensions(extension.Footnote, extension.Table),
).Parser()

// ProcessOutsideCode applies fn to every part of a Markdown document that is
// not inside a code block, leaving code byte-for-byte intact.
//
// Any transformation of Markdown source has to respect this boundary: a book
// that documents a tool will show that tool's own syntax inside code, and
// rewriting it there corrupts the very thing the page is trying to display.
//
// Code blocks are found with goldmark's own block parser, so they are exactly
// the blocks the page renders as code: fenced blocks (including those inside
// list items and blockquotes) and CommonMark indented blocks — but not the
// indented paragraphs of a list item or footnote, nor an indented line that
// continues a paragraph. (Inline `code` spans are a separate, narrower
// concern — see ProcessOutsideCodeSpans.)
func ProcessOutsideCode(md string, fn func(string) string) string {
	return processOutsideCode(md, func(_ int, chunk string) string { return fn(chunk) })
}

// processOutsideCode also provides the original byte offset of each prose chunk.
func processOutsideCode(md string, fn func(int, string) string) string {
	lines := splitLinesKeepEndings(md)
	if len(lines) == 0 {
		return md
	}
	isCode := codeLines(md, lines)

	var out strings.Builder
	out.Grow(len(md))
	start, pos := 0, 0
	for i, line := range lines {
		if isCode[i] {
			if start < pos {
				out.WriteString(fn(start, md[start:pos]))
			}
			out.WriteString(line)
			start = pos + len(line)
		}
		pos += len(line)
	}
	if start < pos {
		out.WriteString(fn(start, md[start:pos]))
	}
	return out.String()
}

// codeLines reports, for each line of md (as split by splitLinesKeepEndings),
// whether it belongs to a code block, fence lines included.
func codeLines(md string, lines []string) []bool {
	isCode := make([]bool, len(lines))
	if !mayContainCodeBlock(lines) {
		return isCode
	}

	starts := make([]int, len(lines))
	offset := 0
	for i, line := range lines {
		starts[i] = offset
		offset += len(line)
	}
	lineOf := func(pos int) int {
		return sort.Search(len(starts), func(i int) bool { return starts[i] > pos }) - 1
	}

	source := []byte(md)
	doc := blockStructureParser.Parse(text.NewReader(source))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.CodeBlock:
			segs := n.Lines()
			for i := 0; i < segs.Len(); i++ {
				isCode[lineOf(segs.At(i).Start)] = true
			}
			return ast.WalkSkipChildren, nil
		case *ast.FencedCodeBlock:
			first := lineOf(max(n.Pos(), 0))
			last := first
			if segs := n.Lines(); segs.Len() > 0 {
				last = lineOf(segs.At(segs.Len() - 1).Start)
			}
			// The closing fence, when there is one, is the next line. The
			// block's position is its opening fence marker.
			if pos := n.Pos(); pos >= 0 && pos < len(md) && last+1 < len(lines) {
				if ch, run := fenceRun(md[pos:]); run > 0 && isClosingFence(lines[last+1], ch, run) {
					last++
				}
			}
			for i := first; i <= last; i++ {
				isCode[i] = true
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return isCode
}

// mayContainCodeBlock is a cheap pre-check: a document with no fence marker
// and no line indented by a tab or four spaces has no code block, and does
// not need to be parsed.
func mayContainCodeBlock(lines []string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, "    ") || strings.Contains(line, "\t") ||
			strings.Contains(line, "```") || strings.Contains(line, "~~~") {
			return true
		}
	}
	return false
}

// isClosingFence reports whether line closes a fence of run ch characters:
// after any container prefix (indentation, blockquote markers) it is a run of
// at least as many of the same character, and nothing else.
func isClosingFence(line string, ch byte, run int) bool {
	rest := strings.TrimLeft(line, " \t>")
	c, n := fenceRun(rest)
	return c == ch && n >= run && strings.TrimSpace(rest[n:]) == ""
}

// fenceRun returns the fence character and run length at the start of s, or
// 0, 0 if s does not start with a fence marker.
func fenceRun(s string) (byte, int) {
	if s == "" || (s[0] != '`' && s[0] != '~') {
		return 0, 0
	}
	n := byteRunLen(s, 0, s[0])
	if n < 3 {
		return 0, 0
	}
	return s[0], n
}
