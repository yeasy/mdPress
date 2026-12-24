package linkrewrite

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// besideFigures finds the paragraphs right before and right after a figure or
// table with a numbered caption. A reader there has the figure in view, so a
// link to it leads nowhere. The result maps where such a paragraph starts to
// the anchors that need no link in it.
func besideFigures(content string) map[int][]string {
	blocks := topBlocks(content)
	beside := map[int][]string{}
	above := map[int]bool{} // figures whose caption stands above them
	for i, block := range blocks {
		if block.anchor == "" {
			continue
		}
		first, last := i, i
		switch {
		case i > 0 && blocks[i-1].figure && !above[i-1]:
			first = i - 1
		case i+1 < len(blocks) && blocks[i+1].figure:
			last = i + 1
			above[last] = true
		default:
			continue
		}
		for _, at := range []int{first - 1, last + 1} {
			if at >= 0 && at < len(blocks) && blocks[at].text {
				beside[blocks[at].start] = append(beside[blocks[at].start], block.anchor)
			}
		}
	}
	return beside
}

// A topBlock is an element that stands in no other.
type topBlock struct {
	start  int
	anchor string // of the numbered caption it is
	text   bool   // a paragraph of running text
	figure bool   // what can have a caption
}

func topBlocks(content string) []topBlock {
	var blocks []topBlock
	var open []string
	z := html.NewTokenizer(strings.NewReader(content))
	for offset := 0; ; {
		kind := z.Next()
		if kind == html.ErrorToken {
			return blocks
		}
		raw := z.Raw()
		start := offset
		offset += len(raw)
		switch kind {
		case html.StartTagToken, html.SelfClosingTagToken:
			isCaption := bytes.HasPrefix(raw, []byte(captionTag))
			name, _ := z.TagName()
			tag := string(name)
			if len(open) == 0 {
				block := topBlock{start: start, text: tag == "p" && !isCaption}
				switch tag {
				case "p", "ul", "ol", "dl", "h1", "h2", "h3", "h4", "h5", "h6", "hr":
				default:
					block.figure = true
				}
				if isCaption {
					// The label is in the first words of the caption.
					if m := figureCaption.FindStringSubmatchIndex(content[start:]); m != nil && m[0] == 0 {
						own := content[start:]
						block.anchor = figureAnchor(own[m[6]:m[7]], own[m[8]:m[9]])
					}
				}
				blocks = append(blocks, block)
			} else if tag == "img" || tag == "svg" {
				// A paragraph with a picture is a figure.
				if last := &blocks[len(blocks)-1]; last.text {
					last.text, last.figure = false, true
				}
			}
			if kind == html.StartTagToken && !voidElement[tag] {
				open = append(open, tag)
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			for j := len(open) - 1; j >= 0; j-- {
				if open[j] == string(name) {
					open = open[:j]
					break
				}
			}
		}
	}
}
