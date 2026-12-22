package output

import (
	"net/url"
	"path"
	"strings"

	dom "golang.org/x/net/html"

	"github.com/yeasy/mdpress/pkg/utils"
)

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

type readerBodyLink struct {
	Target   string `json:"t"`
	Fragment string `json:"f,omitempty"`
	Section  string `json:"s,omitempty"`
	Heading  string `json:"h,omitempty"`
	Context  string `json:"x,omitempty"`
}

// Read from the rendered chapter body so escaped examples, code, and generated
// navigation never become relationships in the knowledge map.
func readerBodyLinks(pages []SiteChapter, bodies []string, projectFiles, includeFragments bool) [][]readerBodyLink {
	known := make(map[string]string, len(pages)+1)
	for _, p := range pages {
		known[p.Filename] = p.Filename
	}
	if !projectFiles && len(pages) > 0 {
		known["index.html"] = pages[0].Filename
	}
	result := make([][]readerBodyLink, len(pages))
	utils.ForEach(len(pages), func(i int) {
		p := pages[i]
		if !strings.Contains(bodies[i], "<a") {
			return
		}
		doc, err := dom.Parse(strings.NewReader(bodies[i]))
		if err != nil {
			return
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
	})
	return result
}
