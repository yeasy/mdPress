package typst

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// convertBook converts chapters and returns the Typst body and the warnings
// logged while converting.
func convertBook(t *testing.T, chapters ...Chapter) (string, string) {
	t.Helper()
	var logs bytes.Buffer
	c := &MarkdownToTypstConverter{Logger: slog.New(slog.NewTextHandler(&logs, nil))}
	return c.ConvertBook(chapters), logs.String()
}

// sampleBook has chapters that share heading names and link to each other in
// every way a book does.
var sampleBook = []Chapter{
	{File: "intro.md", Title: "Introduction", Markdown: "# Introduction\n\n## Overview\n\n" +
		"See [usage](guide/usage.md), [its overview](guide/usage.md#overview), " +
		"[setup](#setup-steps) and [the appendix](appendix.md).\n\n## Setup steps\n"},
	{File: "guide/usage.md", Title: "Usage", Markdown: "## Usage\n\n## Overview\n\n" +
		"Back to [intro](../intro.md#overview) or [here](#overview).\n"},
	{File: "appendix.md", Title: "Appendix", Markdown: "Plain text first.\n\n### Notes\n"},
	{File: "notes.md", Title: "", Markdown: "Untitled chapter. See [notes](appendix.md#notes) " +
		"and [setup](#setup-steps).\n"},
}

func TestConvertBookNamespacesHeadingLabels(t *testing.T) {
	out, logs := convertBook(t, sampleBook...)
	for _, want := range []string{
		"= Introduction <mdpress:0:introduction>",
		"== Overview <mdpress:0:overview>",
		"== Setup steps <mdpress:0:setup-steps>",
		"== Usage <mdpress:1:usage>",
		// The same heading name in another chapter gets its own label.
		"== Overview <mdpress:1:overview>",
		// A chapter that does not open with a heading gets its title, which
		// carries the chapter label.
		"== Appendix <mdpress-ch:2>",
		"=== Notes <mdpress:2:notes>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if logs != "" {
		t.Errorf("unexpected warnings:\n%s", logs)
	}
}

