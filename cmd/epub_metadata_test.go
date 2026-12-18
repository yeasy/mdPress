package cmd

import (
	"archive/zip"
	"context"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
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
	for name, links := range map[string][]string{
		"start": {
			`href="nav-2.xhtml#nav"`, `href="nav-2-2.xhtml#nav"`, `href="nav-2-2.xhtml#usage"`,
			`href="glossary-2.xhtml"`, `href="glossary.xhtml#glossary-banana"`, `href="Cover-2.xhtml#Cover"`,
		},
		"Cover-2":    {`<h1 id="Cover">Cover</h1>`},
		"nav-2":      {`<h1 id="nav">First</h1>`},
		"nav-2-2":    {`<h1 id="nav">Second</h1>`, `href="#nav"`, `id="usage"`},
		"glossary-2": {`id="glossary"`, `<h2 id="glossary">Glossary</h2>`},
		"glossary":   {`id="glossary-banana"`},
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
