package server

import (
	"bytes"
	"testing"
)

func TestEditorSection(t *testing.T) {
	for _, tc := range []struct {
		name, src, id, want string
		ok                  bool
	}{
		{"whole empty", "", "", "", true},
		{"whole raw", "\xef\xbb\xbf---\r\ntitle: Title\r\n---\r\n## X", "", "\xef\xbb\xbf---\r\ntitle: Title\r\n---\r\n## X", true},
		{"blank metadata", "\xef\xbb\xbf## Intro\rBody\r## End", "intro", "## Intro\rBody\r", true},
		{"setext and descendants", "\xef\xbb\xbf---\r\ntitle: Meta\r\n---\r\n\r\nIntro\r\n=====\r\n\r\nOne\r\n---\r\n### Child\r\nA.\r\n\r\nTwo\r\n---\r\nB.", "one", "One\r\n---\r\n### Child\r\nA.\r\n\r\n", true},
		{"multiline setext", "# Before\n\nLong *title*\ncontinues\n-------------\nBody\n# End", "long-titlecontinues", "Long *title*\ncontinues\n-------------\nBody\n", true},
		{"custom wins", "## 名称\rBody\n## Another {#名称}\r\nFinal", "名称-2", "## 名称\rBody\n", true},
		{"second custom", "# A {#ID}\n\n# B {#ID}\nBody", "ID-2", "# B {#ID}\nBody", true},
		{"quoted false heading", "# Start\n> ````md\n> ## Fake\n> ```\n> ````\n\n## Real\nEnd", "fake", "", false},
		{"quoted heading", "## Before\n\n> ## In quote\n> X\n\n## After", "in-quote", "> ## In quote\n> X\n\n", true},
		{"unknown", "## Alpha\n\nBeta", "beta", "", false},
		{"empty heading boundary", "## Alpha\nbody\n#\ncontent", "alpha", "## Alpha\nbody\n", true},
		{"raw HTML has no Markdown anchor", "<h2 id=\"raw\">Raw</h2>\n\nTail", "raw", "", false},
		{"multiline math", "# Title\n\n```\n$$\n```\n\n$$\n## Fake\n + b\n$$\n\n## 复习 $E=mc^2$\r\nBody\n$$\n x\n$$\n\n## End", "复习-emc2", "## 复习 $E=mc^2$\r\nBody\n$$\n x\n$$\n\n", true},
		{"multiline math inner marker", "# Title\n\n$$\n## Fake\n$$\n\n## Real", "fake", "", false},
		{"template collision", "## {{book.title}}\n\n## Stable\n", "stable", "", false},
		{"unknown variable", "## {{custom}}\n\n## Stable\n", "stable", "", false},
		{"literal variable in code", "## Stable\n\n`{{book.title}}`\n\n```md\n# {{custom}}\n```\n# Next", "stable", "## Stable\n\n`{{book.title}}`\n\n```md\n# {{custom}}\n```\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := []byte(tc.src)
			start, end, ok := editorSection(source, tc.id)
			if ok != tc.ok || ok && string(source[start:end]) != tc.want {
				t.Fatalf("editorSection(%q) = [%d,%d) %t, selected %q; want %q, %t", tc.id, start, end, ok, source[start:end], tc.want, tc.ok)
			}
			if string(source) != tc.src {
				t.Fatal("source was modified during lookup")
			}
		})
	}
}

func TestEditorSectionReplacementPreservesSurroundings(t *testing.T) {
	prefix := []byte("\xef\xbb\xbf---\r\ntitle: Crème\r\n---\r\n# 书\r\n\r\n")
	original := []byte("## Section\r\n  内容 \t\r\n\r\n")
	suffix := []byte("## Next\r\n\tbytes \t")
	source := bytes.Join([][]byte{prefix, original, suffix}, nil)
	start, end, ok := editorSection(source, "section")
	if !ok || !bytes.Equal(source[:start], prefix) || !bytes.Equal(source[end:], suffix) {
		t.Fatalf("selected [%d,%d) %t; surrounding bytes changed", start, end, ok)
	}
}
