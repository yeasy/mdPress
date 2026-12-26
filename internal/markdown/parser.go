// Package markdown provides Markdown parsing and HTML conversion.
// Built on the goldmark library, it supports GFM extensions, syntax highlighting, footnotes, and more.
package markdown

import (
	"bytes"
	"fmt"
	htmlpkg "html"
	"strings"
	"unicode"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// HeadingInfo holds heading metadata, used for TOC generation.
type HeadingInfo struct {
	Level  int    // Heading level (1-6)
	Text   string // Heading text content
	ID     string // Heading ID, used for cross-references
	Line   int    // Line number of the heading
	Column int    // Column number of the heading
}

// ParserOption is a functional option type.
type ParserOption func(*Parser)

// Parser is the Markdown parser.
type Parser struct {
	md             goldmark.Markdown
	codeTheme      string
	allowHTML      bool
	wikiLinks      bool
	readerRanges   bool
	diagramsAsCode bool
	language       string
}

// WithReaderEditRanges records the source positions of editable preview blocks.
func WithReaderEditRanges() ParserOption {
	return func(p *Parser) { p.readerRanges = true }
}

// WithDiagramsAsCode keeps diagrams as source text for network-independent reading.
func WithDiagramsAsCode() ParserOption {
	return func(p *Parser) { p.diagramsAsCode = true }
}

// WithLanguage sets the book's language, such as "zh-CN", for the words mdPress
// puts into a chapter: the titles of alerts. The default is English.
func WithLanguage(language string) ParserOption {
	return func(p *Parser) { p.language = language }
}

// NewParser creates and returns a new Markdown parser instance.
func NewParser(opts ...ParserOption) *Parser {
	p := &Parser{
		codeTheme: "github",
		// Markdown sources are trusted input by default; see WithAllowHTML.
		allowHTML: true,
	}

	for _, opt := range opts {
		opt(p)
	}

	p.initGoldmark()
	return p
}

// initGoldmark initializes the goldmark parser and all extensions.
func (p *Parser) initGoldmark() {
	highlight := []highlighting.Option{
		highlighting.WithStyle(resolveCodeTheme(p.codeTheme)),
		highlighting.WithFormatOptions(
			chromahtml.WithClasses(true),
		),
		highlighting.WithCodeBlockOptions(codeBlockLangOptions),
	}
	exts := []goldmark.Extender{
		// GFM extensions.
		extension.NewTable(),
		extension.Strikethrough,
		extension.TaskList,
		extension.Linkify,
		// Footnotes.
		extension.Footnote,
		// Syntax highlighting. Class-based output (WithClasses) keeps token
		// colors out of inline style attributes; the matching stylesheets come
		// from HighlightCSSLight/HighlightCSSDark so code stays readable when
		// the reader toggles light/dark mode. Light/dark is selected by
		// mdpress's own html[data-theme] selectors, never by chroma's style
		// mode: chroma < 2.27 appended a mode class ("chroma light") to the
		// <pre>, which chromaCSS had to strip back out to keep the rules
		// matching; 2.27 made that class opt-in, so both sides now agree on a
		// bare ".chroma" without the workaround doing anything.
		highlighting.NewHighlighting(highlight...),
	}

	if p.wikiLinks {
		exts = append(exts, wikiLinkExtension{})
	}

	p.md = goldmark.New(
		goldmark.WithExtensions(exts...),
		goldmark.WithParserOptions(
			// Custom heading IDs: "## Heading {#custom-id}" sets the heading's
			// id instead of printing "{#custom-id}" as heading text (which is
			// what happened before — the braces showed up in every page, in the
			// sidebar, and every documented [link](#custom-id) was dead).
			// Only the ATX heading parser reads this option, so the attribute
			// syntax stays confined to heading lines.
			parser.WithAttribute(),
			// NOTE: Do NOT use parser.WithAutoHeadingID() here — Goldmark's
			// built-in auto-ID generator strips CJK characters, producing
			// meaningless IDs like "heading" or "41-".  Our custom
			// headingIDTransformer preserves Unicode letters (\p{L}) and
			// generates correct CJK-aware IDs such as "41-归纳法与机器学习".
			parser.WithASTTransformers(
				util.Prioritized(newHeadingIDTransformer(), 100),
			),
			// "![caption](img){#fig-id}" and a "{#tab-id}" row below a table
			// make cross-reference targets.
			CrossRefTargets(),
			CJKLineBreaks(),
		),
		goldmark.WithRendererOptions(append(p.rendererOptions(),
			// Ahead of goldmark-highlighting (200), to skip its lexer lookup
			// for languages Chroma doesn't know.
			renderer.WithNodeRenderers(util.Prioritized(newFencedCodeRenderer(highlight...), 150)))...),
	)
}

// rendererOptions returns the goldmark renderer options for this parser.
func (p *Parser) rendererOptions() []renderer.Option {
	options := []renderer.Option{renderer.WithNodeRenderers(util.Prioritized(figureRenderer{}, 100))}
	if p.readerRanges {
		options = append(options, renderer.WithNodeRenderers(util.Prioritized(readerInlineRenderer{}, 100)))
	}
	if !p.allowHTML {
		// Without WithUnsafe, goldmark drops raw HTML blocks and escapes
		// inline HTML, so <script>/<iframe>/onerror= in a Markdown source
		// cannot reach the reader's browser.
		return options
	}
	return append(options, html.WithUnsafe())
}

// Parse parses Markdown source and returns HTML and heading information.
func (p *Parser) Parse(source []byte) (string, []HeadingInfo, error) {
	html, headings, _, err := p.ParseWithDiagnostics(source)
	return html, headings, err
}

// ParseWithDiagnostics parses Markdown and also returns build-time warnings.
func (p *Parser) ParseWithDiagnostics(source []byte) (string, []HeadingInfo, []Diagnostic, error) {
	if len(source) == 0 {
		return "", []HeadingInfo{}, nil, nil
	}

	// A BOM or a front matter block is not prose. Left in place, the BOM stops
	// the first "# Heading" from being a heading, and the front matter renders
	// verbatim into the page, the search index and the PDF.
	original := source
	source, _ = StripLeadingMetadata(source)
	if len(source) == 0 {
		return "", []HeadingInfo{}, nil, nil
	}

	// Pre-process math formulas: replace $$...$$ and $...$ with safe placeholder
	// tokens to prevent goldmark from treating _ inside formulas as emphasis.
	mathProc := newMathPreprocessor()
	var sourceShifts []readerSourceShift
	if p.readerRanges {
		mathProc.onReplacement = func(from, to, width int) {
			sourceShifts = appendReaderSourceShift(sourceShifts, from, to, width)
		}
	}
	document, processedSource := p.parseDocument(source, mathProc)
	diagnostics := collectDiagnostics(document, processedSource)
	if offset := bytes.Count(original[:len(original)-len(source)], []byte("\n")); offset > 0 {
		for i := range diagnostics {
			diagnostics[i].Line += offset
		}
	}

	headings := p.documentHeadings(document, processedSource, mathProc)
	if p.readerRanges {
		markReaderEditRanges(document, original, processedSource, len(original)-len(source), sourceShifts)
	}

	// Render AST to HTML.
	var buf bytes.Buffer
	if err := p.md.Renderer().Render(&buf, processedSource, document); err != nil {
		return "", nil, nil, fmt.Errorf("failed to render Markdown: %w", err)
	}

	// Post-process: GFM Alerts, Mermaid code blocks, etc.
	var htmlResult string
	if p.diagramsAsCode {
		htmlResult = postProcessWithDiagrams(buf.String(), p.language, false)
	} else {
		htmlResult = postProcess(buf.String(), p.language)
	}

	// Restore math placeholders to KaTeX-recognizable HTML span elements.
	htmlResult = mathProc.postprocess(htmlResult)

	return htmlResult, headings, diagnostics, nil
}

// Headings finds the labels and IDs rendered by Parse without producing HTML.
func (p *Parser) Headings(source []byte) []HeadingInfo {
	body, _ := StripLeadingMetadata(source)
	mathProc := newMathPreprocessor()
	doc, processed := p.parseDocument(body, mathProc)
	return p.documentHeadings(doc, processed, mathProc)
}

func (p *Parser) documentHeadings(doc ast.Node, source []byte, mathProc *mathPreprocessor) []HeadingInfo {
	headings := p.collectHeadings(doc, source, newSourceIndex(source))
	for i := range headings {
		headings[i].Text = mathProc.restorePlainText(headings[i].Text)
	}
	return headings
}

func (p *Parser) parseDocument(source []byte, mathProc *mathPreprocessor) (ast.Node, []byte) {
	processedSource := []byte(mathProc.preprocess(string(source)))

	// Parse the pre-processed source into an AST. The math preprocessor is put
	// on the parse context so headingIDTransformer can restore math placeholders
	// before deriving a heading's anchor id — otherwise a heading containing
	// math ("## Energy $E=mc^2$ formula") slugs to the raw MDPMATH… token.
	reader := text.NewReader(processedSource)
	pc := parser.NewContext()
	pc.Set(mathProcContextKey, mathProc)
	return p.md.Parser().Parse(reader, parser.WithContext(pc)), processedSource
}

// collectHeadings recursively walks the AST to collect heading information.
// It returns the collected headings instead of mutating struct state, making
// concurrent Parse calls on the same Parser safe.
func (p *Parser) collectHeadings(node ast.Node, source []byte, index *sourceIndex) []HeadingInfo {
	var headings []HeadingInfo
	p.collectHeadingsRecurse(node, source, index, &headings)
	return headings
}

// collectHeadingsRecurse is the recursive helper for collectHeadings.
func (p *Parser) collectHeadingsRecurse(node ast.Node, source []byte, index *sourceIndex, headings *[]HeadingInfo) {
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		if heading, ok := child.(*ast.Heading); ok {
			*headings = append(*headings, p.extractHeadingInfo(heading, source, index))
		}
		if child.HasChildren() {
			p.collectHeadingsRecurse(child, source, index, headings)
		}
	}
}

