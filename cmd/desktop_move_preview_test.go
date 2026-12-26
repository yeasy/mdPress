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

func TestDesktopMoveAppliesReviewedReferencesAndUndoesExactBytes(t *testing.T) {
	dir := t.TempDir()
	const from, to = "chapters/start.md", "archive/2026/first (edit).md"
	original := map[string]string{
		"book.yaml":          "# keep this header\nbook:\n  title: Handbook\n  author: Tester\nchapters:\n  - title: Intro\n    file: chapters/start.md # keep this too\n",
		from:                 "# Intro\r\n\r\n![Image](../photo.png)\r\n\r\n[Outside](../manual.md#manual)\r\n\r\n[[../manual#Manual|More]]\r\n",
		"photo.png":          "fixture",
		"manual.md":          "# Manual\n\n[Intro][start]\n\n[start]: chapters/start.md#intro\n\n[[start]]\n\n`[Example](chapters/start.md#intro)`\n",
		"archive/2026/.keep": "",
	}
	writeProject(t, dir, original)
	read := func(file string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	run := func(operation string, input []byte) ([]byte, error) {
		t.Helper()
		var output bytes.Buffer
		err := runDesktopPublish(context.Background(), dir, operation, bytes.NewReader(input), &output)
		return output.Bytes(), err
	}
	request := manuscriptMoveRequest{From: from, To: to}
	input, _ := json.Marshal(request)
	data, err := run("preview-move", input)
	if err != nil {
		t.Fatal(err)
	}
	var preview manuscriptMovePreview
	if err := json.Unmarshal(data, &preview); err != nil || preview.Digest == "" || len(preview.References) != 5 {
		t.Fatalf("bad preview: %+v, %v", preview, err)
	}
	if _, err := run("apply-move", input); err == nil {
		t.Fatal("applied without a preview digest")
	}
	request.Digest = preview.Digest
	input, _ = json.Marshal(request)
	writeProject(t, dir, map[string]string{to: "# Existing destination\n"})
	if _, err := run("apply-move", input); err == nil || read(to) != "# Existing destination\n" || read(from) != original[from] {
		t.Fatalf("a destination that appeared after preview was overwritten: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, to)); err != nil {
		t.Fatal(err)
	}
	writeProject(t, dir, map[string]string{"manual.md": original["manual.md"] + "\nA concurrent edit.\n"})
	if _, err := run("apply-move", input); err == nil {
		t.Fatal("accepted a stale preview")
	}
	if _, err := os.Stat(filepath.Join(dir, to)); !os.IsNotExist(err) || read(from) != original[from] {
		t.Fatalf("stale preview changed the source or destination: %v", err)
	}
	writeProject(t, dir, map[string]string{"manual.md": original["manual.md"]})
	undo, err := run("apply-move", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, from)); !os.IsNotExist(err) {
		t.Fatalf("source was not moved: %v", err)
	}
	if actual := read(to); !strings.Contains(actual, "![Image](../../photo.png)\r\n") ||
		!strings.Contains(actual, "[[../../manual#Manual|More]]\r\n") ||
		!strings.Contains(actual, "[Outside](../../manual.md#manual)\r\n") {
		t.Fatalf("links or line endings were lost: %q", actual)
	}
	if manual := read("manual.md"); !strings.Contains(manual, "[[first (edit)]]") || !strings.Contains(manual, "[start]: archive/2026/first%20%28edit%29.md#intro") ||
		!strings.Contains(manual, "`[Example](chapters/start.md#intro)`") {
		t.Fatalf("reference definition or example was rewritten incorrectly: %s", manual)
	}
	if outline := read("book.yaml"); !strings.Contains(outline, to) || !strings.Contains(outline, "# keep this too") {
		t.Fatalf("outline was rewritten incorrectly: %s", outline)
	}
	moved := read(to)
	writeProject(t, dir, map[string]string{to: moved + "\r\nA later edit.\r\n"})
	if _, err := run("undo-move", undo); err == nil {
		t.Fatal("undo would overwrite an external edit")
	}
	writeProject(t, dir, map[string]string{to: moved})
	if _, err := run("undo-move", undo); err != nil {
		t.Fatal(err)
	}
	for file, content := range original {
		if read(file) != content {
			t.Fatalf("undo did not restore the exact bytes of %s", file)
		}
	}
}
