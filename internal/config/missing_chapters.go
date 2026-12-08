package config

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

type missingChaptersKey struct{}

// WithMissingChapters lets Discover open a SUMMARY.md book whose entries
// point at posts that were deleted or renamed: those entries are left out
// and listed in MissingChapters, and the rest of the book still opens. The
// reader, the live preview and the desktop's outline tools use it; exports
// and validation keep failing on a missing chapter.
func WithMissingChapters(ctx context.Context) context.Context {
	return context.WithValue(ctx, missingChaptersKey{}, true)
}

func allowsMissingChapters(ctx context.Context) bool {
	allowed, _ := ctx.Value(missingChaptersKey{}).(bool)
	return allowed
}

// dropMissingChapters removes entries whose file is gone. An entry's own
// sections stay in its place, and a group heading it carried moves to the
// next entry, so one missing post hides nothing else.
func (c *BookConfig) dropMissingChapters() {
	var walk func([]ChapterDef) []ChapterDef
	walk = func(chapters []ChapterDef) []ChapterDef {
		kept := make([]ChapterDef, 0, len(chapters))
		pending := ""
		for _, ch := range chapters {
			ch.Sections = walk(ch.Sections)
			if ch.File != "" && !filepath.IsAbs(ch.File) {
				if _, err := os.Stat(c.ResolvePath(ch.File)); errors.Is(err, fs.ErrNotExist) {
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
