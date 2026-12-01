package output

import (
	"fmt"
	"html"
	"net/url"
	"path"
	"strings"

	dom "golang.org/x/net/html"
)

type readerBacklink struct{ file, section, label, context string }
type readerBacklinks map[string][]readerBacklink

func readerAttr(n *dom.Node, key string) string {
	value, _ := attrValue(n, key)
	return value
}

func readerText(n *dom.Node) string {
	var b strings.Builder
	for v := range n.Descendants() {
		if v.Type == dom.TextNode {
			b.WriteString(v.Data)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Index authored body links before the navigation and reader chrome are added.
// The current heading is the most precise stable location to return to.
func buildReaderBacklinks(pages []SiteChapter, bodies []string) readerBacklinks {
	index := readerBacklinks{}
	known := map[string]string{}
	for _, p := range pages {
		known[p.Filename] = p.Filename
	}
	if len(pages) > 0 {
		known["index.html"] = pages[0].Filename
	}
	for i, p := range pages {
		if !strings.Contains(bodies[i], "<a") {
			continue
		}
		doc, err := dom.Parse(strings.NewReader(bodies[i]))
		if err != nil {
			continue
		}
		section, label := "", p.Title
		seen := map[[2]string]bool{}
		var visit func(*dom.Node)
		visit = func(n *dom.Node) {
			if n.Type == dom.ElementNode {
				switch n.Data {
				case "nav", "aside", "script", "style", "pre", "code", "svg", "math", "template":
					return
				case "h1", "h2", "h3", "h4", "h5", "h6":
					if id := readerAttr(n, "id"); id != "" {
						section, label = id, readerText(n)
						if label != p.Title {
							label = p.Title + " › " + label
						}
					}
				case "a":
					for _, c := range strings.Fields(readerAttr(n, "class")) {
						if c == "glossary-term" || c == "header-anchor" || strings.HasPrefix(c, "footnote-") {
							return
						}
					}
					href, err := url.Parse(readerAttr(n, "href"))
					if err != nil || href.IsAbs() || href.Host != "" || href.Path == "" || strings.HasPrefix(href.Path, "/") || hasAttr(n, "download") {
						return
					}
					target := known[path.Join(path.Dir(p.Filename), href.Path)]
					key := [2]string{target, section}
					if target == "" || target == p.Filename || seen[key] {
						return
					}
					seen[key] = true
					block := n
					for a := n.Parent; a != nil; a = a.Parent {
						if a.Data == "p" || a.Data == "li" || a.Data == "td" {
							block = a
							break
						}
					}
					context := []rune(readerText(block))
					if len(context) > 180 {
						context = append(context[:179], '…')
					}
					index[target] = append(index[target], readerBacklink{p.Filename, section, label, string(context)})
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				visit(c)
			}
		}
		visit(doc)
	}
	return index
}

func (index readerBacklinks) render(target, from, lang string) string {
	refs := index[target]
	if len(refs) == 0 {
		return ""
	}
	caption := "Referenced from"
	if strings.HasPrefix(strings.ToLower(lang), "zh") {
		caption = "哪些小节引用了本章"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<aside class="reader-backlinks"><details><summary>%s (%d)</summary><ul>`, caption, len(refs))
	for _, ref := range refs {
		u := url.URL{Path: relativeSiteHref(from, ref.file), Fragment: ref.section}
		fmt.Fprintf(&b, `<li><a href="%s">%s</a><p>%s</p></li>`, html.EscapeString(u.String()), html.EscapeString(ref.label), html.EscapeString(ref.context))
	}
	b.WriteString("</ul></details></aside>")
	return b.String()
}
