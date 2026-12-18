package cmd

import (
	"path/filepath"
	"testing"
)

// TestConfigShowReportsThemePageGeometry keeps `config show` honest: it is the
// documented first debugging step for "I set it and nothing happened", so it
// must print the geometry the build uses, not DefaultConfig's.
func TestConfigShowReportsThemePageGeometry(t *testing.T) {
	cfg := loadThemedProject(t, `book:
  title: Pocket Handbook
style:
  theme: mytheme
chapters:
  - title: One
    file: one.md
`)
	report := newConfigShowReport(cfg, filepath.Join(cfg.BaseDir(), "book.yaml"), false)

	if report.Style.PageSize != "A5" {
		t.Errorf("config show page_size = %q, want A5 from themes/mytheme.yaml", report.Style.PageSize)
	}
	if report.Style.Margin.Top != 60 {
		t.Errorf("config show margin.top = %v, want 60 from themes/mytheme.yaml", report.Style.Margin.Top)
	}
}
