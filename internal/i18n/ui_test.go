package i18n

import (
	"reflect"
	"strings"
	"testing"
)

// TestUITranslationsComplete: a field left empty in one language would
// silently put a blank (or, before the tables were merged, English) label
// into an otherwise localized interface.
func TestUITranslationsComplete(t *testing.T) {
	for _, lang := range []string{"en", "zh", "ja", "ko", "fr"} {
		ui, ok := uiStrings[lang]
		if !ok {
			t.Fatalf("no UI table for %q", lang)
		}
		v := reflect.ValueOf(ui)
		for i := 0; i < v.NumField(); i++ {
			if strings.TrimSpace(v.Field(i).String()) == "" {
				t.Errorf("%s: %s is empty", lang, v.Type().Field(i).Name)
			}
		}
	}
}

// TestUIFormatVerbsMatchEnglish: the site and the single-file HTML fill these
// labels with fmt verbs or a JavaScript .replace('%d', …); a translation that
// drops or adds a verb breaks the label.
func TestUIFormatVerbsMatchEnglish(t *testing.T) {
	verbs := func(s string) string {
		var b strings.Builder
		for i := 0; i+1 < len(s); i++ {
			if s[i] == '%' {
				b.WriteString(s[i : i+2])
				i++
			}
		}
		return b.String()
	}
	en := reflect.ValueOf(uiStrings["en"])
	for lang, ui := range uiStrings {
		v := reflect.ValueOf(ui)
		for i := 0; i < v.NumField(); i++ {
			if got, want := verbs(v.Field(i).String()), verbs(en.Field(i).String()); got != want {
				t.Errorf("%s: %s has verbs %q, English has %q", lang, v.Type().Field(i).Name, got, want)
			}
		}
	}
}

// TestCrossRefLabelsForUnderscoreTag: "zh_CN" is a common spelling of the
// language in book.yaml; it used to get English figure and table labels while
// the interface around them was Chinese.
func TestCrossRefLabelsForUnderscoreTag(t *testing.T) {
	if got := CrossRefLabelsFor("zh_CN").FigureLabel(1); got != "图1" {
		t.Errorf("zh_CN figure label = %q", got)
	}
}

// TestUIFor: ko and fr books used to ship an English site UI with no signal;
// region subtags and underscores select the base language, and anything
// still uncovered falls back to English (the site warns at build time, see
// HasUI).
func TestUIFor(t *testing.T) {
	if got := UIFor("ko-KR").Search; got != "검색" {
		t.Errorf("ko Search = %q", got)
	}
	if got := UIFor("fr-FR").Next; got != "Suivant" {
		t.Errorf("fr Next = %q", got)
	}
	if got := UIFor("zh_CN").OnThisPage; got != "本页目录" {
		t.Errorf("zh_CN OnThisPage = %q", got)
	}
	if got := UIFor("pt-BR").Search; got != "Search" {
		t.Errorf("an untranslated language falls back to English, got %q", got)
	}
	for lang, want := range map[string]bool{"ko-KR": true, "fr": true, "zh-Hans": true, "de-DE": false, "": true, "en-US": true, "frr": false, "kok": false} {
		if got := HasUI(lang); got != want {
			t.Errorf("HasUI(%q) = %v, want %v", lang, got, want)
		}
	}
}
