package cmd

import (
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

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
