// anchor_namespace.go makes element ids unique across a whole book.
//
// Heading ids are minted per document, so they are only unique within one
// chapter. That is fine for the multi-page site, where each chapter is its own
// page, but the standalone HTML concatenates every chapter into one document:
// the ids collide, the browser resolves each "#examples" link to whichever
// chapter happens to come first, and the resulting page is invalid HTML.
//
// mdPress's own manual produced 195 duplicated ids, "notes" appearing twelve
// times — so eleven of every twelve sidebar links under that name went to the
// wrong chapter.
package renderer

import (
	"fmt"
	stdhtml "html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/toc"
	"github.com/yeasy/mdpress/pkg/utils"
)

// tagNamePattern matches the name at the start of a tag. Text the Markdown renderer emitted as
// content, code samples included, has its "<" escaped, so it never matches:
// ids and links are only ever rewritten in real markup.
var tagNamePattern = regexp.MustCompile(`<[a-zA-Z][a-zA-Z0-9:-]*\b`)

// idAttrPattern matches an element's id attribute inside one tag. The leading
// whitespace keeps it from matching data-id or aria-describedby.
var idAttrPattern = regexp.MustCompile(`(?i)\sid\s*=\s*(?:"([^"]+)"|'([^']+)')`)

// inPageHrefPattern matches a same-document link inside one tag, in either
// quote style, including SVG's xlink:href.
var inPageHrefPattern = regexp.MustCompile(`(?i)(href=")#([^"]+)(")|(href=')#([^']+)(')`)

// urlRefPattern matches an SVG paint or filter reference such as
// fill="url(#gradient)", which names an id just like an href does.
var urlRefPattern = regexp.MustCompile(`(url\(#)([^)\s"']+)(\))`)

// targetAttrPattern matches the marker linkrewrite.ModeSingle puts on a
// cross-chapter link: the chapter the link points into, and optionally the
// fragment inside it.
var targetAttrPattern = regexp.MustCompile(`\s` + linkrewrite.SingleTargetAttr + `="([^"]*)"`)

// documentAnchor is one destination the assembled document offers: either a
// chapter's own <div id> or a heading inside it. They are recorded in document
// order because a table of contents that was generated from the pre-namespacing
// ids can only be remapped by walking the two lists in step.
type documentAnchor struct {
	original string // the id the TOC generator was handed
	unique   string // the id the assembled document actually carries
	level    int    // heading level, so the TOC's depth filter can be replayed
}

// anchorNamespacer rewrites element ids and same-document links so that every
// anchor in the assembled document is unique.
type anchorNamespacer struct {
	printPDF bool
	// used tracks every id handed out across the whole book.
	used map[string]bool
	// anchors records every heading destination in document order, for RemapTOC.
	anchors []documentAnchor
	// chapters maps each chapter id to its own original→unique id mapping,
	// keyed by the decoded id, so a link that names the chapter it points
	// into can be resolved once every chapter has been namespaced.
	chapters map[string]map[string]string
}

func newAnchorNamespacer() *anchorNamespacer {
	return &anchorNamespacer{used: map[string]bool{}, chapters: map[string]map[string]string{}}
}

// Reserve claims an id used by the document template.
func (a *anchorNamespacer) Reserve(id string) {
	if id != "" {
		a.used[id] = true
	}
}

// ReserveChapter keeps links to a removed title heading pointing at the
// chapter itself. The empty fragment represents a link to the file alone.
func (a *anchorNamespacer) ReserveChapter(id, titleAnchor string) string {
	if id == "" {
		return ""
	}
	dest := a.claim("chapter", id, true)
	refs := make(map[string]string)
	if dest != id {
		refs[""] = dest
	}
	if titleAnchor != "" && titleAnchor != dest {
		refs[anchorKey(titleAnchor)] = dest
	}
	a.chapters[id] = refs
	return dest
}

