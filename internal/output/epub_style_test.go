package output

import (
	"strings"
	"testing"
)

// TestEpubChaptersShareTheBaseStylesheet: every chapter used to repeat the
// same inline <style> block for images and figures. The rules now live once
// in style.css, ahead of the theme so the theme and custom CSS still win.
func TestEpubChaptersShareTheBaseStylesheet(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Style"})
	gen.SetCSS("figcaption { color: red; }")
	xhtml, _ := gen.wrapXHTML("One", `<figure><img src="a.png" alt="a"/><figcaption>A</figcaption></figure>`)
	if strings.Contains(xhtml, "<style") {
		t.Errorf("chapter should not carry an inline stylesheet:\n%s", xhtml)
	}
	css := gen.stylesheet()
	base := strings.Index(css, "figcaption { text-align: center;")
	custom := strings.Index(css, "figcaption { color: red; }")
	if base < 0 {
		t.Fatalf("style.css lacks the figure base rules:\n%s", css)
	}
	if custom < base {
		t.Error("custom CSS must come after the base rules so it still wins")
	}
}

func TestEpubReadingFlow(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "Style"})
	gen.SetCSS(".chroma .line { display: block; }")
	css := gen.stylesheet()
	for _, rule := range []string{
		"page-break-after: avoid", "orphans:", "overflow-wrap: anywhere",
		"white-space: break-spaces", "vertical-align: top", "pre code { color: inherit",
		".chroma .line { display: inline; }", "audio { max-width: 100%",
		"tr:has(> :last-child:nth-child(-n+3)) > * { min-width: min(5ch, 20vw)",
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("reading systems need %q even without a theme", rule)
		}
	}
	flow := strings.Index(css, ".chroma .line { display: inline; }")
	if flow < strings.LastIndex(css, ".chroma .line { display: flex; }") || flow > strings.Index(css, ".chroma .line { display: block; }") {
		t.Error("apply reading flow after syntax highlighting and before author CSS")
	}
}
