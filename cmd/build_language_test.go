package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bilingualBook(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "en"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"LANGS.md":      "- [中文](.)\n- [English](en/)\n",
		"SUMMARY.md":    "- [序言](README.md)\n- [正文](second.md)\n",
		"README.md":     "# 序言\n\nFirstOnly272\n",
		"second.md":     "# 正文\n\nSecondOnly273\n",
		"en/SUMMARY.md": "- [Introduction](README.md)\n",
		"en/README.md":  "# Introduction\n\nEnglishOnly274\n",
		"excerpt.md":    "- [序言](README.md)\n",
		"excerpt.yaml":  "book: {title: Sample}\nchapters: [README.md]\n",
	} {
		writeTestFile(t, filepath.Join(dir, name), body)
	}
	return dir
}

func TestLanguageDeliveryScope(t *testing.T) {
	dir := bilingualBook(t)
	for _, tc := range []struct {
		name, option           string
		count                  int
		first, second, english bool
	}{
		{"summary", "--summary=" + filepath.Join(dir, "excerpt.md"), 1, true, false, false},
		{"config", "--config=" + filepath.Join(dir, "excerpt.yaml"), 1, true, false, false},
		{"root", "--language=.", 2, true, true, false},
		{"translation", "--language=en/", 1, false, false, true},
		{"file", "--file=en/README.md", 1, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "chosen.html")
			args := []string{dir, "--desktop-safe", tc.option, "-o", output, "--format=html"}
			plan := planDelivery(t, args...)
			if len(plan.Chapters) != tc.count {
				t.Fatalf("got %d chapters", len(plan.Chapters))
			}
			if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			for text, want := range map[string]bool{"FirstOnly272": tc.first, "SecondOnly273": tc.second, "EnglishOnly274": tc.english} {
				if strings.Contains(string(raw), text) != want {
					t.Errorf("incorrect inclusion for %s", text)
				}
			}
		})
	}
	for _, bad := range []string{"", "fr", "../", "en/README.md"} {
		if _, err := runDelivery(t, dir, "--plan", "--format=html", "--language="+bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestMissingLanguageEditionDoesNotExpand(t *testing.T) {
	dir := bilingualBook(t)
	file := filepath.Join(dir, "draft.yaml")
	writeTestFile(t, file, "book: {title: Selected}\nchapters: [absent.md]\n")
	plan := planDelivery(t, dir, "--config="+file, "--format=html")
	missing := false
	for _, issue := range plan.Issues {
		if issue.Kind == "missing-chapter" && issue.Severity == "error" && issue.Target == "absent.md" {
			missing = true
		}
	}
	if len(plan.Chapters) != 0 || !missing {
		t.Fatalf("unexpected selection %+v", plan)
	}
}

func TestLanguageReviewIdentity(t *testing.T) {
	dir := bilingualBook(t)
	var report struct {
		Resolved struct {
			Languages []struct {
				Name, Dir string
				Count     int `json:"chapter_count"`
				Artifacts map[string]string
			}
		}
	}
	if err := json.Unmarshal([]byte(runConfigShow(t, dir, "json")), &report); err != nil {
		t.Fatal(err)
	}
	versions := report.Resolved.Languages
	if len(versions) != 2 || versions[0].Count != 2 || versions[1].Count != 1 || versions[0].Dir != "." || versions[1].Dir != "en" || versions[0].Artifacts["pdf"] == versions[1].Artifacts["pdf"] {
		t.Fatalf("languages %+v", versions)
	}
	args := []string{dir, "--format=site", "-o", filepath.Join(t.TempDir(), "site")}
	raw, err := runDelivery(t, append(args, "--plan", "--json")...)
	if err != nil {
		t.Fatal(err)
	}
	var plan struct{ Digest string }
	if err := json.Unmarshal([]byte(raw), &plan); err != nil || plan.Digest == "" {
		t.Fatal("no digest", err)
	}
	writeTestFile(t, filepath.Join(dir, "LANGS.md"), "- [中文](.)\n- [New name](en/)\n")
	if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err == nil || !strings.Contains(err.Error(), "changed since review") {
		t.Fatalf("renamed language: %v", err)
	}
	writeTestFile(t, filepath.Join(dir, "LANGS.md"), "# No editions\n")
	if _, err := runDelivery(t, append(args, "--strict")...); err == nil || !strings.Contains(err.Error(), "LANGS.md") {
		t.Fatalf("invalid language list: %v", err)
	}
}

func TestLanguageDeliveryScopeWithBrokenRoot(t *testing.T) {
	for _, name := range []string{"SUMMARY.md", "book.yaml"} {
		t.Run(name, func(t *testing.T) {
			dir := bilingualBook(t)
			if name == "SUMMARY.md" {
				writeTestFile(t, filepath.Join(dir, name), "- [缺章](missing.md)\n")
			} else {
				writeTestFile(t, filepath.Join(dir, name), "book: {title: Test}\nchapters: [missing.md]\n")
			}
			var report struct {
				Resolved struct{ Languages []struct{ Dir string } }
			}
			if err := json.Unmarshal([]byte(runConfigShow(t, dir, "json")), &report); err != nil || len(report.Resolved.Languages) != 2 || report.Resolved.Languages[1].Dir != "en" {
				t.Fatalf("editions %+v, %v", report, err)
			}
			args := []string{dir, "--format=html", "-o", filepath.Join(t.TempDir(), "english.html"), "--language=en"}
			plan := planDelivery(t, args...)
			if _, err := runDelivery(t, append(args, "--strict", "--expect-digest="+plan.Digest)...); err != nil {
				t.Fatal(err)
			}
			if _, err := runDelivery(t, dir, "--language=.", "--strict", "--format=html"); err == nil || !strings.Contains(err.Error(), "missing.md") {
				t.Fatalf("missing selected chapter: %v", err)
			}
		})
	}
}