// MarkChapter records the chapter's own anchor — the id on its <div>, which is
// what a table of contents links a chapter title to — at the position the
// chapter occupies in the document. Call it immediately before Rewrite for the
// same chapter.
func (a *anchorNamespacer) MarkChapter(id string) {
	if id == "" {
		return
	}
	a.anchors = append(a.anchors, documentAnchor{original: id, unique: a.chapterDest(id), level: 1})
}

func (a *anchorNamespacer) chapterDest(id string) string {
	if dest := a.chapters[id][""]; dest != "" {
		return dest
	}
	return id
}

// Rewrite returns chapter HTML whose ids are unique document-wide, along with
// the mapping from the chapter's original ids to the new ones so the sidebar
// and page TOC can be rewritten to match.
//
// Every id is namespaced, not only headings': footnotes are the common case —
// two chapters that both use [^1] each mint id="fn:1" and id="fnref:1", and
// every footnote link in the book then jumps to the first chapter's note.
//
// Ids that are already unique keep their original spelling, so the common case
// produces the same anchors as before and existing external links still work.
//
// Links that linkrewrite marked as pointing into a named chapter are left for
// ResolveLinks, which must run after every chapter has been through Rewrite.
func (a *anchorNamespacer) Rewrite(chapterID, html string) (string, map[string]string) {
	mapping := map[string]string{}
	decoded := a.chapters[chapterID]
	if decoded == nil {
		decoded = make(map[string]string)
	}

	rewritten := replaceTags(html, "=", func(tag, name string) string {
		m := idAttrPattern.FindStringSubmatchIndex(tag)
		if m == nil {
			return tag
		}
		start, end := m[2], m[3]
		if start < 0 {
			start, end = m[4], m[5]
		}
		original := tag[start:end]
		unique, ok := mapping[original]
		if !ok {
			level := headingLevel(name)
			unique = a.claim(chapterID, original, level > 0)
			mapping[original] = unique
			decoded[anchorKey(original)] = stdhtml.UnescapeString(unique)
			if level > 0 {
				a.anchors = append(a.anchors, documentAnchor{original: original, unique: unique, level: level})
			}
		}
		if unique == original {
			return tag
		}
		return tag[:start] + unique + tag[end:]
	})
	a.chapters[chapterID] = decoded

	// Links inside the chapter must follow its own ids, footnote references
	// and SVG paint servers included.
	if len(decoded) == 0 {
		return rewritten, mapping
	}
	rewritten = replaceTags(rewritten, "#", func(tag, _ string) string {
		if strings.Contains(tag, linkrewrite.SingleTargetAttr) && targetAttrPattern.MatchString(tag) {
			return tag
		}
		return remapTagRefs(tag, decoded)
	})

	return rewritten, mapping
}

// ResolveLinks points every cross-chapter link in html at the id its target
// chapter's element actually carries, and drops the marker linkrewrite left
// on it. A link to "part2/README.md#overview" means part two's Overview, not
// whichever chapter's Overview kept the bare id.
//
// A link that names only a chapter goes to that chapter's own anchor, even if
// the chapter containing the link has a heading with the same slug.
//
// Call it once every chapter has been through Rewrite: a link may point
// forward into a chapter that has not been namespaced yet.
func (a *anchorNamespacer) ResolveLinks(html string) string {
	return replaceTags(html, linkrewrite.SingleTargetAttr, func(tag, _ string) string {
		m := targetAttrPattern.FindStringSubmatchIndex(tag)
		if m == nil {
			return tag
		}
		target := stdhtml.UnescapeString(tag[m[2]:m[3]])
		tag = tag[:m[0]] + tag[m[1]:]
		chapter, fragment, hasFragment := strings.Cut(target, "#")
		dest := chapter
		if hasFragment {
			dest = fragment
		}
		if unique, ok := a.chapters[chapter][anchorKey(fragment)]; ok {
			dest = unique
		}
		h := inPageHrefPattern.FindStringSubmatchIndex(tag)
		if h == nil {
			return tag
		}
		start, end := h[4], h[5]
		if start < 0 {
			start, end = h[10], h[11]
		}
		return tag[:start] + stdhtml.EscapeString(dest) + tag[end:]
	})
}

