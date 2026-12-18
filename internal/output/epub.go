// epub.go generates EPUB 3 ebooks.
// The resulting .epub file is a ZIP archive containing XHTML, CSS, OPF metadata,
// and both EPUB 3 navigation and NCX files for wider reader compatibility.
package output

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/cover"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/internal/webassets"
	"github.com/yeasy/mdpress/pkg/utils"
)

// epubMermaidWarningOnce ensures the Mermaid degradation warning is logged
// only once.
var epubMermaidWarningOnce sync.Once

// epubLanguageWarningOnce ensures the rewritten-language warning is logged only
// once.
var epubLanguageWarningOnce sync.Once

// EpubMeta contains EPUB metadata.
type EpubMeta struct {
	Title          string
	Subtitle       string
	Author         string
	Language       string
	Version        string
	Description    string
	IncludeCover   bool
	CoverImagePath string
	// CoverBackground is the configured cover background color (may be empty).
	CoverBackground string
	// Publishing metadata. Reading systems and library software index these:
	// without them a book shows up with no publisher, no publication date and
	// no subjects in every catalog it lands in.
	Publisher string
	ISBN      string
	// Date is the publication date, ideally ISO 8601 (YYYY or YYYY-MM-DD).
	Date     string
	Rights   string
	Subjects []string
}

// EpubChapter stores one EPUB chapter.
type EpubChapter struct {
	Title       string
	TitleAnchor string // ID of the source heading replaced by the chapter title.
	ID          string
	Filename    string
	HTML        string // XHTML body content.
	SourceFile  string // Markdown path in the book, used to resolve chapter links.
	SourceDir   string // Source directory used to resolve relative asset paths.
	Glossary    bool   // Synthesized glossary appendix.
	// Section is the group label this chapter starts. Groups render in the
	// navigation document as non-linking span headings over a nested list.
	Section string
	// Depth is the chapter's nesting level (0 = top level). Reading systems
	// render the navigation document as a tree, so a book using `sections:`
	// needs this to keep its hierarchy instead of showing one flat list.
	Depth int
}

// EpubGenerator builds an EPUB file.
type EpubGenerator struct {
	meta     EpubMeta
	chapters []EpubChapter
	css      string
	// bookRoot is the containment base used when resolving relative image
	// paths. Images resolving inside this directory are packaged, even when
	// they live above an individual chapter's directory (e.g. a shared
	// ../images referenced from chapters in docs/). When empty, the common
	// ancestor of all chapter source directories is used instead.
	bookRoot string
	// imageRoot, when set, bounds images instead of bookRoot.
	imageRoot string
	// thm is the active document theme; when set the generator can derive
	// EPUB-appropriate CSS from it (reader-friendly, literal values).
	thm *theme.Theme
	// ctx bounds remote image downloads; nil means context.Background().
	ctx context.Context
	// rasterizeCover, when set, draws the default cover as a PNG.
	rasterizeCover CoverRasterizer
}

type epubAsset struct {
	ID        string
	Filename  string
	MediaType string
	Data      []byte
	// Synthesized marks a cover image mdPress generated itself rather than one
	// the book supplied.
	Synthesized bool
	// For a downloadable document the spine refers to its original bytes,
	// with an XHTML fallback for readers that cannot display that file type.
	FallbackID string
}

type epubAssetCollector struct {
	nextIndex int
	cache     map[string]*epubAsset
	// failedRemote remembers remote images that could not be downloaded. The
	// asset cache only holds successes, so a badge or hosted diagram repeated
	// across chapters otherwise paid DownloadImage's retry delay once per
	// reference.
	failedRemote map[string]bool
	// ctx bounds remote image downloads.
	ctx context.Context
}

// NewEpubGenerator creates an ePub generator.
func NewEpubGenerator(meta EpubMeta) *EpubGenerator {
	return &EpubGenerator{
		meta: meta,
	}
}

// SetCSS sets the user's custom CSS. It is appended after the generator's own
// theme-derived stylesheet when writing OEBPS/style.css so custom rules win.
func (g *EpubGenerator) SetCSS(css string) {
	g.css = css
}

// SetTheme sets the active document theme used to derive EPUB-appropriate
// styling. A nil theme leaves the explicitly set CSS as-is.
func (g *EpubGenerator) SetTheme(thm *theme.Theme) {
	g.thm = thm
}

// SetBookRoot sets the containment base directory used to resolve relative
// image paths. Relative images (including those above a chapter's own
// directory, such as a shared ../images) are packaged as long as they resolve
// inside this root. When unset, the common ancestor of all chapter source
// directories is used as the containment base.
func (g *EpubGenerator) SetBookRoot(root string) {
	g.bookRoot = root
}

// SetImageRoot lets chapters use images outside the book root, below dir: the
// languages of one project can share theirs.
func (g *EpubGenerator) SetImageRoot(dir string) { g.imageRoot = dir }

// SetContext bounds the remote image downloads Generate performs: once ctx
// is canceled (for example on Ctrl+C) in-flight transfers and pending retries
// stop and Generate returns ctx's error instead of waiting on the network.
func (g *EpubGenerator) SetContext(ctx context.Context) {
	g.ctx = ctx
}

// AddChapter appends a chapter.
func (g *EpubGenerator) AddChapter(ch EpubChapter) {
	g.chapters = append(g.chapters, ch)
}

// Generate writes the EPUB file to disk.
func (g *EpubGenerator) Generate(outputPath string) error {
	coverAsset, err := g.loadCoverImageAsset()
	if err != nil {
		return fmt.Errorf("load cover image: %w", err)
	}
	chapters, chapterAssets, err := g.collectChapterAssets()
	if err != nil {
		return fmt.Errorf("collect chapter assets: %w", err)
	}
	chapters = g.resolveNameCollisions(chapters, coverAsset, chapterAssets)
	rewriteEpubLinks(chapters)

	// Formulas are turned into finished markup before anything else looks at a
	// chapter, so the manifest, the stylesheet link, the asset list and the
	// XHTML validator all see what the reader will actually get.
	chapters = renderChapterMath(chapters)

	// The stylesheet and fonts that KaTeX's visual output is drawn with are
	// packaged inside the book, so the publication is self-contained the way
	// EPUB 3.3 expects. Only books that actually contain a formula pay for it.
	katexAssets, err := epubKaTeXAssets(chapters)
	if err != nil {
		return fmt.Errorf("package KaTeX runtime: %w", err)
	}

	// Every other backend creates its output directory; the EPUB writer used
	// to be the only one that did not, so `-o release/book.epub` failed with a
	// bare "no such file or directory" on a fresh checkout or CI runner.
	if err := utils.EnsureDir(filepath.Dir(outputPath)); err != nil {
		return fmt.Errorf("failed to create EPUB output directory: %w", err)
	}

	// Write to a temp file beside the target and rename it into place at the
	// end, so a failed build leaves the previous .epub intact instead of
	// truncating or deleting it.
	f, err := os.CreateTemp(filepath.Dir(outputPath), ".mdpress-tmp-*.epub")
	if err != nil {
		return fmt.Errorf("failed to create EPUB file: %w", err)
	}
	tmpPath := f.Name()
	// Safety-net cleanup: on error paths, close and remove the temp file.
	success := false
	fileClosed := false
	defer func() {
		if !success {
			if !fileClosed {
				f.Close() //nolint:errcheck
			}
			if removeErr := os.Remove(tmpPath); removeErr != nil && !os.IsNotExist(removeErr) {
				slog.Warn("Failed to remove partial EPUB", slog.String("path", tmpPath), slog.Any("error", removeErr))
			}
		}
	}()

	w := zip.NewWriter(f)
	writerClosed := false
	defer func() {
		if !writerClosed {
			w.Close() //nolint:errcheck // best-effort on error paths
		}
	}()

	// 1. mimetype must be the first file and must not be compressed.
	mimeWriter, err := w.CreateHeader(&zip.FileHeader{
		Name:   "mimetype",
		Method: zip.Store, // Uncompressed
	})
	if err != nil {
		return fmt.Errorf("failed to create mimetype header: %w", err)
	}
	if _, err := mimeWriter.Write([]byte("application/epub+zip")); err != nil {
		return fmt.Errorf("failed to write mimetype entry: %w", err)
	}

	// 2. META-INF/container.xml
	if err := writeZipFile(w, "META-INF/container.xml", containerXML); err != nil {
		return fmt.Errorf("failed to write container.xml: %w", err)
	}

	// 3. OEBPS/content.opf
	opf := g.generateOPF(chapters, coverAsset, chapterAssets, katexAssets)
	if err := writeZipFile(w, "OEBPS/content.opf", opf); err != nil {
		return fmt.Errorf("failed to write content.opf: %w", err)
	}

	// 4. EPUB 3 nav document.
	nav := g.generateNavDocument(chapters)
	if err := validateXHTML("OEBPS/nav.xhtml", nav); err != nil {
		return err
	}
	if err := writeZipFile(w, "OEBPS/nav.xhtml", nav); err != nil {
		return fmt.Errorf("failed to write nav.xhtml: %w", err)
	}

	// 5. NCX kept for broader reader compatibility.
	ncx := g.generateNCX(chapters)
	if err := writeZipFile(w, "OEBPS/toc.ncx", ncx); err != nil {
		return fmt.Errorf("failed to write toc.ncx: %w", err)
	}

	// 6. Optional generated title page.
	if g.meta.IncludeCover {
		coverPage := g.generateCoverPage(coverAsset)
		if err := validateXHTML("OEBPS/cover.xhtml", coverPage); err != nil {
			return err
		}
		if err := writeZipFile(w, "OEBPS/cover.xhtml", coverPage); err != nil {
			return fmt.Errorf("failed to write cover.xhtml: %w", err)
		}
	}

	// 7. Optional cover image asset.
	if coverAsset != nil {
		if strings.Contains(coverAsset.Filename, "..") || filepath.IsAbs(coverAsset.Filename) {
			return fmt.Errorf("invalid cover asset filename: %s", coverAsset.Filename)
		}
		if err := writeZipBinaryFile(w, "OEBPS/"+coverAsset.Filename, coverAsset.Data); err != nil {
			return fmt.Errorf("failed to write cover image asset: %w", err)
		}
	}
	for _, asset := range chapterAssets {
		// Reject asset filenames that could escape the OEBPS directory.
		if strings.Contains(asset.Filename, "..") || filepath.IsAbs(asset.Filename) {
			return fmt.Errorf("invalid asset filename: %s", asset.Filename)
		}
		if err := writeZipBinaryFile(w, "OEBPS/"+asset.Filename, asset.Data); err != nil {
			return fmt.Errorf("failed to write asset %s: %w", asset.Filename, err)
		}
	}

	for _, asset := range katexAssets {
		if err := writeZipBinaryFile(w, "OEBPS/"+asset.Filename, asset.Data); err != nil {
			return fmt.Errorf("failed to write KaTeX asset %s: %w", asset.Filename, err)
		}
	}

	// 8. OEBPS/style.css — the theme-derived reader stylesheet followed by the
	// user's custom CSS. Always written: even without a theme or custom CSS a
	// minimal reader-friendly stylesheet is shipped.
	if err := writeZipFile(w, "OEBPS/style.css", g.stylesheet()); err != nil {
		return fmt.Errorf("failed to write style.css: %w", err)
	}

	// 9. Chapter XHTML documents. Every document is built before any is
	// written, so links can be checked against the ids the whole book
	// actually carries.
	docs := make(map[string]string, len(chapters))
	renamedIDs := make(map[string]map[string]string, len(chapters))
	for _, ch := range chapters {
		// Reject chapter filenames that could escape the OEBPS directory.
		if strings.Contains(ch.Filename, "..") || filepath.IsAbs(ch.Filename) {
			return fmt.Errorf("invalid chapter filename: %s", ch.Filename)
		}
		// Restore only a removed heading. Normalizing it with the body keeps
		// numeric IDs XML-safe and updates both local and incoming links.
		if ch.TitleAnchor != "" {
			ch.HTML = fmt.Sprintf("<h1 id=\"%s\">%s</h1>\n", utils.EscapeXML(ch.TitleAnchor), utils.EscapeXML(ch.Title)) + ch.HTML
		}
		docs[ch.Filename], renamedIDs[ch.Filename] = g.wrapXHTML(ch.Title, ch.HTML)
	}
	docs = repairDanglingFragments(docs, renamedIDs)
	for _, ch := range chapters {
		xhtml := docs[ch.Filename]
		if err := validateXHTML("OEBPS/"+ch.Filename, xhtml); err != nil {
			return err
		}
		if err := writeZipFile(w, "OEBPS/"+ch.Filename, xhtml); err != nil {
			return fmt.Errorf("failed to write chapter %s: %w", ch.Filename, err)
		}
	}

	// Close the zip.Writer explicitly so we can check the error — the close
	// operation writes the central directory, and if it fails the .epub is
	// corrupt. On error paths the safety-net defer above removes the file.
	writerClosed = true // prevent double-close in deferred cleanup
	if err := w.Close(); err != nil {
		return fmt.Errorf("failed to finalize epub archive: %w", err)
	}
	closeErr := f.Close()
	fileClosed = true // prevent double-close in deferred cleanup
	if closeErr != nil {
		return fmt.Errorf("failed to close epub file: %w", closeErr)
	}
	// os.CreateTemp makes the file 0600; give it the mode os.Create would.
	if err := os.Chmod(tmpPath, 0o644); err != nil { //nolint:gosec // G302: a published book is meant to be readable
		return fmt.Errorf("failed to set EPUB file mode: %w", err)
	}
	if err := os.Rename(tmpPath, outputPath); err != nil {
		return fmt.Errorf("failed to move EPUB into place: %w", err)
	}

	success = true
	return nil
}

