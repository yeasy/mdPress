package utils

import (
	"strings"
	"testing"
)

func TestSanitizeCSSBlocksEscapedLoads(t *testing.T) {
	for _, css := range []string{
		`@\69 mport "https://evil.test/a.css";`,
		`@\000069mport url(https://evil.test/a.css);`,
		`a{background:\75 rl(https://evil.test/p.png)}`,
		`a{background:url(http:\2f\2f evil.test/p.png)}`,
		`a{background:url("\68ttps://evil.test/p.png")}`,
		`a{background-image:image-set("https://evil.test/a.png" 1x)}`,
		`a{background-image:-webkit-image-set('//evil.test/a.png' 1x)}`,
		`a{background-image:image-set(url(https://evil.test/a.png) 1x)}`,
	} {
		out := SanitizeCSS(css)
		// What is left may still mention the host in a dead string; it must
		// not sit in anything that loads: @import, url(), image-set().
		norm := normalizeCSS(out)
		if strings.Contains(norm, "@import") || strings.Contains(norm, "url(http") || strings.Contains(norm, "url(//") ||
			strings.Contains(norm, `url("http`) || strings.Contains(norm, "image-set(") && strings.Contains(norm, "evil.test") {
			t.Errorf("SanitizeCSS(%q) = %q, still loads evil.test", css, out)
		}
	}
}

func TestSanitizeCSSKeepsLegitimateCSS(t *testing.T) {
	for _, css := range []string{
		`.w-1\/2{width:50%}`,
		`.\31 0{color:red}`,
		`q::before{content:"\201C"}`,
		`a{background:url(img/a.png)}`,
		`a{background:url("data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg'/>")}`,
		`a{background-image:image-set("img/a.png" 1x, "img/a@2x.png" 2x)}`,
	} {
		if out := SanitizeCSS(css); out != css {
			t.Errorf("SanitizeCSS(%q) changed it to %q", css, out)
		}
	}
	if got := SanitizeCSS(`a{font-family:\41 rial}`); got != `a{font-family:Arial}` {
		t.Errorf("a letter escape should become the letter, got %q", got)
	}
}

func TestSanitizeSVGBlocksEscapedLoads(t *testing.T) {
	for _, svg := range []string{
		`<svg><style>@\69 mport "https://evil.test/a.css";</style></svg>`,
		`<svg><rect style="fill:\75 rl(https://evil.test/x)"/></svg>`,
		`<svg><rect fill="\75 rl(https://evil.test/x)"/></svg>`,
		`<svg><rect style="background:image-set('https://evil.test/x' 1x)"/></svg>`,
		`<svg><style>rect{background:url(http:\2f\2f evil.test/x)}</style></svg>`,
		`<svg><image href="https://evil.test/a.png"/></svg>`,
		`<svg><image href="//evil.test/a.png"/></svg>`,
	} {
		if out, _ := SanitizeSVG(svg); strings.Contains(out, "evil.test") {
			t.Errorf("SanitizeSVG(%q) = %q, still loads evil.test", svg, out)
		}
	}
	for _, keep := range []string{`href="img/a.png"`, `href="#shape"`, `href="data:image/png;base64,AAAA"`} {
		if out, _ := SanitizeSVG(`<svg><image ` + keep + `/></svg>`); !strings.Contains(out, keep) {
			t.Errorf("SanitizeSVG dropped %s: %q", keep, out)
		}
	}
}

// TestCSSCommentsCannotHideLoads pins that a "/*" the browser reads as text
// (inside a string or an unquoted url) or a ")" inside a real comment cannot
// make the sanitizers skip a later external load.
func TestCSSCommentsCannotHideLoads(t *testing.T) {
	for _, css := range []string{
		`a{background:image-set(/*)*/"https://evil.test/x" 1x)}`,
		`a{background:src(/*)*/"https://evil.test/x")}`,
		`a{background:image-set(/*"*/ "https://evil.test/x" 1x)}`,
		`a{background:image-set("a\"b" "https://evil.test/x" 1x)}`,
		`a{background:url(/*x*/ "https://evil.test/x")}`,
	} {
		if out := SanitizeCSS(css); strings.Contains(out, "https://evil.test") {
			t.Errorf("SanitizeCSS(%q) = %q, still loads evil.test", css, out)
		}
	}

	for _, style := range []string{
		`.a{content:"/*"} body{background:url(https://evil.test/x)}`,
		`.a{content:'/*'} body{background:url(https://evil.test/x)} /* */`,
		`.a{background:url(/*)} .b{background:url(https://evil.test/x)} /* */`,
		`.a{content:"\"/*"} body{background:url(https://evil.test/x)}`,
		`.a{background:\75 rl(/*)} .b{background:url(https://evil.test/x)} /* */`,
	} {
		if svgCSSSafe(style) {
			t.Errorf("svgCSSSafe(%q) = true, want the external url seen", style)
		}
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><style>.a{content:"/*"} body{background:url(https://evil.test/x)}</style></svg>`
	if out, err := SanitizeSVG(svg); err != nil || strings.Contains(out, "evil.test") {
		t.Errorf("SanitizeSVG kept the external url: %q, %v", out, err)
	}

	// Real comments are still stripped before the checks.
	if !svgCSSSafe(`.a{fill:red /* url(https://evil.test/x) */}`) {
		t.Error("a url inside a real comment should not make the style unsafe")
	}
	if got := stripCSSComments(`a{content:"/*"}/* gone */b{}`); got != `a{content:"/*"}b{}` {
		t.Errorf("stripCSSComments = %q", got)
	}
}
