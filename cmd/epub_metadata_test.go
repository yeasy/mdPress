package cmd

import (
	"archive/zip"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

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
	if err := executeBuildForConfig(context.Background(), cfg, []string{"epub"}, out, "", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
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
