package kb

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/pdfimport/testpdf"
)

func newLibrary(t *testing.T) string {
	t.Helper()
	t.Setenv("MDPRESS_CACHE_DIR", filepath.Join(t.TempDir(), "private cache #1"))
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	return t.TempDir()
}

func saveSource(t *testing.T, dir, rel string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, rel), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLocalPassages(t *testing.T) {
	folder := newLibrary(t)
	ctx := context.Background()
	saveSource(t, folder, "notes.md", []byte("# Introduction\nWeather in December.\n# 贺兰山\n今天的天气很好。"))
	saveSource(t, folder, "research.pdf", testpdf.Document("BT /F1 12 Tf 72 700 Td (Cover) Tj ET", "BT /F1 12 Tf 72 700 Td (Weather research) Tj ET"))
	saveSource(t, folder, "bad.pdf", []byte("bad data"))
	saveSource(t, folder, "other.md", []byte("another original"))
	build := func() *IndexReport {
		t.Helper()
		report, err := Index(ctx, folder, nil)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	search := func(q string) []SearchResult {
		t.Helper()
		hits, err := Search(folder, q, SearchOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	r := build()
	if r.Documents != 3 || r.Passages != 5 || r.Skipped != 1 || r.Updated != 3 {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(folder, ".mdpress")); !os.IsNotExist(err) {
		t.Fatal("indexing wrote to source folder")
	}
	if hits := search("天气"); len(hits) != 1 || hits[0].Heading != "贺兰山" {
		t.Fatalf("%+v", hits)
	}
	if hits := search("weather"); len(hits) != 2 {
		t.Fatalf("%+v", hits)
	}
	if hits := search("research"); len(hits) == 0 || hits[0].Artifact != "research.pdf" {
		t.Fatalf("%+v", hits)
	}
	if hits := search("weather research"); len(hits) == 0 || hits[0].Page != 2 {
		t.Fatalf("%+v", hits)
	}
	if r = build(); r.Reused != 3 || r.Updated != 0 {
		t.Fatalf("%+v", r)
	}
	if err := os.Remove(filepath.Join(folder, "other.md")); err != nil {
		t.Fatal(err)
	}
	saveSource(t, folder, ".mdpressignore", []byte("*.pdf\n"))
	if hits := search("Weather"); len(hits) != 1 || hits[0].Kind != "passage" {
		t.Fatalf("%+v", hits)
	}
	saveSource(t, folder, "notes.md", []byte("Tomorrow will be sunny"))
	if hits := search("Weather"); len(hits) != 0 {
		t.Fatalf("outdated: %+v", hits)
	}
	if r = build(); r.Removed != 2 || r.Documents != 1 || r.Updated != 1 || r.Skipped != 0 {
		t.Fatalf("%+v", r)
	}
	if hits := search("sunny"); len(hits) != 1 {
		t.Fatalf("%+v", hits)
	}
	s, err := GetStatus(folder)
	if err != nil || s.Documents != 1 || s.Passages != 1 || s.SourceCards != 0 {
		t.Fatalf("%+v %v", s, err)
	}
	list, err := ListSources(folder, SourceFilter{Type: "md"})
	if err != nil || len(list) != 1 || list[0].Artifact != "notes.md" {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestLocalIndexCancellationAndSharedCards(t *testing.T) {
	folder := setupTestKB(t)
	t.Setenv("MDPRESS_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	ctx := context.Background()
	saveSource(t, folder, "a.txt", []byte(strings.Repeat("Local passage ", 135)+"weatherproof"))
	r, err := Index(ctx, folder, nil)
	if err != nil || r.Documents < 1 {
		t.Fatalf("%+v %v", r, err)
	}
	hits, err := Search(folder, "weatherproof", SearchOptions{Full: true})
	if err != nil || len(hits) != 1 || !strings.Contains(hits[0].Snippet, "weatherproof") {
		t.Fatalf("%+v %v", hits, err)
	}
	saveSource(t, folder, "z.html", []byte("new"))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, err = Index(ctx, folder, func(context.Context, string, []byte) (string, error) { cancel(); return "new", nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("index should cancel: %v", err)
	}
	status, err := GetStatus(folder)
	if err != nil || status.Documents != r.Documents || status.SourceCards != 2 || status.Concepts != 1 {
		t.Fatalf("%+v %v", status, err)
	}
	hits, err = Search(folder, "Transformer", SearchOptions{})
	if err != nil || len(hits) == 0 {
		t.Fatalf("lost existing cards: %+v %v", hits, err)
	}
}

func TestLocalIndexCacheOptOut(t *testing.T) {
	folder := newLibrary(t)
	saveSource(t, folder, "notes.txt", []byte("Research"))
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	if _, err := Index(t.Context(), folder, nil); err == nil {
		t.Fatal("indexed with cache disabled")
	}
	if _, err := os.Stat(os.Getenv("MDPRESS_CACHE_DIR")); !os.IsNotExist(err) {
		t.Fatalf("unexpected cache creation: %v", err)
	}
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	if _, err := Search(folder, "Research", SearchOptions{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unindexed: %v", err)
	}
	if _, err := os.Stat(os.Getenv("MDPRESS_CACHE_DIR")); !os.IsNotExist(err) {
		t.Fatalf("search created cache: %v", err)
	}
}
