package cmd

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestCleanupServeLeftovers_LeavesDotOldAlone pins that the leftover sweep no
// longer claims the sibling "<outputDir>.old" name. It used to RemoveAll it
// unconditionally, so `serve --output ~/public` deleted ~/public.old.
func TestCleanupServeLeftovers_LeavesDotOldAlone(t *testing.T) {
	root := t.TempDir()
	outputDir := filepath.Join(root, "_book")
	userBackup := outputDir + ".old"
	if err := os.MkdirAll(userBackup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userBackup, "index.html"), []byte("previous release"), 0o644); err != nil {
		t.Fatal(err)
	}

	cleanupServeLeftovers(outputDir, discardLogger())

	if _, err := os.Stat(filepath.Join(userBackup, "index.html")); err != nil {
		t.Fatalf("cleanupServeLeftovers deleted the user's %s: %v", filepath.Base(userBackup), err)
	}
}

// TestExecuteServe_RefusedRunTouchesNothing pins the ordering fix: when serve
// refuses the output directory it must not have deleted anything first. The
// sweep used to run before ensureReplaceableSiteDir, so the command destroyed
// the sibling backup and *then* told the user it had done nothing.
func TestExecuteServe_RefusedRunTouchesNothing(t *testing.T) {
	root := t.TempDir()
	book := "book:\n  title: \"T\"\nchapters:\n  - title: \"Intro\"\n    file: \"README.md\"\n"
	if err := os.WriteFile(filepath.Join(root, "book.yaml"), []byte(book), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Intro\n\nhello\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// An output directory serve must refuse: non-empty, not a generated site.
	outDir := filepath.Join(root, "public")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "README.txt"), []byte("user file"), 0o644); err != nil {
		t.Fatal(err)
	}
	userBackup := outDir + ".old"
	if err := os.MkdirAll(userBackup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userBackup, "index.html"), []byte("previous release"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := executeServe(context.Background(), root, serveOptions{
		Host:        "127.0.0.1",
		Port:        0,
		OutputDir:   outDir,
		PortChanged: true,
	})
	if err == nil {
		t.Fatal("expected serve to refuse the output directory")
	}

	if _, statErr := os.Stat(filepath.Join(userBackup, "index.html")); statErr != nil {
		t.Errorf("a refused serve run deleted %s: %v", filepath.Base(userBackup), statErr)
	}
	if _, statErr := os.Stat(filepath.Join(outDir, "README.txt")); statErr != nil {
		t.Errorf("a refused serve run touched the output directory: %v", statErr)
	}
}

func TestSiteOnlyBuildProtectsMixedExports(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book, output := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(book, "README.md"), "# Handbook\n")
	build := func(formats string) error {
		rootCmd.SetArgs([]string{"build", book, "-o", output, "-f", formats})
		return rootCmd.Execute()
	}
	for range 2 {
		if err := build("site,html,epub"); err != nil {
			t.Fatal(err)
		}
	}
	// A new book title changes the expected filenames but the other editions
	// still belong to the user: the site is overwritten and they are kept.
	writeTestFile(t, filepath.Join(book, "README.md"), "# Second edition\n")
	if err := build("site"); err != nil {
		t.Fatalf("an earlier site must be overwritten: %v", err)
	}
	for _, name := range []string{"Handbook.html", "Handbook.epub", "index.html"} {
		if info, err := os.Stat(filepath.Join(output, name)); err != nil || info.Size() == 0 {
			t.Errorf("lost %s: %v", name, err)
		}
	}
}

