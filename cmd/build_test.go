package cmd

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/renderer"
)

func TestBuildReportsUnlistedChapters(t *testing.T) {
	const book = "book:\n  title: Manual\nchapters:\n  - file: guide.md\n"
	const summary = "* [Guide](guide.md)\n"
	for _, tt := range []struct {
		name     string
		metadata map[string]string
		flags    []string
		wantHint bool
	}{
		{"book", map[string]string{"book.yaml": book}, nil, true},
		{"summary", map[string]string{"SUMMARY.md": summary}, nil, true},
		{"GitBook", map[string]string{
			"book.json":   `{"structure":{"summary":"contents.md","readme":"about.md"}}`,
			"contents.md": summary, "about.md": "# About\n",
		}, nil, true},
		{"directory discovery", nil, nil, false},
		{"quiet", map[string]string{"book.yaml": book}, []string{"--quiet"}, false},
		{"selected summary", map[string]string{"book.yaml": book, "selection.md": summary}, []string{"--summary", "selection.md"}, false},
		{"alternate config", map[string]string{"extract.yaml": book}, []string{"--config", "extract.yaml"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			restoreGlobalFlags(t)
			cfgFile, quiet, verbose = defaultConfigName, false, false
			buildBranch, buildSubDir, buildSummary, buildOutput = "", "", "", ""
			dir := t.TempDir()
			t.Chdir(dir)
			for name, content := range tt.metadata {
				writeTestFile(t, name, content)
			}
			writeTestFile(t, "guide.md", "# Guide\n")
			writeTestFile(t, "draft.md", "# Draft\n")
			writeTestFile(t, "notes.md", "# Notes\n")

			logPath := filepath.Join(dir, "stderr.log")
			f, err := os.Create(logPath)
			if err != nil {
				t.Fatal(err)
			}
			stderr := os.Stderr
			os.Stderr = f
			t.Cleanup(func() { os.Stderr = stderr; _ = f.Close() })
			rootCmd.SetArgs(append([]string{"build", "--format", "site,html"}, tt.flags...))
			if err := rootCmd.Execute(); err != nil {
				t.Fatal(err)
			}
			log, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			count := strings.Count(string(log), "mdpress validate --strict")
			if tt.wantHint {
				if count != 1 || !strings.Contains(string(log), "draft.md") || !strings.Contains(string(log), "unlisted: 2") {
					t.Errorf("want one notice with a representative file and the count, got %q", log)
				}
			} else if count != 0 {
				t.Errorf("unexpected chapter-list notice: %s", log)
			}
		})
	}
}

func TestDesktopReaderLanguageKeepsBookLanguage(t *testing.T) {
	for _, tt := range []struct {
		name, bookLanguage, readerLanguage, chapter, readerSearch, publishedSearch string
	}{
		{"Chinese controls for an English book", "en-US", "zh-Hans", "The English chapter", "输入关键词搜索…", "Type to search…"},
		{"English controls for a Chinese book", "zh-Hans", "en", "中文书稿章节", "Type to search…", "输入关键词搜索…"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			book := t.TempDir()
			writeTestFile(t, filepath.Join(book, "book.yaml"), "book:\n  title: Reading test\n  language: "+tt.bookLanguage+"\nchapters:\n  - file: chapter.md\n")
			writeTestFile(t, filepath.Join(book, "chapter.md"), "# "+tt.chapter+"\n")
			t.Setenv("MDPRESS_READER_UI_LANGUAGE", tt.readerLanguage)

			for _, mode := range []struct {
				name, search string
				flags        []string
			}{
				{"reader", tt.readerSearch, []string{"--reading-preview"}},
				{"published site", tt.publishedSearch, nil},
			} {
				t.Run(mode.name, func(t *testing.T) {
					restoreGlobalFlags(t)
					defer suppressOutput(t)()
					output := t.TempDir()
					rootCmd.SetArgs(append([]string{"build", book, "--format", "site", "--output", output}, mode.flags...))
					if err := rootCmd.Execute(); err != nil {
						t.Fatal(err)
					}
					for _, file := range []string{"index.html", "chapter.html"} {
						page, err := os.ReadFile(filepath.Join(output, file))
						if err != nil {
							t.Fatal(err)
						}
						for _, want := range []string{`<html lang="` + tt.bookLanguage + `">`, tt.chapter, `placeholder="` + mode.search + `"`} {
							if !strings.Contains(string(page), want) {
								t.Errorf("%s is missing %q", file, want)
							}
						}
						got := strings.Contains(string(page), `class="search-inline" lang="`+tt.readerLanguage+`"`)
						if got != (len(mode.flags) > 0) {
							t.Errorf("%s reader controls language tag present = %v", file, got)
						}
					}
				})
			}
		})
	}
}

