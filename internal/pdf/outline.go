package pdf

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// OutlineItem is one bookmark: a heading's text and level, and where it
// landed — a 1-based page number and a point on that page, in PDF units.
type OutlineItem struct {
	Title string
	Level int
	Page  int
	X, Y  float64
}

// outlineNode is an OutlineItem placed in the bookmark tree.
type outlineNode struct {
	item     OutlineItem
	num      int
	parent   *outlineNode
	children []*outlineNode
}

// AddOutline gives a PDF that has no bookmarks the outline items describe,
// nested by heading level, as an incremental update. Chrome writes its own
// outline; this is for documents printed by WebKit, whose PDF writer drops
// one.
//
// Like the other rewrites here it understands only classic cross-reference
// tables, and returns the document unchanged with an error when it cannot
// confidently edit it.
func AddOutline(data []byte, items []OutlineItem) ([]byte, error) {
	if len(items) == 0 {
		return data, nil
	}
	offsets, trailer, startxref, ok := resolveXref(data)
	if !ok {
		return data, errors.New("pdf outline: cross-reference table is not readable")
	}
	if _, encrypted := dictRawValue(trailer, "Encrypt"); encrypted {
		return data, errors.New("pdf outline: encrypted documents are not modified")
	}
	rootNum, rootGen, ok := dictObjectRef(trailer, "Root")
	if !ok {
		return data, errors.New("pdf outline: trailer has no /Root reference")
	}
	size, ok := dictInt(trailer, "Size")
	if !ok {
		return data, errors.New("pdf outline: trailer has no /Size")
	}
	catalog, ok := indirectDictBody(data, offsets, rootNum, rootGen)
	if !ok {
		return data, errors.New("pdf outline: document catalog is not readable")
	}
	entries, ok := parsePDFDict(catalog)
	if !ok {
		return data, errors.New("pdf outline: document catalog is not a dictionary")
	}
	pages, err := orderedPageObjects(data, offsets, catalog)
	if err != nil {
		return data, err
	}

	// Build the tree: each heading nests under the nearest heading before it
	// of a smaller level.
	root := &outlineNode{num: size}
	next := size + 1
	open := []*outlineNode{root}
	for _, item := range items {
		if item.Page < 1 || item.Page > len(pages) || strings.TrimSpace(item.Title) == "" {
			continue
		}
		for len(open) > 1 && open[len(open)-1].item.Level >= item.Level {
			open = open[:len(open)-1]
		}
		parent := open[len(open)-1]
		node := &outlineNode{item: item, num: next, parent: parent}
		next++
		parent.children = append(parent.children, node)
		open = append(open, node)
	}
	if len(root.children) == 0 {
		return data, nil
	}

	out := make([]byte, len(data), len(data)+len(items)*160+1024)
	copy(out, data)
	if out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	written := map[int]int{}
	writeObject := func(num, gen int, body string) {
		written[num] = len(out)
		out = append(out, fmt.Sprintf("%d %d obj\n%s\nendobj\n", num, gen, body)...)
	}

	// The catalog again, now pointing at the outline.
	var newCatalog strings.Builder
	newCatalog.WriteString("<<")
	for _, entry := range entries {
		if entry.key != "Outlines" {
			fmt.Fprintf(&newCatalog, " /%s %s", entry.key, entry.value)
		}
	}
	fmt.Fprintf(&newCatalog, " /Outlines %d 0 R >>", root.num)
	writeObject(rootNum, rootGen, newCatalog.String())

	number := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	var write func(node *outlineNode)
	write = func(node *outlineNode) {
		var b strings.Builder
		b.WriteString("<<")
		if node == root {
			b.WriteString(" /Type /Outlines")
		} else {
			fmt.Fprintf(&b, " /Title %s /Parent %d 0 R", pdfTextString(node.item.Title), node.parent.num)
			siblings := node.parent.children
			for i, sibling := range siblings {
				if sibling != node {
					continue
				}
				if i > 0 {
					fmt.Fprintf(&b, " /Prev %d 0 R", siblings[i-1].num)
				}
				if i < len(siblings)-1 {
					fmt.Fprintf(&b, " /Next %d 0 R", siblings[i+1].num)
				}
			}
			fmt.Fprintf(&b, " /Dest [%d 0 R /XYZ %s %s null]", pages[node.item.Page-1], number(node.item.X), number(node.item.Y))
		}
		if len(node.children) > 0 {
			fmt.Fprintf(&b, " /First %d 0 R /Last %d 0 R", node.children[0].num, node.children[len(node.children)-1].num)
			// The top level shows; deeper levels start closed.
			if node == root {
				fmt.Fprintf(&b, " /Count %d", len(node.children))
			} else {
				fmt.Fprintf(&b, " /Count -%d", len(node.children))
			}
		}
		b.WriteString(" >>")
		writeObject(node.num, 0, b.String())
		for _, child := range node.children {
			write(child)
		}
	}
	write(root)

	xrefOffset := len(out)
	var update strings.Builder
	update.WriteString("xref\n")
	fmt.Fprintf(&update, "%d 1\n%010d %05d n \n", rootNum, written[rootNum], rootGen)
	fmt.Fprintf(&update, "%d %d\n", size, next-size)
	for num := size; num < next; num++ {
		fmt.Fprintf(&update, "%010d %05d n \n", written[num], 0)
	}
	fmt.Fprintf(&update, "trailer\n<< /Size %d /Root %d %d R", next, rootNum, rootGen)
	if info, found := dictRawValue(trailer, "Info"); found {
		update.WriteString(" /Info ")
		update.Write(info)
	}
	fmt.Fprintf(&update, " /Prev %d", startxref)
	if id, found := dictRawValue(trailer, "ID"); found {
		update.WriteString(" /ID ")
		update.Write(id)
	}
	update.WriteString(" >>\nstartxref\n")
	fmt.Fprintf(&update, "%d\n%%%%EOF\n", xrefOffset)
	return append(out, update.String()...), nil
}
