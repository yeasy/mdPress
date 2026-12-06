package htmlmd

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Metadata describes a page.
type Metadata struct {
	Title       string
	Author      string
	Language    string
	Description string
	SiteName    string
	// Part names the document a page belongs to, from
	// <meta name="mdpress:part">, so pages split from one document stay
	// together when several documents are imported into one book.
	Part string
}

// ReadMetadata reads the title, author, language and description of a page.
func ReadMetadata(doc *html.Node) Metadata {
	var meta Metadata
	var pageTitle, firstH1 string
	var h1s []string
	walk(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		switch n.DataAtom {
		case atom.Html:
			meta.Language = strings.TrimSpace(attr(n, "lang"))
		case atom.Title:
			if pageTitle == "" {
				pageTitle = clean(textContent(n))
			}
		case atom.H1:
			text := clean(textContent(n))
			if firstH1 == "" {
				firstH1 = text
			}
			h1s = append(h1s, text)
		case atom.Meta:
			name := strings.ToLower(attr(n, "name") + attr(n, "property"))
			content := clean(attr(n, "content"))
			switch name {
			case "og:title", "twitter:title":
				if meta.Title == "" {
					meta.Title = content
				}
			case "author", "article:author", "dc.creator":
				if meta.Author == "" && !strings.Contains(content, "://") {
					meta.Author = content
				}
			case "description", "og:description":
				if meta.Description == "" {
					meta.Description = content
				}
			case "og:site_name":
				meta.SiteName = content
			case "mdpress:part":
				meta.Part = content
			}
		}
		return true
	})
	if meta.Title == "" {
		meta.Title = pageTitle
	}
	// "Article - Site" titles: prefer the page's own <h1> when the title is
	// that heading plus a site name.
	for _, heading := range h1s {
		if len(heading) >= 4 && len(heading) < len(meta.Title) && titleWithSiteName(meta.Title, heading) {
			meta.Title = heading
			break
		}
	}
	if meta.Title == "" {
		meta.Title = firstH1
	}
	if meta.SiteName != "" {
		for _, separator := range titleSeparators {
			meta.Title = strings.TrimSuffix(meta.Title, separator+meta.SiteName)
		}
	}
	return meta
}

var titleSeparators = []string{" | ", " - ", " — ", " – ", " · ", " :: ", "｜", " _ "}

func titleWithSiteName(title, heading string) bool {
	lower, key := strings.ToLower(title), strings.ToLower(heading)
	for _, separator := range titleSeparators {
		if strings.HasPrefix(lower, key+separator) || strings.HasSuffix(lower, separator+key) {
			return true
		}
	}
	return false
}

var (
	unlikely = regexp.MustCompile(`(?i)(^|[\s_-])(comments?|share|sharing|social|related|sidebar|navbox|catlinks|mw-editsection|reflist-edit|advert|ads?|promo|newsletter|subscribe|cookie|breadcrumbs?|footer|nav|navbar|menu|popup|modal|banner|sponsor(ed)?|widget|toolbar|pagination|pager|skip|masthead|byline-share|signup|disqus|outbrain|taboola)([\s_-]|$)`)
	likely   = regexp.MustCompile(`(?i)article|content|post|entry|main|story|prose|markdown|body|text`)
)

// Article returns the element holding the main content of a page, with
// navigation, comments, sharing links and similar page furniture removed.
// The document is modified in place.
func Article(doc *html.Node) *html.Node {
	removeHidden(doc)
	body := find(doc, atom.Body)
	if body == nil {
		body = doc
	}
	candidate := semanticContent(body)
	if candidate != nil {
		// <main> often wraps menus and headers too; narrow it to the element
		// holding the paragraphs when that keeps most of the text.
		if inner := scoredContent(candidate); inner != nil && inner != candidate &&
			(textLength(inner)-linkTextLength(inner))*10 >= (textLength(candidate)-linkTextLength(candidate))*7 {
			candidate = inner
		}
	}
	if candidate == nil {
		candidate = scoredContent(body)
	}
	if candidate == nil {
		candidate = body
	}
	prune(candidate)
	return candidate
}

func removeHidden(root *html.Node) {
	var drop []*html.Node
	walk(root, func(n *html.Node) bool {
		if n.Type == html.CommentNode {
			drop = append(drop, n)
			return false
		}
		if n.Type != html.ElementNode {
			return true
		}
		// MathML kept for accessibility is often hidden; it holds the TeX source.
		if isMath(n) {
			return false
		}
		style := strings.ReplaceAll(strings.ToLower(attr(n, "style")), " ", "")
		if skipped[n.DataAtom] && n.DataAtom != atom.Input || hasAttr(n, "hidden") || strings.EqualFold(attr(n, "aria-hidden"), "true") &&
			n.DataAtom != atom.Img || strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") {
			drop = append(drop, n)
			return false
		}
		return true
	})
	for _, n := range drop {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	}
}