// extractHeadingInfo extracts information from a heading node.
func (p *Parser) extractHeadingInfo(heading *ast.Heading, source []byte, index *sourceIndex) HeadingInfo {
	headingText := extractNodeText(heading, source)

	id := ""
	if idAttr, ok := heading.AttributeString("id"); ok {
		if idBytes, ok := idAttr.([]byte); ok {
			id = string(idBytes)
		}
	}
	if id == "" {
		id = generateHeadingID(headingText)
	}

	line, column := 0, 0
	if lines := heading.Lines(); lines != nil && lines.Len() > 0 {
		line, column = index.lineCol(lines.At(0).Start)
	}

	return HeadingInfo{
		Level:  heading.Level,
		Text:   headingText,
		ID:     id,
		Line:   line,
		Column: column,
	}
}

// SetCodeTheme sets the syntax highlighting theme.
func (p *Parser) SetCodeTheme(theme string) {
	p.codeTheme = theme
	// Note: The highlighting library falls back to a default style on invalid themes,
	// so no validation is needed here. The goldmark library does not expose errors for
	// invalid themes during style initialization.
	p.initGoldmark()
}

// generateHeadingID derives a heading's anchor id from its text with
// GitHub's slug algorithm (github-slugger), the one GitHub, GitBook-style
// books and most Markdown tooling link against: the text is lower-cased;
// letters, combining marks, numbers, connector punctuation ("_") and "-" are
// kept, in any script; each space becomes "-"; everything else is dropped.
// Spaces are not collapsed, so "Foo & Bar" is "foo--bar", exactly as on
// GitHub. Text with nothing left yields "heading".
func generateHeadingID(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r) || unicode.Is(unicode.Pc, r):
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "heading"
	}
	return b.String()
}

