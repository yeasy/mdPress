package cmd

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

func TestCollectPublishIssuesReportsLocationsAndMatchesValidate(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "book.yaml")
	writeProject(t, dir, map[string]string{
		"book.yaml": `book:
  title: Test Book
  author: Tester
  obsolete_setting: true
chapters:
  - {title: Intro, file: intro.md}
  - {title: Guide, file: guides/guide.md}
  - {title: Guide Again, file: ./guides/guide.md}
  - {title: Empty, file: empty.md}
`,
		"intro.md":        "# Intro\r\n\r\n![Diagram](missing.png)\r\n[Read more](missing.md)\r\n<a href=\"guides/guide.md#old-heading\">Old heading</a>\r\n",
		"guides/guide.md": "# Guide\n\n## New heading\n",
		"unlisted.md":     "# A draft author forgot to include\n",
		"empty.md":        "",
	})
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := collectPublishIssues(context.Background(), cfg, configPath)
	if err != nil {
		t.Fatal(err)
	}

	want := []struct {
		message, severity, file string
		line                    int
	}{
		{"Unknown config key", "warning", "book.yaml", 4},
		{"Duplicate chapter entry", "warning", "./guides/guide.md", 0},
		{"Image not found", "error", "intro.md", 3},
		{"Empty chapter", "error", "empty.md", 0},
		{"Markdown link target is outside the build graph", "error", "intro.md", 4},
		{"Link anchor not found", "warning", "intro.md", 5},
		{"Markdown file is in no chapter list", "warning", "unlisted.md", 0},
	}
	if len(issues) != len(want) {
		t.Fatalf("found %d issues, want %d: %+v", len(issues), len(want), issues)
	}
	report, err := validateReportFor(t, dir)
	if err == nil {
		t.Fatal("expected errors from command-line validation")
	}
	for i, expected := range want {
		got := issues[i]
		if !strings.Contains(got.Message, expected.message) || got.Severity != expected.severity ||
			got.File != expected.file || got.Line != expected.line {
			t.Errorf("issue %d = %+v, want %+v", i, got, expected)
		}
		commandResult, ok := findResult(report, got.Message)
		if !ok || commandResult.Warning != (got.Severity == "warning") {
			t.Errorf("command-line validation did not report the same issue and severity: %+v", got)
		}
	}

	// Correct the draft and run against the updated config and files.
	writeProject(t, dir, map[string]string{
		"book.yaml": `book:
  title: Test Book
  author: Tester
chapters:
  - {title: Intro, file: intro.md}
  - {title: Guide, file: guides/guide.md}
  - {title: Empty, file: empty.md}
  - {title: Extra, file: unlisted.md}
`,
		"intro.md": "# Intro\n\n[Read more](guides/guide.md#new-heading)\n",
		"empty.md": "# Filled chapter\n",
	})
	cfg, err = config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	issues, err = collectPublishIssues(context.Background(), cfg, configPath)
	if err != nil || len(issues) != 0 {
		t.Fatalf("after correcting the draft, issues = %+v, error = %v", issues, err)
	}
}

func TestImageValidationUsesPublishedReferences(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "book.yaml")
	writeProject(t, dir, map[string]string{
		"book.yaml": `book:
  title: Test
  author: Tester
  version: "1"
chapters:
  - {title: Intro, file: ch/intro.md}
`,
		"ch/intro.md": "---\ntitle: Intro\n---\n# Intro\n\n![picture][photo]\n\n[photo]: <gone (1).png>\n\n" +
			"![good](<my picture.png>) ![version](v{{ book.version }}.png) ![diagram](draft(1).png)\n\n" +
			"<IMG ALT='Missing' SRC = 'R&amp;D.png'>\n",
		"my picture.png":  "book-root image",
		"ch/v1.png":       "chapter image",
		"ch/draft(1).png": "chapter image",
	})
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	got, err := collectPublishIssues(t.Context(), cfg, configPath)
	if err != nil || len(got) != 2 {
		t.Fatalf("publish issues = %+v, err = %v", got, err)
	}
	report, err := validateReportFor(t, dir)
	if err == nil {
		t.Fatal("validate accepted missing images")
	}
	for i, want := range []struct {
		line   int
		target string
	}{{6, "ch/gone (1).png"}, {12, "ch/R&D.png"}} {
		issue := got[i]
		if issue.Kind != "missing-image" || issue.Line != want.line || issue.Target != want.target {
			t.Errorf("issue %d = %+v, want missing image %+v", i, issue, want)
		}
		if _, ok := findResult(report, issue.Message); !ok {
			t.Errorf("validate missed %q", issue.Message)
		}
	}
}

func TestSingleFileImageValidationRespectsHTMLSetting(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"ch/intro.md":  "# Intro\n\n<IMG SRC = missing.png>\n\n![good][ok]\n\n[ok]: photo.png\n",
		"ch/photo.png": "image",
	})
	cfg, err := config.ExportFile(dir, "ch/intro.md")
	if err != nil {
		t.Fatal(err)
	}
	issues, err := collectPublishIssues(t.Context(), cfg, "")
	if err != nil || len(issues) != 1 || issues[0].Kind != "missing-image" || issues[0].Line != 3 || issues[0].Target != "ch/missing.png" {
		t.Fatalf("single-file export issues = %+v, err = %v", issues, err)
	}
	allowHTML := false
	cfg.Markdown.AllowHTML = &allowHTML
	if issues, err := collectPublishIssues(t.Context(), cfg, ""); err != nil || len(issues) != 0 {
		t.Fatalf("HTML disabled: issues = %+v, err = %v", issues, err)
	}
}

func TestCollectPublishIssuesCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	issues, err := collectPublishIssues(ctx, config.DefaultConfig(), "")
	if !errors.Is(err, context.Canceled) || len(issues) != 0 {
		t.Fatalf("issues = %+v, error = %v; want context cancellation", issues, err)
	}
}
