package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
)

// A GitBook tag outside code reaches the reader as literal text. The build
// warned about it while validate stayed silent, so `validate --strict` passed
// a manual whose mis-nested fences had left one exposed. Inside a correctly
// nested fence it is documentation and stays silent.
func TestValidateWarnsAboutExposedGitBookTags(t *testing.T) {
	dir := t.TempDir()
	body := "# One\n\n{% hint style=\"info\" %}\nexposed\n{% endhint %}\n\n" +
		"````markdown\n```bash\nx\n```\n{% hint style=\"danger\" %}\n````\n"
	if err := os.WriteFile(filepath.Join(dir, "one.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.BookConfig{}
	cfg.SetBaseDir(dir)
	cfg.Book.Title = "T"
	cfg.Chapters = []config.ChapterDef{{Title: "One", File: "one.md"}}

	_, warnings, _, err := validateChapterContentAndSequence(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var tags []string
	for _, w := range warnings {
		if strings.Contains(w, "GitBook tag") {
			tags = append(tags, w)
		}
	}
	if len(tags) != 1 || !strings.Contains(tags[0], "one.md at 3:1") {
		t.Errorf("want one GitBook-tag warning at one.md:3, got %q", tags)
	}
}

// A short SUMMARY label over a longer page heading is the normal shape of a
// docs site. validate accepts it; the build must not warn about it either.
func TestBuildDoesNotWarnAboutSummaryLabels(t *testing.T) {
	warnings := validateBookTitleConsistency([]chapterHeadingRecord{
		{File: "faq.md", SummaryTitle: "FAQ", Heading: markdown.HeadingInfo{Text: "Frequently Asked Questions", Line: 1, Column: 1}},
	})
	for _, w := range warnings {
		if w.Diagnostic.Rule == "book-title-mismatch" {
			t.Errorf("unexpected label warning: %+v", w)
		}
	}
}
