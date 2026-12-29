package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// ========== extractImagePaths Tests ==========

func TestExtractImagePaths(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		expected []string
		wantErr  bool
	}{
		{
			name: "markdown image syntax",
			content: `# Title
![alt text](path/to/image.png)
Some content`,
			expected: []string{"path/to/image.png"},
		},
		{
			name: "multiple markdown images",
			content: `![first](img1.png)
![second](img2.jpg)
![third](./images/img3.gif)`,
			expected: []string{"img1.png", "img2.jpg", "./images/img3.gif"},
		},
		{
			name:     "markdown image with title",
			content:  `![alt](image.png "image title")`,
			expected: []string{"image.png"},
		},
		{
			name:     "html img tag with src",
			content:  `<img src="path/to/image.png">`,
			expected: []string{"path/to/image.png"},
		},
		{
			name:     "html img tag with single quotes",
			content:  `<img src='image.png'>`,
			expected: []string{"image.png"},
		},
		{
			name: "multiple html img tags",
			content: `<img src="img1.png">
<img src="img2.jpg">
<img alt="test" src="img3.gif">`,
			expected: []string{"img1.png", "img2.jpg", "img3.gif"},
		},
		{
			name: "mixed markdown and html images",
			content: `![md](markdown.png)
<img src="html.jpg">
![another](test.gif)`,
			expected: []string{"markdown.png", "html.jpg", "test.gif"},
		},
		{
			name:     "image with whitespace in path",
			content:  `![alt](  path/to/image.png  )`,
			expected: []string{"path/to/image.png"},
		},
		{
			name: "no images",
			content: `# Just text
No images here`,
			expected: []string{},
		},
		{
			name:     "html img with multiple attributes",
			content:  `<img alt="test" width="100" src="image.png" height="200">`,
			expected: []string{"image.png"},
		},
		{
			name:     "url-encoded markdown image path",
			content:  `![alt](images/foo%20bar.png)`,
			expected: []string{"images/foo bar.png"},
		},
		{
			name:     "url-encoded html img src",
			content:  `<img src="images/hello%20world%21.png">`,
			expected: []string{"images/hello world!.png"},
		},
		{
			name: "parsed destinations and reference definitions",
			content: `![a](<my picture.png> "title") ![b](draft(1).png) ![c][ref] ![d][] ![e]

[ref]: R&amp;D.png
[d]: <photo 2.png>
[e]: escaped\(3\).png
[unused]: not-used.png`,
			expected: []string{"my picture.png", "draft(1).png", "R&D.png", "photo 2.png", "escaped(3).png"},
		},
		{
			name:     "HTML attributes and entities",
			content:  `<IMG title="src='fake.png'" SRC = 'R&amp;D.png'><img src=other.png><img data-src="unused.png">`,
			expected: []string{"R&D.png", "other.png"},
		},
		{
			name:     "examples and links are not images",
			content:  "`![example](inline.png)` [manual](guide.png)\n\n    ![sample](code.png)\n\n<!-- <img src='hidden.png'> -->\n\n![actual](photo.png)",
			expected: []string{"photo.png"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			filePath := filepath.Join(tmpDir, "test.md")
			if err := os.WriteFile(filePath, []byte(tt.content), 0o644); err != nil {
				t.Fatalf("failed to write test file: %v", err)
			}

			got, err := extractImagePaths(filePath)
			if (err != nil) != tt.wantErr {
				t.Errorf("extractImagePaths() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !stringSlicesEqual(got, tt.expected) {
				t.Errorf("extractImagePaths() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestExtractImagePaths_FileNotFound(t *testing.T) {
	_, err := extractImagePaths("/nonexistent/file.md")
	if err == nil {
		t.Error("expected error for non-existent file")
	}
}

// ========== normalizeMarkdownLinkTarget Tests ==========

// ========== scanMarkdownRefs Tests ==========

// ========== validateChapterSequence Tests ==========

func TestValidateChapterSequence(t *testing.T) {
	tests := []struct {
		name       string
		chapters   []config.ChapterDef
		wantIssues bool
	}{
		{
			name: "valid decimal sequence",
			chapters: []config.ChapterDef{
				{Title: "1. First", File: "ch1.md"},
				{Title: "2. Second", File: "ch2.md"},
				{Title: "3. Third", File: "ch3.md"},
			},
			wantIssues: false,
		},
		{
			name: "valid english chapter sequence",
			chapters: []config.ChapterDef{
				{Title: "Chapter 1: Intro", File: "ch1.md"},
				{Title: "Chapter 2: Middle", File: "ch2.md"},
			},
			wantIssues: false,
		},
		{
			name: "sequence gap",
			chapters: []config.ChapterDef{
				{Title: "1. First", File: "ch1.md"},
				{Title: "3. Skip", File: "ch3.md"},
			},
			wantIssues: true,
		},
		{
			name: "no numbering",
			chapters: []config.ChapterDef{
				{Title: "Introduction", File: "intro.md"},
				{Title: "Main Content", File: "main.md"},
			},
			wantIssues: false,
		},
		{
			name: "nested chapters valid",
			chapters: []config.ChapterDef{
				{
					Title: "1. Part One",
					File:  "part1.md",
					Sections: []config.ChapterDef{
						{Title: "1.1. Section A", File: "sec1a.md"},
						{Title: "1.2. Section B", File: "sec1b.md"},
					},
				},
				{
					Title: "2. Part Two",
					File:  "part2.md",
					Sections: []config.ChapterDef{
						{Title: "2.1. Section C", File: "sec2c.md"},
					},
				},
			},
			wantIssues: false,
		},
		{
			name: "nested chapters with gap",
			chapters: []config.ChapterDef{
				{
					Title: "1. Part One",
					File:  "part1.md",
					Sections: []config.ChapterDef{
						{Title: "1.1. Section A", File: "sec1a.md"},
						{Title: "1.3. Skip B", File: "sec1b.md"},
					},
				},
			},
			wantIssues: true,
		},
		{
			name: "mixed numbering styles",
			chapters: []config.ChapterDef{
				{Title: "1. First", File: "ch1.md"},
				{Title: "Chapter 2", File: "ch2.md"},
			},
			wantIssues: false,
		},
		{
			name:       "empty chapters",
			chapters:   []config.ChapterDef{},
			wantIssues: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			issues := validateChapterSequence(tt.chapters)
			hasIssues := len(issues) > 0
			if hasIssues != tt.wantIssues {
				t.Errorf("validateChapterSequence() hasIssues = %v, want %v. Issues: %v", hasIssues, tt.wantIssues, issues)
			}
		})
	}
}

// ========== parseSequenceParts Tests ==========

func TestChineseChapterPunctuationDoesNotHideGaps(t *testing.T) {
	for _, sep := range []string{"：", ": ", " — ", "、", "．"} {
		chapters := []config.ChapterDef{{Title: "第一章" + sep + "起步"}, {Title: "第三章" + sep + "进阶"}}
		if issues := validateChapterSequence(chapters); len(issues) != 1 {
			t.Errorf("separator %q: %v", sep, issues)
		}
		chapters[1].Title = "第二章" + sep + "进阶"
		if issues := validateChapterSequence(chapters); len(issues) != 0 {
			t.Errorf("separator %q: %v", sep, issues)
		}
	}
}

func TestParseSequenceParts(t *testing.T) {
	tests := []struct {
		name      string
		title     string
		wantParts []int
		wantOk    bool
	}{
		{
			name:      "simple decimal",
			title:     "1. Title",
			wantParts: []int{1},
			wantOk:    true,
		},
		{
			name:      "decimal with colon",
			title:     "1: Title",
			wantParts: []int{1},
			wantOk:    true,
		},
		{
			name:      "decimal with dot separator",
			title:     "1. Title",
			wantParts: []int{1},
			wantOk:    true,
		},
		{
			name:      "nested decimal",
			title:     "1.2.3 Title",
			wantParts: []int{1, 2, 3},
			wantOk:    true,
		},
		{
			name:      "nested decimal with colon",
			title:     "1.2.3: Title",
			wantParts: []int{1, 2, 3},
			wantOk:    true,
		},
		{
			name:      "chapter prefix",
			title:     "Chapter 1: Intro",
			wantParts: []int{1},
			wantOk:    true,
		},
		{
			name:      "chapter case insensitive",
			title:     "CHAPTER 2 Something",
			wantParts: []int{2},
			wantOk:    true,
		},
		{
			name:      "chapter with nested numbers",
			title:     "Chapter 2.1: Sub",
			wantParts: []int{2, 1},
			wantOk:    true,
		},
		{
			name:      "no numbering",
			title:     "Plain Title",
			wantParts: nil,
			wantOk:    false,
		},
		{
			name:      "empty title",
			title:     "",
			wantParts: nil,
			wantOk:    false,
		},
		{
			name:      "leading whitespace",
			title:     "  1. Title",
			wantParts: []int{1},
			wantOk:    true,
		},
		{
			name:      "chinese ordinal",
			title:     "第一章 Introduction",
			wantParts: []int{1},
			wantOk:    true,
		},
		{
			name:      "chinese ordinal two with unit",
			title:     "第二节 Chapter",
			wantParts: []int{2},
			wantOk:    true,
		},
		{
			name:      "chinese ordinal digit",
			title:     "第1章 Title",
			wantParts: []int{1},
			wantOk:    true,
		},
		{
			name:      "chinese without section type",
			title:     "第三",
			wantParts: nil,
			wantOk:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parts, ok := parseSequenceParts(tt.title)
			if ok != tt.wantOk {
				t.Errorf("parseSequenceParts(%q): ok = %v, want %v", tt.title, ok, tt.wantOk)
				return
			}
			if !intSlicesEqual(parts, tt.wantParts) {
				t.Errorf("parseSequenceParts(%q): parts = %v, want %v", tt.title, parts, tt.wantParts)
			}
		})
	}
}

// ========== formatSequenceParts Tests ==========

func TestFormatSequenceParts(t *testing.T) {
	tests := []struct {
		name     string
		parts    []int
		expected string
	}{
		{
			name:     "single number",
			parts:    []int{1},
			expected: "1",
		},
		{
			name:     "two numbers",
			parts:    []int{1, 2},
			expected: "1.2",
		},
		{
			name:     "three numbers",
			parts:    []int{1, 2, 3},
			expected: "1.2.3",
		},
		{
			name:     "large numbers",
			parts:    []int{10, 20, 30},
			expected: "10.20.30",
		},
		{
			name:     "empty slice",
			parts:    []int{},
			expected: "",
		},
		{
			name:     "nil slice",
			parts:    nil,
			expected: "",
		},
		{
			name:     "many parts",
			parts:    []int{1, 2, 3, 4, 5},
			expected: "1.2.3.4.5",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatSequenceParts(tt.parts)
			if got != tt.expected {
				t.Errorf("formatSequenceParts(%v) = %q, want %q", tt.parts, got, tt.expected)
			}
		})
	}
}

// ========== summarizeValidationResults Tests ==========

func TestSummarizeValidationResults(t *testing.T) {
	tests := []struct {
		name       string
		results    []validateResult
		wantPassed int
		wantFailed int
	}{
		{
			name:       "all passed",
			results:    []validateResult{{OK: true}, {OK: true}, {OK: true}},
			wantPassed: 3,
			wantFailed: 0,
		},
		{
			name:       "all failed",
			results:    []validateResult{{OK: false}, {OK: false}},
			wantPassed: 0,
			wantFailed: 2,
		},
		{
			name:       "mixed",
			results:    []validateResult{{OK: true}, {OK: false}, {OK: true}, {OK: false}},
			wantPassed: 2,
			wantFailed: 2,
		},
		{
			name:       "empty",
			results:    []validateResult{},
			wantPassed: 0,
			wantFailed: 0,
		},
		{
			name:       "single passed",
			results:    []validateResult{{OK: true}},
			wantPassed: 1,
			wantFailed: 0,
		},
		{
			name:       "single failed",
			results:    []validateResult{{OK: false}},
			wantPassed: 0,
			wantFailed: 1,
		},
		{
			name: "many results",
			results: []validateResult{
				{OK: true}, {OK: true}, {OK: false}, {OK: true}, {OK: false},
				{OK: true}, {OK: false}, {OK: true}, {OK: true}, {OK: false},
			},
			wantPassed: 6,
			wantFailed: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			passed, failed := summarizeValidationResults(tt.results)
			if passed != tt.wantPassed || failed != tt.wantFailed {
				t.Errorf("summarizeValidationResults() = (%d, %d), want (%d, %d)",
					passed, failed, tt.wantPassed, tt.wantFailed)
			}
		})
	}
}

// ========== validationStatus Tests ==========

func TestValidationStatus(t *testing.T) {
	tests := []struct {
		name     string
		hasError bool
		expected string
	}{
		{
			name:     "no error",
			hasError: false,
			expected: "passed",
		},
		{
			name:     "has error",
			hasError: true,
			expected: "failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validationStatus(tt.hasError)
			if got != tt.expected {
				t.Errorf("validationStatus(%v) = %q, want %q", tt.hasError, got, tt.expected)
			}
		})
	}
}

