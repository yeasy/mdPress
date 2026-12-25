package renderer

import (
	_ "embed" // the document templates and their stylesheets and scripts
	"encoding/json"
	"fmt"
	"html/template"
	"strings"

	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/webassets"
)

// The HTML, CSS and JavaScript the renderers emit live in assets/ as ordinary
// files, so they get an editor's syntax highlighting and linting rather than
// sitting in Go string literals. A document template pulls its stylesheet and
// script in by name ({{template "standalone.css"}}), including the fragments it
// shares with the site from internal/webassets; the partials are parsed
// into the same template set, so html/template escapes them in the CSS or JS
// context they are included in.
//
// CDN URLs and their integrity digests are written as {{MERMAID_CDN_URL}}-style
// placeholders and filled in from pkg/utils before parsing, so the pinned
// versions are defined in exactly one place.

// pdfDocumentTemplate is the HTML document Chromium prints to PDF.
// Template variables:
//
//	.Title - Book title
//	.Author - Book author
//	.CSS - Complete CSS bundle including theme and custom styles
//	.CoverHTML - Cover HTML content
//	.TOCHTML - Table of contents HTML
//	.Chapters - Chapter array, each with .Title .ID .Content
//	.Watermark, .WatermarkOpacity - Optional diagonal print watermark
//
//go:embed assets/pdf.html.tmpl
var pdfDocumentTemplate string

// pdfCSS is the print stylesheet included by pdfDocumentTemplate.
//
//go:embed assets/pdf.css
var pdfCSS string

// standaloneDocumentTemplate is the self-contained single-page HTML document.
//
//go:embed assets/standalone.html.tmpl
var standaloneDocumentTemplate string

// standaloneCSS is the app-shell stylesheet of the single-page HTML: color
// variables, layout, typography, callouts, tables, code blocks and theming.
//
//go:embed assets/standalone.css
var standaloneCSS string

// standaloneJS is the single-page HTML's behavior: theme switching,
// navigation, search, code block enhancements, tables, lightbox and more.
//
//go:embed assets/standalone.js
var standaloneJS string

// standaloneWebReset is appended AFTER theme.ToCSS() (and the syntax-highlight
// stylesheets) in the CSS bundle assembled by StandaloneHTMLRenderer.Render.
// ToCSS targets paged/PDF output — page margins in mm, pt font sizing,
// pre-wrap/break-all code, and framed tables — so this block re-asserts the
// web app-shell layout values, letting the theme palette apply without the
// print layout leaking into the standalone document.
//
//go:embed assets/standalone_web_reset.css
var standaloneWebReset string

// templatePartial is a stylesheet or script a document template includes by name.
type templatePartial struct {
	name string
	body string
}

// parseDocumentTemplate parses doc into t together with the partials it
// includes, resolving CDN placeholders in every file with resolve first.
func parseDocumentTemplate(t *template.Template, resolve func(string) string, doc string, partials ...templatePartial) (*template.Template, error) {
	if _, err := t.Parse(resolve(doc)); err != nil {
		return nil, err
	}
	for _, p := range partials {
		if _, err := t.New(p.name).Parse(resolve(p.body)); err != nil {
			return nil, fmt.Errorf("%s: %w", p.name, err)
		}
	}
	return t, nil
}

// newPDFTemplate parses the PDF source document template.
func newPDFTemplate(resolve func(string) string) (*template.Template, error) {
	return parseDocumentTemplate(template.New("book"), resolve, pdfDocumentTemplate,
		templatePartial{"pdf.css", pdfCSS},
		templatePartial{"content.css", webassets.ContentCSS()})
}

// alertIconsJSON maps an alert's class to its icon, for the script that makes
// alerts of quotes that open with a bold label.
func alertIconsJSON() string {
	icons := map[string]string{}
	for _, kind := range []string{"NOTE", "TIP", "IMPORTANT", "WARNING", "CAUTION"} {
		icons[strings.ToLower(kind)] = markdown.AlertIcon(kind)
	}
	data, _ := json.Marshal(icons) //nolint:errcheck // strings always encode
	return string(data)
}

// newStandaloneTemplate parses the single-page HTML document template.
func newStandaloneTemplate(resolve func(string) string) (*template.Template, error) {
	t := template.New("standalone").Funcs(template.FuncMap{
		"safeHTML": func(s template.HTML) template.HTML { return s },
	})
	return parseDocumentTemplate(t, resolve, standaloneDocumentTemplate,
		templatePartial{"standalone.css", standaloneCSS},
		templatePartial{"content.css", webassets.ContentCSS()},
		templatePartial{"tall.css", webassets.TallBlocksCSS()},
		templatePartial{"reading.css", webassets.ReadingCSS()},
		templatePartial{"common.js", webassets.CommonJS()},
		templatePartial{"standalone.js", strings.Replace(standaloneJS, "var ALERT_ICONS = {};", "var ALERT_ICONS = "+alertIconsJSON()+";", 1)})
}