// rewriteEpubLinks uses the filenames actually published in the navigation
// document. A chapter named "Nav", for example, cannot own nav.xhtml.
func rewriteEpubLinks(chapters []EpubChapter) {
	targets := make(map[string]linkrewrite.Target, len(chapters))
	var glossary string
	for _, ch := range chapters {
		if ch.SourceFile != "" {
			targets[linkrewrite.NormalizePath(ch.SourceFile)] = linkrewrite.Target{PageFilename: ch.Filename}
		}
		if ch.Glossary {
			glossary = ch.Filename
		}
	}
	for i := range chapters {
		ch := &chapters[i]
		ch.HTML = linkrewrite.UnlinkUnresolved(linkrewrite.RewriteLinks(ch.HTML, ch.SourceFile, targets, linkrewrite.ModeEpub))
		if glossary != "" && !ch.Glossary {
			ch.HTML = linkrewrite.RewriteGlossaryLinks(ch.HTML, glossary, ch.TitleAnchor)
		}
	}
}

// resolveNameCollisions gives every chapter an archive name and a navigation id
// that nothing else in the package already uses.
//
// Chapter documents used to be named after their titles, so a book with a front-matter
// chapter called "Cover" or "Nav" wrote a second OEBPS/cover.xhtml or
// OEBPS/nav.xhtml into the archive. OCF forbids duplicate ZIP entries outright,
// and readers take the last one, so the generated navigation document was
// silently replaced by a chapter body and the book opened with no table of
// contents at all. Chapter ids have the same problem one level down: the
// auto-appended glossary chapter carries the fixed id "glossary", and a
// hand-written Glossary chapter next to a GLOSSARY.md then produced two NCX
// navPoints with the same id.
func (g *EpubGenerator) resolveNameCollisions(chapters []EpubChapter, coverAsset *epubAsset, chapterAssets []*epubAsset) []EpubChapter {
	// OCF compares archive names with Unicode normalization and full case
	// folding (EPUBCheck OPF-060). XML navigation IDs remain case sensitive.
	fold := cases.Fold()
	key := func(name string) string { return norm.NFD.String(fold.String(name)) }
	takenNames := map[string]bool{
		"content.opf": true,
		"nav.xhtml":   true,
		"toc.ncx":     true,
		"style.css":   true,
	}
	if g.meta.IncludeCover {
		takenNames["cover.xhtml"] = true
	}
	if coverAsset != nil {
		takenNames[key(coverAsset.Filename)] = true
	}
	for _, asset := range chapterAssets {
		takenNames[key(asset.Filename)] = true
	}

	takenIDs := make(map[string]bool, len(chapters))
	if g.meta.IncludeCover {
		// The generated title page occupies <navPoint id="nav-cover">.
		takenIDs["cover"] = true
	}

	resolved := make([]EpubChapter, len(chapters))
	copy(resolved, chapters)
	nameTaken := func(name string) bool { return takenNames[key(name)] }
	idTaken := func(id string) bool { return takenIDs[id] }
	for i := range resolved {
		ext := path.Ext(resolved[i].Filename)
		name := uniqueEpubName(strings.TrimSuffix(resolved[i].Filename, ext), ext, nameTaken)
		if name != resolved[i].Filename {
			slog.Warn("Renamed ePub chapter document to avoid a duplicate archive entry",
				slog.String("chapter", resolved[i].Title),
				slog.String("from", resolved[i].Filename),
				slog.String("to", name))
			resolved[i].Filename = name
		}
		takenNames[key(name)] = true

		// An id-less chapter would emit <navPoint id="nav-">, which repeats for
		// every such chapter; the manifest's own ch<N> scheme is unique by
		// construction.
		id := resolved[i].ID
		if strings.TrimSpace(id) == "" {
			id = fmt.Sprintf("ch%d", i)
		}
		id = uniqueEpubName(id, "", idTaken)
		resolved[i].ID = id
		takenIDs[id] = true
	}
	return resolved
}

// uniqueEpubName returns stem+ext, or the first stem-N+ext variant that is not
// already in taken.
func uniqueEpubName(stem, ext string, taken func(string) bool) string {
	if name := stem + ext; !taken(name) {
		return name
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d%s", stem, n, ext)
		if !taken(candidate) {
			return candidate
		}
	}
}

