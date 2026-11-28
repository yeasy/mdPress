// Package webassets holds the stylesheet and script fragments that mdPress's
// browser outputs have in common — the multi-page site (internal/output), the
// single-file HTML and the PDF source document (internal/renderer) — so each
// is written, and fixed, once.
//
// Dark mode, in every output, is data-theme="dark" on the <html> element.
// Stylesheets select it as html[data-theme="dark"], never as a bare
// [data-theme="dark"]: the site's theme toggle buttons carry data-theme too.
package webassets

import _ "embed" // the shared CSS and JS files

//go:embed alerts.css
var alertsCSS string

//go:embed common.js
var commonJS string

// AlertsCSS returns the stylesheet of GitHub-style callouts (> [!NOTE] …),
// light and dark, for the markup internal/markdown emits.
func AlertsCSS() string { return alertsCSS }

// CommonJS returns the helpers both web outputs' scripts use — HTML escaping,
// search-match highlighting, copy to clipboard, CDN failure notices — as a
// script defining the single global "mdpress". Include it before the script
// that uses it.
func CommonJS() string { return commonJS }