// WithCodeTheme is an option that sets the syntax highlighting theme.
func WithCodeTheme(theme string) ParserOption {
	return func(p *Parser) {
		p.codeTheme = theme
	}
}

// WithAllowHTML controls whether raw HTML in the Markdown source is passed
// through to the output. It defaults to true: mdpress treats Markdown sources
// as trusted, and books rely on inline HTML for layout goldmark cannot express.
// Pass false for content mdpress did not author — raw HTML is not sanitized,
// so a <script> tag in a chapter runs in every reader's browser.
func WithAllowHTML(allow bool) ParserOption {
	return func(p *Parser) {
		p.allowHTML = allow
	}
}

// codeBlockLangOptions returns per-code-block chroma formatter options that
// carry the fence language onto the rendered HTML (a data-lang attribute on
// <pre> and a language-<lang> class on <code>) so client-side JS can label
// code blocks. It only runs for highlighted blocks; fences whose language has
// no chroma lexer (e.g. mermaid, plantuml) keep goldmark-highlighting's
// default <pre><code class="language-..."> shape, which the mermaid/PlantUML
// post-processing regexes depend on.
func codeBlockLangOptions(c highlighting.CodeBlockContext) []chromahtml.Option {
	lang, ok := c.Language()
	if !ok || len(lang) == 0 {
		return nil
	}
	return []chromahtml.Option{
		chromahtml.WithPreWrapper(&langPreWrapper{lang: string(lang)}),
	}
}

// langPreWrapper reproduces chroma's default <pre><code> wrapper while adding
// the source language as data-lang / language-<lang> hooks.
type langPreWrapper struct {
	lang string
}

// Start writes the opening wrapper. styleAttr is chroma's own attribute for
// the <pre> element (` class="chroma light"` in class mode).
func (w *langPreWrapper) Start(code bool, styleAttr string) string {
	if !code {
		return fmt.Sprintf(`<pre%s>`, styleAttr)
	}
	lang := htmlpkg.EscapeString(w.lang)
	return fmt.Sprintf(`<pre%s data-lang="%s"><code class="language-%s">`, styleAttr, lang, lang)
}

// End writes the closing wrapper.
func (w *langPreWrapper) End(code bool) string {
	if code {
		return `</code></pre>`
	}
	return `</pre>`
}

var _ chromahtml.PreWrapper = (*langPreWrapper)(nil)
