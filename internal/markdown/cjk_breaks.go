package markdown

import (
	"unicode"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// CJKLineBreaks returns the parser option that joins Chinese and Japanese text
// the author wrapped over several source lines. Markdown reads a line break
// inside a paragraph as a space, which shows as a gap in the middle of a
// sentence, or of a word, in scripts written without spaces.
//
// Where that space is all that sets two lines apart, it stays: authors also
// write a term on a line of its own and explain it on the next.
//
// The HTML and Typst parsers share it, so a book reads the same in both.
func CJKLineBreaks() parser.Option {
	// After the cross-reference targets (110), which look at line breaks.
	return parser.WithASTTransformers(util.Prioritized(cjkLineBreakTransformer{}, 120))
}

type cjkLineBreakTransformer struct{}

func (cjkLineBreakTransformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || n.Type() != ast.TypeBlock || n.FirstChild() == nil || n.FirstChild().Type() != ast.TypeInline {
			return ast.WalkContinue, nil
		}
		joinCJKLines(n, source)
		return ast.WalkSkipChildren, nil
	})
}

// joinCJKLines removes the soft line breaks of one block that would show as a
// gap. It reads the block as one run of text, because the characters beside a
// break can be inside emphasis or a link, or behind a footnote's number.
func joinCJKLines(block ast.Node, source []byte) {
	type lineBreak struct {
		node *ast.Text
		at   int // characters before the break
	}
	var shown []rune
	var breaks []lineBreak
	firstLine := -1 // characters in it, once it has ended
	_ = ast.Walk(block, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Text:
			shown = append(shown, []rune(string(n.Segment.Value(source)))...)
			if firstLine < 0 && (n.SoftLineBreak() || n.HardLineBreak()) {
				firstLine = len(shown)
			}
			if n.SoftLineBreak() && !n.IsRaw() {
				breaks = append(breaks, lineBreak{n, len(shown)})
			}
		case *ast.String:
			shown = append(shown, []rune(string(n.Value))...)
		case *wikiLink:
			if n.isLiteral() {
				shown = append(shown, unicode.ReplacementChar)
			} else {
				shown = append(shown, []rune(n.label)...)
			}
		case *ast.Image, *ast.AutoLink, *extast.TaskCheckBox:
			shown = append(shown, unicode.ReplacementChar)
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	if len(breaks) > 0 && breaks[0].at == firstLine && isAlertBlock(block, shown) {
		breaks = breaks[1:] // The first line of an alert is its type and title.
	}
	for _, b := range breaks {
		if joinsCJK(shown[:b.at], shown[b.at:], isWrappedLine(b.node, source)) {
			b.node.SetSoftLineBreak(false)
		}
	}
}

// isAlertBlock reports whether block, which shows the given text, opens an
// alert ("> [!NOTE]").
func isAlertBlock(block ast.Node, shown []rune) bool {
	return block.Parent().Kind() == ast.KindBlockquote && block.PreviousSibling() == nil &&
		AlertMarker.MatchString(string(shown[:min(len(shown), len("[!IMPORTANT]"))]))
}

// wrappedColumns is the least width of a source line that counts as full, with
// a Chinese character two columns wide. Prose is wrapped at 70 columns or more;
// lines that end early do so on purpose, as the rows of a list without markers.
const wrappedColumns = 60

// isWrappedLine reports whether the source line that ends in t was broken for
// want of room. A line that holds one emphasized phrase alone is a title.
func isWrappedLine(t *ast.Text, source []byte) bool {
	if phrase, ok := t.PreviousSibling().(*ast.Emphasis); ok && t.Segment.IsEmpty() {
		before, ok := phrase.PreviousSibling().(*ast.Text)
		if phrase.PreviousSibling() == nil || ok && (before.SoftLineBreak() || before.HardLineBreak()) {
			return false
		}
	}
	columns := 0
	for _, r := range string(source[readerLineStart(source, t.Segment.Stop):t.Segment.Stop]) {
		columns++
		if r >= 0x2E80 {
			columns++
		}
	}
	return columns >= wrappedColumns
}

// joinsCJK reports whether the text before a line break runs on into the text
// after it without a space.
func joinsCJK(before, after []rune, wrapped bool) bool {
	if len(before) == 0 || len(after) == 0 {
		return false
	}
	last, first := before[len(before)-1], after[0]
	switch {
	case isFullWidthStop(last) && !unicode.Is(unicode.Hangul, first), isFullWidthStop(first):
		// These bring their own room, whatever stands beside them.
		return true
	case !wrapped:
		return false
	case isUnspaced(last) && isUnspaced(first):
		return true
	case isSharedPunct(last) && isSharedPunct(first):
		// ”|“ ends one quotation and starts another; the text in them tells
		// which language they are in.
		for len(before) > 0 && isSharedPunct(before[len(before)-1]) {
			before = before[:len(before)-1]
		}
		for len(after) > 0 && isSharedPunct(after[0]) {
			after = after[1:]
		}
		return len(before) > 0 && len(after) > 0 && isUnspaced(before[len(before)-1]) && isUnspaced(after[0])
	default:
		return isSharedPunct(last) && isUnspaced(first) || isUnspaced(last) && isSharedPunct(first)
	}
}

// isUnspaced reports whether r belongs to a script written without spaces
// between words, Chinese or Japanese, or to its punctuation. Korean is not
// among them: it separates words with spaces.
func isUnspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Bopomofo) ||
		r >= 0x3000 && r <= 0x303F || // CJK symbols and punctuation
		r == '・' || r == 'ー' || // shared by both kana, so in neither's table
		r >= 0xFE30 && r <= 0xFE4F || // CJK compatibility forms
		r >= 0xFF00 && r <= 0xFFEF && !unicode.Is(unicode.Hangul, r) // half-width and full-width forms
}

// isFullWidthStop reports whether r is a stop or a pause that takes up a whole
// character, most of it empty.
func isFullWidthStop(r rune) bool {
	switch r {
	case '，', '。', '、', '；', '：', '！', '？':
		return true
	}
	return false
}

// isSharedPunct reports whether r is punctuation that Chinese and Western text
// write with the same character.
func isSharedPunct(r rune) bool {
	switch r {
	case '“', '”', '‘', '’', '…', '—':
		return true
	}
	return false
}
