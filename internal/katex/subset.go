package katex

import (
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Font subsetting by family.
//
// KaTeX ships twenty WOFF2 faces (~260 KB), but a typical book draws on two or
// three families: KaTeX_Main for upright text and digits, KaTeX_Math for
// italic variables, and perhaps a Size font for large delimiters. Every face
// is only reachable through a class KaTeX puts on its output ("mathnormal"
// selects KaTeX_Math, "mathbb" KaTeX_AMS, ...), so the classes present in the
// rendered markup say exactly which families can ever be used. The mapping is
// read from the vendored stylesheet itself rather than hard-coded, so a KaTeX
// upgrade cannot leave it stale.

var (
	fontFaceRulePattern = regexp.MustCompile(`@font-face\{[^}]*\}`)
	fontFaceFamily      = regexp.MustCompile(`font-family:\s*"?(KaTeX_[A-Za-z0-9]+)`)
	styleRulePattern    = regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	declFamilyPattern   = regexp.MustCompile(`font(?:-family)?:[^;}]*?(KaTeX_[A-Za-z0-9]+)`)
	selectorClass       = regexp.MustCompile(`\.([A-Za-z0-9_-]+)`)
	fontFileFamily      = regexp.MustCompile(`^fonts/(KaTeX_[A-Za-z0-9]+)-`)
)

// familyRule says a family is used when every class in one of its selectors'
// final class-bearing compound is present in the markup.
type familyRule struct {
	family  string
	classes []string
}

var (
	familyRulesOnce sync.Once
	familyRules     []familyRule
	familyRulesErr  error
)

func loadFamilyRules() ([]familyRule, error) {
	familyRulesOnce.Do(func() {
		data, err := assets.ReadFile("assets/katex.min.css")
		if err != nil {
			familyRulesErr = err
			return
		}
		css := fontFaceRulePattern.ReplaceAllString(string(data), "")
		for _, m := range styleRulePattern.FindAllStringSubmatch(css, -1) {
			fm := declFamilyPattern.FindStringSubmatch(m[2])
			if fm == nil {
				continue
			}
			for _, selector := range strings.Split(m[1], ",") {
				classes := lastClassCompound(selector)
				if len(classes) > 0 {
					familyRules = append(familyRules, familyRule{family: fm[1], classes: classes})
				}
			}
		}
	})
	return familyRules, familyRulesErr
}

// lastClassCompound returns the classes of the right-most compound selector
// that names any, e.g. ".katex .delimsizing.mult .delim-size1>span" gives
// ["delim-size1"].
func lastClassCompound(selector string) []string {
	parts := strings.FieldsFunc(selector, func(r rune) bool {
		return r == ' ' || r == '>' || r == '+' || r == '~'
	})
	for i := len(parts) - 1; i >= 0; i-- {
		var classes []string
		for _, m := range selectorClass.FindAllStringSubmatch(parts[i], -1) {
			classes = append(classes, m[1])
		}
		if len(classes) > 0 {
			return classes
		}
	}
	return nil
}

// UsedFontFamilies returns the KaTeX font families (e.g. "KaTeX_Main") that
// rendered markup can draw with. It errs on the side of inclusion: a family is
// kept when its classes all occur anywhere in the markup, not necessarily on
// one element.
func UsedFontFamilies(markup ...string) (map[string]bool, error) {
	present := map[string]bool{}
	for _, part := range markup {
		classes, err := FontClasses(part)
		if err != nil {
			return nil, err
		}
		for _, class := range classes {
			present[class] = true
		}
	}
	return familiesOf(present)
}

// FontClasses lists the classes in rendered markup that say which fonts it
// draws with, sorted. SubsetAssetsFor takes them, so a document's parts can be
// read on their own.
func FontClasses(markup string) ([]string, error) {
	rules, err := loadFamilyRules()
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	for {
		_, rest, ok := strings.Cut(markup, `class="`)
		if !ok {
			break
		}
		classes, tail, ok := strings.Cut(rest, `"`)
		if !ok {
			break
		}
		for c := range strings.FieldsSeq(classes) {
			present[c] = true
		}
		markup = tail
	}
	telling := map[string]bool{}
	if present["katex"] {
		telling["katex"] = true
	}
	for _, rule := range rules {
		for _, c := range rule.classes {
			if present[c] {
				telling[c] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(telling)), nil
}

func familiesOf(present map[string]bool) (map[string]bool, error) {
	rules, err := loadFamilyRules()
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	if !present["katex"] {
		return used, nil
	}
	for _, rule := range rules {
		if used[rule.family] {
			continue
		}
		all := true
		for _, c := range rule.classes {
			if !present[c] {
				all = false
				break
			}
		}
		if all {
			used[rule.family] = true
		}
	}
	return used, nil
}

// EveryClass stands for markup that is not there yet: with it, SubsetAssetsFor
// returns the fonts of any formula.
func EveryClass() ([]string, error) {
	rules, err := loadFamilyRules()
	if err != nil {
		return nil, err
	}
	classes := []string{"katex"}
	for _, rule := range rules {
		classes = append(classes, rule.classes...)
	}
	return classes, nil
}

// SubsetAssets returns the presentation half of KaTeX — the stylesheet, the
// WOFF2 faces of the families the markup uses, and the license — for a
// document whose formulas are already rendered. The stylesheet keeps only the
// @font-face rules of the packaged families, so it never names a file that is
// not shipped next to it.
func SubsetAssets(markup ...string) ([]Asset, error) {
	var classes []string
	for _, part := range markup {
		found, err := FontClasses(part)
		if err != nil {
			return nil, err
		}
		classes = append(classes, found...)
	}
	return SubsetAssetsFor(classes)
}

// SubsetAssetsFor is SubsetAssets for markup with these FontClasses.
func SubsetAssetsFor(classes []string) ([]Asset, error) {
	present := make(map[string]bool, len(classes))
	for _, class := range classes {
		present[class] = true
	}
	families, err := familiesOf(present)
	if err != nil {
		return nil, err
	}
	all, err := Assets()
	if err != nil {
		return nil, err
	}
	out := make([]Asset, 0, len(all))
	for _, a := range all {
		switch {
		case strings.HasSuffix(a.Path, ".js"):
			continue
		case a.Path == "katex.min.css":
			a.Data = []byte(subsetStylesheet(string(a.Data), families))
		case strings.HasPrefix(a.Path, "fonts/"):
			m := fontFileFamily.FindStringSubmatch(a.Path)
			if m == nil || !families[m[1]] {
				continue
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// subsetStylesheet drops the @font-face rules of families not in keep.
func subsetStylesheet(css string, keep map[string]bool) string {
	return fontFaceRulePattern.ReplaceAllStringFunc(css, func(rule string) string {
		m := fontFaceFamily.FindStringSubmatch(rule)
		if m == nil || keep[m[1]] {
			return rule
		}
		return ""
	})
}

// SortedFamilies is a convenience for logging and tests.
func SortedFamilies(families map[string]bool) []string {
	out := make([]string, 0, len(families))
	for f := range families {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}
