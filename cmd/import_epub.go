package cmd

import (
	"archive/zip"
	"context"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/yeasy/mdpress/internal/htmlmd"
)

// importEPUB converts each chapter of an EPUB into a Markdown file. With
// cover set, it also saves the cover image for book.yaml.
func importEPUB(ctx context.Context, source string, assets *importAssets, cover bool) (*importedBook, error) {
	input, _, members, err := openEPUBArchive(source)
	if err != nil {
		return nil, fmt.Errorf("could not open %s: %w", source, err)
	}
	defer input.Close()
	described, err := describeDesktopEPUB(members)
	if err != nil {
		return nil, fmt.Errorf("could not read %s: %w", source, err)
	}

	type chapter struct {
		path, title, file string
		part              string
		depth             int
		body              *html.Node
		targeted          map[string]bool
		headings          map[string]bool
	}
	// Untitled rows at the top of the table of contents are parts, which
	// SUMMARY.md writes as "## Part" headings.
	depths := map[string]int{}
	parts := map[string]string{}
	part, partDepth := "", -1
	for _, row := range described.Contents {
		if row.Path == "" {
			if row.Depth == 0 {
				part, partDepth = strings.TrimSpace(row.Title), 0
			}
			continue
		}
		if row.Depth <= partDepth {
			part, partDepth = "", -1
		}
		if _, seen := depths[row.Path]; !seen {
			depths[row.Path] = row.Depth - (partDepth + 1)
			parts[row.Path] = part
		}
	}
	var chapters []*chapter
	byPath := map[string]*chapter{}
	for _, entry := range described.Chapters {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := readEPUBMember(members[entry.Path], maxEPUBFile)
		if err != nil {
			return nil, fmt.Errorf("could not read chapter %s: %w", entry.Path, err)
		}
		doc, err := html.Parse(htmlText(data, "application/xhtml+xml"))
		if err != nil {
			return nil, fmt.Errorf("could not read chapter %s: %w", entry.Path, err)
		}
		body := epubBody(doc)
		// book.yaml uses the cover image instead of the EPUB's cover page.
		if len(chapters) == 0 && isEPUBCoverPage(body, entry.Path, described.Cover) {
			continue
		}
		c := &chapter{path: entry.Path, title: strings.TrimSpace(entry.Title), depth: max(0, depths[entry.Path]),
			part: parts[entry.Path], body: body,
			targeted: map[string]bool{}, headings: htmlmd.HeadingIDs(body)}
		if c.title == "" {
			c.title = htmlmd.FirstHeading(body)
		}
		chapters = append(chapters, c)
		byPath[entry.Path] = c
	}
	if len(chapters) == 0 {
		return nil, fmt.Errorf("%s has no chapters with text", source)
	}
	width := max(2, len(strconv.Itoa(len(chapters))))
	for index, c := range chapters {
		name := slugify(c.title, 48)
		if name == "" {
			name = "chapter"
		}
		c.file = fmt.Sprintf("%0*d-%s.md", width, index+1, name)
		if c.title == "" {
			c.title = "Chapter " + strconv.Itoa(index+1)
		}
	}
	for _, c := range chapters {
		for _, href := range htmlmdLinks(c.body) {
			target, fragment := resolveEPUBReference(c.path, href)
			if fragment == "" {
				continue
			}
			if target == "" {
				target = c.path
			}
			if other := byPath[target]; other != nil && other.headings[fragment] {
				other.targeted[fragment] = true
			}
		}
	}

	book := &importedBook{title: described.Title, author: described.Author, language: described.Language}
	if cover && described.Cover != "" {
		book.cover = assets.addNow("epub:"+source+"\x00"+described.Cover, "", epubImage(members, described, described.Cover))
	}
	for _, c := range chapters {
		lowest, _ := htmlmd.HeadingRange(c.body)
		shift := 0
		if lowest > 1 {
			shift = 1 - lowest
		}
		markdown := htmlmd.Convert(c.body, htmlmd.Options{
			HeadingIDs:   c.targeted,
			HeadingShift: shift,
			Link: func(href string) string {
				if parsed := strings.ToLower(href); strings.HasPrefix(parsed, "http://") || strings.HasPrefix(parsed, "https://") ||
					strings.HasPrefix(parsed, "mailto:") {
					return href
				}
				target, fragment := resolveEPUBReference(c.path, href)
				other := byPath[target]
				if other == nil {
					return ""
				}
				// Only headings keep their IDs in Markdown.
				if !other.headings[fragment] {
					fragment = ""
				}
				if other == c {
					if fragment == "" {
						return ""
					}
					return "#" + fragment
				}
				if fragment != "" {
					return other.file + "#" + fragment
				}
				return other.file
			},
			Image: func(src string) string {
				target, _ := resolveEPUBReference(c.path, src)
				member := members[target]
				if member == nil {
					return ""
				}
				return assets.addNow("epub:"+source+"\x00"+target, "", epubImage(members, described, target))
			},
		})
		markdown = strings.TrimSpace(markdown)
		if lowest == 0 {
			markdown = "# " + escapeHeading(c.title) + "\n\n" + markdown
		}
		book.chapters = append(book.chapters, importedChapter{title: c.title, part: c.part, depth: c.depth, file: c.file,
			markdown: markdown + "\n"})
	}
	return book, nil
}

// A cover can be wrapped in a section or be just the declared cover image.
// Follow only sole children so a cover illustration alongside prose cannot
// cause the entire chapter to be discarded.
func isEPUBCoverPage(body *html.Node, page, cover string) bool {
	if cover == "" {
		return false
	}
	for n := body; n != nil; {
		if containsEPUBToken(epubAttribute(n, "epub:type"), "cover") || containsEPUBToken(epubAttribute(n, "role"), "doc-cover") {
			return true
		}
		if n.Data == "img" || n.Data == "image" {
			src := epubAttribute(n, "src")
			if n.Data == "image" {
				src = epubAttribute(n, "href")
			}
			target, _ := resolveEPUBReference(page, src)
			return target == cover
		}
		var only *html.Node
		for child := range n.ChildNodes() {
			switch child.Type {
			case html.TextNode:
				if strings.TrimSpace(child.Data) != "" {
					return false
				}
			case html.ElementNode:
				if only != nil {
					return false
				}
				only = child
			}
		}
		n = only
	}
	return false
}

// epubImage reads an image from the archive. It is passed to addNow, as
// images load after every chapter is converted, when the archive has closed.
func epubImage(members map[string]*zip.File, book *desktopEPUB, name string) func() ([]byte, string, error) {
	return func() ([]byte, string, error) {
		data, err := readEPUBMember(members[name], maxImportImage)
		return data, book.Resources[name], err
	}
}

func epubBody(doc *html.Node) *html.Node {
	var body *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if body != nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "body" {
			body = n
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	if body == nil {
		return doc
	}
	return body
}
