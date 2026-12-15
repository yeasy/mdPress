package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSectionNumberSettings(t *testing.T) {
	for value, want := range map[string]string{
		"": SectionNumbersAuto, "auto": SectionNumbersAuto, "on": SectionNumbersOn, "true": SectionNumbersOn,
		"OFF": SectionNumbersOff, "false": SectionNumbersOff, "no": SectionNumbersOff,
	} {
		if got := (OutputConfig{SectionNumbers: value}).SectionNumberMode(); got != want {
			t.Errorf("section_numbers %q reads as %q, want %q", value, got, want)
		}
	}
	for depth, want := range map[int]int{0: 3, 2: 2, 6: 6, 9: 3} {
		if got := (OutputConfig{SectionNumberDepth: depth}).SectionNumberLevels(); got != want {
			t.Errorf("section_number_depth %d numbers %d levels, want %d", depth, got, want)
		}
	}

	// YAML's own true/false spellings are accepted; anything else is refused
	// with the setting named.
	load := func(output string) (*BookConfig, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("# A\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		body := "book:\n  title: T\nchapters:\n  - {title: A, file: a.md}\noutput:\n" + output
		path := filepath.Join(dir, "book.yaml")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(path)
	}
	cfg, err := load("  section_numbers: false\n  section_number_depth: 4\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Output.SectionNumberMode() != SectionNumbersOff || cfg.Output.SectionNumberLevels() != 4 {
		t.Errorf("loaded section numbering = %q, %d", cfg.Output.SectionNumberMode(), cfg.Output.SectionNumberLevels())
	}
	if _, err := load("  section_numbers: sometimes\n"); err == nil || !strings.Contains(err.Error(), "section_numbers") {
		t.Errorf("an unknown section_numbers value was accepted: %v", err)
	}
	if _, err := load("  section_number_depth: 1\n"); err == nil || !strings.Contains(err.Error(), "section_number_depth") {
		t.Errorf("a section_number_depth of 1 was accepted: %v", err)
	}
}
