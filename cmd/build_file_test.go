package cmd

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportOneMarkdown(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"notes", "static"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const table = "inventory,quantity\nNP9006,1\n"
	writeTestFile(t, filepath.Join(root, "notes", "lecture.md"), "# Public lecture\n\n[Table](../static/table.csv)\n")
	writeTestFile(t, filepath.Join(root, "static", "table.csv"), table)
	writeTestFile(t, filepath.Join(root, "static", "unrelated.txt"), "unrelated-static-marker")
	writeTestFile(t, filepath.Join(root, "private.md"), "# Staff only\n\nunrelated-markdown-marker")
	writeTestFile(t, filepath.Join(root, "book.yaml"), "deliberately: [invalid")

	t.Run("project relative selection includes only referenced files", func(t *testing.T) {
		restoreGlobalFlags(t)
		defer suppressOutput(t)()
		output := t.TempDir()
		rootCmd.SetArgs([]string{"build", root, "--file", "notes/lecture.md", "--format", "site,html", "--output", output})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		html, err := os.ReadFile(filepath.Join(output, "Public-lecture.html"))
		if err != nil || !strings.Contains(string(html), base64.StdEncoding.EncodeToString([]byte(table))) ||
			strings.Contains(string(html), "unrelated-markdown-marker") {
			t.Errorf("standalone file should contain the table and only the requested chapter: %v", err)
		}
		index, err := os.ReadFile(filepath.Join(output, "search-index.json"))
		if err != nil || !strings.Contains(string(index), "Public lecture") || strings.Contains(string(index), "Staff only") {
			t.Errorf("unexpected site search index: %s, %v", index, err)
		}
		if _, err := os.Stat(filepath.Join(output, "unrelated.txt")); !os.IsNotExist(err) {
			t.Errorf("unreferenced static file published: %v", err)
		}
		matches, err := filepath.Glob(filepath.Join(output, "assets", "downloads", "*", "table.csv"))
		if err != nil || len(matches) != 1 {
			t.Fatalf("expected one linked site download, got %v: %v", matches, err)
		}
	})

	t.Run("local file argument", func(t *testing.T) {
		restoreGlobalFlags(t)
		defer suppressOutput(t)()
		target := filepath.Join(t.TempDir(), "one.html")
		rootCmd.SetArgs([]string{"build", filepath.Join(root, "private.md"), "--format", "html", "--output", target})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(target)
		if err != nil || !strings.Contains(string(b), "unrelated-markdown-marker") || strings.Contains(string(b), "Public lecture") {
			t.Errorf("file argument did not isolate the selected Markdown: %v", err)
		}
	})

	t.Run("file must stay inside the selected folder", func(t *testing.T) {
		restoreGlobalFlags(t)
		defer suppressOutput(t)()
		target := filepath.Join(t.TempDir(), "one.html")
		rootCmd.SetArgs([]string{"build", filepath.Join(root, "notes"), "--file", "../private.md", "--format", "html", "--output", target})
		if err := rootCmd.Execute(); err == nil {
			t.Fatal("accepted file outside the source directory")
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Errorf("unexpected article output: %v", err)
		}
	})
}

func TestDesktopBuildIgnoresRawHTMLAndPlugins(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "README.md"), "# Hello\n\n<script>rawScriptMarker()</script>\n\nVisible text\n")
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book:\n  title: Example\nchapters:\n  - title: Hello\n    file: README.md\nmarkdown:\n  allow_html: true\nplugins:\n  - name: unsafe\n    path: missing-program\n")
	output := filepath.Join(t.TempDir(), "output.html")
	rootCmd.SetArgs([]string{"build", "--desktop-safe", "--format", "html", "--output", output, "--", dir})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	data := readImported(t, output)
	if strings.Contains(data, "<script>rawScriptMarker()") || !strings.Contains(data, "Visible text") {
		t.Fatal("desktop export included raw HTML or lost the article")
	}
}
