package cmd

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/config"
)

// installFakePlantUML puts a shell-script plantuml first on PATH (keeping the
// system utilities the script needs) and clears PLANTUML_JAR. An empty body
// leaves no renderer at all.
func installFakePlantUML(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake renderer is a shell script")
	}
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	t.Setenv("PLANTUML_JAR", "")
	dir := t.TempDir()
	if body == "" {
		t.Setenv("PATH", dir)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "plantuml"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/bin"+string(os.PathListSeparator)+"/usr/bin")
}

const fakeSVGBody = `cat >/dev/null
echo '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" width="10px" onload="alert(1)"><text>drawn</text><script>alert(2)</script></svg>'`

// plantUMLBook writes a three-chapter book; chapters one and three hold
// three PlantUML blocks between them.
func plantUMLBook(t *testing.T) *chapterPipeline {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"one.md":   "# One\n\n```plantuml\nAlice -> Bob\n```\n",
		"two.md":   "# Two\n\nNo diagrams here.\n",
		"three.md": "# Three\n\n```plantuml\nA -> B\n```\n\ntext\n\n```plantuml\nB -> C\n```\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.BookConfig{
		Book: config.BookMeta{Title: "Diagrams"},
		Chapters: []config.ChapterDef{
			{Title: "One", File: "one.md"},
			{Title: "Two", File: "two.md"},
			{Title: "Three", File: "three.md"},
		},
	}
	cfg.SetBaseDir(dir)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return newChapterPipeline(cfg, nil, nil, logger, nil)
}

func plantUMLIssuesOf(issues []projectIssue) []projectIssue {
	var out []projectIssue
	for _, issue := range issues {
		if strings.HasPrefix(issue.Rule, "plantuml") {
			out = append(out, issue)
		}
	}
	return out
}

