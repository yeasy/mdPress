package markdown

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"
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
	doc, _, lineOf := p.sourceDocument(source)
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

// SourceReferences finds links and explicit HTML anchors in the publishing AST.
// Fenced examples, inline code, comments and unused link definitions are skipped.
func (p *Parser) SourceReferences(source []byte) (links []SourceLink, anchors []string) {
	return p.sourceReferences(source, true, false)
}

// ImageReferences returns image destinations at their point of use, including
// reference-style images and raw HTML when the book allows it.
func (p *Parser) ImageReferences(source []byte) []SourceLink {
	images, _ := p.sourceReferences(source, false, true)
	return images
}

// MoveReferences includes image assets whose relative URLs can change when a
// manuscript moves to another directory.
func (p *Parser) MoveReferences(source []byte) []SourceLink {
	links, _ := p.sourceReferences(source, true, true)
	return links
}

func (p *Parser) sourceReferences(source []byte, includeLinks, includeImages bool) (links []SourceLink, anchors []string) {
	if !bytes.ContainsAny(source, "[<") {
		return
	}
	doc, processed, lineOf := p.sourceDocument(source)
	codeDepth := 0
	scan := func(raw []byte, line int) {
		z := html.NewTokenizer(bytes.NewReader(raw))
		for {
			kind := z.Next()
			if kind == html.ErrorToken {
				return
			}
			start := line
			line += bytes.Count(z.Raw(), []byte("\n"))
			if kind != html.StartTagToken && kind != html.EndTagToken && kind != html.SelfClosingTagToken {
				continue
			}
			name, more := z.TagName()
			tag := string(name)
			if tag == "code" || tag == "pre" {
				if kind == html.StartTagToken {
					codeDepth++
				} else if kind == html.EndTagToken && codeDepth > 0 {
					codeDepth--
				}
				continue
			}
			if kind == html.EndTagToken || codeDepth > 0 {
				continue
			}
			var href string
			var citation bool
			for more {
				key, value, next := z.TagAttr()
				switch string(key) {
				case "href":
					if includeLinks && tag == "a" {
						href = string(value)
					}
				case "title":
					citation = string(value) == "mdpress:source"
				case "src":
					if includeImages && tag == "img" {
						links = append(links, SourceLink{Destination: string(value), Line: start})
					}
				case "id":
					anchors = append(anchors, string(value))
				case "name":
					if tag == "a" {
						anchors = append(anchors, string(value))
					}
				}
				more = next
			}
			// A local citation retains its text when publishing. A file
			// move must still update the link in the author's manuscript.
			if href != "" && (includeImages || !citation) {
				links = append(links, SourceLink{Destination: href, Line: start})
			}
		}
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			if includeLinks && (includeImages || string(node.Title) != "mdpress:source") {
				links = append(links, SourceLink{Destination: string(util.URLEscape(node.Destination, true)), Line: lineOf(node.Pos())})
			}
		case *ast.Image:
			if includeImages {
				links = append(links, SourceLink{Destination: string(util.URLEscape(node.Destination, true)), Line: lineOf(node.Pos())})
			}
			return ast.WalkSkipChildren, nil // alt text cannot render another image
		case *ast.RawHTML:
			if p.allowHTML && node.Segments.Len() > 0 {
				scan(node.Segments.Value(processed), lineOf(node.Segments.At(0).Start))
			}
		case *ast.HTMLBlock:
			if p.allowHTML && node.Lines().Len() > 0 {
				raw := node.Lines().Value(processed)
				if node.HasClosure() {
					raw = append(raw, node.ClosureLine.Value(processed)...)
				}
				scan(raw, lineOf(node.Lines().At(0).Start))
			}
		}
		return ast.WalkContinue, nil
	})
	return links, anchors
}

// sourceDocument maps parsed node positions back to physical source lines.
func (p *Parser) sourceDocument(source []byte) (ast.Node, []byte, func(int) int) {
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
	return doc, processed, func(pos int) int {
		line, _ := index.lineCol(pos)
		return lineNumbers[line-1]
	}
}
