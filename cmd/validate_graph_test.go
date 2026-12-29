package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
)

// validateReportFor runs the validate command against dir and returns the
// JSON report it wrote. Tests assert on the report rather than on stdout: the
// report is the machine-readable contract CI consumes.
func validateReportFor(t *testing.T, dir string) (validationReport, error) {
	t.Helper()
	defer suppressOutput(t)()

	reportPath := filepath.Join(t.TempDir(), "report.json")
	defer withValidateReportPath(t, reportPath)()

	runErr := executeValidate(context.Background(), dir)

	data, err := os.ReadFile(reportPath) //nolint:gosec // test-controlled path
	if err != nil {
		t.Fatalf("read validation report: %v", err)
	}
	var report validationReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("parse validation report: %v", err)
	}
	return report, runErr
}

// findResult returns the first result whose message contains substr.
func findResult(report validationReport, substr string) (validateResult, bool) {
	for _, r := range report.Results {
		if strings.Contains(r.Message, substr) {
			return r, true
		}
	}
	return validateResult{}, false
}

// writeProject writes a set of relative path -> contents into dir.
func writeProject(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("mkdir for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

func TestExecuteValidate_ReportsDuplicateChapterEntry(t *testing.T) {
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Dup Book"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
  - title: "Two"
    file: "ch2.md"
  - title: "Two Again"
    file: "./ch2.md"
`,
		"ch1.md": "# One\n",
		"ch2.md": "# Two\n",
	})

	report, err := validateReportFor(t, tmpDir)
	if err != nil {
		t.Fatalf("a duplicate entry is a warning, not an error: %v", err)
	}

	got, ok := findResult(report, "Duplicate chapter entry")
	if !ok {
		t.Fatalf("expected a duplicate chapter diagnostic, got results: %+v", report.Results)
	}
	if !got.Warning {
		t.Errorf("duplicate chapter entry should be reported as a warning, got %+v", got)
	}
	if !strings.Contains(got.Message, "ch2.md") {
		t.Errorf("diagnostic should name the duplicated file, got %q", got.Message)
	}
}

func TestExecuteValidate_NoDuplicateWarningForDistinctFiles(t *testing.T) {
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Clean Book"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
  - title: "Two"
    file: "sub/ch1.md"
`,
		"ch1.md":     "# One\n",
		"sub/ch1.md": "# Two\n",
	})

	report, err := validateReportFor(t, tmpDir)
	if err != nil {
		t.Fatalf("validate should pass: %v", err)
	}
	if got, ok := findResult(report, "Duplicate chapter entry"); ok {
		t.Errorf("same basename in different directories is not a duplicate, got %q", got.Message)
	}
}

func withValidateStrict(t *testing.T, strict bool) func() {
	t.Helper()
	old := validateStrict
	validateStrict = strict
	return func() { validateStrict = old }
}

func TestValidateLanguageOutlinesReportEveryMissingFile(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"LANGS.md":      "* [中文](.)\n* [English](en/)\n* [Français](fr/)\n",
		"book.json":     `{"title":"指南","author":"Test"}`,
		"README.md":     "# 指南\n",
		"SUMMARY.md":    "* [指南](README.md)\n",
		"en/README.md":  "# Guide\n",
		"en/SUMMARY.md": "* [Guide](README.md)\n* [Absent](chapter/missing.md)\n",
		"fr/SUMMARY.md": "* [Absent](missing.md)\n* [More](more.md)\n",
	})
	for _, strict := range []bool{false, true} {
		restore := withValidateStrict(t, strict)
		report, err := validateReportFor(t, dir)
		restore()
		if err == nil || report.Status != "failed" || report.Failed != 3 {
			t.Fatalf("strict=%t: wanted three failures, got %v: %v", strict, err, failedMessages(report))
		}
		for _, pair := range [][2]string{{"en/SUMMARY.md", "en/chapter/missing.md"}, {"fr/SUMMARY.md", "fr/missing.md"}, {"fr/SUMMARY.md", "fr/more.md"}} {
			found, ok := findResult(report, pair[1])
			if !ok || found.OK || !strings.Contains(found.Message, pair[0]) {
				t.Errorf("expected %s to identify %s, got %v", pair[0], pair[1], failedMessages(report))
			}
		}
	}
}

