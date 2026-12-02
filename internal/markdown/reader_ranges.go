package markdown

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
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

// Blocks with direct text and literal runs in formatted blocks get exact positions.
// Store UTF-16 offsets for WebKit and Swift, plus the complete draft revision.
func markReaderEditRanges(document ast.Node, original, processed []byte, prefix int, shifts []readerSourceShift) {
	if !utf8.Valid(original) || len(original) > 8<<20 {
		return
	}
	bom := []byte{0xef, 0xbb, 0xbf}
	raw := bytes.TrimPrefix(original, bom)
	prefix -= len(original) - len(raw)
	revision := sha256.Sum256(raw)
	prev, offset, count := 0, 0, 0
	shiftIndex, delta := 0, 0
	type editRun struct {
		first, last ast.Node
		marker      string
	}
	var runs []editRun
	_ = ast.Walk(document, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if count >= 4096 {
			return ast.WalkStop, nil
		}
		if !entering {
			return ast.WalkContinue, nil
		}
		parent := n
		var first *ast.Text
		inline := false
		switch node := n.(type) {
		case *ast.Paragraph, *ast.Heading:
		case *ast.ListItem:
			child := n.FirstChild()
			if _, ok := child.(*ast.TextBlock); !ok || child.NextSibling() != nil {
				return ast.WalkContinue, nil
			}
			parent = child
		case *ast.Text:
			first = node
			if !editableReaderText(n) {
				return ast.WalkContinue, nil
			}
			inline = true
		default:
			return ast.WalkContinue, nil
		}
		if !inline {
			first, _ = parent.FirstChild().(*ast.Text)
		}
		if !plainReaderText(first) {
			return ast.WalkContinue, nil
		}
		start, end := first.Segment.Start, first.Segment.Stop
		if start < prev-prefix+delta || end > len(processed) || end-start > 8192 {
			return ast.WalkContinue, nil
		}
		for shiftIndex < len(shifts) && shifts[shiftIndex].end <= start {
			delta = shifts[shiftIndex].delta
			shiftIndex++
		}
		if shiftIndex < len(shifts) && shifts[shiftIndex].start < end {
			return ast.WalkContinue, nil
		}
		last := first
		limit := min(len(processed), start+8192)
		if shiftIndex < len(shifts) {
			limit = min(limit, shifts[shiftIndex].start)
		}
		for {
			next, _ := last.NextSibling().(*ast.Text)
			if !plainReaderText(next) || next.Segment.Start != end || next.Segment.Stop > limit {
				break
			}
			last, end = next, next.Segment.Stop
		}
		if !inline && last.NextSibling() != nil {
			return ast.WalkContinue, nil
		}
		from, to := prefix+start-delta, prefix+end-delta
		literal := processed[start:end]
		if from < prev || to > len(raw) || bytes.ContainsAny(literal, "\r\n") || bytes.Contains(literal, []byte("[[")) || len(bytes.TrimSpace(literal)) == 0 ||
			!bytes.Equal(raw[from:to], literal) {
			return ast.WalkContinue, nil
		}
		offset += utf16Length(raw[prev:from])
		length := utf16Length(literal)
		marker := fmt.Sprintf("%x:%d:%d", revision, offset, length)
		if inline {
			runs = append(runs, editRun{first, last, marker})
		} else {
			n.SetAttributeString("data-mdpress-inline", marker)
		}
		offset += length
		prev = to
		count++
		return ast.WalkSkipChildren, nil
	})
	for _, run := range runs {
		parent := run.first.Parent()
		wrapper := &readerInlineNode{}
		wrapper.SetAttributeString("data-mdpress-inline", run.marker)
		parent.InsertBefore(parent, run.first, wrapper)
		for node := run.first; ; {
			next := node.NextSibling()
			parent.RemoveChild(parent, node)
			wrapper.AppendChild(wrapper, node)
			if node == run.last {
				break
			}
			node = next
		}
	}
}

func plainReaderText(text *ast.Text) bool {
	return text != nil && !text.IsRaw() && !text.SoftLineBreak() && !text.HardLineBreak() &&
		text.Segment.Padding == 0 && text.Segment.Start >= 0 && text.Segment.Stop > text.Segment.Start
}

func editableReaderText(node ast.Node) bool {
	for n := node.Parent(); n != nil; n = n.Parent() {
		switch n.(type) {
		case *ast.Paragraph, *ast.Heading, *ast.TextBlock:
			// Rendered alerts are recognized by raw leading paragraph content later.
			if n.Parent() != nil && n.Parent().Kind() == ast.KindBlockquote {
				return false
			}
			return true
		case *ast.Emphasis:
			continue
		default:
			return false
		}
	}
	return false
}

var kindReaderInline = ast.NewNodeKind("ReaderInline")

type readerInlineNode struct{ ast.BaseInline }

func (*readerInlineNode) Kind() ast.NodeKind              { return kindReaderInline }
func (n *readerInlineNode) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

type readerInlineRenderer struct{}

func (readerInlineRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindReaderInline, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			_, _ = w.WriteString("<span")
			html.RenderAttributes(w, node, nil)
			_ = w.WriteByte('>')
		} else {
			_, _ = w.WriteString("</span>")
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
