package kb

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/exportrecord"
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

func TestIndexRecognizesOnlyRecordedOutputsWithUnchangedBytes(t *testing.T) {
	folder := newLibrary(t)
	read := func(_ context.Context, _ string, data []byte) (string, error) { return string(data), nil }
	refresh := func(n int) {
		t.Helper()
		r, err := Index(context.Background(), folder, read)
		if err != nil || r.Documents != n || r.Skipped != 0 {
			t.Fatalf("expected %d sources, got %+v, %v", n, r, err)
		}
	}
	for _, rel := range []string{"draft.md", "own report.html", "my-paper.epub", "book.html"} {
		saveSource(t, folder, rel, []byte("Matched words"))
	}
	refresh(4)
	// The PDF should be recognized before attempting text extraction.
	saveSource(t, folder, "book.pdf", testpdf.Document("BT /F1 12 Tf 72 700 Td (Matched words) Tj ET"))
	exportrecord.Remember(folder, map[string]string{
		"html": filepath.Join(folder, "own report.html"),
		"epub": filepath.Join(folder, "my-paper.epub"),
		"pdf":  filepath.Join(folder, "book.pdf"),
	})
	refresh(2)
	if hits, err := Search(folder, "matched", SearchOptions{}); err != nil || len(hits) != 2 {
		t.Fatalf("manuscript and independent same-content HTML must remain: %+v, %v", hits, err)
	}
	saveSource(t, folder, "own report.html", []byte("Updated words"))
	refresh(3)
	if hits, err := Search(folder, "updated", SearchOptions{}); err != nil || len(hits) != 1 || hits[0].Artifact != "own report.html" {
		t.Fatalf("replacement document must become searchable: %+v, %v", hits, err)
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

func TestSearchRejectsReplacementWithPreservedSizeAndTime(t *testing.T) {
	folder := newLibrary(t)
	const file = "原稿 1.md"
	saveSource(t, folder, file, []byte("# Old\n\noldpassage\n"))
	saveSource(t, folder, "other.md", []byte("# Other\n\noldpassage still belongs here.\n"))
	if _, err := Index(t.Context(), folder, nil); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(folder, file)
	before, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	// Folder sync and restoring a revision can preserve both metadata fields.
	saveSource(t, folder, file, []byte("# New\n\nnewpassage\n"))
	if err := os.Chtimes(name, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(name)
	if err != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("failed to reproduce unchanged metadata: %v, %v, %v", before, after, err)
	}
	for _, opts := range []SearchOptions{{}, {LocalOnly: true, Limit: 1}, {Full: true}} {
		if hits, err := Search(folder, "oldpassage", opts); err != nil || len(hits) != 1 || hits[0].Artifact != "other.md" {
			t.Fatalf("stale passage returned or current source missed: %+v, %v", hits, err)
		}
	}
	if updated, err := Index(t.Context(), folder, nil); err != nil || updated.Updated != 1 || updated.Reused != 1 {
		t.Fatalf("refresh: %+v, %v", updated, err)
	}
	if hits, err := Search(folder, "newpassage", SearchOptions{}); err != nil || len(hits) != 1 || hits[0].Location() != file+" › New" {
		t.Fatalf("new passage at wrong location: %+v, %v", hits, err)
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

func TestLocalPassageBoundariesAndFencedHeadings(t *testing.T) {
	folder := newLibrary(t)
	for i, name := range []string{"before.md", "at.md", "after.md"} {
		saveSource(t, folder, name, []byte(strings.Repeat("文", 798+i)+"松鼠跑进了树林"))
	}
	saveSource(t, folder, "commands.md", []byte("# 示例命令\n\n~~~sh\n# samplecomment\n~~~\n\n````sh\n# anothercomment\n```\n# stillcode\n````\n\ndockerfile 配置。\n\n## 下一节\n\nterminal."))
	for i := 0; i < 2; i++ {
		report, err := Index(t.Context(), folder, nil)
		if err != nil || report.Documents != 4 || (i == 1 && report.Reused != 4) {
			t.Fatalf("build %d: %+v, %v", i, report, err)
		}
		hits, err := Search(folder, "松鼠", SearchOptions{})
		if err != nil || len(hits) != 3 {
			t.Fatalf("boundary hit missing or duplicated: %+v, %v", hits, err)
		}
		seen := map[string]bool{}
		for _, hit := range hits {
			if seen[hit.Artifact] || !strings.Contains(hit.Snippet, "松鼠") {
				t.Errorf("bad boundary result: %+v", hit)
			}
			seen[hit.Artifact] = true
		}
		for term, heading := range map[string]string{"samplecomment": "示例命令", "stillcode": "示例命令", "dockerfile": "示例命令", "terminal": "下一节"} {
			found, err := Search(folder, term, SearchOptions{})
			if err != nil || len(found) != 1 || found[0].Heading != heading {
				t.Fatalf("%s: %+v, %v", term, found, err)
			}
		}
	}
}

func TestLocalIndexKeepsCompleteWordsAcrossPassages(t *testing.T) {
	folder := newLibrary(t)
	for i, name := range []string{"a.md", "b.md", "c.md", "d.md", "e.md"} {
		saveSource(t, folder, name, []byte(strings.Repeat("文", 796+i)+"dockerfile\n\n"+strings.Repeat("文", 796+i)+"abc1234567"))
	}
	if _, err := Index(t.Context(), folder, nil); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"dockerfile", "abc1234567"} {
		if hits, err := Search(folder, word, SearchOptions{}); err != nil || len(hits) != 5 {
			t.Fatalf("%s split across passages: %+v, %v", word, hits, err)
		}
	}
}

func TestPassageHeadingsAfterInlineAndIndentedCode(t *testing.T) {
	const src = "# First\n\n```color```\n\n## Second\n\n- code\n\n    ```sh\n    # comment\n    ```\n\n#hashtag\n\nWindows"
	var last string
	if err := eachPassage(src, func(heading, text string) error {
		last = heading
		return nil
	}); err != nil || last != "Second" {
		t.Fatalf("expected Second, got %q (%v)", last, err)
	}
}
