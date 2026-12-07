package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// yamlWithAnchors exercises the YAML features a node walk has to resolve
// itself (a decode into map[string]any did it implicitly): anchors, aliases
// and merge keys, where explicit keys win over merged ones.
const yamlWithAnchors = `base: &base
  theme: minimal
  page_size: A5
book:
  title: Anchored
style:
  <<: *base
  page_size: A4
  margn: 1
output: &out
  filename: out.pdf
chapters:
  - title: One
    file: one.md
    sectons: []
`

// TestSetKeysAndUnknownKeysFollowAliases pins that key presence and unknown
// key detection see through anchors, aliases and merge keys.
func TestSetKeysAndUnknownKeysFollowAliases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.yaml")
	if err := os.WriteFile(path, []byte(yamlWithAnchors), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "one.md"), []byte("# One\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Style.Theme != "minimal" || cfg.Style.PageSize != "A4" {
		t.Errorf("style = %+v, want merged theme and explicit page size", cfg.Style)
	}
	for _, key := range []string{"style.theme", "style.page_size", "output.filename", "book.title"} {
		if !cfg.IsSet(key) {
			t.Errorf("IsSet(%q) = false", key)
		}
	}
	if cfg.IsSet("style.margin") {
		t.Error("IsSet(style.margin) = true for a misspelled key")
	}

	var paths []string
	for _, u := range FindUnknownKeys([]byte(yamlWithAnchors)) {
		paths = append(paths, u.Path)
	}
	got := strings.Join(paths, ",")
	for _, want := range []string{"base", "style.margn", "chapters.sectons"} {
		if !strings.Contains(got, want) {
			t.Errorf("unknown keys = %s, missing %s", got, want)
		}
	}
	if strings.Contains(got, "style.theme") || strings.Contains(got, "style.page_size") {
		t.Errorf("merged keys reported as unknown: %s", got)
	}
}

// TestParseConfigDocumentOnce pins that Load's three consumers — the struct
// decode, key-presence tracking and unknown-key detection — read one parsed
// document rather than re-parsing the bytes.
func TestParseConfigDocumentOnce(t *testing.T) {
	cfg, unknown, err := decodeConfig([]byte(yamlWithAnchors))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Book.Title != "Anchored" || !cfg.IsSet("style.theme") || len(unknown) == 0 {
		t.Errorf("decodeConfig = %+v, unknown %v", cfg.Book, unknown)
	}
	if _, _, err := decodeConfig([]byte("book: [unclosed")); err == nil {
		t.Error("expected a syntax error")
	}
	empty, unknown, err := decodeConfig(nil)
	if err != nil || len(unknown) != 0 || empty.Book.Title != DefaultBookTitle {
		t.Errorf("empty document: %+v, %v, %v", empty.Book, unknown, err)
	}
}

// BenchmarkDecodeConfig measures parsing a typical book.yaml.
func BenchmarkDecodeConfig(b *testing.B) {
	data := []byte(yamlWithAnchors)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, _, err := decodeConfig(data); err != nil {
			b.Fatal(err)
		}
	}
}

// TestLoadRejectsCyclicAliases pins that an alias pointing back into its own
// anchor fails fast instead of recursing forever (it used to hang Load, or
// overflow the stack through ChapterDef's decoder).
func TestLoadRejectsCyclicAliases(t *testing.T) {
	cases := map[string]string{
		"unknown key":   "book:\n  title: x\nchapters:\n  - one.md\nextra: &a\n  b: *a\n",
		"chapter list":  "book:\n  title: x\nchapters: &c\n  - title: a\n    file: one.md\n    sections: *c\n",
		"self merge":    "book:\n  title: x\nchapters:\n  - one.md\nextra: &a\n  <<: *a\n  k: 1\n",
		"nested anchor": "book:\n  title: x\nchapters:\n  - one.md\nextra: &a\n  b:\n    - c: [*a]\n",
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "book.yaml")
			if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "one.md"), []byte("# One\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := Load(path)
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "refers to itself") {
					t.Fatalf("Load() error = %v, want an alias cycle error", err)
				}
			case <-time.After(time.Second):
				t.Fatal("Load() did not return within a second on a cyclic alias")
			}
		})
	}
}

// TestLoadAllowsSharedAnchors pins that reusing an anchor (no cycle) still loads.
func TestLoadAllowsSharedAnchors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.yaml")
	doc := "book:\n  title: x\nchapters:\n  - one.md\nextra: &a {k: 1}\nmore: {x: *a, y: *a}\n"
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "one.md"), []byte("# One\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
}
