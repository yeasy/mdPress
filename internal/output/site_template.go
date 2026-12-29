package output

import (
	"crypto/sha256"
	_ "embed" // the site's page templates, stylesheet and script
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/webassets"
	"github.com/yeasy/mdpress/pkg/utils"
)

// The site's HTML, CSS and JavaScript live in assets/ as ordinary files, so
// they get an editor's syntax highlighting and linting rather than sitting in
// Go string literals.

// siteHTMLTemplateFile is the page template. The stylesheet and the site
// script used to be inlined into every page; they are now written once to
// assets/ and linked. Inlining them cost ~105 KB per page: mdPress's own
// 30-page manual built a 4.4 MB site out of 268 KB of Markdown, 75% of it the
// same bytes repeated, none of it cacheable across pages.
//
//go:embed assets/site.html.tmpl
var siteHTMLTemplateFile string

// site404TemplateFile is the "page not found" fallback served by hosts such as
// GitHub Pages and Netlify for unknown URLs. It is a small standalone page (no
// sidebar/search shell) because it may be served at any URL depth, where the
// regular page assets would not resolve.
//
//go:embed assets/site_404.html.tmpl
var site404TemplateFile string

// siteBaseCSS is the site-wide stylesheet, written once per build to
// assets/mdpress-<hash>.css. The theme CSS is appended to it — see
// siteStylesheet.
//
//go:embed assets/site.css
var siteBaseCSS string

// siteLayoutOverridesCSS closes the stylesheet after the theme CSS, so the
// site's own layout rules keep winning over whatever the theme sets.
//
//go:embed assets/site_overrides.css
var siteLayoutOverridesCSS string

// siteScriptFile is the site behavior — theme toggle, SPA router, sidebar,
// search, code copy. CDN URLs appear in it as {{MERMAID_CDN_URL}}-style
// placeholders; see siteScriptJS.
//
//go:embed assets/min/site.js
var siteScriptFile string

// pagesJS and pagesCSS show a chapter as two facing pages on a wide screen.
//
//go:embed assets/min/pages.js
var pagesJS string

//go:embed assets/pages.css
var pagesCSS string

// lineNumbersJS numbers the lines of the text in the margin.
//
//go:embed assets/min/line_numbers.js
var lineNumbersJS string

//go:embed assets/min/reader.js
var readerShellJS string

//go:embed assets/min/reader_notes.js
var readerNotesJS string

//go:embed assets/min/reader_ask.js
var readerAskJS string

//go:embed assets/min/reader_preview.js
var readerPreviewJS string

//go:embed assets/reader_links.css
var readerLinksCSS string

//go:embed assets/reader.css
var readerCSS string

// The template files end with a newline like any text file; the rendered pages
// do not.
var (
	sitePageTemplate = strings.TrimSuffix(siteHTMLTemplateFile, "\n")
	site404Template  = strings.TrimSuffix(site404TemplateFile, "\n")
)

// siteScriptJS is the site script, behind the helpers it shares with the
// single-file HTML and with its CDN placeholders resolved, written once per
// build to assets/mdpress-<hash>.js. It carries no per-page state; it reads
// __mdpressPage, which each page sets inline just before loading it.
//
// The scripts are embedded minified: "make assets" writes assets/min from the
// sources in assets.
var siteShareScriptJS = webassets.CommonJS() + "\n" + siteScriptFile

var siteScriptJS = webassets.CommonJS() + "\n" + pagesJS + "\n" + lineNumbersJS + "\n" + utils.ResolveCDNPlaceholders(siteScriptFile) + "\n" +
	strings.Replace(readerShellJS, "{{READER_ASK_FILE}}", readerAskFile, 1) + "\n" + readerNotesJS + "\n" + readerPreviewJS

// readerAskFile is the question tool, which most readers never open. It is a
// file of its own in assets/, and reader.js loads it when it is needed.
var readerAskFile = hashedAssetName("reader-ask-", readerAskJS, ".js")

// hashedAssetName names a file after its contents, so a host can cache it
// indefinitely and a new build never meets an old copy.
func hashedAssetName(prefix, body, suffix string) string {
	sum := sha256.Sum256([]byte(body))
	return prefix + hex.EncodeToString(sum[:8]) + suffix
}

// siteStylesheet assembles the single stylesheet every page links to: the names
// of the colors and sizes, the styles shared with the other outputs, the site's own, the theme, and the
// layout rules that must outrank the theme.
func siteStylesheet(themeCSS string) string {
	return webassets.LookCSS() + webassets.ContentCSS() + webassets.TallBlocksCSS() + webassets.ReadingCSS() + siteBaseCSS + themeCSS + "\n" + siteLayoutOverridesCSS + "\n" + readerCSS + "\n" + readerLinksCSS + pagesCSS
}

// sharedSiteAssets holds the site-root-relative paths of the stylesheet and
// script that every page links to.
type sharedSiteAssets struct {
	stylesheet string
	script     string
}

// writeSharedSiteAssets writes the stylesheet and the site script into the
// output's assets/ directory.  Their names carry a hash of their contents so a
// host can cache them indefinitely and a reader never gets last build's script
// against this build's markup — the same trick the image extractor uses.
func writeSharedSiteAssets(assets *assetExtractor, themeCSS string, readingShare, readingPreview bool) (sharedSiteAssets, error) {
	script := siteScriptJS
	if readingShare {
		script = siteShareScriptJS
	}
	if readingPreview {
		// The Mac app shows a rebuilt chapter in the page already open.
		script = webassets.BlockPatchJS() + script
	}
	dir := filepath.Join(assets.outputDir, siteAssetDir)
	if err := utils.EnsureDir(dir); err != nil {
		return sharedSiteAssets{}, fmt.Errorf("failed to create site asset directory: %w", err)
	}
	var shared sharedSiteAssets
	files := []struct {
		suffix string
		body   string
		dest   *string
	}{
		{".css", siteStylesheet(themeCSS), &shared.stylesheet},
		{".js", script, &shared.script},
	}
	for _, f := range files {
		name := hashedAssetName("mdpress-", f.body, f.suffix)
		if err := assets.writeFile(filepath.Join(dir, name), []byte(f.body)); err != nil {
			return sharedSiteAssets{}, fmt.Errorf("failed to write %s: %w", name, err)
		}
		*f.dest = siteAssetDir + "/" + name
	}
	// The desktop app has its own reading tools, and a shared copy has none.
	if !readingShare && !readingPreview {
		if err := assets.writeFile(filepath.Join(dir, readerAskFile), []byte(readerAskJS)); err != nil {
			return sharedSiteAssets{}, fmt.Errorf("failed to write %s: %w", readerAskFile, err)
		}
	}
	return shared, nil
}
