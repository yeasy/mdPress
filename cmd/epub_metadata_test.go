package cmd

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/pdf"
)

func TestEPUBLinksUsePackagedChaptersAndOriginalTitleAnchors(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "guide"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "book.yaml"), `book:
  title: Links
chapters:
  - {title: Start, file: intro.md}
  - {title: First, file: first.md}
  - {title: Second, file: guide/second.md}
  - {title: Notes, file: notes.md}
  - {title: Cover, file: cover.md}
output:
  cover: true
  toc_chapter_numbers: false
  section_numbers: off
`)
	writeTestFile(t, filepath.Join(dir, "intro.md"), `# Start

[First](first.md#nav) [Second](guide/second.md#nav) [Part](guide/second.md#usage)
[Notes](notes.md) [Cover](cover.md#Cover) and Banana.
`)
	writeTestFile(t, filepath.Join(dir, "first.md"), "# Nav\n\n## Usage\n")
	writeTestFile(t, filepath.Join(dir, "guide", "second.md"), "# Short title {#nav}\n\n## Usage\n\n[Top](#nav)\n")
	writeTestFile(t, filepath.Join(dir, "notes.md"), "## Glossary\n\n[Start](intro.md#start)\n")
	writeTestFile(t, filepath.Join(dir, "cover.md"), "# Front {#Cover}\n")
	writeTestFile(t, filepath.Join(dir, "GLOSSARY.md"), "## Banana\n\nA fruit.\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "links.epub")
	if err := executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"epub"}, out, "", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	// Chapter documents are named by position, not by heading slug.
	for name, links := range map[string][]string{
		"ch001": {
			`href="ch002.xhtml#nav"`, `href="ch003.xhtml#nav"`, `href="ch003.xhtml#usage"`,
			`href="ch004.xhtml"`, `href="ch006.xhtml#glossary-banana"`, `href="ch005.xhtml#Cover"`,
		},
		"ch005": {`<h1 id="Cover">Cover</h1>`},
		"ch002": {`<h1 id="nav">First</h1>`},
		"ch003": {`<h1 id="nav">Second</h1>`, `href="#nav"`, `id="usage"`},
		"ch004": {`id="glossary"`, `<h2 id="glossary">Glossary</h2>`},
		"ch006": {`id="glossary-banana"`},
	} {
		doc, err := fs.ReadFile(archive, "OEBPS/"+name+".xhtml")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range links {
			if strings.Count(string(doc), want) != 1 {
				t.Errorf("%s.xhtml should contain %s exactly once:\n%s", name, want, doc)
			}
		}
	}
}

// book.yaml's publishing metadata used to have nowhere to go: the EPUB
// generator wrote publisher, ISBN, date, rights and subjects, but nothing
// filled them in.
func TestEPUBCarriesPublishingMetadata(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), `book:
  title: Meta
  publisher: Acme Press
  isbn: 978-0-306-40615-7
  date: "2026-12-06"
  copyright: © 2026 Acme
  subjects: [Programming, Go]
chapters:
  - title: One
    file: one.md
`)
	writeTestFile(t, filepath.Join(dir, "one.md"), "# One\n\nText.\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	quiet = true
	t.Cleanup(func() { quiet = false })
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	if err := executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"epub"}, out, "", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "out", "*.epub"))
	if len(matches) != 1 {
		t.Fatalf("epub not found: %v", matches)
	}
	archive, err := zip.OpenReader(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var opf string
	for _, f := range archive.File {
		if strings.HasSuffix(f.Name, ".opf") {
			r, _ := f.Open()
			data, _ := io.ReadAll(r)
			_ = r.Close()
			opf = string(data)
		}
	}
	for _, want := range []string{"<dc:publisher>Acme Press</dc:publisher>", "9780306406157", "<dc:date>2026-12-06</dc:date>", "© 2026 Acme", "<dc:subject>Programming</dc:subject>", "<dc:subject>Go</dc:subject>"} {
		if !strings.Contains(opf, want) {
			t.Errorf("OPF lacks %q:\n%s", want, opf)
		}
	}
}

// A chapter's archive name does not grow with its title: a 100-character CJK
// heading used to give a 300-byte file name that unzip cannot create.
func TestEPUBChapterFilenamesStayShortForLongTitles(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("非常长的中文标题", 13)
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book:\n  title: Long\nchapters:\n  - {title: "+long+", file: a.md}\n  - {title: B, file: b.md}\n")
	writeTestFile(t, filepath.Join(dir, "a.md"), "# "+long+"\n\n[B](b.md#later)\n")
	writeTestFile(t, filepath.Join(dir, "b.md"), "# B\n\n## Later\n\n[Back](a.md)\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "long.epub")
	if err := executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"epub"}, out, "", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	for _, f := range archive.File {
		if len(path.Base(f.Name)) > 32 {
			t.Errorf("archive entry name too long: %s", f.Name)
		}
	}
	for name, want := range map[string]string{
		"ch001.xhtml": `href="ch002.xhtml#later"`,
		"ch002.xhtml": `href="ch001.xhtml"`,
		"nav.xhtml":   `href="ch001.xhtml"`,
	} {
		doc, err := fs.ReadFile(archive, "OEBPS/"+name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(doc), want) {
			t.Errorf("%s should contain %s:\n%s", name, want, doc)
		}
	}
}

// The default cover is declared as a PNG when it can be drawn, so library
// views that skip SVG cover images still show it, and stays SVG otherwise.
func TestEPUBDefaultCoverIsRasterizedWhenPossible(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantHref  string
		wantMedia string
	}{
		{"drawn", nil, "assets/cover.png", "image/png"},
		{"no chrome", errors.New("no Chrome"), "assets/cover.svg", "image/svg+xml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := rasterizeEPUBCover
			t.Cleanup(func() { rasterizeEPUBCover = old })
			var gotSVG string
			rasterizeEPUBCover = func(_ context.Context, _ *pdf.Browser, svg []byte, w, h int) ([]byte, error) {
				gotSVG = string(svg)
				if w != 1600 || h != 2560 {
					t.Errorf("cover drawn at %dx%d", w, h)
				}
				return []byte("\x89PNG\r\n\x1a\nfake"), tc.err
			}
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "book.yaml"), "book:\n  title: Covered\nchapters:\n  - {title: One, file: one.md}\n")
			writeTestFile(t, filepath.Join(dir, "one.md"), "# One\n\nText.\n")
			cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(dir, "covered.epub")
			if err := executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"epub"}, out, "", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(gotSVG, "Covered") {
				t.Errorf("the rasterizer was not given the cover SVG: %q", gotSVG)
			}
			archive, err := zip.OpenReader(out)
			if err != nil {
				t.Fatal(err)
			}
			defer archive.Close()
			opf, err := fs.ReadFile(archive, "OEBPS/content.opf")
			if err != nil {
				t.Fatal(err)
			}
			want := `<item id="cover-image" href="` + tc.wantHref + `" media-type="` + tc.wantMedia + `" properties="cover-image"/>`
			if !strings.Contains(string(opf), want) {
				t.Errorf("OPF lacks %s:\n%s", want, opf)
			}
			if _, err := fs.Stat(archive, "OEBPS/"+tc.wantHref); err != nil {
				t.Errorf("cover file missing: %v", err)
			}
		})
	}
}
