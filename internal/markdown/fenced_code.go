package markdown

import (
	"sync"

	"github.com/alecthomas/chroma/v2/lexers"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// knownLexers remembers whether Chroma has a lexer for a fence language.
// Chroma's lookup of a name it doesn't know, such as mermaid or plantuml,
// matches the name against every lexer's filename patterns twice before it
// gives up; goldmark-highlighting does that once per code block, which was
// a sixth of a book build's CPU time.
var knownLexers sync.Map

func hasLexer(language string) bool {
	if known, ok := knownLexers.Load(language); ok {
		return known.(bool)
	}
	found := lexers.Get(language) != nil
	knownLexers.Store(language, found)
	return found
}

// fencedCodeRenderer renders fences in a language Chroma can't highlight
// the way goldmark-highlighting does without a lexer, and hands the rest to
// goldmark-highlighting.
type fencedCodeRenderer struct {
	highlight renderer.NodeRendererFunc
}

func newFencedCodeRenderer(options ...highlighting.Option) fencedCodeRenderer {
	var capture fencedCodeCapture
	highlighting.NewHTMLRenderer(options...).RegisterFuncs(&capture)
	return fencedCodeRenderer{highlight: capture.render}
}

type fencedCodeCapture struct{ render renderer.NodeRendererFunc }

func (c *fencedCodeCapture) Register(kind ast.NodeKind, render renderer.NodeRendererFunc) {
	if kind == ast.KindFencedCodeBlock {
		c.render = render
	}
}

func (r fencedCodeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, r.render)
}

func (r fencedCodeRenderer) render(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.FencedCodeBlock)
	language := n.Language(source)
	if language == nil || hasLexer(string(language)) {
		return r.highlight(w, source, node, entering)
	}
	if !entering {
		return ast.WalkContinue, nil
	}
	// The same markup goldmark-highlighting writes when it finds no lexer,
	// which the Mermaid and PlantUML post-processing depends on.
	_, _ = w.WriteString(`<pre><code class="language-`)
	html.DefaultWriter.Write(w, language)
	_, _ = w.WriteString(`">`)
	for i := 0; i < n.Lines().Len(); i++ {
		line := n.Lines().At(i)
		html.DefaultWriter.RawWrite(w, line.Value(source))
	}
	_, _ = w.WriteString("</code></pre>\n")
	return ast.WalkContinue, nil
}
