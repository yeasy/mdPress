package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func syncOutline(t *testing.T, dir string) (*OutlineSyncPlan, string) {
	t.Helper()
	cfg, err := Discover(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanOutlineSync(cfg, cfg.OutlineFile, OutlineSyncRequest{All: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Additions) > 0 {
		files := make([]string, 0, len(plan.Additions))
		for _, a := range plan.Additions {
			files = append(files, a.File)
		}
		if _, err := SyncOutline(cfg, cfg.OutlineFile, OutlineSyncRequest{Revision: plan.Revision, Files: files, Digest: plan.Digest}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(cfg.OutlineFile)
	if err != nil {
		t.Fatal(err)
	}
	return plan, string(data)
}

func TestSyncOutlineAddsFolderPostsLikeTheirNeighbours(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"SUMMARY.md":                      "# 文章目录\n\n## 2026 (2 篇)\n\n- 📁 [01_First](2026/01_First/)\n- 📁 [09_Second](2026/09_Second/)\n\n## 2025 (1 篇)\n\n- 📁 [01_Old](2025/01_Old/)\n",
		"2026/01_First/First.md":          "# First\n",
		"2026/01_First/First_en.md":       "# First in English\n",
		"2026/01_First/prompts/cover.md":  "# Cover prompt\n",
		"2026/09_Second/Second.md":        "# Second\n",
		"2026/10_New post/New post.md":    "# A new post\n",
		"2026/10_New post/New post.en.md": "# A new post in English\n",
		"2025/01_Old/Old.md":              "# Old\n",
		"notes.md":                        "# Notes beside the book\n",
	})
	plan, got := syncOutline(t, dir)
	want := "# 文章目录\n\n## 2026 (3 篇)\n\n- 📁 [01_First](2026/01_First/)\n- 📁 [09_Second](2026/09_Second/)\n- 📁 [10_New post](2026/10_New%20post/)\n\n## 2025 (1 篇)\n\n- 📁 [01_Old](2025/01_Old/)\n"
	if got != want {
		t.Fatalf("SUMMARY.md =\n%s\nwant\n%s", got, want)
	}
	if len(plan.Additions) != 1 || plan.Additions[0].Line != 7 || plan.Additions[0].File != "2026/10_New post/New post.md" ||
		len(plan.Changes) != 1 || plan.Changes[0].Line != 3 {
		t.Fatalf("plan = %+v", plan)
	}
	if plan, _ := syncOutline(t, dir); len(plan.Additions) != 0 {
		t.Fatalf("second sync = %+v", plan)
	}
}

func TestSyncOutlineKeepsFileEntriesInOrder(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"SUMMARY.md":      "# Summary\n\n* [Intro](README.md)\n* [Part](part/README.md)\n    * [Chapter 2](part/ch2.md)\n    * [Chapter 10](part/ch10.md)\n* [End](end.md)\n",
		"README.md":       "# Intro\n",
		"end.md":          "# End\n",
		"part/README.md":  "# Part\n",
		"part/ch2.md":     "# Chapter 2\n",
		"part/ch10.md":    "# Chapter 10\n",
		"part/ch1.md":     "# Getting started\n",
		"part/ch3.md":     "# Chapter three\n",
		"part/ch11.md":    "# Last one\n",
		"drafts/idea.md":  "# Idea\n",
		"news/latest.md":  "# Latest news\n",
		"news/earlier.md": "# Earlier news\n",
	})
	_, got := syncOutline(t, dir)
	want := "# Summary\n\n* [Intro](README.md)\n* [Part](part/README.md)\n    * [Getting started](part/ch1.md)\n    * [Chapter 2](part/ch2.md)\n    * [Chapter three](part/ch3.md)\n    * [Chapter 10](part/ch10.md)\n    * [Last one](part/ch11.md)\n* [End](end.md)\n"
	if got != want {
		t.Fatalf("SUMMARY.md =\n%s\nwant\n%s", got, want)
	}
}

func TestSyncOutlineFollowsNewestFirstOrder(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"SUMMARY.md": "## Posts (2)\r\n- [b](posts/b.md)\r\n- [a](posts/a.md)\r\n",
		"posts/a.md": "# A\n", "posts/b.md": "# B\n", "posts/c.md": "# C\n",
	})
	_, got := syncOutline(t, dir)
	if want := "## Posts (3)\r\n- [c](posts/c.md)\r\n- [b](posts/b.md)\r\n- [a](posts/a.md)\r\n"; got != want {
		t.Fatalf("SUMMARY.md = %q, want %q", got, want)
	}
}

func TestSyncOutlineRefusesAStalePlan(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"SUMMARY.md": "* [A](a.md)\n", "a.md": "# A\n", "b.md": "# B\n",
	})
	cfg, err := Discover(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanOutlineSync(cfg, cfg.OutlineFile, OutlineSyncRequest{All: true})
	if err != nil || len(plan.Additions) != 1 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	path := filepath.Join(dir, "SUMMARY.md")
	if err := os.WriteFile(path, []byte("* [A](a.md)\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = SyncOutline(cfg, cfg.OutlineFile, OutlineSyncRequest{Revision: plan.Revision, Files: []string{"b.md"}, Digest: plan.Digest})
	if !errors.Is(err, ErrOutlineConflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "* [A](a.md)\n\n" {
		t.Fatalf("SUMMARY.md changed: %q", data)
	}
}
