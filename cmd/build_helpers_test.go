// build_helpers_test.go holds copies of the internal/build test helpers that
// the command tests share.
package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/mermaid"
)

// captureStdout runs fn with stdout redirected and returns what it printed.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	fn()
	w.Close() //nolint:errcheck
	os.Stdout = old

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatal(err)
	}
	r.Close() //nolint:errcheck
	return buf.String()
}

// discardLogger returns a logger that swallows output, for tests that only
// care about filesystem effects.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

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

// plantUMLBook writes a three-chapter book and returns its config; chapters one and three hold
// three PlantUML blocks between them.
func plantUMLBook(t *testing.T) *config.BookConfig {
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
	return cfg
}

// rejectMarker makes fakeMermaidEngine reject a source. It is lowercase on
// purpose: tests tag sources with rand.Text(), whose base32 alphabet is A-Z and
// 2-7, so an uppercase marker such as "BAD" turned up inside a random tag
// ("ABQBADLQJ...") in roughly one run in 1,400 and failed
// TestPipelineRendersMermaid with "Parse error on line 2".
const rejectMarker = "bad!"

// installFakeMermaid makes the build draw Mermaid diagrams with a fake
// engine, or, when startErr is set, behave as if Chrome could not start.
func installFakeMermaid(t *testing.T, startErr error) *atomic.Int64 {
	t.Helper()
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	calls := &atomic.Int64{}
	prev := build.NewMermaidRenderer
	build.NewMermaidRenderer = func(opts mermaid.Options) *mermaid.Renderer {
		opts.NewEngine = func(context.Context) (mermaid.Engine, error) {
			if startErr != nil {
				return nil, startErr
			}
			return fakeMermaidEngine{calls: calls}, nil
		}
		return mermaid.New(opts)
	}
	t.Cleanup(func() { build.NewMermaidRenderer = prev })
	return calls
}

// mermaidBook writes a three-chapter book and returns its config; chapters one and three hold three
// Mermaid blocks between them. tag keeps the sources unique to the test, so
// the process-wide diagram cache cannot answer for the engine.
func mermaidBook(t *testing.T, tag, third string) *config.BookConfig {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"one.md":   "# One\n\n```mermaid\ngraph TD\n  A" + tag + " --> B\n```\n",
		"two.md":   "# Two\n\nNo diagrams here.\n",
		"three.md": "# Three\n\n```mermaid\ngraph TD\n  A" + tag + " --> B\n```\n\ntext\n\n```mermaid\n" + third + "\n```\n",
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
	return cfg
}

// loadThemedProject writes a project with themes/mytheme.yaml and the given
// book.yaml, and returns the loaded config.
func loadThemedProject(t *testing.T, bookYAML string) *config.BookConfig {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "themes"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join("themes", "mytheme.yaml"), customThemeYAML)
	write("one.md", "# One\n\nBody.\n")
	write("book.yaml", bookYAML)

	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	return cfg
}

// pdfPageText returns the text of one page of a PDF, laid out as printed.
func pdfPageText(t *testing.T, path string, page int) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "pdftotext", "-layout", //nolint:gosec // G204: test-controlled arguments
		"-f", strconv.Itoa(page), "-l", strconv.Itoa(page), path, "-").Output()
	if err != nil {
		t.Fatalf("pdftotext page %d of %s: %v", page, path, err)
	}
	return string(out)
}

// writeCacheEntry creates a parsed-chapter cache entry with the given age.
func writeCacheEntry(t *testing.T, root, shard, name string, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(root, shard)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create shard dir: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(`{"html":"<p>x</p>"}`), 0o644); err != nil {
		t.Fatalf("write cache entry: %v", err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatalf("set cache entry mtime: %v", err)
	}
	return path
}

// writeCancelTestBook writes a small book and returns its directory.
func writeCancelTestBook(t *testing.T, formats string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("book.yaml", `book:
  title: "Cancel Me"
  language: "en"
chapters:
  - title: "One"
    file: "one.md"
  - title: "Two"
    file: "two.md"
output:
  formats: [`+formats+`]
`)
	body := strings.Repeat("Filler paragraph for pagination.\n\n", 120)
	write("one.md", "# One\n\n"+body)
	write("two.md", "# Two\n\n"+body)
	return dir
}

