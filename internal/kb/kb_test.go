package kb

import (
	"os"
	"path/filepath"
	"testing"
)

func setupTestKB(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	kbDir := filepath.Join(root, ".mdpress", "knowledge")
	for _, sub := range []string{"sources", "concepts", "topics", "text", "overrides"} {
		if err := os.MkdirAll(filepath.Join(kbDir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}

	card1 := `---
id: "src111111111"
content_hash: "aaaa1111"
paths: ["papers/attention.pdf"]
kind: "pdf"
title: "Attention Is All You Need"
type: "论文"
date: "2017-06-12"
language: "en"
tags: ["Transformer", "注意力机制"]
entities: ["Google Brain"]
extraction: "ok"
fingerprint: "aaaa1111+prompt-v1"
model: "test-model"
compiled: "2026-12-07T10:00:00Z"
---

# Attention Is All You Need

## Summary

- 自注意力机制彻底替代循环神经网络完成序列建模 [1](../../papers/attention.pdf#page=3)
<!-- mdpress-card:v1 e30= -->
`
	card2 := `---
id: "src222222222"
content_hash: "bbbb2222"
paths: ["notes/raft.md"]
kind: "markdown"
title: "Raft 共识算法笔记"
type: "笔记"
date: "2025-02-01"
language: "zh-Hans"
tags: ["分布式系统"]
entities: ["Stanford"]
extraction: "partial"
fingerprint: "bbbb2222+prompt-v1"
model: "test-model"
compiled: "2026-12-07T11:00:00Z"
---

# Raft 共识算法笔记

## Summary

- Raft 通过领导者选举与日志复制实现强一致性 [1](../../notes/raft.md#raft)
`
	concept1 := `---
slug: "transformer-1a2b3c"
name: "Transformer"
aliases: ["自注意力架构"]
topic: "topic-1111"
sources: ["src111111111"]
updated: "2026-12-07T10:05:00Z"
---

# Transformer

## Across Sources

- **Attention Is All You Need**: Relies entirely on self-attention mechanisms [1.1](../../papers/attention.pdf#page=3)
<!-- mdpress-concept:v1 e30= -->
`
	topic1 := `---
id: "topic-1111"
name: "Deep Learning"
concepts: ["transformer-1a2b3c"]
sources: ["src111111111"]
updated: "2026-12-07T10:06:00Z"
---

# Deep Learning
`
	extractedText := "<!-- page 5 -->\nMulti-Head Attention projects queries, keys, and values linearly h times.\n"
	noteMD := "# Local Note\n\nQuantum blueberry engine benchmark passed on macOS.\n"

	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	write(".mdpress/knowledge/sources/src111111111.md", card1)
	write(".mdpress/knowledge/sources/src111111111 2.md", card1) // conflict copy must be ignored
	write(".mdpress/knowledge/sources/src222222222.md", card2)
	write(".mdpress/knowledge/concepts/transformer-1a2b3c.md", concept1)
	write(".mdpress/knowledge/topics/topic-1111.md", topic1)
	write(".mdpress/knowledge/text/src111111111.md", extractedText)
	write("notes/extra.md", noteMD)
	write(".env", "SECRET=never_index_me\n")
	return root
}

func TestSearchConceptSourcesAndStatus(t *testing.T) {
	root := setupTestKB(t)

	// 1. Chinese BM25 search across cards & concepts.
	hits, err := Search(root, "注意力机制", SearchOptions{Limit: 5})
	if err != nil {
		t.Fatalf("Search zh: %v", err)
	}
	if len(hits) == 0 || hits[0].ID != "src111111111" {
		t.Fatalf("expected Attention card first, got %+v", hits)
	}

	// 2. Full search includes extracted text/ and original Markdown files, skips .env.
	fullHits, err := Search(root, "Quantum blueberry", SearchOptions{Limit: 5, Full: true})
	if err != nil {
		t.Fatalf("Search full md: %v", err)
	}
	if len(fullHits) == 0 || fullHits[0].Kind != "markdown" {
		t.Fatalf("expected original markdown hit with --full, got %+v", fullHits)
	}
	textHits, err := Search(root, "Multi-Head Attention projects", SearchOptions{Limit: 5, Full: true})
	if err != nil {
		t.Fatalf("Search full text: %v", err)
	}
	if len(textHits) == 0 || textHits[0].Kind != "text" {
		t.Fatalf("expected extracted text hit with --full, got %+v", textHits)
	}
	secretHits, _ := Search(root, "never_index_me", SearchOptions{Limit: 5, Full: true})
	if len(secretHits) != 0 {
		t.Fatalf(".env must never be searched: %+v", secretHits)
	}

	// 3. Concept lookup by alias.
	concept, err := FindConcept(root, "自注意力架构")
	if err != nil {
		t.Fatalf("FindConcept alias: %v", err)
	}
	if concept.Name != "Transformer" || len(concept.Citations) != 1 {
		t.Fatalf("unexpected concept: %+v", concept)
	}

	// 4. Sources filtering by tag, type, and date.
	papers, err := ListSources(root, SourceFilter{Tag: "注意力机制", Type: "论文"})
	if err != nil {
		t.Fatalf("ListSources: %v", err)
	}
	if len(papers) != 1 || papers[0].ID != "src111111111" {
		t.Fatalf("unexpected filtered sources: %+v", papers)
	}
	recent, err := ListSources(root, SourceFilter{Since: "2024-01-01"})
	if err != nil {
		t.Fatalf("ListSources since: %v", err)
	}
	if len(recent) != 1 || recent[0].ID != "src222222222" {
		t.Fatalf("unexpected recent sources: %+v", recent)
	}

	// 5. Status aggregates counts and skips conflict copy.
	status, err := GetStatus(root)
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if status.SourceCards != 2 || status.Concepts != 1 || status.Topics != 1 || status.ExtractedTexts != 1 {
		t.Fatalf("unexpected status counts: %+v", status)
	}
	if status.ExtractionCounts["ok"] != 1 || status.ExtractionCounts["partial"] != 1 {
		t.Fatalf("unexpected extraction counts: %+v", status.ExtractionCounts)
	}

	// 6. Shortest path between two concepts via explicit relations and shared sources.
	concept2 := "---\nslug: \"self-attention-4d5e6f\"\nname: \"Self-Attention\"\nsources: [\"src111111111\", \"src222222222\"]\n---\n\n# Self-Attention\n"
	concept3 := "---\nslug: \"raft-7a8b9c\"\nname: \"Raft\"\nsources: [\"src222222222\"]\n---\n\n# Raft\n"
	if err := os.WriteFile(filepath.Join(root, ".mdpress/knowledge/concepts/self-attention-4d5e6f.md"), []byte(concept2), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".mdpress/knowledge/concepts/raft-7a8b9c.md"), []byte(concept3), 0o600); err != nil {
		t.Fatal(err)
	}
	pathRes, err := FindPath(root, "Transformer", "Raft")
	if err != nil {
		t.Fatalf("FindPath: %v", err)
	}
	if !pathRes.Found || pathRes.Hops != 2 || len(pathRes.Steps) != 2 {
		t.Fatalf("expected 2-hop path Transformer -> Self-Attention -> Raft, got %+v", pathRes)
	}
}
