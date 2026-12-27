package pdfimport

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/yeasy/mdpress/internal/htmlmd"
)

type line struct {
	text string
	size float64
	y    float64
}

// Sample the first visible character of each line. A PDF can scale its fonts
// via the text matrix, so the raw font size alone can misidentify headings.
func (l *line) measure(worker pdfium.Pdfium, page references.FPDF_TEXTPAGE, pos int) {
	font, err := worker.FPDFText_GetFontSize(&requests.FPDFText_GetFontSize{TextPage: page, Index: pos})
	if err != nil {
		return
	}
	l.size = font.FontSize
	matrix, err := worker.FPDFText_GetMatrix(&requests.FPDFText_GetMatrix{TextPage: page, Index: pos})
	if err != nil {
		return
	}
	l.y = float64(matrix.Matrix.F)
	l.size *= math.Hypot(float64(matrix.Matrix.C), float64(matrix.Matrix.D))
}

// PDFium supplies lines in reading order. Use the median size on this page
// for body text. OCR has no font metrics but still provides paragraph breaks.
func layout(raw string, worker pdfium.Pdfium, textPage references.FPDF_TEXTPAGE) Page {
	var lines []line
	var sizes []float64
	index := 0
	for part := range strings.SplitSeq(raw, "\n") {
		l := line{text: strings.TrimSpace(part)}
		if worker != nil && l.text != "" {
			indent, _, _ := strings.Cut(part, l.text)
			l.measure(worker, textPage, index+utf8.RuneCountInString(indent))
			// Tiny page numbers can shift the median on short pages and
			// make an ordinary paragraph look like a heading.
			if l.size > 0 && strings.Trim(l.text, "0123456789-/ ") != "" {
				sizes = append(sizes, l.size)
			}
		}
		index += utf8.RuneCountInString(part) + 1
		lines = append(lines, l)
	}
	var body float64
	if len(sizes) > 0 {
		slices.Sort(sizes)
		body = sizes[(len(sizes)-1)/2]
	}
	return formatLines(lines, body)
}

func formatLines(lines []line, body float64) Page {
	// Construct text nodes directly. Never let literal Markdown or HTML from
	// the PDF turn into image fetches, templates, or executable markup.
	root := &html.Node{Type: html.DocumentNode}
	var paragraphs []string
	add := func(kind atom.Atom, text string) {
		if text == "" {
			return
		}
		node := &html.Node{Type: html.ElementNode, DataAtom: kind, Data: kind.String()}
		node.AppendChild(&html.Node{Type: html.TextNode, Data: text})
		root.AppendChild(node)
		paragraphs = append(paragraphs, text)
	}
	var paragraph strings.Builder
	var prev line
	for _, l := range lines {
		heading := body > 0 && l.size > body*1.25 && utf8.RuneCountInString(l.text) < 120
		if l.text == "" || heading || math.Abs(prev.y-l.y) > body*1.65 {
			add(atom.P, paragraph.String())
			paragraph.Reset()
		}
		if heading {
			add(atom.H2, l.text)
		} else if l.text != "" {
			if paragraph.Len() > 0 && needSpace(prev.text, l.text) {
				paragraph.WriteByte(' ')
			}
			// A soft hyphen is a discretionary break, not part of the word.
			paragraph.WriteString(strings.TrimSuffix(l.text, "\u00ad"))
		}
		prev = l
	}
	add(atom.P, paragraph.String())
	return Page{Text: strings.Join(paragraphs, "\n\n"), Markdown: htmlmd.Convert(root, htmlmd.Options{})}
}

func needSpace(left, right string) bool {
	a, n := utf8.DecodeLastRuneInString(left)
	b, _ := utf8.DecodeRuneInString(right)
	switch a {
	case '\u00ad':
		return false
	case '-', '\u2010', '\u2011':
		// Keep a printed hyphen attached to the next part of a token.
		// A standalone dash (as in "x - y") still takes a space.
		prev, size := utf8.DecodeLastRuneInString(left[:len(left)-n])
		if size > 0 && !unicode.IsSpace(prev) {
			return false
		}
	}
	return !cjk(a) && !cjk(b)
}

func cjk(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		(r >= 0x3000 && r <= 0x303f) || (r >= 0xff01 && r <= 0xff60)
}