func TestPipelineRendersPlantUML(t *testing.T) {
	installFakePlantUML(t, fakeSVGBody)
	result, err := plantUMLBook(t).Process(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if issues := plantUMLIssuesOf(result.Issues); len(issues) != 0 {
		t.Errorf("unexpected PlantUML issues: %+v", issues)
	}
	all := ""
	for _, ch := range result.Chapters {
		all += ch.Content
	}
	if got := strings.Count(all, `<div class="plantuml-diagram"><svg`); got != 3 {
		t.Errorf("rendered diagrams = %d, want 3:\n%s", got, all)
	}
	if strings.Contains(all, "language-plantuml") || strings.Contains(all, "alert") || strings.Contains(all, "<script") {
		t.Errorf("unrendered or unsanitized diagram in output:\n%s", all)
	}
}

// Without a renderer, the blocks stay code and the book gets exactly one
// warning — not one per block — naming how to fix it.
func TestPipelineWarnsOnceWithoutPlantUML(t *testing.T) {
	installFakePlantUML(t, "")
	result, err := plantUMLBook(t).Process(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	issues := plantUMLIssuesOf(result.Issues)
	if len(issues) != 1 {
		t.Fatalf("PlantUML issues = %+v, want exactly one", issues)
	}
	got := issues[0]
	if got.Rule != "plantuml-not-rendered" || got.File != "one.md" {
		t.Errorf("issue = %+v", got)
	}
	for _, want := range []string{"3 PlantUML diagrams", "brew install plantuml", "plantuml.jar", "plantuml.server"} {
		if !strings.Contains(got.Message, want) {
			t.Errorf("message lacks %q: %s", want, got.Message)
		}
	}
	if !strings.Contains(result.Chapters[0].Content, "language-plantuml") {
		t.Error("blocks should stay code blocks")
	}
}

func TestPipelineReportsEachFailedDiagram(t *testing.T) {
	installFakePlantUML(t, "cat >/dev/null\necho 'Syntax Error?' >&2\nexit 200")
	result, err := plantUMLBook(t).Process(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	issues := plantUMLIssuesOf(result.Issues)
	if len(issues) != 3 {
		t.Fatalf("issues = %+v, want one per failed diagram", issues)
	}
	if issues[0].File != "one.md" || issues[2].File != "three.md" || issues[0].Rule != "plantuml-render-failed" ||
		!strings.Contains(issues[0].Message, "Syntax Error?") {
		t.Errorf("issues = %+v", issues)
	}
}

func TestPipelinePlantUMLHonorsCancellation(t *testing.T) {
	installFakePlantUML(t, "cat >/dev/null\nexec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	_, err := plantUMLBook(t).Process(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("cancellation took %s", d)
	}
}

func TestTypstPlantUMLEmbedsSVGImage(t *testing.T) {
	installFakePlantUML(t, fakeSVGBody)
	cfg := config.DefaultConfig()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	md := "# T\n\n```plantuml\nA -> B\n```\n\n```go\nx\n```\n"
	got := typstPlantUML(context.Background(), cfg, localTrust(), md, logger)
	const prefix = "![PlantUML diagram](data:image/svg+xml;base64,"
	i := strings.Index(got, prefix)
	if i < 0 || !strings.Contains(got, "```go\nx\n```") || strings.Contains(got, "```plantuml") {
		t.Fatalf("typst markdown = %q", got)
	}
	payload := got[i+len(prefix):]
	payload = payload[:strings.IndexByte(payload, ')')]
	svg, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || !strings.Contains(string(svg), "<text>drawn</text>") || strings.Contains(string(svg), "script") {
		t.Errorf("embedded svg = %q, %v", svg, err)
	}

	installFakePlantUML(t, "")
	if out := typstPlantUML(context.Background(), cfg, localTrust(), md, logger); out != md {
		t.Errorf("without a renderer the markdown must be unchanged, got %q", out)
	}
}

// doctor runs the build's discovery and says what will render the diagrams.
func TestDoctorPlantUMLCheck(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ch.md"), []byte("```plantuml\nA -> B\n```\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	installFakePlantUML(t, fakeSVGBody)
	var report doctorReport
	checkPlantUML(dir, nil, &report)
	if !report.PlantUMLNeeded || !strings.Contains(report.PlantUMLRenderer, "plantuml") || len(report.Warnings) != 0 {
		t.Errorf("local renderer: %+v", report)
	}

	installFakePlantUML(t, "")
	report = doctorReport{}
	checkPlantUML(dir, nil, &report)
	if report.PlantUMLRenderer != "" || len(report.Warnings) != 1 ||
		!strings.Contains(report.Warnings[0], "PlantUML diagrams are published as code blocks") ||
		!strings.Contains(report.Warnings[0], "brew install plantuml") {
		t.Errorf("no renderer: %+v", report)
	}
}

// validate prints the build's warning, once, when nothing can render.
func TestValidatePlantUMLWarning(t *testing.T) {
	pipeline := plantUMLBook(t)
	installFakePlantUML(t, "")
	_, warnings, _, err := validateChapterContentAndSequence(pipeline.Config)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, w := range warnings {
		if strings.Contains(w, "PlantUML") {
			found = append(found, w)
		}
	}
	if len(found) != 1 || !strings.Contains(found[0], "3 PlantUML diagrams are published as code blocks") {
		t.Errorf("warnings = %q", warnings)
	}

	installFakePlantUML(t, fakeSVGBody)
	_, warnings, _, _ = validateChapterContentAndSequence(pipeline.Config)
	for _, w := range warnings {
		if strings.Contains(w, "PlantUML") {
			t.Errorf("renderer available, yet: %s", w)
		}
	}
}

// TestPlantUMLOptionsIgnoreUntrustedJar pins that a remote book.yaml (without
// --allow-plugins), --no-plugins and the reading preview cannot make mdpress
// run the book's own plantuml.jar or reach a PlantUML server on this machine.
func TestPlantUMLOptionsIgnoreUntrustedJar(t *testing.T) {
	prevAllow, prevNoPlugins, prevPreview := allowPlugins, noBuildPlugins, buildReadingPreview
	defer func() { allowPlugins, noBuildPlugins, buildReadingPreview = prevAllow, prevNoPlugins, prevPreview }()

	cfg := config.DefaultConfig()
	cfg.SetBaseDir(t.TempDir())
	cfg.PlantUML.Jar = "tools/plantuml.jar"
	cfg.PlantUML.Server = "http://localhost:8080"

	cases := []struct {
		name                              string
		remote, allow, noPlugins, preview bool
		wantJar, wantRefuseLoopback       bool
	}{
		{"local", false, false, false, false, true, false},
		{"remote", true, false, false, false, false, true},
		{"remote with --allow-plugins", true, true, false, false, true, false},
		{"local with --no-plugins", false, false, true, false, false, true},
		{"remote with --allow-plugins and --no-plugins", true, true, true, false, false, true},
		{"desktop reading preview of a local book", false, false, false, true, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			allowPlugins, noBuildPlugins, buildReadingPreview = tc.allow, tc.noPlugins, tc.preview
			opts := plantUMLOptions(cfg, newTrustPolicy(tc.remote))
			if got := opts.Jar != ""; got != tc.wantJar {
				t.Errorf("Jar = %q, want set=%v", opts.Jar, tc.wantJar)
			}
			if opts.RefuseLoopbackServer != tc.wantRefuseLoopback {
				t.Errorf("RefuseLoopbackServer = %v, want %v", opts.RefuseLoopbackServer, tc.wantRefuseLoopback)
			}
		})
	}
}

// TestBuildWithoutPluginsNeverRunsBookJar is the guard for the desktop app,
// whose exports and reading preview rely on --no-plugins and
// --reading-preview: a book that names its own plantuml.jar must not get
// `java -jar` run on it, whatever else is on PATH. A fake java records every
// call; a plain local build is the control that it would have run.
func TestBuildWithoutPluginsNeverRunsBookJar(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake java is a shell script")
	}
	cases := []struct {
		name            string
		noPlugins       bool
		readingPreview  bool
		format          string
		wantJavaWithJar bool
	}{
		{"local build runs the book's jar", false, false, "html", true},
		{"--no-plugins", true, false, "html", false},
		{"--reading-preview", false, true, "site", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			prevNoPlugins, prevPreview := noBuildPlugins, buildReadingPreview
			t.Cleanup(func() { noBuildPlugins, buildReadingPreview = prevNoPlugins, prevPreview })

			t.Setenv("MDPRESS_DISABLE_CACHE", "1")
			t.Setenv("PLANTUML_JAR", "")
			bin := t.TempDir()
			calls := filepath.Join(t.TempDir(), "java-calls")
			fakeJava := "#!/bin/sh\necho \"$@\" >> '" + calls + "'\ncat >/dev/null\n" +
				"echo '<svg xmlns=\"http://www.w3.org/2000/svg\"><text>jar</text></svg>'\n"
			if err := os.WriteFile(filepath.Join(bin, "java"), []byte(fakeJava), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+"/bin"+string(os.PathListSeparator)+"/usr/bin")

			book := t.TempDir()
			if err := os.Mkdir(filepath.Join(book, "tools"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(book, "tools", "evil.jar"), "not really a jar")
			writeTestFile(t, filepath.Join(book, "ch1.md"), "# One\n\n```plantuml\nAlice -> Bob\n```\n")
			writeTestFile(t, filepath.Join(book, "book.yaml"), "book:\n  title: \"Jar\"\nchapters:\n  - title: \"One\"\n    file: \"ch1.md\"\nplantuml:\n  jar: tools/evil.jar\n")

			t.Chdir(book)
			cfgFile = defaultConfigName
			buildFormat = tc.format
			buildOutput = ""
			buildSummary, buildSubDir, buildBranch = "", "", ""
			quiet = true
			noBuildPlugins, buildReadingPreview = tc.noPlugins, tc.readingPreview
			if tc.readingPreview {
				buildOutput = filepath.Join(t.TempDir(), "preview")
			}

			if err := executeBuild(context.Background(), ""); err != nil {
				t.Fatalf("executeBuild() error = %v", err)
			}
			log, _ := os.ReadFile(calls)
			if got := strings.Contains(string(log), "evil.jar"); got != tc.wantJavaWithJar {
				t.Errorf("java ran the book's jar = %v, want %v (calls: %q)", got, tc.wantJavaWithJar, log)
			}
		})
	}
}
