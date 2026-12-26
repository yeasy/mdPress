package linkrewrite

import (
	"bytes"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/yeasy/mdpress/pkg/utils"
)

// figureLabel matches a numbered figure or table label, as a caption starts
// with and as the text around it refers to: "图1-2", "表 3.1", "Figure 2-4".
var figureLabel = regexp.MustCompile(`(图|表|Figure|Table)(\s*)(\d+(?:[-.]\d+)*)`)

// figureCaption matches a caption paragraph's opening tag and its label.
var figureCaption = regexp.MustCompile(
	`<p class="caption"((?: [a-z-]+="[^"]*")*)>((?:<(?:em|strong)>){0,2})(图|表|Figure|Table)\s*(\d+(?:[-.]\d+)*)`)

// figureAnchor names the caption a label belongs to. Figures and tables are
// numbered apart, in either language.
func figureAnchor(kind, number string) string {
	prefix := "fig-"
	if kind == "表" || kind == "Table" {
		prefix = "tab-"
	}
	return prefix + strings.ReplaceAll(number, ".", "-")
}

// Figures knows where the numbered captions of a book's chapters are.
type Figures struct {
	anchors []map[string]bool
	owners  map[string]int
	pages   []string
}

// FindFigures looks for the numbered captions in the chapters. pages holds
// each chapter's page file name; pass nil when all chapters share one
// document, where only mentions in the caption's own chapter are linked.
func FindFigures(contents, pages []string) *Figures {
	f := &Figures{anchors: make([]map[string]bool, len(contents)), owners: map[string]int{}, pages: pages}
	utils.ForEach(len(contents), func(i int) {
		if strings.Contains(contents[i], captionTag) {
			_, f.anchors[i] = nameCaptions(contents[i])
		}
	})
	for i, anchors := range f.anchors {
		for id := range anchors {
			if _, seen := f.owners[id]; seen {
				f.owners[id] = -1 // Two chapters number a figure alike: neither is the target.
			} else {
				f.owners[id] = i
			}
		}
	}
	return f
}

const captionTag = `<p class="caption"`

// nameCaptions gives each numbered caption an anchor and lists them.
func nameCaptions(content string) (string, map[string]bool) {
	anchors := map[string]bool{}
	return figureCaption.ReplaceAllStringFunc(content, func(tag string) string {
		m := figureCaption.FindStringSubmatch(tag)
		id := figureAnchor(m[3], m[4])
		if anchors[id] || strings.Contains(m[1], ` id="`) {
			return tag
		}
		anchors[id] = true
		return captionTag + ` id="` + id + `"` + tag[len(captionTag):]
	}), anchors
}

// Link gives the numbered captions of chapter i an anchor and turns the
// mentions of one in running text ("see Figure 2-4") into links, so a reader
// can jump to the figure or preview it. A mention resolves to a caption in
// its own chapter first, then to the one other chapter that has it. Next to
// the figure itself a mention stays plain text.
func (f *Figures) Link(i int, content string) string {
	if len(f.owners) == 0 {
		return content
	}
	var beside map[int][]string
	if len(f.anchors[i]) > 0 {
		content, _ = nameCaptions(content)
		beside = besideFigures(content)
	}
	return linkFigureMentions(content, beside, func(kind, number string) string {
		id := figureAnchor(kind, number)
		if f.anchors[i][id] {
			return "#" + id
		}
		if owner, ok := f.owners[id]; ok && owner >= 0 && owner < len(f.pages) && f.pages[owner] != "" {
			page := f.pages[owner]
			if i < len(f.pages) && f.pages[i] != "" {
				page = relativeSiteTarget(f.pages[i], page)
			}
			return (&url.URL{Path: page}).EscapedPath() + "#" + id
		}
		return ""
	})
}

// Key stands for all that Link takes from the text of the other chapters.
func (f *Figures) Key() string {
	parts := make([]string, 0, 2*len(f.owners))
	for _, id := range slices.Sorted(maps.Keys(f.owners)) {
		parts = append(parts, id, strconv.Itoa(f.owners[id]))
	}
	return utils.StableHash(parts...)
}

// figureSkip lists the elements whose text is never a reference to link:
// links and controls, code, headings, and markup that is not prose.
var figureSkip = map[string]bool{
	"a": true, "button": true, "code": true, "pre": true, "script": true, "style": true, "svg": true, "math": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "figcaption": true, "caption": true,
	"textarea": true, "select": true, "summary": true, "nav": true,
}

func linkFigureMentions(content string, beside map[int][]string, resolve func(kind, number string) string) string {
	if !figureLabel.MatchString(content) {
		return content
	}
	var b bytes.Buffer
	b.Grow(len(content) + 256)
	z := html.NewTokenizer(strings.NewReader(content))
	var skipped []string // open elements whose text is left alone
	changed := false
	offset := 0
	var inView []string // anchors of the figures next to this paragraph
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		raw := z.Raw()
		if anchors, ok := beside[offset]; ok {
			inView = anchors
		}
		offset += len(raw)
		switch kind {
		case html.StartTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			caption := false
			if tag == "p" && hasAttr && bytes.Contains(raw, []byte(`class="caption"`)) {
				caption = true
			}
			if len(skipped) > 0 || figureSkip[tag] || caption || bytes.Contains(raw, []byte(`class="mermaid"`)) {
				if !voidElement[tag] {
					skipped = append(skipped, tag)
				}
			}
			b.Write(raw)
		case html.EndTagToken:
			name, _ := z.TagName()
			tag := string(name)
			if tag == "p" {
				inView = nil
			}
			if n := len(skipped); n > 0 {
				for j := n - 1; j >= 0; j-- {
					if skipped[j] == tag {
						skipped = skipped[:j]
						break
					}
				}
			}
			b.Write(raw)
		case html.TextToken:
			if len(skipped) > 0 || !figureLabel.Match(raw) {
				b.Write(raw)
				continue
			}
			text := string(raw)
			last := 0
			for _, m := range figureLabel.FindAllStringSubmatchIndex(text, -1) {
				label, word, number := text[m[0]:m[1]], text[m[2]:m[3]], text[m[6]:m[7]]
				// "Figure" inside a longer word, or a number that runs on, is not a label.
				if (word == "Figure" || word == "Table") && m[0] > 0 && isWordByte(text[m[0]-1]) {
					continue
				}
				if m[1] < len(text) && (isWordByte(text[m[1]]) && text[m[1]] < 0x80) {
					continue
				}
				if slices.Contains(inView, figureAnchor(word, number)) {
					continue
				}
				href := resolve(word, number)
				if href == "" {
					continue
				}
				b.WriteString(text[last:m[0]])
				fmt.Fprintf(&b, `<a class="figure-ref" href="%s">%s</a>`, html.EscapeString(href), label)
				last = m[1]
				changed = true
			}
			b.WriteString(text[last:])
		default:
			b.Write(raw)
		}
	}
	if !changed {
		return content
	}
	return b.String()
}

var voidElement = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true, "input": true,
	"link": true, "meta": true, "source": true, "track": true, "wbr": true,
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
