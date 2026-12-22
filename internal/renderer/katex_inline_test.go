package renderer

import (
	"regexp"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/katex"
)

// mathSpanFixture is the markup internal/markdown emits for one inline and one
// display formula, HTML-escaped exactly the way the pipeline escapes it.
const mathSpanFixture = `<p>Inline <span class="math math-inline">$E = mc^2$</span> energy.</p>` +
	`<p><span class="math math-display">$$\int_0^\infty e^{-x^2}\,dx = \frac{\sqrt{\pi}}{2}$$</span></p>`

var fontFaceBlock = regexp.MustCompile(`(?s)@font-face\{.*?\}`)

// TestInlineKaTeXFontsLeavesNoRelativeReference is the property that makes the
// single-file HTML honest: after the rewrite there is nothing left for a
// browser to fetch. A surviving url(fonts/…) is a glyph that silently falls
// back to the system serif in every copy of the document.
func TestInlineKaTeXFontsLeavesNoRelativeReference(t *testing.T) {
	markup, mathErrs := katex.RenderMathSpans(mathSpanFixture)
	if len(mathErrs) > 0 {
		t.Fatalf("render fixture: %v", mathErrs)
	}
	css, err := katexInlineStylesheet(markup)
	if err != nil {
		t.Fatalf("katexInlineStylesheet: %v", err)
	}

	if strings.Contains(css, "url(fonts/") {
		t.Error("stylesheet still references fonts by relative path")
	}
	if strings.Contains(css, ".woff2)") || strings.Contains(css, ".ttf)") {
		t.Error("stylesheet still references a font file rather than a data URI")
	}

	// Every @font-face must resolve, and the count must match the fonts that
	// ship for this markup — a rewrite that quietly dropped half the faces
	// would pass the two checks above.
	assets, err := katex.SubsetAssets(markup)
	if err != nil {
		t.Fatalf("katex.SubsetAssets: %v", err)
	}
	wantFonts := 0
	for _, a := range assets {
		if strings.HasPrefix(a.Path, "fonts/") {
			wantFonts++
		}
	}
	if wantFonts == 0 {
		t.Fatal("the vendored KaTeX distribution packages no fonts")
	}

	faces := fontFaceBlock.FindAllString(css, -1)
	if len(faces) != wantFonts {
		t.Errorf("got %d @font-face rules for %d packaged fonts", len(faces), wantFonts)
	}
	for _, face := range faces {
		if !strings.Contains(face, "url(data:font/woff2;base64,") {
			t.Errorf("@font-face does not resolve to a data URI: %.120s", face)
		}
	}
	if got := strings.Count(css, "url(data:font/woff2;base64,"); got != wantFonts {
		t.Errorf("got %d embedded fonts, want %d", got, wantFonts)
	}
}

// TestInlineKaTeXFontsRejectsAnUnresolvableReference pins the build error. A
// font the packager forgot must stop the build; a warning would ship a
// document that looks fine to whoever built it and wrong to every reader.
func TestInlineKaTeXFontsRejectsAnUnresolvableReference(t *testing.T) {
	_, err := inlineKaTeXFonts(
		"@font-face{font-family:KaTeX_AMS;src:url(fonts/KaTeX_Missing.woff2) format(\"woff2\")}",
		[]katex.Asset{{Path: "fonts/KaTeX_AMS-Regular.woff2", MediaType: "font/woff2", Data: []byte("x")}},
	)
	if err == nil {
		t.Fatal("expected an unresolvable font reference to be a build error")
	}
	if !strings.Contains(err.Error(), "fonts/KaTeX_Missing.woff2") {
		t.Errorf("error should name the missing font, got: %v", err)
	}
}

func TestStandaloneEmbedsRenderedMathAndFonts(t *testing.T) {
	html := renderStandalone(t, mathSpanFixture)

	if strings.Contains(html, `class="math math-`) {
		t.Error("the document still carries unrendered math spans")
	}
	if !strings.Contains(html, "katex-mathml") {
		t.Error("the document carries no rendered KaTeX markup")
	}
	if !strings.Contains(html, "url(data:font/woff2;base64,") {
		t.Error("the KaTeX fonts were not embedded")
	}
	for _, forbidden := range []string{"katex@", "renderMathInElement", "auto-render.min.js", "url(fonts/"} {
		if strings.Contains(html, forbidden) {
			t.Errorf("the document still depends on external KaTeX: found %q", forbidden)
		}
	}
}

// TestStandaloneWithoutMathCarriesNoKaTeX is the cost check. The KaTeX
// stylesheet is ~390 KB of base64 fonts; a book that never writes a formula
// must not pay for it just because the feature exists.
func TestStandaloneWithoutMathCarriesNoKaTeX(t *testing.T) {
	withoutMath := renderStandalone(t, `<p>Plain prose, no formulas at all.</p>`)

	for _, forbidden := range []string{"KaTeX_", "url(data:font/woff2;base64,", `class="katex`, ".katex{", ".katex {"} {
		if strings.Contains(withoutMath, forbidden) {
			t.Errorf("a book without math should not carry %q", forbidden)
		}
	}

	withMath := renderStandalone(t, mathSpanFixture)
	if len(withMath) <= len(withoutMath) {
		t.Fatalf("sanity: the math document (%d bytes) should be larger than the plain one (%d bytes)",
			len(withMath), len(withoutMath))
	}
	// A few KB of slack would mean the fonts did not actually make it in;
	// the fixture draws on KaTeX_Main, KaTeX_Math and KaTeX_Size fonts, so
	// well over 100 KB of base64 must be there — but not all twenty faces,
	// which a fixture with no blackboard, script or fraktur letters never uses.
	grew := len(withMath) - len(withoutMath)
	if grew < 100*1024 {
		t.Errorf("math added only %d bytes; the embedded fonts are missing", grew)
	}
	if grew > 300*1024 {
		t.Errorf("math added %d bytes; unused KaTeX font families are being embedded", grew)
	}
}
