// chapter_images.go turns the file-referenced chapter images the pipeline
// produces into the embedded form a single self-contained document needs.
package cmd

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/pkg/utils"
)

// embedChapterImages returns a copy of chapters with every local image
// embedded as a data URI, resolved against the chapter's own directory and
// bounded by the book root exactly as the pipeline resolved it. Remote images
// were already inlined by the pipeline, and chapters without a source file
// (the glossary appendix) are left alone.
func embedChapterImages(ctx context.Context, cfg *config.BookConfig, chapters []renderer.ChapterHTML, chapterFiles []string, logger *slog.Logger) ([]renderer.ChapterHTML, error) {
	options := defaultEmbeddedChapterImageOptions()
	options.ContainmentRoot = cfg.BaseDir()
	options.Context = ctx
	options.Logger = logger
	// The chapter pipeline already reported every image it could not find;
	// this pass must not report each one again.
	options.QuietUnresolved = true

	embedded := slices.Clone(chapters)
	sem := make(chan struct{}, computeMaxConcurrency(0))
	var wg sync.WaitGroup
	for i := range embedded {
		if i >= len(chapterFiles) || chapterFiles[i] == "" {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			chapterDir := filepath.Dir(cfg.ResolvePath(chapterFiles[i]))
			content, err := utils.ProcessImagesWithOptions(embedded[i].Content, chapterDir, options)
			if err != nil {
				if logger != nil {
					logger.Warn("failed to embed chapter images", slog.String("file", chapterFiles[i]), slog.Any("error", err))
				}
				return
			}
			embedded[i].Content = content
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return embedded, nil
}
