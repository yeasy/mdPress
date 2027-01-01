package build

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/cover"
	"github.com/yeasy/mdpress/internal/crossref"
	"github.com/yeasy/mdpress/internal/exportrecord"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/mermaid"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/plugin"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/toc"
	"github.com/yeasy/mdpress/pkg/utils"
)

// The glossary appendix mdPress synthesizes from GLOSSARY.md. It is not a
// chapter in the config, so every consumer that walks the chapter list or the
// heading list has to be told about it explicitly.
const (
	glossaryChapterTitle = "Glossary"
	glossaryChapterID    = linkrewrite.GlossaryChapterID
)

func loadCustomCSS(cfg *config.BookConfig, logger *slog.Logger) string {
	if cfg.Style.CustomCSS == "" {
		return ""
	}
	cssPath := cfg.ResolvePath(cfg.Style.CustomCSS)

	// Limit custom CSS file size to 1MB to prevent excessive memory usage.
	const maxCustomCSSSize = 1 * 1024 * 1024
	info, err := os.Stat(cssPath)
	if err != nil {
		logger.Warn("failed to stat custom CSS file, falling back to default theme styles",
			slog.String("path", cssPath),
			slog.Any("error", err))
		return ""
	}
	if info.Size() > int64(maxCustomCSSSize) {
		logger.Warn("custom CSS file exceeds 1MB size limit, ignoring",
			slog.String("path", cssPath),
			slog.Int64("size", info.Size()))
		return ""
	}

	cssData, err := utils.ReadFile(cssPath)
	if err != nil {
		logger.Warn("failed to load custom CSS, falling back to default theme styles",
			slog.String("path", cssPath),
			slog.Any("error", err))
		return ""
	}
	logger.Debug("Loaded custom CSS", slog.String("path", cssPath))
	return string(cssData)
}

// errBuildCanceled ends a build that the user interrupted. Ctrl+C used to be
// swallowed: the root command installs a signal handler, which stops Go's
// default "die on SIGINT" behavior, but no build stage ever looked at the
// resulting context. The build ran to completion, printed its success summary
// and exited 0 — so scripts and CI treated an interrupted build as a good one.
var errBuildCanceled = errors.New("build canceled")

// buildCanceled reports errBuildCanceled once ctx is done, and nil otherwise.
// Call it between build stages so an interrupt takes effect at the next
// boundary instead of at the end of the build.
func buildCanceled(ctx context.Context) error {
	err := ctx.Err()
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return errBuildCanceled
	default:
		return fmt.Errorf("%w: %w", errBuildCanceled, err)
	}
}

// outputFileState is what a build output looked like before the formats were
// written: whether it existed and, if so, which file it was.
type outputFileState struct {
	info os.FileInfo // nil when the file did not exist
}

// outputSnapshot maps each requested format to the state of the file it
// writes (the site's index.html for "site"), taken before any format runs. It
// is how a canceled build tells the partial output it wrote itself from a file
// a previous build left behind.
type outputSnapshot map[string]outputFileState

// snapshotBuildOutputs records the current state of every output formats
// would write.
func snapshotBuildOutputs(baseOutput, siteDir string, formats []string) outputSnapshot {
	snapshot := make(outputSnapshot, len(formats))
	for format, path := range PredictedOutputPaths(baseOutput, siteDir, formats) {
		info, err := os.Stat(path)
		if err != nil {
			info = nil
		}
		snapshot[format] = outputFileState{info: info}
	}
	return snapshot
}

// changedSince reports whether path is no longer the file recorded in before:
// it was created, replaced or rewritten after the snapshot.
func (before outputFileState) changedSince(path string) bool {
	now, err := os.Stat(path)
	if err != nil {
		return false // nothing there now, so nothing of ours to remove
	}
	if before.info == nil {
		return true
	}
	return !os.SameFile(before.info, now) || !before.info.ModTime().Equal(now.ModTime()) || before.info.Size() != now.Size()
}

// cleanUpCanceledBuild handles the outputs of a build interrupted during the
// output stage and returns the formats that finished.
//
// A format whose builder completed wrote its output atomically before the
// interrupt arrived; that file is complete and current, so it is kept and the
// user is told so. Deleting it, as this used to, threw away finished work and
// left the user guessing which files on disk were good.
//
// A format that did not complete is removed only when the canceled build
// itself wrote to its path: a partial file looks current to make, to a deploy
// step and to the reader. A file a previous build left untouched is kept.
// Directory outputs (the "site" format) are reported instead of deleted: the
// site may be generated in place in a directory mdpress does not own.
func cleanUpCanceledBuild(baseOutput, siteDir string, outcomes []formatOutcome, before outputSnapshot, logger *slog.Logger) []string {
	finished := make(map[string]bool, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.Err == nil {
			finished[outcome.Format] = true
		}
	}

	var completed []string
	for _, format := range []string{"pdf", "html", "site", "epub", "typst"} {
		state, requested := before[format]
		if !requested {
			continue
		}
		if finished[format] {
			completed = append(completed, format)
			continue
		}
		path := PredictedOutputPaths(baseOutput, siteDir, []string{format})[format]
		if !state.changedSince(path) {
			continue
		}
		if format == "site" {
			logger.Warn("build canceled while the site was being written; it may be incomplete",
				slog.String("dir", filepath.Dir(path)))
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			logger.Warn("failed to remove the partial output of a canceled build",
				slog.String("path", path), slog.Any("error", err))
			continue
		}
		logger.Info("removed the partial output of a canceled build", slog.String("path", path))
	}
	return completed
}