func TestValidateLanguageChecksOnlyDeclaredBooks(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"LANGS.md":      "* [English](en/)\n* [中文](zh/)\n",
		"book.yaml":     "book:\n  title: Guide\n  author: Test\n",
		"draft.md":      "# Work in progress\n\n![not published](missing.png)\n",
		"en/README.md":  "# Guide\n\n![Logo](logo.png)\n",
		"en/SUMMARY.md": "* [Guide](README.md)\n",
		"zh/README.md":  "# 指南\n",
		"zh/SUMMARY.md": "* [指南](README.md)\n",
	})
	defer withValidateStrict(t, true)()
	report, err := validateReportFor(t, dir)
	if err == nil || report.Failed != 1 || !strings.Contains(failedMessages(report)[0], "en/README.md") {
		t.Fatalf("expected just the broken English image, got %v: %v", err, failedMessages(report))
	}
	writeProject(t, dir, map[string]string{"en/README.md": "# Guide\n"})
	report, err = validateReportFor(t, dir)
	if err != nil || report.Status != "passed" {
		t.Fatalf("corrected translations failed: %v: %v", err, report.Results)
	}
}

func TestValidateStaleRootDoesNotHideMissingTranslation(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"LANGS.md":      "* [中文](.)\n* [English](en/)\n",
		"book.yaml":     "book:\n  title: 指南\n  author: Test\nchapters:\n  - title: 引言\n    file: lost.md\n",
		"en/SUMMARY.md": "* [Intro](lost.md)\n",
	})
	report, err := validateReportFor(t, dir)
	if err == nil || report.Failed != 2 {
		t.Fatalf("expected both stale outlines, got %v: %v", err, failedMessages(report))
	}
	for _, message := range []string{"book.yaml lists a chapter whose file is missing: lost.md", "en/SUMMARY.md lists a chapter whose file is missing: en/lost.md"} {
		if got, ok := findResult(report, message); !ok || got.OK {
			t.Errorf("expected %q, got %v", message, failedMessages(report))
		}
	}
}

func TestValidateAlternateOutlineDoesNotExpandLanguages(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"LANGS.md":      "* [中文](.)\n* [English](en/)\n",
		"release.yaml":  "book:\n  title: Excerpt\n  author: Test\nchapters:\n  - file: excerpt.md\n    title: Excerpt\n",
		"excerpt.md":    "# Excerpt\n",
		"draft.md":      "# Work in progress\n",
		"en/SUMMARY.md": "* [Absent](absent.md)\n",
	})
	withConfigFlag(t, filepath.Join(dir, "release.yaml"))
	defer withValidateStrict(t, true)()
	report, err := validateReportFor(t, dir)
	if err != nil || report.Status != "passed" {
		t.Fatalf("only the selected excerpt should be checked: %v: %v", err, report.Results)
	}
	if _, ok := findResult(report, "Language:"); ok {
		t.Fatalf("an alternate outline must not expand LANGS.md: %v", report.Results)
	}
	writeProject(t, dir, map[string]string{"excerpt.md": "# Excerpt\n\n![Logo](missing.png)\n"})
	report, err = validateReportFor(t, dir)
	if err == nil || report.Failed != 1 || !strings.Contains(failedMessages(report)[0], "excerpt.md") {
		t.Fatalf("expected just the selected excerpt's error, got %v: %v", err, failedMessages(report))
	}
}

// A warning-only project exits 0 by default, which is what makes `validate`
// safe to adopt, and exits non-zero under --strict, which is what makes it
// usable as a CI gate.
func TestExecuteValidate_StrictFailsOnWarningsOnly(t *testing.T) {
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Warn Book"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
  - title: "One Again"
    file: "ch1.md"
`,
		"ch1.md": "# One\n",
	})

	report, err := validateReportFor(t, tmpDir)
	if err != nil {
		t.Fatalf("without --strict warnings must not fail the run: %v", err)
	}
	if report.Warnings == 0 {
		t.Fatalf("fixture should produce at least one warning, got %+v", report.Results)
	}
	if report.Status != "passed" {
		t.Errorf("status without --strict should be passed, got %q", report.Status)
	}

	defer withValidateStrict(t, true)()
	strictReport, strictErr := validateReportFor(t, tmpDir)
	if strictErr == nil {
		t.Fatal("--strict should fail a run that produced warnings")
	}
	if strictReport.Status != "failed" {
		t.Errorf("status under --strict should be failed, got %q", strictReport.Status)
	}
	if !strictReport.Strict {
		t.Error("report should record that it ran under --strict")
	}
}

func TestExecuteValidate_StrictPassesWhenClean(t *testing.T) {
	defer withValidateStrict(t, true)()
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Clean Book"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
`,
		"ch1.md": "# One\n",
	})

	if _, err := validateReportFor(t, tmpDir); err != nil {
		t.Errorf("--strict should not fail a warning-free project: %v", err)
	}
}