func TestSiteRebuildAllowsChapterNamedAfterBook(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	source := filepath.Join(t.TempDir(), "Handbook.md")
	writeTestFile(t, source, "# Handbook\n")
	out := t.TempDir()
	for range 2 {
		rootCmd.SetArgs([]string{"build", source, "-o", out, "-f", "site"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSiteRebuildDistinguishesStaticFilesFromDownloads(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book, out := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(book, "README.md"), "# Handbook\n")
	if err := os.Mkdir(filepath.Join(book, "static"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(book, "static", "Handbook.pdf"), "static download")
	build := func(format, dst string) error {
		rootCmd.SetArgs([]string{"build", book, "-f", format, "-o", dst})
		return rootCmd.Execute()
	}
	for range 2 {
		if err := build("site", out); err != nil {
			t.Fatalf("site with a static attachment: %v", err)
		}
	}
	download := filepath.Join(out, "earlier-title.html")
	if err := build("html", download); err != nil {
		t.Fatal(err)
	}
	if err := build("site", out); err != nil {
		t.Fatalf("an earlier site must be overwritten: %v", err)
	}
	if _, err := os.Stat(download); err != nil {
		t.Fatalf("a standalone HTML book must survive even when its name differs from the current title: %v", err)
	}
}

func TestBuildProtectsExistingHomeBeforeWriting(t *testing.T) {
	for _, tc := range []struct{ name, formats, dir string }{
		{"shared directory", "site,html,epub", ""},
		{"language picker", "site", ""},
		{"language site", "site,html", "zh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book, out := t.TempDir(), t.TempDir()
			if tc.name == "shared directory" {
				writeTestFile(t, filepath.Join(book, "README.md"), "# Handbook\n")
			} else {
				book, _ = writeTwoLanguageProject(t)
			}
			dir := filepath.Join(out, tc.dir)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			index := filepath.Join(dir, "index.html")
			writeTestFile(t, index, "Existing website")
			rootCmd.SetArgs([]string{"build", book, "-f", tc.formats, "-o", out})
			if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
				t.Errorf("expected guidance to choose a separate site directory, got %v", err)
			}
			if entries, err := os.ReadDir(out); err != nil || len(entries) != 1 {
				t.Errorf("refused build should create no files: %v, %v", entries, err)
			}
			if data, err := os.ReadFile(index); err != nil || string(data) != "Existing website" {
				t.Errorf("existing site changed: %v", err)
			}
		})
	}
}

func TestServeRejectsTrailingSlashOnSymlink(t *testing.T) {
	restoreGlobalFlags(t)
	book, target := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(book, "README.md"), "# Handbook\n")
	link := filepath.Join(book, "output")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := executeServe(ctx, book, serveOptions{Host: "127.0.0.1", OutputDir: link + string(os.PathSeparator), PortChanged: true})
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("serve should reject the symlink before building: %v", err)
	}
}

func TestServeOverwritesSiteBesideNewDownload(t *testing.T) {
	restoreGlobalFlags(t)
	book := t.TempDir()
	config := filepath.Join(book, "book.yaml")
	writeTestFile(t, config, "book:\n  title: Handbook\nchapters:\n  - file: README.md\n")
	writeTestFile(t, filepath.Join(book, "README.md"), "# Handbook\n\nFirst.\n")
	writeTestFile(t, filepath.Join(book, "index.md"), "# Handbook\n\nSecond.\n")
	address := startBrowserPreview(t, book, true)
	ws, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(address, "http")+"/__mdpress_ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close() //nolint:errcheck
	if err := ws.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	download := filepath.Join(book, "_book", "notes.epub")
	writeTestFile(t, download, "new download")
	writeTestFile(t, config, "book:\n  title: Handbook\nchapters:\n  - file: index.md\n")
	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(msg), "refusing to replace") {
			t.Fatal("serve must overwrite its own site beside a new download")
		}
		if strings.Contains(string(msg), "reload") {
			break
		}
	}
	if data, err := os.ReadFile(download); err != nil || string(data) != "new download" {
		t.Fatalf("lost the new download: %v", err)
	}
	// The editor follows the chapter the new preview shows.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address+"/__mdpress_edit?page=index.html", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Mdpress-Editor", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck
	if data, err := io.ReadAll(resp.Body); err != nil || !strings.Contains(string(data), `"file":"index.md"`) {
		t.Fatalf("the editor no longer matches the published page: %s, %v", data, err)
	}
}

// An HTML export saved over the site's index.html used to make every later
// site build and preview refuse the default _book directory. The earlier site
// is overwritten; files it did not write stay.
func TestSiteBuildOverwritesHomeReplacedByExport(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	writeTestFile(t, filepath.Join(book, "README.md"), "# Handbook\n")
	out := filepath.Join(book, "_book")
	build := func() error {
		rootCmd.SetArgs([]string{"build", book, "-f", "site"})
		return rootCmd.Execute()
	}
	if err := build(); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(out, "index.html"), "<!DOCTYPE html>\n<html>\n<head>\n  <meta name=\"author\" content=\"me\">\n</head>\n</html>\n")
	// A previous build's stylesheet carries a fingerprint of its contents.
	// A CSS file the author placed here by hand must instead be protected.
	sum := sha256.Sum256([]byte("stale"))
	stale := filepath.Join(out, "assets", fmt.Sprintf("mdpress-%x.css", sum[:8]))
	writeTestFile(t, stale, "stale")
	writeTestFile(t, filepath.Join(out, "notes.pdf"), "keep me")
	if err := build(); err != nil {
		t.Fatalf("an earlier site must be overwritten: %v", err)
	}
	if !strings.Contains(sitePagePrefix(filepath.Join(out, "index.html"), 64<<10), siteGenerator) {
		t.Error("index.html is not the new site's home page")
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("a directory the site writes kept a stale file")
	}
	if data, err := os.ReadFile(filepath.Join(out, "notes.pdf")); err != nil || string(data) != "keep me" {
		t.Errorf("lost a file the site did not write: %v", err)
	}
	if matches, _ := filepath.Glob(filepath.Join(book, "mdpress-site-*.tmp")); len(matches) != 0 {
		t.Errorf("staging left behind: %v", matches)
	}
}

