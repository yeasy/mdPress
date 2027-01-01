// site_output.go maps chapters onto the pages of the multi-page site and
// assembles the site generator's input.
package build

import (
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/bookicon"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/pkg/utils"
)

// sitePageFilenames derives HTML page filenames from the original markdown
// source paths while preserving directory hierarchy where possible.
// Examples:
//
//	README.md -> index.html
//	chapter01/README.md -> chapter01/index.html
//	chapter01/section1.md -> chapter01/section1.html
//
// When the source path is empty or produces a collision, a sequential fallback
// (ch_NNN.html) is used instead.
func sitePageFilenames(chapterFiles []string) []string {
	files := make([]string, len(chapterFiles))
	// The home page repeats the first chapter. Keep all other chapters
	// clear of it, the error page and the preview's standalone download,
	// including when the site is copied onto a case-insensitive disk.
	seen := map[string]bool{"index.html": true, "404.html": true, "standalone.html": true}

	for i, src := range chapterFiles {
		name := mdFileToHTMLName(src)
		if i == 0 && strings.EqualFold(name, "index.html") {
			files[i] = "index.html"
			continue
		}
		if name == "" || seen[strings.ToLower(name)] {
			// Fallback to sequential naming on collision or empty source.
			name = fmt.Sprintf("ch_%03d.html", i)
			for suffix := 2; seen[name]; suffix++ {
				name = fmt.Sprintf("ch_%03d_%d.html", i, suffix)
			}
		}
		seen[strings.ToLower(name)] = true
		files[i] = name
	}
	return files
}

