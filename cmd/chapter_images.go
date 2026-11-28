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

// unresolvedImageMessage is the warning utils.ProcessImagesWithOptions logs
// for an image it cannot find. The chapter pipeline already reported each
// one, so the embedding pass suppresses it rather than repeating it.
const unresolvedImageMessage = "Image reference could not be resolved; it will be broken in the output"

// embedChapterImages returns a copy of chapters with every local image
// embedded as a data URI, resolved against the chapter's own directory and
// bounded by the book root exactly as the pipeline resolved it. Remote images
// were already inlined by the pipeline, and chapters without a source file
// (the glossary appendix) are left alone.
func embedChapterImages(ctx context.Context, cfg *config.BookConfig, chapters []renderer.ChapterHTML, chapterFiles []string, logger *slog.Logger) ([]renderer.ChapterHTML, error) {
	options := defaultEmbeddedChapterImageOptions()
	options.ContainmentRoot = cfg.BaseDir()
	if logger != nil {
		options.Logger = slog.New(dropMessagesHandler{Handler: logger.Handler(), drop: unresolvedImageMessage})
	}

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

// dropMessagesHandler is a slog.Handler that discards records with one
// specific message and passes everything else through.
type dropMessagesHandler struct {
	slog.Handler
	drop string
}

func (h dropMessagesHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == h.drop {
		return nil
	}
	return h.Handler.Handle(ctx, r)
}

func (h dropMessagesHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return dropMessagesHandler{Handler: h.Handler.WithAttrs(attrs), drop: h.drop}
}

func (h dropMessagesHandler) WithGroup(name string) slog.Handler {
	return dropMessagesHandler{Handler: h.Handler.WithGroup(name), drop: h.drop}
}
