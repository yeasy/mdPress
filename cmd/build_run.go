package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/cover"
	"github.com/yeasy/mdpress/internal/glossary"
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
	glossaryChapterID    = "glossary"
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

// removeCanceledBuildArtifacts deletes the single-file outputs a canceled build
// managed to write. A file left behind looks current to make, to a deploy step
// and to the reader, so a canceled build must not leave one.
//
// Directory outputs (the "site" format) are reported instead of deleted: the
// site generator writes into a directory it does not own and does not clear,
// so removing the tree could take unrelated files with it.
func removeCanceledBuildArtifacts(baseOutput, siteDir string, outcomes []formatOutcome, logger *slog.Logger) {
	written := make([]string, 0, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.Err == nil {
			written = append(written, outcome.Format)
		}
	}
	links := predictedOutputLinks(baseOutput, siteDir, written)
	for format, path := range links {
		if format == "site" {
			logger.Warn("build canceled after the site was written; it may be incomplete",
				slog.String("dir", filepath.Dir(path)))
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			logger.Warn("failed to remove the output of a canceled build",
				slog.String("path", path), slog.Any("error", err))
			continue
		}
		logger.Info("removed the output of a canceled build", slog.String("path", path))
	}
}

func executeBuildForConfig(ctx context.Context, cfg *config.BookConfig, formats []string, outputOverride, siteDir string, logger *slog.Logger) error {
	logger.Info("configuration loaded",
		slog.String("title", cfg.Book.Title),
		slog.String("author", cfg.Book.Author),
		slog.String("base_dir", cfg.BaseDir()),
		slog.Int("chapters", len(cfg.Chapters)))

	progress := utils.NewProgressTracker(5)
	// --quiet promises "only output errors"; the per-format summary printed
	// after the build survives it deliberately.
	progress.SetSilent(quiet)

	if err := buildCanceled(ctx); err != nil {
		return err
	}

	progress.Start("Initializing theme system")
	orchestrator, err := newBuildOrchestrator(cfg, logger)
	if err != nil {
		return fmt.Errorf("initialize theme: %w", err)
	}
	// Ensure plugin resources are released even on build failure.
	defer orchestrator.cleanupPlugins()
	progress.DoneWithDetail(orchestrator.Theme.Name)

	customCSS := orchestrator.LoadCustomCSS()

	// Shared metadata map for inter-plugin and inter-phase communication.
	pluginMeta := make(map[string]any)
	hook := func(phase plugin.Phase, content string) {
		runPluginHook(orchestrator.PluginManager, &plugin.HookContext{
			Context:  ctx,
			Config:   cfg,
			Phase:    phase,
			Content:  content,
			Metadata: pluginMeta,
		}, logger)
	}

	// Invoke the BeforeBuild hook so plugins can do pre-build setup work.
	hook(plugin.PhaseBeforeBuild, "")

	progress.Start(fmt.Sprintf("Parsing chapters (%d top-level)", len(cfg.Chapters)))
	book, err := assembleBook(ctx, orchestrator, formats)
	if err != nil {
		progress.Fail()
		if canceled := buildCanceled(ctx); canceled != nil {
			return canceled
		}
		return err
	}
	progress.DoneWithDetail(fmt.Sprintf("%d chapters", book.authoredChapterCount()))
	if len(book.Issues) > 0 {
		reportBuildIssues(logger, book.Issues)
	}

	if err := buildCanceled(ctx); err != nil {
		return err
	}

	progress.Start("Generating cover and TOC")
	var coverHTML string
	if cfg.Output.Cover {
		coverHTML = cover.NewCoverGenerator(cfg.Book, orchestrator.Theme).RenderHTML()
	}
	tocHTML := renderBookTOC(cfg, book.AllHeadings, book.HasGlossary, logger)
	warnTOCSettingsIgnored(cfg, formats, logger)
	progress.Done()

	if err := buildCanceled(ctx); err != nil {
		return err
	}

	progress.Start("Assembling HTML")

	// Invoke the BeforeRender hook before the final HTML document is assembled.
	// The cover HTML is passed as the content payload so plugins can inspect it.
	hook(plugin.PhaseBeforeRender, coverHTML)

	singlePageParts := &renderer.RenderParts{
		CoverHTML:    coverHTML,
		TOCHTML:      tocHTML,
		ChaptersHTML: book.SinglePageChapters,
		CustomCSS:    customCSS,
	}
	var pdfSinglePageParts *renderer.RenderParts
	if book.PDFSinglePageChapters != nil {
		pdfSinglePageParts = &renderer.RenderParts{
			CoverHTML:    coverHTML,
			TOCHTML:      tocHTML,
			ChaptersHTML: book.PDFSinglePageChapters,
			CustomCSS:    customCSS,
		}
	}

	// Invoke the AfterRender hook after HTML assembly is complete.
	// The TOC HTML is passed as the content payload.
	hook(plugin.PhaseAfterRender, tocHTML)

	progress.Done()

	if err := buildCanceled(ctx); err != nil {
		return err
	}

	progress.Start(fmt.Sprintf("Generating output (%s)", strings.Join(formats, ", ")))
	baseOutput, err := resolveBuildBaseOutput(cfg, outputOverride)
	if err != nil {
		return fmt.Errorf("resolve output path: %w", err)
	}

	buildCtx := &buildContext{
		Config:             cfg,
		Theme:              orchestrator.Theme,
		SinglePageParts:    singlePageParts,
		PDFSinglePageParts: pdfSinglePageParts,
		ChaptersHTML:       book.Chapters,
		ChapterFiles:       book.ChapterFiles,
		ChapterMarkdown:    book.ChapterMarkdown,
		CustomCSS:          customCSS,
		SiteDir:            siteDir,
		// Any format other than the site itself writes its file into the base
		// output directory, which is what makes an in-place site build
		// necessary there.
		SharesOutputDir: len(formats) > 1,
		Logger:          logger,
	}
	if err := writeBuildOutputs(ctx, buildCtx, baseOutput, formats, progress, logger); err != nil {
		return err
	}

	// Invoke the AfterBuild hook after all output formats have been written.
	hook(plugin.PhaseAfterBuild, "")

	progress.Done()
	progress.Finish()

	// The generated locations are a build result, not progress chatter, so
	// they are printed even in --quiet mode.
	printBuildOutputs(baseOutput, siteDir, formats)
	return nil
}

