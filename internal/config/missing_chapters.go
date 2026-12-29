package config

import (
	"context"
	"fmt"
	"path/filepath"
)

type missingChaptersKey struct{}

type chapterPolicy uint8

const (
	skipMissing chapterPolicy = iota + 1
	reviewMissing
)

// WithMissingChapters lets Discover open a SUMMARY.md book whose entries
// point at posts that were deleted or renamed: those entries are left out
// and listed in MissingChapters, and the rest of the book still opens. The
// reader, the live preview and the desktop's outline tools use it; exports
// and validation keep failing on a missing chapter.
func WithMissingChapters(ctx context.Context) context.Context {
	return context.WithValue(ctx, missingChaptersKey{}, skipMissing)
}

// WithChapterReview lets an export plan report every stale outline entry
// even when none of the listed files can be opened. It never renders a book.
func WithChapterReview(ctx context.Context) context.Context {
	return context.WithValue(ctx, missingChaptersKey{}, reviewMissing)
}

func chapterPolicyFor(ctx context.Context) chapterPolicy {
	policy, _ := ctx.Value(missingChaptersKey{}).(chapterPolicy)
	return policy
}

func (c *BookConfig) setSummary(path string) error {
	chapters, err := ParseSummary(path)
	if err != nil {
		return fmt.Errorf("failed to parse %s: %w", filepath.Base(path), err)
	}
	c.Chapters, c.MissingChapters = chapters, nil
	c.SummaryFile, c.OutlineFile = path, path
	return nil
}

// validateOutline checks every entry before pruning anything. A missing
// parent must not hide a malformed child, an invalid path or excessive depth.
// Only a review may report an outline with no readable chapters.
func (c *BookConfig) validateOutline(ctx context.Context) error {
	policy := chapterPolicyFor(ctx)
	if policy != reviewMissing && (policy != skipMissing || c.SummaryFile == "") {
		return c.Validate()
	}
	missing := make(map[string]bool)
	if err := c.validate(missing); err != nil {
		return err
	}
	if len(missing) > 0 {
		c.dropMissingChapters(missing)
		if policy != reviewMissing && len(c.Chapters) == 0 {
			return c.Validate()
		}
	}
	return nil
}

// dropMissingChapters removes entries whose file is gone. An entry's own
// sections stay in its place, and a group heading it carried moves to the
// next entry, so one missing post hides nothing else.
func (c *BookConfig) dropMissingChapters(missing map[string]bool) {
	var walk func([]ChapterDef) []ChapterDef
	walk = func(chapters []ChapterDef) []ChapterDef {
		kept := make([]ChapterDef, 0, len(chapters))
		pending := ""
		for _, ch := range chapters {
			ch.Sections = walk(ch.Sections)
			if missing[ch.File] {
				c.MissingChapters = append(c.MissingChapters, ChapterDef{Title: ch.Title, File: ch.File})
				if ch.Section != "" && pending == "" {
					pending = ch.Section
				}
				for _, section := range ch.Sections {
					if pending != "" && section.Section == "" {
						section.Section, pending = pending, ""
					}
					kept = append(kept, section)
				}
				continue
			}
			if pending != "" && ch.Section == "" {
				ch.Section = pending
			}
			pending = ""
			kept = append(kept, ch)
		}
		return kept
	}
	c.Chapters = walk(c.Chapters)
}
