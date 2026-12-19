package markdown

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// RewriteFencedBlocks replaces each fenced code block whose language is lang
// (```plantuml, ```mermaid) in Markdown source with the text replace
// returns for its code, for outputs that are generated from Markdown rather
// than HTML (Typst). A block for which replace returns false is left as it is.
// Blocks are visited in document order.
//
// Fences are located with a CommonMark parser, so an example of such a fence
// inside another code block is not mistaken for a real one, and fences inside
// lists and block quotes are found. The replacement occupies the opening
// fence's position, so a container prefix such as "> " is kept.
func RewriteFencedBlocks(md, lang string, replace func(code string) (string, bool)) string {
	// Languages match case-insensitively (```Mermaid), so the quick check
	// must too.
	if !strings.Contains(strings.ToLower(md), strings.ToLower(lang)) {
		return md
	}
	src := []byte(md)
	doc := goldmark.New().Parser().Parse(text.NewReader(src))

	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		fence, ok := n.(*ast.FencedCodeBlock)
		if !ok || fence.Info == nil {
			return ast.WalkContinue, nil
		}
		if !strings.EqualFold(string(fence.Language(src)), lang) {
			return ast.WalkSkipChildren, nil
		}
		start, end, ok := fenceSpan(src, fence)
		if !ok {
			return ast.WalkSkipChildren, nil
		}
		var code bytes.Buffer
		lines := fence.Lines()
		for i := range lines.Len() {
			seg := lines.At(i)
			code.Write(seg.Value(src))
		}
		if replacement, ok := replace(code.String()); ok {
			edits = append(edits, edit{start, end, replacement})
		}
		return ast.WalkSkipChildren, nil
	})
	if len(edits) == 0 {
		return md
	}
	var b strings.Builder
	last := 0
	for _, e := range edits {
		b.WriteString(md[last:e.start])
		b.WriteString(e.text)
		last = e.end
	}
	b.WriteString(md[last:])
	return b.String()
}

// fenceSpan returns the byte range of a fenced code block, from its opening
// fence marker to the end of its closing fence line (or the end of the
// document for an unclosed fence).
func fenceSpan(src []byte, fence *ast.FencedCodeBlock) (start, end int, ok bool) {
	info := fence.Info.Segment.Start
	// Walk back over the space between marker and info string, then over the
	// marker itself.
	i := info
	for i > 0 && (src[i-1] == ' ' || src[i-1] == '\t') {
		i--
	}
	markerEnd := i
	if i == 0 || (src[i-1] != '`' && src[i-1] != '~') {
		return 0, 0, false
	}
	markerChar := src[i-1]
	for i > 0 && src[i-1] == markerChar {
		i--
	}
	start = i
	markerLen := markerEnd - start

	// The line after the content (or after the opening line, if empty).
	next := bytes.IndexByte(src[info:], '\n')
	if next < 0 {
		return start, len(src), true
	}
	next += info + 1
	if lines := fence.Lines(); lines.Len() > 0 {
		next = lines.At(lines.Len() - 1).Stop
	}
	if next >= len(src) {
		return start, len(src), true
	}
	lineEnd := bytes.IndexByte(src[next:], '\n')
	if lineEnd < 0 {
		lineEnd = len(src)
	} else {
		lineEnd += next
	}
	line := bytes.TrimLeft(src[next:lineEnd], " \t>")
	run := 0
	for run < len(line) && line[run] == markerChar {
		run++
	}
	if run >= markerLen && len(bytes.TrimSpace(line[run:])) == 0 {
		if lineEnd > next && src[lineEnd-1] == '\r' {
			lineEnd-- // keep the line ending intact
		}
		return start, lineEnd, true
	}
	// Unclosed: the block runs to the end of its container; the content end
	// is a safe stopping point.
	return start, next, true
}
