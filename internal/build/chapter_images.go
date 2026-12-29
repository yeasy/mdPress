// chapter_images.go turns the file-referenced chapter images the pipeline
// produces into the form a single document needs: embedded for the
// self-contained HTML, served from the book root for the PDF.
package build

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/pkg/utils"
)

// embedChapterImages returns a copy of chapters with every local image
// embedded as a data URI, resolved against the chapter's own directory and
// bounded by the book root exactly as the pipeline resolved it. Remote images
// were already inlined by the pipeline, and chapters without a source file
// (the glossary appendix) are left alone.
func embedChapterImages(ctx context.Context, cfg *config.BookConfig, chapters []renderer.ChapterHTML, chapterFiles []string, logger *slog.Logger) ([]renderer.ChapterHTML, error) {
	return rewriteChapterImages(ctx, cfg, chapters, chapterFiles, defaultEmbeddedChapterImageOptions(), logger)
}

// pdfAssetChapterImages returns a copy of chapters whose local images point
// at the PDF generator's local server (pdf.AssetURLPrefix, served from the
// book root with pdf.WithAssetRoot) instead of being embedded.
//
// Chrome then loads each file once. Embedding made every reference carry its
// own base64 copy, 4/3 the size of the file, through the chapter HTML, the
// assembled document, the served page and Chrome's DOM. SVGs with CJK text
// are still inlined so they pick up the PDF's fonts, and remote images were
// already inlined by the pipeline.
func pdfAssetChapterImages(ctx context.Context, cfg *config.BookConfig, chapters []renderer.ChapterHTML, chapterFiles []string, logger *slog.Logger) ([]renderer.ChapterHTML, error) {
	options := defaultEmbeddedChapterImageOptions()
	options.EmbedLocalAsBase64 = false
	options.LocalURLPrefix = pdf.AssetURLPrefix
	return rewriteChapterImages(ctx, cfg, chapters, chapterFiles, options, logger)
}

// imageRoot bounds the images a book may use: its own folder or, for one
// language of a multi-language project, the folder of the LANGS.md that lists
// it. The languages can then share pictures kept beside LANGS.md.
func imageRoot(cfg *config.BookConfig) string {
	base := cfg.BaseDir()
	dir, err := filepath.Abs(base)
	if err != nil {
		return base
	}
	for parent := filepath.Dir(dir); parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
		list := filepath.Join(parent, "LANGS.md")
		if !config.IsAutomaticMarkdown(list) {
			continue
		}
		languages, err := i18n.ParseLangsFile(list)
		if err != nil {
			return base
		}
		for _, language := range languages {
			if filepath.Join(parent, filepath.FromSlash(language.Dir)) == dir {
				return parent
			}
		}
		return base
	}
	return base
}

// rewriteChapterImages runs one image pass over a copy of chapters with the
// given options, resolving each chapter's images against its own directory
// and bounding them by the book root, exactly as the pipeline resolved them.
// Chapters without a source file (the glossary appendix) are left alone.
func rewriteChapterImages(ctx context.Context, cfg *config.BookConfig, chapters []renderer.ChapterHTML, chapterFiles []string, options utils.ImageProcessingOptions, logger *slog.Logger) ([]renderer.ChapterHTML, error) {
	options.ContainmentRoot = imageRoot(cfg)
	options.BookDir = cfg.BaseDir()
	options.Context = ctx
	options.Logger = logger
	// The chapter pipeline already reported every image it could not find;
	// this pass must not report each one again.
	options.QuietUnresolved = true

	out := slices.Clone(chapters)
	sem := make(chan struct{}, computeMaxConcurrency(0))
	var wg sync.WaitGroup
	for i := range out {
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
			content, err := utils.ProcessImagesWithOptions(out[i].Content, chapterDir, options)
			if err != nil {
				if logger != nil {
					logger.Warn("failed to process chapter images", slog.String("file", chapterFiles[i]), slog.Any("error", err))
				}
				return
			}
			out[i].Content = content
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