// semanticContent picks <article>, <main> or role=main when the page marks
// its content.
func semanticContent(body *html.Node) *html.Node {
	total := textLength(body)
	var best *html.Node
	bestLength := 0
	walk(body, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		if n.DataAtom == atom.Article || n.DataAtom == atom.Main || strings.EqualFold(attr(n, "role"), "main") ||
			strings.EqualFold(attr(n, "itemprop"), "articleBody") {
			length := textLength(n) - linkTextLength(n)
			if length > bestLength {
				best, bestLength = n, length
			}
		}
		return true
	})
	// A lone teaser <article> in a long page is not the content.
	if best == nil || bestLength < 80 || bestLength*4 < total-linkTextLength(body) {
		return nil
	}
	// Prefer the innermost <article> when <main> wraps one that holds nearly all text.
	if best.DataAtom != atom.Article {
		var inner *html.Node
		walk(best, func(n *html.Node) bool {
			if n != best && n.Type == html.ElementNode && n.DataAtom == atom.Article && inner == nil &&
				(textLength(n)-linkTextLength(n))*10 >= bestLength*8 {
				inner = n
			}
			return inner == nil
		})
		if inner != nil {
			best = inner
		}
	}
	return best
}

// scoredContent finds the element whose paragraphs hold most of the text,
// in the manner of Readability.
func scoredContent(body *html.Node) *html.Node {
	scores := map[*html.Node]float64{}
	var order []*html.Node
	add := func(n *html.Node, score float64) {
		if n == nil || n.Type != html.ElementNode || !contains(body, n) {
			return
		}
		if _, ok := scores[n]; !ok {
			order = append(order, n)
		}
		scores[n] += score
	}
	walk(body, func(n *html.Node) bool {
		if n.Type != html.ElementNode || (n.DataAtom != atom.P && n.DataAtom != atom.Pre && n.DataAtom != atom.Td &&
			n.DataAtom != atom.Blockquote) {
			return true
		}
		text := clean(textContent(n))
		length := utf8.RuneCountInString(text)
		if length < 25 {
			return false
		}
		score := 1 + float64(strings.Count(text, ",")+strings.Count(text, "，")+strings.Count(text, "。")) + min(float64(length)/100, 3)
		add(n.Parent, score)
		if n.Parent != nil {
			add(n.Parent.Parent, score/2)
		}
		return false
	})
	var best *html.Node
	bestScore := 0.0
	for _, n := range order {
		score := scores[n]
		if unlikely.MatchString(attr(n, "class")+" "+attr(n, "id")) && !likely.MatchString(attr(n, "class")+" "+attr(n, "id")) {
			score *= 0.5
		}
		score *= 1 - linkDensity(n)
		if score > bestScore {
			best, bestScore = n, score
		}
	}
	if best == nil {
		return nil
	}
	// Climb while the parent holds clearly more paragraph text, such as
	// sibling sections that each scored on their own.
	for best != body && best.Parent != nil && best.Parent != body && best.Parent.Type == html.ElementNode &&
		paragraphText(best.Parent)*10 >= paragraphText(best)*13 {
		best = best.Parent
	}
	return best
}

// prune removes page furniture inside the chosen content.
func prune(root *html.Node) {
	var drop []*html.Node
	walk(root, func(n *html.Node) bool {
		if n == root || n.Type != html.ElementNode {
			return true
		}
		switch n.DataAtom {
		case atom.Nav, atom.Aside, atom.Footer:
			drop = append(drop, n)
			return false
		case atom.Header:
			if find(n, atom.H1) == nil && find(n, atom.H2) == nil {
				drop = append(drop, n)
				return false
			}
			return true
		case atom.Pre, atom.Figure, atom.Img, atom.Picture, atom.Code:
			return false
		}
		names := attr(n, "class") + " " + attr(n, "id") + " " + attr(n, "role")
		if unlikely.MatchString(names) && !likely.MatchString(names) {
			drop = append(drop, n)
			return false
		}
		if n.DataAtom == atom.Table {
			// Navigation boxes are tables of links.
			if linkDensity(n) > 0.7 {
				drop = append(drop, n)
			}
			return false
		}
		if (n.DataAtom == atom.Ul || n.DataAtom == atom.Ol || n.DataAtom == atom.Div || n.DataAtom == atom.Section) &&
			linkDensity(n) > 0.6 && textLength(n) < 400 && find(n, atom.P) == nil {
			drop = append(drop, n)
			return false
		}
		return true
	})
	for _, n := range drop {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	}
	trimTrailingLinks(root)
}