// A generated page is not evidence that the directory belongs to the site.
// Earlier versions could write one alongside the sources in a mixed build.
func TestSiteOutputProtectsBookSources(t *testing.T) {
	for _, target := range []string{".", "..", "part"} {
		t.Run(target, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := filepath.Join(t.TempDir(), "src")
			out := filepath.Join(book, target)
			if err := os.MkdirAll(filepath.Join(book, "part"), 0o755); err != nil {
				t.Fatal(err)
			}
			chapter := filepath.Join(book, "part", "topic.md")
			writeTestFile(t, filepath.Join(book, "SUMMARY.md"), "* [Topic](part/topic.md)\n")
			writeTestFile(t, chapter, "# Topic\n\nOriginal\n")
			index := filepath.Join(out, "index.html")
			build := func(format string) {
				t.Helper()
				rootCmd.SetArgs([]string{"build", book, "-f", format, "-o", out})
				if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
					t.Fatalf("building %s into %s must refuse the source directory, got %v", format, target, err)
				}
			}
			build("site,html")
			if _, err := os.Stat(index); !os.IsNotExist(err) {
				t.Fatal("mixed build wrote into the sources before refusing")
			}
			const old = "<head><meta name=\"generator\" content=\"mdPress\"></head>"
			writeTestFile(t, index, old)
			writeTestFile(t, filepath.Join(out, "search-index.json"), "[]")
			build("site")
			for _, edit := range []bool{false, true} {
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				err := executeServe(ctx, book, serveOptions{Host: "127.0.0.1", PortChanged: true, OutputDir: out, Edit: edit})
				cancel()
				if err == nil || !strings.Contains(err.Error(), "--output") {
					t.Fatalf("serve edit=%t must reject before starting the server, got %v", edit, err)
				}
			}
			for path, want := range map[string]string{index: old, chapter: "# Topic\n\nOriginal\n"} {
				if got, err := os.ReadFile(path); err != nil || string(got) != want {
					t.Fatalf("%s changed: %s, %v", path, got, err)
				}
			}
		})
	}
}

func TestMultilingualSiteProtectsSources(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book, _ := writeTwoLanguageProject(t)
	for _, out := range []string{book, filepath.Join(book, "zh")} {
		rootCmd.SetArgs([]string{"build", book, "-f", "html,site", "-o", out})
		if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
			t.Fatalf("language sources in %s must be protected: %v", out, err)
		}
		if _, err := os.Stat(filepath.Join(out, "index.html")); !os.IsNotExist(err) {
			t.Fatal("must refuse before writing the language picker")
		}
	}
}

func TestSiteOutputProtectsSourceAssetsAndUnlistedNotes(t *testing.T) {
	for _, name := range []string{"images/figure.png", "assets/figure.png", "notes/draft.markdown", "static/sub/figure.png", "static/new/output"} {
		t.Run(name, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := t.TempDir()
			writeProject(t, book, map[string]string{"README.md": "# Book\n\n![Figure](images/figure.png)\n", "SUMMARY.md": "* [Book](README.md)\n", "static/upload.txt": "keep"})
			original := filepath.Join(book, name)
			out := filepath.Dir(original)
			if name != "static/new/output" {
				writeProject(t, book, map[string]string{name: "source"})
			}
			check := func(format string) {
				t.Helper()
				rootCmd.SetArgs([]string{"build", book, "-o", out + string(filepath.Separator), "-f", format})
				if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
					t.Fatalf("expected unsafe output rejection, got %v", err)
				}
			}
			check("html,site")
			if _, err := os.Stat(filepath.Join(out, "index.html")); !os.IsNotExist(err) {
				t.Fatal("mixed build wrote into a source directory")
			}
			if name != "static/new/output" {
				writeTestFile(t, filepath.Join(out, "index.html"), "<head><meta name=\"generator\" content=\"mdPress\"></head>")
				writeTestFile(t, filepath.Join(out, "search-index.json"), "[]")
				check("site")
				if got := readProjectFile(t, book, name); got != "source" {
					t.Fatalf("lost %s", name)
				}
			}
		})
	}
}

