package output

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/webassets"
)

// cssRule is one declaration block from a generated stylesheet.
type cssRule struct {
	AtRule   string // enclosing at-rule prelude, "" at the top level
	Selector string
	Body     string
}

// styleSection returns the contents of the template's first <style> element
// with comments removed, so brace counting sees only real CSS.
func styleSection(tmpl string) string {
	start := strings.Index(tmpl, "<style>")
	end := strings.Index(tmpl, "</style>")
	if start < 0 || end < start {
		return ""
	}
	css := tmpl[start+len("<style>") : end]
	for {
		open := strings.Index(css, "/*")
		if open < 0 {
			return css
		}
		closing := strings.Index(css[open:], "*/")
		if closing < 0 {
			return css[:open]
		}
		css = css[:open] + css[open+closing+2:]
	}
}

// parseCSSRules walks a stylesheet and returns its declaration blocks. It is
// deliberately naive (brace counting only), which is enough for the
// generator's own hand-written CSS.
func parseCSSRules(css string) []cssRule {
	var rules []cssRule
	var atRules []string
	var prelude strings.Builder
	for i := 0; i < len(css); i++ {
		switch css[i] {
		case '{':
			head := normalizeSelector(prelude.String())
			prelude.Reset()
			if strings.HasPrefix(head, "@") {
				atRules = append(atRules, head)
				continue
			}
			depth := 1
			start := i + 1
			j := start
			for ; j < len(css) && depth > 0; j++ {
				switch css[j] {
				case '{':
					depth++
				case '}':
					depth--
				}
			}
			rules = append(rules, cssRule{
				AtRule:   strings.Join(atRules, " "),
				Selector: head,
				Body:     css[start : j-1],
			})
			i = j - 1
		case '}':
			prelude.Reset()
			if len(atRules) > 0 {
				atRules = atRules[:len(atRules)-1]
			}
		default:
			prelude.WriteByte(css[i])
		}
	}
	return rules
}

