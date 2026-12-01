package mermaid

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/yeasy/mdpress/pkg/utils"
)

// finishSVG turns Mermaid's output into markup that is safe and well-behaved
// inlined into a page next to other diagrams. canonical is the id the diagram
// was drawn with.
func finishSVG(raw, canonical string) (string, error) {
	if strings.Contains(strings.ToLower(raw), "<foreignobject") {
		return "", &DiagramError{Message: "Mermaid draws the labels of this diagram type as HTML, which cannot be inlined safely; " +
			"it is drawn in the reader's browser instead (the ePub shows its source)"}
	}
	clean, err := utils.SanitizeSVG(raw)
	if err != nil {
		if errors.Is(err, utils.ErrNoSVGElement) {
			return "", &DiagramError{Message: "Mermaid output is not an SVG image"}
		}
		return "", err
	}
	ctx := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(clean), ctx)
	if err != nil || len(nodes) == 0 {
		return "", &DiagramError{Message: "Mermaid output is not an SVG image"}
	}
	var root *html.Node
	for _, n := range nodes {
		if n.Type == html.ElementNode && n.Namespace == "svg" && n.Data == "svg" {
			root = n
			break
		}
	}
	if root == nil {
		return "", &DiagramError{Message: "Mermaid output is not an SVG image"}
	}
	setAttr(root, "id", canonical)
	namespaceIDs(root, canonical)
	makeResponsive(root)

	var b strings.Builder
	if err := html.Render(&b, root); err != nil {
		return "", err
	}
	return b.String(), nil
}

// namespaceIDs renames every id Mermaid did not derive from the diagram's own
// id (the sequence diagram's "actor0", the Sankey's "linearGradient-4", the
// architecture icons' counter-based "IconifyId…") to canonical-N, numbered in
// document order, and rewrites the references to them. A PDF or single-file
// HTML book inlines every diagram into one document, where such ids collide
// and a link drawn with url(#linearGradient-4) picks up another diagram's
// gradient; numbering them also keeps the output independent of how many
// diagrams the render page drew before this one.
//
// Mermaid also repeats ids inside one diagram (a mindmap node's group and its
// shape share one; a sequence diagram draws an actor twice), which an ePub
// validator rejects. Every repeat after the first gets a fresh id; references
// keep resolving to the first, which is what a browser does anyway.
func namespaceIDs(root *html.Node, canonical string) {
	renamed := map[string]string{}
	seen := map[string]bool{canonical: true}
	dups := 0
	var collect func(*html.Node)
	collect = func(n *html.Node) {
		if n.Type == html.ElementNode && n != root {
			for i, a := range n.Attr {
				if a.Namespace != "" || a.Key != "id" {
					continue
				}
				id := a.Val
				if !derivedID(id, canonical) {
					var ok bool
					if id, ok = renamed[a.Val]; !ok {
						id = canonical + "-" + strconv.Itoa(len(renamed)+1)
						renamed[a.Val] = id
					}
				}
				if seen[id] {
					dups++
					id = canonical + "-dup" + strconv.Itoa(dups)
				}
				seen[id] = true
				n.Attr[i].Val = id
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(root)
	if len(renamed) == 0 {
		return
	}
	rewriteURLs := func(s string) string {
		if !strings.Contains(s, "url(") {
			return s
		}
		return urlRefPattern.ReplaceAllStringFunc(s, func(m string) string {
			sub := urlRefPattern.FindStringSubmatch(m)
			if id, ok := renamed[sub[2]]; ok {
				return "url(" + sub[1] + "#" + id
			}
			return m
		})
	}
	var rewrite func(*html.Node)
	rewrite = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			if n.Parent != nil && n.Parent.Data == "style" {
				n.Data = rewriteURLs(n.Data)
			}
		case html.ElementNode:
			for i, a := range n.Attr {
				if a.Key == "href" && strings.HasPrefix(a.Val, "#") {
					if id, ok := renamed[a.Val[1:]]; ok {
						n.Attr[i].Val = "#" + id
					}
					continue
				}
				n.Attr[i].Val = rewriteURLs(a.Val)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			rewrite(c)
		}
	}
	rewrite(root)
}

// derivedID reports whether id is one Mermaid built from the diagram's own id
// (for example "<id>_flowchart-v2-pointEnd").
func derivedID(id, canonical string) bool {
	rest, ok := strings.CutPrefix(id, canonical)
	return ok && (rest == "" || rest[0] == '_' || rest[0] == '-')
}

// urlRefPattern matches a url(#fragment) reference, with optional quotes.
var urlRefPattern = regexp.MustCompile(`url\(\s*(['"]?)#([^)'"\s]+)`)

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func getAttr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func removeAttr(n *html.Node, key string) {
	kept := n.Attr[:0]
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			continue
		}
		kept = append(kept, a)
	}
	n.Attr = kept
}

// makeResponsive gives the root its natural size from the viewBox (Mermaid
// usually writes width="100%" with a max-width style, which an ePub reader or
// Typst cannot size), and lets it shrink to the column without growing past
// its natural width.
func makeResponsive(root *html.Node) {
	if vb, ok := getAttr(root, "viewBox"); ok {
		f := strings.Fields(strings.ReplaceAll(vb, ",", " "))
		if len(f) == 4 {
			setAttr(root, "width", f[2])
			setAttr(root, "height", f[3])
		}
	}
	decls := []string{"display:block", "margin:0 auto", "max-width:100%", "height:auto"}
	if style, ok := getAttr(root, "style"); ok {
		for d := range strings.SplitSeq(style, ";") {
			name, _, _ := strings.Cut(d, ":")
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "", "width", "height", "max-width", "display", "margin":
				continue
			}
			decls = append(decls, strings.TrimSpace(d))
		}
		removeAttr(root, "style")
	}
	setAttr(root, "style", strings.Join(decls, ";")+";")
}
