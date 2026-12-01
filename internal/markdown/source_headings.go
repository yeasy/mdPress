package markdown

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

// SourceHeading identifies a heading by its rendered anchor and physical source
// line (one-based). An empty ID is still a section boundary.
type SourceHeading struct {
	ID    string
	Level int
	Line  int
}

// SourceHeadings locates headings in LF-normalized source, including any front
// matter in its line numbering. It uses the same AST and IDs as publication.
func (p *Parser) SourceHeadings(source []byte) []SourceHeading {
	doc, lineOf := p.sourceDocument(source)
	var headings []SourceHeading
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		h, ok := n.(*ast.Heading)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		attr, _ := h.AttributeString("id")
		id, _ := attr.([]byte)
		headings = append(headings, SourceHeading{ID: string(id), Level: h.Level, Line: lineOf(h.Pos())})
		return ast.WalkSkipChildren, nil
	})
	return headings
}

// SourceLink is a rendered Markdown link and its one-based source line.
type SourceLink struct {
	Destination string
	Line        int
}

// SourceLinks resolves reference and inline links using the publishing parser.
// Unused definitions, images and code examples do not create link nodes.
func (p *Parser) SourceLinks(source []byte) []SourceLink {
	if bytes.IndexByte(source, '[') < 0 {
		return nil
	}
	doc, lineOf := p.sourceDocument(source)
	var links []SourceLink
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if link, ok := n.(*ast.Link); entering && ok {
			links = append(links, SourceLink{
				Destination: string(util.URLEscape(link.Destination, true)),
				Line:        lineOf(link.Pos()),
			})
		}
		return ast.WalkContinue, nil
	})
	return links
}

// sourceDocument maps parsed node positions back to physical source lines.
func (p *Parser) sourceDocument(source []byte) (ast.Node, func(int) int) {
	body, _ := StripLeadingMetadata(source)
	firstLine := 1 + bytes.Count(source[:len(source)-len(body)], []byte("\n"))
	// A multiline formula turns into a single token before block parsing.
	// Keep only the physical line breaks that still exist in the AST's input.
	var hiddenBreaks []int
	mathProc := newMathPreprocessor()
	mathProc.onMultiline = func(start, end int) {
		for i, b := range body[start:end] {
			if b == '\n' {
				hiddenBreaks = append(hiddenBreaks, start+i)
			}
		}
	}
	doc, processed := p.parseDocument(body, mathProc)
	lineNumbers := []int{firstLine}
	for pos, b := range body {
		if b != '\n' {
			continue
		}
		firstLine++
		if len(hiddenBreaks) > 0 && hiddenBreaks[0] == pos {
			hiddenBreaks = hiddenBreaks[1:]
		} else {
			lineNumbers = append(lineNumbers, firstLine)
		}
	}

	index := newSourceIndex(processed)
	return doc, func(pos int) int {
		line, _ := index.lineCol(pos)
		return lineNumbers[line-1]
	}
}