// printCanceledBuildOutputs tells the user which outputs a canceled build
// finished, so they know which files on disk are current.
func printCanceledBuildOutputs(baseOutput, siteDir string, completed []string) {
	if len(completed) == 0 {
		return
	}
	fmt.Println()
	fmt.Println("  Build canceled; these formats had already finished and were kept:")
	printBuildOutputs(baseOutput, siteDir, completed)
}

func executeBuildForConfig(ctx context.Context, cfg *config.BookConfig, shared Resources, formats []string, outputOverride, siteDir string, logger *slog.Logger) error {
	baseOutput, err := ResolveBaseOutput(cfg, outputOverride)
	if err != nil {
		return fmt.Errorf("resolve output path: %w", err)
	}
	paths := PredictedOutputPaths(baseOutput, siteDir, formats)
	if err := checkOutputPaths(paths, cfg); err != nil {
		return err
	}
	if err := shared.Run.checkSharedSite(paths, cfg, logger); err != nil {
		return err
	}
	if shared.Run.PlanOnly {
		if err := checkPlannedSources(paths, cfg); err != nil {
			return err
		}
	}
	if shared.Run.PlanOnly || (!shared.Run.Quiet && len(paths) > 1) {
		printOutputPaths("Planned", paths)
	}
	if shared.Run.PlanOnly {
		return nil
	}
	return executeBuildWithResources(ctx, cfg, formats, baseOutput, siteDir, logger, shared)
}

func (run RunSettings) checkSharedSite(paths map[string]string, cfg *config.BookConfig, logger *slog.Logger) error {
	if run.UnspecifiedOutput {
		return nil
	}
	message, blocked := SharedSiteIssue(paths, cfg, run.Delivery.Strict)
	if blocked && !run.Delivery.JSON {
		return errors.New(message)
	}
	if message != "" && !run.Quiet {
		logger.Warn(message)
	}
	return nil
}

// RunSettings are the switches of one command that change how a build
// reports its progress and what it publishes. The zero value builds and
// reports normally.
type RunSettings struct {
	// Desktop review may run before the user has chosen a destination.
	UnspecifiedOutput bool
	Delivery          Delivery
	// Quiet turns off progress lines and the planned output paths.
	Quiet bool
	// Verbose lists every chapter issue instead of summarizing them.
	Verbose bool
	// PlanOnly prints the output paths and stops before rendering.
	PlanOnly bool
	// ReadingPreview builds the desktop reader's preview: local attachment
	// failures are not fatal, and sources carry edit ranges.
	ReadingPreview bool
	// ReadingFile is the one Markdown file a reading preview shows, if any.
	ReadingFile string
}

// Resources holds caller-supplied build resources and preview settings.
type Resources struct {
	printDiagrams *mermaid.PrintLayout
	// PDFBrowser, when set, is the Chrome every PDF is printed in instead of
	// one started per PDF. The caller owns it.
	PDFBrowser *pdf.Browser
	// Memory, when set, lets a rebuilt preview take over the pages that stay
	// the same. The caller keeps it from one build to the next.
	Memory           *PreviewMemory
	pages            *output.PageMemory // Memory's part for the site being built.
	siteRoot         string             // The entire published tree, including other languages.
	staged           bool               // Only announce multilingual outputs after the complete site is installed.
	projectDir       string             // Selected folder, including books rooted in a nested docs_dir.
	ReaderEditRanges bool
	// Draft lets BuildPreview leave out what takes long; see PreviewDraft.
	Draft bool
	draft *PreviewDraft
	// Trust is what the book may run or render; see TrustPolicy.
	Trust TrustPolicy
	// Run holds the command's reporting and preview switches.
	Run RunSettings
}

func (r Resources) publishedDir(dir string) string {
	if r.Memory != nil && r.Memory.dir != "" {
		return r.Memory.dir
	}
	if r.siteRoot != "" {
		return r.siteRoot
	}
	return dir
}

