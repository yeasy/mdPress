package markdown

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"sort"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	table "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

type readerSourceShift struct {
	start, end, delta int // placeholder range in renderer input and its change in length
}

func appendReaderSourceShift(shifts []readerSourceShift, from, to, width int) []readerSourceShift {
	delta := 0
	if len(shifts) > 0 {
		delta = shifts[len(shifts)-1].delta
	}
	start := from + delta
	return append(shifts, readerSourceShift{start, start + width, delta + width - (to - from)})
}

// originalPositions maps offsets past metadata and formula placeholders back to source bytes.
func originalPositions(prefix int, shifts []readerSourceShift) func(int) (int, bool) {
	return func(position int) (int, bool) {
		i := sort.Search(len(shifts), func(i int) bool { return shifts[i].end > position })
		if i < len(shifts) && shifts[i].start < position {
			return 0, false
		}
		if i == 0 {
			return prefix + position, true
		}
		return prefix + position - shifts[i-1].delta, true
	}
}

// Map a rendered block to its original Markdown, including inline syntax.
// Editable previews verify the revision and UTF-16 range against the file
// before returning source text.
func markReaderEditRanges(document ast.Node, original, processed []byte, prefix int, shifts []readerSourceShift) {
	if !utf8.Valid(original) || len(original) > 8<<20 {
		return
	}
	bom := []byte{0xef, 0xbb, 0xbf}
	raw := bytes.TrimPrefix(original, bom)
	prefix -= len(original) - len(raw)
	revision := sha256.Sum256(raw)
	originalOffset := originalPositions(prefix, shifts)

	prev, offset, count := 0, 0, 0
	type codeRange struct {
		node   ast.Node
		marker string
	}
	var codeRanges []codeRange
	_ = ast.Walk(document, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if count >= 4096 {
			return ast.WalkStop, nil
		}
		if !entering {
			return ast.WalkContinue, nil
		}
		start, end, eligible := readerBlockRange(n, processed)
		if !eligible {
			return ast.WalkContinue, nil
		}
		from, fromOK := originalOffset(start)
		to, toOK := originalOffset(end)
		limit := 8 << 10
		if n.Kind() == table.KindTable {
			limit = 32 << 10 // Only the cell being edited is laid out again.
		}
		if !fromOK || !toOK || from < prev || to > len(raw) || to <= from || to-from > limit {
			return ast.WalkContinue, nil
		}
		offset += utf16Length(raw[prev:from])
		length := utf16Length(raw[from:to])
		marker := fmt.Sprintf("%x:%d:%d", revision, offset, length)
		switch n.Kind() {
		case ast.KindTextBlock:
			// Goldmark renders tight list contents without a paragraph element.
			wrapper := &readerInlineNode{}
			wrapper.SetAttributeString("data-mdpress-inline", marker)
			for child := n.FirstChild(); child != nil; child = n.FirstChild() {
				n.RemoveChild(n, child)
				wrapper.AppendChild(wrapper, child)
			}
			n.AppendChild(n, wrapper)
		case ast.KindFencedCodeBlock, ast.KindCodeBlock:
			codeRanges = append(codeRanges, codeRange{n, marker})
		default:
			n.SetAttributeString("data-mdpress-inline", marker)
		}
		offset += length
		prev = to
		count++
		return ast.WalkSkipChildren, nil
	})
	// Keep the highlighter's existing markup and put the editable range
	// on its container. The renderer cannot add an attribute to Chroma.
	for _, code := range codeRanges {
		parent := code.node.Parent()
		wrapper := &readerBlockNode{}
		wrapper.SetAttributeString("data-mdpress-inline", code.marker)
		parent.InsertBefore(parent, code.node, wrapper)
		parent.RemoveChild(parent, code.node)
		wrapper.AppendChild(wrapper, code.node)
	}
}