func TestValidateCmd_HasStrictFlag(t *testing.T) {
	if validateCmd.Flags().Lookup("strict") == nil {
		t.Fatal("validate should expose a --strict flag, like doctor")
	}
}

// A #fragment that matches no heading renders as a link that works but goes
// nowhere: the reader lands at the top of the page instead of the section.
func TestExecuteValidate_ReportsDeadAnchors(t *testing.T) {
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Anchor Book"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
  - title: "Two"
    file: "guide/ch2.md"
`,
		"ch1.md": "# One\n\n" +
			"[live cross-file](guide/ch2.md#setup)\n" +
			"[dead cross-file](guide/ch2.md#no-such-section)\n" +
			"[live same-page](#one)\n" +
			"[dead same-page](#nowhere)\n" +
			"[live raw html anchor](guide/ch2.md#hand-written)\n" +
			"\n```markdown\n[example](guide/ch2.md#not-real)\n```\n",
		"guide/ch2.md": "# Two\n\n## Setup\n\n<a id=\"hand-written\"></a>\n\nText.\n",
	})

	report, err := validateReportFor(t, tmpDir)
	if err != nil {
		t.Fatalf("dead anchors are warnings, not errors: %v", err)
	}

	var anchorMsgs []string
	for _, r := range report.Results {
		if strings.Contains(r.Message, "Link anchor not found") {
			if !r.Warning {
				t.Errorf("dead anchor should be a warning, got %+v", r)
			}
			anchorMsgs = append(anchorMsgs, r.Message)
		}
	}
	if len(anchorMsgs) != 2 {
		t.Fatalf("expected exactly the 2 dead anchors, got %d: %v", len(anchorMsgs), anchorMsgs)
	}
	joined := strings.Join(anchorMsgs, "\n")
	for _, want := range []string{"guide/ch2.md#no-such-section", "#nowhere"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected %q to be reported, got:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "not-real") {
		t.Error("a link inside a fenced code block is an example, not a reference")
	}
}

func TestExecuteValidate_CleanAnchorsReportPass(t *testing.T) {
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Anchor Book"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
  - title: "Two"
    file: "ch2.md"
`,
		"ch1.md": "# One\n\nSee [setup](ch2.md#setup) and [external](https://example.com/x.md#nope).\n",
		"ch2.md": "# Two\n\n## Setup\n",
	})

	report, err := validateReportFor(t, tmpDir)
	if err != nil {
		t.Fatalf("validate should pass: %v", err)
	}
	if _, ok := findResult(report, "Markdown chapter link and anchor check passed"); !ok {
		t.Errorf("expected the link/anchor check to report a pass, got %+v", report.Results)
	}
}

// A .md file no chapter points at is invisible in the built book, and nothing
// in the output says it exists.
func TestExecuteValidate_ReportsOrphanMarkdownFiles(t *testing.T) {
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Orphan Book"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
`,
		"ch1.md":             "# One\n",
		"guide/forgotten.md": "# Forgotten\n",
		// Files mdpress itself never builds as chapters must stay quiet.
		"SUMMARY.md":         "# Summary\n",
		"GLOSSARY.md":        "# Glossary\n",
		"CHANGELOG.md":       "# Changelog\n",
		"CONTRIBUTING.md":    "# Contributing\n",
		"LICENSE.md":         "# License\n",
		"README.md":          "# Readme\n",
		"_book/leftover.md":  "# Build output\n",
		".git/hooks/note.md": "# Internal\n",
	})

	report, err := validateReportFor(t, tmpDir)
	if err != nil {
		t.Fatalf("orphans are warnings, not errors: %v", err)
	}

	var orphanMsgs []string
	for _, r := range report.Results {
		if strings.Contains(r.Message, "in no chapter list") {
			if !r.Warning {
				t.Errorf("orphan should be a warning, got %+v", r)
			}
			orphanMsgs = append(orphanMsgs, r.Message)
		}
	}
	if len(orphanMsgs) != 1 {
		t.Fatalf("expected exactly guide/forgotten.md to be reported, got %d: %v", len(orphanMsgs), orphanMsgs)
	}
	if !strings.Contains(orphanMsgs[0], "guide/forgotten.md") {
		t.Errorf("expected guide/forgotten.md, got %q", orphanMsgs[0])
	}
}

