package markdown

import (
	"bytes"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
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
// the way goldmark-highlighting does without a lexer, highlights plain fences
// itself, and hands the rest (fences with {attributes}) to
// goldmark-highlighting.
//
// goldmark-highlighting builds a new Chroma formatter for every code block,
// and with it the formatter's style cache, so the style's CSS was recomputed
// once per block: a quarter of a large book's parse time. The formatter keeps
// no per-document state and its style cache is locked, so the renderer keeps
// one per language (the only per-block option mdpress sets) and shares them
// between the parse workers. The output is what goldmark-highlighting writes.
type fencedCodeRenderer struct {
	highlight renderer.NodeRendererFunc
	config    highlighting.Config
	style     *chroma.Style
	// formatters maps a fence language to its *chromahtml.Formatter.
	formatters *sync.Map
}

func newFencedCodeRenderer(options ...highlighting.Option) fencedCodeRenderer {
	var capture fencedCodeCapture
	highlighting.NewHTMLRenderer(options...).RegisterFuncs(&capture)
	config := highlighting.NewConfig()
	for _, option := range options {
		option.SetHighlightingOption(&config)
	}
	style := config.CustomStyle
	if style == nil {
		style = styles.Get(config.Style)
	}
	if style == nil {
		style = styles.Fallback
	}
	return fencedCodeRenderer{highlight: capture.render, config: config, style: style, formatters: &sync.Map{}}
}

// sharedFormatterApplies reports whether a fence can use the shared formatter:
// it has no {attributes} (line numbers, highlighted lines, its own style),
// and nothing in the configuration needs goldmark-highlighting's own path.
func (r fencedCodeRenderer) sharedFormatterApplies(n *ast.FencedCodeBlock, source []byte) bool {
	if r.config.WrapperRenderer != nil || r.config.CSSWriter != nil || n.Attributes() != nil {
		return false
	}
	return n.Info == nil || bytes.IndexByte(n.Info.Segment.Value(source), '{') <= 0
}

// formatterFor returns the shared formatter for fences in language: the
// formatter goldmark-highlighting would build for each of them.
func (r fencedCodeRenderer) formatterFor(language []byte) *chromahtml.Formatter {
	if f, ok := r.formatters.Load(string(language)); ok {
		return f.(*chromahtml.Formatter)
	}
	options := append([]chromahtml.Option(nil), r.config.FormatOptions...)
	if r.config.CodeBlockOptions != nil {
		options = append(options, r.config.CodeBlockOptions(highlightedBlock{language: language})...)
	}
	f, _ := r.formatters.LoadOrStore(string(language), chromahtml.New(options...))
	return f.(*chromahtml.Formatter)
}

// highlightedBlock is the CodeBlockContext of a highlighted fence without
// attributes.
type highlightedBlock struct{ language []byte }

func (b highlightedBlock) Language() ([]byte, bool) {
	return b.language, b.language != nil
}

func (b highlightedBlock) Highlighted() bool { return true }

func (b highlightedBlock) Attributes() highlighting.ImmutableAttributes { return nil }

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
	if language == nil {
		return r.highlight(w, source, node, entering)
	}
	if hasLexer(string(language)) {
		if !entering || !r.sharedFormatterApplies(n, source) {
			return r.highlight(w, source, node, entering)
		}
		var code strings.Builder
		for i := 0; i < n.Lines().Len(); i++ {
			line := n.Lines().At(i)
			code.Write(line.Value(source))
		}
		iterator, err := chroma.Coalesce(lexers.Get(string(language))).Tokenise(nil, code.String())
		if err != nil {
			// goldmark-highlighting writes the unhighlighted block.
			return r.highlight(w, source, node, entering)
		}
		_ = r.formatterFor(language).Format(w, r.style, iterator)
		return ast.WalkContinue, nil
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