// executeBuildWithResources is executeBuildForConfig with shared resources.
func executeBuildWithResources(ctx context.Context, cfg *config.BookConfig, formats []string, baseOutput, siteDir string, logger *slog.Logger, shared Resources) error {
	logger.Info("configuration loaded",
		slog.String("title", cfg.Book.Title),
		slog.String("author", cfg.Book.Author),
		slog.String("base_dir", cfg.BaseDir()),
		slog.Int("chapters", len(cfg.Chapters)))

	progress := utils.NewProgressTracker(5)
	// --quiet promises "only output errors"; the per-format summary printed
	// after the build survives it deliberately.
	progress.SetSilent(shared.Run.Quiet)

	if err := buildCanceled(ctx); err != nil {
		return err
	}

	progress.Start("Initializing theme system")
	orchestrator, err := newBuildOrchestrator(cfg, shared.Trust, logger)
	if errors.Is(err, errPluginLoad) {
		return fmt.Errorf("initialize build: %w, or build with --no-plugins to skip every plugin", err)
	}
	if err != nil {
		return fmt.Errorf("initialize build: %w", err)
	}
	// Ensure plugin resources are released even on build failure.
	defer orchestrator.cleanupPlugins()
	progress.DoneWithDetail(orchestrator.Theme.Name)

	customCSS := orchestrator.LoadCustomCSS()

	// Shared metadata map for inter-plugin and inter-phase communication.
	pluginMeta := make(map[string]any)
	// hook runs one phase and returns the content the plugins leave. Format
	// builders run in parallel and call it from after_render, so calls are
	// serialized: plugins and the shared metadata see one phase at a time.
	var hookMu sync.Mutex
	hook := func(hookCtx plugin.HookContext) string {
		hookMu.Lock()
		defer hookMu.Unlock()
		hookCtx.Context = ctx
		hookCtx.Config = cfg
		hookCtx.Metadata = pluginMeta
		return RunPluginHook(orchestrator.PluginManager, &hookCtx, logger)
	}

	// Invoke the BeforeBuild hook so plugins can do pre-build setup work.
	hook(plugin.HookContext{Phase: plugin.PhaseBeforeBuild})

	progress.Start(fmt.Sprintf("Parsing chapters (%d top-level)", len(cfg.Chapters)))
	if ContainsFormat(formats, "pdf") {
		shared.printDiagrams = mermaid.NewPrintLayout(renderer.DiagramBoxMM(cfg))
	}
	book, err := assembleBookWith(ctx, orchestrator, shared)
	if err != nil {
		progress.Fail()
		return buildCanceledOr(ctx, err)
	}
	outputs := PredictedOutputPaths(baseOutput, siteDir, formats)
	var siteRoot string
	if index := outputs["site"]; index != "" {
		siteRoot = shared.publishedDir(filepath.Dir(index))
	}
	if err := checkDownloadSources(cfg, siteRoot, book, outputs); err != nil {
		progress.Fail()
		return err
	}
	if !shared.Run.ReadingPreview {
		if err := book.selectAttachments(cfg, siteRoot != ""); err != nil {
			progress.Fail()
			return err
		}
	}
	progress.DoneWithDetail(fmt.Sprintf("%d chapters", book.authoredChapterCount()))
	if len(book.Issues) > 0 {
		reportBuildIssues(logger, book.Issues, shared.Run.Verbose)
	}

	if err := buildCanceled(ctx); err != nil {
		return err
	}

	progress.Start("Generating cover and TOC")
	var coverHTML string
	if cfg.Output.Cover {
		coverHTML = cover.NewCoverGenerator(cfg.Book, orchestrator.Theme).RenderFragment()
	}
	tocHTML := renderBookTOC(cfg, book.AllHeadings, book.HasGlossary, logger)
	warnTOCSettingsIgnored(cfg, formats, logger)
	progress.Done()

	if err := buildCanceled(ctx); err != nil {
		return err
	}

	progress.Start("Assembling HTML")

	// before_render receives the cover page before any document is
	// assembled, and what it returns is the cover every format uses.
	defaultCover := coverHTML
	coverHTML = hook(plugin.HookContext{Phase: plugin.PhaseBeforeRender, Content: coverHTML})

	singlePageParts, pdfParts, err := book.documentParts(ctx, cfg, logger, formats, renderer.RenderParts{
		MathCache: newMathCache(),
		CoverHTML: coverHTML,
		TOCHTML:   tocHTML,
		CustomCSS: customCSS,
	})
	if err != nil {
		progress.Fail()
		return buildCanceledOr(ctx, err)
	}

	progress.Done()

	if err := buildCanceled(ctx); err != nil {
		return err
	}

	if replace := shared.printDiagrams.Replacer(); replace != nil {
		for i, ch := range pdfParts.ChaptersHTML {
			if strings.Contains(ch.Content, "mermaid-diagram") {
				pdfParts.ChaptersHTML[i].Content = replace.Replace(ch.Content)
			}
		}
	}
	book.applyPDFCover(cfg, pdfParts, defaultCover)

	progress.Start(fmt.Sprintf("Generating output (%s)", strings.Join(formats, ", ")))

	buildCtx := &buildContext{
		Config:          cfg,
		Theme:           orchestrator.Theme,
		SinglePageParts: singlePageParts,
		PDFParts:        pdfParts,
		ChaptersHTML:    book.Chapters,
		ChapterFiles:    book.ChapterFiles,
		ChapterMarkdown: book.ChapterMarkdown,
		omitStatic:      book.omitStatic,
		draft:           shared.draft,
		References:      book.References,
		CustomCSS:       customCSS,
		SiteDir:         siteDir,
		// Any format other than the site itself writes its file into the base
		// output directory, which is what makes an in-place site build
		// necessary there.
		SharesOutputDir: len(formats) > 1,
		staged:          shared.staged,
		Strict:          shared.Run.Delivery.Strict,
		ReadingPreview:  shared.Run.ReadingPreview,
		Provisional:     shared.Run.ReadingPreview && book.provisional(),
		Trust:           orchestrator.Trust,
		Logger:          logger,
		pages:           shared.pages,
		PDFBrowser:      shared.PDFBrowser,
		// after_render receives each single-document format (html, pdf) as
		// the complete HTML document, and what it returns is written or
		// printed.
		AfterRender: func(format, document string) string {
			return hook(plugin.HookContext{Phase: plugin.PhaseAfterRender, Content: document, OutputFormat: format})
		},
	}
	if err := writeBuildOutputs(ctx, buildCtx, baseOutput, formats, progress, logger); err != nil {
		return err
	}

	// after_build runs once for each format written, with its path: the file,
	// or for the site its directory.
	for _, format := range formats {
		path := outputs[format]
		if format == "site" {
			path = filepath.Dir(path)
		}
		hook(plugin.HookContext{Phase: plugin.PhaseAfterBuild, OutputPath: path, OutputFormat: format})
	}
	// The multilingual publisher rewrites these bytes before recording them.
	if shared.projectDir != "" && shared.siteRoot == "" && !shared.Run.ReadingPreview {
		var pages []string
		if outputs["site"] != "" && filepath.Base(siteRoot) != "_book" {
			pages = sitePageFilenames(book.ChapterFiles)
		}
		exportrecord.Remember(shared.projectDir, outputs, pages...)
	}

	progress.Done()
	progress.Finish()

	// The generated locations are a build result, not progress chatter, so
	// they are printed even in --quiet mode.
	if !shared.staged {
		printBuildOutputs(baseOutput, siteDir, formats)
	}
	return nil
}