func TestSiteRefusesStaticShadowOfSource(t *testing.T) {
	for _, target := range []string{"part/intro.md", "images/figure.png"} {
		t.Run(target, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := t.TempDir()
			writeProject(t, book, map[string]string{
				"SUMMARY.md":                      "* [Intro](part/intro.md)\n",
				"part/intro.md":                   "# Intro\n\n![figure](../images/figure.png)\n",
				"images/figure.png":               "original",
				"static/" + filepath.Base(target): "unrelated",
			})
			before := readProjectFile(t, book, target)
			rootCmd.SetArgs([]string{"build", book, "-o", filepath.Join(book, filepath.Dir(target)), "-f", "site,html"})
			if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
				t.Fatalf("expected rejection before copying static files, got %v", err)
			}
			if got := readProjectFile(t, book, target); got != before {
				t.Fatalf("overwritten: %s", got)
			}
		})
	}
}

func TestSiteRebuildRemovesObsoleteStaticImages(t *testing.T) {
	for _, bilingual := range []bool{false, true} {
		t.Run(fmt.Sprint(bilingual), func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book, sub := t.TempDir(), ""
			if bilingual {
				book, _ = writeTwoLanguageProject(t)
				sub = "zh"
			} else {
				writeTestFile(t, filepath.Join(book, "README.md"), "# Book\n")
			}
			file := filepath.Join(sub, "static", "social.png")
			writeProject(t, book, map[string]string{file: "image"})
			build := func() {
				t.Helper()
				rootCmd.SetArgs([]string{"build", book, "-f", "site"})
				if err := rootCmd.Execute(); err != nil {
					t.Fatal(err)
				}
			}
			build()
			build()
			if err := os.Remove(filepath.Join(book, file)); err != nil {
				t.Fatal(err)
			}
			build()
			if _, err := os.Stat(filepath.Join(book, "_book", sub, "social.png")); !os.IsNotExist(err) {
				t.Fatal("obsolete static image was not removed")
			}
		})
	}
}

