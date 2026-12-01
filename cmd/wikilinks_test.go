package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadingFilePreviewWikiLinks(t *testing.T) {
	project := filepath.Join(t.TempDir(), "notes")
	for _, folder := range []string{"Topics", "资料", "archive", "old", ".obsidian"} {
		if err := os.MkdirAll(filepath.Join(project, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(project, "Topics", "Start.md"), "# Start {#start-custom}\n\n"+
		"[[Café]] [[资料/实验#校准 方法|查看校准 & <开始>]] [[#Start|Back to top]] [[#My Topic]]\n\n"+
		"[[Archive]] [[archive/Archive.md|First archive]] [[old/Archive#Beta#Details|Nested heading]]\n\n"+
		"[[Missing|Missing note]] [[资料/实验#Wrong heading|Missing heading]] "+
		"[[../../Secret|Outside]] [[HiddenLink]] [[symlink]] [[#Duplicate|Duplicate title]]\n\n"+
		"`[[Café]]` \\[[Café]] ![[Café]] [A [[Café]] label](https://example.com)\n\n"+
		"```md\n[[Café]]\n```\n\n"+
		"## My Topic\n\n## Duplicate\n\n## Duplicate\n")
	writeTestFile(t, filepath.Join(project, "Cafe\u0301.markdown"), "# Café\n")
	writeTestFile(t, filepath.Join(project, "资料", "实验.md"), "# 实验\n\n## 校准 方法 {#calibration-custom}\n")
	writeTestFile(t, filepath.Join(project, "archive", "Archive.md"), "# Archive\n")
	writeTestFile(t, filepath.Join(project, "old", "Archive.md"), "# Archive\n\n## Alpha\n\n### Details\n\n## Beta\n\n### Details\n")
	writeTestFile(t, filepath.Join(project, ".obsidian", "HiddenLink.md"), "# Hidden\n")
	writeTestFile(t, filepath.Join(filepath.Dir(project), "Secret.md"), "# Secret\n")
	_ = os.Symlink(filepath.Join(filepath.Dir(project), "Secret.md"), filepath.Join(project, "symlink.md"))

	build := func() string {
		t.Helper()
		restoreGlobalFlags(t)
		defer suppressOutput(t)()
		preview := filepath.Join(t.TempDir(), "preview")
		rootCmd.SetArgs([]string{"build", project, "--format", "site", "--output", preview, "--quiet", "--reading-preview", "--reading-file", "Topics/Start.md"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatal(err)
		}
		page, err := os.ReadFile(filepath.Join(preview, "index.html"))
		if err != nil {
			t.Fatal(err)
		}
		return string(page)
	}
	page := build()
	for _, want := range []string{
		`<a href="mdpress-project://file/Cafe%CC%81.markdown">Café</a>`,
		`<a href="mdpress-project://file/%E8%B5%84%E6%96%99/%E5%AE%9E%E9%AA%8C.md#calibration-custom">查看校准 &amp; &lt;开始&gt;</a>`,
		`id="start-custom"`, `<a href="#start-custom">Back to top</a>`, `<a href="#my-topic">#My Topic</a>`,
		`<a href="mdpress-project://file/archive/Archive.md">First archive</a>`,
		`<a href="mdpress-project://file/old/Archive.md#details-2">Nested heading</a>`,
		`class="unresolved-wikilink"`, `>Missing note</span>`, `>Missing heading</span>`, `>Archive</span>`,
		`>Outside</span>`, `>symlink</span>`, `>HiddenLink</span>`, `>Duplicate title</span>`,
		`<code>[[Café]]</code> [[Café]] ![[Café]] <a href="https://example.com">A [[Café]] label</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("preview missing %q", want)
		}
	}
	if count := strings.Count(page, `href="mdpress-project://file/`); count != 4 {
		t.Errorf("native links = %d, want 4", count)
	}

	// Links must follow the current file tree even when the source's parsed HTML is cached.
	if err := os.Remove(filepath.Join(project, "old", "Archive.md")); err != nil {
		t.Fatal(err)
	}
	if got := build(); !strings.Contains(got, `href="mdpress-project://file/archive/Archive.md">Archive</a>`) {
		t.Error("removing a duplicate did not resolve the Wikilink on the next build")
	}
}