func readerBlockRange(n ast.Node, source []byte) (int, int, bool) {
	switch n.Kind() {
	case table.KindTable:
		if header := n.FirstChild(); header != nil {
			first, last := header.Pos(), n.LastChild().Pos()
			if first < 0 || last < first || last >= len(source) {
				return 0, 0, false
			}
			start := readerLineStart(source, first)
			end := readerLineEnd(source, last)
			if header == n.LastChild() && end < len(source) {
				end = readerLineEnd(source, end+1) // Include the delimiter row in a header-only table.
			}
			return start, end, true
		}
		return 0, 0, false
	case ast.KindParagraph, ast.KindHeading, ast.KindTextBlock, ast.KindFencedCodeBlock, ast.KindCodeBlock:
	default:
		return 0, 0, false
	}
	lines := n.Lines()
	if lines.Len() == 0 {
		return 0, 0, false
	}
	start := lines.At(0).Start
	end := lines.At(lines.Len() - 1).Stop
	if start < 0 || end <= start || end > len(source) {
		return 0, 0, false
	}
	for end > start && (source[end-1] == '\n' || source[end-1] == '\r') {
		end--
	}
	if n.Kind() == ast.KindParagraph && opensAlert(n, source) {
		body, ok := alertBodyStart(n, source)
		if !ok || body >= end {
			return 0, 0, false
		}
		start = body
	}
	if n.Kind() == ast.KindFencedCodeBlock && n.Parent().Kind() == ast.KindDocument && n.Pos() >= 0 && n.Pos() < start {
		// For a top-level code fence, include both the opening and any matching closing delimiter.
		opening := source[n.Pos():readerLineEnd(source, n.Pos())]
		if len(opening) >= 3 && (opening[0] == '`' || opening[0] == '~') {
			fenceSize := 1
			for fenceSize < len(opening) && opening[fenceSize] == opening[0] {
				fenceSize++
			}
			start = n.Pos()
			if end < len(source) {
				next := readerLineEnd(source, end+1)
				line := bytes.TrimSpace(source[end+1 : next])
				if len(line) >= fenceSize && len(bytes.Trim(line, string(opening[0]))) == 0 {
					end = next
				}
			}
		}
	}
	start = readerLineStart(source, start)
	if n.Kind() == ast.KindHeading {
		// For headings include any delimiters stripped by Goldmark.
		end = readerLineEnd(source, end)
		if !bytes.HasPrefix(bytes.TrimSpace(source[start:end]), []byte("#")) && end < len(source) {
			next := readerLineEnd(source, end+1)
			underline := bytes.TrimSpace(source[end+1 : next])
			if len(underline) > 0 && (len(bytes.Trim(underline, "=")) == 0 || len(bytes.Trim(underline, "-")) == 0) {
				end = next
			}
		}
	}
	return start, end, true
}

// opensAlert reports whether a paragraph starts with the marker of an alert,
// and not with a link of that name.
func opensAlert(n ast.Node, source []byte) bool {
	if n.Parent().Kind() != ast.KindBlockquote || n.PreviousSibling() != nil || n.FirstChild().Kind() != ast.KindText {
		return false
	}
	first := n.Lines().At(0)
	return AlertMarker.Match(bytes.TrimLeft(first.Value(source), " \t"))
}

// alertBodyStart returns where the text of an alert's first paragraph starts,
// by the rule of cutAlertTitle: below the line of the marker or, with nothing
// below it, on that line. There the marker stays in the range, since the text
// has no line of its own.
func alertBodyStart(n ast.Node, source []byte) (int, bool) {
	lines := n.Lines()
	first := lines.At(0)
	if lines.Len() == 1 {
		text := AlertMarker.ReplaceAll(bytes.TrimSpace(first.Value(source)), nil)
		return first.Start, n.NextSibling() == nil && len(text) > 0
	}
	// The line can end inside an element, such as a bold phrase of two lines.
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		if text, ok := child.(*ast.Text); ok && (text.SoftLineBreak() || text.HardLineBreak()) {
			return lines.At(1).Start, text.Segment.Stop <= first.Stop
		}
	}
	return 0, false
}

func readerLineStart(source []byte, at int) int {
	return bytes.LastIndexByte(source[:at], '\n') + 1
}

func readerLineEnd(source []byte, at int) int {
	if tail := bytes.IndexByte(source[at:], '\n'); tail >= 0 {
		return at + tail
	}
	return len(source)
}

var kindReaderInline = ast.NewNodeKind("ReaderInline")

type readerInlineNode struct{ ast.BaseInline }

func (*readerInlineNode) Kind() ast.NodeKind              { return kindReaderInline }
func (n *readerInlineNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

var kindReaderBlock = ast.NewNodeKind("ReaderBlock")

type readerBlockNode struct{ ast.BaseBlock }

func (*readerBlockNode) Kind() ast.NodeKind              { return kindReaderBlock }
func (n *readerBlockNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

type readerInlineRenderer struct{}

func (readerInlineRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	registerReaderWrapper(reg, kindReaderInline, "span")
	registerReaderWrapper(reg, kindReaderBlock, "div")
}

func registerReaderWrapper(reg renderer.NodeRendererFuncRegisterer, kind ast.NodeKind, tag string) {
	reg.Register(kind, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			_, _ = w.WriteString("<" + tag)
			html.RenderAttributes(w, node, nil)
			_ = w.WriteByte('>')
		} else {
			_, _ = w.WriteString("</" + tag + ">")
		}
		return ast.WalkContinue, nil
	})
}

func utf16Length(data []byte) int {
	length := 0
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		length++
		if r > 0xffff {
			length++
		}
		data = data[size:]
	}
	return length
}