func TestSiteRebuildRecognizesOnlyUnchangedCopies(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	out := filepath.Join(book, "dist")
	writeProject(t, book, map[string]string{
		"book.yaml":         "book:\n  title: Guide\n  cover:\n    image: cover.png\nchapters:\n  - file: intro.md\n",
		"intro.md":          "# Intro\n",
		"cover.png":         string(importTestPNG),
		"static/site.json":  `{"custom":true}`,
		"static/social.png": "first",
	})
	build := func(formats string) error {
		rootCmd.SetArgs([]string{"build", book, "-o", out + string(filepath.Separator), "-f", formats})
		return rootCmd.Execute()
	}
	for _, data := range []string{"first", "second", "third"} {
		writeTestFile(t, filepath.Join(book, "static", "social.png"), data)
		if err := build("site,html"); err != nil {
			t.Fatal(err)
		}
		if got := readProjectFile(t, out, "social.png"); got != data {
			t.Fatalf("published image is %q", got)
		}
	}
	if err := os.Remove(filepath.Join(book, "static", "social.png")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := build("site"); err != nil {
			t.Fatal(err)
		}
	}
	if got := readProjectFile(t, out, "site.json"); got != `{"custom":true}` {
		t.Fatalf("changed a custom site description: %s", got)
	}
	files, err := filepath.Glob(filepath.Join(out, "assets", "cover-*.png"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one generated cover: %v, %v", files, err)
	}
	writeTestFile(t, files[0], "edited")
	if err := build("site"); err == nil || !strings.Contains(err.Error(), "--output") {
		t.Fatalf("expected to protect the modified image: %v", err)
	}
	if data, err := os.ReadFile(files[0]); err != nil || string(data) != "edited" {
		t.Fatal("lost a modified file")
	}
}

// A site from a version that kept no record of its static files is still
// replaced after one of them changed or went away.
func TestSiteRebuildAfterUpgradeWithChangedStatic(t *testing.T) {
	for _, tc := range []struct {
		name, out, use string
		remove, refuse bool
	}{
		{name: "changed", out: "_book"},
		{name: "removed", out: "_book", remove: true},
		{name: "changed elsewhere", out: "dist"},
		{name: "removed elsewhere", out: "dist", remove: true, refuse: true},
		{name: "a picture of the book", out: "dist", use: "\n![](dist/social.png)\n", refuse: true},
		{name: "a picture of the book by name", out: "dist", use: "\n![[social.png]]\n", refuse: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := t.TempDir()
			writeProject(t, book, map[string]string{"README.md": "# Book\n", "static/social.png": "first"})
			out := filepath.Join(book, tc.out)
			build := func() error {
				rootCmd.SetArgs([]string{"build", book, "-f", "site", "-o", out + string(filepath.Separator)})
				return rootCmd.Execute()
			}
			if err := build(); err != nil {
				t.Fatal(err)
			}
			page := readProjectFile(t, out, "404.html")
			old, _, found := strings.Cut(page, "<!-- mdpress:copies ")
			if !found {
				t.Fatal("the site has no record of its static files")
			}
			writeTestFile(t, filepath.Join(out, "404.html"), old)
			writeTestFile(t, filepath.Join(book, "README.md"), "# Book\n"+tc.use)
			writeTestFile(t, filepath.Join(book, "static", "social.png"), "second")
			if tc.remove {
				if err := os.Remove(filepath.Join(book, "static", "social.png")); err != nil {
					t.Fatal(err)
				}
			}
			err := build()
			if tc.refuse {
				if err == nil || !strings.Contains(err.Error(), "--output") || readProjectFile(t, out, "social.png") != "first" {
					t.Fatalf("expected the picture to be protected, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(out, "social.png"))
			if tc.remove != os.IsNotExist(err) || (!tc.remove && string(data) != "second") {
				t.Fatalf("published picture is %q, %v", data, err)
			}
		})
	}
}

// A picture dropped into a site that has a record is not one of its copies.
func TestSiteRebuildProtectsAddedPicture(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	writeProject(t, book, map[string]string{"README.md": "# Book\n"})
	for i := range 2 {
		rootCmd.SetArgs([]string{"build", book, "-f", "site"})
		err := rootCmd.Execute()
		if i == 0 && err != nil {
			t.Fatal(err)
		}
		if i == 1 && (err == nil || readProjectFile(t, book, "_book/mine.png") != "mine") {
			t.Fatalf("expected the added picture to be protected, got %v", err)
		}
		writeTestFile(t, filepath.Join(book, "_book", "mine.png"), "mine")
	}
}

// An attachment is a source even when the site publishes a different file
// at its name. The refusal must precede writes by the sibling format too.
func TestSiteProtectsLinkedDocuments(t *testing.T) {
	for _, ext := range []string{"csv", "tsv", "txt", "PDF", "zip", "docx", "xlsx", "pptx", "odt", "ods", "odp", "py"} {
		t.Run(ext, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := t.TempDir()
			name := "data & notes." + ext
			writeProject(t, book, map[string]string{
				"SUMMARY.md":        "* [Part](part/chapter.md)\n",
				"part/chapter.md":   "# Part\n\n[Data][table]\n\n[table]: <../downloads/data%20%26%20notes." + ext + "#page=2>\n",
				"downloads/" + name: "original",
				"static/" + name:    "a different document",
			})
			out := filepath.Join(book, "downloads")
			rootCmd.SetArgs([]string{"build", book, "-o", out, "-f", "site,html"})
			if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
				t.Errorf("expected to refuse the attachment directory, got %v", err)
			}
			if got := readProjectFile(t, out, name); got != "original" {
				t.Errorf("overwrote the source with %q", got)
			}
			if files, err := os.ReadDir(out); err != nil || len(files) != 1 {
				t.Errorf("unexpected output in the source directory: %v, %v", files, err)
			}
		})
	}
}

func TestSiteProtectsLinkedDocumentInEarlierSite(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	out := filepath.Join(book, "public")
	writeProject(t, book, map[string]string{
		"README.md":        "# Handbook\n\n[Data](parts.csv)\n",
		"static/parts.csv": "first",
	})
	build := func() error {
		rootCmd.SetArgs([]string{"build", book, "-o", out, "-f", "site"})
		return rootCmd.Execute()
	}
	for _, text := range []string{"first", "second"} {
		writeTestFile(t, filepath.Join(book, "static", "parts.csv"), text)
		if err := build(); err != nil || readProjectFile(t, out, "parts.csv") != text {
			t.Fatalf("normal static update: %v", err)
		}
	}
	// The author now links directly to an original inside the output tree.
	writeProject(t, book, map[string]string{
		"public/assets/parts.csv": "original",
		"README.md":               "# Handbook\n\n[Data](public/assets/parts.csv)\n",
	})
	if err := build(); err == nil || !strings.Contains(err.Error(), "--output") {
		t.Fatalf("expected to protect the document, got %v", err)
	}
	for _, edit := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := executeServe(ctx, book, serveOptions{Host: "127.0.0.1", OutputDir: out, PortChanged: true, Edit: edit})
		cancel()
		if err == nil || !strings.Contains(err.Error(), "--output") {
			t.Fatalf("serve edit=%t must refuse the document directory: %v", edit, err)
		}
	}
	if got := readProjectFile(t, out, "assets/parts.csv"); got != "original" {
		t.Fatalf("lost the linked document: %q", got)
	}
	// Dropping the link does not authorize deletion of the original.
	writeTestFile(t, filepath.Join(book, "README.md"), "# Handbook\n\n[Data](parts.csv)\n")
	if err := build(); err == nil || !strings.Contains(err.Error(), "--output") {
		t.Fatalf("expected to protect the unlinked document, got %v", err)
	}
	if got := readProjectFile(t, out, "assets/parts.csv"); got != "original" {
		t.Fatalf("lost the unlinked document: %q", got)
	}
	// An attachment in the book and its generated copy are different files.
	if err := os.Rename(filepath.Join(out, "assets", "parts.csv"), filepath.Join(book, "parts.csv")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(book, "static", "parts.csv")); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"third", "fourth"} {
		writeTestFile(t, filepath.Join(book, "parts.csv"), text)
		if err := build(); err != nil || readProjectFile(t, book, "parts.csv") != text {
			t.Fatalf("normal document update: %v", err)
		}
	}
}

