// site.go generates a multi-page static site similar to GitBook.
// It includes sidebar navigation, previous/next links, search, and responsive layout.
package output

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yeasy/mdpress/internal/bookicon"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/webassets"
	"github.com/yeasy/mdpress/pkg/utils"
)

// SiteChapter stores rendered chapter data for site output.
type SiteChapter struct {
	Title string
	// Number is the generated number shown before the title ("Chapter 3",
	// "3.2"), empty when the chapter takes none or carries its own.
	Number      string
	TitleAnchor string // Original heading ID when the template supplies the title.
	ID          string
	Filename    string // Output HTML filename, for example "ch01.html".
	Content     string // Rendered HTML content.
	Markdown    string // Source markdown after variable expansion.
	// SourcePath is the chapter's markdown source path relative to the book
	// root (e.g. "chapter01/section1.md"), used to build "edit this page"
	// links. When empty, the path is derived from Filename as a best effort.
	SourcePath string
	// Section is an optional group label rendered above this chapter in the
	// sidebar, from SUMMARY.md "## Heading" lines or book.yaml's `section:`.
	Section  string
	Depth    int
	Headings []SiteNavHeading
	Children []SiteChapter
	// Glossary marks the book's generated glossary page, whose file name
	// may not be glossary.html when the book has a page of that name.
	Glossary bool
	// GlossaryEntries are the terms a project's glossary note defines.
	GlossaryEntries []GlossaryEntry
}

// GlossaryEntry is one term of a project's glossary note, for the desktop Graph.
type GlossaryEntry struct {
	Term       string `json:"t"`
	Definition string `json:"x,omitempty"`
	Group      string `json:"g,omitempty"` // The topic heading the term is filed under.
	Anchor     string `json:"h,omitempty"` // The heading to open for the term.
}

// SiteNavHeading stores an in-chapter navigation tree.
type SiteNavHeading struct {
	Title        string
	ID           string
	Children     []SiteNavHeading
	GlossaryTerm bool // Heading defines a term in the desktop project's glossary.
}

// SiteMeta stores site-wide metadata.
type SiteMeta struct {
	Version     string // Book edition used to scope reader annotations.
	Title       string
	Subtitle    string
	Description string
	Author      string
	Language    string
	Theme       string // CSS theme name.
	// ThemeDescription is no longer rendered. It used to be the theme badge's
	// tooltip, which meant mdPress's own marketing copy about its themes sat
	// on the sidebar of every published site. Kept so existing callers still
	// compile; drop it together with the caller that sets it.
	ThemeDescription string
	// SiteURL is the public base URL of the deployed site (e.g.
	// https://user.github.io/repo). When set, an absolute-URL sitemap.xml is
	// generated. Empty disables the sitemap.
	SiteURL string
	// EditBase is the base URL for "edit this page" links (e.g.
	// https://github.com/user/repo/edit/main/). Empty disables the links.
	EditBase string

	// Branding. Each of these was previously unconfigurable: the favicon was
	// always the same emoji, there was no way to show a project logo,
	// and the footer and theme badge could only be removed with a CSS hack.
	//
	// Favicon and Logo are either a path relative to BookRoot (copied into the
	// site's asset directory) or an absolute URL / site-root path, used as-is.
	Favicon string
	Logo    string
	// Copyright is rendered in each page's footer above the mdPress line.
	Copyright string
	// FooterHTML is a line in each page's footer. It replaces the default "Built
	// with mdPress", which is on the last page of the book only. nil keeps the
	// default; a non-nil empty string removes the line altogether.
	FooterHTML *string
	// ShowThemeBadge renders the theme name in the sidebar. Off by default.
	ShowThemeBadge bool
	// HeadHTML, SidebarHTML and MenuHTML are the host's own markup, added to
	// the page's head, above the sidebar's title and to the More menu.
	HeadHTML    string
	SidebarHTML string
	MenuHTML    string
	// Cover is the book's cover picture, given like Logo. It stands for the
	// book in site.json and, without a logo, on social cards.
	Cover string
	// CoverFile is the file that the site icon is cut from when Favicon is
	// empty: the one of Cover, or a cover found beside the book.
	CoverFile string
}

// SiteGenerator generates the static site.
type SiteGenerator struct {
	Meta     SiteMeta
	Chapters []SiteChapter
	CSS      string // Theme CSS plus custom CSS.
	// BookRoot is the project directory. It is used to locate the optional
	// static/ directory whose contents are copied into the site root. Empty
	// disables that copy.
	BookRoot string
	// ImageRoot bounds the images chapters may use when it is wider than
	// BookRoot: the languages of one project can share theirs.
	ImageRoot string
	// SharedOutputDir marks the home page when other exports live beside it.
	SharedOutputDir bool
	// ReadingPreview keeps chapter pages available when a local download cannot be published.
	ReadingPreview bool
	// Provisional marks a reading preview that lacks something another build
	// may have: a remote image that did not download, a diagram that was not
	// drawn. The desktop reader keeps other previews until a file changes.
	Provisional bool
	// AttachmentIssue makes a download that cannot be published a report
	// instead of a failed build. The page keeps the link's words as text.
	AttachmentIssue func(source string, err error)
	// NativeSidebar is set only by the desktop reader, which has its own navigation.
	NativeSidebar bool
	// PreviousPreview is the desktop preview this one replaces. Files that
	// stay the same share its disk space, and pages that do are not made
	// again (see page_reuse.go).
	PreviousPreview string
	// Memory does the same for the previews one running mdpress serve builds.
	Memory    *PageMemory
	MathCache katex.SpanCache
	// Draft leaves the formulas that are not in MathCache as source. The pages
	// that show them are finished when they are served; Generate lists them in
	// Unfinished.
	Draft      bool
	Unfinished []string
	// LinkContent, when set, points the links in a page's Content at the
	// site's pages. It is called for the pages that are made, several at a
	// time. LinkKey stands for everything it depends on besides the content.
	LinkContent func(page, content string) string
	LinkKey     string
	// ReusedPages counts the pages Generate took from the previous preview.
	ReusedPages int
	// ReadingFile renders a single Markdown file within the desktop folder browser.
	ReadingFile bool
	// A single-file export publishes referenced downloads without the rest of static/.
	SkipUnreferencedStatic bool
	SkipStatic             func(relativePath string) bool
	// FullSidebar repeats a long menu on every page instead of loading the
	// parts away from the page from one shared file.
	FullSidebar bool
	// ReaderUILanguage sets the desktop controls' language independently of the book.
	ReaderUILanguage string
	readingShare     bool
}

func (g *SiteGenerator) uiLanguage() string {
	if g.ReadingPreview && g.ReaderUILanguage != "" && i18n.HasUI(g.ReaderUILanguage) {
		return g.ReaderUILanguage
	}
	return g.Meta.Language
}

// NewSiteGenerator creates a site generator.
func NewSiteGenerator(meta SiteMeta) *SiteGenerator {
	return &SiteGenerator{Meta: meta}
}