// generateOPF builds the OPF package file.
func (g *EpubGenerator) generateOPF(chapters []EpubChapter, coverAsset *epubAsset, chapterAssets, katexAssets []*epubAsset) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
`)
	fmt.Fprintf(&b, "    <dc:title id=\"title\">%s</dc:title>\n", utils.EscapeXML(g.meta.Title))
	if g.meta.Subtitle != "" {
		fmt.Fprintf(&b, "    <dc:title id=\"subtitle\">%s</dc:title>\n", utils.EscapeXML(g.meta.Subtitle))
		b.WriteString("    <meta property=\"title-type\" refines=\"#subtitle\">subtitle</meta>\n")
	}
	// An unset author shipped as an empty <dc:creator></dc:creator>, which
	// catalogs index as a book by someone with a blank name; omitting the
	// element says "unknown", which is what the NCX's docAuthor already does.
	if author := strings.TrimSpace(g.meta.Author); author != "" {
		fmt.Fprintf(&b, "    <dc:creator>%s</dc:creator>\n", utils.EscapeXML(author))
	}
	fmt.Fprintf(&b, "    <dc:language>%s</dc:language>\n", utils.EscapeXML(languageOrDefault(g.meta.Language)))
	fmt.Fprintf(&b, "    <dc:identifier id=\"bookid\">%s</dc:identifier>\n", utils.EscapeXML(g.uniqueIdentifier()))
	if normalizeISBN(g.meta.ISBN) != "" {
		// The identifier above is the ISBN URN; declaring its type lets retail
		// and library systems recognize it instead of treating it as opaque.
		b.WriteString("    <meta refines=\"#bookid\" property=\"identifier-type\" scheme=\"onix:codelist5\">15</meta>\n")
	}
	if publisher := strings.TrimSpace(g.meta.Publisher); publisher != "" {
		fmt.Fprintf(&b, "    <dc:publisher>%s</dc:publisher>\n", utils.EscapeXML(publisher))
	}
	if date := strings.TrimSpace(g.meta.Date); date != "" {
		fmt.Fprintf(&b, "    <dc:date>%s</dc:date>\n", utils.EscapeXML(date))
	}
	if rights := strings.TrimSpace(g.meta.Rights); rights != "" {
		fmt.Fprintf(&b, "    <dc:rights>%s</dc:rights>\n", utils.EscapeXML(rights))
	}
	for _, subject := range g.meta.Subjects {
		if subject = strings.TrimSpace(subject); subject != "" {
			fmt.Fprintf(&b, "    <dc:subject>%s</dc:subject>\n", utils.EscapeXML(subject))
		}
	}
	if g.meta.Version != "" {
		fmt.Fprintf(&b, "    <meta name=\"mdpress:version\" content=\"%s\"/>\n", utils.EscapeXML(g.meta.Version))
	}
	if g.meta.Description != "" {
		fmt.Fprintf(&b, "    <dc:description>%s</dc:description>\n", utils.EscapeXML(g.meta.Description))
	}
	fmt.Fprintf(&b, "    <meta property=\"dcterms:modified\">%s</meta>\n", buildTime().Format("2006-01-02T15:04:05Z"))
	if coverAsset != nil {
		b.WriteString("    <meta name=\"cover\" content=\"cover-image\"/>\n")
	}
	b.WriteString("  </metadata>\n  <manifest>\n")
	b.WriteString("    <item id=\"nav\" href=\"nav.xhtml\" media-type=\"application/xhtml+xml\" properties=\"nav\"/>\n")
	b.WriteString("    <item id=\"ncx\" href=\"toc.ncx\" media-type=\"application/x-dtbncx+xml\"/>\n")

	if g.meta.IncludeCover {
		b.WriteString("    <item id=\"cover\" href=\"cover.xhtml\" media-type=\"application/xhtml+xml\"/>\n")
	}
	if coverAsset != nil {
		fmt.Fprintf(&b, "    <item id=\"cover-image\" href=\"%s\" media-type=\"%s\" properties=\"cover-image\"/>\n",
			epubHref(coverAsset.Filename), utils.EscapeXML(coverAsset.MediaType))
	}

	b.WriteString("    <item id=\"css\" href=\"style.css\" media-type=\"text/css\"/>\n")
	for i, item := range remoteMediaItems(chapters) {
		fmt.Fprintf(&b, "    <item id=\"remote-media-%d\" href=\"%s\" media-type=\"%s\"/>\n",
			i+1, utils.EscapeXML(item.href), item.mediaType)
	}

	for _, asset := range chapterAssets {
		fallback := ""
		if asset.FallbackID != "" {
			fallback = ` fallback="` + utils.EscapeXML(asset.FallbackID) + `"`
		}
		fmt.Fprintf(&b, "    <item id=\"%s\" href=\"%s\" media-type=\"%s\"%s/>\n",
			utils.EscapeXML(asset.ID), epubHref(asset.Filename), utils.EscapeXML(asset.MediaType), fallback)
	}
	for _, asset := range katexAssets {
		fmt.Fprintf(&b, "    <item id=\"%s\" href=\"%s\" media-type=\"%s\"/>\n",
			utils.EscapeXML(asset.ID), epubHref(asset.Filename), utils.EscapeXML(asset.MediaType))
	}

	for i, ch := range chapters {
		// Math is rendered at build time, so it makes a chapter "mathml", not
		// "scripted"; see epubManifestProperties.
		properties := epubManifestProperties(ch.HTML)
		var props string
		if len(properties) > 0 {
			props = fmt.Sprintf(` properties="%s"`, strings.Join(properties, " "))
		}
		fmt.Fprintf(&b, "    <item id=\"ch%d\" href=\"%s\" media-type=\"application/xhtml+xml\"%s/>\n",
			i, epubHref(ch.Filename), props)
	}

	b.WriteString("  </manifest>\n  <spine toc=\"ncx\">\n")
	if g.meta.IncludeCover {
		b.WriteString("    <itemref idref=\"cover\"/>\n")
	}
	for i := range chapters {
		fmt.Fprintf(&b, "    <itemref idref=\"ch%d\"/>\n", i)
	}
	for _, asset := range chapterAssets {
		if asset.FallbackID != "" {
			fmt.Fprintf(&b, "    <itemref idref=\"%s\" linear=\"no\"/>\n", utils.EscapeXML(asset.ID))
		}
	}
	b.WriteString("  </spine>\n</package>\n")

	return b.String()
}

// generateNCX builds the NCX table of contents.
func (g *EpubGenerator) generateNCX(chapters []EpubChapter) string {
	chapters = normalizeNavDepths(chapters)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
  <head>
`)
	// All four head fields are required by the NCX specification; epubcheck
	// reports the missing ones, and some readers use dtb:depth to decide how
	// many levels of the table of contents to show.
	fmt.Fprintf(&b, "    <meta name=\"dtb:uid\" content=\"%s\"/>\n", utils.EscapeXML(g.uniqueIdentifier()))
	fmt.Fprintf(&b, "    <meta name=\"dtb:depth\" content=\"%d\"/>\n", navDepth(chapters))
	// This book is not paginated, so the page list is empty by definition.
	b.WriteString("    <meta name=\"dtb:totalPageCount\" content=\"0\"/>\n")
	b.WriteString("    <meta name=\"dtb:maxPageNumber\" content=\"0\"/>\n")
	b.WriteString("  </head>\n")
	b.WriteString("  <docTitle><text>")
	b.WriteString(utils.EscapeXML(g.meta.Title))
	b.WriteString("</text></docTitle>\n")
	if author := strings.TrimSpace(g.meta.Author); author != "" {
		fmt.Fprintf(&b, "  <docAuthor><text>%s</text></docAuthor>\n", utils.EscapeXML(author))
	}
	b.WriteString(`  <navMap>
`)
	playOrder := 1
	if g.meta.IncludeCover {
		fmt.Fprintf(&b, "    <navPoint id=\"nav-cover\" playOrder=\"%d\">\n", playOrder)
		fmt.Fprintf(&b, "      <navLabel><text>%s</text></navLabel>\n",
			utils.EscapeXML(i18n.UIFor(languageOrDefault(g.meta.Language)).BookCover))
		b.WriteString("      <content src=\"cover.xhtml\"/>\n")
		b.WriteString("    </navPoint>\n")
		playOrder++
	}
	writeNavPoints(&b, chapters, 0, &playOrder, "    ")
	b.WriteString("  </navMap>\n</ncx>\n")
	return b.String()
}

// normalizeNavDepths rebases chapter depths so every chapter is reachable from
// the navigation tree.
//
// Both nav writers walk the flat chapter list one level at a time and skip
// entries whose Depth is not the level being walked, which assumes each entry's
// parent is still present. When a part-introduction file is empty the pipeline
// drops the parent but keeps its children at their original depth, so those
// chapters matched no level and were emitted in neither nav.xhtml nor toc.ncx —
// packaged and in the spine, but reachable only by paging forward. A one-part
// book lost its entire table of contents, leaving an empty <ol>/<navMap> that
// is invalid on top of being unnavigable.
func normalizeNavDepths(chapters []EpubChapter) []EpubChapter {
	normalized := make([]EpubChapter, len(chapters))
	copy(normalized, chapters)
	// The first entry must sit at the top level; after that an entry may go at
	// most one level deeper than the one before it.
	prev := -1
	for i := range normalized {
		depth := normalized[i].Depth
		if depth < 0 {
			depth = 0
		}
		if depth > prev+1 {
			depth = prev + 1
		}
		normalized[i].Depth = depth
		prev = depth
	}
	return normalized
}

// navDepth returns the number of navigation levels in the NCX, which is what
// dtb:depth declares. It is never below 1: even a book with no chapters has a
// navMap level.
func navDepth(chapters []EpubChapter) int {
	deepest := 0
	for _, ch := range chapters {
		if ch.Depth > deepest {
			deepest = ch.Depth
		}
	}
	return deepest + 1
}

// writeNavPoints emits NCX navPoints for the chapters at the current depth,
// recursing so that a book using `sections:` keeps its hierarchy. The flat
// list it replaced collapsed every level into one, which is what the reader's
// table of contents shows.
func writeNavPoints(b *strings.Builder, chapters []EpubChapter, depth int, playOrder *int, indent string) {
	for i := 0; i < len(chapters); i++ {
		ch := chapters[i]
		if ch.Depth != depth {
			continue
		}
		// Children are the following entries that sit deeper than this one,
		// up to the next sibling.
		end := i + 1
		for end < len(chapters) && chapters[end].Depth > depth {
			end++
		}
		children := chapters[i+1 : end]

		fmt.Fprintf(b, "%s<navPoint id=\"nav-%s\" playOrder=\"%d\">\n", indent, utils.EscapeXML(ch.ID), *playOrder)
		fmt.Fprintf(b, "%s  <navLabel><text>%s</text></navLabel>\n", indent, utils.EscapeXML(ch.Title))
		fmt.Fprintf(b, "%s  <content src=\"%s\"/>\n", indent, epubHref(ch.Filename))
		*playOrder++
		writeNavPoints(b, children, depth+1, playOrder, indent+"  ")
		fmt.Fprintf(b, "%s</navPoint>\n", indent)

		i = end - 1
	}
}

// writeNavItems emits the EPUB 3 navigation document's list items, nesting a
// child <ol> for chapters that have sub-sections.
// writeGroupedNavItems renders the top level of the navigation document with
// SUMMARY part headings intact. A chapter carrying a Section label starts a
// group; the group runs until the next labeled top-level chapter. The site
// sidebar has always shown these headings, while nav.xhtml flattened a
// grouped book into one undifferentiated list. EPUB 3 nav allows a li whose
// heading is a non-linking span over a nested ol, which is exactly a part.
// Chapters before the first label render ungrouped, as GitBook does.
func writeGroupedNavItems(b *strings.Builder, chapters []EpubChapter, indent string) {
	chapters = normalizeNavDepths(chapters)

	// Split into top-level segments: [start, end) covering one top-level
	// chapter and its nested children.
	type segment struct{ start, end int }
	var segments []segment
	for i := 0; i < len(chapters); i++ {
		if chapters[i].Depth != 0 {
			continue
		}
		end := i + 1
		for end < len(chapters) && chapters[end].Depth > 0 {
			end++
		}
		segments = append(segments, segment{i, end})
	}

	flush := func(section string, from, to int) {
		if from >= to {
			return
		}
		if section == "" {
			writeNavItemsAtDepth(b, chapters[from:to], 0, indent)
			return
		}
		fmt.Fprintf(b, "%s<li><span>%s</span>\n%s  <ol>\n", indent, utils.EscapeXML(section), indent)
		writeNavItemsAtDepth(b, chapters[from:to], 0, indent+"    ")
		b.WriteString(indent + "  </ol>\n" + indent + "</li>\n")
	}

	currentSection := ""
	groupStart := 0
	started := false
	for _, seg := range segments {
		if !started {
			groupStart = seg.start
			currentSection = chapters[seg.start].Section
			started = true
			continue
		}
		if chapters[seg.start].Section != "" {
			flush(currentSection, groupStart, seg.start)
			groupStart = seg.start
			currentSection = chapters[seg.start].Section
		}
	}
	if started {
		flush(currentSection, groupStart, len(chapters))
	}
}