func TestServeKeepsLanguageExports(t *testing.T) {
	for _, tc := range []struct{ name, first, published, english, config string }{
		{"root", "", "", "en/", ""},
		{"siblings", "zh/", "zh/", "en/", ""},
		{"nested", "", "books/zh/", "books/en/", "  language_paths:\n    .: books/zh/\n    en: books/en/\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreGlobalFlags(t)
			book := t.TempDir()
			out := filepath.Join(book, "_book")
			writeProject(t, book, map[string]string{
				"LANGS.md":              "* [Chinese](" + filepath.Clean(tc.first) + ")\n* [English](en/)\n",
				tc.first + "book.yaml":  "book:\n  title: Chinese\noutput:\n  cover: false\n" + tc.config,
				tc.first + "README.md":  "# Chinese\n\nOriginal.\n",
				tc.first + "SUMMARY.md": "* [Chinese](README.md)\n",
				"en/book.yaml":          "book:\n  title: English\noutput:\n  cover: false\n",
				"en/README.md":          "# English\n\nOriginal.\n",
				"en/SUMMARY.md":         "* [English](README.md)\n",
			})
			rootCmd.SetArgs([]string{"build", book, "-o", out + string(filepath.Separator), "-f", "site,html,epub"})
			if err := rootCmd.Execute(); err != nil {
				t.Fatal(err)
			}
			exports := map[string]string{}
			for _, base := range []string{tc.published + "Chinese", tc.english + "English"} {
				for _, ext := range []string{".epub", ".html"} {
					exports[base+ext] = readProjectFile(t, out, base+ext)
				}
			}
			address := startBrowserPreview(t, book, false)
			ws, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(address, "http")+"/__mdpress_ws", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close() //nolint:errcheck
			if err := ws.SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil {
				t.Fatal(err)
			}
			exports[tc.english+"notes.pdf"] = "added while previewing"
			writeTestFile(t, filepath.Join(out, tc.english, "notes.pdf"), "added while previewing")
			for _, lang := range []string{tc.first, "en/"} {
				writeTestFile(t, filepath.Join(book, lang, "README.md"), "# New\n\nChanged.\n")
				for {
					_, msg, err := ws.ReadMessage()
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(string(msg), "reload") {
						break
					}
				}
				published := tc.published
				if lang == "en/" {
					published = tc.english
				}
				if !strings.Contains(readProjectFile(t, out, published+"index.html"), "Changed.") {
					t.Fatal("expected the new page after a reload")
				}
				for name, want := range exports {
					if got, err := os.ReadFile(filepath.Join(out, name)); err != nil || string(got) != want {
						t.Errorf("lost %s: %v", name, err)
					}
				}
			}
		})
	}
}

