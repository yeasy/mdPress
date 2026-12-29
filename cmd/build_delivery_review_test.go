package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/server"
)

func TestDeliveryReviewMissingOutline(t *testing.T) {
	const title = "book: {title: Book, author: Editor}\n"
	const entries = "- [First](lost.md)\n- [Second](second.md)\n"
	for _, tc := range []struct{ name, yaml, summary, source string }{
		{"summary", "", entries, "SUMMARY.md"},
		{"yaml with summary", title, entries, "SUMMARY.md"},
		{"yaml", title + "chapters: [lost.md, second.md]\n", "", "book.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range map[string]string{"book.yaml": tc.yaml, "SUMMARY.md": tc.summary} {
				if content != "" {
					writeTestFile(t, filepath.Join(dir, name), content)
				}
			}
			output := filepath.Join(t.TempDir(), "book.html")
			args := []string{dir, "--format=html", "--output=" + output}
			plan := planDelivery(t, args...)
			check := func(plan deliveryManifest, count int, missing ...string) {
				t.Helper()
				var targets []string
				for _, issue := range plan.Issues {
					if issue.Severity != "error" {
						continue
					}
					if issue.Kind != "missing-chapter" || issue.File != tc.source {
						t.Fatalf("unexpected issue: %+v", issue)
					}
					targets = append(targets, issue.Target)
				}
				if len(plan.Chapters) != count || !slices.Equal(targets, missing) {
					t.Fatalf("chapters %v, missing %v", plan.Chapters, targets)
				}
			}
			check(plan, 0, "lost.md", "second.md")
			overlay := filepath.Join(t.TempDir(), "edition.yaml")
			writeTestFile(t, overlay, "book: {title: Edition}\n")
			overlaid := planDelivery(t, append(args, "--overlay="+overlay)...)
			check(overlaid, 0, "lost.md", "second.md")
			if overlaid.Title != "Edition" {
				t.Fatal("review dropped the overlay")
			}
			if _, err := runDelivery(t, args...); err == nil || !strings.Contains(err.Error(), "lost.md") || strings.Contains(err.Error(), "quickstart") {
				t.Fatalf("missing outline should identify the file: %v", err)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Fatal("a plan or a failed build wrote an output")
			}
			writeTestFile(t, filepath.Join(dir, "lost.md"), "# First\n\nRecovered.\n")
			check(planDelivery(t, args...), 1, "second.md")
			writeTestFile(t, filepath.Join(dir, "second.md"), "# Second\n\nBack again.\n")
			fixed := planDelivery(t, args...)
			check(fixed, 2)
			if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+fixed.Digest)...); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDeliveryReviewInvalidOutline(t *testing.T) {
	dir := t.TempDir()
	if _, err := runDelivery(t, dir, "--format=html", "--plan", "--json"); err == nil || !strings.Contains(err.Error(), "quickstart") {
		t.Fatalf("empty folder lost its hint: %v", err)
	}
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book: {title: Book}\nchapters:\n  - file: missing.md\n    sections: [../other.md]\n")
	if _, err := runDelivery(t, dir, "--format=html", "--plan", "--json"); err == nil || !strings.Contains(err.Error(), "escapes project") || strings.Contains(err.Error(), "quickstart") {
		t.Fatalf("invalid outline hidden by missing parent: %v", err)
	}
}

func TestDeliveryReviewPDFOnly(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.md"), "# Report\n\n[Local file](missing.pdf)\n")
	for _, tc := range []struct {
		formats, mode string
		blocked       bool
	}{
		{"pdf", "", false}, {"pdf", "include", false}, {"typst", "include", false},
		{"pdf,typst", "include", false}, {"pdf,html", "include", true},
		{"pdf,site", "", true}, {"pdf,epub", "references", false},
	} {
		t.Run(tc.formats+"-"+tc.mode, func(t *testing.T) {
			args := []string{dir, "--format=" + tc.formats}
			if tc.mode != "" {
				args = append(args, "--attachments="+tc.mode)
			}
			m := planDelivery(t, args...)
			blocked := slices.ContainsFunc(m.Issues, func(i server.PublishIssue) bool { return i.Severity == "error" })
			if blocked != tc.blocked || len(m.Attachments) != 1 || m.Attachments[0].Included {
				t.Fatalf("plan: %+v", m)
			}
		})
	}
}

func TestDeliveryReviewStaticNavigationConflict(t *testing.T) {
	dir, out := t.TempDir(), filepath.Join(t.TempDir(), "site")
	if err := os.Mkdir(filepath.Join(dir, "static"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "static", "intro.html"), "original page")
	writeTestFile(t, filepath.Join(dir, "a.md"), "# Guide\n\n[Intro](/intro.html)\n")
	writeTestFile(t, filepath.Join(dir, "b.md"), "# Appendix\n\n[Source](/intro.html \"mdpress:source\")\n")
	args := []string{dir, "--format=site", "--output=" + out}
	for _, selection := range [][]string{nil, {"--file=a.md"}, {"--chapter=a.md"}} {
		if len(selection) > 0 {
			writeTestFile(t, filepath.Join(dir, "a.md"), "# Guide\n\n[Intro](/intro.html) [Source](/intro.html \"mdpress:source\")\n")
		}
		chosen := slices.Concat(args, selection)
		m := planDelivery(t, chosen...)
		if !slices.ContainsFunc(m.Issues, func(i server.PublishIssue) bool {
			return i.Kind == "site-source-conflict" && i.Severity == "error" && i.Target == "static/intro.html"
		}) {
			t.Fatalf("source also used as a page: %+v", m)
		}
		if _, err := runDelivery(t, chosen...); err == nil || !strings.Contains(err.Error(), "static/intro.html") {
			t.Fatalf("build ignored a conflict: %v", err)
		}
	}
	writeTestFile(t, filepath.Join(dir, "a.md"), "# Guide\n\n[Intro](/intro.html)\n")
	if _, err := os.Stat(filepath.Join(out, "intro.html")); !os.IsNotExist(err) {
		t.Fatal("published an excluded source")
	}
	writeTestFile(t, filepath.Join(dir, "b.md"), "# Appendix\n\nText only.\n")
	if _, err := runDelivery(t, args...); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(out, "intro.html")); err != nil || string(b) != "original page" {
		t.Fatalf("ordinary page lost: %v", err)
	}
}

