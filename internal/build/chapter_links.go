// chapter_links.go rewrites the links between chapters for each output form.
package build

import (
	"slices"

	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/pkg/utils"
)

// rewriteChapterLinks points links between chapters inside the one document
// they share. EPUB links are resolved after the archive names are assigned.
func rewriteChapterLinks(chapters []renderer.ChapterHTML, chapterFiles []string) []renderer.ChapterHTML {
	if len(chapters) == 0 || len(chapters) != len(chapterFiles) {
		return chapters
	}

	targets := linkTargets(chapters, chapterFiles, nil)
	hasGlossary := false
	for i, ch := range chapters {
		hasGlossary = hasGlossary || chapterFiles[i] == "" && ch.ID == glossaryChapterID
	}

	// Each chapter is rewritten on its own, reading the shared targets.
	rewritten := slices.Clone(chapters)
	utils.ForEach(len(chapters), func(i int) {
		content := chapters[i].Content
		if hasGlossary && chapterFiles[i] != "" {
			content = linkrewrite.RewriteGlossaryLinks(content, "", chapters[i].TitleAnchor)
		}
		rewritten[i].Content = linkrewrite.RewriteLinks(content, chapterFiles[i], targets, linkrewrite.ModeSingle)
	})
	return rewritten
}

// linkTargets maps each chapter's source file to where links to it lead. pages
// are the site's file names, nil for the other formats.
func linkTargets(chapters []renderer.ChapterHTML, chapterFiles, pages []string) map[string]linkrewrite.Target {
	targets := make(map[string]linkrewrite.Target, len(chapters))
	for i, ch := range chapters {
		if chapterFiles[i] == "" || ch.ID == "" {
			continue
		}
		target := linkrewrite.Target{ChapterID: ch.ID}
		if pages != nil {
			target.PageFilename = pages[i]
		}
		targets[linkrewrite.NormalizePath(chapterFiles[i])] = target
	}
	return targets
}

// siteLinks points the links of a book's chapters at the pages of its site.
type siteLinks struct {
	files, pages []string
	targets      map[string]linkrewrite.Target
	figures      *linkrewrite.Figures
	// glossaryPages holds the way from each page to the generated glossary,
	// when the book has one.
	glossaryPages, titleAnchors []string
}

// newSiteLinks reads what the links need to know about the chapters. pages
// are the names the chapters' files give; the generated glossary's own page
// may be renamed by resolveSiteGlossaryPage.
func newSiteLinks(chapters []renderer.ChapterHTML, chapterFiles, pages []string) *siteLinks {
	links := &siteLinks{files: chapterFiles, pages: pages}
	if len(chapters) != len(chapterFiles) || len(chapters) != len(pages) {
		return links
	}
	links.targets = linkTargets(chapters, chapterFiles, pages)
	// Single documents are left alone: there two chapters that both number a
	// "Figure 1" would end up sharing an anchor.
	contents := make([]string, len(chapters))
	for i := range chapters {
		contents[i] = chapters[i].Content
	}
	links.figures = linkrewrite.FindFigures(contents, pages)
	links.glossaryPages, links.titleAnchors = make([]string, len(chapters)), make([]string, len(chapters))
	for i := range chapters {
		links.titleAnchors[i] = chapters[i].TitleAnchor
	}
	return links
}

// rewrite returns the content of chapter i with its links pointing at pages.
// It only reads l, so chapters can be rewritten at the same time.
func (l *siteLinks) rewrite(i int, content string) string {
	if l.targets == nil {
		return content
	}
	content = linkrewrite.RewriteLinks(content, l.files[i], l.targets, linkrewrite.ModeSite)
	content = l.figures.Link(i, content)
	if page := l.glossaryPages[i]; page != "" {
		content = linkrewrite.RewriteGlossaryLinks(content, page, l.titleAnchors[i])
	}
	return content
}

// key stands for what rewrite takes from the text of other chapters. The rest
// of what it knows is in the site's contents: files, pages and IDs.
func (l *siteLinks) key() string {
	if l.figures == nil {
		return ""
	}
	return l.figures.Key()
}

// rewriteMarkdownLinksInHTML is a backward-compatible wrapper around linkrewrite.RewriteLinks
// that accepts the legacy map[string]string target format. Used by build_links_test.go.
func rewriteMarkdownLinksInHTML(htmlContent string, currentFile string, targets map[string]string) string {
	typedTargets := make(map[string]linkrewrite.Target, len(targets))
	for path, targetID := range targets {
		typedTargets[path] = linkrewrite.Target{ChapterID: targetID}
	}
	return linkrewrite.RewriteLinks(htmlContent, currentFile, typedTargets, linkrewrite.ModeSingle)
}