// remapTagRefs rewrites the same-document references inside one tag through
// the chapter's decoded id mapping.
func remapTagRefs(tag string, decoded map[string]string) string {
	if strings.Contains(tag, `"#`) || strings.Contains(tag, `'#`) {
		tag = inPageHrefPattern.ReplaceAllStringFunc(tag, func(attr string) string {
			quote := attr[len(attr)-1:]
			prefix, _, _ := strings.Cut(attr, "#")
			ref := attr[len(prefix)+1 : len(attr)-1]
			if unique, ok := decoded[anchorKey(ref)]; ok {
				return prefix + "#" + stdhtml.EscapeString(unique) + quote
			}
			return attr
		})
	}
	if !strings.Contains(tag, "url(#") {
		return tag
	}
	return urlRefPattern.ReplaceAllStringFunc(tag, func(ref string) string {
		id := ref[len("url(#") : len(ref)-1]
		if unique, ok := decoded[anchorKey(id)]; ok {
			return "url(#" + stdhtml.EscapeString(unique) + ")"
		}
		return ref
	})
}

// replaceTags visits only start tags containing the attribute marker for
// this pass. Stream the tag boundaries so a chapter with thousands of tags
// needs no match list or regex scans over long values such as data URIs.
func replaceTags(html, marker string, fn func(tag, name string) string) string {
	if !strings.Contains(html, marker) {
		return html
	}
	var out strings.Builder
	last := 0
	pos := 0
	// As in the original <name...> pattern, the first valid name starts
	// a tag and the next '>' ends it. Check the marker before matching.
	for part := range strings.SplitAfterSeq(html, ">") {
		pos += len(part)
		if !strings.HasSuffix(part, ">") || !strings.Contains(part, marker) {
			continue
		}
		name := tagNamePattern.FindStringIndex(part)
		if name == nil {
			continue
		}
		start := pos - len(part) + name[0]
		tag := html[start:pos]
		replaced := fn(tag, part[name[0]+1:name[1]])
		if replaced == tag {
			continue
		}
		if last == 0 {
			out.Grow(len(html))
		}
		out.WriteString(html[last:start])
		out.WriteString(replaced)
		last = pos
	}
	if last == 0 {
		return html
	}
	out.WriteString(html[last:])
	return out.String()
}

// headingLevel returns 1–6 for h1–h6 and 0 for any other element.
func headingLevel(name string) int {
	if len(name) != 2 || (name[0] != 'h' && name[0] != 'H') {
		return 0
	}
	level, err := strconv.Atoi(name[1:])
	if err != nil || level < 1 || level > 6 {
		return 0
	}
	return level
}

// anchorKey normalizes an id or fragment for comparison: attribute values are
// entity-escaped, and goldmark percent-encodes link destinations, so a CJK
// heading's id and a link to it otherwise never compare equal.
func anchorKey(s string) string {
	s = stdhtml.UnescapeString(s)
	if decoded, err := url.PathUnescape(s); err == nil {
		return decoded
	}
	return s
}

// tocEntryPattern matches one rendered table-of-contents entry: the link and
// everything up to its closing tag, which is where the page-number slot sits.
// Entries never nest inside each other — children live in a <ul> that follows
// the </a> — so the non-greedy body cannot swallow a sibling.
var tocEntryPattern = regexp.MustCompile(`(?s)(<a href="#)([^"]*)(">.*?</a>)`)

// tocPageSlotIDPattern matches the anchor id the page-number slot is keyed by.
// It repeats the link target, so it has to be remapped with it or the printed
// page number would still be looked up under the colliding id.
var tocPageSlotIDPattern = regexp.MustCompile(`(\s` + regexp.QuoteMeta(toc.PageSlotAttr) + `=")([^"]*)(")`)

var tocSourcePattern = regexp.MustCompile(`\s(` + toc.ChapterTargetAttr + `|` + toc.SubheadingTargetAttr + `)="([^"]*)"`)