func TestDeliveryReviewAlternateSummary(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book: {title: Book, author: Editor}\n")
	writeTestFile(t, filepath.Join(dir, "SUMMARY.md"), "- [Old](lost.md)\n")
	writeTestFile(t, filepath.Join(dir, "intro.md"), "# Intro\n\nNew content\n")
	alternate := filepath.Join(dir, "Alternate.md")
	writeTestFile(t, alternate, "- [Intro](intro.md)\n")
	args := []string{dir, "--format=html", "--summary=" + alternate, "--output=" + filepath.Join(t.TempDir(), "edition.html")}
	plan := planDelivery(t, args...)
	if len(plan.Chapters) != 1 || plan.Chapters[0].File != "intro.md" {
		t.Fatalf("wrong outline: %+v", plan)
	}
	if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "SUMMARY.md")); err != nil {
		t.Fatal(err)
	}
	if p := planDelivery(t, args...); p.Digest != plan.Digest {
		t.Fatalf("unused default outline changed the edition: %+v", p)
	}
	writeTestFile(t, alternate, "- [Other](other.md)\n")
	plan = planDelivery(t, args...)
	if !slices.ContainsFunc(plan.Issues, func(i server.PublishIssue) bool {
		return i.Kind == "missing-chapter" && i.File == "Alternate.md" && i.Target == "other.md"
	}) {
		t.Fatalf("missing entry in replacement outline: %+v", plan)
	}
}

func TestDeliveryReviewImportedNavigation(t *testing.T) {
	for _, tc := range []struct{ config, settings, source string }{
		{"mkdocs.yml", "site_name: Guide\nnav: [first.md, second.md]\n", "mkdocs.yml"},
		{".gitbook.yaml", "root: docs\nstructure:\n  summary: chapters.md\n", "docs/chapters.md"},
	} {
		t.Run(tc.config, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "docs"), 0755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(dir, tc.config), tc.settings)
			if tc.config != tc.source {
				writeTestFile(t, filepath.Join(dir, tc.source), "- [First](first.md)\n- [Second](second.md)\n")
			}
			plan := planDelivery(t, dir, "--format=html")
			var missing []string
			for _, issue := range plan.Issues {
				if issue.Kind == "missing-chapter" && issue.File == tc.source && issue.Severity == "error" {
					missing = append(missing, issue.Target)
				}
			}
			if len(plan.Chapters) != 0 || !slices.Equal(missing, []string{"docs/first.md", "docs/second.md"}) {
				t.Fatalf("incorrect project-relative targets: %+v", plan)
			}
			if _, err := runDelivery(t, dir, "--format=html", "--output="+filepath.Join(t.TempDir(), "out.html")); err == nil {
				t.Fatal("empty imported outline cannot be published")
			}
		})
	}
}

func TestDeliveryReviewExplicitSummaryWins(t *testing.T) {
	for _, tc := range []struct{ name, data, base string }{
		{"SUMMARY.md", "# Contents\n", ""},
		{"book.json", `{"title":"Guide"}`, ""},
		{".gitbook.yaml", "root: docs\nstructure:\n  summary: old.md\n", "docs"},
		{"mkdocs.yml", "site_name: Guide\nnav: [old.md]\n", "docs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, tc.name), tc.data)
			if err := os.MkdirAll(filepath.Join(dir, tc.base), 0755); err != nil {
				t.Fatal(err)
			}
			intro := filepath.Join(tc.base, "intro.md")
			writeTestFile(t, filepath.Join(dir, intro), "# Intro\n\nApproved.\n")
			alternate := filepath.Join(dir, "Alternate.md")
			writeTestFile(t, alternate, "- [Intro](intro.md)\n")
			args := []string{dir, "--format=html", "--summary=" + alternate, "--output=" + filepath.Join(t.TempDir(), "book.html")}
			plan := planDelivery(t, args...)
			if len(plan.Chapters) != 1 || plan.Chapters[0].File != filepath.ToSlash(intro) {
				t.Fatalf("%+v", plan)
			}
			if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDeliveryReviewCustomOrderKeepsFolderMetadata(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "field-guide")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "intro.md"), "# Intro\n\nHello.\n")
	alternate := filepath.Join(dir, "Alternate.md")
	writeTestFile(t, alternate, "- [Intro](intro.md)\n")
	for _, title := range []string{"Field guide", "Survey notes"} {
		if title == "Survey notes" {
			writeTestFile(t, filepath.Join(dir, "README.md"), "# Survey notes\n")
		}
		base := planDelivery(t, dir, "--format=html")
		chosen := planDelivery(t, dir, "--format=html", "--summary="+alternate)
		if chosen.Title != title || chosen.Title != base.Title || chosen.Author != base.Author || chosen.AuthorSource != base.AuthorSource || chosen.Outputs["html"] != base.Outputs["html"] {
			t.Fatalf("custom order changed book metadata: %+v vs %+v", base, chosen)
		}
	}
}
