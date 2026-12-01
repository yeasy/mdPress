package plantuml

import "github.com/yeasy/mdpress/internal/markdown"

// RewriteMarkdownBlocks replaces each ```plantuml fence in Markdown source
// with the text replace returns for its code, for outputs that are generated
// from Markdown rather than HTML (Typst). A block for which replace returns
// false is left as it is. See markdown.RewriteFencedBlocks.
func RewriteMarkdownBlocks(md string, replace func(code string) (string, bool)) string {
	return markdown.RewriteFencedBlocks(md, "plantuml", replace)
}