// builtBook is the processed book every output format is generated from: the
// authored chapters in reading order followed by the synthesized glossary
// appendix. Local images are still file references; see
// documentParts for the self-contained form.
type builtBook struct {
	omitStatic map[string]bool
	// Chapters, ChapterFiles and ChapterMarkdown are aligned by index. The
	// glossary appendix has no source file, so its ChapterFiles entry is "".
	Chapters        []renderer.ChapterHTML
	ChapterFiles    []string
	ChapterMarkdown []string
	// AllHeadings contains chapter roots and body headings for the printed TOC. The
	// glossary appendix is not in it; see tocHeadingsForBook.
	AllHeadings []toc.HeadingInfo
	// References is the book's cross-reference index, for formats that are
	// not made from the chapters' HTML (Typst).
	References *crossref.Resolver
	Issues     []projectIssue
	// HasGlossary reports whether the last chapter is the synthesized
	// glossary appendix.
	HasGlossary bool
}

// assembleBook runs the chapter pipeline once and appends the glossary
// appendix. build and serve both use it, so the preview publishes the same
// chapters as the build.
//
// The pipeline runs exactly once whatever formats are requested. It used to
// run a second time for the PDF whenever the PDF was built together with
// another format — with image options identical to the first pass — which
// doubled the chapter stage and fired every plugin's AfterParse hook twice.
// Only image embedding differs between formats, and that is a cheap
// post-processing step (documentParts).
func assembleBook(ctx context.Context, orchestrator *buildOrchestrator) (*builtBook, error) {
	return assembleBookWith(ctx, orchestrator, Resources{})
}

// assembleBookWith is assembleBook with resources shared across the books of
// one build: Mermaid diagrams are drawn in the shared Chrome when there is
// one.
func assembleBookWith(ctx context.Context, orchestrator *buildOrchestrator, shared Resources) (*builtBook, error) {
	// Local images stay file references here: the site and ePub copy the
	// files they reference, and inlining them only to decode them again costs
	// memory proportional to (images x references).
	imageOptions := fileRefChapterImageOptions()
	result, err := orchestrator.ProcessChaptersWithOptions(ctx, chapterPipelineOptions{
		ImageOptions:     &imageOptions,
		Browser:          shared.PDFBrowser,
		PrintDiagrams:    shared.printDiagrams,
		Draft:            shared.draft,
		ReaderEditRanges: shared.ReaderEditRanges || (shared.Run.ReadingPreview && shared.Run.ReadingFile == ""),
	})
	if err != nil {
		return nil, fmt.Errorf("process chapters: %w", err)
	}
	book := &builtBook{
		Chapters:        result.Chapters,
		ChapterFiles:    result.ChapterFiles,
		ChapterMarkdown: result.ChapterMarkdown,
		AllHeadings:     result.AllHeadings,
		References:      result.Resolver,
		Issues:          result.Issues,
	}
	if orchestrator.Gloss != nil && len(orchestrator.Gloss.Terms) > 0 {
		book.appendGlossary(orchestrator.Gloss.RenderHTML(), orchestrator.Gloss.RenderMarkdown(glossaryChapterTitle))
	}
	return book, nil
}

// authoredChapterCount is the number of chapters the author wrote, without the
// synthesized glossary appendix.
func (b *builtBook) authoredChapterCount() int {
	if b.HasGlossary {
		return len(b.Chapters) - 1
	}
	return len(b.Chapters)
}