func TestFindOrphanMarkdownFiles_SkipsNestedProjects(t *testing.T) {
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Outer"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
`,
		"ch1.md": "# One\n",
		// A directory with its own book.yaml is a separate book; its chapters
		// are listed there, not here.
		"inner/book.yaml": `book:
  title: "Inner"
chapters:
  - title: "Inner One"
    file: "i1.md"
`,
		"inner/i1.md": "# Inner One\n",
	})

	cfg, err := config.Load(filepath.Join(tmpDir, "book.yaml"))
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	orphans, err := config.UnlistedMarkdownFiles(cfg)
	if err != nil {
		t.Fatalf("findOrphanMarkdownFiles: %v", err)
	}
	if len(orphans) != 0 {
		t.Errorf("a nested project's chapters are not orphans of the outer book, got %v", orphans)
	}
}

// A multi-language project lists its chapters in the per-language configs, so
// every file under the root would look unreferenced from here.
func TestFindOrphanMarkdownFiles_SkipsMultiLanguageProjects(t *testing.T) {
	tmpDir := t.TempDir()
	writeProject(t, tmpDir, map[string]string{
		"book.yaml": `book:
  title: "Multi"
  author: "Tester"
chapters:
  - title: "One"
    file: "ch1.md"
`,
		"ch1.md":      "# One\n",
		"LANGS.md":    "* [English](en/)\n",
		"en/intro.md": "# Intro\n",
	})

	cfg, err := config.Load(filepath.Join(tmpDir, "book.yaml"))
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.LangsFile == "" {
		t.Fatal("fixture should be detected as multi-language")
	}
	orphans, err := config.UnlistedMarkdownFiles(cfg)
	if err != nil {
		t.Fatalf("findOrphanMarkdownFiles: %v", err)
	}
	if len(orphans) != 0 {
		t.Errorf("multi-language projects must not report orphans, got %v", orphans)
	}
}

// TestScaffoldPassesStrictValidation is the end-to-end contract the orphan
// check has to respect: `mdpress quickstart` followed by
// `mdpress validate --strict` must pass. The scaffold writes images/README.md
// to explain what belongs in that directory, and reporting it as a forgotten
// chapter made the tool fail its own output.
func TestOrphanScanSkipsAssetDirectories(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("book.yaml", "book:\n  title: T\nchapters:\n  - title: A\n    file: a.md\n")
	write("a.md", "# A\n")
	for _, assetDoc := range []string{"images/README.md", "assets/README.md", "static/NOTES.md"} {
		write(assetDoc, "# How to use this directory\n")
	}
	// A genuine orphan must still be reported.
	write("forgotten.md", "# Forgotten\n")

	cfg, err := config.Load(filepath.Join(root, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	orphans, err := config.UnlistedMarkdownFiles(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if len(orphans) != 1 || orphans[0] != "forgotten.md" {
		t.Errorf("orphans = %v, want exactly [forgotten.md]", orphans)
	}
}

func TestValidateDownloadableAttachment(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"book.json":       `{"title":"Operations","author":"Ops"}`,
		"SUMMARY.md":      "* [Response](ops/response.md)\n",
		"ops/response.md": "# Response\n\n[Download the checklist][checklist]\n\n[checklist]: ../assets/checklist.csv\n",
	})
	report, err := validateReportFor(t, dir)
	if _, found := findResult(report, "checklist.csv"); err == nil || !found {
		t.Fatalf("missing download passed validation: %v, %+v", err, report.Results)
	}
	writeProject(t, dir, map[string]string{"assets/checklist.csv": "priority,owner\n1,ops\n"})
	if _, err := validateReportFor(t, dir); err != nil {
		t.Fatalf("valid GitBook attachment: %v", err)
	}
}

func TestValidateMultilineHTMLLinksAndAnchors(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book: {title: Handbook}\nchapters: [intro.md, guide.md]\n")
	writeTestFile(t, filepath.Join(dir, "intro.md"), "# Intro\n\n<a\n HREF = 'missing.md'>Broken</a>\n\n<a href=guide.md#steps>Valid</a>\n\n<!-- <a href='comment.md'> -->\n\n`<a href='example.md'>`\n")
	writeTestFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\n<div\n id=steps>Details</div>\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	missing, dead, err := build.FindMarkdownLinkIssues(cfg, map[string]map[string]struct{}{"intro.md": {}, "guide.md": {}})
	if err != nil || len(dead) != 0 || len(missing) != 1 || missing[0].Target != "missing.md" || missing[0].Line != 3 {
		t.Fatalf("missing=%+v dead=%+v err=%v", missing, dead, err)
	}
}
