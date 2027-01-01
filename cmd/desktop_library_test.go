package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopLibraryReadsABookByItself(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "poems")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"book.yaml": "book:\n  title: Tang Poems\n  cover:\n    image: front.png\n", "SUMMARY.md": "* [One](one.md)\n", "one.md": "# One\n", "front.png": "x",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	desktopLibraryCmd.SetOut(&out)
	desktopLibraryCmd.SetContext(t.Context())
	defer desktopLibraryCmd.SetOut(nil)
	if err := desktopLibraryCmd.RunE(desktopLibraryCmd, []string{dir}); err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Kind  string
		Books []struct{ ID, Title, Cover string }
	}
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	if answer.Kind != "book" || len(answer.Books) != 1 || answer.Books[0].Title != "Tang Poems" || filepath.Base(answer.Books[0].Cover) != "front.png" {
		t.Fatalf("got %s", out.String())
	}
}