func TestReadingPreviewKeepsChaptersWithUnavailableAttachments(t *testing.T) {
	tmp := t.TempDir()
	book := filepath.Join(tmp, "book")
	for _, dir := range []string{"04_machine_learning", "labs"} {
		if err := os.MkdirAll(filepath.Join(book, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(tmp, "outside.txt"), "outside-book-private-content")
	writeTestFile(t, filepath.Join(book, "book.yaml"), `book:
  title: Reading test
chapters:
  - file: README.md
  - file: 04_machine_learning/4.2_supervised.md
`)
	writeTestFile(t, filepath.Join(book, "README.md"), "# Introduction\n\n[Start here](04_machine_learning/4.2_supervised.md)\n")
	writeTestFile(t, filepath.Join(book, "labs", "01_ml_basics.py"), "print('hello')\n")
	writeTestFile(t, filepath.Join(book, "labs", "data.csv"), "name,score\nA,3\n")
	writeTestFile(t, filepath.Join(book, "04_machine_learning", "4.2_supervised.md"), `# Supervised learning

Finish the following exercises.

[Python **lab**](../labs/01_ml_basics.py)
[Missing worksheet](../labs/missing.pdf)
[Blocked file](../../outside.txt)
[File URL](file:///outside.txt)
[Download data](../labs/data.csv)
[Back to introduction](../README.md)
`)

	for _, format := range []string{"html", "site"} {
		t.Run("published "+format, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			rootCmd.SetArgs([]string{"build", book, "--format", format, "--output", filepath.Join(tmp, format+"-published"), "--quiet"})
			if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "01_ml_basics.py") ||
				!strings.Contains(err.Error(), "does not package this file type") {
				t.Fatalf("publishing should diagnose the unsupported attachment, got %v", err)
			}
		})
	}

	t.Run("local reading", func(t *testing.T) {
		restoreGlobalFlags(t)
		defer suppressOutput(t)()
		preview := filepath.Join(tmp, "preview")
		rootCmd.SetArgs([]string{"build", book, "--format", "site", "--output", preview, "--quiet", "--reading-preview"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		index, err := os.ReadFile(filepath.Join(preview, "index.html"))
		if err != nil || !strings.Contains(string(index), `href="04_machine_learning/4.2_supervised.html">Start here</a>`) {
			t.Fatalf("preview index should link to the separate chapter page, err = %v", err)
		}
		chapter, err := os.ReadFile(filepath.Join(preview, "04_machine_learning", "4.2_supervised.html"))
		if err != nil {
			t.Fatal(err)
		}
		body := string(chapter)
		if !strings.Contains(string(index), `data-reader-source="README.md"`) ||
			!strings.Contains(body, `data-reader-source="04_machine_learning/4.2_supervised.md"`) {
			t.Error("desktop reading pages should identify their original Markdown source")
		}
		for _, page := range []string{string(index), body} {
			if !strings.Contains(page, "<body data-reading-preview>") {
				t.Error("reader pages should use the desktop presentation")
			}
			if strings.Contains(page, `class="build-meta"`) {
				t.Error("reader pages should omit the default publishing attribution")
			}
		}
		for _, label := range []string{"Python <strong>lab</strong>", "Missing worksheet", "Blocked file", "File URL"} {
			if !strings.Contains(body, `<span class="attachment-unavailable">`+label+`</span>`) {
				t.Errorf("unavailable attachment should retain its label without a link: %s", label)
			}
		}
		for _, unwanted := range []string{`href="../labs/01_ml_basics.py"`, `href="../labs/missing.pdf"`, `href="../../outside.txt"`, `href="file:///outside.txt"`} {
			if strings.Contains(body, unwanted) {
				t.Errorf("unavailable attachment remains clickable: %s", unwanted)
			}
		}
		if !strings.Contains(body, `href="../index.html">Back to introduction</a>`) ||
			!strings.Contains(body, `/data.csv">Download data</a>`) ||
			!strings.Contains(body, "Finish the following exercises.") {
			t.Error("the chapter text, working downloads and chapter links must still render")
		}
		downloads, err := filepath.Glob(filepath.Join(preview, "assets", "downloads", "*", "*"))
		if err != nil || len(downloads) != 1 || filepath.Base(downloads[0]) != "data.csv" {
			t.Fatalf("expected only the supported in-book download, got %v, %v", downloads, err)
		}
		data, err := os.ReadFile(downloads[0])
		if err != nil || string(data) != "name,score\nA,3\n" {
			t.Fatalf("packaged CSV content = %q, err = %v", data, err)
		}
	})
}

func TestReadingPreviewEmitsExactSourceRanges(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	root := t.TempDir()
	const chapter = "---\ntitle: Hidden metadata\n---\n# 第一章 🚀\n\nRepeated sentence.\n\n" +
		"Here is $x^2$ first. **Bold words** and [a link](https://example.com) follow.\n\n" +
		"- List item\n\nRepeated sentence.\n\nSetext header\n---\n\n" +
		"> A quotation with `code`.\n\nA multiline paragraph\nwith **Markdown**.\n\n" +
		"```go\nfmt.Println(1)\n```\n\n| Header | Value |\n| --- | --- |\n| A | B |\n"
	writeTestFile(t, filepath.Join(root, "book.yaml"), "book:\n  title: Manual\nchapters:\n  - file: guide.md\n")
	writeTestFile(t, filepath.Join(root, "guide.md"), "\ufeff"+strings.ReplaceAll(chapter, "\n", "\r\n"))
	preview := filepath.Join(root, "preview")
	rootCmd.SetArgs([]string{"build", root, "--format", "site", "--output", preview, "--quiet", "--reading-preview"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(preview, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`data-mdpress-inline="([a-f0-9]{64}):([0-9]+):([0-9]+)">`)
	matches := pattern.FindAllStringSubmatch(string(data), -1)
	want := []string{
		"# 第一章 🚀", "Repeated sentence.", "Here is $x^2$ first. **Bold words** and [a link](https://example.com) follow.",
		"- List item", "Repeated sentence.", "Setext header\n---", "> A quotation with `code`.", "A multiline paragraph\nwith **Markdown**.",
		"```go\nfmt.Println(1)\n```", "| Header | Value |\n| --- | --- |\n| A | B |",
	}
	if len(matches) != len(want) {
		t.Fatalf("range markers = %v, want editable text %v", matches, want)
	}
	source := utf16.Encode([]rune(chapter))
	revision := fmt.Sprintf("%x", sha256.Sum256([]byte(chapter)))
	lastEnd := 0
	for i, match := range matches {
		start, _ := strconv.Atoi(match[2])
		length, _ := strconv.Atoi(match[3])
		end := start + length
		if start < lastEnd || end > len(source) || match[1] != revision || string(utf16.Decode(source[start:end])) != want[i] {
			t.Fatalf("marker %d = %v for %q", i, match, want[i])
		}
		lastEnd = end
	}
	index, err := os.ReadFile(filepath.Join(preview, "search-index.json"))
	if err != nil || !strings.Contains(string(index), `"s":"guide.md"`) {
		t.Fatalf("reading index does not identify the chapter source: %s, %v", index, err)
	}
	published := filepath.Join(root, "published")
	rootCmd.SetArgs([]string{"build", root, "--format", "site", "--output", published, "--quiet", "--reading-preview=false"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(published, "index.html"))
	if err != nil || strings.Contains(string(data), "data-mdpress-inline=") {
		t.Fatalf("editing coordinates should stay in the desktop preview: %v", err)
	}
}

func TestReadingFilePreview(t *testing.T) {
	tmp := t.TempDir()
	project := filepath.Join(tmp, "notes")
	for _, dir := range []string{"topics", "images", "static"} {
		if err := os.MkdirAll(filepath.Join(project, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := "topics/First Note.markdown"
	const brokenConfig = "book: [broken"
	writeTestFile(t, filepath.Join(project, "book.yaml"), brokenConfig)
	writeTestFile(t, filepath.Join(project, "README.md"), "# Other page\nunrelated-note-marker")
	writeTestFile(t, filepath.Join(project, "Next Note.MD"), "# Next\n\n## User Guide")
	writeTestFile(t, filepath.Join(project, "images", "diagram.svg"), `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	writeTestFile(t, filepath.Join(project, "static", "data.csv"), "key,value\na,1\n")
	writeTestFile(t, filepath.Join(project, "static", "unused.txt"), "unused-static-marker")
	writeTestFile(t, filepath.Join(tmp, "private.svg"), "private-image-marker")
	writeTestFile(t, filepath.Join(tmp, "private.md"), "private-markdown-marker")
	if err := os.Symlink(filepath.Join(tmp, "private.svg"), filepath.Join(project, "images", "linked.svg")); err != nil {
		t.Logf("symlink image fixture unavailable: %v", err)
	}
	selectedFiles := []string{"../private.md", filepath.Join(tmp, "private.md"), "missing.md"}
	if err := os.Symlink(filepath.Join(tmp, "private.md"), filepath.Join(project, "linked.md")); err == nil {
		selectedFiles = append(selectedFiles, "linked.md")
	} else {
		t.Logf("symlink Markdown fixture unavailable: %v", err)
	}
	writeTestFile(t, filepath.Join(project, filepath.FromSlash(file)), `# Selected Note

This page is individually searchable.

## A heading

![Local diagram](../images/diagram.svg)
![Escaping image](../../private.svg)
![External symlink image](../images/linked.svg)

[Static download](/data.csv)
[Missing attachment](missing.pdf)
[Next Note](../Next%20Note.MD#user-guide)
[Current Note](First%20Note.markdown#a-heading)
[Same page](#a-heading)
[External](https://example.com/document.md)
[Outside](../../private.md)
[Outside symlink](../linked.md)
[Missing Markdown](missing.md)
`)
	t.Run("ignore invalid book metadata and use only the selected file", func(t *testing.T) {
		restoreGlobalFlags(t)
		defer suppressOutput(t)()
		preview := filepath.Join(tmp, "preview")
		rootCmd.SetArgs([]string{"build", project, "--format", "site", "--output", preview, "--quiet", "--reading-preview", "--reading-file", file})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		for _, page := range []string{"index.html", "topics/FirstNote.html"} {
			body, err := os.ReadFile(filepath.Join(preview, filepath.FromSlash(page)))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				`<body data-reading-preview data-reading-file>`, `data-reader-chapter="topics/FirstNote.html"`, "individually searchable",
				`href="mdpress-project://file/Next%20Note.MD#user-guide">Next Note</a>`,
				`href="#a-heading">Current Note</a>`, `href="#a-heading">Same page</a>`,
				`href="https://example.com/document.md">External</a>`,
				`<span class="attachment-unavailable">Missing attachment</span>`, `/data.csv">Static download</a>`,
			} {
				if !strings.Contains(string(body), want) {
					t.Errorf("%s is missing %q", page, want)
				}
			}
			if strings.Count(string(body), "mdpress-project://") != 1 {
				t.Errorf("%s routes missing or out-of-project Markdown links to the native reader", page)
			}
			if strings.Contains(string(body), `class="build-meta"`) {
				t.Errorf("%s should omit the default publishing attribution", page)
			}
		}
		index, err := os.ReadFile(filepath.Join(preview, "search-index.json"))
		if err != nil || !strings.Contains(string(index), "individually searchable") || strings.Contains(string(index), "unrelated-note-marker") {
			t.Errorf("preview search index = %s, err = %v", index, err)
		}
		images, err := filepath.Glob(filepath.Join(preview, "assets", "img-*.svg"))
		if err != nil || len(images) != 1 {
			t.Fatalf("only the referenced in-project image should be copied, files = %v, err = %v", images, err)
		}
		for _, name := range []string{"unused.txt", "NextNote.html"} {
			if _, err := os.Stat(filepath.Join(preview, name)); !os.IsNotExist(err) {
				t.Errorf("%s was written into the preview", name)
			}
		}
		outside, err := os.ReadFile(filepath.Join(project, "book.yaml"))
		if err != nil || string(outside) != brokenConfig {
			t.Errorf("original project metadata changed, err = %v", err)
		}
	})
	t.Run("open an empty note", func(t *testing.T) {
		restoreGlobalFlags(t)
		defer suppressOutput(t)()
		writeTestFile(t, filepath.Join(project, "empty.md"), "")
		preview := filepath.Join(t.TempDir(), "preview")
		rootCmd.SetArgs([]string{"build", project, "--format", "site", "--output", preview, "--quiet", "--reading-preview", "--reading-file", "empty.md"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		page, err := os.ReadFile(filepath.Join(preview, "empty.html"))
		if err != nil || !strings.Contains(string(page), `data-reader-chapter="empty.html"`) {
			t.Errorf("empty note should have a readable title and chapter page, err = %v", err)
		}
	})

	for _, file := range selectedFiles {
		t.Run("refuse invalid selected file "+file, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			preview := filepath.Join(t.TempDir(), "preview")
			rootCmd.SetArgs([]string{"build", project, "--format", "site", "--output", preview, "--quiet", "--reading-preview", "--reading-file", file})
			if err := rootCmd.Execute(); err == nil {
				t.Fatal("invalid Markdown selection was accepted")
			}
			if _, err := os.Stat(preview); !os.IsNotExist(err) {
				t.Error("invalid selection created a preview")
			}
		})
	}
}

// TestBuildCommand_Creation tests that the build command is properly created
func TestBuildCommand_Creation(t *testing.T) {
	if buildCmd == nil {
		t.Fatal("buildCmd should not be nil")
	}

	if buildCmd.Use != "build [source]" {
		t.Errorf("buildCmd.Use should be 'build [source]', got %q", buildCmd.Use)
	}

	if buildCmd.Short != "Publish Markdown as a website, PDF, single HTML file, or EPUB" {
		t.Errorf("buildCmd.Short should be 'Publish Markdown as a website, PDF, single HTML file, or EPUB', got %q", buildCmd.Short)
	}
}

// TestBuildCommand_FlagRegistration tests that all required flags are registered
func TestBuildCommand_FlagRegistration(t *testing.T) {
	flags := []string{
		"format",
		"branch",
		"subdir",
		"output",
		"summary",
		"allow-plugins",
		"allow-html",
	}

	for _, f := range flags {
		flag := buildCmd.Flags().Lookup(f)
		if flag == nil {
			t.Errorf("build command should have --%s flag", f)
		}
	}

	// Verify shorthands.
	if f := buildCmd.Flags().Lookup("format"); f != nil && f.Shorthand != "f" {
		t.Errorf("build --format should have shorthand -f, got %q", f.Shorthand)
	}
	if f := buildCmd.Flags().Lookup("output"); f != nil && f.Shorthand != "o" {
		t.Errorf("build --output should have shorthand -o, got %q", f.Shorthand)
	}
}

func TestExecuteBuild_UsesConfigBaseDirForMultilingualProject(t *testing.T) {
	defer suppressOutput(t)()

	origCfgFile := cfgFile
	origBuildFormat := buildFormat
	origBuildOutput := buildOutput
	origBuildSummary := buildSummary
	origBuildSubDir := buildSubDir
	origBuildBranch := buildBranch
	origQuiet := quiet
	origVerbose := verbose
	defer func() {
		cfgFile = origCfgFile
		buildFormat = origBuildFormat
		buildOutput = origBuildOutput
		buildSummary = origBuildSummary
		buildSubDir = origBuildSubDir
		buildBranch = origBuildBranch
		quiet = origQuiet
		verbose = origVerbose
	}()

	tmpDir := t.TempDir()
	workspaceDir := filepath.Join(tmpDir, "workspace")
	projectDir := filepath.Join(tmpDir, "projects", "multilingual-book")
	for _, dir := range []string{
		workspaceDir,
		filepath.Join(projectDir, "en"),
		filepath.Join(projectDir, "zh"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create directory %q: %v", dir, err)
		}
	}

	writeFile := func(path string, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %q: %v", path, err)
		}
	}

	writeFile(filepath.Join(projectDir, "book.yaml"), `book:
  title: "Language Root"
chapters:
  - title: "Overview"
    file: "README.md"
output:
  formats: ["html"]
`)
	writeFile(filepath.Join(projectDir, "LANGS.md"), `# Languages

- [English](en/)
- [中文](zh/)
`)
	writeFile(filepath.Join(projectDir, "README.md"), "# Overview\n\nRoot overview.\n")
	writeFile(filepath.Join(projectDir, "en", "book.yaml"), `book:
  title: "English Book"
chapters:
  - title: "Intro"
    file: "README.md"
output:
  formats: ["html"]
  filename: "book.html"
`)
	writeFile(filepath.Join(projectDir, "en", "README.md"), "# Intro\n\nEnglish content.\n")
	writeFile(filepath.Join(projectDir, "zh", "book.yaml"), `book:
  title: "中文书"
chapters:
  - title: "简介"
    file: "README.md"
output:
  formats: ["html"]
  filename: "book.html"
`)
	writeFile(filepath.Join(projectDir, "zh", "README.md"), "# 简介\n\n中文内容。\n")

	t.Chdir(workspaceDir)
	cfgFile = filepath.Join("..", "projects", "multilingual-book", "book.yaml")
	buildFormat = "html"
	buildOutput = ""
	buildSummary = ""
	buildSubDir = ""
	buildBranch = ""
	quiet = true
	verbose = false

	if err := executeBuild(context.Background(), ""); err != nil {
		t.Fatalf("executeBuild() returned error: %v", err)
	}

	// Without --output the whole multi-language tree lands under _book/, the
	// same place a single-language build and `mdpress serve` use, with the
	// language switcher as its index.html.
	for _, expected := range []string{
		filepath.Join(projectDir, "_book", "index.html"),
		filepath.Join(projectDir, "_book", "en", "book.html"),
		filepath.Join(projectDir, "_book", "zh", "book.html"),
	} {
		if _, err := os.Stat(expected); err != nil {
			t.Fatalf("expected generated file %q: %v", expected, err)
		}
	}

	if _, err := os.Stat(filepath.Join(workspaceDir, "_book", "index.html")); !os.IsNotExist(err) {
		t.Fatalf("landing page should not be written to workspace dir, stat err=%v", err)
	}
}

// TestBuildCommand_FlagDefaults tests that build command flags have correct defaults
func TestBuildCommand_FlagDefaults(t *testing.T) {
	for _, name := range []string{"format", "branch", "subdir", "output", "summary"} {
		t.Run(name, func(t *testing.T) {
			f := buildCmd.Flags().Lookup(name)
			if f == nil {
				t.Fatalf("%s flag should exist", name)
				return // unreachable, but satisfies staticcheck SA5011
			}
			if f.DefValue != "" {
				t.Errorf("%s default value should be empty, got %q", name, f.DefValue)
			}
		})
	}
}

// TestBuildCommand_LongDescription tests that build command has comprehensive documentation
func TestBuildCommand_LongDescription(t *testing.T) {
	if buildCmd.Long == "" {
		t.Error("buildCmd.Long should not be empty")
	}

	requiredPhrases := []string{
		"single Markdown file",
		"Local directory",
		"GitHub repository",
		"pdf",
		"html",
		"site",
		"epub",
	}

	for _, phrase := range requiredPhrases {
		if !strings.Contains(buildCmd.Long, phrase) {
			t.Errorf("buildCmd.Long should contain %q", phrase)
		}
	}
}

// TestBuildCommand_HasRunE tests that build command has a RunE function
func TestBuildCommand_HasRunE(t *testing.T) {
	if buildCmd.RunE == nil {
		t.Fatal("buildCmd should have a RunE function")
	}
}

// TestFlattenChapters_EmptyList tests flattening of empty chapter list
func TestFlattenChapters_EmptyList(t *testing.T) {
	result := config.FlattenChapters(nil)
	if len(result) != 0 {
		t.Errorf("flattening empty list should return empty, got %d", len(result))
	}
}

// TestFlattenChapters_SingleLevel tests flattening of single-level chapters
func TestFlattenChapters_SingleLevel(t *testing.T) {
	chapters := []config.ChapterDef{
		{Title: "Chapter 1", File: "ch1.md"},
		{Title: "Chapter 2", File: "ch2.md"},
	}

	result := config.FlattenChapters(chapters)
	if len(result) != 2 {
		t.Errorf("flattening 2 chapters should return 2, got %d", len(result))
	}
}

// TestFlattenChapters_WithSections tests flattening with nested sections
func TestFlattenChapters_WithSections(t *testing.T) {
	chapters := []config.ChapterDef{
		{
			Title: "Part 1",
			File:  "part1.md",
			Sections: []config.ChapterDef{
				{Title: "Section 1.1", File: "sec1_1.md"},
				{Title: "Section 1.2", File: "sec1_2.md"},
			},
		},
		{Title: "Part 2", File: "part2.md"},
	}

	result := config.FlattenChapters(chapters)
	if len(result) < 4 {
		t.Errorf("flattening with sections should return at least 4 items, got %d", len(result))
	}
}

// TestRewriteChapterLinks_EmptyChapters tests rewriting with empty chapter list
func TestRewriteChapterLinks_EmptyChapters(t *testing.T) {
	chapters := []renderer.ChapterHTML{}
	files := []string{}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 0 {
		t.Errorf("rewriting empty chapters should return empty, got %d", len(result))
	}
}

// TestRewriteChapterLinks_MismatchedLengths tests rewriting with mismatched lengths
func TestRewriteChapterLinks_MismatchedLengths(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "ch1", Content: "<p>Chapter 1</p>"},
		{ID: "ch2", Content: "<p>Chapter 2</p>"},
	}
	files := []string{"ch1.md"}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 2 {
		t.Errorf("mismatched lengths should return original chapters, got %d", len(result))
	}
}

// TestRewriteChapterLinks_ValidChapters tests rewriting with valid chapters
func TestRewriteChapterLinks_ValidChapters(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "ch1", Content: "<p>Chapter 1</p>"},
		{ID: "ch2", Content: "<p>Chapter 2</p>"},
	}
	files := []string{"ch1.md", "ch2.md"}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 2 {
		t.Errorf("should process 2 chapters, got %d", len(result))
	}

	if result[0].ID != "ch1" {
		t.Errorf("first chapter ID should be ch1, got %q", result[0].ID)
	}

	if result[1].ID != "ch2" {
		t.Errorf("second chapter ID should be ch2, got %q", result[1].ID)
	}
}

// TestRewriteChapterLinks_EmptyChapterID tests rewriting with empty chapter ID
func TestRewriteChapterLinks_EmptyChapterID(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "", Content: "<p>Chapter 1</p>"},
	}
	files := []string{"ch1.md"}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 1 {
		t.Errorf("should return 1 chapter, got %d", len(result))
	}
}

// TestRewriteChapterLinks_EmptyFileName tests rewriting with empty file name
func TestRewriteChapterLinks_EmptyFileName(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "ch1", Content: "<p>Chapter 1</p>"},
	}
	files := []string{""}

	result := rewriteChapterLinks(chapters, files)
	if len(result) != 1 {
		t.Errorf("should return 1 chapter, got %d", len(result))
	}
}

// TestRewriteMarkdownLinksInHTML_EmptyContent tests link rewriting with empty content
func TestRewriteMarkdownLinksInHTML_EmptyContent(t *testing.T) {
	targets := map[string]string{
		"chapter1.md": "ch1",
	}

	result := rewriteMarkdownLinksInHTML("", "current.md", targets)
	if result != "" {
		t.Errorf("empty content should return empty, got %q", result)
	}
}

// TestRewriteMarkdownLinksInHTML_NoTargets tests link rewriting with no targets
func TestRewriteMarkdownLinksInHTML_NoTargets(t *testing.T) {
	html := "<p>Some content</p>"
	targets := map[string]string{}

	result := rewriteMarkdownLinksInHTML(html, "current.md", targets)
	if result != html {
		t.Errorf("with no targets, content should be unchanged, got %q", result)
	}
}

// TestRewriteMarkdownLinksInHTML_ValidTargets tests link rewriting with valid targets
func TestRewriteMarkdownLinksInHTML_ValidTargets(t *testing.T) {
	html := `<p>See <a href="chapter1.md">Chapter 1</a></p>`
	targets := map[string]string{
		"chapter1.md": "ch1",
	}

	result := rewriteMarkdownLinksInHTML(html, "current.md", targets)
	if !strings.Contains(result, `href="#ch1"`) {
		t.Errorf("chapter1.md should be rewritten to #ch1, got %q", result)
	}
	if strings.Contains(result, `href="chapter1.md"`) {
		t.Error("original chapter1.md link should no longer appear")
	}
}

// TestBuildCommand_ExamplesInHelp tests that build help contains examples
func TestBuildCommand_ExamplesInHelp(t *testing.T) {
	if !strings.Contains(buildCmd.Long, "mdpress build") {
		t.Error("build help should contain example 'mdpress build'")
	}

	if !strings.Contains(buildCmd.Long, "--format") {
		t.Error("build help should mention --format flag")
	}
}

// TestBuildCommand_SupportsMultipleFormats tests that build help mentions format options
func TestBuildCommand_SupportsMultipleFormats(t *testing.T) {
	formats := []string{"pdf", "html", "site", "epub"}

	for _, format := range formats {
		if !strings.Contains(buildCmd.Long, format) {
			t.Errorf("build help should mention %q format", format)
		}
	}
}

// TestNewBuildCmd ensures newBuildCmd creates proper cobra command
func TestNewBuildCmd(t *testing.T) {
	if buildCmd == nil {
		t.Fatal("buildCmd must not be nil")
	}

	if buildCmd.Use == "" {
		t.Error("buildCmd.Use should not be empty")
	}

	if buildCmd.Short == "" {
		t.Error("buildCmd.Short should not be empty")
	}

	if buildCmd.RunE == nil {
		t.Error("buildCmd.RunE should not be nil")
	}
}

// TestBuildFlagTypes ensures all flags have correct types
func TestBuildFlagTypes(t *testing.T) {
	for _, name := range []string{"format", "branch", "subdir", "output", "summary"} {
		t.Run(name, func(t *testing.T) {
			f := buildCmd.Flags().Lookup(name)
			if f == nil {
				t.Fatalf("%s flag should exist", name)
				return
			}
			if f.Value.Type() != "string" {
				t.Errorf("%s flag should be string type, got %q", name, f.Value.Type())
			}
		})
	}
}

// TestResolveSiteOutputDir verifies the single-language "site" output directory:
// default "_book" under the project; an existing directory (or trailing
// separator) is used verbatim; a file-ish base becomes "<base>_site" so the
// other formats can share the same base path.
func TestResolveSiteOutputDir(t *testing.T) {
	existingDir := t.TempDir()
	missing := filepath.Join(existingDir, "missing")
	sep := string(os.PathSeparator)

	mixed := []string{"site", "html"}
	siteOnly := []string{"site"}

	tests := []struct {
		name     string
		baseDir  string
		override string
		formats  []string
		want     string
	}{
		{"default is _book under project", "/proj", "", siteOnly, filepath.Join("/proj", "_book")},
		{"existing directory used verbatim", "/proj", existingDir, mixed, existingDir},
		{"trailing separator forces directory", "/proj", missing + sep, mixed, missing},
		{"file path with extension becomes <base>_site", "/proj", filepath.Join(missing, "manual.html"), mixed, filepath.Join(missing, "manual_site")},
		{"pdf file path becomes <base>_site", "/proj", filepath.Join(missing, "manual.pdf"), mixed, filepath.Join(missing, "manual_site")},
		{"extension-less base becomes <base>_site", "/proj", filepath.Join(missing, "book"), mixed, filepath.Join(missing, "book_site")},
		// The site is the whole output, so the named path is the directory the
		// user wants. This used to depend on whether the path already existed,
		// so a clean CI checkout got "dist_site" while a developer's second
		// local run got "dist".
		{"site-only uses --output verbatim even when missing", "/proj", filepath.Join(missing, "dist"), siteOnly, filepath.Join(missing, "dist")},
		{"site-only with an extension-less base is still verbatim", "/proj", filepath.Join(missing, "book"), siteOnly, filepath.Join(missing, "book")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveSiteOutputDir(tt.baseDir, tt.override, tt.formats, nil); got != tt.want {
				t.Errorf("resolveSiteOutputDir(%q, %q, %v) = %q, want %q", tt.baseDir, tt.override, tt.formats, got, tt.want)
			}
		})
	}
}

