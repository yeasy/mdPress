package markdown

import (
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Figures and tables become cross-reference targets ({{ref:id}}) when the
// author gives them an id:
//
//	![Architecture](arch.png){#fig-architecture}
//
//	| A | B |
//	|---|---|
//	| 1 | 2 |
//	{#tab-comparison}
//
// The image paragraph becomes a <figure id="fig-architecture"> and the table
// a <table id="tab-comparison">, which the cross-reference resolver numbers
// and captions. Only an image alone in its paragraph, and a table whose last
// row holds nothing but the attribute in its first cell, are targets; the
// same text anywhere else stays literal.

// crossRefIDPattern matches the "{#id}" attribute. The id may use any
// character a {{ref:id}} placeholder accepts.
var crossRefIDPattern = regexp.MustCompile(`^\{#([^\s{}<>"'&#]+)\}$`)

// KindFigure is the NodeKind of Figure.
var KindFigure = ast.NewNodeKind("MDPressFigure")

// Figure is an image the author marked as a cross-reference target. Its
// children are the image (or a link around it); its "id" attribute is the
// target id.
type Figure struct {
	ast.BaseBlock
}

// Kind implements ast.Node.
func (n *Figure) Kind() ast.NodeKind { return KindFigure }

// Dump implements ast.Node.
func (n *Figure) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

// CrossRefTargets returns the parser option that turns "{#id}" image
// paragraphs into Figure nodes and "{#id}" table rows into table ids. The
// Typst converter uses it too, so both outputs agree on what is a target.
func CrossRefTargets() parser.Option {
	return parser.WithASTTransformers(util.Prioritized(crossRefTargetTransformer{}, 110))
}

type crossRefTargetTransformer struct{}

func (crossRefTargetTransformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	var paragraphs []*ast.Paragraph
	var tables []*extast.Table
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Paragraph:
			paragraphs = append(paragraphs, n)
			return ast.WalkSkipChildren, nil
		case *extast.Table:
			tables = append(tables, n)
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	for _, p := range paragraphs {
		markFigure(p, source)
	}
	for _, t := range tables {
		markTable(t, source)
	}
}

// markFigure replaces a paragraph holding one image followed by "{#id}" on
// the same line with a Figure.
func markFigure(p *ast.Paragraph, source []byte) {
	image := p.FirstChild()
	if image == nil || !isFigureImage(image) {
		return
	}
	var attr strings.Builder
	for n := image.NextSibling(); n != nil; n = n.NextSibling() {
		t, ok := n.(*ast.Text)
		if !ok || (t.SoftLineBreak() || t.HardLineBreak()) && n.NextSibling() != nil {
			return
		}
		attr.Write(t.Segment.Value(source))
	}
	m := crossRefIDPattern.FindStringSubmatch(strings.TrimSpace(attr.String()))
	if m == nil {
		return
	}
	for n := image.NextSibling(); n != nil; {
		next := n.NextSibling()
		p.RemoveChild(p, n)
		n = next
	}
	fig := &Figure{}
	fig.SetLines(p.Lines())
	fig.SetAttributeString("id", []byte(m[1]))
	p.RemoveChild(p, image)
	fig.AppendChild(fig, image)
	p.Parent().ReplaceChild(p.Parent(), p, fig)
}

// isFigureImage reports whether n is an image, or a link whose only child is
// an image.
func isFigureImage(n ast.Node) bool {
	if link, ok := n.(*ast.Link); ok {
		if link.ChildCount() != 1 {
			return false
		}
		n = link.FirstChild()
	}
	_, ok := n.(*ast.Image)
	return ok
}

// markTable moves a trailing "{#id}" row of a table into the table's id. The
// GFM table parser reads the attribute line below a table as one more row.
func markTable(t *extast.Table, source []byte) {
	row, ok := t.LastChild().(*extast.TableRow)
	if !ok {
		return
	}
	var id string
	for cell, i := row.FirstChild(), 0; cell != nil; cell, i = cell.NextSibling(), i+1 {
		if i > 0 {
			if cell.HasChildren() {
				return
			}
			continue
		}
		m := crossRefIDPattern.FindSubmatch(inlineText(cell, source))
		if m == nil {
			return
		}
		id = string(m[1])
	}
	if id == "" {
		return
	}
	t.RemoveChild(t, row)
	t.SetAttributeString("id", []byte(id))
}

// inlineText returns the text of n's Text children, or nil when n holds
// anything else.
func inlineText(n ast.Node, source []byte) []byte {
	var b []byte
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		t, ok := c.(*ast.Text)
		if !ok {
			return nil
		}
		b = append(b, t.Segment.Value(source)...)
	}
	return []byte(strings.TrimSpace(string(b)))
}

// figureRenderer writes a Figure as <figure id="…">. The cross-reference
// resolver adds the numbered <figcaption>.
type figureRenderer struct{}

func (figureRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(KindFigure, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			_, _ = w.WriteString("<figure")
			html.RenderAttributes(w, n, html.GlobalAttributeFilter)
			_ = w.WriteByte('>')
		} else {
			_, _ = w.WriteString("</figure>\n")
		}
		return ast.WalkContinue, nil
	})
}