func writeNavItemsAtDepth(b *strings.Builder, chapters []EpubChapter, depth int, indent string) {
	for i := 0; i < len(chapters); i++ {
		ch := chapters[i]
		if ch.Depth != depth {
			continue
		}
		end := i + 1
		for end < len(chapters) && chapters[end].Depth > depth {
			end++
		}
		children := chapters[i+1 : end]

		fmt.Fprintf(b, "%s<li><a href=\"%s\">%s</a>", indent, epubHref(ch.Filename), utils.EscapeXML(ch.Title))
		if len(children) > 0 {
			b.WriteString("\n" + indent + "  <ol>\n")
			writeNavItemsAtDepth(b, children, depth+1, indent+"    ")
			b.WriteString(indent + "  </ol>\n" + indent)
		}
		b.WriteString("</li>\n")

		i = end - 1
	}
}

// generateNavDocument builds the EPUB 3 navigation document.
func (g *EpubGenerator) generateNavDocument(chapters []EpubChapter) string {
	lang := languageOrDefault(g.meta.Language)
	ui := i18n.UIFor(lang)
	title := utils.EscapeXML(ui.TableOfContents)
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="%s">
<head>
  <title>%s</title>
  <meta charset="UTF-8" />
</head>
<body>
  <nav epub:type="toc" id="toc">
    <h1>%s</h1>
    <ol>
`, utils.EscapeXML(lang), title, title)
	if g.meta.IncludeCover {
		fmt.Fprintf(&b, "      <li><a href=\"cover.xhtml\">%s</a></li>\n", utils.EscapeXML(ui.BookCover))
	}
	writeGroupedNavItems(&b, chapters, "      ")
	b.WriteString(`    </ol>
  </nav>
</body>
</html>
`)
	return b.String()
}

// epubKaTeXDir is where the packaged KaTeX distribution lives inside OEBPS.
// The stylesheet addresses its fonts relative to itself ("fonts/KaTeX_*.woff2"),
// so the stylesheet and the fonts directory must stay siblings here.
const epubKaTeXDir = "katex/"

// epubKaTeXAssets returns the KaTeX files to package, or nil when no chapter
// contains math.
//
// Only the presentation half ships: the stylesheet, the WOFF2 faces of the
// font families the book's formulas actually use, and the MIT license that
// travels with them. Every formula used to pull in all twenty faces (~260 KB);
// a book of ordinary algebra needs KaTeX_Main and KaTeX_Math only. The
// formulas are rendered during the build, so KaTeX's scripts never ship.
func epubKaTeXAssets(chapters []EpubChapter) ([]*epubAsset, error) {
	var markup []string
	for _, ch := range chapters {
		if epubChapterHasRenderedMath(ch.HTML) {
			markup = append(markup, ch.HTML)
		}
	}
	if len(markup) == 0 {
		return nil, nil
	}

	files, err := katex.SubsetAssets(markup...)
	if err != nil {
		return nil, err
	}
	assets := make([]*epubAsset, 0, len(files))
	for i, f := range files {
		assets = append(assets, &epubAsset{
			// A distinct prefix from the image collector's "asset-img-%03d",
			// so a manifest id can never be claimed twice.
			ID:        fmt.Sprintf("asset-katex-%03d", i),
			Filename:  epubKaTeXDir + f.Path,
			MediaType: f.MediaType,
			Data:      f.Data,
		})
	}
	return assets, nil
}

// wrapXHTML wraps HTML body content into a complete XHTML document.
// A body carrying KaTeX markup gets the packaged KaTeX stylesheet linked; the
// formulas themselves are already rendered, so nothing here is scripted.
func (g *EpubGenerator) wrapXHTML(title, body string) (string, map[string]string) {
	var b strings.Builder
	if epubChapterHasMermaid(body) {
		// Math already warns about its CDN dependency; Mermaid degraded to raw
		// diagram source with no warning at all, so a book looked fine until it
		// was opened in a reader.
		epubMermaidWarningOnce.Do(func() {
			slog.Warn("ePub cannot render Mermaid diagrams; their source is shown as a preformatted code block.")
		})
	}
	body, renamedIDs := normalizeHTMLForXHTML(body)
	hasMath := epubChapterHasRenderedMath(body)

	// The chapter pipeline strips the leading <h1> because the PDF/HTML/site
	// templates re-render the chapter title themselves. EPUB has no such
	// template layer, so re-emit the title when the body does not already
	// start with a top-level heading.
	if strings.TrimSpace(title) != "" && !epubBodyStartsWithH1(body) {
		body = fmt.Sprintf("<h1>%s</h1>\n", utils.EscapeXML(title)) + body
	}

	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="`)
	b.WriteString(utils.EscapeXML(languageOrDefault(g.meta.Language)))
	b.WriteString(`">
<head>
  <meta charset="UTF-8" />
`)
	fmt.Fprintf(&b, "  <title>%s</title>\n", utils.EscapeXML(title))
	// style.css is always packaged (theme-derived or minimal fallback) and
	// starts with the image and caption base rules every chapter used to
	// repeat in its own <style> block.
	b.WriteString("  <link rel=\"stylesheet\" type=\"text/css\" href=\"style.css\"/>\n")
	// The formulas are pre-rendered spans whose layout is entirely CSS; without
	// this stylesheet and the fonts it names they collapse into stacked glyphs.
	if hasMath {
		fmt.Fprintf(&b, "  <link rel=\"stylesheet\" type=\"text/css\" href=\"%skatex.min.css\"/>\n", epubKaTeXDir)
	}
	b.WriteString("</head>\n<body>\n")
	b.WriteString(body)
	b.WriteString("\n</body>\n</html>\n")
	return b.String(), renamedIDs
}

