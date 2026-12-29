package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanMarkdownFilesLeavesGeneratedNotesLocal(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Reading"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "chapter.md"), "# Manuscript")
	writeTestFile(t, filepath.Join(dir, "note.md"), "---\nsource: ai-answer\n---\n# Generated answer")
	writeTestFile(t, filepath.Join(dir, "Reading", ".mdpress-reading-notes"), "")
	writeTestFile(t, filepath.Join(dir, "Reading", "notes.md"), "# Notes")
	files, err := scanMarkdownFiles(dir)
	if err != nil || len(files) != 1 || files[0].RelPath != "chapter.md" {
		t.Fatalf("init included a working note: %v, %v", files, err)
	}
}

func TestReadingFilePreviewOpensLocalCitationAtPDFPage(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	root, preview := t.TempDir(), filepath.Join(t.TempDir(), "preview")
	if err := os.Mkdir(filepath.Join(root, "Notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "Ref 1.pdf"), "Original PDF")
	writeTestFile(t, filepath.Join(root, "Notes", "answer.md"), `---
generated_by: mdpress-assistant
---
# Answer

- [1] [Source page 3](../Ref%201.pdf#page=3 "mdpress:source")
`)
	rootCmd.SetArgs([]string{"build", root, "--format", "site", "--output", preview, "--quiet", "--reading-preview", "--reading-file", "Notes/answer.md"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(preview, "index.html"))
	if err != nil || !strings.Contains(string(page), `href="mdpress-project://file/Ref%201.pdf#page=3"`) {
		t.Fatalf("native reader lost the PDF or page number: %v", err)
	}
}
