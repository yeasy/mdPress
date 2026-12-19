package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// parseMarkdownLinkRef replaced normalizeMarkdownLinkTarget when validate
// learned to check anchors: the fragment is now kept instead of discarded, so
// every case also states which anchor (if any) the link points at.
func TestParseMarkdownLinkRef(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
		fragment string
	}{
		{
			name:     "simple markdown file",
			input:    "chapter.md",
			expected: "chapter.md",
		},
		{
			name:     "markdown with path",
			input:    "chapters/chapter1.md",
			expected: "chapters/chapter1.md",
		},
		{
			name:     "with fragment identifier",
			input:    "chapter.md#section1",
			expected: "chapter.md",
			fragment: "section1",
		},
		{
			name:     "whitespace trimming",
			input:    "  chapter.md  ",
			expected: "chapter.md",
		},
		{
			name:     "whitespace with fragment",
			input:    "  chapter.md#section  ",
			expected: "chapter.md",
			fragment: "section",
		},
		{
			name:     "http url",
			input:    "http://example.com/file.md",
			expected: "",
		},
		{
			name:     "https url",
			input:    "https://example.com/file.md",
			expected: "",
		},
		{
			name:     "mailto link",
			input:    "mailto:test@example.com",
			expected: "",
		},
		{
			name:     "tel link",
			input:    "tel:+1234567890",
			expected: "",
		},
		{
			name:     "javascript link",
			input:    "javascript:alert('test')",
			expected: "",
		},
		{
			name:     "data uri",
			input:    "data:text/plain,hello",
			expected: "",
		},
		{
			name:     "absolute path",
			input:    "/absolute/path.md",
			expected: "",
		},
		{
			name:     "protocol relative url",
			input:    "//example.com/file.md",
			expected: "",
		},
		{
			name:     "non-markdown file",
			input:    "document.txt",
			expected: "",
		},
		{
			name:     "html file",
			input:    "page.html",
			expected: "",
		},
		{
			name:     "empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "only fragment is a same-page anchor",
			input:    "#section",
			expected: "",
			fragment: "section",
		},
		{
			name:     "percent-encoded fragment is decoded",
			input:    "chapter.md#a%20b",
			expected: "chapter.md",
			fragment: "a b",
		},
		{
			name:     "bare hash is a placeholder, not an anchor",
			input:    "#",
			expected: "",
		},
		{
			name:     "case insensitive markdown",
			input:    "Chapter.MD",
			expected: "Chapter.MD",
		},
		{
			name:     "encoded markdown chapter with query",
			input:    "user%20guide.MARKDOWN?os=linux#install",
			expected: "user guide.MARKDOWN",
			fragment: "install",
		},
		{
			name:     "relative with dots",
			input:    "../chapters/intro.md",
			expected: "../chapters/intro.md",
		},
		{
			name:     "url in fragment only",
			input:    "file.md#https://example.com",
			expected: "file.md",
			fragment: "https://example.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseMarkdownLinkRef(tt.input)
			if !ok {
				got = markdownLinkRef{}
			}
			if got.Target != tt.expected {
				t.Errorf("parseMarkdownLinkRef(%q).Target = %q, want %q", tt.input, got.Target, tt.expected)
			}
			if got.Fragment != tt.fragment {
				t.Errorf("parseMarkdownLinkRef(%q).Fragment = %q, want %q", tt.input, got.Fragment, tt.fragment)
			}
		})
	}
}

