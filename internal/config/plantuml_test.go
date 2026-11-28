package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlantUMLKeysAreRecognized(t *testing.T) {
	data := []byte("plantuml:\n  server: http://localhost:8080\n  jar: tools/plantuml.jar\n")
	if unknown := FindUnknownKeys(data); len(unknown) != 0 {
		t.Errorf("plantuml keys reported as unknown: %v", unknown)
	}
	if unknown := FindUnknownKeys([]byte("plantuml:\n  sever: x\n")); len(unknown) != 1 || unknown[0].Suggestion != "server" {
		t.Errorf("typo not caught: %v", unknown)
	}
}

func TestPlantUMLConfigLoadsAndResolvesJar(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ch1.md"), []byte("# One\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	body := "book:\n  title: T\nchapters:\n  - title: One\n    file: ch1.md\nplantuml:\n  jar: tools/plantuml.jar\n"
	path := filepath.Join(dir, "book.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cfg.PlantUMLJarPath(), filepath.Join(dir, "tools", "plantuml.jar"); got != want {
		t.Errorf("PlantUMLJarPath() = %q, want %q", got, want)
	}
	if cfg.PlantUML.Server != "" {
		t.Errorf("server must default to empty (no remote rendering), got %q", cfg.PlantUML.Server)
	}
	if DefaultConfig().PlantUMLJarPath() != "" {
		t.Error("jar must default to empty")
	}
}

func TestPlantUMLServerValidation(t *testing.T) {
	for _, tc := range []struct {
		server string
		ok     bool
	}{
		{"", true},
		{"http://localhost:8080", true},
		{"https://plantuml.example.com/plantuml", true},
		{"ftp://example.com", false},
		{"localhost:8080", false},
		{"https://", false},
	} {
		cfg := DefaultConfig()
		cfg.Book.Title = "T"
		cfg.Chapters = []ChapterDef{{Title: "One", File: "ch1.md"}}
		cfg.PlantUML.Server = tc.server
		err := cfg.Validate()
		hasErr := err != nil && strings.Contains(err.Error(), "plantuml.server")
		if hasErr == tc.ok {
			t.Errorf("server %q: err = %v, want ok=%v", tc.server, err, tc.ok)
		}
	}
}
