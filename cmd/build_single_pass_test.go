package cmd

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// writeImageBook writes a two-chapter book whose chapters reference a shared
// PNG in a directory above one of them.
func writeImageBook(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "part"), 0o755); err != nil {
		t.Fatal(err)
	}
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"book.yaml":      "book:\n  title: \"Pictures\"\nchapters:\n  - title: One\n    file: one.md\n  - title: Two\n    file: part/two.md\n",
		"one.md":         "# One\n\n![pic](assets/pic.png)\n",
		"part/two.md":    "# Two\n\n![pic](../assets/pic.png)\n",
		"assets/pic.png": pic.String(),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// recordingHandler counts log records by message and runs onMessage for each.
type recordingHandler struct {
	mu        sync.Mutex
	counts    map[string]int
	onMessage func(string)
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.counts[r.Message]++
	h.mu.Unlock()
	if h.onMessage != nil {
		h.onMessage(r.Message)
	}
	return nil
}
func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordingHandler) WithGroup(string) slog.Handler      { return h }

func (h *recordingHandler) count(msg string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.counts[msg]
}

// TestBuildRunsChapterPipelineOnce pins `--format pdf,html` (and "all") to a
// single pass over the chapters. A second, PDF-only pass used to run with
// image options identical to the first, doubling the chapter stage and firing
// every plugin's AfterParse hook twice.
func TestBuildRunsChapterPipelineOnce(t *testing.T) {
	dir := writeImageBook(t)
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Stop before Chromium is launched: only the chapter stage matters here.
	handler := &recordingHandler{counts: map[string]int{}, onMessage: func(msg string) {
		if msg == "Generating PDF" {
			cancel()
		}
	}}
	quiet = true
	_ = executeBuildForConfig(ctx, cfg, localTrust(), []string{"pdf", "html"}, filepath.Join(dir, "out")+string(os.PathSeparator), "", slog.New(handler))

	if got := handler.count("Processing chapter"); got != len(cfg.Chapters) {
		t.Errorf("chapters were processed %d times for %d chapters; the pipeline must run once", got, len(cfg.Chapters))
	}
}

// TestBuildEmbedsImagesOnlyInTheSingleDocument checks the image form each
// format receives from the single pipeline pass: the standalone HTML embeds
// every local image, including one above its chapter's directory, while the
// site keeps file references. The site used to receive base64 copies whenever
// html was built alongside it.
func TestBuildEmbedsImagesOnlyInTheSingleDocument(t *testing.T) {
	dir := writeImageBook(t)
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	quiet = true
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	siteDir := filepath.Join(dir, "site")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"html", "site"}, out, siteDir, logger); err != nil {
		t.Fatalf("build: %v", err)
	}

	standalone, err := os.ReadFile(filepath.Join(dir, "out", "Pictures.html"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(standalone), `src="data:image/png;base64,`); got != 2 {
		t.Errorf("standalone HTML embeds %d images, want 2", got)
	}

	for _, page := range []string{"index.html", "one.html", filepath.Join("part", "two.html")} {
		body, err := os.ReadFile(filepath.Join(siteDir, page))
		if err != nil {
			continue
		}
		if strings.Contains(string(body), "data:image/png;base64,") {
			t.Errorf("site page %s carries a base64 copy of a local image", page)
		}
	}
	pages, _ := filepath.Glob(filepath.Join(siteDir, "*.html"))
	nested, _ := filepath.Glob(filepath.Join(siteDir, "*", "*.html"))
	if len(pages)+len(nested) == 0 {
		t.Fatal("the site was not generated")
	}
}
