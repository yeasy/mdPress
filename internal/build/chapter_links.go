// chapter_links.go rewrites the links between chapters for each output form.
package build

import (
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/renderer"
)

func rewriteChapterLinks(chapters []renderer.ChapterHTML, chapterFiles []string) []renderer.ChapterHTML {
	return rewriteChapterLinksForMode(chapters, chapterFiles, nil, linkrewrite.ModeSingle)
}

// The site needs page filenames to resolve relative links between nested
// pages. EPUB links are resolved after the archive names are assigned.
func rewriteChapterLinksForMode(chapters []renderer.ChapterHTML, chapterFiles, pages []string, mode linkrewrite.Mode) []renderer.ChapterHTML {
	if len(chapters) == 0 || len(chapters) != len(chapterFiles) || (mode == linkrewrite.ModeSite && len(chapters) != len(pages)) {
		return chapters
	}

	targets := make(map[string]linkrewrite.Target, len(chapters))
	hasGlossary := false
	for i, ch := range chapters {
		if chapterFiles[i] == "" && ch.ID == glossaryChapterID {
			hasGlossary = true
		}
		if chapterFiles[i] == "" || ch.ID == "" {
			continue
		}
		target := linkrewrite.Target{ChapterID: ch.ID}
		if mode == linkrewrite.ModeSite {
			target.PageFilename = pages[i]
		}
		targets[linkrewrite.NormalizePath(chapterFiles[i])] = target
	}

	// Each chapter is rewritten on its own, reading the shared targets. On a
	// long book this was the slowest serial step of a preview rebuild, which
	// the editor waits for after every saved change.
	rewritten := slices.Clone(chapters)
	var group sync.WaitGroup
	next := atomic.Int64{}
	for range min(runtime.GOMAXPROCS(0), len(chapters)) {
		group.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(chapters) {
					return
				}
				content := chapters[i].Content
				if mode == linkrewrite.ModeSingle && hasGlossary && chapterFiles[i] != "" {
					content = linkrewrite.RewriteGlossaryLinks(content, "", chapters[i].TitleAnchor)
				}
				rewritten[i].Content = linkrewrite.RewriteLinks(content, chapterFiles[i], targets, mode)
			}
		})
	}
	group.Wait()
	if mode == linkrewrite.ModeSite {
		// Single documents are left alone: there two chapters that both
		// number a "Figure 1" would end up sharing an anchor.
		contents := make([]string, len(rewritten))
		for i := range rewritten {
			contents[i] = rewritten[i].Content
		}
		for i, content := range linkrewrite.LinkFigureReferences(contents, pages) {
			rewritten[i].Content = content
		}
	}
	return rewritten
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
