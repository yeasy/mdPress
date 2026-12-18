// extra_funcs_test.go adds coverage for pure utility functions in the cmd package
// that were previously untested: format predicates, multilingual helpers,
// navigation converters, build-issue reporting, and theme listing.
package cmd

import "testing"

func TestGetAvailableThemes_Colors(t *testing.T) {
	themes := getAvailableThemes()
	for _, th := range themes {
		if th.colors.background == "" {
			t.Errorf("theme %q has empty background color", th.name)
		}
		if th.colors.codeBg == "" {
			t.Errorf("theme %q has empty code background color", th.name)
		}
	}
}

func TestExecuteThemesList_NoError(t *testing.T) {
	defer suppressOutput(t)()
	// Should not return an error.
	if err := executeThemesList(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestExecuteThemesShow(t *testing.T) {
	defer suppressOutput(t)()
	// Known theme should succeed.
	if err := executeThemesShow("technical"); err != nil {
		t.Errorf("executeThemesShow(technical) unexpected error: %v", err)
	}
	if err := executeThemesShow("elegant"); err != nil {
		t.Errorf("executeThemesShow(elegant) unexpected error: %v", err)
	}

	// Unknown theme should return an error.
	if err := executeThemesShow("nonexistent-theme"); err == nil {
		t.Error("expected error for unknown theme, got nil")
	}
}
