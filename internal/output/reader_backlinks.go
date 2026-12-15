package output

import (
	"fmt"
	"html"
	"net/url"
	"path"
	"strings"

	dom "golang.org/x/net/html"

	"github.com/yeasy/mdpress/internal/i18n"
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
// titles gives each page the name that tells it apart from its namesakes.
func buildReaderBacklinks(pages []SiteChapter, titles map[string]string, linksByPage [][]readerBodyLink) readerBacklinks {
	index := readerBacklinks{}
	for source, links := range linksByPage {
		seen := map[[2]string]bool{}
		for _, link := range links {
			key := [2]string{link.Target, link.Section}
			if link.Target == pages[source].Filename || seen[key] {
				continue
			}
			seen[key] = true
			label := titles[pages[source].Filename]
			if label == "" {
				label = pages[source].Title
			}
			if link.Heading != "" && link.Heading != pages[source].Title {
				label += " › " + link.Heading
			}
			index[link.Target] = append(index[link.Target], readerBacklink{pages[source].Filename, link.Section, label, link.Context})
		}
	}
	return index
}

type readerBodyLink struct {
	Target   string `json:"t"`
	Fragment string `json:"f,omitempty"`
	Section  string `json:"s,omitempty"`
	Heading  string `json:"h,omitempty"`
	Context  string `json:"x,omitempty"`
}

// Read from the rendered chapter body so escaped examples, code, and generated
// navigation never become relationships in the knowledge map or backlinks.
func readerBodyLinks(pages []SiteChapter, bodies []string, projectFiles, includeFragments bool) [][]readerBodyLink {
	known := make(map[string]string, len(pages)+1)
	for _, p := range pages {
		known[p.Filename] = p.Filename
	}
	if !projectFiles && len(pages) > 0 {
		known["index.html"] = pages[0].Filename
	}
	result := make([][]readerBodyLink, len(pages))
	for i, p := range pages {
		if !strings.Contains(bodies[i], "<a") {
			continue
		}
		doc, err := dom.Parse(strings.NewReader(bodies[i]))
		if err != nil {
			continue
		}
		section, heading := "", ""
		seen := map[[3]string]bool{}
		contexts := map[*dom.Node]string{}
		var visit func(*dom.Node)
		visit = func(n *dom.Node) {
			if n.Type == dom.ElementNode {
				switch n.Data {
				case "nav", "aside", "script", "style", "pre", "code", "svg", "math", "template":
					return
				case "h1", "h2", "h3", "h4", "h5", "h6":
					if id := readerAttr(n, "id"); id != "" {
						section, heading = id, readerText(n)
					}
				case "a":
					for _, c := range strings.Fields(readerAttr(n, "class")) {
						if c == "glossary-term" || c == "header-anchor" || c == "broken-link" || strings.HasPrefix(c, "footnote-") {
							return
						}
					}
					href, err := url.Parse(readerAttr(n, "href"))
					if err != nil || hasAttr(n, "download") {
						return
					}
					var target string
					switch {
					case projectFiles && href.Scheme == "mdpress-project" && href.Host == "file":
						target = known[strings.TrimPrefix(href.Path, "/")]
					case href.IsAbs() || href.Host != "" || strings.HasPrefix(href.Path, "/"):
						return
					case href.Path == "":
						if href.Fragment != "" && href.Fragment != "main-content" {
							target = p.Filename
						}
					default:
						target = known[path.Join(path.Dir(p.Filename), href.Path)]
					}
					fragment := href.Fragment
					if !includeFragments {
						fragment = ""
					}
					key := [3]string{target, section, fragment}
					if target == "" || (target == p.Filename && fragment == "") || seen[key] {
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
					context, found := contexts[block]
					if !found {
						snippet := []rune(readerText(block))
						if len(snippet) > 180 {
							snippet = append(snippet[:179], '…')
						}
						context = string(snippet)
						contexts[block] = context
					}
					result[i] = append(result[i], readerBodyLink{Target: target, Fragment: fragment,
						Section: section, Heading: heading, Context: context})
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				visit(c)
			}
		}
		visit(doc)
	}
	return result
}

func (index readerBacklinks) render(target, from string, ui i18n.UI) string {
	refs := index[target]
	if len(refs) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<aside class="reader-backlinks"><details><summary>%s</summary><ul>`, html.EscapeString(fmt.Sprintf(ui.ReferencedBy, len(refs))))
	for _, ref := range refs {
		u := url.URL{Path: relativeSiteHref(from, ref.file), Fragment: ref.section}
		fmt.Fprintf(&b, `<li><a href="%s">%s</a><p>%s</p></li>`, html.EscapeString(u.String()), html.EscapeString(ref.label), html.EscapeString(ref.context))
	}
	b.WriteString("</ul></details></aside>")
	return b.String()
}
