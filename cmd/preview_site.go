// preview_site.go builds what `mdpress serve` previews: the site, or the
// language tree beside LANGS.md, with the chapter routes the editor and the
// publish check need.
package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/pkg/utils"
)

// buildServeOutput builds what serve should preview into outputDir: the same
// multi-language tree `build` produces when LANGS.md is present, and the
// ordinary single site otherwise. The preview used to ignore LANGS.md
// entirely, auto-discovering the root as one book — 60 mixed-language sidebar
// links, no sections, no switcher — while the identical directory built
// correctly, so what the author previewed was not what they would ship.
func buildServeOutput(ctx context.Context, cfg *config.BookConfig, shared buildResources, outputDir string, logger *slog.Logger, editable bool) (previewBuild, error) {
	if cfg.LangsFile != "" {
		langs, langsErr, err := projectLanguages(cfg)
		if err != nil {
			return previewBuild{}, err
		}
		if langsErr != nil {
			logger.Warn("failed to parse LANGS.md, previewing as a single-language project", slog.Any("error", langsErr))
		} else if len(langs) > 0 {
			if editable && !i18n.HasRoot(langs) {
				return previewBuild{}, fmt.Errorf("--edit supports one volume at a time. Preview a language directory directly or select it with --subdir")
			}
			// The language beside LANGS.md is the book being previewed and
			// edited; the others are there to switch to.
			// output.language_paths may publish it in a folder of its own.
			var root previewBuild
			err := buildMultilingualTree(ctx, cfg.BaseDir(), shared, langs, cfg.Output.DefaultLanguage, []string{"site"}, outputDir, logger, func(planned *config.BookConfig, siteDir string) error {
				// The folder it is published in may name its language.
				if !cfg.IsSet("book.language") {
					cfg.Book.Language = planned.Book.Language
				}
				var err error
				if root, err = buildSiteForServe(ctx, cfg, shared.Trust, siteDir, logger, editable); err != nil {
					return err
				}
				return root.below(outputDir, siteDir)
			})
			return root, err
		}
	}
	return buildSiteForServe(ctx, cfg, shared.Trust, outputDir, logger, editable)
}

// standaloneRender renders the single-file standalone.html the preview offers
// beside the site.
type standaloneRender func(ctx context.Context) ([]byte, error)

// previewBuild records the chapter routes and deferred HTML export produced by
// a successful single-volume build. A multilingual tree has neither here.
type previewBuild struct {
	standalone    standaloneRender
	pages         previewPages
	editablePages map[string]string
	// dir is the book's site below the preview root, "" when it is the root.
	dir string
}

// below records that the book's site was built into siteDir, a folder of
// outputDir, so its pages are addressed from the preview root.
func (b *previewBuild) below(outputDir, siteDir string) error {
	rel, err := filepath.Rel(outputDir, siteDir)
	if err != nil || rel == "." {
		return err
	}
	b.dir = rel
	prefix := (&url.URL{Path: filepath.ToSlash(rel) + "/"}).EscapedPath()
	for file, page := range b.pages {
		b.pages[file] = prefix + page
	}
	return nil
}

// previewPages maps a normalized source path to its escaped preview URL path.
type previewPages map[string]string

// buildSiteForServe builds the single-language preview site. It assembles the
// book with the same assembleBook the build uses — the preview used to run its
// own chapter loop, which had no glossary page, so every glossary link in the
// preview was dead — and writes the site with file-referenced images.
//
// The standalone HTML needs every image embedded, which used to be done for
// the whole book on every save even though the site itself does not need it.
// It is returned as a function instead, so the caller can produce it off the
// save-to-reload path.
func buildSiteForServe(ctx context.Context, cfg *config.BookConfig, trust trustPolicy, outputDir string, logger *slog.Logger, editable bool) (previewBuild, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	orchestrator, err := newBuildOrchestrator(cfg, trust, logger)
	if err != nil {
		return previewBuild{}, fmt.Errorf("failed to create build orchestrator: %w", err)
	}
	// Ensure plugin cleanup runs when the build finishes, matching the build command.
	defer orchestrator.cleanupPlugins()

	book, err := assembleBookWith(ctx, orchestrator, buildResources{ReaderEditRanges: editable})
	if err != nil {
		return previewBuild{}, fmt.Errorf("failed to process chapters: %w", err)
	}
	thm := orchestrator.Theme
	customCSS := orchestrator.LoadCustomCSS()

	pageFilenames, err := generateBookSite(cfg, thm, customCSS, outputDir, book.Chapters, book.ChapterFiles, book.ChapterMarkdown, siteOutputMode{live: true})
	if err != nil {
		return previewBuild{}, fmt.Errorf("failed to generate site output: %w", err)
	}
	pages := make(previewPages, len(pageFilenames))
	editablePages := make(map[string]string)
	for i, page := range pageFilenames {
		if file := book.ChapterFiles[i]; file != "" {
			pages[linkrewrite.NormalizePath(file)] = (&url.URL{Path: page}).EscapedPath()
			if editable {
				editablePages[page] = filepath.FromSlash(file)
			}
		}
	}
	logger.Info("Site build completed", slog.String("output", outputDir))

	render := func(ctx context.Context) ([]byte, error) {
		parts, _, err := book.documentParts(ctx, cfg, logger, []string{"html"}, renderer.RenderParts{CustomCSS: customCSS})
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// The background download shares the preview's typeset formulas even
		// when the surrounding links and image URLs differ.
		if !utils.CacheDisabled() {
			parts.MathCache = &previewMathCache{}
		}
		html, err := renderStandaloneHTML(cfg, thm, parts, book.ChapterFiles)
		if err != nil {
			return nil, fmt.Errorf("failed to generate standalone HTML: %w", err)
		}
		return []byte(html), nil
	}
	return previewBuild{standalone: render, pages: pages, editablePages: editablePages}, nil
}
