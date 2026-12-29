// markdown_links.go finds the links between chapters and the anchors they point
// at. The build warns about unresolved links; validate also checks anchors.
package build

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/pkg/utils"
)

type UnresolvedMarkdownLink struct {
	Source string
	Target string
	Line   int `json:"-"` // Used by preview; keep the doctor JSON format stable.
}

// DeadAnchorLink is a link whose file resolves but whose #fragment does not
// match any id the target page will actually publish.
type DeadAnchorLink struct {
	Source string // chapter the link was written in
	Link   string // the link exactly as written, e.g. "guide.md#setup" or "#setup"
	Target string // chapter the fragment was looked up in
	Line   int
	// Suggestions are the target's closest anchors, for a one-click fix.
	Suggestions []string `json:"-"`
}

// FindUnresolvedMarkdownLinks reports only the link-target half of the check.
// Callers that have not parsed the chapters' headings (build, doctor) cannot
// judge anchors, so passing no anchor map suppresses that half entirely.
//
// sources, when given, maps a normalized chapter path to the chapter's text as
// readChapterSource returns it; those chapters are not read again. The build
// pipeline passes what it has just parsed.
func FindUnresolvedMarkdownLinks(cfg *config.BookConfig, sources map[string][]byte) ([]UnresolvedMarkdownLink, error) {
	unresolved, _, err := findMarkdownLinkIssuesIn(cfg, nil, sources)
	return unresolved, err
}

// FindMarkdownLinkIssues checks every intra-book link in the chapter files:
// the path must name a chapter in the build graph, and a #fragment must match
// an id that chapter's page will carry.
//
// anchorsByChapter maps a normalized chapter path to the heading ids the
// renderer generates for it. Chapters missing from the map (because content
// validation could not parse them) are skipped rather than reported, so one
// unreadable file cannot manufacture a wall of dead-anchor warnings.
func FindMarkdownLinkIssues(cfg *config.BookConfig, anchorsByChapter map[string]map[string]struct{}) ([]UnresolvedMarkdownLink, []DeadAnchorLink, error) {
	return findMarkdownLinkIssuesIn(cfg, anchorsByChapter, nil)
}

// findMarkdownLinkIssuesIn is FindMarkdownLinkIssues with chapter text that
// has already been read (see FindUnresolvedMarkdownLinks).
func findMarkdownLinkIssuesIn(cfg *config.BookConfig, anchorsByChapter map[string]map[string]struct{}, sources map[string][]byte) ([]UnresolvedMarkdownLink, []DeadAnchorLink, error) {
	flatChapters := config.FlattenChapters(cfg.Chapters)
	if len(flatChapters) == 0 {
		return nil, nil, nil
	}

	// Scan each distinct chapter once: a file listed twice must not be read,
	// or reported on, twice.
	scans := make(map[string]markdownRefs, len(flatChapters))
	var order []config.ChapterDef
	for _, ch := range flatChapters {
		key := linkrewrite.NormalizePath(ch.File)
		if _, listed := scans[key]; !listed {
			scans[key] = markdownRefs{}
			order = append(order, ch)
		}
	}
	parser := NewChapterParser(cfg, nil, nil)
	found, errs := make([]markdownRefs, len(order)), make([]error, len(order))
	utils.ForEach(len(order), func(i int) {
		if source, ok := sources[linkrewrite.NormalizePath(order[i].File)]; ok {
			found[i] = parser.markdownRefsIn(source)
			return
		}
		found[i], errs[i] = parser.scanMarkdownRefs(cfg.ResolvePath(order[i].File))
	})
	for i, ch := range order {
		if errs[i] != nil {
			return nil, nil, fmt.Errorf("failed to extract markdown links from %s: %w", ch.File, errs[i])
		}
		scans[linkrewrite.NormalizePath(ch.File)] = found[i]
	}

	// An anchor can also come from raw HTML the author wrote by hand
	// (<a id="x">, <h2 id="x">), which the heading scan knows nothing about.
	anchors := make(map[string]map[string]struct{}, len(scans))
	for key, refs := range scans {
		set := make(map[string]struct{}, len(anchorsByChapter[key])+len(refs.AnchorIDs))
		for id := range anchorsByChapter[key] {
			set[id] = struct{}{}
		}
		for _, id := range refs.AnchorIDs {
			set[id] = struct{}{}
		}
		anchors[key] = set
	}

	var unresolved []UnresolvedMarkdownLink
	var dead []DeadAnchorLink
	for _, ch := range order {
		key := linkrewrite.NormalizePath(ch.File)
		currentDir := filepath.Dir(key)
		for _, link := range scans[key].Links {
			targetPath := key
			if link.Target != "" {
				targetPath = linkrewrite.NormalizePath(filepath.Join(currentDir, link.Target))
				if _, ok := scans[targetPath]; !ok {
					unresolved = append(unresolved, UnresolvedMarkdownLink{
						Source: ch.File,
						Target: link.Target,
						Line:   link.Line,
					})
					continue
				}
			}
			if link.Fragment == "" {
				continue
			}
			// Only chapters whose headings were collected can be judged.
			if _, known := anchorsByChapter[targetPath]; !known {
				continue
			}
			if _, ok := anchors[targetPath][link.Fragment]; ok {
				continue
			}
			dead = append(dead, DeadAnchorLink{
				Source:      ch.File,
				Link:        link.Raw,
				Target:      targetPath,
				Line:        link.Line,
				Suggestions: closestAnchors(link.Fragment, anchors[targetPath]),
			})
		}
	}

	return unresolved, dead, nil
}

