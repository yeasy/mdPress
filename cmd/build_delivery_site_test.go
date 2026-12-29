package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/server"
)

func TestDeliverySiteOnlyReissue(t *testing.T) {
	for _, tc := range []struct {
		name, first string
		extra, keep bool
	}{
		{"previous mixed export", "html,site", false, true},
		{"added book", "site", true, true},
		{"dedicated site", "site", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, out := t.TempDir(), t.TempDir()
			writeProject(t, dir, map[string]string{
				"guide.md":         "# Guide\n\n[Paper](/paper.pdf) [Data](/data.csv)\n",
				"static/paper.pdf": "paper",
				"static/data.csv":  "data",
			})
			if _, err := runDelivery(t, dir, "--output", out, "--format="+tc.first, "--strict"); err != nil {
				t.Fatal(err)
			}
			if tc.extra {
				writeTestFile(t, filepath.Join(out, "archive.epub"), "other book")
			}
			args := []string{dir, "--format=site", "--output", out}
			hasIssue := func(plan deliveryManifest, severity string) bool {
				return slices.ContainsFunc(plan.Issues, func(i server.PublishIssue) bool {
					return i.Kind == "shared-output" && i.Severity == severity && strings.Contains(i.Message, "empty --output")
				})
			}
			if plan := planDelivery(t, args...); hasIssue(plan, "warning") != tc.keep {
				t.Fatalf("wrong overlay prediction: %+v", plan.Issues)
			}
			if tc.keep {
				for _, flag := range []string{"--file=guide.md", "--chapter=guide.md"} {
					if plan := planDelivery(t, append(args, flag)...); !hasIssue(plan, "error") {
						t.Fatalf("selected export may retain older chapters: %+v", plan.Issues)
					}
					if _, err := runDelivery(t, append(args, flag)...); err == nil || !strings.Contains(err.Error(), "empty --output") {
						t.Fatalf("allowed selected export to keep other files with %s: %v", flag, err)
					}
				}
			}
			args = append(args, "--attachments=references")
			plan := planDelivery(t, args...)
			if hasIssue(plan, "error") != tc.keep {
				t.Fatalf("wrong references-only review: %+v", plan.Issues)
			}
			before := readProjectFile(t, out, "index.html")
			for _, extra := range [][]string{{"--strict", "--plan", "--json"}, {"--strict", "--expect-digest=" + plan.Digest}, {}} {
				_, err := runDelivery(t, append(args, extra...)...)
				if (err != nil) != tc.keep || err != nil && !strings.Contains(err.Error(), "empty --output") {
					t.Fatalf("wrong reissue decision (%v): %v", extra, err)
				}
			}
			for name, want := range map[string]string{"paper.pdf": "paper", "data.csv": "data"} {
				body, err := os.ReadFile(filepath.Join(out, name))
				if tc.keep && (err != nil || string(body) != want) || !tc.keep && !os.IsNotExist(err) {
					t.Fatalf("unexpected old download %q: %q %v", name, body, err)
				}
			}
			if tc.keep && readProjectFile(t, out, "index.html") != before {
				t.Fatal("changed a previous site after refusing a reissue")
			}
			if tc.extra && readProjectFile(t, out, "archive.epub") != "other book" {
				t.Fatal("changed a user's export")
			}
		})
	}
}

func TestDeliverySiteProtectsUnrecordedSources(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "guide.md"), "# Guide\n")
	for _, name := range []string{
		"mkdocs.yaml", ".gitbook.yaml", ".gitbook.yml", "report-final.docx", "roster.csv", "nested/plan.xlsx",
		"assets/downloads/0000000000000000/data.csv", "assets/old-archive.pdf", "assets/evidence/manual.epub",
		"contracts/form.pdf", "archive/evidence.epub", "external.csv",
		"assets/manual.dat", "assets/mine.html", "assets/downloads/mine.js", "assets/LICENSE",
		"assets/local-changes.css", "assets/mdpress-0000000000000000.css",
	} {
		t.Run(name, func(t *testing.T) {
			out := t.TempDir()
			args := []string{dir, "--output", out, "--format=site"}
			if name != "external.csv" {
				if _, err := runDelivery(t, args...); err != nil {
					t.Fatal(err)
				}
			}
			writeProject(t, out, map[string]string{name: "only copy"})
			for _, flags := range [][]string{{"--plan", "--json"}, {"--strict", "--plan"}, {"--strict"}, {"--chapter=guide.md"}, {"--file=guide.md"}} {
				if _, err := runDelivery(t, append(args, flags...)...); err == nil || !strings.Contains(err.Error(), "--output") {
					t.Fatalf("would overwrite %s with %v: %v", name, flags, err)
				}
				if got := readProjectFile(t, out, name); got != "only copy" {
					t.Fatalf("changed original: %q", got)
				}
			}
		})
	}
}

func TestDeliverySiteReviewBeforeDestination(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{"guide.md": "# Guide\n", "_book/leftover.bin": "unrelated"})
	preview := planDelivery(t, dir, "--desktop-safe", "--format=site", "--strict", "--author=Editor")
	if len(preview.Issues) != 0 {
		t.Fatalf("reviewed a destination that has not been chosen: %+v", preview.Issues)
	}
	for _, flags := range [][]string{{"--plan", "--json", "--strict"}, {"--plan"}, {}} {
		if _, err := runDelivery(t, append([]string{dir, "--format=site"}, flags...)...); err == nil || !strings.Contains(err.Error(), "empty --output") {
			t.Fatalf("did not refuse an unrelated directory with %v: %v", flags, err)
		}
	}
}

