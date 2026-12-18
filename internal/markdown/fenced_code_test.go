package markdown

import (
	"bytes"
	"sync"
	"testing"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// fencedCodeSample covers every path of fencedCodeRenderer: languages with a
// lexer (twice, and in another case), fences with attributes, a language
// Chroma does not know, and a fence without a language.
const fencedCodeSample = "```go\nfunc main() {}\n```\n\n" +
	"```python\nprint(\"<x>\")\n```\n\n" +
	"```go\nvar x = 1 // again\n```\n\n" +
	"```Go\npackage main\n```\n\n" +
	"```go {linenos=true, hl_lines=[1]}\na := 1\nb := 2\n```\n\n" +
	"```go {style=monokai}\nx\n```\n\n" +
	"```mermaid\ngraph TD; A-->B\n```\n\n" +
	"```\nplain <text>\n```\n"

// TestFencedCodeRendererMatchesGoldmarkHighlighting pins that the shared
// formatters write exactly what goldmark-highlighting writes with a new
// formatter per block, including when parse workers share them.
func TestFencedCodeRendererMatchesGoldmarkHighlighting(t *testing.T) {
	options := []highlighting.Option{
		highlighting.WithStyle("dracula"),
		highlighting.WithFormatOptions(chromahtml.WithClasses(true)),
		highlighting.WithCodeBlockOptions(codeBlockLangOptions),
	}
	render := func(md goldmark.Markdown) string {
		var out bytes.Buffer
		if err := md.Convert([]byte(fencedCodeSample), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	want := render(goldmark.New(goldmark.WithExtensions(highlighting.NewHighlighting(options...))))
	shared := goldmark.New(
		goldmark.WithExtensions(highlighting.NewHighlighting(options...)),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(newFencedCodeRenderer(options...), 150))),
	)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := render(shared); got != want {
				t.Errorf("shared formatter output differs:\n got: %s\nwant: %s", got, want)
			}
		}()
	}
	wg.Wait()
}
