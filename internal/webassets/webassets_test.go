package webassets

import (
	"regexp"
	"strings"
	"testing"
)

// TestAlertsCSSCoversEveryKind: internal/markdown renders all five GitHub
// alert kinds; one missing from the light or the dark palette renders as a
// bare bar in that mode.
func TestAlertsCSSCoversEveryKind(t *testing.T) {
	css := AlertsCSS()
	for _, kind := range []string{"note", "tip", "important", "warning", "caution"} {
		for _, sel := range []string{
			".alert-" + kind + " {",
			".alert-" + kind + " .alert-title {",
			`html[data-theme="dark"] .alert-` + kind + " {",
			`html[data-theme="dark"] .alert-` + kind + " .alert-title {",
		} {
			if !strings.Contains(css, sel) {
				t.Errorf("alerts.css has no %q rule", sel)
			}
		}
	}
}

// TestDarkSelectorsAreQualified: a bare [data-theme="dark"] would also match
// the site's theme toggle button for dark mode.
func TestDarkSelectorsAreQualified(t *testing.T) {
	for _, m := range regexp.MustCompile(`(\S*)\[data-theme="dark"\]`).FindAllStringSubmatch(AlertsCSS(), -1) {
		if m[1] != "html" {
			t.Errorf("dark selector %q is not qualified with html", m[0])
		}
	}
}

// TestCommonJSExports: both web outputs call these through the "mdpress"
// global; renaming one breaks a script that is only exercised in a browser.
func TestCommonJSExports(t *testing.T) {
	js := CommonJS()
	if !strings.Contains(js, "\nvar mdpress = (function() {") {
		t.Error(`common.js must define the global "mdpress"`)
	}
	for _, name := range []string{"escapeHTML", "escapeRegExp", "highlightText", "copyText", "markAssetFailure"} {
		if !strings.Contains(js, "function "+name+"(") || !strings.Contains(js, name+": "+name) {
			t.Errorf("common.js should define and export %s", name)
		}
	}
}
