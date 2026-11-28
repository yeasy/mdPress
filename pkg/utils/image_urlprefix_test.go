package utils

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// LocalURLPrefix rewrites local images to root-relative URLs on the PDF
// generator's server instead of base64-inlining them.
func TestProcessImagesLocalURLPrefix(t *testing.T) {
	root := t.TempDir()
	chapterDir := filepath.Join(root, "part1")
	assets := filepath.Join(root, "assets")
	for _, d := range []string{chapterDir, assets} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(assets, "pic one.png"), []byte("\x89PNG\r\n\x1a\nx"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assets, "zh.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>中文</text></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}

	in := `<img src="../assets/pic%20one.png" alt="a"><img src="../assets/zh.svg">`
	out, err := ProcessImagesWithOptions(in, chapterDir, ImageProcessingOptions{
		LocalURLPrefix:  "/__mdpress_assets/",
		ContainmentRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `<img src="/__mdpress_assets/assets/pic%20one.png" alt="a">`) {
		t.Errorf("local image not rewritten to the asset URL: %s", out)
	}
	if strings.Contains(out, "base64") {
		t.Errorf("image should not be inlined: %s", out)
	}
	if !strings.Contains(out, "<svg") || !strings.Contains(out, "中文") {
		t.Errorf("CJK SVG should still be inlined for the PDF's fonts: %s", out)
	}

	// Embedding takes precedence when both are requested.
	out, err = ProcessImagesWithOptions(`<img src="../assets/pic%20one.png">`, chapterDir, ImageProcessingOptions{
		LocalURLPrefix:     "/__mdpress_assets/",
		EmbedLocalAsBase64: true,
		ContainmentRoot:    root,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "data:image/png;base64,") {
		t.Errorf("EmbedLocalAsBase64 should win: %s", out)
	}

	// Without a containment root, paths are relative to the chapter.
	if err := os.WriteFile(filepath.Join(chapterDir, "local.png"), []byte("\x89PNG\r\n\x1a\nx"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = ProcessImagesWithOptions(`<img src="local.png">`, chapterDir, ImageProcessingOptions{LocalURLPrefix: "/p/"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `src="/p/local.png"`) {
		t.Errorf("expected chapter-relative asset URL: %s", out)
	}
}

// QuietUnresolved silences only the missing-image warning: a second pass over
// HTML an earlier pass already checked must not report each broken image
// again, but a new problem (an image that exists and cannot be embedded) is
// still reported.
func TestProcessImagesQuietUnresolved(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "empty.png"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	in := `<img src="missing.png"><img src="empty.png">`
	for _, quiet := range []bool{false, true} {
		var logs strings.Builder
		logger := slog.New(slog.NewTextHandler(&logs, nil))
		if _, err := ProcessImagesWithOptions(in, dir, ImageProcessingOptions{
			EmbedLocalAsBase64: true,
			Logger:             logger,
			QuietUnresolved:    quiet,
		}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(logs.String(), "missing.png"); got == quiet {
			t.Errorf("QuietUnresolved=%v: missing-image warning logged = %v\n%s", quiet, got, logs.String())
		}
		if !strings.Contains(logs.String(), "empty.png") {
			t.Errorf("QuietUnresolved=%v: the embed failure must still be reported\n%s", quiet, logs.String())
		}
	}
}
