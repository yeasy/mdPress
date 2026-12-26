package build

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/typst"
)

// typstChapters hands every chapter to the Typst generator with its source
// path, so links between chapter files can be resolved inside the PDF, and
// its images rewritten relative to the book root. The book title is not a
// chapter: the template's title page already carries it.
func TestTypstChaptersKeepFilesAndTitles(t *testing.T) {
	root, _ := typstImageBook(t)
	cfg := &config.BookConfig{}
	cfg.SetBaseDir(root)
	cfg.Book.Title = "Book"
	bc := &buildContext{
		Config: cfg,
		ChaptersHTML: []renderer.ChapterHTML{
			{Title: "One", Number: "1", Depth: 1, Headings: []renderer.NavHeading{{ID: "a", Number: "1.1", Children: []renderer.NavHeading{{ID: "b", Number: "1.1.1"}, {ID: "c"}}}}},
			{Title: "Glossary"},
		},
		ChapterFiles:    []string{"chapters/one.md", ""},
		ChapterMarkdown: []string{"![a](local.png) [two](two.md)", "**API**: x"},
	}
	got := typstChapters(context.Background(), bc, root)
	want := []typst.Chapter{
		{File: "chapters/one.md", Title: "One", Markdown: "![a](</chapters/local.png>) [two](two.md)",
			Number: "1", HeadingNumbers: map[string]string{"a": "1.1", "b": "1.1.1"}, Depth: 1},
		{Title: "Glossary", Markdown: "**API**: x"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("chapter %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// typstImageBook lays out a book root with a chapter directory and images:
//
//	root/images/pic.png, root/images/my pic.png, root/chapters/local.png
func typstImageBook(t *testing.T) (root, chapterDir string) {
	t.Helper()
	root = t.TempDir()
	chapterDir = filepath.Join(root, "chapters")
	for _, f := range []string{
		filepath.Join(root, "images", "pic.png"),
		filepath.Join(root, "images", "my pic.png"),
		filepath.Join(chapterDir, "local.png"),
	} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, chapterDir
}

func TestRewriteTypstImagePaths(t *testing.T) {
	root, chapterDir := typstImageBook(t)
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"chapter-relative", "![a](local.png)", "![a](</chapters/local.png>)"},
		{"parent-relative", "![a](../images/pic.png)", "![a](</images/pic.png>)"},
		// The title used to be captured as part of the path, so the image
		// was reported missing and replaced by its alt text.
		{"title", `![a](../images/pic.png "A picture")`, "![a](</images/pic.png>)"},
		// Angle brackets used to become part of the path.
		{"angle brackets", "![a](<../images/my pic.png>)", "![a](</images/my%20pic.png>)"},
		{"percent-encoded", "![a](../images/my%20pic.png)", "![a](</images/my%20pic.png>)"},
		// Typst rejects '\' in paths: "path must not contain a backslash".
		{"windows separators", `![a](..\images\pic.png)`, "![a](</images/pic.png>)"},
		{"query and fragment ignored", "![a](local.png?v=2#x)", "![a](</chapters/local.png>)"},
		{"rooted path is book-root relative", "![a](/images/pic.png)", "![a](/images/pic.png)"},
		{"reference image", "![a][p]\n\n[p]: local.png", "![a](</chapters/local.png>)\n\n[p]: local.png"},
		{"remote image left for the generator", "![a](https://example.com/x.png)", "![a](https://example.com/x.png)"},
		{"data image left for the generator", "![a](data:image/png;base64,AAAA)", "![a](data:image/png;base64,AAAA)"},
		{"missing image becomes its alt text", "see ![the diagram](nope.png) here", "see the diagram here"},
		{"outside the root becomes its alt text", "![x](../../outside.png)", "x"},
		{"unsupported scheme becomes its alt text", "![x](ftp://host/x.png)", "x"},
		// Examples in code are not images and used to be rewritten (or
		// replaced by alt text) inside the code block.
		{"fenced code untouched", "```md\n![a](nope.png)\n```", "```md\n![a](nope.png)\n```"},
		{"indented code untouched", "    ![a](nope.png)", "    ![a](nope.png)"},
		{"code span untouched", "`![a](nope.png)`", "`![a](nope.png)`"},
		// <img> in raw HTML resolves like a Markdown image.
		{"html image", `<p align="center"><img src="../images/pic.png"></p>`, `<p align="center"><img src="/images/pic.png"></p>`},
		{"missing html image becomes its alt text", `<img src="nope.png" alt="a-b">`, "a&#45;b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rewriteTypstImagePaths(tt.in, chapterDir, root, root, nil); got != tt.want {
				t.Errorf("rewriteTypstImagePaths(%q)\n got: %q\nwant: %q", tt.in, got, tt.want)
			}
		})
	}
}

// The rewritten Markdown must convert to an #image call naming the file on
// disk, relative to the Typst root.
func TestRewriteTypstImagePathsConvertsToTypstPath(t *testing.T) {
	root, chapterDir := typstImageBook(t)
	md := rewriteTypstImagePaths(`![chart](../images/my%20pic.png "Chart")`, chapterDir, root, root, nil)
	got := (&typst.MarkdownToTypstConverter{}).Convert(md)
	if want := `#image("/images/my pic.png", alt: "chart")`; got != want {
		t.Errorf("converted = %q, want %q", got, want)
	}
}

func TestRewriteTypstImagePathsRejectsSymlinkOutsideRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root, chapterDir := typstImageBook(t)
	outside := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outside, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(chapterDir, "link.png")); err != nil {
		t.Fatal(err)
	}
	got := rewriteTypstImagePaths("![s](link.png)", chapterDir, root, root, nil)
	if strings.Contains(got, "link.png") {
		t.Errorf("symlink escaping the root was kept: %q", got)
	}
}

// TestTypstMarginsFollowThePageBox pins that the Typst PDF takes the same
// margins as the Chromium PDF. It used to fall back to a fixed 20mm on every
// edge, ignoring the theme and style.margin, so the two PDFs of one book had
// different page boxes.
func TestTypstMarginsFollowThePageBox(t *testing.T) {
	cfg := config.DefaultConfig()
	// A theme's margins reach the config through ApplyThemeLayout, as in a
	// real build.
	cfg.ApplyThemeLayout("", config.MarginConfig{Top: 18, Bottom: 22, Left: 15, Right: 12.5})

	left, right, top, bottom := typstMargins(cfg)
	if left != "15mm" || right != "12.5mm" || top != "18mm" || bottom != "22mm" {
		t.Fatalf("theme margins: got left=%s right=%s top=%s bottom=%s", left, right, top, bottom)
	}

	cfg.Output.MarginLeft = "1in"
	left, right, _, _ = typstMargins(cfg)
	if left != "25.4mm" || right != "12.5mm" {
		t.Errorf("output.margin_left should override only its edge: got left=%s right=%s", left, right)
	}
}