// chapterSourceDir returns the directory, relative to the book root, that a
// chapter's relative image paths resolve against. SourcePath is the chapter's
// markdown file; when it is absent the output filename is the best available
// stand-in, since the two mirror each other for every generated layout.
func chapterSourceDir(page SiteChapter) string {
	src := strings.TrimSpace(page.SourcePath)
	if src == "" {
		src = page.Filename
	}
	dir := path.Dir(filepath.ToSlash(src))
	if dir == "." || dir == "/" {
		return ""
	}
	return dir
}

// validateFilename ensures that filename does not escape outputDir via path traversal.
// It rejects absolute paths and paths containing ".." to prevent writing outside the
// intended output directory. This is critical when filenames come from user-controlled
// sources such as SUMMARY.md chapter paths.
func validateFilename(outputDir, filename string) error {
	// Reject absolute paths
	if filepath.IsAbs(filename) {
		return fmt.Errorf("filename must be relative, not absolute: %q", filename)
	}

	cleaned := filepath.Clean(filename)

	// After cleaning, ".." only remains as a path component if the path escapes.
	for _, seg := range strings.Split(cleaned, string(filepath.Separator)) {
		if seg == ".." {
			return fmt.Errorf("filename must not contain '..': %q", filename)
		}
	}

	// Resolve the output directory (including symlinks) so that the containment
	// check works on macOS where /var -> /private/var.
	absOutputDir, err := filepath.Abs(outputDir)
	if err != nil {
		return fmt.Errorf("failed to resolve output directory: %w", err)
	}
	if evaled, evalErr := filepath.EvalSymlinks(absOutputDir); evalErr == nil {
		absOutputDir = evaled
	}

	// Build the full path from the resolved base. The target file may not exist
	// yet, so EvalSymlinks would fail on it. Resolve the nearest existing ancestor
	// and re-append the non-existing tail to catch symlink-based escapes.
	absFullPath := filepath.Join(absOutputDir, cleaned)
	absFullPath = utils.EvalSymlinksAncestor(absFullPath)

	// Ensure the resolved path is within outputDir
	if !strings.HasPrefix(absFullPath, absOutputDir+string(filepath.Separator)) &&
		absFullPath != absOutputDir {
		return fmt.Errorf("filename escapes output directory: %q", filename)
	}

	return nil
}

// AddChapter appends a chapter.
func (g *SiteGenerator) AddChapter(ch SiteChapter) {
	g.Chapters = append(g.Chapters, ch)
}

// SetCSS sets the site CSS, sanitizing it to prevent style-tag breakout.
func (g *SiteGenerator) SetCSS(css string) {
	g.CSS = utils.SanitizeCSS(css)
}

// GenerateReadingShare renders already-filtered browser content with local assets
// only. The caller supplies a new, private output directory.
func (g *SiteGenerator) GenerateReadingShare(outputDir string) error {
	share := *g
	share.BookRoot = ""
	share.ReadingPreview = false
	share.ReadingFile = false
	share.Meta = SiteMeta{
		Title: g.Meta.Title, Subtitle: g.Meta.Subtitle, Description: g.Meta.Description,
		Language: g.Meta.Language, Author: g.Meta.Author, Copyright: g.Meta.Copyright,
	}
	share.readingShare = true
	return share.Generate(outputDir)
}

