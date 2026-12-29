package output

import (
	"fmt"
	"html/template"
	"path"
	"strings"

	"github.com/yeasy/mdpress/internal/i18n"
)

// buildSidebar renders the sidebar navigation HTML.
func (g *SiteGenerator) buildSidebar(chapters []SiteChapter, activeFile string) string {
	return g.sidebarHTML(chapters, activeFile, false)
}

// sidebarHTML renders the menu of the page activeFile. A branch menu leaves
// out the entries of the groups that do not lead to that page.
func (g *SiteGenerator) sidebarHTML(chapters []SiteChapter, activeFile string, branch bool) string {
	if g.ReadingPreview && g.NativeSidebar {
		return ""
	}
	var b strings.Builder
	if !g.readingShare {
		chapters = sidebarChapters(chapters, g.Meta.Title)
	}
	g.renderSidebarItems(&b, chapters, activeFile, 0, branch)
	return b.String()
}

func sidebarChapters(chapters []SiteChapter, siteTitle string) []SiteChapter {
	if len(chapters) == 0 {
		return chapters
	}
	first := chapters[0]
	lowerFile := strings.ToLower(first.Filename)
	if strings.Contains(lowerFile, "readme/") || strings.Contains(lowerFile, "readme.") || strings.EqualFold(first.Title, siteTitle) {
		return chapters[1:]
	}
	return chapters
}

// readerContentsManifest is the book metadata and navigation used by the desktop sidebar.
type readerContentsManifest struct {
	Title    string                `json:"title"`
	Subtitle string                `json:"subtitle,omitempty"`
	Author   string                `json:"author,omitempty"`
	Chapters []readerContentsEntry `json:"chapters"`
	// Provisional tells the reader to build the book again next time even if
	// no file changed; see SiteGenerator.Provisional.
	Provisional bool `json:"provisional,omitempty"`
}

type readerContentsEntry struct {
	Title string `json:"title"`
	// Number is shown before the title and is not part of it.
	Number   string                `json:"number,omitempty"`
	Chapter  string                `json:"chapter,omitempty"`
	Children []readerContentsEntry `json:"children,omitempty"`
}

// readerContentsEntries builds the desktop sidebar's contents. Chapters
// under a group label (a SUMMARY.md heading or book.yaml `section:`) become
// that group's children, so the sidebar can fold a long book group by group.
// A flat book without labels whose chapters sit in folders is grouped by folder.
func readerContentsEntries(chapters []SiteChapter, depth int) []readerContentsEntry {
	entries := make([]readerContentsEntry, 0, len(chapters))
	if depth >= maxSidebarChapterDepth {
		return entries
	}
	byFolder := depth == 0 && groupsByFolder(chapters)
	group := -1
	previousFolder := ""
	for _, ch := range chapters {
		label := ch.Section
		if byFolder {
			folder := chapterFolder(ch)
			if folder == "." {
				group = -1
			} else if folder != previousFolder {
				label = folder
			}
			previousFolder = folder
		}
		if label != "" {
			entries = append(entries, readerContentsEntry{Title: label})
			group = len(entries) - 1
		}
		entry := readerContentsEntry{
			Title:    ch.Title,
			Number:   ch.Number,
			Chapter:  ch.Filename,
			Children: readerContentsEntries(ch.Children, depth+1),
		}
		if group >= 0 {
			entries[group].Children = append(entries[group].Children, entry)
		} else {
			entries = append(entries, entry)
		}
	}
	return entries
}

// groupsByFolder reports whether a book's top-level chapters form a flat,
// unlabeled list drawn from more than one folder below the book root.
func groupsByFolder(chapters []SiteChapter) bool {
	folders := map[string]bool{}
	for _, ch := range chapters {
		// A labeled or nested list already has the shape its author gave it.
		if ch.Section != "" || len(ch.Children) > 0 {
			return false
		}
		if folder := chapterFolder(ch); folder != "." {
			folders[folder] = true
		}
	}
	return len(folders) > 1
}

