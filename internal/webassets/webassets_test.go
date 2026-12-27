package webassets

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestAlertsCSSCoversEveryKind: internal/markdown renders all five GitHub
// alert kinds; one missing from the light or the dark palette renders as a
// bare bar in that mode.
func TestContentCSSCoversEveryKind(t *testing.T) {
	css := ContentCSS()
	for _, kind := range []string{"note", "tip", "important", "warning", "caution"} {
		for _, sel := range []string{
			".alert-" + kind + " {",
			".alert-" + kind + " .alert-title {",
			`html[data-theme="dark"] .alert-` + kind + " {",
			`html[data-theme="dark"] .alert-` + kind + " .alert-title {",
		} {
			if !strings.Contains(css, sel) {
				t.Errorf("content.css has no %q rule", sel)
			}
		}
	}
}

// TestDarkSelectorsAreQualified: a bare [data-theme="dark"] would also match
// the site's theme toggle button for dark mode.
func TestDarkSelectorsAreQualified(t *testing.T) {
	for _, m := range regexp.MustCompile(`(\S*)\[data-theme="dark"\]`).FindAllStringSubmatch(ContentCSS(), -1) {
		if m[1] != "html" {
			t.Errorf("dark selector %q is not qualified with html", m[0])
		}
	}
}

// TestCommonJSExports: both web outputs call these through the "mdpress"
// global; renaming one breaks a script that is only exercised in a browser.
func TestCommonJSExports(t *testing.T) {
	source, err := os.ReadFile("common.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(source)
	if !strings.Contains(js, "\nvar mdpress = (function() {") {
		t.Error(`common.js must define the global "mdpress"`)
	}
	for _, name := range []string{"escapeHTML", "escapeRegExp", "highlightText", "copyText", "markAssetFailure", "reveal", "revealInline", "rememberInline", "movedInline", "scrolledPast", "singleTouch", "movesMatch"} {
		if !strings.Contains(js, "function "+name+"(") || !strings.Contains(js, name+": "+name) {
			t.Errorf("common.js should define and export %s", name)
		}
	}
}

// Books carry the minified scripts, which "make assets" writes from the
// sources. Each names the digest of the source it was made from.
func TestMinifiedScriptsMatchTheirSources(t *testing.T) {
	var files []string
	for _, dir := range []string{"min", "../output/assets/min"} {
		found, err := filepath.Glob(filepath.Join(dir, "*.js"))
		if err != nil || len(found) == 0 {
			t.Fatalf("no minified scripts in %s: %v", dir, err)
		}
		files = append(files, found...)
	}
	for _, file := range files {
		minified, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(file)
		source, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", name))
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(source)
		want := fmt.Sprintf("/* %s %x */\n", strings.TrimSuffix(name, ".js"), digest[:8])
		if !strings.HasPrefix(string(minified), want) {
			t.Errorf("%s is out of date: run \"make assets\" and commit the result", file)
		}
	}
}

func TestContentLightCSSDropsDarkRules(t *testing.T) {
	light := ContentLightCSS()
	if strings.Contains(light, "data-theme") {
		t.Errorf("light callout CSS still carries dark rules:\n%s", light)
	}
	for _, kind := range []string{"note", "tip", "important", "warning", "caution"} {
		if !strings.Contains(light, ".alert-"+kind+" {") {
			t.Errorf("light callout CSS lacks .alert-%s", kind)
		}
	}
}
