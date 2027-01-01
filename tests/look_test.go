package tests

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/webassets"
)

// The stylesheets that take every color, text size, corner and duration from
// internal/webassets/look.css.
var lookStylesheets = []string{
	"../internal/output/assets/site.css",
	"../internal/output/assets/site_overrides.css",
	"../internal/output/assets/reader.css",
	"../internal/output/assets/reader_links.css",
	"../internal/output/assets/pages.css",
	"../internal/output/assets/site_404.html.tmpl",
	"../internal/server/assets/editor.css",
	"../internal/server/assets/livereload.css",
	"../internal/server/assets/publish_check.css",
	"../internal/server/assets/shelf.css",
	"../internal/server/assets/shelf_link.css",
	"../desktop/macos/live-preview/editor.css",
	"../desktop/macos/live-preview/passage.css",
}

var (
	cssComment     = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssDeclaration = regexp.MustCompile(`(?:^|[;{\s])(-?-?[a-z][\w-]*)\s*:\s*([^;{}]+)`)
	cssColor       = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\b(?:rgba?|hsla?|oklch|oklab)\(|\b(?:white|black|red|gray|grey|silver|orange|yellow|green|blue)\b`)
	cssLength      = regexp.MustCompile(`(?:^|[\s,(/])(\d*\.?\d+)(px|rem|em|pt)\b`)
	cssTime        = regexp.MustCompile(`(?:^|[\s,(])(\d*\.?\d+)m?s\b`)
	// Text in a chapter is sized after its surroundings, since the reader
	// chooses the size of the text: the same steps, as shares of it.
	relativeSizes = map[string]bool{"1": true, ".75": true, ".8125": true, ".875": true, "1.2": true, "1.4": true, "2": true}
)

// TestStylesheetsUseTheSharedLook fails on a value of its own where look.css
// has names: that is how the site once came to 54 text sizes and 121 colors.
func TestStylesheetsUseTheSharedLook(t *testing.T) {
	for _, file := range lookStylesheets {
		css := cssComment.ReplaceAllString(readText(t, file), "")
		if strings.HasSuffix(file, ".tmpl") {
			css = css[strings.Index(css, "<style>"):strings.Index(css, "</style>")]
		}
		// Paper is white and its ink black, whatever the screen shows.
		css = regexp.MustCompile(`(?s)@media print \{.*?\n\}`).ReplaceAllString(css, "")
		// What a rem is.
		css = strings.NewReplacer("html { font-size: 16px;", "html {").Replace(css)
		for _, m := range cssDeclaration.FindAllStringSubmatch(css, -1) {
			name, value := m[1], strings.TrimSpace(m[2])
			report := func(what string) {
				t.Errorf("%s: %s: %s — %s; take it from internal/webassets/look.css", filepath.Base(file), name, value, what)
			}
			if !strings.HasPrefix(name, "mask") && !strings.HasPrefix(name, "-webkit-mask") && cssColor.MatchString(value) {
				report("a color of its own")
			}
			switch {
			case name == "font-size" || name == "font":
				size := value
				if name == "font" {
					size, _, _ = strings.Cut(value, "/")
				}
				for _, l := range cssLength.FindAllStringSubmatch(size, -1) {
					if l[2] != "em" || !relativeSizes[l[1]] {
						report("a text size of its own")
					}
				}
			case strings.Contains(name, "radius"):
				for _, l := range cssLength.FindAllStringSubmatch(value, -1) {
					if l[1] != "0" {
						report("a corner of its own")
					}
				}
			case strings.HasPrefix(name, "transition") || strings.HasPrefix(name, "animation"):
				for _, d := range cssTime.FindAllStringSubmatch(value, -1) {
					if d[1] != "0" && !strings.Contains(value, "infinite") {
						report("a duration of its own")
					}
				}
			}
		}
	}
}

// TestEverySharedNameExists catches a misspelled name, which CSS passes over
// in silence.
func TestEverySharedNameExists(t *testing.T) {
	light, _, _ := lookNames(t)
	// Set by a script, the app or the rule around it.
	set := map[string]bool{"reader-text": true, "reader-measure": true, "reader-character": true, "reader-gutter": true, "reader-contents-width": true,
		"reader-accent-light": true, "reader-accent-dark": true}
	for _, file := range lookStylesheets {
		for _, m := range regexp.MustCompile(`var\(--((?:reader|size|corner)-[\w-]+|quick|slow)`).FindAllStringSubmatch(readText(t, file), -1) {
			if light[m[1]] == "" && !set[m[1]] {
				t.Errorf("%s uses --%s, which look.css does not define", filepath.Base(file), m[1])
			}
		}
	}
}

// TestLookIsReadable measures each text color on each ground it is used on,
// in light, dark and warm, against the 4.5:1 of WCAG AA.
func TestLookIsReadable(t *testing.T) {
	light, dark, warm := lookNames(t)
	schemes := map[string]map[string]string{"light": light, "dark": dark, "warm": warm}
	maps.Copy(schemes, contrastNames(t))
	// The library stands on a warmer paper.
	shelf := maps.Clone(light)
	_, own, _ := strings.Cut(readText(t, "../internal/server/assets/shelf_cover.css"), "html:not([data-theme]) {")
	own, _, _ = strings.Cut(own, "}")
	found := regexp.MustCompile(`--(reader-[a-z]+): (#[0-9a-f]{6});`).FindAllStringSubmatch(own, -1)
	if len(found) == 0 {
		t.Fatal("the library has no paper of its own; remove it here")
	}
	for _, m := range found {
		shelf[m[1]] = m[2]
	}
	schemes["library"] = shelf
	for scheme, names := range schemes {
		more := strings.HasSuffix(scheme, " with more contrast")
		link := names["reader-link"]
		// The tint lies over the sidebar's or the page's ground.
		share := 0.12
		if strings.HasPrefix(scheme, "dark") {
			share = 0.16
		}
		if !strings.Contains(names["reader-tint"], strconv.Itoa(int(share*100))+"%") {
			t.Fatalf("%s tint is %q; update the share this test mixes", scheme, names["reader-tint"])
		}
		names["tint on soft"] = mix(link, names["reader-soft"], share)
		names["tint on paper"] = mix(link, names["reader-paper"], share)
		names["tint on hover"] = mix(link, names["reader-hover"], share)
		names["current chapter"] = mix(link, names["reader-ink"], 0.85)
		grounds := []string{"reader-paper", "reader-soft", "reader-hover", "tint on soft", "tint on paper"}
		pairs := map[string][]string{
			"reader-ink": grounds, "reader-muted": grounds, "reader-link": append([]string{"tint on hover"}, grounds...), "current chapter": grounds,
			"reader-good": {"reader-paper", "reader-soft"}, "reader-bad": {"reader-paper", "reader-soft"},
			"reader-warn":     {"reader-paper", "reader-soft", "reader-warn-soft"},
			"reader-mark-ink": {"reader-mark"}, "reader-on-find": {"reader-find", "reader-find-now"},
			"reader-on-link": {"reader-link", "reader-good"}, "reader-paper": {"reader-ink"},
		}
		for text, on := range pairs {
			for _, ground := range on {
				if ratio := contrast(names[text], names[ground]); ratio < 4.5 {
					t.Errorf("%s: %s %s on %s %s is %.2f:1, below 4.5:1", scheme, text, names[text], ground, names[ground], ratio)
				}
			}
		}
		// Icons and the borders of controls need 3:1.
		if ratio := contrast(names["reader-tool"], names["reader-soft"]); ratio < 3 {
			t.Errorf("%s: icons on soft are %.2f:1, below 3:1", scheme, ratio)
		}
		// What "Increase contrast" is for: Apple's 7:1 for text, and rules and
		// icons that can be told from the page.
		if more {
			for name, least := range map[string]float64{"reader-ink": 7, "reader-muted": 7, "reader-link": 7, "reader-good": 7,
				"reader-warn": 7, "reader-bad": 7, "reader-tool": 4.5, "reader-edge": 4.5, "reader-line": 3} {
				for _, ground := range []string{"reader-paper", "reader-soft"} {
					if ratio := contrast(names[name], names[ground]); ratio < least {
						t.Errorf("%s: %s on %s is %.2f:1, below %.1f:1", scheme, name, ground, ratio, least)
					}
				}
			}
		}
	}
}

// TestAlertTitlesAreReadable: the titles of alerts have colors of their own,
// on a thin tint over the page.
func TestAlertTitlesAreReadable(t *testing.T) {
	css := cssComment.ReplaceAllString(webassets.ContentCSS(), "")
	plain, more, _ := strings.Cut(css, "@media screen and (prefers-contrast: more) {")
	light, dark, warm := lookNames(t)
	for _, kind := range []string{"note", "tip", "important", "warning", "caution"} {
		for scheme, names := range map[string]map[string]string{"light": light, "warm": warm, "dark": dark} {
			prefix := `\n\s*`
			if scheme == "dark" {
				prefix += `html\[data-theme="dark"\] `
			}
			tint := regexp.MustCompile(prefix + `\.alert-` + kind + ` \{ background: rgba\((\d+), (\d+), (\d+), ([.\d]+)\)`).FindStringSubmatch(plain)
			if tint == nil {
				t.Fatalf("%s: no tint for %s alerts", scheme, kind)
			}
			var c [3]int
			for i := range c {
				c[i], _ = strconv.Atoi(tint[i+1])
			}
			share, _ := strconv.ParseFloat(tint[4], 64)
			ground := mix(fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]), names["reader-paper"], share)
			title := regexp.MustCompile(prefix + `\.alert-` + kind + ` \.alert-title \{ color: (#[0-9a-f]{6});`)
			for part, least := range map[string]float64{plain: 4.5, more: 7} {
				color := title.FindStringSubmatch(part)
				if color == nil {
					t.Fatalf("%s: no title color for %s alerts", scheme, kind)
				}
				if ratio := contrast(color[1], ground); ratio < least {
					t.Errorf("%s: the title of %s alerts, %s on %s, is %.2f:1, below %.1f:1", scheme, kind, color[1], ground, ratio, least)
				}
			}
		}
	}
}

// TestEditorCarriesTheSharedLook: the Mac app opens the editor's folder on its
// own, so look.css is copied there by "npm run build".
func TestEditorCarriesTheSharedLook(t *testing.T) {
	if readText(t, "../desktop/macos/live-preview/look.css") != webassets.LookCSS() {
		t.Error("desktop/macos/live-preview/look.css is stale: run \"npm run build\" there")
	}
}

// TestAppUsesTheSharedLook holds ReaderLook.swift to look.css, and the app's
// views to ReaderLook.swift.
func TestAppUsesTheSharedLook(t *testing.T) {
	light, dark, _ := lookNames(t)
	look := readText(t, "../desktop/macos/ReaderLook.swift")
	for name, value := range light {
		size, ok := strings.CutPrefix(name, "size-")
		if !ok {
			continue
		}
		// Rounded to a whole point: 1.2rem is 19.2px, and 19 in the app.
		if want := "static let size" + size + ": CGFloat = " + size; !strings.Contains(look, want+"\n") {
			t.Errorf("ReaderLook.swift lacks %q", want)
		}
		if rem, err := strconv.ParseFloat(strings.TrimSuffix(value, "rem"), 64); err != nil || strconv.Itoa(int(rem*16)) != size {
			t.Errorf("--%s is %s", name, value)
		}
	}
	for _, want := range []string{
		"cornerSmall: CGFloat = " + strings.TrimSuffix(light["corner-s"], "px"),
		"cornerMedium: CGFloat = " + strings.TrimSuffix(light["corner-m"], "px"),
		"cornerLarge: CGFloat = " + strings.TrimSuffix(light["corner-l"], "px"),
		"quick = Animation.easeOut(duration: 0" + strings.TrimSuffix(light["quick"], "s") + ")",
		"slow = Animation.easeOut(duration: 0" + strings.TrimSuffix(light["slow"], "s") + ")",
		"(0x" + strings.ToUpper(light["reader-link"][1:]) + ", 0x" + strings.ToUpper(dark["reader-link"][1:]) + ")",
	} {
		if !strings.Contains(look, want) {
			t.Errorf("ReaderLook.swift lacks %q", want)
		}
	}
	for _, m := range regexp.MustCompile(`var\(--([\w-]+), (#[0-9a-f]{6})\)`).FindAllStringSubmatch(look, -1) {
		if light[m[1]] != m[2] {
			t.Errorf("ReaderLook.swift falls back to %s for --%s, which is %s", m[2], m[1], light[m[1]])
		}
	}

	own := regexp.MustCompile(`cornerRadius: ?\d|\.system\(size: ?\d|duration: ?\d|[ :]#[0-9a-fA-F]{6}\b`)
	files, err := filepath.Glob("../desktop/macos/*.swift")
	if err != nil || len(files) == 0 {
		t.Fatalf("no app sources: %v", err)
	}
	for _, file := range files {
		if filepath.Base(file) == "ReaderLook.swift" {
			continue
		}
		for i, line := range strings.Split(readText(t, file), "\n") {
			if own.MatchString(line) && !strings.Contains(line, "var(--reader-") {
				t.Errorf("%s:%d has a value of its own; take it from ReaderLook: %s", filepath.Base(file), i+1, strings.TrimSpace(line))
			}
		}
	}
}

// lookNames returns the names look.css gives values to, light, dark and warm, with
// var(--color-link, x) read as x.
func lookNames(t *testing.T) (light, dark, warm map[string]string) {
	t.Helper()
	rules := lookRules(t)
	light = map[string]string{}
	for _, m := range cssDeclaration.FindAllStringSubmatch(rules[0][2], -1) {
		light[strings.TrimPrefix(m[1], "--")] = strings.TrimSuffix(strings.TrimPrefix(m[2], "var(--color-link, "), ")")
	}
	light["reader-tint"] += ")"
	over := func(rule string) map[string]string {
		names := maps.Clone(light)
		for _, m := range cssDeclaration.FindAllStringSubmatch(rule, -1) {
			names[strings.TrimPrefix(m[1], "--")] = m[2]
		}
		names["reader-link"] = names["color-link"]
		return names
	}
	dark, warm = over(rules[1][2]), over(rules[2][2])

	colors := 0
	for name := range light {
		if strings.HasPrefix(name, "reader-") {
			colors++
		}
	}
	if colors > 23 {
		t.Errorf("look.css names %d colors; use one of those there before adding another", colors)
	}
	return light, dark, warm
}

// contrastNames returns the same names as they are under "Increase contrast".
func contrastNames(t *testing.T) map[string]map[string]string {
	t.Helper()
	light, dark, warm := lookNames(t)
	rules, out := lookRules(t), map[string]map[string]string{}
	for i, scheme := range []string{"light", "dark", "warm"} {
		names := []map[string]string{light, dark, warm}[i]
		// The light rule holds for the other two as well: each must take
		// every reader color of it back.
		for _, rule := range []string{rules[3][2], rules[3+i][2]} {
			for _, m := range cssDeclaration.FindAllStringSubmatch(rule, -1) {
				names[strings.TrimPrefix(m[1], "--")] = m[2]
			}
		}
		out[scheme+" with more contrast"] = names
	}
	return out
}

func lookRules(t *testing.T) [][]string {
	t.Helper()
	rules := regexp.MustCompile(`(?s)([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(cssComment.ReplaceAllString(webassets.LookCSS(), ""), -1)
	if len(rules) != 6 {
		t.Fatalf("look.css has %d rules, want the light, the dark and the warm one, and the same with more contrast", len(rules))
	}
	return rules
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func channels(hex string) [3]float64 {
	var out [3]float64
	for i := range out {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		out[i] = float64(v)
	}
	return out
}

// mix lays share of one color over another.
func mix(over, under string, share float64) string {
	a, b, out := channels(over), channels(under), "#"
	for i := range a {
		v := strconv.FormatInt(int64(math.Round(a[i]*share+b[i]*(1-share))), 16)
		out += strings.Repeat("0", 2-len(v)) + v
	}
	return out
}

// contrast is WCAG 2.1's ratio of two colors.
func contrast(a, b string) float64 {
	luminance := func(hex string) float64 {
		var sum float64
		for i, c := range channels(hex) {
			c /= 255
			if c <= 0.04045 {
				c /= 12.92
			} else {
				c = math.Pow((c+0.055)/1.055, 2.4)
			}
			sum += c * []float64{0.2126, 0.7152, 0.0722}[i]
		}
		return sum
	}
	high, low := luminance(a), luminance(b)
	if low > high {
		high, low = low, high
	}
	return (high + 0.05) / (low + 0.05)
}

// TestEditorCarriesTheAlerts: the Mac app's editor draws alerts as the page
// does, with the icons and the titles in alerts.json and the colors that
// "npm run build" copies into alerts.css.
func TestEditorCarriesTheAlerts(t *testing.T) {
	type labels map[string]string
	want := struct {
		Icons  labels            `json:"icons"`
		Labels map[string]labels `json:"labels"`
	}{labels{}, map[string]labels{}}
	for _, kind := range []string{"NOTE", "TIP", "IMPORTANT", "WARNING", "CAUTION"} {
		want.Icons[kind] = regexp.MustCompile(` d="([^"]+)"`).FindStringSubmatch(markdown.AlertIcon(kind))[1]
		// The languages that the editor can tell from a text.
		for _, language := range []string{"en", "zh", "ja", "ko"} {
			if want.Labels[language] == nil {
				want.Labels[language] = labels{}
			}
			want.Labels[language][kind] = i18n.AlertLabel(language, kind)
		}
	}
	text, err := json.MarshalIndent(want, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	const folder = "../desktop/macos/live-preview/"
	if readText(t, folder+"alerts.json") != string(text)+"\n" {
		t.Errorf("%salerts.json is stale; make it this and run \"npm run build\" there:\n%s", folder, text)
	}

	colors := regexp.MustCompile(`\.alert-(?:note|tip|important|warning|caution)\b.*?(?:rgba\([^)]*\)|#[0-9a-f]{6}).*`)
	value := regexp.MustCompile(`rgba\([^)]*\)|#[0-9a-f]{6}`)
	of := func(css string) string {
		return strings.Join(value.FindAllString(strings.Join(colors.FindAllString(css, -1), "\n"), -1), " ")
	}
	if page := of(webassets.ContentCSS()); page == "" || of(readText(t, folder+"alerts.css")) != page {
		t.Errorf("%salerts.css is stale: run \"npm run build\" there", folder)
	}
}
