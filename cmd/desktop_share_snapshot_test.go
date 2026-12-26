package cmd

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopShareSnapshotIncludesOnlyReadingAssets(t *testing.T) {
	root := t.TempDir()
	writeShareFixture(t, root, "book.yaml", []byte(`book:
  title: Shared Readable Book
  language: zh-CN
output:
  edit_base: https://edit.invalid/book/
  footer_html: "<p>Private custom footer</p>"
style:
  custom_css: private.css
plugins:
  - name: dormant
    path: unused-helper
plantuml:
  server: https://diagram.invalid/
chapters:
  - title: Introduction
    file: manuscript/one.md
    sections:
      - file: manuscript/two.markdown
`))
	writeShareFixture(t, root, "manuscript/one.md", []byte(strings.Join([]string{
		"# Introduction",
		"",
		"Search this unique phrase. See [Second chapter](two.markdown#chapter-two).",
		"",
		"![Printed chart](chart.png)",
		"",
		"![Remote chart](https://image.invalid/a.png)",
		"",
		"Open [private handout](handout.pdf) and [external article](https://reference.invalid/).",
		"",
		"<div>Private raw HTML marker</div>",
		"",
		"Inline math $x + y$ is visible.",
		"",
		"```mermaid",
		"graph TD",
		"    A --> B",
		"```",
		"",
		"```plantuml",
		"Alice -> Bob",
		"```",
	}, "\n")))
	writeShareFixture(t, root, "manuscript/two.markdown", []byte("# Chapter two\n\nThis is the second chapter.\n\n![Plan](pictures/plan.png)\n\n![Plan again](pictures/plan.png)"))
	writeShareFixture(t, root, "manuscript/handout.pdf", []byte("PRIVATE_ATTACHMENT"))
	writeShareFixture(t, root, "unlisted-draft.md", []byte("PRIVATE_DRAFT"))
	writeShareFixture(t, root, "static/private.txt", []byte("PRIVATE_STATIC"))
	writeShareFixture(t, root, "private.css", []byte("/* PRIVATE_STYLES */"))
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	img.WriteString("PRIVATE_IMAGE_METADATA")
	writeShareFixture(t, root, "manuscript/chart.png", img.Bytes())
	// Written from the book's own directory rather than the chapter's.
	writeShareFixture(t, root, "pictures/plan.png", img.Bytes())

	destination := filepath.Join(t.TempDir(), "snapshot.zip")
	cmd := newDesktopShareSnapshotCommand()
	cmd.SetArgs([]string{"--source", root, "--output", destination})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.OpenReader(destination)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	files := make(map[string][]byte)
	for _, entry := range reader.File {
		if !entry.Mode().IsRegular() {
			t.Fatalf("non-file entry %q", entry.Name)
		}
		f, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name] = data
	}
	checkText := func(label string, data []byte, want []string, forbidden []string) {
		t.Helper()
		for _, value := range want {
			if !bytes.Contains(data, []byte(value)) {
				t.Errorf("%s does not contain %q", label, value)
			}
		}
		for _, value := range forbidden {
			if bytes.Contains(data, []byte(value)) {
				t.Errorf("%s exposed %q", label, value)
			}
		}
	}

	checkText("home", files["index.html"], []string{
		`<html lang="zh-CN">`, `data-reading-share`, `id="mdpress-share-ui"`,
		`href="chapter-002.html#chapter-two"`, `alt="Printed chart"`, "Remote chart",
		"<pre>", "graph TD", "Alice -&gt; Bob", "katex.min.css",
	}, []string{
		"<script>", "Private raw HTML marker", "Private custom footer",
		"image.invalid", "reference.invalid", "edit.invalid", "diagram.invalid",
		"handout.pdf", "manuscript/", "data-reader-source", "data-reading-preview",
	})
	checkText("second chapter", files["chapter-002.html"], []string{"This is the second chapter.", `.png" alt="Plan"`, `.png" alt="Plan again"`}, nil)
	checkText("index", files["search-index.json"], []string{"Search this unique phrase", "chapter-002.html"}, []string{"manuscript/"})
	var imageCount, scriptCount, fontCount int
	for key, data := range files {
		checkText(key, data, nil, []string{"PRIVATE_DRAFT", "PRIVATE_STATIC", "PRIVATE_STYLES",
			"PRIVATE_ATTACHMENT", "PRIVATE_IMAGE_METADATA", root})
		switch {
		case strings.HasPrefix(key, "assets/img-"):
			imageCount++
		case strings.HasSuffix(key, ".woff2"):
			fontCount++
		case strings.HasSuffix(key, ".js"):
			scriptCount++
			checkText(key, data, nil, []string{"mdpressDesktop", "Ask AI", "cdn.jsdelivr.net"})
		}
	}
	if imageCount != 1 || scriptCount != 1 || fontCount == 0 {
		t.Fatalf("expected one raster, one reader script and bundled fonts; got %d, %d, %d", imageCount, scriptCount, fontCount)
	}
}

func TestDesktopShareSnapshotRequiresExplicitRegularChapters(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(t.TempDir(), "snapshot.zip")
	writeShareFixture(t, root, "draft.md", []byte("# Unlisted draft"))
	if err := buildDesktopShareSnapshot(t.Context(), root, destination); err == nil {
		t.Fatal("book without an explicit outline became shareable")
	}
	external := t.TempDir()
	writeShareFixture(t, external, "chapter.md", []byte("# An adjacent file"))
	if err := os.Symlink(filepath.Join(external, "chapter.md"), filepath.Join(root, "linked.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writeShareFixture(t, root, "SUMMARY.md", []byte("* [Linked chapter](linked.md)"))
	if err := buildDesktopShareSnapshot(t.Context(), root, destination); err == nil {
		t.Fatal("symlinked chapter became shareable")
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("a failed build published a snapshot: %v", err)
	}
}

func writeShareFixture(t *testing.T, root, name string, data []byte) {
	t.Helper()
	name = filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