func TestDeliverySiteRecognizesItsNestedCopies(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	writeProject(t, dir, map[string]string{
		"guide.md":                      "# Guide\n\n[Paper](paper.pdf) [Data](data.csv)\n",
		"paper.pdf":                     "paper",
		"data.csv":                      "data",
		"static/assets/extra/notes.pdf": "notes",
		"static/assets/manual.dat":      "custom asset",
		"static/assets/mine.html":       "custom page",
		"static/contracts/manual.epub":  "manual",
		"static/forms/plan.docx":        "form",
	})
	args := []string{dir, "--format=site", "--strict", "--output", out}
	if _, err := runDelivery(t, args...); err != nil {
		t.Fatal(err)
	}
	downloads, err := filepath.Glob(filepath.Join(out, "assets", "downloads", "*", "*"))
	if err != nil || len(downloads) != 2 {
		t.Fatalf("missing downloads: %v, %v", downloads, err)
	}
	published := append(slices.Clone(downloads), filepath.Join(out, "assets", "extra", "notes.pdf"),
		filepath.Join(out, "contracts", "manual.epub"), filepath.Join(out, "forms", "plan.docx"))
	for _, file := range published {
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"manual.dat", "mine.html"} {
		if err := os.Remove(filepath.Join(dir, "static", "assets", file)); err != nil {
			t.Fatal(err)
		}
		published = append(published, filepath.Join(out, "assets", file))
	}
	if _, err := runDelivery(t, append(args, "--attachments=references")...); err != nil {
		t.Fatalf("cannot prune generated downloads: %v", err)
	}
	for _, file := range published {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("generated download survived: %s %v", file, err)
		}
	}
}

func TestDeliverySiteProtectsNestedLanguageDocuments(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"LANGS.md":     "* [Chinese](./)\n* [English](en/)\n",
		"README.md":    "# 中文\n",
		"en/README.md": "# English\n",
	})
	for _, name := range []string{"assets/manual.pdf", "en/assets/evidence/manual.epub", "assets/manual.dat", "en/assets/mine.html", "en/assets/local-changes.css"} {
		out := t.TempDir()
		args := []string{dir, "--format=site", "--output", out}
		if _, err := runDelivery(t, args...); err != nil {
			t.Fatal(err)
		}
		writeProject(t, out, map[string]string{name: "only copy"})
		for _, flags := range [][]string{{"--plan", "--json"}, {"--strict"}, {}} {
			if _, err := runDelivery(t, append(args, flags...)...); err == nil || !strings.Contains(err.Error(), "--output") {
				t.Fatalf("would overwrite %s with %v: %v", name, flags, err)
			}
			if got := readProjectFile(t, out, name); got != "only copy" {
				t.Fatalf("changed original: %q", got)
			}
		}
	}
}

func TestDeliverySiteSelectedLanguage(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	writeProject(t, dir, map[string]string{
		"LANGS.md":           "* [Primary](./)\n* [Secondary](en/)\n",
		"book.yaml":          "book: {title: Manual, author: Editor, language: en}\nchapters: [README.md]\n",
		"README.md":          "# Manual\n",
		"static/data.csv":    "data",
		"en/book.yaml":       "book: {title: Manual, author: Editor, language: en}\nchapters: [README.md]\n",
		"en/README.md":       "# Manual\n",
		"en/static/data.csv": "data",
	})
	args := []string{dir, "--format=site", "--output", out}
	first := planDelivery(t, append(args, "--language=.")...)
	second := planDelivery(t, append(args, "--language=en")...)
	if first.Digest == second.Digest || len(second.Attachments) != 1 || !second.Attachments[0].Included {
		t.Fatalf("language selection should identify the edition and retain its own static files: %+v", second)
	}
	if _, err := runDelivery(t, append(args, "--language=en", "--expect-digest="+first.Digest)...); err == nil || !strings.Contains(err.Error(), "since review") {
		t.Fatalf("switched languages after review: %v", err)
	}
	if _, err := runDelivery(t, args...); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(out, "en", "archive.pdf"), "previous book")
	for _, selected := range []string{"--language=.", "--language=en"} {
		plan := planDelivery(t, append(args, selected)...)
		if !slices.ContainsFunc(plan.Issues, func(i server.PublishIssue) bool {
			return i.Kind == "shared-output" && i.Severity == "error"
		}) {
			t.Fatalf("review missed another language's files: %+v", plan.Issues)
		}
		if _, err := runDelivery(t, append(args, selected, "--expect-digest="+plan.Digest)...); err == nil || !strings.Contains(err.Error(), "empty --output") {
			t.Fatalf("accepted a partial site with %s: %v", selected, err)
		}
	}
	if readProjectFile(t, out, "en/archive.pdf") != "previous book" {
		t.Fatal("changed a user's export")
	}
	fresh := t.TempDir()
	if _, err := runDelivery(t, dir, "--format=site", "--language=en/", "--output", fresh, "--expect-digest="+second.Digest); err != nil {
		t.Fatal(err)
	}
	if readProjectFile(t, fresh, "data.csv") != "data" {
		t.Fatal("dropped the chosen language's static file")
	}
}