// mdFileToHTMLName converts a markdown source path into a site page path while
// preserving directory structure. README.md becomes the index of its directory.
func mdFileToHTMLName(src string) string {
	if src == "" {
		return ""
	}
	src = filepath.ToSlash(src)
	base := strings.TrimSuffix(src, filepath.Ext(src))
	parts := strings.Split(base, "/")
	var cleaned []string
	for _, p := range parts {
		if sanitized := sanitizeSitePathSegment(strings.TrimSpace(p)); sanitized != "" {
			cleaned = append(cleaned, sanitized)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}

	last := cleaned[len(cleaned)-1]
	if strings.EqualFold(last, "readme") {
		if len(cleaned) == 1 {
			return "index.html"
		}
		return filepath.ToSlash(filepath.Join(filepath.Join(cleaned[:len(cleaned)-1]...), "index.html"))
	}

	dir := ""
	if len(cleaned) > 1 {
		dir = filepath.Join(cleaned[:len(cleaned)-1]...)
	}
	filename := cleaned[len(cleaned)-1] + ".html"
	if dir == "" {
		return filepath.ToSlash(filename)
	}
	return filepath.ToSlash(filepath.Join(dir, filename))
}

func sanitizeSitePathSegment(segment string) string {
	if segment == "" {
		return ""
	}
	var sb strings.Builder
	for _, r := range segment {
		// Allow ASCII alphanumeric, common punctuation, and non-ASCII characters
		// (including CJK) so that filenames remain meaningful for all languages.
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' ||
			r > 127 {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

type siteOutputMode struct {
	omitStatic      map[string]bool
	sharedOutputDir bool
	live            bool
	readingPreview  bool
	provisional     bool
	readingFile     bool
	pages           *output.PageMemory
	draft           *PreviewDraft
}

// generateBookSite writes the multi-page site for a book's chapters into
// outputDir: it names the pages, re-points cross-chapter links at them and
// hands everything to the site generator. `build --format site` and `serve`
// both publish through it.
func generateBookSite(cfg *config.BookConfig, thm *theme.Theme, customCSS, outputDir string, chapters []renderer.ChapterHTML, chapterFiles, chapterMarkdown []string, mode siteOutputMode) ([]string, error) {
	pageFilenames := sitePageFilenames(chapterFiles)
	var links *siteLinks
	siteChapters := chapters
	if mode.readingFile {
		siteChapters = slices.Clone(chapters)
		file := cfg.Chapters[0].File
		wiki := WikiLinkResolver{config: cfg, current: file}
		for i := range siteChapters {
			content := linkrewrite.RewriteProjectFileLinks(siteChapters[i].Content, file, cfg.BaseDir())
			siteChapters[i].Content = markdown.ResolveWikiLinks(content, wiki.resolve)
		}
	} else {
		links = newSiteLinks(chapters, chapterFiles, pageFilenames)
	}
	return pageFilenames, generateSiteOutput(cfg, thm, customCSS, outputDir, siteChapters, chapterFiles, pageFilenames, chapterMarkdown, links, mode)
}

func generateSiteOutput(cfg *config.BookConfig, thm *theme.Theme, customCSS, outputDir string, chapters []renderer.ChapterHTML, chapterFiles []string, pageFilenames []string, chapterMarkdown []string, links *siteLinks, mode siteOutputMode) error {
	siteGen := output.NewSiteGenerator(output.SiteMeta{
		Title:            cfg.Book.Title,
		Version:          cfg.Book.Version,
		Subtitle:         cfg.Book.Subtitle,
		Description:      cfg.Book.Description,
		Author:           cfg.Book.Author,
		Language:         cfg.Book.Language,
		Theme:            thm.Name,
		ThemeDescription: theme.GetThemeDescription(thm.Name),
		SiteURL:          cfg.Output.SiteURL,
		EditBase:         cfg.Output.EditBase,
		Favicon:          cfg.Book.Favicon,
		Logo:             cfg.Book.Logo,
		Copyright:        cfg.Book.Copyright,
		FooterHTML:       cfg.Output.FooterHTML,
		ShowThemeBadge:   cfg.Output.ShowThemeBadge,
		HeadHTML:         cfg.Output.HeadHTML,
		SidebarHTML:      cfg.Output.SidebarHTML,
		MenuHTML:         cfg.Output.MenuHTML,
		Cover:            cfg.Book.Cover.Image,
		CoverFile:        bookicon.Cover(cfg.BaseDir(), imageRoot(cfg), cfg.Book.Cover.Image, cfg.Book.Title),
	})
	// Lets the generator find the project's optional static/ directory.
	siteGen.BookRoot = cfg.BaseDir()
	siteGen.ImageRoot = imageRoot(cfg)
	siteGen.SharedOutputDir = mode.sharedOutputDir
	siteGen.ReadingPreview = mode.readingPreview
	siteGen.Provisional = mode.provisional
	siteGen.ReadingFile = mode.readingFile
	// A live preview compares the whole menu to keep the page across edits.
	siteGen.FullSidebar = mode.live
	siteGen.SkipUnreferencedStatic = cfg.IsPartialEdition()
	if len(mode.omitStatic) > 0 || cfg.AttachmentMode == attachment.References {
		siteGen.SkipStatic = func(rel string) bool {
			return mode.omitStatic[filepath.ToSlash(rel)] || cfg.AttachmentMode == attachment.References && attachment.StaticDownload(rel)
		}
	}
	if mode.live {
		// While writing, a link to a file the site cannot publish must not
		// take the preview down. The page marks the link, and a build or
		// the publish check still refuses it.
		siteGen.AttachmentIssue = func(source string, err error) {
			slog.Warn("A linked file is left out of the preview", slog.String("chapter", source), slog.String("reason", err.Error()))
		}
	}
	if !utils.CacheDisabled() {
		siteGen.Memory = mode.pages
	}
	siteGen.MathCache = newMathCache()
	siteGen.Draft = mode.draft != nil
	if mode.readingPreview {
		siteGen.NativeSidebar = os.Getenv("MDPRESS_NATIVE_SIDEBAR") == "1"
		if siteGen.NativeSidebar && !utils.CacheDisabled() {
			siteGen.PreviousPreview = os.Getenv("MDPRESS_PREVIOUS_PREVIEW")
		}
		siteGen.ReaderUILanguage = os.Getenv("MDPRESS_READER_UI_LANGUAGE")
	}
	// The screen type profile comes after the theme block (whose print-point
	// body size it corrects) and before the user's custom CSS (which always
	// has the last word).
	siteGen.SetCSS(thm.ToCSS() + "\n" +
		thm.ScreenTypeCSS() + "\n" +
		markdown.HighlightCSSLight(thm.CodeTheme) + "\n" +
		markdown.HighlightCSSDark(thm.CodeTheme) + "\n" +
		markdown.HighlightCSSGround(thm.CodeTheme) + "\n" +
		customCSS)

	// Keep the standalone book's filename free even for a subsequent
	// site-only build or preview in the same directory.
	bookName := DeriveOutputFilename(cfg)
	standalone := strings.TrimSuffix(bookName, filepath.Ext(bookName)) + ".html"
	pageFilenames = resolveSiteGlossaryPage(chapters, chapterFiles, pageFilenames, links, standalone)
	if links != nil {
		at := make(map[string]int, len(pageFilenames))
		for i, name := range pageFilenames {
			at[name] = i
		}
		siteGen.LinkKey = links.key()
		siteGen.LinkContent = func(page, content string) string { return links.rewrite(at[page], content) }
	}

	for _, ch := range buildSiteChapterTree(cfg.Chapters, chapters, chapterFiles, pageFilenames, chapterMarkdown) {
		siteGen.AddChapter(ch)
	}

	err := siteGen.Generate(outputDir)
	if mode.draft != nil {
		mode.draft.leave(siteGen.Unfinished)
	}
	slog.Debug("Site generated", slog.Int("reused_pages", siteGen.ReusedPages))
	return err
}

func buildSiteChapterTree(defs []config.ChapterDef, chapters []renderer.ChapterHTML, chapterFiles []string, pageFilenames []string, chapterMarkdown []string) []output.SiteChapter {
	type siteChapterData struct {
		index    int
		html     renderer.ChapterHTML
		filename string
		markdown string
	}
	// Map chapter data by file path using the aligned chapterFiles slice,
	// which correctly accounts for any chapters skipped during processing.
	byFile := make(map[string]siteChapterData, len(chapters))
	toSiteChapter := func(data siteChapterData, def config.ChapterDef, children []output.SiteChapter) output.SiteChapter {
		return output.SiteChapter{
			Title:       data.html.Title,
			Number:      data.html.Number,
			TitleAnchor: data.html.TitleAnchor,
			ID:          data.html.ID,
			Filename:    data.filename,
			SourcePath:  def.File,
			Content:     data.html.Content,
			Markdown:    data.markdown,
			Section:     def.Section,
			Depth:       data.html.Depth,
			Headings:    RendererHeadingsToSiteHeadings(data.html.Headings),
			Children:    children,
		}
	}
	for i, ch := range chapters {
		if i >= len(chapterFiles) {
			break
		}
		filename := ""
		if i < len(pageFilenames) {
			filename = pageFilenames[i]
		}
		markdown := ""
		if i < len(chapterMarkdown) {
			markdown = chapterMarkdown[i]
		}
		byFile[linkrewrite.NormalizePath(chapterFiles[i])] = siteChapterData{
			index:    i,
			html:     ch,
			filename: filename,
			markdown: markdown,
		}
	}

	placed := make(map[int]bool, len(chapters))
	var build func([]config.ChapterDef) []output.SiteChapter
	build = func(items []config.ChapterDef) []output.SiteChapter {
		result := make([]output.SiteChapter, 0, len(items))
		for _, def := range items {
			data, ok := byFile[linkrewrite.NormalizePath(def.File)]
			if !ok {
				// An empty chapter has no page. Its descendants still do.
				result = append(result, build(def.Sections)...)
				continue
			}
			placed[data.index] = true
			result = append(result, toSiteChapter(data, def, build(def.Sections)))
		}
		return result
	}

	tree := build(defs)

	// Chapters synthesized after the config was parsed — today the glossary
	// appendix — have no ChapterDef, so walking cfg.Chapters alone dropped
	// them from the site: the build injected a "#glossary-term" link into
	// every chapter and then never published the page those links point at.
	// Append them as trailing top-level pages, which is where the other
	// formats put them.
	for i, ch := range chapters {
		if placed[i] || i >= len(chapterFiles) || chapterFiles[i] != "" {
			continue
		}
		filename := ""
		if i < len(pageFilenames) {
			filename = pageFilenames[i]
		}
		page := toSiteChapter(siteChapterData{
			index:    i,
			html:     ch,
			filename: filename,
		}, config.ChapterDef{}, nil)
		page.Glossary = ch.ID == glossaryChapterID
		tree = append(tree, page)
	}

	return tree
}

// siteGlossaryPageName is the page the synthesized glossary appendix is
// published as. sitePageFilenames can only derive a name from a markdown
// source path, and the glossary has none, so without this it landed on an
// opaque "ch_007.html".
const siteGlossaryPageName = "glossary.html"

// resolveSiteGlossaryPage gives the synthesized glossary a readable page name
// and re-points the glossary term links at it. Left alone, every linked term
// on a published site was a link to nowhere: the anchor it names lives on the
// glossary page, not on the chapter the reader is looking at.
func resolveSiteGlossaryPage(chapters []renderer.ChapterHTML, chapterFiles, pageFilenames []string, links *siteLinks, standalone string) []string {
	glossaryIdx := -1
	taken := map[string]bool{strings.ToLower(standalone): true}
	for i, ch := range chapters {
		if i < len(pageFilenames) {
			// Compared without case: on macOS and Windows disks GLOSSARY.html is glossary.html.
			taken[strings.ToLower(pageFilenames[i])] = true
		}
		if i < len(chapterFiles) && chapterFiles[i] == "" && ch.ID == glossaryChapterID {
			glossaryIdx = i
		}
	}
	if glossaryIdx < 0 || glossaryIdx >= len(pageFilenames) {
		return pageFilenames
	}

	pages := slices.Clone(pageFilenames)
	if !taken[strings.ToLower(siteGlossaryPageName)] {
		pages[glossaryIdx] = siteGlossaryPageName
	} else if strings.EqualFold(standalone, pages[glossaryIdx]) {
		for n := 2; ; n++ {
			name := fmt.Sprintf("glossary-%d.html", n)
			if !taken[name] {
				pages[glossaryIdx] = name
				break
			}
		}
	}
	if links != nil && links.targets != nil {
		for i := range links.glossaryPages {
			if i != glossaryIdx {
				links.glossaryPages[i] = relativeSitePage(pages[i], pages[glossaryIdx])
			}
		}
	}
	return pages
}

// relativeSitePage returns the link from one generated page to another, so a
// chapter published under "guide/intro.html" reaches "../glossary.html". Both
// arguments are slash-separated paths from the site root, and the result has
// to stay relative: the site is served from GitHub Pages sub-directories and
// opened over file:// as well as from a domain root.
func relativeSitePage(fromPage, toPage string) string {
	target := path.Clean(toPage)
	fromDir := path.Dir(path.Clean(fromPage))
	if fromDir == "." {
		return target
	}
	return strings.Repeat("../", strings.Count(fromDir, "/")+1) + target
}

func RendererHeadingsToSiteHeadings(items []renderer.NavHeading) []output.SiteNavHeading {
	result := make([]output.SiteNavHeading, 0, len(items))
	for _, item := range items {
		result = append(result, output.SiteNavHeading{
			Title:    item.Title,
			ID:       item.ID,
			Children: RendererHeadingsToSiteHeadings(item.Children),
		})
	}
	return result
}

// ResolveSiteOutputDir picks the directory the "site" format writes into for a
// single-language build:
//   - no --output: the GitBook-style "_book" directory under the project,
//     matching `mdpress serve` and the CI deploy examples;
//   - --output with only "site" requested: used verbatim. The site is the
//     whole output, so the path the user named is the directory they want.
//     This used to depend on whether the path already existed — a clean CI
//     checkout got "dist_site" while the developer's second local run got
//     "dist", which is the worst possible way for a path to be decided;
//   - --output alongside other formats: the site goes to a "<base>_site"
//     sibling so pdf/html/epub can keep using the base path for their files,
//     and a warning names the directory actually used. The warning is only
//     printed when "site" is actually one of the requested formats: a plain
//     `build --format pdf -o book.pdf` used to warn about a "book_site"
//     directory it was never going to create, which sent users looking for
//     output that does not exist and tripped every CI job that greps stderr.
func ResolveSiteOutputDir(baseDir, outputOverride string, formats []string, logger *slog.Logger) string {
	if outputOverride == "" {
		return filepath.Join(baseDir, "_book")
	}
	if hasTrailingPathSeparator(outputOverride) {
		return filepath.Clean(outputOverride)
	}
	if onlySiteFormat(formats) {
		return filepath.Clean(outputOverride)
	}
	if info, err := os.Stat(outputOverride); err == nil && info.IsDir() {
		return outputOverride
	}
	siteDir := strings.TrimSuffix(outputOverride, filepath.Ext(outputOverride)) + "_site"
	if logger != nil && ContainsFormat(formats, "site") {
		logger.Warn("--output is shared with other formats, so the site goes to a sibling directory",
			slog.String("site_dir", siteDir),
			slog.String("hint", "build the site on its own to write straight into --output"))
	}
	return siteDir
}

// onlySiteFormat reports whether "site" is the only requested format.
func onlySiteFormat(formats []string) bool {
	seen := false
	for _, f := range formats {
		if !strings.EqualFold(strings.TrimSpace(f), "site") {
			return false
		}
		seen = true
	}
	return seen
}