func TestConvertBookResolvesLinks(t *testing.T) {
	out, _ := convertBook(t, sampleBook...)
	for _, want := range []string{
		// A chapter file links to the heading it opens with.
		"#link(<mdpress:1:usage>)[usage]",
		// A file and fragment link to that chapter's heading, not to the
		// same-named heading of the linking chapter.
		"#link(<mdpress:1:overview>)[its overview]",
		"#link(<mdpress:0:setup-steps>)[setup]",
		"#link(<mdpress-ch:2>)[the appendix]",
		"#link(<mdpress:0:overview>)[intro]",
		// "#overview" in chapter 1 is chapter 1's own Overview.
		"#link(<mdpress:1:overview>)[here]",
		"#link(<mdpress:2:notes>)[notes]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// A bare fragment its own chapter lacks goes to the first chapter that
	// has it, as in the single-file HTML.
	if !strings.Contains(out, "Untitled chapter. See #link(<mdpress:2:notes>)[notes] and #link(<mdpress:0:setup-steps>)[setup];.") {
		t.Errorf("fallback fragment not resolved:\n%s", out)
	}
}

func TestConvertBookAnchorsUntitledChapterOnlyWhenLinked(t *testing.T) {
	chapters := []Chapter{
		{File: "a.md", Markdown: "Text.\n\n[b](b.md) [c](c.md)"},
		{File: "b.md", Markdown: "B text."},
		{File: "c.md", Markdown: "C text."},
		{File: "d.md", Markdown: "D text."},
	}
	out, _ := convertBook(t, chapters...)
	want := "Text.\n\n#link(<mdpress-ch:1>)[b] #link(<mdpress-ch:2>)[c]\n\n" +
		"#metadata(none)<mdpress-ch:1>\nB text.\n\n" +
		"#metadata(none)<mdpress-ch:2>\nC text.\n\nD text."
	if out != want {
		t.Errorf("got:\n%q\nwant:\n%q", out, want)
	}
}

func TestConvertBookBackwardLinkToUntitledChapter(t *testing.T) {
	out, _ := convertBook(t,
		Chapter{File: "a.md", Markdown: "A text."},
		Chapter{File: "b.md", Markdown: "[a](a.md) [top](#)"},
	)
	want := "#metadata(none)<mdpress-ch:0>\nA text.\n\n#metadata(none)<mdpress-ch:1>\n#link(<mdpress-ch:0>)[a] #link(<mdpress-ch:1>)[top]"
	if out != want {
		t.Errorf("got:\n%q\nwant:\n%q", out, want)
	}
}

func TestConvertBookUnresolvedLinksKeepTextAndWarn(t *testing.T) {
	out, logs := convertBook(t,
		Chapter{File: "a.md", Markdown: "# A\n\n[gone](#nowhere) [missing](missing.md) [x](b.md#nope) [img](pic.png) [x2](b.md#nope)"},
		Chapter{File: "b.md", Markdown: "# B"},
	)
	want := "= A <mdpress:0:a>\n\ngone missing #link(<mdpress:1:b>)[x] img #link(<mdpress:1:b>)[x2]"
	if !strings.HasPrefix(out, want) {
		t.Errorf("got:\n%q\nwant prefix:\n%q", out, want)
	}
	for _, link := range []string{"#nowhere", "missing.md", "b.md#nope"} {
		if n := strings.Count(logs, "link="+link); n != 1 {
			t.Errorf("want one warning for %s, got %d:\n%s", link, n, logs)
		}
	}
	// A link to a non-Markdown file is not a broken link.
	if strings.Contains(logs, "pic.png") {
		t.Errorf("link to a file warned:\n%s", logs)
	}
}

// Heading ids must be the ones the HTML pipeline gives the same headings, so
// that a "#id" written against the site works in the PDF too.
func TestConvertBookHeadingIDsMatchHTML(t *testing.T) {
	tests := []struct {
		md, label string
	}{
		{"## my_func()", "my_func"},
		{"## Foo & Bar", "foo--bar"},
		{"## Café au lait", "café-au-lait"},
		{"## Energy $E=mc^2$ formula", "energy-emc2-formula"},
		{"## Intro {#custom}", "custom"},
		{"---\ntitle: x\n---\n\n## After front matter", "after-front-matter"},
		{"\ufeff## After a BOM", "after-a-bom"},
	}
	for _, tt := range tests {
		out, _ := convertBook(t, Chapter{File: "a.md", Markdown: tt.md + "\n\n[x](#" + tt.label + ")"})
		label := typstLabel(headingLabelName(0, tt.label))
		if !strings.Contains(out, "#link("+label+")[x]") {
			t.Errorf("%q: link to #%s not resolved:\n%s", tt.md, tt.label, out)
		}
	}
}

// Footnote numbers restart in every chapter; two chapters' [^1] used to share
// one label, which Typst rejects as ambiguous.
func TestConvertBookFootnotesPerChapter(t *testing.T) {
	out, _ := convertBook(t,
		Chapter{File: "a.md", Markdown: "A[^1] A[^1]\n\n[^1]: a note"},
		Chapter{File: "b.md", Markdown: "B[^1] B[^1]\n\n[^1]: b note"},
	)
	for _, want := range []string{
		"A#footnote[a note]<mdpress-fn:0:1> A#footnote(<mdpress-fn:0:1>)",
		"B#footnote[b note]<mdpress-fn:1:1> B#footnote(<mdpress-fn:1:1>)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestConvertBookTitleIsMarkdown(t *testing.T) {
	out, _ := convertBook(t, Chapter{File: "a.md", Title: "The `mdpress` CLI", Markdown: "text"})
	if want := "== The `mdpress` CLI <mdpress-ch:0>\n\ntext"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	// A chapter opening with a level-1 or level-2 heading prints no title.
	out, _ = convertBook(t, Chapter{File: "a.md", Title: "T", Markdown: "Heading\n======="})
	if want := "= Heading <mdpress:0:heading>"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

func TestIsLabelLiteral(t *testing.T) {
	for s, want := range map[string]bool{
		"mdpress:0:intro": true, "a.b-c_d": true, "": false, "a.": false, "a:": false,
		"安装": false, "a b": false, "a>b": false,
	} {
		if got := isLabelLiteral(s); got != want {
			t.Errorf("isLabelLiteral(%q) = %v, want %v", s, got, want)
		}
	}
}

// compileTypst compiles a Typst body with the real typst CLI.
func compileTypst(t *testing.T, body string) {
	t.Helper()
	requireTypst(t)
	dir := t.TempDir()
	typ := filepath.Join(dir, "doc.typ")
	if err := os.WriteFile(typ, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	compileTypstFile(t, dir, typ, body)
}

// compileTypstFile compiles the Typst file typ, whose content is body, with
// dir as the project root.
func compileTypstFile(t *testing.T, dir, typ, body string) {
	t.Helper()
	requireTypst(t)
	if out, err := exec.CommandContext(context.Background(), "typst", "compile", "--root", dir, typ, filepath.Join(dir, "doc.pdf")).CombinedOutput(); err != nil {
		t.Fatalf("typst compile failed: %v\n%s\n--- document ---\n%s", err, out, body)
	}
}

// Every label must be unique and every link must point at a label that
// exists, or Typst refuses to compile the book.
func TestConvertBookCompiles(t *testing.T) {
	chapters := append([]Chapter{{Markdown: "# Book Title"}}, sampleBook...)
	chapters = append(chapters,
		Chapter{File: "zh.md", Markdown: "## 安装\n\n## 安装\n\n[一](#安装) [二](#安装-2) [脚注][^1]\n\n[^1]: 注"},
		Chapter{File: "dup.md", Markdown: "## Overview\n\n> ## Overview\n\n- ## Overview\n\n[x](#overview-3)[^1]\n\n[^1]: n"},
		Chapter{File: "empty.md", Markdown: ""},
		Chapter{File: "linker.md", Markdown: "[e](empty.md) [z](zh.md#安装-2) [h](#) [d](dup.md#overview-2)"},
		Chapter{File: "weird.md", Markdown: "## A {#a.b:c}\n\n## {#x}\n\n#\n\n[w](#a.b:c)"},
	)
	out, _ := convertBook(t, chapters...)
	compileTypst(t, out)
}

// Headings carry the numbers the book shows in its other formats, and a
// sub-chapter's headings sit below its parent's.
func TestConvertBookHeadingNumbersAndDepth(t *testing.T) {
	chapters := []Chapter{
		{File: "preface.md", Markdown: "# Preface\n\n## Why"},
		{File: "one.md", Number: "1", Markdown: "# One\n\n## Setup\n\n### Detail", HeadingNumbers: map[string]string{"setup": "1.1", "detail": "1.1.1"}},
		{File: "one/sub.md", Number: "1.2", Depth: 1, Markdown: "# Sub\n\n### Skipped level", HeadingNumbers: map[string]string{"skipped-level": "1.2.1"}},
		{File: "two.md", Title: "Two", Number: "2", Markdown: "Text first."},
	}
	got := (&MarkdownToTypstConverter{}).ConvertBook(chapters)
	for _, want := range []string{
		"= Preface <mdpress:0:preface>\n\n== Why <mdpress:0:why>",
		"= 1 One <mdpress:1:one>\n\n== 1.1 Setup <mdpress:1:setup>\n\n=== 1.1.1 Detail <mdpress:1:detail>",
		"== 1.2 Sub <mdpress:2:sub>\n\n==== 1.2.1 Skipped level <mdpress:2:skipped-level>",
		"== 2 Two <mdpress-ch:3>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing\n%s\nin\n%s", want, got)
		}
	}
}