// generateCoverPage uses the library cover palette with reflowable text.
func (g *EpubGenerator) generateCoverPage(coverAsset *epubAsset) string {
	// Reading apps can override the page palette. Pair the panel's ink and
	// background and let its text inherit the same ink.
	style := cover.ResolveStyle(g.thm, g.meta.CoverBackground, false)
	_, versionLabel, _ := cover.Labels(g.meta.Language)
	lang := languageOrDefault(g.meta.Language)
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="%s">
<head>
  <title>%s</title>
  <meta charset="UTF-8" />
  <style>
    html, body { min-height: 100%%; margin: 0; }
    .cover {
      background-color: %s;
      color: %s;
      font-family: %s;
      box-sizing: border-box;
      min-height: 100vh;
      padding: 6vh 8%%;
      display: flex;
      flex-direction: column;
      overflow-wrap: break-word;
      overflow-wrap: anywhere;
      line-height: 1.45;
      text-align: left;
    }
    .cover::before {
      content: "";
      width: 14%%;
      border-top: 0.2em solid;
      opacity: 0.55;
      margin-bottom: auto;
    }
    .cover-image-wrap { margin: 1em auto 0; }
    .cover-image {
      display: block;
      max-width: 100%%;
      max-width: min(100%%, 24rem);
      max-height: 36vh;
      margin: 0 auto;
    }
    .title {
      font-size: 2em;
      font-size: clamp(1.35em, 8vw, 2.6em);
      font-weight: 700;
      line-height: 1.25;
      margin: 1em 0 0;
      letter-spacing: 0.01em;
      text-wrap: balance;
    }
    .subtitle { font-size: 1.05em; margin: 0.85em 0 0; opacity: 0.88; text-wrap: balance; }
    .meta { margin-top: auto; padding-top: 1.5em; font-weight: 600; }
    .meta div + div { margin-top: 0.45em; }
    .version { font-size: 0.86em; font-weight: 400; opacity: 0.84; }
  </style>
</head>
<body>
  <section class="cover" epub:type="cover">
`, utils.EscapeXML(lang), utils.EscapeXML(i18n.UIFor(lang).BookCover), style.Background, style.Ink, utils.EscapeXML(style.FontFamily))
	// A generated cover carries the same title, subtitle and author this page
	// renders as text, so showing it here would print everything twice.
	if coverAsset != nil && !coverAsset.Synthesized {
		b.WriteString("    <div class=\"cover-image-wrap\">\n")
		fmt.Fprintf(&b, "      <img class=\"cover-image\" src=\"%s\" alt=\"%s\" />\n",
			utils.EscapeXML(coverAsset.Filename), utils.EscapeXML(g.meta.Title))
		b.WriteString("    </div>\n")
	}
	fmt.Fprintf(&b, "    <h1 class=\"title\">%s</h1>\n", utils.EscapeXML(g.meta.Title))
	if g.meta.Subtitle != "" {
		fmt.Fprintf(&b, "    <p class=\"subtitle\">%s</p>\n", utils.EscapeXML(g.meta.Subtitle))
	}
	if g.meta.Author != "" || g.meta.Version != "" {
		b.WriteString("    <div class=\"meta\">\n")
		if g.meta.Author != "" {
			fmt.Fprintf(&b, "      <div>%s</div>\n", utils.EscapeXML(g.meta.Author))
		}
		if g.meta.Version != "" {
			fmt.Fprintf(&b, "      <div class=\"version\">%s %s</div>\n", versionLabel, utils.EscapeXML(g.meta.Version))
		}
		b.WriteString("    </div>\n")
	}
	b.WriteString("  </section>\n</body>\n</html>\n")
	return b.String()
}

// epubRemoteResourcePattern matches an http(s) URL in an attribute that makes
// the reading system fetch a resource — what is left in a chapter when a
// remote asset could not be packaged locally. A hyperlink (<a href>) is not a
// resource: following it leaves the book, and declaring remote-resources for
// one is itself an epubcheck warning (OPF-018).
var epubRemoteResourcePattern = regexp.MustCompile(`(?i)\s(?:src|srcset|poster|data)\s*=\s*["']\s*https?://|<link\b[^>]*\shref\s*=\s*["']https?://`)

// epubChapterHasRemoteResource reports whether a chapter still points at a
// resource outside the container.
func epubChapterHasRemoteResource(html string) bool {
	return strings.Contains(html, "://") && epubRemoteResourcePattern.MatchString(html)
}

// epubMathMLPattern, epubSVGPattern and epubScriptPattern match a real
// element. Code samples have their "<" escaped, so they never match.
var (
	epubMathMLPattern = regexp.MustCompile(`(?i)<(?:[a-z]+:)?math[\s>/]`)
	epubSVGPattern    = regexp.MustCompile(`(?i)<(?:[a-z]+:)?svg[\s>/]`)
	epubScriptPattern = regexp.MustCompile(`(?i)<script[\s>/]`)
)

// epubManifestProperties returns the EPUB 3 manifest properties a chapter
// document needs. EPUB 3 requires a manifest item to advertise what its
// document does: epubcheck reports OPF-014 when a property is missing and
// OPF-018 when one is claimed for nothing.
//
//   - mathml: KaTeX's output carries a MathML twin for assistive technology,
//     so every chapter with a formula contains <math>.
//   - remote-resources: an image whose download failed degrades to the
//     original <img src="https://…">.
//   - scripted: normalizeHTMLForXHTML drops <script>, so this only fires if
//     that ever changes; it keeps the manifest honest regardless.
//   - svg: inline diagrams and raw <svg> blocks.
func epubManifestProperties(html string) []string {
	var properties []string
	if epubMathMLPattern.MatchString(html) {
		properties = append(properties, "mathml")
	}
	if epubChapterHasRemoteResource(html) {
		properties = append(properties, "remote-resources")
	}
	if epubScriptPattern.MatchString(html) {
		properties = append(properties, "scripted")
	}
	if epubSVGPattern.MatchString(html) {
		properties = append(properties, "svg")
	}
	return properties
}

// epubChapterHasRenderedMath reports whether chapter HTML carries KaTeX output.
//
// The unrendered markers the Markdown pipeline emits (class="math math-inline")
// are already gone by the time anything in the packaging path runs, so looking
// for those would find nothing and the stylesheet would never be linked. KaTeX
// roots every formula in a span whose class list starts with "katex" — "katex"
// for inline, "katex-display" for display — and none of the inner classes it
// generates ("mord", "mfrac", "mathnormal") begin that way, so the prefix
// matches once per formula and never on ordinary prose.
func epubChapterHasRenderedMath(html string) bool {
	return strings.Contains(html, `class="katex`)
}

// renderChapterMath replaces every LaTeX formula with finished KaTeX markup.
//
// A malformed formula is not a build failure — KaTeX renders its own error
// text in place, exactly as the browser-side renderer always did — but it is
// warned about, because the silent alternative is an author shipping a book
// with a typo printed where the equation should be and never hearing about it.
func renderChapterMath(chapters []EpubChapter) []EpubChapter {
	var mathDoc katex.Document
	for i, ch := range chapters {
		rendered, errs := mathDoc.RenderMathSpans(ch.HTML)
		for _, err := range errs {
			slog.Warn("Could not render a formula in the ePub",
				slog.String("chapter", ch.Filename),
				slog.String("formula", err.Error()))
		}
		chapters[i].HTML = rendered
	}
	return chapters
}

// epubChapterHasMermaid reports whether chapter HTML contains a Mermaid
// diagram block, which EPUB readers cannot render.
func epubChapterHasMermaid(html string) bool {
	return strings.Contains(html, `class="mermaid"`)
}

// epubBodyStartsWithH1 reports whether the body content begins with a
// top-level <h1> heading (ignoring leading whitespace).
func epubBodyStartsWithH1(body string) bool {
	trimmed := strings.TrimSpace(body)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "<h1") {
		return false
	}
	if len(lower) == 3 {
		return false // "<h1" alone is not a complete tag
	}
	switch lower[3] {
	case '>', ' ', '\t', '\n', '/':
		return true
	}
	return false
}

// epubMonoFontFamily is the monospace stack used for code in EPUB output.
const epubMonoFontFamily = "ui-monospace, 'SF Mono', Menlo, Monaco, Consolas, 'Liberation Mono', 'Courier New', monospace"

// epubMinimalCSS is the stylesheet shipped when no theme is available. Only
// structural, reader-friendly rules: no colors forced on body text, no
// absolute sizes, links underlined so they stay distinguishable without color.
const epubMinimalCSS = `/* mdpress EPUB stylesheet (minimal fallback). */
a { text-decoration: underline; }
table th, table td { border: 1px solid #cccccc; }
blockquote { border-left: 3px solid #cccccc; margin: 1.2em 0; padding: 0.2em 0 0.2em 1.1em; }
`

// epubBaseCSS keeps chapters reflowable, including in paginated readers
// where overflowing a column can make text unreachable.
const epubBaseCSS = `/* Chapter rhythm and pagination. */
body { overflow-wrap: break-word; overflow-wrap: anywhere; }
h1, h2, h3, h4, h5, h6 {
  line-height: 1.35;
  margin: 1.2em 0 0.45em;
  text-wrap: balance;
  page-break-after: avoid;
  page-break-inside: avoid;
  break-after: avoid;
  break-inside: avoid;
}
h1:first-child { margin: 0 0 0.85em; }
p, li, blockquote, pre { orphans: 2; widows: 2; }
p { margin: 0.75em 0; }
ul, ol { margin: 0.8em 0; padding-left: 1.6em; }
li + li { margin-top: 0.3em; }
li > p { margin: 0.25em 0; }
blockquote > :first-child { margin-top: 0; }
blockquote > :last-child { margin-bottom: 0; }
a, code, pre { word-wrap: break-word; overflow-wrap: anywhere; }
pre { white-space: pre-wrap; white-space: break-spaces; }
pre code { color: inherit; white-space: inherit; }
table { border-collapse: collapse; width: 100%; margin: 1.1em 0; line-height: 1.45; }
table th, table td {
  padding: 0.42em 0.48em;
  padding-inline: min(0.48em, 2vw);
  text-align: left;
  vertical-align: top;
  overflow-wrap: anywhere;
  font-variant-numeric: tabular-nums;
}
/* Give short values such as 06:20 room to stay on one line in narrow
   columns. Wider tables still need to shrink all the way to a glyph. */
tr:has(> :last-child:nth-child(-n+3)) > * { min-width: min(5ch, 20vw); }
tr, figure { page-break-inside: avoid; break-inside: avoid; }

/* Images and figures. */
img, video { max-width: 100%; height: auto; }
audio { max-width: 100%; }
figure { margin: 1em 0; text-align: center; }
figcaption { text-align: center; font-size: 0.9em; margin-top: 0.5em; font-style: italic; }

`

// epubMermaidCSS styles the Mermaid source blocks that EPUB ships instead of
// rendered diagrams. Without it a reader's default <pre> styling still applies,
// but the block is indistinguishable from prose in themes that reset <pre>.
const epubMermaidCSS = `
/* Mermaid diagrams are not rendered in ePub; their source is shown verbatim. */
.mermaid {
  font-family: ` + epubMonoFontFamily + `;
  font-size: 0.82em;
  line-height: 1.45;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
`

// stylesheet returns the full content of OEBPS/style.css: the theme-derived
// reader stylesheet followed by the user's custom CSS so custom rules win.
func (g *EpubGenerator) stylesheet() string {
	// The base rules come first so the theme and the user's CSS still win,
	// exactly as when they sat in an inline <style> ahead of the link.
	css := epubBaseCSS + g.epubThemeCSS() + epubMermaidCSS
	// GFM callouts (> [!NOTE] …) and build-time diagrams are emitted as classed
	// markup and were unstyled in the ePub. Package the shared light rules
	// only when a chapter uses one; reading systems apply their own night mode.
	if g.hasContentComponents() {
		css += "\n/* Callouts and diagrams */\n" + webassets.ContentLightCSS()
		// Keep the type and page colors paired in reader night modes. The
		// colored edge and bold label still identify each kind of callout.
		css += `
.alert { color: inherit; background: transparent; padding: 0.25em 0 0.25em 0.9em; }
.alert .alert-title { color: inherit; page-break-after: avoid; break-after: avoid; }
`
	}
	// Use the author's code theme. Reading systems control night mode.
	if highlight := markdown.HighlightCSSLight(g.codeTheme()); strings.TrimSpace(highlight) != "" {
		css += "\n/* Syntax highlighting */\n" + highlight
		// Chroma preserves newlines in the text. Its flex rows prevent a
		// long code line from wrapping naturally across reader columns.
		css += "\n.chroma .line { display: inline; }\n"
	}
	if strings.TrimSpace(g.css) != "" {
		css += "\n/* Custom user CSS */\n" + g.css
	}
	return css
}

// hasContentComponents reports whether any chapter contains a GFM callout or
// a build-time diagram, the components webassets.ContentLightCSS styles.
func (g *EpubGenerator) hasContentComponents() bool {
	for _, ch := range g.chapters {
		if strings.Contains(ch.HTML, `class="alert `) || strings.Contains(ch.HTML, `class="plantuml-diagram"`) ||
			strings.Contains(ch.HTML, `class="mermaid-diagram"`) {
			return true
		}
	}
	return false
}

// codeTheme returns the chroma theme the chapters were highlighted with,
// falling back to the generator's default.
func (g *EpubGenerator) codeTheme() string {
	if g.thm != nil && g.thm.CodeTheme != "" {
		return g.thm.CodeTheme
	}
	return "github"
}

// epubColorOrDefault returns the trimmed color value, or def when empty.
func epubColorOrDefault(v, def string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	return v
}

// epubThemeCSS derives a reader-friendly stylesheet from the active theme.
// Unlike theme.ToCSS (which targets paged/print output), it:
//   - leaves page geometry and foreground/background colors to the reader;
//   - uses only relative font sizes (em/%) so the reader's font-size
//     preference is honored;
//   - pairs both colors on code surfaces and uses literal values for older
//     EPUB engines (RMSDK, Kindle KF8);
//   - underlines links so they remain distinguishable without color
//     (WCAG 1.4.1), e.g. on grayscale e-ink screens.
func (g *EpubGenerator) epubThemeCSS() string {
	if g.thm == nil {
		return epubMinimalCSS
	}

	codeBg := epubColorOrDefault(g.thm.Colors.CodeBg, "#F5F7F9")
	codeText := epubColorOrDefault(g.thm.Colors.CodeText, "#1F2933")
	accent := epubColorOrDefault(g.thm.Colors.Accent, "#1C5A9E")
	border := epubColorOrDefault(g.thm.Colors.Border, "#E4E7EB")
	lineHeight := g.thm.LineHeight
	if lineHeight <= 0 {
		lineHeight = 1.6
	}

	var b strings.Builder
	b.WriteString("/* mdpress EPUB stylesheet — derived from the document theme. */\n")
	b.WriteString("/* Relative sizes with reader-controlled page colors and margins. */\n\n")

	b.WriteString("body {\n")
	if ff := strings.TrimSpace(g.thm.FontFamily); ff != "" {
		fmt.Fprintf(&b, "  font-family: %s;\n", ff)
	}
	fmt.Fprintf(&b, "  line-height: %.2f;\n", lineHeight)
	b.WriteString("}\n\n")

	// Headings with a modest relative scale — no renderer-level CSS layer
	// exists for EPUB, so the scale lives here.
	b.WriteString("h1, h2, h3, h4, h5, h6 {\n  font-weight: 600;\n}\n\n")
	b.WriteString("h1 { font-size: 1.85em; font-weight: 700; }\n")
	b.WriteString("h2 { font-size: 1.4em; }\n")
	b.WriteString("h3 { font-size: 1.2em; }\n")
	b.WriteString("h4, h5, h6 { font-size: 1em; }\n\n")

	b.WriteString("a {\n  color: inherit;\n  text-decoration: underline;\n}\n\n")

	fmt.Fprintf(&b, "code, pre {\n  font-family: %s;\n  color: %s;\n  background-color: %s;\n}\n\n", epubMonoFontFamily, codeText, codeBg)

	// Inline code chip; reset inside pre (avoids :not(), which some older
	// EPUB engines do not support).
	b.WriteString("code {\n  padding: 0.1em 0;\n  border-radius: 4px;\n  font-size: 0.88em;\n}\n\n")
	fmt.Fprintf(&b, "pre {\n  padding: 0.75em 0.85em;\n  font-size: 0.82em;\n  line-height: 1.55;\n  border: 1px solid %s;\n  border-radius: 6px;\n}\n\n", border)
	b.WriteString("pre code {\n  background: none;\n  padding: 0;\n  border-radius: 0;\n  font-size: 1em;\n}\n\n")

	fmt.Fprintf(&b, "blockquote {\n  border-left: 3px solid %s;\n  margin: 1.2em 0;\n  padding: 0.2em 0 0.2em 1.1em;\n}\n\n", accent)

	b.WriteString("table { font-size: 0.94em; }\n\n")
	fmt.Fprintf(&b, "table th, table td {\n  border: 1px solid %s;\n}\n\n", border)
	fmt.Fprintf(&b, "table th {\n  font-weight: 600;\n  border-bottom: 2px solid %s;\n}\n\n", accent)

	return b.String()
}

const containerXML = `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`

func writeZipFile(w *zip.Writer, name, content string) error {
	fw, err := w.Create(name)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", name, err)
	}
	if _, err = fw.Write([]byte(content)); err != nil {
		return fmt.Errorf("failed to write %s: %w", name, err)
	}
	return nil
}

