package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A book.yaml with several independent mistakes should report all of them in
// one go; fail-fast validation meant one edit-build cycle per mistake.
func TestValidateReportsEveryProblemAtOnce(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.SetBaseDir(dir)
	cfg.Book.Title = "Broken"
	cfg.Chapters = []ChapterDef{{Title: "A", File: "a.md"}}
	cfg.Style.PageSize = "A9"
	cfg.Style.Theme = "nonexistent"
	cfg.Style.LineHeight = 99
	cfg.Output.TOCMaxDepth = 12
	cfg.Output.PDFTimeout = 2

	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation to fail")
	}
	problems := ValidationErrors(err)
	if len(problems) != 6 {
		t.Fatalf("expected 6 separate problems, got %d: %v", len(problems), problems)
	}

	joined := err.Error()
	for _, want := range []string{"a.md", "A9", "nonexistent", "line_height", "toc_max_depth", "pdf_timeout"} {
		if !strings.Contains(joined, want) {
			t.Errorf("validation error does not mention %q: %s", want, joined)
		}
	}
}

// Every missing chapter file should be named, including ones nested inside
// sections, so the author can create them all in a single pass.
func TestValidateReportsEveryMissingChapter(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.SetBaseDir(dir)
	cfg.Book.Title = "Broken"
	cfg.Chapters = []ChapterDef{
		{Title: "A", File: "a.md"},
		{Title: "B", File: "b.md", Sections: []ChapterDef{{Title: "B1", File: "b1.md"}}},
		{Title: "C", File: "c.md"},
	}

	problems := ValidationErrors(cfg.Validate())
	if len(problems) != 3 {
		t.Fatalf("expected 3 missing-file problems, got %d: %v", len(problems), problems)
	}
	for _, want := range []string{"a.md", "b.md", "c.md"} {
		found := false
		for _, p := range problems {
			if strings.Contains(p.Error(), want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no problem mentions missing chapter %q: %v", want, problems)
		}
	}
}

// Nested sections are only reachable once their parent chapter exists, so a
// present parent must not hide a missing child.
func TestValidateReportsMissingNestedSection(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "parent.md"), []byte("# Parent\n"), 0o600); err != nil {
		t.Fatalf("write parent.md: %v", err)
	}
	cfg := DefaultConfig()
	cfg.SetBaseDir(dir)
	cfg.Book.Title = "Nested"
	cfg.Chapters = []ChapterDef{
		{Title: "Parent", File: "parent.md", Sections: []ChapterDef{{Title: "Child", File: "child.md"}}},
	}

	problems := ValidationErrors(cfg.Validate())
	if len(problems) != 1 || !strings.Contains(problems[0].Error(), "child.md") {
		t.Fatalf("expected the missing nested section to be reported, got %v", problems)
	}
}

// ValidationErrors is the seam cmd/validate.go uses to render one line per
// problem, so it has to see through Load's "config validation failed: %w".
func TestValidationErrorsSeesThroughLoadWrapper(t *testing.T) {
	dir := t.TempDir()
	yaml := `book:
  title: "Broken"
chapters:
  - title: "A"
    file: "a.md"
  - title: "B"
    file: "b.md"
style:
  page_size: "A9"
`
	path := filepath.Join(dir, "book.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatalf("write book.yaml: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected Load to fail")
	}
	if got := len(ValidationErrors(err)); got != 3 {
		t.Fatalf("expected 3 problems through the Load wrapper, got %d: %v", got, ValidationErrors(err))
	}
}

// A single problem must stay a single problem, keeping the wrapper's context.
func TestValidationErrorsKeepsSingleErrorWrapped(t *testing.T) {
	dir := t.TempDir()
	yaml := `book:
  title: "Broken"
chapters:
  - title: "A"
    file: "a.md"
`
	path := filepath.Join(dir, "book.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatalf("write book.yaml: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected Load to fail")
	}
	problems := ValidationErrors(err)
	if len(problems) != 1 {
		t.Fatalf("expected 1 problem, got %d: %v", len(problems), problems)
	}
	if !strings.Contains(problems[0].Error(), "config validation failed") {
		t.Errorf("single problem lost its wrapper context: %v", problems[0])
	}
}

