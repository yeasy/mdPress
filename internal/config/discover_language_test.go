package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A book with a SUMMARY.md and no README is labeled in the language of its
// chapters. A language the project declares, or its README shows, comes first.
func TestDiscoverSummaryLanguageFromChapters(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		files      map[string]string
	}{
		{"chinese chapters", "zh-CN", map[string]string{"a.md": "# 智能的半衰期\n\n模型的能力会随时间衰减。\n"}},
		{"english chapters", "en-US", map[string]string{"a.md": "# Half-life\n\nModels fade over time.\n"}},
		{"readme first", "en-US", map[string]string{"a.md": "# 智能的半衰期\n", "README.md": "# My articles\n\nCollected writing.\n"}},
		{"declared", "ja-JP", map[string]string{"a.md": "# 智能的半衰期\n", "book.json": `{"language":"ja"}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.files["SUMMARY.md"] = "# 目录\n\n- [30_智能的半衰期](a.md)\n"
			for name, body := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := Discover(context.Background(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Book.Language != tc.want {
				t.Errorf("language = %q, want %q", cfg.Book.Language, tc.want)
			}
			// The title keeps the author's spelling: edits are matched on it.
			if cfg.Chapters[0].Title != "30_智能的半衰期" {
				t.Errorf("title = %q", cfg.Chapters[0].Title)
			}
		})
	}
}