func TestScanMarkdownRefs(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		expected []string
		wantErr  bool
	}{
		{
			name: "single markdown link",
			content: `[Chapter 1](ch1.md)
Some text`,
			expected: []string{"ch1.md"},
		},
		{
			name: "multiple markdown links",
			content: `[Link 1](chapter1.md)
[Link 2](chapter2.md)
[Link 3](intro.md)`,
			expected: []string{"chapter1.md", "chapter2.md", "intro.md"},
		},
		{
			name:     "markdown link with fragment",
			content:  `[See section](chapter.md#section1)`,
			expected: []string{"chapter.md"},
		},
		{
			name:     "markdown link with path",
			content:  `[Chapter](chapters/main.md)`,
			expected: []string{"chapters/main.md"},
		},
		{
			name:     "html anchor link",
			content:  `<a href="chapter.md">Chapter 1</a>`,
			expected: []string{"chapter.md"},
		},
		{
			name:     "html anchor with fragment",
			content:  `<a href="chapter.md#section">Link</a>`,
			expected: []string{"chapter.md"},
		},
		{
			name: "mixed markdown and html links",
			content: `[Markdown](md.md)
<a href="html.md">HTML</a>
[Another](another.md)`,
			expected: []string{"md.md", "html.md", "another.md"},
		},
		{
			name: "image link ignored",
			content: `![Image](image.png)
[Real link](chapter.md)`,
			expected: []string{"chapter.md"},
		},
		{
			name:     "http url filtered",
			content:  `[External](https://example.com/doc.md)`,
			expected: []string{},
		},
		{
			name: "non-markdown link filtered",
			content: `[PDF](document.pdf)
[Markdown](chapter.md)`,
			expected: []string{"chapter.md"},
		},
		{
			name:     "no links",
			content:  `Just plain text`,
			expected: []string{},
		},
		{
			name:     "relative path with dots",
			content:  `[Parent](../intro.md)`,
			expected: []string{"../intro.md"},
		},
		{
			name:     "empty markdown link",
			content:  `[Empty]()`,
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			filePath := filepath.Join(tmpDir, "test.md")
			if err := os.WriteFile(filePath, []byte(tt.content), 0o644); err != nil {
				t.Fatalf("failed to write test file: %v", err)
			}

			refs, err := NewChapterParser(&config.BookConfig{}, nil, nil).scanMarkdownRefs(filePath)
			if (err != nil) != tt.wantErr {
				t.Errorf("scanMarkdownRefs() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			got := make([]string, 0, len(refs.Links))
			for _, link := range refs.Links {
				got = append(got, link.Target)
			}
			if !stringSlicesEqual(got, tt.expected) {
				t.Errorf("scanMarkdownRefs() targets = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestScanMarkdownRefs_FileNotFound(t *testing.T) {
	_, err := NewChapterParser(&config.BookConfig{}, nil, nil).scanMarkdownRefs("/nonexistent/file.md")
	if err == nil {
		t.Error("expected error for non-existent file")
	}
}

func TestValidateResolvesReferenceLinksAtTheirUse(t *testing.T) {
	dir := t.TempDir()
	source := "# Chapter\n\nSee [Deploy guide][deploy].\nThen [Check][]. See [FAQ].\n\n" +
		"[deploy]: missing.md\n[check]: chapter.md#gone\n[FAQ]: chapter.md#chapter\n[unused]: unused.md\n" +
		"\n`[Check][]` and ![image][deploy] are not chapter links.\n"
	if err := os.WriteFile(filepath.Join(dir, "chapter.md"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.BookConfig{Chapters: []config.ChapterDef{{File: "chapter.md"}}}
	cfg.SetBaseDir(dir)
	unresolved, dead, err := FindMarkdownLinkIssues(cfg, map[string]map[string]struct{}{"chapter.md": {"chapter": {}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(unresolved) != 1 || unresolved[0].Target != "missing.md" || unresolved[0].Line != 3 {
		t.Errorf("missing chapter should be reported at its reference: %+v", unresolved)
	}
	if len(dead) != 1 || dead[0].Link != "chapter.md#gone" || dead[0].Line != 4 {
		t.Errorf("missing heading should be reported at its reference: %+v", dead)
	}
}

// TestFindUnresolvedMarkdownLinksUsesGivenSources checks that chapter text the
// pipeline already holds is used instead of the file: only intro.md exists on
// disk, so guide.md can only be checked from the text passed in.
func TestFindUnresolvedMarkdownLinksUsesGivenSources(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "intro.md"), []byte("# Intro\n\n[guide](guide.md)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.BookConfig{Chapters: []config.ChapterDef{{File: "intro.md"}, {File: "guide.md"}}}
	cfg.SetBaseDir(dir)
	unresolved, err := FindUnresolvedMarkdownLinks(cfg, map[string][]byte{
		"guide.md": []byte("# Guide\n\n[gone](gone.md) and [intro](intro.md)\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(unresolved) != 1 || unresolved[0].Source != "guide.md" || unresolved[0].Target != "gone.md" {
		t.Errorf("want only guide.md -> gone.md, got %+v", unresolved)
	}
}