func TestSiteProtectsDownloadAliases(t *testing.T) {
	for _, tc := range []struct{ name, link, out, symlink string }{
		{"raw anchor", "downloads/data.csv", "downloads", ""},
		{"link to source", "other.csv", "downloads", "other.csv"},
		{"link inside output", "downloads/other.csv", "downloads", "downloads/other.csv"},
		{"same folder with another case", "downloads/data.csv", "DOWNLOADS", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := t.TempDir()
			out := filepath.Join(book, tc.out)
			writeProject(t, book, map[string]string{
				"README.md":          "# Book\n\n<A HREF=\"" + tc.link + "\">Download</A>\n",
				"downloads/data.csv": "source",
				"static/data.csv":    "other content",
			})
			if _, err := os.Stat(out); os.IsNotExist(err) {
				t.Skip("case-sensitive filesystem")
			}
			if tc.symlink != "" {
				target := filepath.Join(book, "downloads/data.csv")
				if strings.HasPrefix(tc.symlink, "downloads/") {
					target = filepath.Join(book, "original.csv")
					writeTestFile(t, target, "original")
				}
				if err := os.Symlink(target, filepath.Join(book, tc.symlink)); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			rootCmd.SetArgs([]string{"build", book, "-o", out, "-f", "site,html"})
			if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
				t.Errorf("expected protection of the link and its target, got %v", err)
			}
			if got := readProjectFile(t, book, "downloads/data.csv"); got != "source" {
				t.Errorf("overwrote the original: %q", got)
			}
		})
	}
}

func TestMultilingualSiteChecksLaterLanguageDownloadsBeforeWriting(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	writeProject(t, book, map[string]string{
		"LANGS.md":              "* [Chinese](.)\n* [English](en/)\n",
		"README.md":             "# Chinese\n",
		"SUMMARY.md":            "* [Chinese](README.md)\n",
		"static/data.csv":       "new",
		"en/README.md":          "# English\n\n[Source](documents/data.csv)\n",
		"en/documents/data.csv": "original",
	})
	out := filepath.Join(book, "en", "documents")
	rootCmd.SetArgs([]string{"build", book, "-o", out, "-f", "site,html"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
		t.Errorf("expected the second language's document to be protected, got %v", err)
	}
	if got := readProjectFile(t, out, "data.csv"); got != "original" {
		t.Errorf("first language overwrote the second language's document: %q", got)
	}
	if files, err := os.ReadDir(out); err != nil || len(files) != 1 {
		t.Errorf("must check all languages before writing: %v, %v", files, err)
	}
}

// A previous output may be linked to a document somewhere else in the book.
// Writing through an existing name would truncate that original as well.
func TestSiteDoesNotWriteThroughDownloadAliases(t *testing.T) {
	for _, mode := range []string{"hard link", "symbolic link", "linked folder", "hard linked index", "symlinked index"} {
		t.Run(mode, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := t.TempDir()
			out := filepath.Join(book, "public")
			if err := os.Mkdir(out, 0o755); err != nil {
				t.Fatal(err)
			}
			dest := "chart.csv"
			index := strings.HasSuffix(mode, "index")
			if mode == "linked folder" {
				dest = "data/chart.csv"
			}
			writeProject(t, book, map[string]string{
				"README.md":           "# Handbook\n\n[Data](downloads/chart.csv)\n",
				"downloads/chart.csv": "original",
			})
			if index {
				dest = "search-index.json"
			} else {
				writeProject(t, book, map[string]string{"static/" + dest: "published"})
			}
			source := filepath.Join(book, "downloads", "chart.csv")
			target := filepath.Join(out, dest)
			var err error
			switch mode {
			case "hard link", "hard linked index":
				err = os.Link(source, target)
			case "symbolic link", "symlinked index":
				err = os.Symlink(source, target)
			case "linked folder":
				err = os.Symlink(filepath.Dir(source), filepath.Dir(target))
			}
			if err != nil {
				t.Skipf("links unavailable: %v", err)
			}
			rootCmd.SetArgs([]string{"build", book, "-o", out, "-f", "site,html"})
			if err := rootCmd.Execute(); err != nil {
				if !strings.Contains(err.Error(), "--output") {
					t.Fatal(err)
				}
			} else if got := readProjectFile(t, out, dest); index && !strings.Contains(got, "Handbook") || !index && got != "published" {
				t.Fatalf("wrong document in the site: %q", got)
			}
			if got := readProjectFile(t, book, "downloads/chart.csv"); got != "original" {
				t.Fatalf("published through the %s, overwriting the original with %q", mode, got)
			}
		})
	}
}

