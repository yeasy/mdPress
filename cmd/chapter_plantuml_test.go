package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/build"
)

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
	cfg := plantUMLBook(t)
	installFakePlantUML(t, "")
	_, warnings, _, err := validateChapterContentAndSequence(cfg)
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
	_, warnings, _, _ = validateChapterContentAndSequence(cfg)
	for _, w := range warnings {
		if strings.Contains(w, "PlantUML") {
			t.Errorf("renderer available, yet: %s", w)
		}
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
			cfgFile = build.DefaultConfigName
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