func normalizeSelector(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var cssColorPattern = regexp.MustCompile(`(?:^|[;{\s])color:\s*(#[0-9a-fA-F]{3,8}|var\(--reader-[a-z-]+\))`)

// ruleColor returns the `color` value declared by the rule with the given
// selector. The second result is false when no such rule (or no such
// declaration) exists, so a renamed selector fails the test instead of
// silently skipping it.
func ruleColor(rules []cssRule, selector string) (string, bool) {
	for _, rule := range rules {
		if rule.Selector != selector || strings.Contains(rule.AtRule, "print") {
			continue
		}
		if m := cssColorPattern.FindStringSubmatch(rule.Body); m != nil {
			return m[1], true
		}
	}
	return "", false
}

// relativeLuminance implements the WCAG 2.1 definition for an sRGB hex color.
func relativeLuminance(hex string) float64 {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	channel := func(offset int) float64 {
		v, err := strconv.ParseUint(hex[offset:offset+2], 16, 8)
		if err != nil {
			return 0
		}
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(0) + 0.7152*channel(2) + 0.0722*channel(4)
}

func contrastRatio(fg, bg string) float64 {
	l1, l2 := relativeLuminance(fg), relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestContrastRatioMatchesWCAGReference(t *testing.T) {
	// Black on white is the WCAG maximum, 21:1.
	if got := contrastRatio("#000000", "#ffffff"); math.Abs(got-21) > 0.01 {
		t.Errorf("contrastRatio(black, white) = %.2f, want 21", got)
	}
	// #767676 on white is the canonical "just passes AA" grey.
	if got := contrastRatio("#767676", "#ffffff"); got < 4.5 || got > 4.6 {
		t.Errorf("contrastRatio(#767676, white) = %.2f, want ~4.54", got)
	}
}

// TestSiteMutedTextMeetsAA checks every de-emphasized body-size text token in
// the generated site CSS against the WCAG AA 4.5:1 threshold, in both color
// schemes. These are breadcrumbs, page footers, the search panel and the
// sidebar metadata: none of them is large text, so none of them qualifies for
// the relaxed 3:1 bar.
func TestSiteMutedTextMeetsAA(t *testing.T) {
	// The stylesheet is no longer inlined in sitePageTemplate; siteCSSSource
	// returns the shared assets/*.css body the pages link to.
	rules := parseCSSRules(siteCSSSource())
	light, dark := look(t, ":root"), look(t, `html[data-theme="dark"]`)

	const lightNavigation = "#f5f0e6" // Darkest built-in light background for the sidebar and chapter links.
	page := []string{light["paper"], dark["paper"]}
	navigation := []string{lightNavigation, dark["soft"]}
	keys := []string{light["hover"], dark["hover"]}

	cases := []struct {
		selector    string
		backgrounds []string
	}{
		{".sidebar-subtitle", navigation},
		{".sidebar-author", navigation},
		{".sidebar-description", navigation},
		{".nav-item", navigation},
		{".nav-section", navigation},
		{".bc-sep", page},
		{".page-breadcrumb", page},
		{".page-toc-nav a", page},
		{".page-meta, .build-meta", page},
		{".page-count", page},
		{".page-nav .nav-label", navigation},
		{".search-result-path", keys},
		{".search-result-snippet", keys},
		{".search-status", page},
		{".search-input::placeholder", page},
		{".header-search-btn", keys},
		{".search-empty", page},
		{".search-footer", keys},
	}

	for _, tc := range cases {
		color, ok := ruleColor(rules, tc.selector)
		if !ok {
			t.Errorf("no color declaration found for %q; update the selector list if it was renamed", tc.selector)
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(color, "var(--reader-"), ")")
		for i, names := range []map[string]string{light, dark} {
			if ratio := contrastRatio(names[name], tc.backgrounds[i]); ratio < 4.5 {
				t.Errorf("%s: %s %s on %s is %.2f:1, below the WCAG AA minimum of 4.5:1",
					tc.selector, name, names[name], tc.backgrounds[i], ratio)
			}
		}
	}
}

// look returns the colors that the given rule of webassets/look.css names.
func look(t *testing.T, selector string) map[string]string {
	t.Helper()
	colors := make(map[string]string)
	comments := regexp.MustCompile(`(?s)/\*.*?\*/`)
	for _, rule := range parseCSSRules(comments.ReplaceAllString(webassets.LookCSS(), "")) {
		if rule.Selector != selector {
			continue
		}
		for _, m := range regexp.MustCompile(`--(?:reader|color)-([a-z-]+): (?:var\(--color-link, )?(#[0-9a-f]{6,8})`).FindAllStringSubmatch(rule.Body, -1) {
			colors[m[1]] = m[2]
		}
	}
	if colors["paper"] == "" || colors["link"] == "" {
		t.Fatalf("look.css has no colors for %q", selector)
	}
	return colors
}

func TestSitePrintStylesKeepSyntaxHighlighting(t *testing.T) {
	var printCSS string
	for _, rule := range parseCSSRules(siteCSSSource()) {
		if strings.Contains(rule.AtRule, "print") {
			printCSS += rule.Selector + "{" + rule.Body + "}\n"
		}
	}
	if printCSS == "" {
		t.Fatal("no @media print rules found")
	}
	if strings.Contains(printCSS, "\n*{") || strings.HasPrefix(printCSS, "*{") {
		t.Error("a blanket `* { color: black !important }` flattens every printed code block to monochrome")
	}
	if !strings.Contains(printCSS, "*:not(pre):not(pre *){") {
		t.Error("the print color reset should exempt code blocks")
	}
	if strings.Contains(printCSS, "a::after{") {
		t.Error("printing the href of every relative link buries the text in paths; restrict it to external links")
	}
	if !strings.Contains(printCSS, `a[href^="http"]::after{`) {
		t.Error("external link hrefs should still be printed")
	}
}

func TestSiteMobileHeaderStaysCompact(t *testing.T) {
	var mobileCSS string
	for _, rule := range parseCSSRules(siteCSSSource()) {
		if strings.Contains(rule.AtRule, "max-width: 768px") {
			mobileCSS += rule.Selector + "{" + rule.Body + "}\n"
		}
	}
	if mobileCSS == "" {
		t.Fatal("no phone-width media query found")
	}
	// Without these the breadcrumb wraps onto extra lines and grows the sticky
	// header until it covers a quarter of the viewport.
	if !strings.Contains(mobileCSS, "text-overflow: ellipsis") {
		t.Error("phone breadcrumbs should truncate rather than wrap")
	}
	if !strings.Contains(mobileCSS, "min-width: 0") {
		t.Error("the breadcrumb needs min-width:0 for truncation to take effect inside a flex header")
	}
}

func TestSiteAnchorOffsetTracksHeaderHeight(t *testing.T) {
	if !strings.Contains(siteSourceBundle, "scroll-margin-top: var(--header-h, 64px)") {
		t.Error("anchor scroll offset should follow the measured header height, not a fixed 64px")
	}
	if !strings.Contains(siteSourceBundle, "setProperty('--header-h'") {
		t.Error("the page script should measure the header and publish --header-h")
	}
	if !strings.Contains(siteSourceBundle, "ResizeObserver") {
		t.Error("--header-h should be re-measured when the header resizes")
	}
}

func TestSiteCodeBlocksShowLanguageLabel(t *testing.T) {
	if !strings.Contains(siteSourceBundle, ".code-wrapper[data-lang]::before") {
		t.Error("site code blocks should render a language label like the standalone HTML build does")
	}
	if !strings.Contains(siteSourceBundle, "content: attr(data-lang)") {
		t.Error("the language label should come from the data-lang attribute")
	}
	if !strings.Contains(siteSourceBundle, "wrapper.setAttribute('data-lang', lang)") {
		t.Error("addCopyButtons should copy the fence language onto the wrapper")
	}
}

// Each page's landmarks are distinguishable by screen readers and axe-core:
// the two navigation regions carry names, the page outline is a named <nav>
// rather than an <aside> given role="navigation", and the 404 page has a
// <main>.
func TestSiteLandmarks(t *testing.T) {
	for _, want := range []string{
		`<nav id="mdpress:sidebar-nav" class="sidebar" aria-label="{{.UI.TableOfContents}}"`,
		`<nav class="page-toc-nav" aria-label="{{.UI.OnThisPage}}">`,
	} {
		if !strings.Contains(siteHTMLTemplateFile, want) {
			t.Errorf("site template lacks %s", want)
		}
	}
	if strings.Contains(siteHTMLTemplateFile, `role="navigation"`) {
		t.Error(`site template gives an element role="navigation"; use <nav>`)
	}
	if !strings.Contains(site404TemplateFile, `<main class="notfound">`) {
		t.Error("404 page has no <main> landmark")
	}
}
