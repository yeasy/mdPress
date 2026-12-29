package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/yeasy/mdpress/internal/exportrecord"
)

func TestDesktopRecordExport(t *testing.T) {
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	t.Setenv("MDPRESS_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	dir := t.TempDir()
	site := filepath.Join(dir, "New Site")
	if err := os.Mkdir(site, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(site, "site.json"), `{"pages":[{"path":"index.html"},{"path":"next.html"},{"path":"../library.html"}]}`)
	for _, path := range []string{"book.pdf", "library.html", "New Site/index.html", "New Site/next.html", "New Site/other.html"} {
		writeTestFile(t, filepath.Join(dir, path), "contents")
	}
	defer rootCmd.SetIn(nil)
	for format, target := range map[string]string{"site": site, "pdf": filepath.Join(dir, "book.pdf")} {
		data, err := json.Marshal(map[string]string{"root": dir, "output": target, "format": format})
		if err != nil {
			t.Fatal(err)
		}
		rootCmd.SetIn(bytes.NewReader(data))
		rootCmd.SetArgs([]string{"desktop-record-export"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	project := exportrecord.ForProject(dir)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("contents")))
	for path, want := range map[string]bool{
		"book.pdf": true, "New Site/index.html": true, "New Site/next.html": true,
		"library.html": false, "New Site/other.html": false,
	} {
		if project.Matches(path, digest) != want {
			t.Errorf("expected exported status %v for %s", want, path)
		}
	}
}

func TestDesktopRecordNestedAndMultilingualBuilds(t *testing.T) {
	for _, tc := range []struct {
		name, formats, output string
		files                 map[string]string
		products              []string
	}{
		{"nested", "html,epub,site", "Handbook.html", map[string]string{
			"book.json":      `{"root":"docs","title":"Handbook","author":"Writer"}`,
			"docs/README.md": "# Intro\n", "docs/SUMMARY.md": "* [Intro](README.md)\n",
			"docs/static/notes.txt": "public attachment", "docs/static/data/report.pdf": "public report",
		}, []string{"Handbook.html", "Handbook.epub", "Handbook_site/index.html", "Handbook_site/robots.txt",
			"Handbook_site/notes.txt", "Handbook_site/data/report.pdf"}},
		{"languages", "site", "web", map[string]string{
			"LANGS.md":     "* [中文](zh/)\n* [English](en/)\n",
			"zh/README.md": "# 简介\n", "zh/next.md": "# 详细说明\n", "en/README.md": "# Intro\n",
		}, []string{"web/index.html", "web/zh/index.html", "web/zh/next.html", "web/en/index.html", "web/en/404.html"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreGlobalFlags(t)
			defer suppressOutput(t)()
			t.Setenv("MDPRESS_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
			t.Setenv("MDPRESS_DISABLE_CACHE", "")
			dir := t.TempDir()
			for path, source := range tc.files {
				name := filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, name, source)
			}
			rootCmd.SetArgs([]string{"build", dir, "--format", tc.formats, "--output", filepath.Join(dir, tc.output), "--quiet", "--attachments=include"})
			if err := rootCmd.Execute(); err != nil {
				t.Fatal(err)
			}
			project := exportrecord.ForProject(dir)
			for _, path := range tc.products {
				data, err := os.ReadFile(filepath.Join(dir, path))
				if err != nil || !project.Matches(path, fmt.Sprintf("%x", sha256.Sum256(data))) {
					t.Errorf("missing final output record for %q: %v", path, err)
				}
			}
		})
	}
}