func TestValidationErrorsNil(t *testing.T) {
	if got := ValidationErrors(nil); got != nil {
		t.Fatalf("expected nil for a nil error, got %v", got)
	}
}

// TestValidateKeepsProjectFilesInside pins that relative file settings may not
// climb out of the project, while an absolute path stays a local user's choice.
func TestValidateKeepsProjectFilesInside(t *testing.T) {
	base := t.TempDir()
	outside := filepath.Join(t.TempDir(), "x.css")
	newCfg := func() *BookConfig {
		cfg := DefaultConfig()
		cfg.Book.Title = "T"
		cfg.Chapters = []ChapterDef{{Title: "One", File: "one.md"}}
		cfg.SetBaseDir(base)
		return cfg
	}
	if err := os.WriteFile(filepath.Join(base, "one.md"), []byte("# One\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for key, set := range map[string]func(*BookConfig){
		"custom_css":  func(c *BookConfig) { c.Style.CustomCSS = "../x.css" },
		"cover.image": func(c *BookConfig) { c.Book.Cover.Image = "../cover.png" },
	} {
		cfg := newCfg()
		set(cfg)
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "escapes") {
			t.Errorf("%s: Validate() = %v, want an escape error", key, err)
		}
	}

	cfg := newCfg()
	cfg.Style.CustomCSS = outside
	cfg.Book.Cover.Image = outside
	if err := cfg.Validate(); err != nil {
		t.Errorf("absolute paths are a local user's choice; Validate() = %v", err)
	}

	// A theme or jar shared by several local books lives beside them.
	cfg = newCfg()
	cfg.Style.Theme = "../shared/theme.yaml"
	cfg.PlantUML.Jar = "../tools/plantuml.jar"
	if err := cfg.Validate(); err != nil && strings.Contains(err.Error(), "escapes") {
		t.Errorf("a sibling theme or jar is a local user's choice; Validate() = %v", err)
	}
}

// TestValidateRemoteSourceRefusesAbsolutePaths pins that a remote book.yaml
// cannot pull a file of this machine into the output.
func TestValidateRemoteSourceRefusesAbsolutePaths(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "secret")
	for key, set := range map[string]func(*BookConfig){
		"style.custom_css": func(c *BookConfig) { c.Style.CustomCSS = abs },
		"book.cover.image": func(c *BookConfig) { c.Book.Cover.Image = abs },
		"style.theme":      func(c *BookConfig) { c.Style.Theme = abs + ".yaml" },
		"book.logo":        func(c *BookConfig) { c.Book.Logo = "../logo.png" },
		"style.theme ..":   func(c *BookConfig) { c.Style.Theme = "../../etc/theme.yaml" },
	} {
		cfg := DefaultConfig()
		cfg.SetBaseDir(t.TempDir())
		set(cfg)
		err := cfg.ValidateRemoteSource()
		if err == nil || !strings.Contains(err.Error(), strings.Fields(key)[0]) {
			t.Errorf("%s: ValidateRemoteSource() = %v, want an error naming it", key, err)
		}
	}

	cfg := DefaultConfig()
	cfg.SetBaseDir(t.TempDir())
	cfg.Style.CustomCSS = "styles/book.css"
	cfg.Book.Cover.Image = "cover.png"
	cfg.Book.Logo = "/logo.png" // site-root path, left to the deployment
	cfg.PlantUML.Jar = "/usr/share/plantuml/plantuml.jar"
	if err := cfg.ValidateRemoteSource(); err != nil {
		t.Errorf("ValidateRemoteSource() = %v, want nil", err)
	}
}