func writeZipBinaryFile(w *zip.Writer, name string, data []byte) error {
	fw, err := w.Create(name)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", name, err)
	}
	if _, err = fw.Write(data); err != nil {
		return fmt.Errorf("failed to write %s: %w", name, err)
	}
	return nil
}

// languageOrDefault returns a well-formed BCP 47 tag for dc:language and the
// chapter documents' lang attribute.
//
// The configured value used to be written out verbatim. "zh_CN" is a common way
// to spell the tag and is not valid BCP 47, so a reading system matched nothing
// and fell back to its default for font selection, line breaking and
// text-to-speech — a Chinese book rendered in a Latin font on a Kobo-class
// device — and the package failed EPUB validation on the dc:language pattern.
// Free text such as "Simplified Chinese" got the same treatment. Underscores are
// folded to hyphens (the separator BCP 47 uses), subtags are case-normalized,
// and a value with nothing usable left falls back to "en" rather than shipping
// an invalid tag.
func languageOrDefault(lang string) string {
	normalized := normalizeBCP47(lang)
	if normalized == "" {
		normalized = "en"
	}
	if normalized != strings.TrimSpace(lang) && strings.TrimSpace(lang) != "" {
		epubLanguageWarningOnce.Do(func() {
			slog.Warn("Rewrote book.language to a well-formed BCP 47 tag for the ePub",
				slog.String("configured", strings.TrimSpace(lang)),
				slog.String("used", normalized))
		})
	}
	return normalized
}

// normalizeBCP47 returns a well-formed BCP 47 tag for lang, or "" when nothing
// usable remains. It accepts the underscore separator POSIX locales use and
// applies the conventional subtag casing (language lowercase, script Titlecase,
// region uppercase).
func normalizeBCP47(lang string) string {
	fields := strings.Split(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-"), "-")
	normalized := make([]string, 0, len(fields))
	for i, field := range fields {
		if !isAlphanumericSubtag(field) || len(field) > 8 {
			break
		}
		switch {
		case i == 0:
			// The primary subtag is the only required one and must be alphabetic.
			if len(field) < 2 || len(field) > 8 || !isAlphaSubtag(field) {
				return ""
			}
			normalized = append(normalized, strings.ToLower(field))
		case len(field) == 4 && isAlphaSubtag(field):
			normalized = append(normalized, strings.ToUpper(field[:1])+strings.ToLower(field[1:]))
		case len(field) == 2 && isAlphaSubtag(field), len(field) == 3 && !isAlphaSubtag(field):
			normalized = append(normalized, strings.ToUpper(field))
		default:
			normalized = append(normalized, strings.ToLower(field))
		}
	}
	if len(normalized) == 0 {
		return ""
	}
	return strings.Join(normalized, "-")
}

func isAlphaSubtag(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return s != ""
}

func isAlphanumericSubtag(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return s != ""
}

func (g *EpubGenerator) loadCoverImageAsset() (*epubAsset, error) {
	if !g.meta.IncludeCover {
		return nil, nil
	}
	if strings.TrimSpace(g.meta.CoverImagePath) == "" {
		// Without a cover image the package declares no cover-image item, and
		// every library shows the book as a blank tile. SVG is an EPUB 3 core
		// media type, so one can be drawn from the metadata with no image
		// toolchain involved.
		return g.synthesizedCoverAsset(), nil
	}

	coverPath := g.meta.CoverImagePath
	data, err := utils.ReadFile(coverPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read EPUB cover image %q: %w", coverPath, err)
	}
	if int64(len(data)) > utils.MaxImageSize {
		return nil, fmt.Errorf("EPUB cover image %q exceeds maximum size (%d bytes)", coverPath, utils.MaxImageSize)
	}

	mediaType := utils.DetectImageMIME(coverPath, data)
	ext := strings.ToLower(filepath.Ext(coverPath))
	if ext == "" {
		ext = extensionForMediaType(mediaType)
	}
	if ext == "" {
		ext = ".png"
	}

	return &epubAsset{
		ID:        "cover-image",
		Filename:  "assets/cover" + ext,
		MediaType: mediaType,
		Data:      data,
	}, nil
}

func (g *EpubGenerator) uniqueIdentifier() string {
	// A real ISBN is the identifier the rest of the publishing world uses; the
	// synthetic urn:mdpress form only exists because most books have none.
	if isbn := normalizeISBN(g.meta.ISBN); isbn != "" {
		return "urn:isbn:" + isbn
	}

	parts := []string{"urn:mdpress"}
	if title := urnSegment(slugify(g.meta.Title)); title != "" {
		parts = append(parts, title)
	}
	if author := urnSegment(slugify(g.meta.Author)); author != "" {
		parts = append(parts, author)
	}
	if g.meta.Version != "" {
		if version := urnSegment(slugify(g.meta.Version)); version != "" {
			parts = append(parts, version)
		}
	}
	if len(parts) == 1 {
		parts = append(parts, "book")
	}
	return strings.Join(parts, ":")
}

// normalizeISBN strips the separators an ISBN is usually written with. It
// returns "" when the remainder is not a plausible ISBN-10/13 so a typo never
// becomes the book's permanent identifier.
func normalizeISBN(isbn string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(isbn) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == 'x' || r == 'X': // ISBN-10 check digit
			b.WriteRune('X')
		case r == '-' || r == ' ':
		default:
			return ""
		}
	}
	switch b.Len() {
	case 10, 13:
		return b.String()
	default:
		return ""
	}
}

// slugify lowercases s, turns spaces into hyphens and drops ASCII punctuation,
// keeping Unicode letters so CJK text stays readable.
func slugify(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "-")
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		if r > 127 { // Preserve Unicode characters.
			return r
		}
		return -1
	}, s)
}

// urnSegment makes a slug safe to embed in a URN. Slugs keep Unicode so that
// CJK titles stay readable in file names, but a URN is ASCII-only, so a book
// titled in Chinese produced an identifier no reading system could match
// against the NCX one.
func urnSegment(slug string) string {
	if slug == "" {
		return ""
	}
	ascii := true
	for _, r := range slug {
		if r > 127 {
			ascii = false
			break
		}
	}
	if ascii {
		return slug
	}
	var b strings.Builder
	for _, r := range slug {
		if r <= 127 {
			b.WriteRune(r)
			continue
		}
		for _, octet := range []byte(string(r)) {
			fmt.Fprintf(&b, "%%%02X", octet)
		}
	}
	return b.String()
}

