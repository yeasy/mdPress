// Package webassets holds the stylesheet and script fragments that mdPress's
// browser outputs have in common — the multi-page site (internal/output), the
// single-file HTML and the PDF source document (internal/renderer) — so each
// is written, and fixed, once.
//
// Dark mode, in every output, is data-theme="dark" on the <html> element.
// Stylesheets select it as html[data-theme="dark"], never as a bare
// [data-theme="dark"]: the site's theme toggle buttons carry data-theme too.
package webassets

import (
	_ "embed" // the shared CSS and JS files
	"strings"
)

//go:embed look.css
var lookCSS string

//go:embed content.css
var contentCSS string

//go:embed tall.css
var tallCSS string

//go:embed reading.css
var readingCSS string

// The scripts are embedded minified; "make assets" writes them from the sources
// beside min/.
//
//go:embed min/common.js
var commonJS string

//go:embed min/phrases.js
var phrasesJS string

//go:embed blockpatch.js
var blockPatchJS string

// BlockPatchJS returns the script that puts in only the blocks of a rebuilt
// chapter that changed. Only previews carry it; the reader calls it when it is
// there.
func BlockPatchJS() string { return blockPatchJS }

// LookCSS returns the colors, text sizes, corners and durations that the site
// and the editor refer to by name, light and dark. The Mac app repeats the ones
// it needs in ReaderLook.swift; a test holds the two together.
func LookCSS() string { return lookCSS }

// ContentCSS returns the stylesheet of the components mdPress generates inside
// chapters — GitHub-style callouts (> [!NOTE] …) and build-time PlantUML
// diagrams — light and dark.
func ContentCSS() string { return contentCSS }

// ContentLightCSS returns ContentCSS without its rules for dark mode and more
// contrast, for outputs
// such as the ePub where the reading system, not the book, decides on night
// mode and no data-theme attribute is ever set.
func ContentLightCSS() string {
	var b strings.Builder
	before, more, _ := strings.Cut(contentCSS, "@media screen and (prefers-contrast: more) {\n")
	_, after, _ := strings.Cut(more, "\n}\n")
	for _, line := range strings.SplitAfter(before+after, "\n") {
		if strings.HasPrefix(line, `html[data-theme="dark"]`) {
			continue
		}
		b.WriteString(line)
	}
	return b.String()
}

// TallBlocksCSS returns the styles of long code blocks and diagrams that show
// their beginning and a button for the rest. Only for outputs that run
// CommonJS.
func TallBlocksCSS() string { return tallCSS }

// ReadingCSS returns the rules for line breaks and for Chinese beside Latin in
// running text. Only for outputs that run CommonJS, which marks where Chinese
// lines may end.
func ReadingCSS() string { return readingCSS }

// CommonJS returns the helpers both web outputs' scripts use — HTML escaping,
// search-match highlighting, copy to clipboard, CDN failure notices, fitting of
// tall blocks, Chinese line breaks between words — as a script defining the single global "mdpress". Include it before the script
// that uses it.
func CommonJS() string { return commonJS + "\n" + phrasesJS }
