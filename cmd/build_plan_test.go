package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildOutputPlanMatchesPublishedFiles(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "README.md"), "# Book\n\nAn example.\n")
	book := "book:\n  title: My Book\nchapters:\n  - file: README.md\noutput:\n  filename: manual.pdf\n  formats: [html, epub, site]\n"
	writeTestFile(t, filepath.Join(root, "book.yaml"), book)
	for _, project := range []string{"single", "languages"} {
		if project == "languages" {
			writeTestFile(t, filepath.Join(root, "LANGS.md"), "* [English](en/)\n* [中文](zh/)\n")
			for _, lang := range []string{"en", "zh"} {
				if err := os.Mkdir(filepath.Join(root, lang), 0o755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(root, lang, "book.yaml"), book)
				writeTestFile(t, filepath.Join(root, lang, "README.md"), "# Book\n\nHello.\n")
			}
		}
		t.Run(project, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "edition.html")
			args := []string{"build", root, "-o", out}
			run := func(flags ...string) string {
				t.Helper()
				restoreGlobalFlags(t)
				quiet = false
				rootCmd.SetArgs(append(append([]string(nil), args...), flags...))
				var err error
				result := captureStdout(t, func() { err = rootCmd.Execute() })
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			plan := run("--plan")
			base := strings.TrimSuffix(out, ".html")
			paths := []string{out, base + ".epub", filepath.Join(base+"_site", "index.html")}
			if project == "languages" {
				paths = []string{filepath.Join(base, "index.html")}
				for _, lang := range []string{"en", "zh"} {
					for _, name := range []string{"manual.html", "manual.epub", "index.html"} {
						paths = append(paths, filepath.Join(base, lang, name))
					}
				}
			}
			for _, path := range paths {
				if strings.Count(plan, path+"\n") != 1 {
					t.Errorf("plan lacks %q: %s", path, plan)
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("plan created %s: %v", path, err)
				}
			}
			actual := run()
			progress := strings.Index(actual, "[1/5]")
			if progress < 0 {
				t.Fatalf("missing build progress: %s", actual)
			}
			for _, path := range paths {
				if !strings.Contains(actual[:progress], path+"\n") {
					t.Errorf("missing %s before first render: %s", path, actual)
				}
				if _, err := os.Stat(path); err != nil {
					t.Errorf("planned output missing %s: %v", path, err)
				}
			}
			quietResult := run("--quiet")
			if strings.Contains(quietResult, "Planned") || !strings.Contains(quietResult, "Generated html") {
				t.Errorf("unexpected quiet-mode output: %s", quietResult)
			}
		})
	}
}

func TestBuildStopsBeforeOutputsThatShareSitePages(t *testing.T) {
	book := t.TempDir()
	output := t.TempDir()
	writeTestFile(t, filepath.Join(book, "README.md"), "# Intro\n")
	writeTestFile(t, filepath.Join(book, "part.md"), "# Chapter\n")
	for _, basename := range []string{"index", "404", "part"} {
		writeTestFile(t, filepath.Join(book, "book.yaml"), "book:\n  title: Intro\nchapters:\n  - file: README.md\n  - file: part.md\noutput:\n  filename: "+basename+".pdf\n")
		for _, flags := range [][]string{{"--plan"}, {}} {
			restoreGlobalFlags(t)
			rootCmd.SetArgs(append([]string{"build", book, "-o", output, "-f", "html,site"}, flags...))
			err := rootCmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "html and site both target") {
				t.Fatalf("overlapping paths with flags %v: %v", flags, err)
			}
			if entries, err := os.ReadDir(output); err != nil || len(entries) != 0 {
				t.Fatalf("overlapping plan wrote files: %v, %v", entries, err)
			}
		}
	}
}

func TestMultilingualOutputRootKeepsExistingVersionDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "edition-1.0")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := multilingualOutputRoot(dir); got != dir {
		t.Fatalf("existing output directory %q changed to %q", dir, got)
	}
}
