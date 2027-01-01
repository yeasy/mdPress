// preview_site.go builds what `mdpress serve` previews: the site, or the
// language tree beside LANGS.md, with the chapter routes the editor and the
// publish check need.
package build

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/cover"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/internal/renderer"
)

// BuildPreview builds what serve should preview into outputDir: the same
// multi-language tree `build` produces when LANGS.md is present, and the
// ordinary single site otherwise. The preview used to ignore LANGS.md
// entirely, auto-discovering the root as one book — 60 mixed-language sidebar
// links, no sections, no switcher — while the identical directory built
// correctly, so what the author previewed was not what they would ship.
func BuildPreview(ctx context.Context, cfg *config.BookConfig, shared Resources, outputDir string, logger *slog.Logger, editable bool) (built PreviewBuild, err error) {
	if shared.Draft && canDraft(cfg) {
		shared.draft = newPreviewDraft(ctx, outputDir)
		defer func() {
			if err == nil && shared.draft.needed() {
				// The single file waits for the build that replaces the draft.
				built.Draft, built.Standalone = shared.draft, nil
			} else {
				shared.draft.Close()
			}
		}()
	}
	if cfg.LangsFile != "" {
		langs, langsErr, err := projectLanguages(cfg)
		if err != nil {
			return PreviewBuild{}, err
		}
		if langsErr != nil {
			logger.Warn("failed to parse LANGS.md, previewing as a single-language project", slog.Any("error", langsErr))
		} else if len(langs) > 0 {
			if editable && !i18n.HasRoot(langs) {
				return PreviewBuild{}, fmt.Errorf("--edit supports one volume at a time. Preview a language directory directly or select it with --subdir")
			}
			// The language beside LANGS.md is the book being previewed and
			// edited; the others are there to switch to.
			// output.language_paths may publish it in a folder of its own.
			var root PreviewBuild
			build := func() error {
				return buildMultilingualTree(ctx, cfg.BaseDir(), shared, langs, cfg.Output.DefaultLanguage, []string{"site"}, outputDir, logger, func(planned *config.BookConfig, siteDir string) error {
					// The folder it is published in may name its language.
					if !cfg.IsSet("book.language") {
						cfg.Book.Language = planned.Book.Language
					}
					var err error
					own := shared
					own.siteRoot = outputDir
					own.pages = shared.Memory.pagesOf(i18n.RootDir)
					if root, err = buildSiteForServe(ctx, cfg, own, siteDir, logger, editable); err != nil {
						return err
					}
					return root.below(outputDir, siteDir)
				})
			}
			err := build()
			if errors.Is(err, errOtherLinks) {
				shared.Memory.forget()
				err = build()
			}
			return root, err
		}
	}
	shared.pages = shared.Memory.pagesOf(singleSite)
	return buildSiteForServe(ctx, cfg, shared, outputDir, logger, editable)
}

// PreviewMemory is what a running preview knows about the tree it built last:
// one site, or one for each language.
type PreviewMemory struct {
	dir   string
	sites map[string]*output.PageMemory
}

// singleSite is the key of a book without languages. Its pages have no links
// to any, unlike those of the language published at the root.
const singleSite = ""

// NewPreviewMemory returns the memory of a preview that serves dir.
func NewPreviewMemory(dir string) *PreviewMemory {
	return &PreviewMemory{dir: dir, sites: map[string]*output.PageMemory{}}
}

// pagesOf returns the memory of the site published in a folder of the tree.
func (m *PreviewMemory) pagesOf(folder string) *output.PageMemory {
	if m == nil {
		return nil
	}
	if m.sites[folder] == nil {
		m.sites[folder] = &output.PageMemory{Dir: filepath.Join(m.dir, filepath.FromSlash(folder))}
	}
	return m.sites[folder]
}

func (m *PreviewMemory) forget() {
	if m != nil {
		clear(m.sites)
	}
}

// StandaloneRender renders the single-file standalone.html the preview offers
// beside the site.
type StandaloneRender func(ctx context.Context) ([]byte, error)

// PreviewBuild records the chapter routes and deferred HTML export produced by
// a successful single-volume build. A multilingual tree has neither here.
type PreviewBuild struct {
	Standalone    StandaloneRender
	Pages         PreviewPages
	EditablePages map[string]string
	// Draft is set when the pages still have to be finished.
	Draft *PreviewDraft
	// Dir is the book's site below the preview root, "" when it is the root.
	Dir string
}