// epubHref renders a packaged file name as an XML-safe, percent-encoded URI
// reference. OCF requires every path in the package document, NCX and nav to
// be a valid URI, so a chapter file named after a CJK heading must be
// percent-encoded here even though the ZIP entry keeps its readable UTF-8
// name (Go sets the archive's UTF-8 flag).
func epubHref(filename string) string {
	return utils.EscapeXML((&url.URL{Path: filename}).EscapedPath())
}

// epubImageSrcPattern reuses the shared img-src regex from pkg/utils.
var epubImageSrcPattern = utils.ImgSrcRegex
var dataURIImagePattern = regexp.MustCompile(`^data:([^;,]+);base64,(.+)$`)

func (g *EpubGenerator) collectChapterAssets() ([]EpubChapter, []*epubAsset, error) {
	chapters := make([]EpubChapter, len(g.chapters))
	copy(chapters, g.chapters)

	assets := make([]*epubAsset, 0)
	remoteTempDir, err := os.MkdirTemp("", "mdpress-epub-assets-*")
	if err != nil {
		return nil, nil, fmt.Errorf("create temporary EPUB asset directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(remoteTempDir) }()
	ctx := g.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	collector := &epubAssetCollector{
		ctx:          ctx,
		cache:        make(map[string]*epubAsset),
		failedRemote: make(map[string]bool),
	}

	// Determine the containment base: the configured book root when available,
	// otherwise the common ancestor of all chapter source directories. This
	// lets shared images referenced above a chapter's own directory (e.g.
	// ../images from chapters in docs/) resolve inside the book and be packaged.
	containBase := g.containmentBase(chapters)
	downloads := make(map[string]string)
	publish := func(f attachment.File) (string, error) {
		if href, ok := downloads[f.Path]; ok {
			return href, nil
		}
		id := fmt.Sprintf("download-%d", len(downloads)+1)
		data, err := f.Bytes()
		if err != nil {
			return "", err
		}
		filename := path.Join("downloads", id+strings.ToLower(path.Ext(f.Name)))
		fallbackID := id + "-description"
		assets = append(assets,
			&epubAsset{ID: id, Filename: filename, MediaType: f.MediaType, Data: data, FallbackID: fallbackID},
			&epubAsset{ID: fallbackID, Filename: fallbackID + ".xhtml", MediaType: "application/xhtml+xml", Data: g.attachmentFallback(f, data, filename)},
		)
		href := (&url.URL{Path: filename}).EscapedPath()
		downloads[f.Path] = href
		return href, nil
	}

	for i := range chapters {
		updated, chapterAssets, err := collectImageAssetsFromHTML(chapters[i].HTML, chapters[i].SourceDir, cmp.Or(g.imageRoot, containBase), remoteTempDir, collector)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to collect EPUB assets for chapter %q: %w", chapters[i].Title, err)
		}
		if chapters[i].SourceDir != "" && containBase != "" {
			absDir, err := filepath.Abs(chapters[i].SourceDir)
			if err != nil {
				return nil, nil, err
			}
			sourceDir, err := filepath.Rel(containBase, absDir)
			if err != nil {
				return nil, nil, err
			}
			updated, err = attachment.Rewrite(updated, containBase, sourceDir, "epub", publish)
			if err != nil {
				return nil, nil, fmt.Errorf("chapter %q: %w", chapters[i].Title, err)
			}
		}
		chapters[i].HTML = updated
		assets = append(assets, chapterAssets...)
	}
	// Images whose remote source could not be downloaded become links: a
	// remote <img> makes the whole book fail epubcheck.
	for i := range chapters {
		chapters[i].HTML = degradeFailedRemoteImages(chapters[i].HTML, collector.failedRemote)
		chapters[i].HTML = degradeRemoteEmbeds(chapters[i].HTML)
	}

	return chapters, assets, nil
}

// EPUB readers are not required to render foreign documents such as PDFs
// or CSVs. The original file travels in the archive, alongside a readable
// fallback. Small text documents can also be read directly in this fallback.
func (g *EpubGenerator) attachmentFallback(f attachment.File, data []byte, filename string) []byte {
	location := "<code>" + utils.EscapeXML("OEBPS/"+filename) + "</code>"
	body := "<p>To save the original file, open a copy of this EPUB as a ZIP archive and extract " + location + ".</p>"
	if strings.HasPrefix(strings.ToLower(g.meta.Language), "zh") {
		body = "<p>如需保存原文件，请将本书的副本作为 ZIP 压缩包打开，解压其中的 " + location + "。</p>"
	}
	if strings.HasPrefix(f.MediaType, "text/") && len(data) <= 64<<10 && utf8.Valid(data) {
		var escaped bytes.Buffer
		_ = xml.EscapeText(&escaped, data) // bytes.Buffer writes cannot fail
		body += "<pre>" + escaped.String() + "</pre>"
	}
	xhtml, _ := g.wrapXHTML(f.Name, body)
	return []byte(xhtml)
}

// containmentBase returns the directory that resolved relative image paths must
// stay within. It prefers the explicitly configured book root; otherwise it
// falls back to the common ancestor directory of all chapter source dirs.
func (g *EpubGenerator) containmentBase(chapters []EpubChapter) string {
	if strings.TrimSpace(g.bookRoot) != "" {
		if abs, err := filepath.Abs(g.bookRoot); err == nil {
			return abs
		}
		return g.bookRoot
	}
	return commonAncestorDir(chapters)
}

// commonAncestorDir computes the deepest directory that is an ancestor of (or
// equal to) every non-empty chapter source directory. It returns "" when there
// are no usable source directories, in which case containment falls back to
// each chapter's own source directory.
func commonAncestorDir(chapters []EpubChapter) string {
	var common string
	for _, ch := range chapters {
		dir := strings.TrimSpace(ch.SourceDir)
		if dir == "" {
			continue
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if common == "" {
			common = abs
			continue
		}
		common = commonPrefixDir(common, abs)
	}
	return common
}

// commonPrefixDir returns the longest shared ancestor directory of two absolute
// paths.
func commonPrefixDir(a, b string) string {
	aParts := strings.Split(a, string(filepath.Separator))
	bParts := strings.Split(b, string(filepath.Separator))
	n := len(aParts)
	if len(bParts) < n {
		n = len(bParts)
	}
	i := 0
	for i < n && aParts[i] == bParts[i] {
		i++
	}
	prefix := strings.Join(aParts[:i], string(filepath.Separator))
	if prefix == "" {
		// Preserve the leading separator for absolute POSIX paths.
		return string(filepath.Separator)
	}
	return prefix
}

func collectImageAssetsFromHTML(html string, sourceDir string, containBase string, remoteTempDir string, collector *epubAssetCollector) (string, []*epubAsset, error) {
	var collectErr error
	assets := make([]*epubAsset, 0)

	updated := epubImageSrcPattern.ReplaceAllStringFunc(html, func(match string) string {
		if collectErr != nil {
			return match
		}

		matches := epubImageSrcPattern.FindStringSubmatch(match)
		if len(matches) < 4 {
			return match
		}

		src := matches[2]
		prefix := matches[1]
		suffix := matches[3]

		asset, created, err := collector.assetForSource(src, sourceDir, containBase, remoteTempDir)
		if err != nil {
			collectErr = err
			return match
		}
		if asset == nil {
			return match
		}

		if created {
			assets = append(assets, asset)
		}
		return fmt.Sprintf(`<img %ssrc="%s"%s>`, prefix, asset.Filename, suffix)
	})

	if collectErr != nil {
		return "", nil, collectErr
	}
	return updated, assets, nil
}

func (c *epubAssetCollector) assetForSource(src string, sourceDir string, containBase string, remoteTempDir string) (*epubAsset, bool, error) {
	if c.failedRemote[src] {
		return nil, false, nil
	}
	// Check the cache before building: building reads the file or downloads
	// the image, which a repeated reference does not need.
	if existing, ok := c.cache[imageAssetKey(src, sourceDir)]; ok {
		return existing, false, nil
	}
	key, asset, err := buildImageAssetFromSource(c.ctx, src, sourceDir, containBase, remoteTempDir, c.nextIndex)
	if err != nil {
		return nil, false, err
	}
	if asset == nil {
		if utils.IsRemoteURL(src) {
			c.failedRemote[src] = true
		}
		return nil, false, nil
	}
	if existing, ok := c.cache[key]; ok {
		return existing, false, nil
	}
	c.cache[key] = asset
	c.nextIndex++
	return asset, true, nil
}

// imageAssetKey returns the cache key buildImageAssetFromSource would return
// for src, without reading or downloading anything. It is "" when src never
// yields an asset.
func imageAssetKey(src, sourceDir string) string {
	switch {
	case strings.HasPrefix(src, "data:"):
		return "data:" + src
	case utils.IsRemoteURL(src):
		return "remote:" + src
	case filepath.IsAbs(src):
		return ""
	case sourceDir != "" && src != "" && !strings.HasPrefix(src, "#"):
		return "file:" + localImagePath(src, sourceDir)
	}
	return ""
}

// localImagePath resolves a local image src against the chapter's directory.
func localImagePath(src, sourceDir string) string {
	// goldmark percent-encodes image destinations, so a screenshot named
	// "my pic.png" arrives as "my%20pic.png". Resolving that literally
	// misses a file that is sitting right there, and the image is then left
	// out of the package while the build reports success. A stray "%" that
	// is not a valid escape keeps the value as written.
	decoded := src
	if unescaped, err := url.PathUnescape(src); err == nil {
		decoded = unescaped
	}
	return filepath.Clean(filepath.Join(sourceDir, filepath.FromSlash(decoded)))
}

func buildImageAssetFromSource(ctx context.Context, src string, sourceDir string, containBase string, remoteTempDir string, index int) (string, *epubAsset, error) {
	if strings.HasPrefix(src, "data:") {
		asset, err := buildDataURIImageAsset(src, index)
		return "data:" + src, asset, err
	}
	if utils.IsRemoteURL(src) {
		asset, err := buildRemoteImageAsset(ctx, src, remoteTempDir, index)
		if err != nil {
			// A canceled build is not a missing image: stop instead of
			// warning about every remaining one.
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", nil, ctxErr
			}
			// An unreachable host, a proxy, an offline CI runner or a hotlinked
			// image whose server is down used to fail the whole ePub build while
			// pdf/html/site built the same sources fine. Degrade like the local
			// file branch below: warn, keep the original URL, package the book.
			slog.Warn("Skipping EPUB image that could not be downloaded; keeping original src",
				slog.String("src", src), slog.Any("error", err))
			return "remote:" + src, nil, nil
		}
		return "remote:" + src, asset, nil
	}
	if filepath.IsAbs(src) {
		// Reject absolute paths to prevent reading arbitrary files.
		slog.Warn("Skipping EPUB image with absolute path; keeping original src", slog.String("src", src))
		return "", nil, nil
	}
	if sourceDir != "" && src != "" && !strings.HasPrefix(src, "#") {
		// Resolve the image relative to the chapter's own directory, but use
		// the book root (containBase) as the containment boundary so that a
		// shared image referenced above the chapter directory (e.g.
		// ../images/pic.png from a chapter in docs/) is still packaged.
		resolved := localImagePath(src, sourceDir)
		// Fall back to the chapter directory when no wider containment base is
		// available (preserves the previous, stricter behavior).
		base := containBase
		if strings.TrimSpace(base) == "" {
			base = sourceDir
		}
		// Ensure the resolved path stays within the containment base.
		// Use EvalSymlinks to prevent symlink-based containment bypass.
		absBase, err1 := filepath.Abs(base)
		absResolved, err2 := filepath.Abs(resolved)
		if err1 != nil || err2 != nil {
			slog.Warn("Skipping EPUB image; cannot resolve path", slog.String("src", src))
			return "", nil, nil
		}
		// Resolve symlinks to prevent containment bypass. Only apply when
		// both paths can be resolved to keep them comparable.
		if evaledR, errR := filepath.EvalSymlinks(absResolved); errR == nil {
			if evaledB, errB := filepath.EvalSymlinks(absBase); errB == nil {
				absResolved = evaledR
				absBase = evaledB
			}
		}
		if !strings.HasPrefix(absResolved, absBase+string(filepath.Separator)) && absResolved != absBase {
			slog.Warn("Skipping EPUB image outside book root; keeping original src",
				slog.String("src", src), slog.String("resolved", absResolved), slog.String("root", absBase))
			return "", nil, nil
		}
		asset, err := buildFileImageAsset(resolved, index)
		if err != nil {
			// Missing/unreadable file: warn and keep the original src rather
			// than failing the whole build.
			slog.Warn("Skipping EPUB image that could not be read; keeping original src",
				slog.String("src", src), slog.Any("error", err))
			return "file:" + resolved, nil, nil
		}
		return "file:" + resolved, asset, nil
	}
	return "", nil, nil
}

// dataURINonBase64Pattern matches non-base64 data URIs of the form
// data:<mediatype>,<data> where <data> is either plain (e.g. utf8) or
// URL/percent-encoded text (common for inline SVG). The payload is decoded
// via url.PathUnescape below.
var dataURINonBase64Pattern = regexp.MustCompile(`^data:([^;,]+)(;[^,]*)?,(.*)$`)

func buildDataURIImageAsset(src string, index int) (*epubAsset, error) {
	matches := dataURIImagePattern.FindStringSubmatch(src)
	if len(matches) != 3 {
		// Not a base64 data URI. Try to salvage non-base64 variants (e.g.
		// data:image/svg+xml;utf8,<svg...> or URL-encoded SVG payloads) so a
		// single unusual inline image never aborts the whole EPUB build.
		if asset, ok := buildNonBase64DataURIImageAsset(src, index); ok {
			return asset, nil
		}
		// Genuinely unsupported: log a warning and keep the original src by
		// returning (nil, nil) so the build degrades gracefully instead of
		// failing the entire .epub.
		slog.Warn("Skipping unsupported data URI image; keeping original src", slog.String("preview", dataURIPreview(src)))
		return nil, nil
	}

	mediaType := strings.TrimSpace(matches[1])

	// Estimate decoded size before allocating to prevent OOM from huge data URIs.
	// Base64 encodes 3 bytes into 4 characters, so decoded ≈ len * 3/4.
	if estimatedSize := len(matches[2]) * 3 / 4; estimatedSize > int(utils.MaxImageSize) {
		return nil, fmt.Errorf("data URI image exceeds maximum size (%d bytes)", utils.MaxImageSize)
	}

	data, err := base64.StdEncoding.DecodeString(matches[2])
	if err != nil {
		return nil, fmt.Errorf("decode data URI image: %w", err)
	}

	ext := extensionForMediaType(mediaType)
	if ext == "" {
		ext = ".bin"
	}

	return &epubAsset{
		ID:        fmt.Sprintf("asset-img-%03d", index),
		Filename:  filepath.ToSlash(filepath.Join("assets", fmt.Sprintf("img-%03d%s", index, ext))),
		MediaType: mediaType,
		Data:      data,
	}, nil
}

// dataURIPreview returns a short, log-safe preview of a data URI.
func dataURIPreview(src string) string {
	preview := src
	if len(preview) > 80 {
		preview = preview[:80] + "..."
	}
	return preview
}

// buildNonBase64DataURIImageAsset handles non-base64 data URIs whose payload is
// stored inline as plain or URL/percent-encoded text (commonly used for inline
// SVG, e.g. data:image/svg+xml;utf8,<svg...> or data:image/svg+xml,%3Csvg...).
// It returns (asset, true) when the URI is a recognized non-base64 form, or
// (nil, false) when it is not so the caller can decide how to degrade.
func buildNonBase64DataURIImageAsset(src string, index int) (*epubAsset, bool) {
	matches := dataURINonBase64Pattern.FindStringSubmatch(src)
	if len(matches) != 4 {
		return nil, false
	}
	// Defensively skip base64 URIs; those are handled by the base64 path.
	if strings.Contains(strings.ToLower(matches[2]), "base64") {
		return nil, false
	}
	mediaType := strings.TrimSpace(matches[1])
	payload := matches[3]

	// Reject oversized payloads before decoding.
	if len(payload) > int(utils.MaxImageSize) {
		return nil, false
	}

	// Payloads may be percent-encoded (e.g. %3Csvg%3E). PathUnescape decodes
	// those; if there is nothing to decode it returns the input unchanged.
	decoded, err := url.PathUnescape(payload)
	if err != nil {
		// Fall back to the raw payload when unescaping fails (e.g. a stray %).
		decoded = payload
	}

	data := []byte(decoded)
	if int64(len(data)) > utils.MaxImageSize {
		return nil, false
	}

	ext := extensionForMediaType(mediaType)
	if ext == "" {
		ext = ".bin"
	}

	return &epubAsset{
		ID:        fmt.Sprintf("asset-img-%03d", index),
		Filename:  filepath.ToSlash(filepath.Join("assets", fmt.Sprintf("img-%03d%s", index, ext))),
		MediaType: mediaType,
		Data:      data,
	}, true
}

func buildFileImageAsset(src string, index int) (*epubAsset, error) {
	data, err := utils.ReadFile(src)
	if err != nil {
		return nil, fmt.Errorf("read image file %q: %w", src, err)
	}
	if int64(len(data)) > utils.MaxImageSize {
		return nil, fmt.Errorf("image file %q exceeds maximum size (%d bytes)", src, utils.MaxImageSize)
	}

	mediaType := utils.DetectImageMIME(src, data)
	return buildImageAssetFromBytes(data, src, mediaType, index), nil
}

func buildRemoteImageAsset(ctx context.Context, src string, remoteTempDir string, index int) (*epubAsset, error) {
	if remoteTempDir == "" {
		return nil, errors.New("temporary directory for remote EPUB assets is not available")
	}

	localPath, err := utils.DownloadImageContext(ctx, src, remoteTempDir)
	if err != nil {
		return nil, fmt.Errorf("download remote image %q: %w", src, err)
	}
	data, err := utils.ReadFile(localPath)
	if err != nil {
		return nil, fmt.Errorf("read downloaded remote image %q: %w", src, err)
	}
	if int64(len(data)) > utils.MaxImageSize {
		return nil, fmt.Errorf("remote image %q exceeds maximum size (%d bytes)", src, utils.MaxImageSize)
	}
	sourceName := src
	if parsed, parseErr := url.Parse(src); parseErr == nil && parsed.Path != "" {
		sourceName = parsed.Path
	}
	mediaType := utils.DetectImageMIME(sourceName, data)
	return buildImageAssetFromBytes(data, sourceName, mediaType, index), nil
}

func buildImageAssetFromBytes(data []byte, sourceName string, mediaType string, index int) *epubAsset {
	ext := strings.ToLower(filepath.Ext(sourceName))
	if ext == "" {
		ext = extensionForMediaType(mediaType)
	}
	if ext == "" {
		ext = ".bin"
	}

	filename := filepath.Base(sourceName)
	filename = sanitizeAssetFilename(strings.TrimSuffix(filename, filepath.Ext(filename)))
	if filename == "" {
		filename = fmt.Sprintf("img-%03d", index)
	}

	return &epubAsset{
		ID:        fmt.Sprintf("asset-img-%03d", index),
		Filename:  filepath.ToSlash(filepath.Join("assets", fmt.Sprintf("%s-%03d%s", filename, index, ext))),
		MediaType: mediaType,
		Data:      data,
	}
}

var nonAssetFilenamePattern = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeAssetFilename(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	name = nonAssetFilenamePattern.ReplaceAllString(name, "-")
	name = strings.Trim(name, "-.")
	return name
}

func extensionForMediaType(mediaType string) string {
	if ext, ok := utils.ImageExtForMIME(strings.ToLower(mediaType)); ok {
		return ext
	}
	return ""
}
