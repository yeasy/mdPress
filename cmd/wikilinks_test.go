package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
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

func TestPublishedWikiLinksAndEmbedWarnings(t *testing.T) {
	project := t.TempDir()
	writeMigrateFixture(t, project, map[string]string{
		"SUMMARY.md":      "* [Start](notes/start.md)\n* [Other](topics/Other.md)\n",
		"notes/start.md":  "---\ntitle: Start\n---\n# Start\n\n[[Other#Details|Read more]] [[Other#Other|Chapter]] [[Secret|Hidden]]\n\n![[Attachment.pdf]] and `![[Example.pdf]]`.\n\n![[images/Diagram.svg]] ![[images/Diagram.svg|240]] ![[images/Diagram.svg|320x180]] ![[images/Invalid.svg|wide]]\n",
		"topics/Other.md": "# Other\n\n## Details {#custom-details}\n", "Secret.md": "# Private draft\n", "images/Diagram.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"></svg>`,
	})
	restoreGlobalFlags(t)
	defer suppressOutput(t)()
	site := filepath.Join(t.TempDir(), "site")
	rootCmd.SetArgs([]string{"build", project, "--format", "site", "--output", site})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(site, "notes/start.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`href="../topics/Other.html#custom-details">Read more</a>`, `href="../topics/Other.html">Chapter</a>`, `>Hidden</span>`, "![[Attachment.pdf]]", "<code>![[Example.pdf]]</code>", `alt="Diagram.svg"`, `width="240"`, `width="320" height="180" style="aspect-ratio:320/180"`, "![[images/Invalid.svg|wide]]"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("published page missing %q", want)
		}
	}
	cfg, err := config.Discover(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	_, warnings, _, err := validateChapterContentAndSequence(cfg)
	if err != nil {
		t.Fatal(err)
	}
	msg := strings.Join(warnings, "\n")
	if !strings.Contains(msg, "notes/start.md:8:1") || !strings.Contains(msg, "[label](relative/file)") || !strings.Contains(msg, "[[Secret]]") || strings.Contains(msg, "Example.pdf") || strings.Contains(msg, "Diagram.svg") || !strings.Contains(msg, "![[images/Invalid.svg|wide]]") {
		t.Errorf("invalid migration warnings: %s", msg)
	}
	if err := os.Remove(filepath.Join(project, "images/Diagram.svg")); err != nil {
		t.Fatal(err)
	}
	_, warnings, _, err = validateChapterContentAndSequence(cfg)
	msg = strings.Join(warnings, "\n")
	if err != nil || !strings.Contains(msg, "![[images/Diagram.svg]]") || !strings.Contains(msg, "![[images/Diagram.svg|320x180]]") {
		t.Errorf("missing image should be diagnosed even with cached Markdown: %v, %v", warnings, err)
	}
	writeTestFile(t, filepath.Join(project, "images/Diagram.svg"), `<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
	_, warnings, _, err = validateChapterContentAndSequence(cfg)
	if err != nil || strings.Contains(strings.Join(warnings, "\n"), "Diagram.svg") {
		t.Errorf("restored image still diagnosed: %v, %v", warnings, err)
	}
}