// A site build links mentions of a numbered figure to its caption, across
// pages too. A single document is left alone.
func TestSiteLinksFigureReferences(t *testing.T) {
	chapters := []renderer.ChapterHTML{
		{ID: "one", Content: `<p>See Figure 2-1.</p>`},
		{ID: "two", Content: `<p>Figure 2-1 shows it.</p><p class="caption">Figure 2-1 Pipeline</p>`},
	}
	files := []string{"a/one.md", "b/two.md"}
	site := rewriteChapterLinksForMode(chapters, files, []string{"a/one.html", "b/two.html"}, linkrewrite.ModeSite)
	if want := `<a class="figure-ref" href="../b/two.html#fig-2-1">Figure 2-1</a>`; !strings.Contains(site[0].Content, want) {
		t.Errorf("first page = %s, want %s", site[0].Content, want)
	}
	if want := `<p><a class="figure-ref" href="#fig-2-1">Figure 2-1</a> shows it.</p><p class="caption" id="fig-2-1">`; !strings.Contains(site[1].Content, want) {
		t.Errorf("second page = %s, want %s", site[1].Content, want)
	}
	single := rewriteChapterLinksForMode(chapters, files, nil, linkrewrite.ModeSingle)
	if strings.Contains(single[0].Content+single[1].Content, "figure-ref") {
		t.Errorf("single document was linked: %v", single)
	}
}