// Generate generates the static site pages, sitemap, and search index.
func (g *SiteGenerator) Generate(outputDir string) error {
	if err := utils.EnsureDir(outputDir); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	// The reader should hear about an untranslated UI from the build, not
	// from a Korean book shipping "Type to search…" in its search box.
	uiLanguage := g.uiLanguage()
	ui := i18n.UIFor(uiLanguage)
	var uiLanguageOverride string
	if uiLanguage != g.Meta.Language {
		uiLanguageOverride = uiLanguage
	}
	if !i18n.HasUI(uiLanguage) {
		slog.Warn("site UI is not translated for this language; interface labels fall back to English",
			slog.String("language", uiLanguage))
	}

	// Flatten nested chapters for previous/next navigation.
	flatPages := g.flattenChapters(g.Chapters)

	// Assign filenames to pages that do not already have one.
	for i := range flatPages {
		if flatPages[i].Filename == "" {
			flatPages[i].Filename = fmt.Sprintf("page_%d.html", i)
		}
		// Validate filename to prevent path traversal attacks
		if err := validateFilename(outputDir, flatPages[i].Filename); err != nil {
			return fmt.Errorf("invalid filename for page %d: %w", i, err)
		}
	}

	// Parse the page template.
	// SECURITY: safeHTML and safeCSS functions bypass the template escaper and must only be
	// called with internally-generated content. Currently used for:
	// - SidebarHTML: generated by buildSidebar() (trusted)
	// - Content: rendered Markdown output (trusted, never raw user input from forms/URLs)
	// DO NOT pass untrusted data through these functions; doing so creates XSS vulnerabilities.
	tmpl, err := template.New("page").Funcs(template.FuncMap{
		"safeHTML": func(s string) template.HTML { return template.HTML(s) },
		"safeCSS":  func(s string) template.CSS { return template.CSS(s) },
	}).Parse(sitePageTemplate)
	if err != nil {
		return fmt.Errorf("failed to parse page template: %w", err)
	}

	// sitemap.xml is only generated when the public site URL is configured,
	// so pages only reference it in that case.
	hasSitemap := strings.TrimSpace(g.Meta.SiteURL) != ""

	// Deployed pages reference image files; the pipeline hands us data URIs.
	assets := newAssetExtractor(outputDir)
	assets.skipStatic = g.SkipStatic
	assets.imageRoot = g.ImageRoot
	assets.readingPreview = g.ReadingPreview
	assets.tolerant = g.AttachmentIssue != nil
	assets.imagesStyled = cssImagePattern.MatchString(g.CSS)
	if previous := g.previousSite(outputDir); previous != nil {
		defer previous.Close() //nolint:errcheck
		assets.previous = previous
	}

	// A project's static/ directory is copied verbatim into the site root, so
	// CNAME, .nojekyll and friends survive the build's atomic swap.
	if !g.readingShare && !g.ReadingFile && !g.SkipUnreferencedStatic {
		if copied, err := assets.copyStaticDir(g.BookRoot, outputDir); err != nil {
			return err
		} else if copied > 0 {
			slog.Debug("copied static files into the site", slog.Int("files", copied))
		}
	}

	// Branding images are resolved once and referenced from every page. This
	// must run after the static/ copy, which is where a favicon may live.
	branding := g.resolveBranding(assets)

	// The stylesheet and the site script are written once and linked, so a
	// reader downloads them for the first page and the browser serves the rest
	// from cache.
	shared, err := writeSharedSiteAssets(assets, g.CSS, g.readingShare, g.ReadingPreview)
	if err != nil {
		return err
	}
	contentsScript, err := g.writeContents(assets)
	if err != nil {
		return err
	}

	// From here on only the pages that changed cost anything.
	reused, keys, engine := make([]*pageRecord, len(flatPages)), make([]string, len(flatPages)), ""
	if g.recordsPages() {
		engine = g.engine()
		key, err := g.siteKey(engine, flatPages, branding.favicon, branding.logo, branding.cover, shared.stylesheet, shared.script, contentsScript, hasSitemap)
		if err != nil {
			return fmt.Errorf("failed to describe the site: %w", err)
		}
		utils.ForEach(len(flatPages), func(i int) { keys[i] = pageKey(key, flatPages[i]) })
		reused = g.reusedPages(assets, flatPages, keys, engine)
	}
	g.ReusedPages = 0
	for _, record := range reused {
		if record != nil {
			g.ReusedPages++
		}
	}
	if g.LinkContent != nil {
		utils.ForEach(len(flatPages), func(i int) {
			if reused[i] == nil {
				flatPages[i].Content = g.LinkContent(flatPages[i].Filename, flatPages[i].Content)
			}
		})
	}

	// Typeset every formula now, as the ePub and single-file HTML do. The site
	// used to fetch KaTeX from a CDN in the reader's browser: offline and
	// strict-CSP readers got raw LaTeX, everyone else a reflow once it ran.
	// The stylesheet and the fonts the formulas use ship as site assets.
	math, err := renderSiteMath(flatPages, reused, assets, g.readingShare, g.Draft, g.MathCache)
	if err != nil {
		return err
	}
	katexStylesheet := math.stylesheet
	g.Unfinished = nil
	for _, i := range math.left {
		g.Unfinished = append(g.Unfinished, flatPages[i].Filename)
	}

	// Render every page. Each page's extracted content is kept so the search
	// index below can reuse it instead of re-scanning the original: before
	// extraction the HTML still carries every image inline as base64, and
	// stripping tags from that is the same work over a string orders of
	// magnitude larger, for an identical result (the base64 lives inside an
	// <img> tag and is discarded either way).
	//
	// Downloads that cannot be published are reported in the book's order.
	extracted := make([]string, len(flatPages))
	reports := make([]pageReport, len(flatPages))
	err = forEachPage(flatPages, func(i int) (err error) {
		if reused[i] == nil {
			extracted[i], err = g.pageContent(assets, flatPages[i], flatPages[i].Filename, &reports[i])
		}
		return err
	})
	if err != nil {
		return err
	}
	for i, page := range flatPages {
		for _, issue := range reports[i].unpublished {
			g.AttachmentIssue(page.SourcePath, issue)
		}
	}
	bodyLinks := readerBodyLinks(flatPages, extracted, false, g.ReadingPreview && !g.ReadingFile)
	linkTitles := pageLinkTitles(g.Chapters)
	headTitles := pageHeadTitles(g.Chapters)
	pageHashes := make([]string, len(flatPages))
	// Pages are independent once their content is extracted, so they are
	// rendered and written in parallel: a 300-chapter book spent most of a
	// rebuild here, one page at a time, and the desktop app rebuilds the book
	// on every save.
	sections := chapterSections(g.Chapters)
	err = forEachPage(flatPages, func(i int) error {
		page := flatPages[i]
		if reused[i] != nil {
			pageHashes[i] = reused[i].Page
			return nil
		}
		pageContent := extracted[i]
		// Formulas are left out of the search index: KaTeX markup is the
		// glyphs, a MathML twin and the LaTeX source, none of it words.
		extracted[i] = stripKaTeX(pageContent)
		if g.Draft {
			extracted[i] = undrawnDiagram.ReplaceAllString(extracted[i], "")
		}
		// The home page below always supplies the final index.html.
		if page.Filename == "index.html" {
			return nil
		}
		var prevLink, nextLink, prevTitle, nextTitle string
		if i > 0 {
			prevLink = flatPages[i-1].Filename
			prevTitle = pageTurnTitle(flatPages[i-1], linkTitles)
		}
		if i < len(flatPages)-1 {
			nextLink = flatPages[i+1].Filename
			nextTitle = pageTurnTitle(flatPages[i+1], linkTitles)
		}

		sitemapLink := ""
		if hasSitemap {
			sitemapLink = relativeSiteHref(page.Filename, "sitemap.xml")
		}
		// index.html also serves the first chapter. Pointing that
		// chapter's own URL at the site root keeps the two from competing for
		// the same search result.
		canonical := g.canonicalURL(page.Filename)
		if i == 0 {
			canonical = g.canonicalURL("")
		}
		sidebarHTML := g.pageSidebar(page.Filename, contentsScript != "")
		startsWithTitle := page.TitleAnchor == "" && contentStartsWithTitle(pageContent, page.Title)
		if g.ReadingPreview {
			pageContent = withReaderProperties(pageContent, readerPropertiesHTML(page.Markdown, ui.Properties), startsWithTitle)
		}
		data := pageData{
			SiteTitle:        g.Meta.Title,
			BookVersion:      g.Meta.Version,
			SiteSubtitle:     g.Meta.Subtitle,
			SiteDescription:  g.Meta.Description,
			Author:           g.Meta.Author,
			Language:         g.Meta.Language,
			UILanguage:       uiLanguageOverride,
			UI:               ui,
			ThemeName:        g.Meta.Theme,
			ThemeDescription: g.Meta.ThemeDescription,
			PageTitle:        page.Title,
			PageNumber:       page.Number,
			TitleAnchor:      page.TitleAnchor,
			ReaderSource:     readerSourcePath(page.SourcePath),
			Description:      extractDescription(extracted[i]),
			Breadcrumbs:      resolveBreadcrumbs(g.buildBreadcrumbs(g.Chapters, page.Filename), page.Filename),
			Content:          pageContent,
			SidebarHTML:      sidebarHTML,
			HomeLink:         relativeSiteHref(page.Filename, "index.html"),
			SitemapLink:      sitemapLink,
			PrevLink:         relativeSiteHref(page.Filename, prevLink),
			PrevTitle:        prevTitle,
			NextLink:         relativeSiteHref(page.Filename, nextLink),
			NextTitle:        nextTitle,
			EditLink:         g.editPageLink(page),
			StylesheetLink:   relativeSiteHref(page.Filename, shared.stylesheet),
			KaTeXStylesheet:  relativeSiteHref(page.Filename, katexStylesheet),
			ScriptLink:       relativeSiteHref(page.Filename, shared.script),
			ActiveFile:       page.Filename,
			ChapterFiles:     sections[page.Filename],
			HeadTitle:        siteHeadTitle(headTitles[page.Filename], g.Meta.Title),
			CanonicalURL:     canonical,
			TotalPages:       len(flatPages),
			CurrentPage:      i + 1,
			ShowTitle:        !startsWithTitle,
		}
		data.ContentsLink = relativeSiteHref(page.Filename, contentsScript)
		g.applyBranding(&data, branding, page.Filename)

		var buf strings.Builder
		if err := tmpl.Execute(&buf, data); err != nil {
			return fmt.Errorf("failed to render page %s: %w", page.Filename, err)
		}

		if g.recordsPages() {
			pageHashes[i] = contentHash([]byte(buf.String()))
		}
		return assets.writePage(page.Filename, []byte(buf.String()))
	})
	if err != nil {
		return err
	}

	// Generate index.html as a full first-chapter page so the SPA loads instantly
	// at the site root without an HTTP redirect flicker.  The SPA router takes
	// over from there for subsequent navigation.
	var indexHTML string
	if len(flatPages) > 0 {
		firstPage := flatPages[0]
		firstPage.Content = linkrewrite.RebaseSitePageLinks(firstPage.Content, firstPage.Filename, "index.html")
		// index.html repeats the first chapter, so its images need extracting
		// relative to the site root as well (the assets are already written;
		// this only rewrites the references).
		// Its missing downloads have been reported with the chapter's own page.
		firstContent, err := g.pageContent(assets, firstPage, "index.html", &pageReport{})
		if err != nil {
			return err
		}
		// index.html shows the first chapter content with the sidebar active on
		// that chapter.  The "previous" nav link is omitted; "next" points to
		// the second page when it exists.
		var nextLink, nextTitle string
		if len(flatPages) > 1 {
			nextLink = flatPages[1].Filename
			nextTitle = pageTurnTitle(flatPages[1], linkTitles)
		}
		firstStartsWithTitle := firstPage.TitleAnchor == "" && contentStartsWithTitle(firstContent, firstPage.Title)
		firstDescription := firstNonEmpty(g.Meta.Description, extractDescription(stripKaTeX(firstContent)))
		if g.ReadingPreview {
			firstContent = withReaderProperties(firstContent, readerPropertiesHTML(firstPage.Markdown, ui.Properties), firstStartsWithTitle)
		}
		idxSitemapLink := ""
		if hasSitemap {
			idxSitemapLink = "sitemap.xml"
		}
		idxData := pageData{
			SharedOutputDir:  g.SharedOutputDir,
			SiteTitle:        g.Meta.Title,
			BookVersion:      g.Meta.Version,
			SiteSubtitle:     g.Meta.Subtitle,
			SiteDescription:  g.Meta.Description,
			Author:           g.Meta.Author,
			Language:         g.Meta.Language,
			UILanguage:       uiLanguageOverride,
			UI:               ui,
			ThemeName:        g.Meta.Theme,
			ThemeDescription: g.Meta.ThemeDescription,
			PageTitle:        firstPage.Title,
			PageNumber:       firstPage.Number,
			TitleAnchor:      firstPage.TitleAnchor,
			ReaderSource:     readerSourcePath(firstPage.SourcePath),
			Description:      firstDescription,
			Breadcrumbs:      nil,
			Content:          firstContent,
			SidebarHTML:      g.pageSidebar("index.html", contentsScript != ""),
			HomeLink:         "index.html",
			SitemapLink:      idxSitemapLink,
			NextLink:         relativeSiteHref("index.html", nextLink),
			NextTitle:        nextTitle,
			EditLink:         g.editPageLink(firstPage),
			StylesheetLink:   shared.stylesheet,
			KaTeXStylesheet:  katexStylesheet,
			ScriptLink:       shared.script,
			ActiveFile:       "index.html",
			NavFile:          firstPage.Filename,
			ChapterFiles:     sections[firstPage.Filename],
			// The site root is the book, not its first chapter: titling it
			// "Preface - My Book" wastes the most valuable search result.
			HeadTitle:    siteHeadTitle("", g.Meta.Title),
			CanonicalURL: g.canonicalURL(""),
			TotalPages:   len(flatPages),
			CurrentPage:  1,
			ShowTitle:    !firstStartsWithTitle,
		}
		idxData.ContentsLink = contentsScript
		g.applyBranding(&idxData, branding, "index.html")
		var buf strings.Builder
		if err := tmpl.Execute(&buf, idxData); err != nil {
			return fmt.Errorf("failed to render index.html: %w", err)
		}
		indexHTML = buf.String()
	} else {
		indexHTML = `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>` +
			template.HTMLEscapeString(g.Meta.Title) +
			`</title></head><body><p>No chapters available.</p></body></html>`
	}
	if err := assets.writeFile(filepath.Join(outputDir, "index.html"), []byte(indexHTML)); err != nil {
		return fmt.Errorf("failed to write index.html: %w", err)
	}
	// Generate sitemap.xml for search engine indexing.  The sitemap protocol
	// requires fully-qualified URLs, so the file is only written when the
	// public base URL of the site is configured via output.site_url.
	if len(flatPages) > 0 && hasSitemap {
		var sm strings.Builder
		sm.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
		sm.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
		// <loc> is the same string the page declares as canonical and og:url.
		// The root serves the first chapter, so it shares that page's date.
		fmt.Fprintf(&sm, "  <url><loc>%s</loc>%s<priority>1.0</priority></url>\n",
			template.HTMLEscapeString(g.canonicalURL("")), g.sitemapLastMod(flatPages[0]))
		for i, page := range flatPages {
			// The first chapter is what index.html serves, so listing its own
			// URL as well would submit the same page to crawlers twice.
			if i == 0 {
				continue
			}
			fmt.Fprintf(&sm, "  <url><loc>%s</loc>%s</url>\n",
				template.HTMLEscapeString(g.canonicalURL(page.Filename)), g.sitemapLastMod(page))
		}
		sm.WriteString("</urlset>\n")
		if err := assets.writeFile(filepath.Join(outputDir, "sitemap.xml"), []byte(sm.String())); err != nil {
			return fmt.Errorf("failed to write sitemap.xml: %w", err)
		}
	} else if len(flatPages) > 0 {
		slog.Debug("Skipping sitemap.xml: output.site_url is not configured")
	}

	// Generate a 404 fallback page (served automatically by GitHub Pages,
	// Netlify, and similar hosts for unknown URLs).
	if !g.readingShare {
		if err := g.generate404(assets); err != nil {
			return err
		}
		if err := g.writeHostingFiles(assets, hasSitemap && len(flatPages) > 0); err != nil {
			return err
		}
		if !g.ReadingPreview {
			if err := g.writeSiteInfo(assets, flatPages, branding); err != nil {
				return err
			}
		}
	}

	if g.ReadingPreview && !g.ReadingFile {
		contents, err := json.Marshal(readerContentsManifest{
			Title:    g.Meta.Title,
			Subtitle: g.Meta.Subtitle,
			Author:   g.Meta.Author,
			Chapters: readerContentsEntries(sidebarChapters(g.Chapters, g.Meta.Title), 0),

			Provisional: g.Provisional,
		})
		if err != nil {
			return fmt.Errorf("failed to marshal reader contents: %w", err)
		}
		if err := assets.writeFile(filepath.Join(outputDir, "reader-contents.json"), contents); err != nil {
			return fmt.Errorf("failed to write reader-contents.json: %w", err)
		}
	}

	// Generate search-index.json for client-side full-text search.
	if len(flatPages) > 0 {
		// Each page's entries are computed in parallel, then joined in page
		// order so the index is the same from build to build.
		parts, counts := make([]searchPart, len(flatPages)), make([]int, len(flatPages))
		utils.ForEach(len(flatPages), func(i int) {
			page := flatPages[i]
			if old := reused[i]; old != nil {
				parts[i] = searchPart{json: old.search}
				counts[i] = 1 + countHeadings(page.Headings)
				return
			}
			crumbs := g.buildBreadcrumbs(g.Chapters, page.Filename)
			var pathParts []string
			for _, c := range crumbs {
				if c.Filename != page.Filename {
					pathParts = append(pathParts, c.Title)
				}
			}
			pathStr := strings.Join(pathParts, " > ")
			var links []readerBodyLink
			if g.ReadingPreview && !g.ReadingFile {
				links = bodyLinks[i]
			}
			own := appendSearchEntries(nil, page, extracted[i], pathStr, links)
			if g.ReadingPreview {
				own[0].Source = readerSourcePath(page.SourcePath)
			}
			parts[i] = searchPart{entries: own}
			counts[i] = len(own)
		})
		index, from, err := joinSearchParts(parts, counts)
		if err != nil {
			return fmt.Errorf("failed to marshal search index: %w", err)
		}
		if err := assets.writeFile(filepath.Join(outputDir, "search-index.json"), index); err != nil {
			return fmt.Errorf("failed to write search-index.json: %w", err)
		}
		// Browsers can load a local classic script but block fetch() from file URLs.
		// The desktop reading preview uses the JSON through its native bridge.
		if !g.readingShare && !g.ReadingPreview {
			script := bytes.Join([][]byte{[]byte("window.__mdpressOfflineSearchIndex = "), index, []byte(";\n")}, nil)
			if err := assets.writeFile(filepath.Join(outputDir, "search-index.js"), script); err != nil {
				return fmt.Errorf("failed to write search-index.js: %w", err)
			}
		}
		if g.recordsPages() {
			records := pageRecords{Engine: engine, Search: contentHash(index)}
			for i, page := range flatPages {
				if i == 0 || pageHashes[i] == "" || math.failed[i] || reports[i].ownFiles {
					continue
				}
				images, links := reports[i].images, ""
				if reused[i] != nil {
					images, links = reused[i].Images, reused[i].Links
				}
				records.Pages = append(records.Pages, pageRecord{File: page.Filename, Key: keys[i], Page: pageHashes[i], Links: links, Images: images,
					Math: math.classes[i], From: from[i], To: from[i] + len(parts[i].json)})
			}
			if err := g.keepRecords(assets, records, reused); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *SiteGenerator) pageContent(assets *assetExtractor, page SiteChapter, pageFilename string, report *pageReport) (string, error) {
	if g.readingShare {
		return page.Content, nil
	}
	return assets.pageContent(page, pageFilename, g.BookRoot, report)
}

// flattenChapters expands nested chapters into a flat list.
func (g *SiteGenerator) flattenChapters(chapters []SiteChapter) []SiteChapter {
	var result []SiteChapter
	for _, ch := range chapters {
		flat := ch
		flat.Children = nil
		result = append(result, flat)
		if len(ch.Children) > 0 {
			result = append(result, g.flattenChapters(ch.Children)...)
		}
	}
	return result
}

// breadcrumb represents a navigation breadcrumb segment, containing the title
// and filename for one level in the breadcrumb trail.
type breadcrumb struct {
	Title    string
	Filename string
}

// pageData contains all the information needed to render a single page of the site,
// including site metadata, page content, navigation elements, and styling.
type pageData struct {
	SharedOutputDir  bool
	ReadingShare     bool
	ReadingPreview   bool
	NativeSidebar    bool
	ReadingFile      bool
	ReaderSource     string
	BookVersion      string
	SiteTitle        string
	SiteSubtitle     string
	SiteDescription  string
	Author           string
	Language         string
	ThemeName        string
	ThemeDescription string
	PageTitle        string
	PageNumber       string
	TitleAnchor      string
	Description      string // First ~160 chars of plain text for meta description.
	Breadcrumbs      []breadcrumb
	Content          string
	SidebarHTML      string
	HomeLink         string
	SitemapLink      string
	PrevLink         string
	PrevTitle        string
	NextLink         string
	NextTitle        string
	EditLink         string // "Edit this page" URL; empty disables the link.
	// StylesheetLink and ScriptLink point at the shared assets/ files, relative
	// to this page.
	StylesheetLink string
	ScriptLink     string
	// KaTeXStylesheet links the packaged KaTeX stylesheet when the book has
	// a formula anywhere; every page links it so client-side navigation into
	// a page with math finds it already loaded.
	KaTeXStylesheet string
	ActiveFile      string
	// NavFile is the chapter filename the sidebar should highlight. It differs
	// from ActiveFile only on index.html, which re-serves the first chapter.
	NavFile string
	// ChapterFiles is a JSON list of the pages that make up this page's
	// chapter, for reading them on in two facing pages (site_sections.go).
	ChapterFiles string
	// HeadTitle is the full <title>/og:title text.
	HeadTitle string
	// OGImageURL is the absolute image URL for social-share cards (og:image).
	// Link previews on Slack, X and chat apps show a bare text card without
	// one, while every comparable generator ships an image when it has one.
	// Empty when no image can be resolved to an absolute URL, in which case
	// the template omits the tag rather than emitting a relative URL that
	// crawlers reject.
	OGImageURL string
	// CanonicalURL is the absolute URL crawlers should treat as this page's
	// address. Empty when output.site_url is not configured.
	CanonicalURL string
	TotalPages   int
	CurrentPage  int
	ShowTitle    bool // true when Content lacks an <h1>, so the template should insert one.

	// Branding, resolved to hrefs relative to this page.
	FaviconHref string // empty falls back to IconEmoji
	IconEmoji   string
	LogoHref    string // empty renders no sidebar logo
	Copyright   string
	// FooterHTML is a custom footer line, emitted as raw HTML. When empty,
	// ShowDefaultFooter decides whether the "Built with mdPress" line appears,
	// which it does on the last page of the book.
	FooterHTML        string
	ShowDefaultFooter bool
	ShowThemeBadge    bool
	// The host's own markup, emitted as raw HTML.
	HeadHTML         string
	SidebarExtraHTML string
	MenuHTML         string
	// StructuredData is the page's JSON-LD script elements.
	StructuredData string
	// ContentsLink is the script holding the whole menu, when SidebarHTML
	// leaves parts of it out.
	ContentsLink string

	// UILanguage is set when the interface uses a different language from the book.
	UILanguage string
	UI         i18n.UI
}

func readerSourcePath(source string) string {
	if source == "" || !filepath.IsLocal(source) {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(source))
}

// searchEntry is one record of search-index.json.
//
// A page record carries the page's text (t, f, x, p). A heading record only
// points into its page's record: i is that record's index, h the heading's
// fragment, and o/e the UTF-16 offsets of its section in the page text (the
// unit JavaScript strings are indexed in). The browser rebuilds f, p and x
// from them when the index loads. Heading records used to repeat up to 500
// characters of page text each, which made them 62% of the file.
type searchEntry struct {
	Title    string           `json:"t"`
	Number   string           `json:"n,omitempty"` // optional prefix as printed in the contents
	Filename string           `json:"f,omitempty"`
	Text     string           `json:"x,omitempty"`
	Path     string           `json:"p,omitempty"`
	Source   string           `json:"s,omitempty"`
	Links    []readerBodyLink `json:"l,omitempty"`
	Tags     []string         `json:"g,omitempty"`
	// Heading records only.
	Page     *int   `json:"i,omitempty"`
	Fragment string `json:"h,omitempty"`
	Start    int    `json:"o,omitempty"`
	End      int    `json:"e,omitempty"`
	// On a heading record, the heading defines a glossary term; on a page
	// record, the page is the book's generated glossary.
	GlossaryTerm bool `json:"d,omitempty"`
	// On a project page record, the terms of a glossary note.
	Terms []GlossaryEntry `json:"k,omitempty"`
}

// countHeadings counts the records appendSearchEntries adds for headings.
func countHeadings(items []SiteNavHeading) int {
	count := 0
	for _, item := range items {
		if item.ID != "" {
			count++
		}
		count += countHeadings(item.Children)
	}
	return count
}

func appendSearchEntries(entries []searchEntry, page SiteChapter, body, path string, links []readerBodyLink) []searchEntry {
	pageIndex := len(entries)
	entries = append(entries, searchEntry{Title: page.Title, Number: page.Number, Filename: page.Filename, Path: path, Links: links,
		GlossaryTerm: page.Glossary})
	var walk func([]SiteNavHeading)
	walk = func(items []SiteNavHeading) {
		for _, item := range items {
			if item.ID != "" {
				entries = append(entries, searchEntry{Title: item.Title, Page: &pageIndex, Fragment: item.ID, GlossaryTerm: item.GlossaryTerm})
			}
			walk(item.Children)
		}
	}
	walk(page.Headings)
	entries[pageIndex].Text = searchText(body, entries[pageIndex+1:])
	return entries
}

// Filter rendered fenced and indented examples while retaining inline code
// labels, which often name a concept in the middle of prose.
var knowledgeCodeBlock = regexp.MustCompile(`(?is)<pre\b[^>]*>.*?</pre\s*>`)

// WriteProjectKnowledgeIndex writes the same compact text and heading data as
// the reader index, with paths and authored links scoped to local notes.
func WriteProjectKnowledgeIndex(output io.Writer, pages []SiteChapter, tagsByFile map[string][]string, partial bool) error {
	bodies := make([]string, len(pages))
	for i, page := range pages {
		bodies[i] = page.Content
	}
	links := readerBodyLinks(pages, bodies, true, true)
	entries := make([]searchEntry, 0, len(pages))
	for i, page := range pages {
		position := len(entries)
		body := knowledgeCodeBlock.ReplaceAllString(stripKaTeX(page.Content), " ")
		entries = appendSearchEntries(entries, page, body, "", links[i])
		entries[position].Tags = tagsByFile[page.Filename]
		entries[position].Terms = page.GlossaryEntries
	}
	return json.NewEncoder(output).Encode(struct {
		Entries []searchEntry `json:"entries"`
		Partial bool          `json:"partial"`
	}{entries, partial})
}

// forEachPage calls render for every page index across a few workers and
// returns the error of the earliest page that failed. Later pages are skipped
// once one fails. Pages that share a file are rendered in order, as before,
// so the last of them is the one written.
func forEachPage(pages []SiteChapter, render func(i int) error) error {
	workers := min(runtime.GOMAXPROCS(0), 8, len(pages))
	if workers > 1 && !uniquePageFiles(pages) {
		workers = 1
	}
	if workers <= 1 {
		for i := range pages {
			if err := render(i); err != nil {
				return err
			}
		}
		return nil
	}
	errs := make([]error, len(pages))
	var (
		next   atomic.Int64
		failed atomic.Bool
		wg     sync.WaitGroup
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !failed.Load() {
				i := int(next.Add(1) - 1)
				if i >= len(pages) {
					return
				}
				if errs[i] = render(i); errs[i] != nil {
					failed.Store(true)
				}
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func uniquePageFiles(pages []SiteChapter) bool {
	seen := make(map[string]bool, len(pages))
	for _, page := range pages {
		// macOS and Windows disks ignore case, so GLOSSARY.html and the
		// generated glossary.html are one file there.
		name := strings.ToLower(filepath.ToSlash(filepath.Clean(page.Filename)))
		if seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// relativeSiteHref returns a href for target computed relative to the page at
// fromFile.  Both arguments are slash-separated paths from the site root.
// Relative hrefs keep the generated site fully relocatable: it works when
// served from a subdirectory (e.g. a GitHub Pages project site at
// https://user.github.io/repo/) and when opened directly via file://.  The
// SPA router rewrites the static sidebar links to absolute URLs at load time
// so they stay correct after client-side navigation changes the browser URL.
// Uses the path package (not filepath) since these are URL paths.
func relativeSiteHref(fromFile, target string) string {
	if target == "" {
		return ""
	}
	target = path.Clean(strings.TrimPrefix(target, "/"))
	fromDir := path.Dir(path.Clean(strings.TrimPrefix(fromFile, "/")))
	if fromDir == "." {
		return target
	}
	fromParts := strings.Split(fromDir, "/")
	targetParts := strings.Split(target, "/")
	// Skip the directory components shared by both paths, keeping at least
	// the target's final (file) component.
	common := 0
	for common < len(fromParts) && common < len(targetParts)-1 && fromParts[common] == targetParts[common] {
		common++
	}
	return strings.Repeat("../", len(fromParts)-common) + strings.Join(targetParts[common:], "/")
}

// siteBranding holds the project's branding resolved once per build, before
// any page is rendered. Hrefs are relative to the site root; applyBranding
// re-bases them for each page.
type siteBranding struct {
	favicon string
	logo    string
	cover   string
}

// resolveBranding copies the configured favicon and logo into the site's asset
// directory, so pages can reference real files.
func (g *SiteGenerator) resolveBranding(assets *assetExtractor) siteBranding {
	return siteBranding{
		favicon: g.iconAsset(assets),
		logo:    assets.BrandingAsset(g.BookRoot, g.Meta.Logo, "logo"),
		cover:   g.coverAsset(assets),
	}
}

// iconAsset publishes the site icon: the configured one, or a piece of the
// book's cover. Without either, the page has the emoji of its title.
func (g *SiteGenerator) iconAsset(assets *assetExtractor) string {
	if icon := assets.BrandingAsset(g.BookRoot, g.Meta.Favicon, "favicon"); icon != "" {
		return icon
	}
	if g.Meta.CoverFile == "" || g.ReadingPreview || g.readingShare {
		return ""
	}
	icon, err := bookicon.FromFile(g.Meta.CoverFile)
	if err != nil {
		slog.Debug("no site icon from the cover", slog.String("cover", g.Meta.CoverFile), slog.Any("error", err))
		return ""
	}
	sum := sha256.Sum256(icon.Data)
	name := "favicon-" + hex.EncodeToString(sum[:])[:16] + icon.Ext
	if _, err := assets.images.get(name, func() (string, error) { return name, assets.write(name, icon.Data, "") }); err != nil {
		slog.Warn("cannot write the site icon; ignoring it", slog.Any("error", err))
		return ""
	}
	return siteAssetDir + "/" + name
}

// applyBranding fills the branding fields of one page's data.
func (g *SiteGenerator) applyBranding(d *pageData, b siteBranding, pageFilename string) {
	d.ReadingShare = g.readingShare
	d.ReadingPreview = g.ReadingPreview
	d.NativeSidebar = g.ReadingPreview && g.NativeSidebar
	d.ReadingFile = g.ReadingFile
	d.FaviconHref = brandingHref(b.favicon, pageFilename)
	d.IconEmoji = bookicon.Emoji(g.Meta.Title)
	d.LogoHref = brandingHref(b.logo, pageFilename)
	d.OGImageURL = g.ogImageURL(firstNonEmpty(b.logo, b.cover))
	if !g.readingShare && !g.ReadingPreview {
		d.HeadHTML = strings.TrimSpace(g.Meta.HeadHTML)
		d.SidebarExtraHTML = strings.TrimSpace(g.Meta.SidebarHTML)
		d.MenuHTML = strings.TrimSpace(g.Meta.MenuHTML)
		d.StructuredData = g.structuredData(*d)
	}
	d.Copyright = strings.TrimSpace(g.Meta.Copyright)
	d.ShowThemeBadge = g.Meta.ShowThemeBadge
	if g.Meta.FooterHTML == nil {
		// Once, at the end of the book, as printers have it.
		d.ShowDefaultFooter = !g.ReadingPreview && d.CurrentPage == d.TotalPages
		return
	}
	// Configured, possibly to the empty string, which means "no footer line".
	d.FooterHTML = strings.TrimSpace(*g.Meta.FooterHTML)
}

// brandingHref re-bases a site-root-relative branding href for the page at
// pageFilename, leaving external and site-absolute references untouched.
func brandingHref(ref, pageFilename string) string {
	if ref == "" || utils.IsExternalAssetRef(ref) {
		return ref
	}
	return relativeSiteHref(pageFilename, ref)
}

func resolveBreadcrumbs(crumbs []breadcrumb, fromFile string) []breadcrumb {
	if len(crumbs) == 0 {
		return nil
	}
	out := make([]breadcrumb, len(crumbs))
	for i, crumb := range crumbs {
		out[i] = breadcrumb{
			Title:    crumb.Title,
			Filename: relativeSiteHref(fromFile, crumb.Filename),
		}
	}
	return out
}

// editSourcePath returns the markdown source path used for the
// "edit this page" link.  It prefers the chapter's explicit SourcePath and
// falls back to deriving one from the page filename, mirroring how page
// filenames are produced from sources (index.html -> README.md).
func editSourcePath(ch SiteChapter) string {
	if ch.SourcePath != "" {
		return ch.SourcePath
	}
	f := strings.TrimPrefix(ch.Filename, "/")
	if f == "" || !strings.HasSuffix(f, ".html") {
		return ""
	}
	if path.Base(f) == "index.html" {
		dir := path.Dir(f)
		if dir == "." {
			return "README.md"
		}
		return dir + "/README.md"
	}
	return strings.TrimSuffix(f, ".html") + ".md"
}

// editPageLink joins the configured edit base URL with the chapter's markdown
// source path.  It returns "" when edit links are not configured or the
// source path cannot be determined.
func (g *SiteGenerator) editPageLink(ch SiteChapter) string {
	base := strings.TrimSpace(g.Meta.EditBase)
	if base == "" {
		return ""
	}
	src := editSourcePath(ch)
	if src == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(src, "/")
}

// pageHeadTitles returns, by output file name, the page part of each page's
// <title>. It is the page's own title unless another page has the same one:
// every chapter's "Summary" page used to be titled "Summary - Book", which
// told a reader nothing in a tab, the history or a link preview. A duplicated
// title is then followed by its parent chapter's, the same way the book title
// follows it. A top-level duplicate has no parent to tell it apart and keeps
// its title.
func pageHeadTitles(chapters []SiteChapter) map[string]string {
	return distinctTitles(chapters, func(ch, parent SiteChapter) string {
		return strings.TrimSpace(ch.Title) + " - " + strings.TrimSpace(parent.Title)
	})
}

// distinctTitles returns each page's own title by output file name, or what
// qualify makes of it and its parent when another page has the same title.
func distinctTitles(chapters []SiteChapter, qualify func(ch, parent SiteChapter) string) map[string]string {
	count := map[string]int{}
	var countTitles func([]SiteChapter)
	countTitles = func(chs []SiteChapter) {
		for _, ch := range chs {
			count[strings.TrimSpace(ch.Title)]++
			countTitles(ch.Children)
		}
	}
	countTitles(chapters)

	titles := map[string]string{}
	var walk func([]SiteChapter, SiteChapter)
	walk = func(chs []SiteChapter, parent SiteChapter) {
		parentTitle := strings.TrimSpace(parent.Title)
		for _, ch := range chs {
			title := strings.TrimSpace(ch.Title)
			if _, seen := titles[ch.Filename]; !seen {
				if title != "" && count[title] > 1 && parentTitle != "" && parentTitle != title {
					titles[ch.Filename] = qualify(ch, parent)
				} else {
					titles[ch.Filename] = title
				}
			}
			walk(ch.Children, ch)
		}
	}
	walk(chapters, SiteChapter{})
	return titles
}

// chapterMark matches the number an author wrote at the start of a chapter
// title, as in "第八章：多智能体协作" or "Chapter 8: Agents".
var chapterMark = regexp.MustCompile(`^(第\s*[0-9０-９一二三四五六七八九十百零〇两]+\s*[章部篇编回讲课]|(?i:chapter|part|appendix)\s+[0-9A-Za-z]+)(?:[\s:：.、—-]|$)`)

// pageLinkTitles returns, by output file name, the title a link to the page
// shows away from the sidebar. There, every chapter's "Summary" reads the same,
// so a repeated title follows its chapter: "Chapter 8 · Summary". The chapter's
// number is enough when it has one, and keeps the link short.
func pageLinkTitles(chapters []SiteChapter) map[string]string {
	return distinctTitles(chapters, func(ch, parent SiteChapter) string {
		if ch.Number != "" {
			return strings.TrimSpace(ch.Title) // The number already tells it apart.
		}
		name := parent.Number
		if name == "" {
			name = strings.TrimSpace(parent.Title)
			if mark := chapterMark.FindStringSubmatch(name); mark != nil {
				name = mark[1]
			}
		}
		return name + " · " + strings.TrimSpace(ch.Title)
	})
}

// pageTurnTitle is the title shown on a previous or next link.
func pageTurnTitle(page SiteChapter, linkTitles map[string]string) string {
	if page.Number == "" && linkTitles[page.Filename] != "" {
		return linkTitles[page.Filename]
	}
	return numberedTitle(page)
}

// numberedTitle returns a chapter's title with its generated number in front.
func numberedTitle(ch SiteChapter) string {
	if ch.Number == "" {
		return ch.Title
	}
	return ch.Number + " " + ch.Title
}

// siteHeadTitle builds the text used for both <title> and og:title.  A page
// title is prefixed to the book title; an empty page title (the site root)
// yields the book title alone.
func siteHeadTitle(pageTitle, siteTitle string) string {
	pageTitle = strings.TrimSpace(pageTitle)
	if pageTitle == "" || pageTitle == siteTitle {
		return siteTitle
	}
	if siteTitle == "" {
		return pageTitle
	}
	return pageTitle + " - " + siteTitle
}

// canonicalURL returns the absolute URL that a page should declare as
// canonical.  An empty filename means the site root.  It returns "" when
// output.site_url is not configured: a self-referencing relative canonical
// link tells a crawler nothing, and a wrong absolute one is worse than none.
// ogImageURL resolves the configured logo to the absolute URL og:image
// requires. A logo configured as a full URL is used as-is; one copied into the
// site's asset directory can only be made absolute when output.site_url is
// set, and og:image is omitted otherwise -- crawlers ignore relative values,
// so emitting one would only look like it works.
func (g *SiteGenerator) ogImageURL(logo string) string {
	logo = strings.TrimSpace(logo)
	if logo == "" {
		return ""
	}
	if strings.HasPrefix(logo, "http://") || strings.HasPrefix(logo, "https://") {
		return logo
	}
	return g.canonicalURL(strings.TrimPrefix(logo, "/"))
}

func (g *SiteGenerator) canonicalURL(filename string) string {
	base := strings.TrimRight(strings.TrimSpace(g.Meta.SiteURL), "/")
	if base == "" {
		return ""
	}
	filename = strings.TrimPrefix(filename, "/")
	if filename == "" || filename == "index.html" {
		return base + "/"
	}
	return base + "/" + escapeURLPath(filename)
}

// sitemapLastMod returns the <lastmod> element for a page, or "" to omit it.
//
// It used to be the build date for every page, so each rebuild told crawlers
// the whole site had changed and two builds of the same sources differed.
// SOURCE_DATE_EPOCH wins when set (reproducible builds); otherwise the date is
// when the page's Markdown source last changed. A page with no source on disk
// (the generated glossary) gets no <lastmod>, which the protocol allows,
// rather than a date that is not true.
func (g *SiteGenerator) sitemapLastMod(page SiteChapter) string {
	const element = "<lastmod>%s</lastmod>"
	if t, ok := sourceDateEpoch(); ok {
		return fmt.Sprintf(element, t.Format("2006-01-02"))
	}
	src := strings.TrimSpace(page.SourcePath)
	if src == "" || g.BookRoot == "" {
		return ""
	}
	if !filepath.IsAbs(src) {
		src = filepath.Join(g.BookRoot, filepath.FromSlash(src))
	}
	info, err := os.Stat(src)
	if err != nil || info.IsDir() {
		return ""
	}
	return fmt.Sprintf(element, info.ModTime().UTC().Format("2006-01-02"))
}

// escapeURLPath percent-encodes each segment of a slash-separated path the
// way RFC 3986 normalizes it (uppercase hex), so <link rel="canonical">,
// og:url and the sitemap's <loc> all name a CJK or spaced page with one
// byte-identical URL. They used to disagree: html/template encoded the
// canonical href itself while og:url and the sitemap shipped raw UTF-8, and
// crawlers treat the two spellings as different pages.
func escapeURLPath(p string) string {
	segments := strings.Split(p, "/")
	for i, segment := range segments {
		if decoded, err := url.PathUnescape(segment); err == nil {
			segment = decoded
		}
		segments[i] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}

// themeRootVars extracts the custom-property declarations from the first
// `:root { ... }` block of the site CSS.  The 404 page is standalone (it may
// be served at any URL depth, where the shared stylesheet would not resolve),
// but it still styles itself with var(--color-accent, …) — without these
// declarations every book's 404 page rendered in the same default blue.
func themeRootVars(css string) string {
	start := strings.Index(css, ":root")
	if start < 0 {
		return ""
	}
	open := strings.Index(css[start:], "{")
	if open < 0 {
		return ""
	}
	open += start
	closing := strings.Index(css[open:], "}")
	if closing < 0 {
		return ""
	}
	var out strings.Builder
	for _, line := range strings.Split(css[open+1:open+closing], "\n") {
		decl := strings.TrimSpace(line)
		if strings.HasPrefix(decl, "--") && strings.HasSuffix(decl, ";") {
			out.WriteString("  " + decl + "\n")
		}
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// generate404 writes a small standalone 404 page linking back to the site
// home.  Hosts serve this page for unknown URLs at any depth without
// redirecting, so a relative home link would resolve against the path that did
// not exist; the link is absolute, from output.site_url when configured and
// root-absolute otherwise.
func (g *SiteGenerator) generate404(assets *assetExtractor) error {
	homeLink := "/"
	if url := strings.TrimSpace(g.Meta.SiteURL); url != "" {
		homeLink = strings.TrimRight(url, "/") + "/"
	}
	tmpl, err := template.New("404").Funcs(template.FuncMap{
		"safeCSS": func(s string) template.CSS { return template.CSS(s) },
	}).Parse(site404Template)
	if err != nil {
		return fmt.Errorf("failed to parse 404 template: %w", err)
	}
	uiLanguage := g.uiLanguage()
	ui := i18n.UIFor(uiLanguage)
	data := struct {
		Language  string
		SiteTitle string
		Title     string
		HomeLink  string
		HomeLabel string
		Look      string
		ThemeVars string
	}{
		Language:  uiLanguage,
		SiteTitle: g.Meta.Title,
		Title:     ui.NotFoundTitle,
		HomeLink:  homeLink,
		HomeLabel: ui.NotFoundHome,
		Look:      webassets.LookCSS(),
		ThemeVars: themeRootVars(g.CSS),
	}
	var buf strings.Builder
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("failed to render 404.html: %w", err)
	}
	// An in-place build can leave earlier downloads beside the new site.
	if err := preserveStaticCopies(assets.outputDir, "", &assets.staticCopies); err != nil {
		return err
	}
	writeStaticCopies(&buf, assets.staticCopies)
	if err := assets.writeFile(filepath.Join(assets.outputDir, "404.html"), []byte(buf.String())); err != nil {
		return fmt.Errorf("failed to write 404.html: %w", err)
	}
	return nil
}

// writeHostingFiles emits the two files every static host wants but no book
// author thinks to write.  Without .nojekyll, GitHub Pages runs the source
// through Jekyll and silently drops anything whose name starts with an
// underscore; without robots.txt, crawlers never learn where the sitemap is.
// A file shipped in the project's static/ directory always wins, so these
// remain overridable.
func (g *SiteGenerator) writeHostingFiles(assets *assetExtractor, hasSitemap bool) error {
	if err := assets.writeSiteFileIfAbsent(filepath.Join(assets.outputDir, ".nojekyll"), nil); err != nil {
		return err
	}
	robots := "User-agent: *\nAllow: /\n"
	if hasSitemap {
		base := strings.TrimRight(strings.TrimSpace(g.Meta.SiteURL), "/")
		robots += "\nSitemap: " + base + "/sitemap.xml\n"
	}
	return assets.writeSiteFileIfAbsent(filepath.Join(assets.outputDir, "robots.txt"), []byte(robots))
}

// writeSiteFileIfAbsent writes content unless the path already exists, which
// happens when the project's static/ directory supplied its own copy.
func (assets *assetExtractor) writeSiteFileIfAbsent(path string, content []byte) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := assets.writeFile(path, content); err != nil { //nolint:gosec // G306: published site files must be world-readable
		return fmt.Errorf("failed to write %s: %w", filepath.Base(path), err)
	}
	return nil
}
