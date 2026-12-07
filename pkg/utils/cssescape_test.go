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
