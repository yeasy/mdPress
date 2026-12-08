package cmd

import (
	"reflect"
	"testing"

	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/output"
)

func parseGlossary(t *testing.T, source string) []output.GlossaryEntry {
	t.Helper()
	content := []byte(source)
	_, headings, err := markdown.NewParser().Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	return glossaryEntries(content, headings)
}

func TestGlossaryEntriesFromTables(t *testing.T) {
	got := parseGlossary(t, `---
title: Terms
---
## 术语表

本表收录全书术语。

### 流程与节奏

这一组是交付流程。

| 术语 | 英文 | 释义 | 首次出现 |
|---|---|---|---|
| [持续集成](../ci.md) | continuous integration, CI | 团队**频繁**合入主干 | [1.1](../a.md) |
| 同步发布（锁步发布） | lockstep release | 多个服务捆绑上线 | [1.4](../b.md) |
| 持续集成 | CI | 重复的行 | — |

### A

| Name | Notes |
|---|---|
| `+"`ABI`"+` | binary interface \| layout |

| Year | Event |
|---|---|
| 2020 | not a term |
`)
	want := []output.GlossaryEntry{
		{Term: "持续集成", Definition: "团队频繁合入主干", Group: "流程与节奏", Anchor: "流程与节奏"},
		{Term: "同步发布", Definition: "多个服务捆绑上线", Group: "流程与节奏", Anchor: "流程与节奏"},
		{Term: "ABI", Anchor: "a"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries = %#v\nwant %#v", got, want)
	}
}

func TestGlossaryEntriesFromBoldLines(t *testing.T) {
	got := parseGlossary(t, `# Glossary

## Basics

**大模型**（Large Language Model，LLM）——在海量语料上预训练的模型。

* **API (Application Programming Interface)**：应用程序编程接口。

**Agentic [RAG](rag.md)（自主型 RAG）**
智能体自主决定检索时机。

`+"```"+`
**Not a term**: inside code
`+"```"+`
`)
	want := []output.GlossaryEntry{
		{Term: "大模型", Definition: "在海量语料上预训练的模型。", Group: "Basics", Anchor: "basics"},
		{Term: "API", Definition: "应用程序编程接口。", Group: "Basics", Anchor: "basics"},
		{Term: "Agentic RAG", Definition: "智能体自主决定检索时机。", Group: "Basics", Anchor: "basics"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries = %#v\nwant %#v", got, want)
	}
}

func TestGlossaryEntriesFromHeadings(t *testing.T) {
	// A titled page: the title and its introduction are not a term.
	got := parseGlossary(t, "## 术语表\n\n本表收录术语。\n\n### FDE\n\nFDE 指前线部署工程。\n\n### 空节\n\n### B\n\nLetter group.\n")
	want := []output.GlossaryEntry{{Term: "FDE", Definition: "FDE 指前线部署工程。", Anchor: "fde"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("titled entries = %#v\nwant %#v", got, want)
	}
	// GitBook's layout has no title: every heading is a term.
	got = parseGlossary(t, "## Similarity search\n\nRetrieves the closest vectors.\n\n## Vector\n\nAn ordered list.\n")
	want = []output.GlossaryEntry{
		{Term: "Similarity search", Definition: "Retrieves the closest vectors.", Anchor: "similarity-search"},
		{Term: "Vector", Definition: "An ordered list.", Anchor: "vector"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("untitled entries = %#v\nwant %#v", got, want)
	}
}

func TestIsGlossaryNote(t *testing.T) {
	for file, want := range map[string]bool{
		"GLOSSARY.md": true, "appendix/glossary.md": true, "附录/术语表.markdown": true,
		"notes/glossary-ideas.md": false, "README.md": false,
	} {
		if got := isGlossaryNote(file); got != want {
			t.Errorf("isGlossaryNote(%q) = %v, want %v", file, got, want)
		}
	}
}