// ========== renderValidationMarkdown Tests ==========

func TestRenderValidationMarkdown(t *testing.T) {
	tests := []struct {
		name     string
		report   validationReport
		mustHave []string
	}{
		{
			name: "all passed",
			report: validationReport{
				Status:      "passed",
				TotalChecks: 5,
				Passed:      5,
				Failed:      0,
				Results: []validateResult{
					{OK: true, Message: "Check 1 passed"},
					{OK: true, Message: "Check 2 passed"},
				},
			},
			mustHave: []string{
				"# mdpress Validation Report",
				"- Status: passed",
				"- Total checks: 5",
				"- Passed: 5",
				"- Failed: 0",
				"## Results",
				"[PASS] Check 1 passed",
				"[PASS] Check 2 passed",
			},
		},
		{
			name: "with failures",
			report: validationReport{
				Status:      "failed",
				TotalChecks: 3,
				Passed:      2,
				Failed:      1,
				Results: []validateResult{
					{OK: true, Message: "Config found"},
					{OK: false, Message: "File not found"},
					{OK: true, Message: "Valid"},
				},
			},
			mustHave: []string{
				"# mdpress Validation Report",
				"- Status: failed",
				"- Total checks: 3",
				"- Passed: 2",
				"- Failed: 1",
				"[PASS] Config found",
				"[FAIL] File not found",
				"[PASS] Valid",
			},
		},
		{
			name: "no results",
			report: validationReport{
				Status:      "passed",
				TotalChecks: 0,
				Passed:      0,
				Failed:      0,
				Results:     []validateResult{},
			},
			mustHave: []string{
				"# mdpress Validation Report",
				"- Status: passed",
				"- Total checks: 0",
				"## Results",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderValidationMarkdown(tt.report)
			for _, mustHave := range tt.mustHave {
				if !strings.Contains(got, mustHave) {
					t.Errorf("renderValidationMarkdown() missing %q in output:\n%s", mustHave, got)
				}
			}
		})
	}
}

