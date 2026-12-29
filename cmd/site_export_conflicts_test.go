package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSitePreservesDownloadsFromEarlierEditions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		changes  map[string]string
		conflict bool
	}{
		{"chapter", map[string]string{"en/English.md": "# New chapter\n", "en/SUMMARY.md": "* [English](README.md)\n* [New](English.md)\n"}, true},
		{"static", map[string]string{"en/static/English.epub": "different"}, true},
		{"parent static", map[string]string{"static/en/English.epub": "different"}, true},
		{"other static", map[string]string{"static/en/extra.txt": "more"}, false},
		{"moved", map[string]string{"book.yaml": "book:\n  title: Chinese\noutput:\n  language_paths:\n    en: other/\n"}, false},
		{"removed", map[string]string{"LANGS.md": "* [Chinese](.)\n* [French](fr/)\n", "fr/README.md": "# French\n"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			book := t.TempDir()
			out := filepath.Join(book, "_book")
			writeProject(t, book, map[string]string{
				"LANGS.md":      "* [Chinese](.)\n* [English](en/)\n",
				"README.md":     "# Chinese\n",
				"SUMMARY.md":    "* [Chinese](README.md)\n",
				"en/README.md":  "# English\n",
				"en/book.yaml":  "book:\n  title: English\noutput:\n  cover: false\n",
				"en/SUMMARY.md": "* [English](README.md)\n",
			})
			build := func(dir, formats, target string) error {
				rootCmd.SetArgs([]string{"build", dir, "-f", formats, "-o", target + string(os.PathSeparator)})
				return rootCmd.Execute()
			}
			if err := build(book, "site", out); err != nil {
				t.Fatal(err)
			}
			en := filepath.Join(out, "en")
			if err := build(filepath.Join(book, "en"), "html,epub", en); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{}
			for _, name := range []string{"English.html", "English.epub"} {
				files[name] = fileText(t, en, name)
			}
			writeProject(t, book, tc.changes)
			err := build(book, "site", out)
			if tc.conflict {
				if err == nil || !strings.Contains(err.Error(), "--output") {
					t.Errorf("expected output conflict, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if extra, ok := tc.changes["static/en/extra.txt"]; ok {
				if got := fileText(t, en, "extra.txt"); got != extra {
					t.Errorf("root static file in the English site = %q, want %q", got, extra)
				}
				if err := build(book, "site", out); err != nil {
					t.Fatalf("republish root static file: %v", err)
				}
			}
			for name, want := range files {
				if got := fileText(t, en, name); got != want {
					t.Errorf("changed %s", name)
				}
			}
		})
	}
}

// A root edition can supply a file inside a translation's folder. Its
// fingerprint belongs to the root's 404 page, not the translation's.
func TestSiteUpdatesNestedStaticDownload(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	out := filepath.Join(book, "_book")
	writeProject(t, book, map[string]string{
		"LANGS.md":      "* [Chinese](.)\n* [English](en/)\n",
		"README.md":     "# Chinese\n",
		"SUMMARY.md":    "* [Chinese](README.md)\n",
		"en/README.md":  "# English\n",
		"en/SUMMARY.md": "* [English](README.md)\n",
	})
	for _, text := range []string{"old", "updated"} {
		writeProject(t, book, map[string]string{"static/en/handout.pdf": text})
		rootCmd.SetArgs([]string{"build", book, "-f", "site,html", "-o", out + string(os.PathSeparator)})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if got := fileText(t, out, "en/handout.pdf"); got != text {
			t.Errorf("download is %q, want %q", got, text)
		}
	}
}

func TestSiteUpgradesUnrecordedStaticDownload(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	book := t.TempDir()
	out := filepath.Join(book, "_book")
	writeProject(t, book, map[string]string{"README.md": "# Book\n", "static/handout.pdf": "original"})
	build := func() error {
		rootCmd.SetArgs([]string{"build", book, "-f", "site", "-o", out})
		return rootCmd.Execute()
	}
	if err := build(); err != nil {
		t.Fatal(err)
	}
	before, _, ok := strings.Cut(fileText(t, out, "404.html"), "<!-- mdpress:copies ")
	if !ok {
		t.Fatal("missing fingerprint list")
	}
	writeTestFile(t, filepath.Join(out, "404.html"), before+"<!-- mdpress:copies  -->\n")
	if err := build(); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(book, "static", "handout.pdf"), "updated")
	if err := build(); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, out, "handout.pdf"); got != "updated" {
		t.Fatalf("unexpected static file %q", got)
	}
}