// writeLongLineBook writes a two-chapter book whose first chapter carries a
// single 70 KB line (a minified HTML block, a long table row) ahead of an
// image and a link to a chapter that is not in the book.
func writeLongLineBook(t *testing.T) *config.BookConfig {
	t.Helper()
	dir := t.TempDir()
	longLine := "<div>" + strings.Repeat("x", 70*1024) + "</div>"
	one := "# One\n\n" + longLine + "\n\n![pic](missing.png)\n\nSee [ghost](ghost.md).\n"
	if err := os.WriteFile(filepath.Join(dir, "one.md"), []byte(one), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "two.md"), []byte("# Two\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.BookConfig{}
	cfg.SetBaseDir(dir)
	cfg.Book.Title = "Long Lines"
	cfg.Chapters = []config.ChapterDef{
		{Title: "One", File: "one.md"},
		{Title: "Two", File: "two.md"},
	}
	return cfg
}

// writeMiniProject writes a one-chapter project and returns its directory.
func writeMiniProject(t *testing.T, dir, bookYAML string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ch1.md"), []byte("# Chapter One\n\nBody.\n"), 0o600); err != nil {
		t.Fatalf("write ch1.md: %v", err)
	}
	if bookYAML != "" {
		if err := os.WriteFile(filepath.Join(dir, "book.yaml"), []byte(bookYAML), 0o600); err != nil {
			t.Fatalf("write book.yaml: %v", err)
		}
	}
	return dir
}

// writeTwoLanguageProject writes a LANGS.md project with an English and a
// Chinese book of one chapter each.
func writeTwoLanguageProject(t *testing.T) (string, []i18n.LangDef) {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "LANGS.md"), "# Languages\n\n* [English](en/)\n* [中文](zh/)\n")
	for _, lang := range []struct{ dir, title string }{{"en", "English Book"}, {"zh", "Chinese Book"}} {
		if err := os.MkdirAll(filepath.Join(root, lang.dir), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(root, lang.dir, "book.yaml"),
			"book:\n  title: \""+lang.title+"\"\nchapters:\n  - title: Intro\n    file: README.md\noutput:\n  cover: false\n  toc: false\n")
		writeTestFile(t, filepath.Join(root, lang.dir, "README.md"), "# Intro\n\nHello.\n")
	}
	langs, err := i18n.ParseLangsFile(filepath.Join(root, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	return root, langs
}

const siteGenerator = `<meta name="generator" content="mdPress">`

func sitePagePrefix(path string, limit int64) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close() //nolint:errcheck
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return ""
	}
	return string(data)
}

// fakeMermaidEngine draws a small SVG holding the source text, and rejects
// sources containing rejectMarker the way Mermaid rejects a syntax error.
type fakeMermaidEngine struct{ calls *atomic.Int64 }

func (e fakeMermaidEngine) Render(_ context.Context, id, source string, _ uint32) (string, error) {
	e.calls.Add(1)
	if strings.Contains(source, rejectMarker) {
		return "", &mermaid.DiagramError{Message: "Parse error on line 2"}
	}
	return fmt.Sprintf(`<svg id="%s" viewBox="0 0 50 20"><script>alert(1)</script><text>%s</text></svg>`,
		id, strings.ReplaceAll(source, "<", "&lt;")), nil
}

func (fakeMermaidEngine) Close() {}

// customThemeYAML is a complete project theme: theme validation requires
// page_size, font_size, line_height and the two colors, so a user who wants
// custom margins is forced to write a page_size too.
const customThemeYAML = `name: mytheme
page_size: A5
font_family: "Georgia, serif"
font_size: 11
line_height: 1.5
code_theme: github
colors:
  text: "#000000"
  background: "#ffffff"
  heading: "#111111"
  link: "#0066cc"
  code_bg: "#f5f5f5"
  code_text: "#333333"
  accent: "#0066cc"
  border: "#dddddd"
margins:
  top: 60
  bottom: 60
  left: 60
  right: 60
`