func chapterFolder(ch SiteChapter) string {
	source := ch.SourcePath
	if source == "" {
		source = ch.Filename
	}
	return path.Dir(strings.ReplaceAll(source, `\`, "/"))
}

// renderSidebarItems recursively renders sidebar chapter navigation items as HTML.
// It processes the chapters list and their children, generating nested navigation
// elements with appropriate classes and states.
// The depth argument counts nesting levels actually rendered so far; it only
// guards against a malformed chapter tree recursing forever, it is not a
// display limit.
func (g *SiteGenerator) renderSidebarItems(b *strings.Builder, chapters []SiteChapter, activeFile string, depth int, branch bool) {
	if depth >= maxSidebarChapterDepth {
		return
	}
	for _, ch := range chapters {
		// A group label starts a new run of chapters. Without this a long book
		// renders as one flat, unscannable list.
		if ch.Section != "" {
			fmt.Fprintf(b, `<div class="nav-section">%s</div>`, template.HTMLEscapeString(ch.Section))
		}
		filename := ch.Filename
		if filename == "" {
			filename = "#"
		}
		href := filename
		if href != "#" {
			href = relativeSiteHref(activeFile, filename)
		}
		groupClass := "nav-group"
		hasChildren := (maxSidebarHeadingDepth > 0 && len(ch.Headings) > 0) ||
			(depth+1 < maxSidebarChapterDepth && len(ch.Children) > 0)
		if hasChildren {
			if g.isChapterBranchActive(ch, activeFile) {
				groupClass += " expanded"
			} else {
				groupClass += " collapsed"
			}
		}

		fmt.Fprintf(b, `<div class="%s" data-group-file="%s">`, groupClass, template.HTMLEscapeString(filename))
		b.WriteString(`<div class="nav-row">`)
		if hasChildren {
			expanded := "false"
			if g.isChapterBranchActive(ch, activeFile) {
				expanded = "true"
			}
			fmt.Fprintf(b, `<button class="nav-toggle" type="button" aria-label="%s" aria-expanded="%s"></button>`,
				template.HTMLEscapeString(i18n.UIFor(g.uiLanguage()).ToggleSection), expanded)
		}
		escapedFilename := template.HTMLEscapeString(filename)
		escapedHref := template.HTMLEscapeString(href)
		// Title search can use the menu before the full index is available.
		number := ""
		if ch.Number != "" {
			number = ` data-number="` + template.HTMLEscapeString(ch.Number) + `"`
		}
		// The link to the page being shown says so to assistive technology;
		// the site script moves it on client-side navigation.
		current := ""
		if ch.Filename != "" && ch.Filename == activeFile {
			current = ` aria-current="page"`
		}
		fmt.Fprintf(b,
			`<a class="nav-item nav-chapter nav-depth-%d" href="%s" data-file="%s" data-group-link="%t"%s%s>%s</a>`,
			ch.Depth+1,
			escapedHref,
			escapedFilename,
			hasChildren,
			number,
			current,
			template.HTMLEscapeString(numberedTitle(ch)))
		b.WriteString(`</div>`)

		if hasChildren && branch && !g.isChapterBranchActive(ch, activeFile) {
			b.WriteString(`<div class="nav-children"><div class="nav-children-inner" data-lazy></div></div>`)
		} else if hasChildren {
			b.WriteString(`<div class="nav-children">`)
			b.WriteString(`<div class="nav-children-inner">`)
			if len(ch.Headings) > 0 {
				g.renderSidebarHeadings(b, activeFile, ch.Filename, ch.Headings, 0)
			}
			if len(ch.Children) > 0 {
				g.renderSidebarItems(b, ch.Children, activeFile, depth+1, branch)
			}
			b.WriteString(`</div>`)
			b.WriteString(`</div>`)
		}
		b.WriteString(`</div>` + "\n")
	}
}

// isChapterBranchActive recursively checks whether a chapter or any of its
// descendants matches the active file.
func (g *SiteGenerator) isChapterBranchActive(ch SiteChapter, activeFile string) bool {
	if ch.Filename == activeFile {
		return true
	}
	for _, child := range ch.Children {
		if g.isChapterBranchActive(child, activeFile) {
			return true
		}
	}
	return false
}

// buildBreadcrumbs returns the ancestor chain from root to the page identified
// by filename.  For example, for a page nested under "Part 1 > Chapter 2" it
// returns [{Part 1, part1.html}, {Chapter 2, ch2.html}].
func (g *SiteGenerator) buildBreadcrumbs(chapters []SiteChapter, filename string) []breadcrumb {
	const maxDepth = 20
	var walk func([]SiteChapter, []breadcrumb, int) []breadcrumb
	walk = func(chs []SiteChapter, path []breadcrumb, depth int) []breadcrumb {
		if depth > maxDepth {
			return nil
		}
		for _, ch := range chs {
			cur := make([]breadcrumb, len(path)+1)
			copy(cur, path)
			cur[len(path)] = breadcrumb{Title: ch.Title, Filename: ch.Filename}
			if ch.Filename == filename {
				return cur
			}
			if found := walk(ch.Children, cur, depth+1); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(chapters, nil, 0)
}

// maxSidebarChapterDepth is a runaway-recursion guard, not a display budget.
// It used to be 1, which meant a book with the ordinary three-level structure
// (Part > Chapter > Section) generated the section pages, listed them in
// sitemap.xml and indexed them for search, but never linked them from the
// sidebar on any page — the reader could only reach them by walking prev/next
// or guessing the URL, and the build said nothing.  Real books nest three or
// four levels; the limit only exists so a malformed chapter tree cannot make
// the renderer recurse forever.  It matches the breadcrumb walker's cap.
const maxSidebarChapterDepth = 20

// maxSidebarHeadingDepth limits how many levels of headings appear in the
// sidebar navigation.  Set to 0 to show only chapter titles — no in-page
// headings (h2, h3, …) in the sidebar.
const maxSidebarHeadingDepth = 0

// renderSidebarHeadings recursively renders heading navigation items for the sidebar.
func (g *SiteGenerator) renderSidebarHeadings(b *strings.Builder, activeFile string, filename string, headings []SiteNavHeading, depth int) {
	if depth >= maxSidebarHeadingDepth {
		return
	}
	for _, heading := range headings {
		href := relativeSiteHref(activeFile, filename)
		fmt.Fprintf(b,
			`<a class="nav-item nav-heading nav-heading-depth-%d" href="%s#%s" data-file="%s" data-target="%s">%s</a>`,
			depth+1,
			template.HTMLEscapeString(href),
			template.HTMLEscapeString(heading.ID),
			template.HTMLEscapeString(filename),
			template.HTMLEscapeString(heading.ID),
			template.HTMLEscapeString(heading.Title))
		if len(heading.Children) > 0 {
			g.renderSidebarHeadings(b, activeFile, filename, heading.Children, depth+1)
		}
	}
}
