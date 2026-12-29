package output

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The record of copied files is on the page every missing address is answered
// with, so it stays small. The one that v0.41 wrote is still understood.
func TestSiteCopiesReadsBothRecords(t *testing.T) {
	const files = 1000
	picture := sha256.Sum256([]byte("picture"))
	whole := func(rel string) string {
		id := sha256.Sum256(append([]byte(rel+"\x00"), picture[:]...))
		return hex.EncodeToString(id[:])
	}
	var old, keys []string
	for i := range files {
		rel := strings.Repeat("d/", i%5) + string(rune('a'+i%26)) + strings.Repeat("x", i) + ".png"
		old = append(old, whole(rel))
		keys = append(keys, staticCopyKey(rel, picture[:]))
	}
	var record strings.Builder
	writeStaticCopies(&record, append([]string(nil), keys...))
	if record.Len() > 9*files {
		t.Errorf("the record of %d files takes %d bytes", files, record.Len())
	}
	for name, text := range map[string]string{
		"new": record.String(),
		"old": oldStaticCopies + strings.Join(old, " ") + " -->\n",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "404.html"), []byte("<html></html>"+text), 0o600); err != nil {
			t.Fatal(err)
		}
		copies := SiteCopies(dir)
		if len(copies) != files {
			t.Errorf("%s record: %d files, want %d", name, len(copies), files)
		}
		for _, key := range keys {
			if !copies[key] {
				t.Fatalf("%s record: a file is missing", name)
			}
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "404.html"), []byte("<html></html>"+staticCopiesStart+" -->\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if copies := SiteCopies(dir); copies == nil || len(copies) != 0 {
		t.Errorf("a site without copied files has the record %v, want an empty one", copies)
	}
}

// An author can mark even an extensionless local reference as a source.
// Record the generated copies once, without putting filenames on every page.
func TestSiteCopiesTrackAllStaticFilesOnce(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "static"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := []string{"preview.js", "demo.css", "origin.bin", "LICENSE", "data.csv"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(root, "static", name), []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	hostedTestSite(t, out, SiteMeta{Title: "Review"}, root)
	copies := SiteCopies(out)
	if len(copies) != len(files) {
		t.Fatalf("tracked %d out of %d static files", len(copies), len(files))
	}
	for _, name := range files {
		file := filepath.Join(out, name)
		if !IsSiteCopy(copies, file, name, "") {
			t.Fatalf("lost copy of %s", name)
		}
		if err := os.WriteFile(file, []byte("edited"), 0o600); err != nil {
			t.Fatal(err)
		}
		if IsSiteCopy(copies, file, name, "") {
			t.Fatalf("claimed an edited %s", name)
		}
	}
	for _, page := range []string{"index.html", "serve/index.html", "serve/grip.html", "404.html"} {
		body := readSiteFile(t, out, page)
		if strings.Contains(body, staticCopiesStart) != (page == "404.html") {
			t.Errorf("unexpected copy record on %s", page)
		}
	}
}