// builtBook is the processed book the output formats are generated from.
type builtBook struct {
	// Chapters, ChapterFiles and ChapterMarkdown are aligned by index.
	Chapters        []renderer.ChapterHTML
	ChapterFiles    []string
	ChapterMarkdown []string
	// SinglePageChapters are Chapters with cross-chapter links rewritten for
	// a single document (the standalone HTML and the PDF).
	SinglePageChapters []renderer.ChapterHTML
	// PDFSinglePageChapters is non-nil only when the PDF needs its own copy
	// of the single-page chapters.
	PDFSinglePageChapters []renderer.ChapterHTML
	pdfChapters           []renderer.ChapterHTML
	pdfChapterFiles       []string
	// AllHeadings is every heading of every chapter, for the printed TOC. The
	// glossary appendix is not in it; see tocHeadingsForBook.
	AllHeadings []toc.HeadingInfo
	Issues      []projectIssue
	// HasGlossary reports whether the last chapter is the synthesized
	// glossary appendix.
	HasGlossary bool
}

// assembleBook processes the chapters and appends the glossary appendix: the
// complete, ordered chapter list every output format is built from.
func assembleBook(ctx context.Context, orchestrator *buildOrchestrator, formats []string) (*builtBook, error) {
	book, err := processBuildChapters(ctx, orchestrator, formats)
	if err != nil {
		return nil, err
	}
	var glossaryHTML string
	if orchestrator.Gloss != nil && len(orchestrator.Gloss.Terms) > 0 {
		glossaryHTML = orchestrator.Gloss.RenderHTML()
	}
	book.appendGlossary(glossaryHTML, renderGlossaryMarkdown(orchestrator.Gloss))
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

// processBuildChapters runs the chapter pipeline with the image handling the
// requested formats need.
func processBuildChapters(ctx context.Context, orchestrator *buildOrchestrator, formats []string) (*builtBook, error) {
	needsPDF := containsBuildFormat(formats, "pdf")
	needsNonPDF := containsAnyNonPDFFormat(formats)
	primaryPipelineOptions := chapterPipelineOptions{ImageOptions: func() *utils.ImageProcessingOptions {
		if needsPDF && !needsNonPDF {
			opts := pdfChapterImageOptions()
			return &opts
		}
		// Portable HTML is the one format that genuinely needs the bytes
		// inlined -- it is a single self-contained file. The site and ePub
		// write images out as files, so inlining them only to decode them
		// again costs memory proportional to (images x references).
		if !containsBuildFormat(formats, "html") {
			opts := fileRefChapterImageOptions()
			return &opts
		}
		opts := defaultEmbeddedChapterImageOptions()
		return &opts
	}()}
	result, err := orchestrator.ProcessChaptersWithOptions(ctx, primaryPipelineOptions)
	if err != nil {
		return nil, fmt.Errorf("process chapters: %w", err)
	}
	book := &builtBook{
		Chapters:        result.Chapters,
		ChapterFiles:    result.ChapterFiles,
		ChapterMarkdown: result.ChapterMarkdown,
		AllHeadings:     result.AllHeadings,
		Issues:          result.Issues,
	}

	if needsPDF && needsNonPDF {
		pdfOpts := pdfChapterImageOptions()
		pdfResult, pdfErr := orchestrator.ProcessChaptersWithOptions(ctx, chapterPipelineOptions{ImageOptions: &pdfOpts})
		if pdfErr != nil {
			return nil, pdfErr
		}
		book.pdfChapters = pdfResult.Chapters
		book.pdfChapterFiles = pdfResult.ChapterFiles
	}
	return book, nil
}

// appendGlossary adds the synthesized glossary appendix, when there is one,
// and derives the single-document chapter lists. The appendix needs both
// forms: the HTML formats render glossaryHTML, while the Typst backend works
// from each chapter's Markdown and printed an empty "Glossary" heading when
// the appendix had none.
func (b *builtBook) appendGlossary(glossaryHTML, glossaryMarkdown string) {
	b.SinglePageChapters = rewriteChapterLinks(b.Chapters, b.ChapterFiles)
	if glossaryHTML != "" {
		glossaryChapter := renderer.ChapterHTML{
			Title:   glossaryChapterTitle,
			ID:      glossaryChapterID,
			Content: glossaryHTML,
		}
		b.Chapters = append(b.Chapters, glossaryChapter)
		b.SinglePageChapters = append(b.SinglePageChapters, glossaryChapter)
		b.ChapterFiles = append(b.ChapterFiles, "")
		b.ChapterMarkdown = append(b.ChapterMarkdown, glossaryMarkdown)
		b.HasGlossary = true
		if b.pdfChapters != nil {
			b.pdfChapters = append(b.pdfChapters, glossaryChapter)
			b.pdfChapterFiles = append(b.pdfChapterFiles, "")
		}
	}
	if b.pdfChapters != nil {
		b.PDFSinglePageChapters = rewriteChapterLinks(b.pdfChapters, b.pdfChapterFiles)
	}
}

// renderGlossaryMarkdown renders the glossary appendix as Markdown, one
// paragraph per term in the alphabetical order Glossary.RenderHTML uses. It
// opens with a level-1 heading, as authored chapters do, so the Typst outline
// places the appendix beside the chapters rather than inside the last one.
func renderGlossaryMarkdown(g *glossary.Glossary) string {
	if g == nil || len(g.Terms) == 0 {
		return ""
	}
	terms := slices.Clone(g.Terms)
	slices.SortFunc(terms, func(a, b glossary.Term) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	var md strings.Builder
	md.WriteString("# " + glossaryChapterTitle + "\n\n")
	for _, term := range terms {
		md.WriteString("**" + strings.TrimSpace(term.Name) + "**")
		if def := strings.TrimSpace(term.Definition); def != "" {
			md.WriteString(": " + def)
		}
		md.WriteString("\n\n")
	}
	return md.String()
}

// renderBookTOC renders the printed table of contents, or "" when the book
// turns it off.
func renderBookTOC(cfg *config.BookConfig, allHeadings []toc.HeadingInfo, hasGlossary bool, logger *slog.Logger) string {
	if !cfg.Output.TOC {
		return ""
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

	// Build formats in parallel (but not PDF with others, as PDF generation is memory-intensive)
	outcomes, buildErr := buildFormatsInParallel(ctx, registry, buildCtx, baseName, formats, logger)
	// An interrupt during this stage takes priority over whatever the format
	// builders reported: some of them were skipped because the build was
	// canceled, and the artifacts the rest wrote must not be left behind
	// looking like a finished build.
	if canceled := buildCanceled(ctx); canceled != nil {
		progress.Fail()
		removeCanceledBuildArtifacts(baseOutput, buildCtx.SiteDir, outcomes, logger)
		return canceled
	}
	if buildErr != nil {
		// Report what did get built before surfacing the failure: the user
		// needs to know which artifacts on disk are current.
		progress.Fail()
		printBuildOutcomes(baseOutput, buildCtx.SiteDir, outcomes)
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
	links := predictedOutputLinks(baseOutput, siteDir, succeeded)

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
	links := predictedOutputLinks(baseOutput, siteDir, formats)
	if len(links) == 0 {
		return
	}
	for _, format := range []string{"pdf", "html", "site", "epub", "typst"} {
		path, ok := links[format]
		if !ok {
			continue
		}
		fmt.Printf("  ✓ Generated %-5s → %s\n", format, path)
	}
}

// formatOutcome records how one output format fared, so a build that fails
// partway can still tell the user which artifacts exist.
type formatOutcome struct {
	Format string
	Err    error
}

// buildFormatsInParallel builds multiple output formats in parallel.
// PDF formats are built sequentially (they're memory-intensive), while other formats build in parallel.
func buildFormatsInParallel(ctx context.Context, registry *formatBuilderRegistry, buildCtx *buildContext, baseName string, formats []string, logger *slog.Logger) ([]formatOutcome, error) {
	// Separate PDF from other formats
	var pdfFormats []string
	var otherFormats []string

	for _, format := range formats {
		lower := strings.ToLower(strings.TrimSpace(format))
		if lower == "pdf" || lower == "typst" {
			pdfFormats = append(pdfFormats, format)
		} else {
			otherFormats = append(otherFormats, format)
		}
	}

	// Every requested format is attempted, and each outcome recorded. Aborting
	// on the first failure meant a build that produced three good artifacts
	// reported only the fourth format's error, so the user never learned the
	// others existed.
	var mu sync.Mutex
	outcomes := make([]formatOutcome, 0, len(formats))
	record := func(format string, err error) {
		mu.Lock()
		defer mu.Unlock()
		outcomes = append(outcomes, formatOutcome{Format: strings.ToLower(strings.TrimSpace(format)), Err: err})
	}

	// Build non-PDF formats in parallel, respecting context cancellation.
	if len(otherFormats) > 0 {
		var wg sync.WaitGroup
		for _, format := range otherFormats {
			wg.Add(1)
			go func(format string) {
				defer wg.Done()
				if err := ctx.Err(); err != nil {
					record(format, fmt.Errorf("build canceled: %w", err))
					return
				}
				builder := registry.Get(strings.ToLower(format))
				if builder == nil {
					logger.Warn("unsupported output format, skipping", slog.String("format", format))
					return
				}
				record(format, builder.Build(ctx, buildCtx, baseName))
			}(format)
		}
		wg.Wait()
	}

	// Build PDF formats sequentially (they're resource-intensive)
	for _, format := range pdfFormats {
		if err := ctx.Err(); err != nil {
			record(format, fmt.Errorf("build canceled: %w", err))
			continue
		}
		builder := registry.Get(strings.ToLower(format))
		if builder == nil {
			logger.Warn("unsupported output format, skipping", slog.String("format", format))
			continue
		}
		record(format, builder.Build(ctx, buildCtx, baseName))
	}

	var failures []error
	for _, o := range outcomes {
		if o.Err != nil {
			failures = append(failures, fmt.Errorf("build %s: %w", o.Format, o.Err))
		}
	}
	return outcomes, errors.Join(failures...)
}

func containsBuildFormat(formats []string, target string) bool {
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

// runPluginHook dispatches a hook to the plugin manager.
// Errors are logged as warnings; they never abort the build.
func runPluginHook(mgr *plugin.Manager, hookCtx *plugin.HookContext, logger *slog.Logger) {
	if mgr == nil {
		return
	}
	if err := mgr.RunHook(hookCtx); err != nil {
		logger.Warn("plugin hook failed",
			slog.String("phase", string(hookCtx.Phase)),
			slog.Any("error", err))
	}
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

// deriveOutputFilename returns the base output filename for the book.
// Priority: explicit config filename > title-based name > directory name > "output".
func deriveOutputFilename(cfg *config.BookConfig) string {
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

func resolveBuildBaseOutput(cfg *config.BookConfig, outputOverride string) (string, error) {
	filename := deriveOutputFilename(cfg)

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

// predictedOutputLinks maps each requested format to the path its builder
// writes. siteDir is the resolved "site" output directory; when empty the
// per-base "<base>_site" fallback used by multi-language builds applies,
// mirroring siteBuilder.Build.
func predictedOutputLinks(baseOutput, siteDir string, formats []string) map[string]string {
	links := make(map[string]string, len(formats))
	baseName := strings.TrimSuffix(baseOutput, filepath.Ext(baseOutput))
	for _, format := range formats {
		switch strings.ToLower(strings.TrimSpace(format)) {
		case "pdf":
			links["pdf"] = baseName + ".pdf"
		case "html":
			links["html"] = baseName + ".html"
		case "site":
			dir := siteDir
			if dir == "" {
				dir = baseName + "_site"
			}
			links["site"] = filepath.Join(dir, "index.html")
		case "epub":
			links["epub"] = baseName + ".epub"
		case "typst":
			links["typst"] = baseName + "-typst.pdf"
		}
	}
	return links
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
			toc.HeadingInfo{Level: 1, Text: glossaryChapterTitle, ID: glossaryChapterID})
	}
	if maxDepth <= 0 || maxDepth >= 6 {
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