// RemapTOC rewrites a table of contents that was generated from the per-chapter
// heading ids so it points at the ids the assembled document now carries.
//
// Without it the printed TOC lies: two chapters that both contain "## Overview"
// produce one "#overview" destination, so the second entry prints the first
// chapter's page number and links there too — while the PDF bookmarks, which
// Chrome derives from the headings themselves, show the right page. The
// document contradicts itself and nothing in the build output says so.
//
// The generated TOC identifies each subheading's source chapter explicitly.
// For a TOC without those markers, replay the old document-order depth filter.
// An entry that cannot be matched is left untouched.
func (a *anchorNamespacer) RemapTOC(tocHTML string, maxDepth int) string {
	if tocHTML == "" || len(a.anchors) == 0 {
		return tocHTML
	}

	candidates := a.anchors
	if maxDepth > 0 && maxDepth < 6 {
		filtered := make([]documentAnchor, 0, len(candidates))
		for _, anchor := range candidates {
			if anchor.level <= maxDepth {
				filtered = append(filtered, anchor)
			}
		}
		candidates = filtered
	}

	cursor := 0
	return tocEntryPattern.ReplaceAllStringFunc(tocHTML, func(entry string) string {
		parts := tocEntryPattern.FindStringSubmatch(entry)
		if len(parts) != 4 {
			return entry
		}
		original := parts[2]
		unique := original
		if source := tocSourcePattern.FindStringSubmatch(parts[3]); len(source) == 3 {
			if source[1] == toc.ChapterTargetAttr {
				unique = stdhtml.EscapeString(a.chapterDest(stdhtml.UnescapeString(original)))
			} else {
				if renamed, ok := a.chapters[stdhtml.UnescapeString(source[2])][anchorKey(original)]; ok {
					unique = stdhtml.EscapeString(renamed)
				}
			}
		} else {
			for i := cursor; i < len(candidates); i++ {
				if candidates[i].original == original {
					unique = candidates[i].unique
					cursor = i + 1
					break
				}
			}
		}
		if unique == original {
			return entry
		}
		body := tocPageSlotIDPattern.ReplaceAllStringFunc(parts[3], func(slot string) string {
			slotParts := tocPageSlotIDPattern.FindStringSubmatch(slot)
			if len(slotParts) != 4 {
				return slot
			}
			return slotParts[1] + unique + slotParts[3]
		})
		return parts[1] + unique + body
	})
}

// claim returns an unused id for original, preferring the original spelling and
// falling back to a chapter-qualified form.
func (a *anchorNamespacer) claim(chapterID, original string, heading bool) string {
	// Chrome percent-encodes destination names. A short CJK heading can
	// exceed the 127-byte name limit in PDF readers after encoding.
	if heading && a.printPDF && (len(url.PathEscape(original)) > 127 ||
		(a.used[original] && len(url.PathEscape(chapterID+"--"+original)) > 127)) {
		original = "dest-" + utils.StableHash(chapterID, original)[:16]
		chapterID = ""
	}
	if !a.used[original] {
		a.used[original] = true
		return original
	}
	if chapterID != "" {
		qualified := chapterID + "--" + original
		if !a.used[qualified] {
			a.used[qualified] = true
			return qualified
		}
		for n := 2; ; n++ {
			candidate := fmt.Sprintf("%s-%d", qualified, n)
			if !a.used[candidate] {
				a.used[candidate] = true
				return candidate
			}
		}
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d", original, n)
		if !a.used[candidate] {
			a.used[candidate] = true
			return candidate
		}
	}
}

// remapHeadings rewrites a navigation tree's ids through mapping, so sidebar
// and TOC entries point at the ids the content actually carries.
func remapHeadings(headings []NavHeading, mapping map[string]string) []NavHeading {
	if len(headings) == 0 {
		return headings
	}
	out := make([]NavHeading, len(headings))
	for i, h := range headings {
		out[i] = h
		if mapped, ok := mapping[h.ID]; ok {
			out[i].ID = mapped
		}
		out[i].Children = remapHeadings(h.Children, mapping)
	}
	return out
}
