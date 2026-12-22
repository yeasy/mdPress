package linkrewrite

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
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

// LinkFigureReferences gives each numbered caption an anchor and turns the
// mentions of it in running text ("see Figure 2-4") into links, so a reader
// can jump to the figure or preview it. A mention resolves to a caption in
// its own chapter first, then to the one other chapter that has it. pages
// holds each chapter's page file name; pass nil when all chapters share one
// document, where only mentions in the caption's own chapter are linked.
func LinkFigureReferences(contents, pages []string) []string {
	anchors := make([]map[string]bool, len(contents))
	out := make([]string, len(contents))
	utils.ForEach(len(contents), func(i int) {
		content := contents[i]
		if !strings.Contains(content, `<p class="caption"`) {
			out[i] = content
			return
		}
		anchors[i] = map[string]bool{}
		out[i] = figureCaption.ReplaceAllStringFunc(content, func(tag string) string {
			m := figureCaption.FindStringSubmatch(tag)
			id := figureAnchor(m[3], m[4])
			if anchors[i][id] || strings.Contains(m[1], ` id="`) {
				return tag
			}
			anchors[i][id] = true
			return `<p class="caption" id="` + id + `"` + tag[len(`<p class="caption"`):]
		})
	})
	owners := map[string]int{}
	for i := range anchors {
		for id := range anchors[i] {
			if _, seen := owners[id]; seen {
				owners[id] = -1 // Two chapters number a figure alike: neither is the target.
			} else {
				owners[id] = i
			}
		}
	}
	if len(owners) == 0 {
		return out
	}
	utils.ForEach(len(out), func(i int) {
		out[i] = linkFigureMentions(out[i], func(kind, number string) string {
			id := figureAnchor(kind, number)
			if anchors[i][id] {
				return "#" + id
			}
			if owner, ok := owners[id]; ok && owner >= 0 && pages != nil && owner < len(pages) && pages[owner] != "" {
				page := pages[owner]
				if i < len(pages) && pages[i] != "" {
					page = relativeSiteTarget(pages[i], page)
				}
				return (&url.URL{Path: page}).EscapedPath() + "#" + id
			}
			return ""
		})
	})
	return out
}

// figureSkip lists the elements whose text is never a reference to link:
// links and controls, code, headings, and markup that is not prose.
var figureSkip = map[string]bool{
	"a": true, "button": true, "code": true, "pre": true, "script": true, "style": true, "svg": true, "math": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "figcaption": true, "caption": true,
	"textarea": true, "select": true, "summary": true, "nav": true,
}

func linkFigureMentions(content string, resolve func(kind, number string) string) string {
	if !figureLabel.MatchString(content) {
		return content
	}
	var b bytes.Buffer
	b.Grow(len(content) + 256)
	z := html.NewTokenizer(strings.NewReader(content))
	var skipped []string // open elements whose text is left alone
	changed := false
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		raw := z.Raw()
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
			if n := len(skipped); n > 0 {
				tag := string(name)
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