// ========== FlattenChapters Tests ==========

func TestFlattenChapterDefs(t *testing.T) {
	tests := []struct {
		name          string
		chapters      []config.ChapterDef
		expectedCount int
		expectedFiles []string
	}{
		{
			name: "single chapter",
			chapters: []config.ChapterDef{
				{Title: "Chapter 1", File: "ch1.md"},
			},
			expectedCount: 1,
			expectedFiles: []string{"ch1.md"},
		},
		{
			name: "multiple chapters",
			chapters: []config.ChapterDef{
				{Title: "Chapter 1", File: "ch1.md"},
				{Title: "Chapter 2", File: "ch2.md"},
				{Title: "Chapter 3", File: "ch3.md"},
			},
			expectedCount: 3,
			expectedFiles: []string{"ch1.md", "ch2.md", "ch3.md"},
		},
		{
			name: "single level nesting",
			chapters: []config.ChapterDef{
				{
					Title: "Part 1",
					File:  "part1.md",
					Sections: []config.ChapterDef{
						{Title: "Section 1.1", File: "sec1a.md"},
						{Title: "Section 1.2", File: "sec1b.md"},
					},
				},
				{
					Title: "Part 2",
					File:  "part2.md",
				},
			},
			expectedCount: 4,
			expectedFiles: []string{"part1.md", "sec1a.md", "sec1b.md", "part2.md"},
		},
		{
			name: "multi-level nesting",
			chapters: []config.ChapterDef{
				{
					Title: "Part 1",
					File:  "part1.md",
					Sections: []config.ChapterDef{
						{
							Title: "Section 1.1",
							File:  "sec1a.md",
							Sections: []config.ChapterDef{
								{Title: "Subsection 1.1.1", File: "subsec1a1.md"},
							},
						},
					},
				},
			},
			expectedCount: 3,
			expectedFiles: []string{"part1.md", "sec1a.md", "subsec1a1.md"},
		},
		{
			name:          "empty",
			chapters:      []config.ChapterDef{},
			expectedCount: 0,
			expectedFiles: []string{},
		},
		{
			name: "sections only no file",
			chapters: []config.ChapterDef{
				{
					Title: "Part 1",
					File:  "part1.md",
					Sections: []config.ChapterDef{
						{Title: "Section A", File: "sec_a.md"},
						{Title: "Section B", File: "sec_b.md"},
						{Title: "Section C", File: "sec_c.md"},
					},
				},
			},
			expectedCount: 4,
			expectedFiles: []string{"part1.md", "sec_a.md", "sec_b.md", "sec_c.md"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := config.FlattenChapters(tt.chapters)
			if len(got) != tt.expectedCount {
				t.Errorf("config.FlattenChapters(): got %d chapters, want %d", len(got), tt.expectedCount)
			}

			for i, ch := range got {
				if i >= len(tt.expectedFiles) {
					t.Errorf("config.FlattenChapters(): got more chapters than expected")
					break
				}
				if ch.File != tt.expectedFiles[i] {
					t.Errorf("config.FlattenChapters() chapter %d: got file %q, want %q",
						i, ch.File, tt.expectedFiles[i])
				}
			}
		})
	}
}

// ========== Helper Functions ==========

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func intSlicesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestValidateChapterSequenceDetectsGap(t *testing.T) {
	issues := validateChapterSequence([]config.ChapterDef{
		{Title: "1. 简介", File: "ch1.md"},
		{Title: "3. 安装", File: "ch3.md"},
	})
	if len(issues) == 0 {
		t.Fatal("expected sequence gap issue")
	}
}

func TestValidateChapterSequenceAllowsNonNumberedTitles(t *testing.T) {
	issues := validateChapterSequence([]config.ChapterDef{
		{Title: "简介", File: "intro.md"},
		{Title: "安装", File: "install.md"},
	})
	if len(issues) != 0 {
		t.Fatalf("expected no sequence issues, got %+v", issues)
	}
}
