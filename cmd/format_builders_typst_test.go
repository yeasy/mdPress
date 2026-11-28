package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/typst"
)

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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rewriteTypstImagePaths(tt.in, chapterDir, root, nil); got != tt.want {
				t.Errorf("rewriteTypstImagePaths(%q)\n got: %q\nwant: %q", tt.in, got, tt.want)
			}
		})
	}
}

// The rewritten Markdown must convert to an #image call naming the file on
// disk, relative to the Typst root.
func TestRewriteTypstImagePathsConvertsToTypstPath(t *testing.T) {
	root, chapterDir := typstImageBook(t)
	md := rewriteTypstImagePaths(`![chart](../images/my%20pic.png "Chart")`, chapterDir, root, nil)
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
	got := rewriteTypstImagePaths("![s](link.png)", chapterDir, root, nil)
	if strings.Contains(got, "link.png") {
		t.Errorf("symlink escaping the root was kept: %q", got)
	}
}