// trimTrailingLinks removes "next article" and tag lists that end a page.
func trimTrailingLinks(n *html.Node) {
	for child := n.LastChild; child != nil; {
		previous := child.PrevSibling
		switch {
		case child.Type == html.TextNode && strings.TrimSpace(child.Data) == "":
		case child.Type == html.ElementNode && textLength(child) == 0 && find(child, atom.Img) == nil &&
			child.DataAtom != atom.Img && child.DataAtom != atom.Hr:
			n.RemoveChild(child)
		case child.Type == html.ElementNode && child.DataAtom != atom.Pre && child.DataAtom != atom.Table &&
			linkDensity(child) > 0.6 && textLength(child) < 300:
			n.RemoveChild(child)
		case child.Type == html.ElementNode && (child.DataAtom == atom.Div || child.DataAtom == atom.Section ||
			child.DataAtom == atom.Article || child.DataAtom == atom.Main):
			trimTrailingLinks(child)
			return
		default:
			return
		}
		child = previous
	}
}

// RemoveTitleHeading removes the heading that repeats the page title, so
// the title is written once, along with site-name headings made only of a
// link that come before it.
func RemoveTitleHeading(content *html.Node, title string) {
	key := comparable(title)
	if key == "" {
		return
	}
	var headings []*html.Node
	done := false
	walk(content, func(n *html.Node) bool {
		if done || n.Type != html.ElementNode {
			return !done
		}
		switch n.DataAtom {
		case atom.H1, atom.H2, atom.H3:
			headings = append(headings, n)
			if comparable(textContent(n)) == key {
				done = true
			}
			return false
		case atom.P, atom.Pre, atom.Ul, atom.Ol, atom.Table, atom.Blockquote:
			if textLength(n) > 0 && linkDensity(n) < 0.5 {
				done = true
			}
			return false
		}
		return true
	})
	if len(headings) == 0 || comparable(textContent(headings[len(headings)-1])) != key {
		return
	}
	for index, heading := range headings {
		last := index == len(headings)-1
		if (last || linkDensity(heading) > 0.9) && heading.Parent != nil {
			heading.Parent.RemoveChild(heading)
		}
	}
}

// HeadingRange returns the smallest and largest heading levels in content,
// or 0, 0 when it has none.
func HeadingRange(content *html.Node) (int, int) {
	lowest, highest := 0, 0
	walk(content, func(n *html.Node) bool {
		if n.Type == html.ElementNode && len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
			level := int(n.Data[1] - '0')
			if lowest == 0 || level < lowest {
				lowest = level
			}
			highest = max(highest, level)
		}
		return true
	})
	return lowest, highest
}

// HeadingIDs returns the IDs of the headings in content that Markdown can keep.
func HeadingIDs(content *html.Node) map[string]bool {
	ids := map[string]bool{}
	walk(content, func(n *html.Node) bool {
		if n.Type == html.ElementNode && len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
			// Only an ID that Markdown can write as {#id} can be linked to.
			if id := attr(n, "id"); validAttributeID(id) {
				ids[id] = true
			}
		}
		return true
	})
	return ids
}

// FirstHeading returns the text of the first heading in content.
func FirstHeading(content *html.Node) string {
	var text string
	walk(content, func(n *html.Node) bool {
		if text != "" {
			return false
		}
		if n.Type == html.ElementNode && len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
			text = clean(textContent(n))
			return false
		}
		return true
	})
	return text
}

func contains(root, n *html.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == root {
			return true
		}
	}
	return false
}

// paragraphText counts the text in paragraphs long enough to be prose.
func paragraphText(n *html.Node) int {
	total := 0
	walk(n, func(child *html.Node) bool {
		if child.Type == html.ElementNode && (child.DataAtom == atom.P || child.DataAtom == atom.Pre) {
			if length := textLength(child); length >= 25 {
				total += length - linkTextLength(child)
			}
			return false
		}
		return true
	})
	return total
}

// comparable ignores case and spacing, which PDF text and page titles do not
// reproduce reliably ("第一章 走进" and "第一章走进" name the same heading).
func comparable(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), ""))
}

func clean(text string) string { return strings.Join(strings.Fields(text), " ") }

func textLength(n *html.Node) int { return utf8.RuneCountInString(clean(textContent(n))) }

func linkTextLength(n *html.Node) int {
	total := 0
	walk(n, func(child *html.Node) bool {
		if child.Type == html.ElementNode && child.DataAtom == atom.A {
			total += textLength(child)
			return false
		}
		return true
	})
	return total
}

func linkDensity(n *html.Node) float64 {
	length := textLength(n)
	if length == 0 {
		return 0
	}
	return float64(linkTextLength(n)) / float64(length)
}

func find(root *html.Node, element atom.Atom) *html.Node {
	var found *html.Node
	walk(root, func(n *html.Node) bool {
		if found != nil {
			return false
		}
		if n != root && n.Type == html.ElementNode && n.DataAtom == element {
			found = n
			return false
		}
		return true
	})
	return found
}

// walk visits n and its descendants in document order. visit returns false
// to skip the children of a node.
func walk(n *html.Node, visit func(*html.Node) bool) {
	if !visit(n) {
		return
	}
	for child := n.FirstChild; child != nil; {
		next := child.NextSibling
		walk(child, visit)
		child = next
	}
}
