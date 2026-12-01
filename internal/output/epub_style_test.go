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