// closestAnchors returns the anchors nearest to a fragment that names none,
// such as a heading id with a typo or one renamed by a word. Short ids allow
// fewer edits, so "#a" is never "fixed" into "#b".
func closestAnchors(fragment string, anchors map[string]struct{}) []string {
	ids := make([]string, 0, len(anchors))
	for id := range anchors {
		ids = append(ids, id)
	}
	return config.ClosestStrings(fragment, ids, min(3, max(1, utf8.RuneCountInString(fragment)/3)), 3)
}

// markdownLinkRef is one link that points inside the book.
type markdownLinkRef struct {
	// Target is the chapter path as written, or "" when the link is a
	// same-page anchor such as [see](#setup).
	Target string
	// Fragment is the anchor id without the leading "#", or "" when absent.
	Fragment string
	// Raw is the link as it appears in the source, for diagnostics.
	Raw  string
	Line int
}

// markdownRefs is everything one pass over a chapter file collects: the links
// it makes and the anchors it defines.
type markdownRefs struct {
	Links []markdownLinkRef
	// AnchorIDs are ids declared in raw HTML (id=/name= attributes). Heading
	// ids are generated by the renderer and come from the parser instead.
	AnchorIDs []string
}

// scanMarkdownRefs reads a chapter file once and collects its intra-book links
// and its hand-written HTML anchors, skipping fenced code and inline code so
// examples in a book about Markdown are not mistaken for real references.
func (p *ChapterParser) scanMarkdownRefs(filePath string) (markdownRefs, error) {
	source, _, err := readChapterSource(p.cfg, filePath)
	if err != nil {
		return markdownRefs{}, fmt.Errorf("failed to read markdown link file: %w", err)
	}
	return p.markdownRefsIn(source), nil
}

// markdownRefsIn collects the intra-book links and hand-written HTML anchors
// of chapter text as readChapterSource returns it.
func (p *ChapterParser) markdownRefsIn(source []byte) markdownRefs {
	links, anchors := p.parser.SourceReferences(source)
	answer := markdown.IsAssistantNote(source)
	refs := markdownRefs{AnchorIDs: anchors}
	for _, link := range links {
		if ref, ok := parseMarkdownLinkRef(link.Destination); ok {
			if ref.Target != "" && answer {
				continue
			}
			ref.Line = link.Line
			refs.Links = append(refs.Links, ref)
		}
	}
	slices.SortStableFunc(refs.Links, func(a, b markdownLinkRef) int { return a.Line - b.Line })
	return refs
}

// parseMarkdownLinkRef splits a link destination into the chapter path and the
// anchor it points at, and reports whether the link is one mdpress can check.
// Links that leave the book — remote URLs, mailto:, absolute paths, non-.md
// files — are not.
func parseMarkdownLinkRef(raw string) (markdownLinkRef, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return markdownLinkRef{}, false
	}

	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"http://", "https://", "mailto:", "tel:", "javascript:", "data:"} {
		if strings.HasPrefix(lower, prefix) {
			return markdownLinkRef{}, false
		}
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "//") {
		return markdownLinkRef{}, false
	}

	target, fragment, _ := strings.Cut(trimmed, "#")
	// A fragment travels through the URL, so "#foo%20bar" and "#foo bar" name
	// the same anchor.
	if decoded, err := url.PathUnescape(fragment); err == nil {
		fragment = decoded
	}

	if target == "" {
		// A bare "#fragment" points at the current page; "#" alone (a
		// placeholder link) points nowhere and is not worth reporting.
		if fragment == "" {
			return markdownLinkRef{}, false
		}
		return markdownLinkRef{Fragment: fragment, Raw: trimmed}, true
	}
	target, _, _ = strings.Cut(target, "?")
	if decoded, err := url.PathUnescape(target); err == nil {
		target = decoded
	}
	ext := strings.ToLower(filepath.Ext(target))
	if ext != ".md" && ext != ".markdown" {
		return markdownLinkRef{}, false
	}
	return markdownLinkRef{Target: target, Fragment: fragment, Raw: trimmed}, true
}