// below records that the book's site was built into siteDir, a folder of
// outputDir, so its pages are addressed from the preview root.
func (b *PreviewBuild) below(outputDir, siteDir string) error {
	rel, err := filepath.Rel(outputDir, siteDir)
	if err != nil || rel == "." {
		return err
	}
	b.Dir = rel
	prefix := (&url.URL{Path: filepath.ToSlash(rel) + "/"}).EscapedPath()
	for file, page := range b.Pages {
		b.Pages[file] = prefix + page
	}
	return nil
}

// PreviewPages maps a normalized source path to its escaped preview URL path.
type PreviewPages map[string]string

// buildSiteForServe builds the single-language preview site. It assembles the
// book with the same assembleBook the build uses — the preview used to run its
// own chapter loop, which had no glossary page, so every glossary link in the
// preview was dead — and writes the site with file-referenced images.
//
// The standalone HTML needs every image embedded, which used to be done for
// the whole book on every save even though the site itself does not need it.
// It is returned as a function instead, so the caller can produce it off the
// save-to-reload path.
func buildSiteForServe(ctx context.Context, cfg *config.BookConfig, shared Resources, outputDir string, logger *slog.Logger, editable bool) (PreviewBuild, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	orchestrator, err := newBuildOrchestrator(cfg, shared.Trust, logger)
	if err != nil {
		return PreviewBuild{}, fmt.Errorf("failed to create build orchestrator: %w", err)
	}
	// Ensure plugin cleanup runs when the build finishes, matching the build command.
	defer orchestrator.cleanupPlugins()

	book, err := assembleBookWith(ctx, orchestrator, Resources{ReaderEditRanges: editable, draft: shared.draft})
	if err != nil {
		return PreviewBuild{}, fmt.Errorf("failed to process chapters: %w", err)
	}
	if err := checkDownloadSources(cfg, shared.publishedDir(outputDir), book); err != nil {
		return PreviewBuild{}, err
	}
	if err := checkSiteExportPaths(outputDir, cfg, nil); err != nil {
		return PreviewBuild{}, err
	}
	thm := orchestrator.Theme
	customCSS := orchestrator.LoadCustomCSS()

	if err := book.selectAttachments(cfg, true); err != nil {
		return PreviewBuild{}, err
	}
	pageFilenames, err := generateBookSite(cfg, thm, customCSS, outputDir, book.Chapters, book.ChapterFiles, book.ChapterMarkdown, siteOutputMode{live: true, pages: shared.pages, omitStatic: book.omitStatic, draft: shared.draft})
	if err != nil {
		return PreviewBuild{}, fmt.Errorf("failed to generate site output: %w", err)
	}
	pages := make(PreviewPages, len(pageFilenames))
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
		return book.previewHTML(ctx, orchestrator, customCSS)
	}
	if shared.draft != nil {
		shared.draft.take(cfg, book, outputDir, pageFilenames)
	}
	return PreviewBuild{Standalone: render, Pages: pages, EditablePages: editablePages}, nil
}

// RenderPreviewHTML builds a reader copy from the saved chapters. The site's
// background standalone.html may still be from an earlier save and contains
// the editor's source markers. A browser request never runs project plugins
// or chooses a write destination.
func RenderPreviewHTML(ctx context.Context, cfg *config.BookConfig, logger *slog.Logger) ([]byte, error) {
	o, err := newBuildOrchestrator(cfg, newTrustPolicy(false, TrustFlags{NoPlugins: true}), logger)
	if err != nil {
		return nil, err
	}
	defer o.cleanupPlugins()
	book, err := assembleBook(ctx, o)
	if err != nil {
		return nil, err
	}
	if err := book.selectAttachments(cfg, false); err != nil {
		return nil, err
	}
	return book.previewHTML(ctx, o, o.LoadCustomCSS())
}

func (b *builtBook) previewHTML(ctx context.Context, o *buildOrchestrator, css string) ([]byte, error) {
	base := renderer.RenderParts{MathCache: newMathCache(), CustomCSS: css}
	if o.Config.Output.Cover {
		base.CoverHTML = cover.NewCoverGenerator(o.Config.Book, o.Theme).RenderFragment()
	}
	parts, _, err := b.documentParts(ctx, o.Config, o.Logger, []string{"html"}, base)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	html, err := renderStandaloneHTML(o.Config, o.Theme, parts, b.ChapterFiles)
	if err != nil {
		return nil, fmt.Errorf("failed to generate standalone HTML: %w", err)
	}
	return []byte(html), nil
}