func TestServeProtectsUnpackagedDocuments(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	writeTestFile(t, filepath.Join(book, "README.md"), "# Book\n")
	out := filepath.Join(book, "downloads")
	rootCmd.SetArgs([]string{"build", book, "-o", out, "-f", "site"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"json", "py", "epub"} {
		name := "chart." + ext
		writeProject(t, book, map[string]string{
			"README.md":         "# Book\n\n[Missing](missing.csv) and [Data](downloads/" + name + ")\n",
			"downloads/" + name: "original",
			"static/" + name:    "new",
		})
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		err := executeServe(ctx, book, serveOptions{Host: "127.0.0.1", OutputDir: out, PortChanged: true})
		cancel()
		if err == nil || !strings.Contains(err.Error(), "--output") || readProjectFile(t, out, name) != "original" {
			t.Fatalf("preview did not protect %s: %v", name, err)
		}
	}
}

func TestBuildProtectsLinkedExportFiles(t *testing.T) {
	for _, tc := range []struct{ format, file string }{
		{"pdf", "Guide.pdf"}, {"typst", "Guide-typst.pdf"}, {"html", "Guide.html"}, {"epub", "Guide.epub"},
		{"site,html", "Guide.html"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := t.TempDir()
			writeProject(t, book, map[string]string{
				"README.md": "# Guide\n\n[Original](" + tc.file + ")\n",
				tc.file:     "original document",
			})
			rootCmd.SetArgs([]string{"build", book, "-o", filepath.Join(book, "Guide.pdf"), "-f", tc.format})
			if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
				t.Errorf("expected refusal before writing, got %v", err)
			}
			if got := readProjectFile(t, book, tc.file); got != "original document" {
				t.Errorf("overwrote %s", tc.file)
			}
			if _, err := os.Stat(filepath.Join(book, "Guide_site")); !os.IsNotExist(err) {
				t.Fatalf("the site should not have been written: %v", err)
			}
		})
	}
}

func TestBuildAllowsRepeatedExportBesideDownloads(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	writeProject(t, book, map[string]string{
		"README.md":      "# Guide\n\n[Original](docs/Guide.pdf)\n",
		"docs/Guide.pdf": "original document",
	})
	for range 2 {
		rootCmd.SetArgs([]string{"build", book, "-o", filepath.Join(book, "Guide.html"), "-f", "html"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMultilingualBuildProtectsAnotherLanguagesDownload(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	writeProject(t, book, map[string]string{
		"LANGS.md":                  "* [Chinese](.)\n* [English](en/)\n",
		"README.md":                 "# Chinese\n",
		"SUMMARY.md":                "* [Chinese](README.md)\n",
		"en/README.md":              "# English\n\n[Source](documents/Chinese.html)\n",
		"en/documents/Chinese.html": "original",
	})
	out := filepath.Join(book, "en", "documents")
	rootCmd.SetArgs([]string{"build", book, "-o", out, "-f", "html"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--output") {
		t.Errorf("expected protection of the linked file, got %v", err)
	}
	if got := readProjectFile(t, out, "Chinese.html"); got != "original" {
		t.Errorf("first language overwrote the second language's document")
	}
}

func TestSiteDoesNotWriteThroughAssetFolder(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	out := filepath.Join(book, "public")
	originals := filepath.Join(book, "originals")
	writeProject(t, book, map[string]string{
		"README.md":           "# Handbook\n\n![Chart](originals/chart.svg)\n",
		"originals/chart.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="20"></svg>`,
	})
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(originals, filepath.Join(out, "assets")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	rootCmd.SetArgs([]string{"build", book, "-o", out, "-f", "site,html"})
	if err := rootCmd.Execute(); err == nil {
		t.Error("published through a linked assets directory")
	}
	if files, err := os.ReadDir(originals); err != nil || len(files) != 1 {
		t.Errorf("build wrote into original pictures: %v, %v", files, err)
	}
}
