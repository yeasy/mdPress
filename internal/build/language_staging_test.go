package build

import (
	"crypto/sha256"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/i18n"
)

// A failed second language must leave every page and sibling download of
// the previous edition untouched, including the language at the site root.
func TestMultilingualSitePublishesCompleteTree(t *testing.T) {
	for _, tc := range []struct {
		name, first string
		formats     []string
	}{
		{"root language", ".", []string{"site"}},
		{"language picker", "zh", []string{"site"}},
		{"shared downloads", ".", []string{"html", "site"}},
		{"picker and downloads", "zh", []string{"site", "html"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			book := t.TempDir()
			out := filepath.Join(book, "_book")
			first := filepath.Join(tc.first, "README.md")
			writeProject(t, book, map[string]string{
				"LANGS.md":                            "* [Chinese](" + tc.first + ")\n* [English](en/)\n",
				first:                                 "# Chinese\n\nBefore.\n",
				filepath.Join(tc.first, "SUMMARY.md"): "* [Chinese](README.md)\n* [Older](old.md)\n",
				filepath.Join(tc.first, "old.md"):     "# Older\n",
				"en/README.md":                        "# English\n\nOriginal.\n",
				"en/static/notice.pdf":                "public before, private later",
			})
			langs, err := i18n.ParseLangsFile(filepath.Join(book, "LANGS.md"))
			if err != nil {
				t.Fatal(err)
			}
			build := func() (string, error) {
				t.Helper()
				var err error
				result := captureStdout(t, func() {
					err = executeMultilingualBuild(t.Context(), book, localResources(), langs, "", tc.formats, out, nil, slog.New(slog.DiscardHandler))
				})
				if strings.Contains(result, "mdpress-site-") {
					t.Fatalf("announced a staging path: %s", result)
				}
				if files, _ := filepath.Glob(filepath.Join(book, "mdpress-site-*.tmp")); len(files) != 0 {
					t.Fatalf("staging left behind: %v", files)
				}
				return result, err
			}
			snapshot := func() map[string][sha256.Size]byte {
				t.Helper()
				files := make(map[string][sha256.Size]byte)
				err := filepath.WalkDir(out, func(path string, entry fs.DirEntry, err error) error {
					if err != nil || entry.IsDir() {
						return err
					}
					data, err := os.ReadFile(path)
					files[path] = sha256.Sum256(data)
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				return files
			}
			if _, err := build(); err != nil {
				t.Fatal(err)
			}
			writeProject(t, out, map[string]string{"en/saved.pdf": "my download", "extra.keep": "user file"})
			old := snapshot()
			writeProject(t, book, map[string]string{
				first:                                 "# Chinese\n\nUpdated.\n",
				filepath.Join(tc.first, "SUMMARY.md"): "* [Chinese](README.md)\n",
				"en/README.md":                        "# English\n\n[Archive](missing-attachments-991122.pdf)\n",
			})
			if result, err := build(); err == nil || !strings.Contains(err.Error(), "missing-attachments-991122.pdf") || strings.Contains(result, "Generated") {
				t.Fatalf("reported a partial build: %s (%v)", result, err)
			}
			if !maps.Equal(old, snapshot()) {
				t.Fatal("failed second language changed the previous publication")
			}
			writeTestFile(t, filepath.Join(book, "en", "README.md"), "# English\n\n[Source](notice.pdf \"mdpress:source\")\n")
			if result, err := build(); err != nil || !strings.Contains(result, filepath.Join(out, "en", "index.html")) {
				t.Fatalf("successful rebuild: %s (%v)", result, err)
			}
			if !strings.Contains(readProjectFile(t, out, filepath.Join(tc.first, "index.html")), "Updated.") ||
				readProjectFile(t, out, "en/saved.pdf") != "my download" || readProjectFile(t, out, "extra.keep") != "user file" {
				t.Fatal("published an old page or lost an unrelated file")
			}
			for _, stale := range []string{filepath.Join(tc.first, "old.html"), "en/notice.pdf"} {
				if _, err := os.Stat(filepath.Join(out, stale)); !os.IsNotExist(err) {
					t.Errorf("kept obsolete %s: %v", stale, err)
				}
			}
		})
	}
}

func TestMultilingualSitePlansFirstLanguageOriginal(t *testing.T) {
	book := t.TempDir()
	writeProject(t, book, map[string]string{
		"LANGS.md":          "* [Chinese](.)\n* [English](en/)\n",
		"README.md":         "# Intro\n\n[Archive](_book/archive.pdf)\n",
		"SUMMARY.md":        "* [Intro](README.md)\n",
		"en/README.md":      "# English\n",
		"_book/archive.pdf": "original",
	})
	langs, err := i18n.ParseLangsFile(filepath.Join(book, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	shared := localResources()
	shared.Run.PlanOnly = true
	plan := func() error {
		return executeMultilingualBuild(t.Context(), book, shared, langs, "", []string{"site"}, "", nil, slog.New(slog.DiscardHandler))
	}
	if err := plan(); err == nil || !strings.Contains(err.Error(), "archive.pdf") {
		t.Fatalf("first language original missed: %v", err)
	}
	shared.Run.UnspecifiedOutput = true
	shared.Run.Delivery.JSON = true
	prepared := false
	shared.Run.Delivery.Prepare = func(editions []Edition) error {
		prepared = true
		for _, edition := range editions {
			if !edition.UnspecifiedOutput || edition.Language.Name == "" {
				t.Fatalf("lost pre-selection context: %+v", edition)
			}
		}
		return nil
	}
	if err := plan(); err != nil || !prepared {
		t.Fatalf("unselected directory affected desktop review: %v", err)
	}
}

func TestMultilingualReferencesOmitLegacyStaticCopies(t *testing.T) {
	book := t.TempDir()
	out := filepath.Join(book, "_book")
	writeProject(t, book, map[string]string{
		"LANGS.md":               "* [中文](zh/)\n* [English](en/)\n",
		"zh/README.md":           "# 中文\n",
		"en/README.md":           "# English\n",
		"en/static/approved.pdf": "Approved document",
	})
	langs, err := i18n.ParseLangsFile(filepath.Join(book, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	shared := localResources()
	build := func() error {
		return executeMultilingualBuild(t.Context(), book, shared, langs, "", []string{"site"}, out, nil, slog.New(slog.DiscardHandler))
	}
	if err := build(); err != nil {
		t.Fatal(err)
	}
	// Older sites recorded the PDF but neither CSV. Add the copies after
	// generation, leaving the original fingerprint lists intact.
	for _, lang := range []string{"en", "zh"} {
		writeProject(t, book, map[string]string{
			lang + "/static/budget.csv":     lang + " spreadsheet",
			"_book/" + lang + "/budget.csv": lang + " spreadsheet",
		})
	}
	english := "# English\n\n[Source](budget.csv)\n\n[Approved](approved.pdf)\n"
	omitted := []string{"zh/budget.csv", "en/budget.csv", "en/approved.pdf"}
	for _, name := range []string{"preview.js", "demo.css", "origin.bin", "LICENSE"} {
		writeProject(t, book, map[string]string{"en/static/" + name: name, "_book/en/" + name: name})
		english += "\n[Reference](" + name + " \"mdpress:source\")\n"
		omitted = append(omitted, "en/"+name)
	}
	writeProject(t, book, map[string]string{
		"zh/README.md": "# 中文\n\n[原表](budget.csv)\n",
		"en/README.md": english,
	})
	shared.Run.Delivery.Attachments = "references"
	shared.Run.Delivery.Strict = true
	original := filepath.Join(out, "en", "LICENSE")
	writeTestFile(t, original, "unrelated file")
	if err := build(); err == nil || !strings.Contains(err.Error(), "--output") || readProjectFile(t, out, "en/LICENSE") != "unrelated file" {
		t.Fatalf("did not protect an unrelated original: %v", err)
	}
	writeTestFile(t, original, "LICENSE")
	if err := build(); err != nil {
		t.Fatal(err)
	}
	for _, file := range omitted {
		if _, err := os.Stat(filepath.Join(out, file)); !os.IsNotExist(err) {
			t.Errorf("former static copy still published: %s (%v)", file, err)
		}
	}
}

func TestMultilingualMovingSiteProtectsUnverifiedDownloads(t *testing.T) {
	book := t.TempDir()
	out := filepath.Join(book, "_book")
	writeProject(t, book, map[string]string{
		"LANGS.md":     "* [中文](cn/)\n* [English](en/)\n",
		"cn/README.md": "# 中文\n",
		"en/README.md": "# English\n",
	})
	langs, err := i18n.ParseLangsFile(filepath.Join(book, "LANGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	shared := localResources()
	build := func() error {
		return executeMultilingualBuild(t.Context(), book, shared, langs, "", []string{"site"}, out, nil, slog.New(slog.DiscardHandler))
	}
	if err := build(); err != nil {
		t.Fatal(err)
	}
	// An older version could leave a CSV without a fingerprint. Renaming
	// the published language loses the path that identified the original.
	langs[0].Path = "chinese"
	shared.Run.Delivery.Strict = true
	shared.Run.Delivery.Attachments = "references"
	for _, file := range []string{"cn/budget.csv", "cn/previous.pdf", "saved.epub"} {
		writeProject(t, out, map[string]string{file: "unverified original"})
		if err := build(); err == nil || !strings.Contains(err.Error(), "--output") {
			t.Fatalf("published %s unexpectedly: %v", file, err)
		}
		if readProjectFile(t, out, file) != "unverified original" {
			t.Fatalf("altered %s before refusing publication", file)
		}
		if _, err := os.Stat(filepath.Join(out, "chinese")); !os.IsNotExist(err) {
			t.Fatalf("installed a partial language after refusing %s", file)
		}
		if err := os.Remove(filepath.Join(out, file)); err != nil {
			t.Fatal(err)
		}
	}
}
