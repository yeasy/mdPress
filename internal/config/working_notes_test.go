package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkingNotesCannotBecomeBookMetadataOrAppendices(t *testing.T) {
	const note = "---\ngenerated_by: mdpress-assistant\n---\n"
	for _, tc := range []struct{ name, manifest, content string }{
		{"summary", "", ""},
		{"gitbook", ".gitbook.yaml", "root: .\n"},
		{"json", "book.json", "{}"},
		{"yaml", "book.yaml", "book:\n  title: Public\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{
				"chapter.md":  "# Chapter\n",
				"SUMMARY.md":  "* [Chapter](chapter.md)\n",
				"README.md":   note + "# Private title\nAuthor: Private Writer\n**v9.8.7**\n",
				"GLOSSARY.md": note + "## Secret\nA private definition.\n",
				"LANGS.md":    note + "* [Private](other/)\n",
			}
			if tc.manifest != "" {
				files[tc.manifest] = tc.content
			}
			writeFiles(t, dir, files)
			cfg, err := Discover(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(cfg.Chapters) != 1 || cfg.Chapters[0].File != "chapter.md" || cfg.ReadmeFile != "" ||
				cfg.Book.Title == "Private title" || cfg.Book.Author == "Private Writer" || cfg.Book.Version == "9.8.7" ||
				cfg.GlossaryFile != "" || cfg.LangsFile != "" {
				t.Fatalf("working notes entered book: %+v, %+v, %q, %q, %q", cfg.Book, cfg.Chapters, cfg.ReadmeFile, cfg.GlossaryFile, cfg.LangsFile)
			}
		})
	}
}

func TestWorkingNotesNeverControlAutomaticNavigation(t *testing.T) {
	dir := t.TempDir()
	const note = "---\nsource: ai-answer\n---\n"
	writeFiles(t, dir, map[string]string{
		"README.md":      "# Published\n",
		"extra/other.md": "# Other\n",
		"SUMMARY.md":     note + "# Hidden title\n* [Hidden](GLOSSARY.md)\n",
		"LANGS.md":       note + "* [Primary](.)\n* [Extra](extra/)\n",
		"GLOSSARY.md":    note + "# Glossary\n",
	})
	cfg, err := Discover(t.Context(), dir)
	if err != nil || len(cfg.Chapters) != 2 || cfg.Chapters[1].File != "extra/other.md" ||
		cfg.SummaryFile != "" || cfg.GlossaryFile != "" || cfg.LangsFile != "" {
		t.Fatalf("generated navigation changed the book: %+v, %v", cfg, err)
	}
	if meta := ExtractReadmeMetadata(t.Context(), filepath.Join(dir, "README.md")); meta.Title != "Published" {
		t.Fatalf("working summary overrode the title: %+v", meta)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, _, err := LoadShareOutline(root); err == nil {
		t.Error("share picked up an automatic working summary")
	}
	writeFiles(t, dir, map[string]string{
		"book.json": `{"structure":{"summary":"SUMMARY.md","glossary":"GLOSSARY.md","languages":"LANGS.md"}}`,
	})
	cfg, err = Discover(t.Context(), dir)
	if err != nil || len(cfg.Chapters) != 1 || cfg.Chapters[0].File != "GLOSSARY.md" ||
		cfg.SummaryFile == "" || cfg.GlossaryFile == "" || cfg.LangsFile == "" {
		t.Fatalf("explicit selections were lost: %+v, %v", cfg, err)
	}
	if _, chapters, err := LoadShareOutline(root); err != nil || len(chapters) != 1 || chapters[0].File != "GLOSSARY.md" {
		t.Fatalf("share lost explicit selection: %+v, %v", chapters, err)
	}
}