// provisional reports whether another build could turn out better although no
// file of the book changed: a remote image did not download, or a diagram
// could not be drawn.
func (b *builtBook) provisional() bool {
	for _, issue := range b.Issues {
		if strings.HasPrefix(issue.Rule, "mermaid-") || strings.HasPrefix(issue.Rule, "plantuml-") {
			return true
		}
	}
	for _, chapter := range b.Chapters {
		for image := range utils.HTMLImages(chapter.Content) {
			// A downloaded image is part of the chapter by now.
			if utils.IsRemoteURL(image.Src) {
				return true
			}
		}
	}
	return false
}

// appendGlossary adds the synthesized glossary appendix. It needs both forms:
// the HTML formats render glossaryHTML, while the Typst backend works from
// each chapter's Markdown and printed an empty "Glossary" heading when the
// appendix had none.
func (b *builtBook) appendGlossary(glossaryHTML, glossaryMarkdown string) {
	b.Chapters = append(b.Chapters, renderer.ChapterHTML{
		Title:   glossaryChapterTitle,
		ID:      glossaryChapterID,
		Content: glossaryHTML,
	})
	b.ChapterFiles = append(b.ChapterFiles, "")
	b.ChapterMarkdown = append(b.ChapterMarkdown, glossaryMarkdown)
	b.HasGlossary = true
}

// documentParts rewrites cross-chapter links once for both single-document
// formats. Each image pass works on its own copy, leaving the original
// chapters untouched for site and EPUB. Standalone HTML embeds local images
// while the PDF loads them from the book root.
func (b *builtBook) documentParts(ctx context.Context, cfg *config.BookConfig, logger *slog.Logger, formats []string, base renderer.RenderParts) (standalone, pdf *renderer.RenderParts, err error) {
	wantHTML, wantPDF := ContainsFormat(formats, "html"), ContainsFormat(formats, "pdf")
	if !wantHTML && !wantPDF {
		return nil, nil, nil
	}
	linked := rewriteChapterLinks(b.Chapters, b.ChapterFiles)
	if wantHTML {
		parts := base
		parts.ChaptersHTML, err = embedChapterImages(ctx, cfg, linked, b.ChapterFiles, logger)
		if err != nil {
			return nil, nil, err
		}
		standalone = &parts
	}
	if wantPDF {
		parts := base
		parts.ChaptersHTML, err = pdfAssetChapterImages(ctx, cfg, linked, b.ChapterFiles, logger)
		if err != nil {
			return nil, nil, err
		}
		pdf = &parts
	}
	return standalone, pdf, nil
}

// applyPDFCover changes only the PDF copy, keeping any plugin replacement
// and an explicitly configured background or image ahead of README artwork.
func (b *builtBook) applyPDFCover(cfg *config.BookConfig, parts *renderer.RenderParts, defaultCover string) {
	if parts == nil || !cfg.Output.Cover || defaultCover == "" || parts.CoverHTML != defaultCover || cfg.Book.Cover != (config.CoverMeta{}) {
		return
	}
	if len(b.ChapterFiles) == 0 || len(parts.ChaptersHTML) == 0 || !strings.EqualFold(filepath.Clean(b.ChapterFiles[0]), "README.md") {
		return
	}
	intro := &parts.ChaptersHTML[0]
	if art, body := pdf.ReadmeCover(intro.Content, imageRoot(cfg), cfg.Book.Title, cfg.Style.PageSize); art != "" {
		parts.CoverHTML, intro.Content = art, body
	}
}

// buildCanceledOr reports the cancellation when ctx is done, and err otherwise:
// a stage that failed because the user interrupted the build should say so.
func buildCanceledOr(ctx context.Context, err error) error {
	if canceled := buildCanceled(ctx); canceled != nil {
		return canceled
	}
	return err
}

// renderBookTOC renders the printed table of contents, or "" when the book
// turns it off.
func renderBookTOC(cfg *config.BookConfig, allHeadings []toc.HeadingInfo, hasGlossary bool, logger *slog.Logger) string {
	if !cfg.Output.TOC {
		return ""
	}
	if cfg.Output.TOCChapterNumbers {
		allHeadings = numberTOCChapters(allHeadings)
	}
	tocHeadings := tocHeadingsForBook(allHeadings, hasGlossary, cfg.Output.TOCMaxDepth)
	tocGen := toc.NewGeneratorForLanguage(cfg.Book.Language)
	entries := tocGen.Generate(tocHeadings)
	logger.Debug("TOC generated", slog.Int("entries", toc.CountEntries(entries)),
		slog.Int("maxDepth", cfg.Output.TOCMaxDepth))
	return tocGen.RenderHTML(entries)
}

