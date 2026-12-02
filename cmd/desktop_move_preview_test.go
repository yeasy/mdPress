package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopMovePreviewChecksOutlineAndBothLinkDirections(t *testing.T) {
	const outline = "book:\n  title: Handbook\n  author: Tester\nchapters:\n  - title: Intro\n    file: chapters/intro.md\n"
	const chapter = "# Intro\n\n[Manual](../manual.md?view=day#setup)\n\n[Same page](intro.md#intro)\n"
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"book.yaml":         outline,
		"chapters/intro.md": chapter,
		"manual.md": "# Manual\n\n[Intro][start]\n\n[start]: chapters/intro.md#intro\n\n" +
			"`[Example](chapters/intro.md)`\n\n<!-- [Comment](chapters/intro.md) -->\n\nExternal [URL](https://example.com/chapters/intro.md).\n",
	})
	var output bytes.Buffer
	request := `{"from":"chapters/intro.md","to":"archive/2026/new (edit).md"}`
	if err := runDesktopPublish(context.Background(), dir, "preview-move", strings.NewReader(request), &output); err != nil {
		t.Fatal(err)
	}
	var preview manuscriptMovePreview
	if err := json.Unmarshal(output.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Partial || preview.Outline == nil || preview.Outline.File != "book.yaml" ||
		preview.Outline.Before != "chapters/intro.md" || preview.Outline.After != "archive/2026/new (edit).md" {
		t.Fatalf("unexpected outline preview: %+v", preview)
	}
	want := []moveReference{
		{File: "chapters/intro.md", Line: 3, Before: "../manual.md?view=day#setup", After: "../../manual.md?view=day#setup"},
		{File: "chapters/intro.md", Line: 5, Before: "intro.md#intro", After: "new%20%28edit%29.md#intro"},
		{File: "manual.md", Line: 3, Before: "chapters/intro.md#intro", After: "archive/2026/new%20%28edit%29.md#intro"},
	}
	if len(preview.References) != len(want) {
		t.Fatalf("unexpected links: %+v", preview.References)
	}
	for i, expected := range want {
		if got := preview.References[i]; got != expected {
			t.Errorf("link %d = %+v; want %+v", i, got, expected)
		}
	}
	for file, expected := range map[string]string{"book.yaml": outline, "chapters/intro.md": chapter} {
		if data, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(data) != expected {
			t.Fatalf("preview changed %s: %s, %v", file, data, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "archive")); !os.IsNotExist(err) {
		t.Fatalf("preview created a destination directory: %v", err)
	}
}

func TestDesktopMovePreviewRejectsOutsideOrOccupiedDestination(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"intro.md": "# Intro\n",
		"other.md": "# Other\n",
	})
	for _, request := range []string{
		`{"from":"intro.md","to":"../outside.md"}`,
		`{"from":"intro.md","to":"other.md"}`,
		`{"from":"../outside.md","to":"another.md"}`,
	} {
		if err := runDesktopPublish(context.Background(), dir, "preview-move", strings.NewReader(request), &bytes.Buffer{}); err == nil {
			t.Fatalf("accepted %s", request)
		}
	}
}
