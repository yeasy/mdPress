package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

func TestDesktopReferences(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"book.yaml":   "book:\n  title: Book\n  author: Writer\n  language: zh-CN\nchapters:\n  - title: One\n    file: one.md\n  - title: Two\n    file: part/two.md\n",
		"one.md":      "# One\n\n## Old heading\n",
		"part/two.md": "# Two\n\n## 新节 {#custom}\n\n![系统架构](arch.png){#fig-arch}\n\n| A | B |\n|---|---|\n| 1 | 2 |\n{#table-one}\n\n![Again](old.png){#duplicate}\n",
		"private.md":  "# Private\n",
	})
	const draft = "# One\n\n## 书写中\n\n## 书写中\n\n![Draft](new.png){#duplicate}\n\n```\n## Code\n```\n"
	in, err := json.Marshal(map[string]string{"file": "one.md", "text": draft})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runDesktopPublish(t.Context(), dir, "references", bytes.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	var list desktopReferenceList
	if err := json.Unmarshal(out.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Partial || len(list.Items) != 7 || list.Items[0].Kind != "chapter" || list.Items[2].Anchor != "书写中-2" ||
		list.Items[4].File != "part/two.md" || list.Items[4].Anchor != "custom" ||
		list.Items[5].Title != "系统架构" || list.Items[5].Label != "图2" || list.Items[6].Label != "表1" {
		t.Fatalf("unexpected references: %s", out.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "one.md"))
	if err != nil || !strings.Contains(string(data), "Old heading") {
		t.Fatalf("draft was written to disk: %s, %v", data, err)
	}
}

func TestDesktopReferencesPartial(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.SetBaseDir(dir)
	cfg.Chapters = []config.ChapterDef{{File: "missing.md"}, {File: ""}, {File: "draft.md"}}
	var out bytes.Buffer
	refs := func(ctx context.Context, input string) error {
		out.Reset()
		return writeDesktopReferences(ctx, dir, cfg, strings.NewReader(input), &out)
	}
	if err := refs(t.Context(), "{} x"); err == nil {
		t.Fatal("accepted invalid request")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := refs(ctx, "{}"); err == nil {
		t.Fatal("expected cancellation")
	}
	if err := refs(t.Context(), `{"file":"draft.md","text":"![Test](a.png){#fig-a}\n"}`); err != nil {
		t.Fatal(err)
	}
	var list desktopReferenceList
	if err := json.Unmarshal(out.Bytes(), &list); err != nil || !list.Partial || len(list.Items) != 1 || list.Items[0].Title != "draft.md" {
		t.Fatalf("a partial index must not invent a figure number: %v, %s", err, out.String())
	}
}