// writeBuildOutputs generates every requested format and reports the outcome.
func writeBuildOutputs(ctx context.Context, buildCtx *buildContext, baseOutput string, formats []string, progress *utils.ProgressTracker, logger *slog.Logger) error {
	baseName := strings.TrimSuffix(baseOutput, filepath.Ext(baseOutput))
	registry := newFormatBuilderRegistry()

	before := snapshotBuildOutputs(baseOutput, buildCtx.SiteDir, formats)
	outcomes, buildErr := buildFormatsInParallel(ctx, registry, buildCtx, baseName, formats, logger)
	// An interrupt during this stage takes priority over whatever the format
	// builders reported: some of them were skipped because the build was
	// canceled, and a partial artifact must not be left behind looking like a
	// finished build. Formats that finished are kept and listed.
	if canceled := buildCanceled(ctx); canceled != nil {
		progress.Fail()
		completed := cleanUpCanceledBuild(baseOutput, buildCtx.SiteDir, outcomes, before, logger)
		if !buildCtx.staged {
			printCanceledBuildOutputs(baseOutput, buildCtx.SiteDir, completed)
		}
		return canceled
	}
	if buildErr != nil {
		// Report what did get built before surfacing the failure: the user
		// needs to know which artifacts on disk are current.
		progress.Fail()
		if !buildCtx.staged {
			printBuildOutcomes(baseOutput, buildCtx.SiteDir, outcomes)
		}
		return fmt.Errorf("build output formats: %w", buildErr)
	}
	return nil
}

// printBuildOutputs prints one line per generated format with its output path.
// printBuildOutcomes lists each attempted format with its result. Used on the
// failure path, where the plain success summary would be a lie.
func printBuildOutcomes(baseOutput, siteDir string, outcomes []formatOutcome) {
	succeeded := make([]string, 0, len(outcomes))
	for _, o := range outcomes {
		if o.Err == nil {
			succeeded = append(succeeded, o.Format)
		}
	}
	links := PredictedOutputPaths(baseOutput, siteDir, succeeded)

	fmt.Println()
	for _, format := range []string{"pdf", "html", "site", "epub", "typst"} {
		for _, o := range outcomes {
			if o.Format != format {
				continue
			}
			if o.Err != nil {
				fmt.Printf("  ✗ %-5s failed\n", format)
				continue
			}
			if path, ok := links[format]; ok {
				fmt.Printf("  ✓ Generated %-5s → %s\n", format, path)
			}
		}
	}
}

func printBuildOutputs(baseOutput, siteDir string, formats []string) {
	printOutputPaths("✓ Generated", PredictedOutputPaths(baseOutput, siteDir, formats))
}

func printOutputPaths(label string, paths map[string]string) {
	for _, format := range []string{"pdf", "html", "site", "epub", "typst", "index"} {
		if path, ok := paths[format]; ok {
			fmt.Printf("  %s %-5s → %s\n", label, format, path)
		}
	}
}

// formatOutcome records how one output format fared, so a build that fails
// partway can still tell the user which artifacts exist.
type formatOutcome struct {
	Format string
	Err    error
}

// A standalone page embeds every image. Keep its final assembly out of the
// site's parallel page writes, and keep print jobs last as before.
func buildFormatsInParallel(ctx context.Context, registry *formatBuilderRegistry, buildCtx *buildContext, baseName string, formats []string, logger *slog.Logger) ([]formatOutcome, error) {
	var standalone, printJobs []string
	hasSite := ContainsFormat(formats, "site")

	// Every requested format is attempted, and each outcome recorded. Aborting
	// on the first failure meant a build that produced three good artifacts
	// reported only the fourth format's error, so the user never learned the
	// others existed.
	var mu sync.Mutex
	outcomes := make([]formatOutcome, 0, len(formats))
	record := func(format string, err error) {
		mu.Lock()
		defer mu.Unlock()
		outcomes = append(outcomes, formatOutcome{Format: format, Err: err})
	}

	build := func(format string) {
		if err := ctx.Err(); err != nil {
			record(format, fmt.Errorf("build canceled: %w", err))
			return
		}
		builder := registry.Get(format)
		if builder == nil {
			logger.Warn("unsupported output format, skipping", slog.String("format", format))
			return
		}
		record(format, builder.Build(ctx, buildCtx, baseName))
	}
	var wg sync.WaitGroup
	for _, name := range formats {
		format := strings.ToLower(strings.TrimSpace(name))
		switch {
		case format == "pdf" || format == "typst":
			printJobs = append(printJobs, format)
		case hasSite && format == "html":
			standalone = append(standalone, format)
		default:
			wg.Go(func() { build(format) })
		}
	}
	wg.Wait()
	for _, format := range standalone {
		build(format)
	}
	for _, format := range printJobs {
		build(format)
	}

	var failures []error
	for _, o := range outcomes {
		if o.Err != nil {
			failures = append(failures, fmt.Errorf("build %s: %w", o.Format, o.Err))
		}
	}
	return outcomes, errors.Join(failures...)
}

func ContainsFormat(formats []string, target string) bool {
	for _, format := range formats {
		if strings.EqualFold(strings.TrimSpace(format), target) {
			return true
		}
	}
	return false
}

func containsAnyNonPDFFormat(formats []string) bool {
	for _, format := range formats {
		lower := strings.ToLower(strings.TrimSpace(format))
		if lower != "pdf" && lower != "typst" {
			return true
		}
	}
	return false
}

// RunPluginHook dispatches a hook to the plugin manager and returns the
// content the plugins leave. Errors are logged as warnings and never abort
// the build; a phase that fails keeps its original content, since a plugin
// before the failing one may have left it half-transformed.
func RunPluginHook(mgr *plugin.Manager, hookCtx *plugin.HookContext, logger *slog.Logger) string {
	if hookCtx == nil {
		return ""
	}
	original := hookCtx.Content
	if mgr == nil {
		return original
	}
	if err := mgr.RunHook(hookCtx); err != nil {
		logger.Warn("plugin hook failed",
			slog.String("phase", string(hookCtx.Phase)),
			slog.Any("error", err))
		return original
	}
	return hookCtx.Content
}

func resolveRequestedBuildOutput(requested string) (string, error) {
	if requested == "" {
		return "", nil
	}
	absPath, err := filepath.Abs(requested)
	if err != nil {
		return "", fmt.Errorf("failed to resolve output path: %w", err)
	}
	// filepath.Abs drops a trailing separator; keep it, since it signals
	// explicit directory intent (e.g. --output dist/).
	if hasTrailingPathSeparator(requested) && !hasTrailingPathSeparator(absPath) {
		absPath += string(os.PathSeparator)
	}
	return absPath, nil
}

// hasTrailingPathSeparator reports whether path ends with a path separator,
// which callers treat as explicit directory intent for --output values.
func hasTrailingPathSeparator(path string) bool {
	return path != "" && os.IsPathSeparator(path[len(path)-1])
}

// DeriveOutputFilename returns the base output filename for the book.
// Priority: explicit config filename > title-based name > directory name > "output".
func DeriveOutputFilename(cfg *config.BookConfig) string {
	if cfg.Output.Filename != "" {
		// Use only the base name to prevent path traversal via config.
		return filepath.Base(cfg.Output.Filename)
	}
	title := cfg.Book.Title
	if title == "" || title == config.DefaultBookTitle {
		title = filepath.Base(cfg.BaseDir())
	}
	return sanitizeBookFilename(title) + ".pdf"
}

// filenameReplacer strips characters that are invalid in file system names.
var filenameReplacer = strings.NewReplacer(
	"/", "_", "\\", "_", ":", "_", "*", "_",
	"?", "_", "\"", "_", "<", "_", ">", "_", "|", "_",
	"\x00", "",
)

// sanitizeBookFilename strips characters that are invalid in file system names
// and collapses whitespace runs into a single hyphen. Spaces used to survive
// into the artifact name, which meant `mdpress build` produced "My Book.pdf" —
// awkward to quote in a shell and, for site builds, a URL path with %20 in it.
func sanitizeBookFilename(s string) string {
	result := strings.Join(strings.Fields(filenameReplacer.Replace(s)), "-")
	if !strings.ContainsFunc(result, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r)
	}) {
		return "output"
	}
	return result
}

func ResolveBaseOutput(cfg *config.BookConfig, outputOverride string) (string, error) {
	filename := DeriveOutputFilename(cfg)

	if outputOverride == "" {
		// Validate that the derived filename stays within the project directory.
		safe, err := utils.SafeJoin(cfg.BaseDir(), filename)
		if err != nil {
			return "", fmt.Errorf("output filename escapes project directory: %w", err)
		}
		return safe, nil
	}

	// A trailing separator is explicit directory intent, even when the
	// directory does not exist yet (builders create it before writing).
	if hasTrailingPathSeparator(outputOverride) {
		return filepath.Join(outputOverride, filepath.Base(filename)), nil
	}

	if info, err := os.Stat(outputOverride); err == nil && info.IsDir() {
		return filepath.Join(outputOverride, filepath.Base(filename)), nil
	}

	return outputOverride, nil
}

// PredictedOutputPaths maps each requested format to the path its builder
// writes. siteDir is the resolved "site" output directory; when empty the
// per-base "<base>_site" fallback used by multi-language builds applies,
// mirroring siteBuilder.Build.
func PredictedOutputPaths(baseOutput, siteDir string, formats []string) map[string]string {
	links := make(map[string]string, len(formats))
	baseName := strings.TrimSuffix(baseOutput, filepath.Ext(baseOutput))
	for _, format := range formats {
		format = strings.ToLower(strings.TrimSpace(format))
		if path := formatOutputPath(format, baseName, siteDir); path != "" {
			links[format] = path
		}
	}
	return links
}

// formatOutputPath is shared by path reporting and the format writers.
func formatOutputPath(format, baseName, siteDir string) string {
	switch format {
	case "html", "pdf", "epub":
		return baseName + "." + format
	case "typst":
		return baseName + "-typst.pdf"
	case "site":
		if siteDir == "" {
			siteDir = baseName + "_site"
		}
		return filepath.Join(siteDir, "index.html")
	default:
		return ""
	}
}

func checkPlannedSources(paths map[string]string, cfg *config.BookConfig) error {
	var dir string
	if site := paths["site"]; site != "" {
		dir = filepath.Dir(site)
	}
	return checkDownloadSources(cfg, dir, nil, paths)
}

func checkOutputPaths(paths map[string]string, cfg *config.BookConfig) error {
	if site := paths["site"]; site != "" {
		if err := checkSiteSources(filepath.Dir(site), cfg); err != nil {
			return err
		}
	}
	return checkSiteDestinations(paths, cfg)
}

func checkSiteDestinations(paths map[string]string, cfg *config.BookConfig) error {
	if site := paths["site"]; site != "" {
		if err := checkExistingHome(site, siteGenerator); err != nil {
			return err
		}
		return checkSiteExportPaths(filepath.Dir(site), cfg, paths)
	}
	return nil
}

// defaultTOCMaxDepth mirrors the value internal/config gives output.toc_max_depth.
// Anything else was written by the user, which is what makes it worth
// reporting when the requested formats cannot honor it.
const defaultTOCMaxDepth = 2

// warnTOCSettingsIgnored reports output.toc / output.toc_max_depth settings
// the requested formats do not implement. Only the printed PDF contents is
// built from them; the site sidebar, the standalone HTML sidebar, the ePub nav
// document and the Typst outline are all generated from the chapter list. An
// author who set "toc: false" to drop the contents panel from their site
// rebuilt, got a byte-identical site, and had nothing at all to go on.
func warnTOCSettingsIgnored(cfg *config.BookConfig, formats []string, logger *slog.Logger) {
	if logger == nil {
		return
	}
	var ignored []string
	if !cfg.Output.TOC {
		ignored = append(ignored, "output.toc")
	}
	if cfg.Output.TOCMaxDepth != defaultTOCMaxDepth {
		ignored = append(ignored, "output.toc_max_depth")
	}
	if len(ignored) == 0 {
		return
	}
	var affected []string
	for _, f := range formats {
		if name := strings.ToLower(strings.TrimSpace(f)); name != "" && name != "pdf" {
			affected = append(affected, name)
		}
	}
	if len(affected) == 0 {
		return
	}
	logger.Warn("table-of-contents settings apply to the PDF only; these formats build their navigation from the chapter list and ignore them",
		slog.String("settings", strings.Join(ignored, ", ")),
		slog.Any("formats", affected))
}

// Preserve English ordinals and uppercase Roman numeral chapter prefixes in
// addition to the numeric chapter titles recognized by extractTitleSequence.
var writtenChapterNumber = regexp.MustCompile(`^\s*(?i:chapter)\s+(?:(?i:zero|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|seventeen|eighteen|nineteen|twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety)|[IVXLCDM]+)\b`)

// Pages that sit around the chapters rather than among them. They never take a
// chapter number: "第十五章 附录" after a book's fourteen chapters, or a change
// log counted as chapter two, misnumbers every chapter a reader looks up.
var (
	appendixTitle       = regexp.MustCompile(`^\s*(?:附录|(?i:appendix|appendices)\b)`)
	backMatterTitle     = regexp.MustCompile(`^\s*(?:结语|后记|尾声|(?i:epilogue|afterword)\b)`)
	nonChapterPageTitle = regexp.MustCompile(`^\s*(?:修订记录|版本历史|更新日志|参与贡献|如何贡献|贡献指南|致谢|参考文献|索引|(?i:version history|revision history|change ?log|contributing|how to contribute|acknowledg(?:e)?ments|references|bibliography|index))\s*$`)
	rootReadmeFile      = regexp.MustCompile(`^(?i:readme)(?:[._-][A-Za-z-]+)?\.md$`)
)

// isNonChapterPage reports whether a top-level entry is the book's title page
// or its front or back matter rather than a chapter.
func isNonChapterPage(heading toc.HeadingInfo) bool {
	if rootReadmeFile.MatchString(strings.TrimPrefix(heading.SourceFile, "./")) {
		return true // the book's own root README (README.md, README_en.md)
	}
	return appendixTitle.MatchString(heading.Text) ||
		backMatterTitle.MatchString(heading.Text) ||
		nonChapterPageTitle.MatchString(heading.Text)
}

func numberTOCChapters(headings []toc.HeadingInfo) []toc.HeadingInfo {
	numbered := slices.Clone(headings)
	ordinal, bare, _ := chapterOrdinals(headings)
	for i := range numbered {
		if bare[i] {
			numbered[i].Number = ordinal[i]
		}
	}
	return numbered
}

// tocHeadingsForBook returns the headings the printed table of contents is
// built from, capped at maxDepth when the book sets output.toc_max_depth.
//
// The glossary chapter is synthesized after the chapters are parsed, so its
// heading is not in allHeadings and has to be added here. Without it the
// printed contents stopped at the last real chapter while the PDF's bookmark
// panel listed the glossary — the two navigations a printed book has,
// disagreeing about a page that is in the book.
func tocHeadingsForBook(allHeadings []toc.HeadingInfo, hasGlossary bool, maxDepth int) []toc.HeadingInfo {
	headings := allHeadings
	if hasGlossary {
		headings = append(slices.Clone(headings),
			toc.HeadingInfo{
				Level: 1, Text: glossaryChapterTitle, ID: glossaryChapterID,
				Ungrouped: true, SourceChapter: glossaryChapterID,
			})
	}
	if maxDepth <= 0 {
		return headings
	}
	filtered := make([]toc.HeadingInfo, 0, len(headings))
	for _, h := range headings {
		if h.Level <= maxDepth {
			filtered = append(filtered, h)
		}
	}
	return filtered
}
