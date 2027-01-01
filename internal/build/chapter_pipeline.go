package build

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/crossref"
	"github.com/yeasy/mdpress/internal/glossary"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/mermaid"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/plugin"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/internal/toc"
	"github.com/yeasy/mdpress/pkg/utils"
)

// ChapterPipelineOptions controls expensive per-chapter processing behavior.
type chapterPipelineOptions struct {
	ImageOptions     *utils.ImageProcessingOptions
	ReaderEditRanges bool
	// MaxConcurrency controls how many chapters are parsed in parallel.
	// If 0, defaults to runtime.NumCPU() (capped at 8).
	// If negative, sequential processing (concurrency = 1).
	MaxConcurrency int
	// Browser, when set, is a running Chrome the build shares; Mermaid
	// diagrams are drawn in a tab of it instead of a Chrome of their own.
	Browser       *pdf.Browser
	PrintDiagrams *mermaid.PrintLayout
	// Draft, when set, finishes the chapters whose diagrams are not drawn yet.
	Draft *PreviewDraft
}

// parsedChapterData holds the parsed output of a single chapter.
type parsedChapterData struct {
	index           int
	chDef           config.ChapterDef
	htmlContent     string
	headings        []markdown.HeadingInfo
	diagnostics     []markdown.Diagnostic
	expandedContent string
	unknownVars     []string
	err             error
}

// ChapterPipelineResult encapsulates the output of chapter processing.
type chapterPipelineResult struct {
	Chapters        []renderer.ChapterHTML
	ChapterFiles    []string
	ChapterMarkdown []string
	Issues          []projectIssue
	AllHeadings     []toc.HeadingInfo
	Resolver        *crossref.Resolver
	HeadingRecords  []chapterHeadingRecord
}

// ChapterPipeline orchestrates the complete chapter processing workflow.
type chapterPipeline struct {
	Config   *config.BookConfig
	Theme    *theme.Theme
	Glossary *glossary.Glossary
	Logger   *slog.Logger
	// PluginManager is invoked at the AfterParse hook, allowing plugins to
	// transform the HTML of each chapter after Markdown parsing.
	PluginManager *plugin.Manager
	// plantUML renders ```plantuml blocks; see chapter_plantuml.go.
	plantUML plantUMLStage
	// mermaid renders ```mermaid blocks; see chapter_mermaid.go.
	mermaid          mermaidStage
	draft            *PreviewDraft
	mermaidBrowser   *pdf.Browser
	readerEditRanges bool
	// trust decides what the book may run, such as its plantuml.jar. A
	// pipeline made outside an orchestrator trusts nothing.
	trust TrustPolicy
}

// NewChapterPipeline creates a new chapter pipeline with the given configuration.
func newChapterPipeline(cfg *config.BookConfig, thm *theme.Theme, gloss *glossary.Glossary, logger *slog.Logger, mgr *plugin.Manager) *chapterPipeline {
	if mgr == nil {
		mgr = plugin.NewManager()
	}
	return &chapterPipeline{
		Config:        cfg,
		Theme:         thm,
		Glossary:      gloss,
		Logger:        logger,
		PluginManager: mgr,
	}
}

// maxConcurrency caps parallel workers to avoid memory issues from
// multiple Chrome/typst instances.
const maxConcurrency = 8

// computeMaxConcurrency determines the number of worker goroutines to use.
// Returns at least 1 (sequential), at most maxConcurrency.
func computeMaxConcurrency(requested int) int {
	if requested == 0 {
		requested = runtime.NumCPU()
	}
	return min(max(requested, 1), maxConcurrency)
}

// parseChaptersParallel lets each worker claim a chapter and write directly
// into its own result slot. On failure, stop assigning work and join the
// workers already running. No producer can be stranded if a worker panics.
func (p *chapterPipeline) parseChaptersParallel(
	ctx context.Context,
	flatChapters []FlattenedChapter,
	imageOptions utils.ImageProcessingOptions,
	maxConcurrency int,
) ([]parsedChapterData, error) {
	results := make([]parsedChapterData, len(flatChapters))
	var mu sync.Mutex
	var next int
	var firstErr error
	fail := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if firstErr == nil {
			firstErr = err
		}
	}

	// Launch workers. They share one parser: building a goldmark instance
	// with its extensions is not free, and nothing in it is per-document —
	// goldmark keeps parse state on the parser context, the code-block
	// renderer's shared Chroma formatters lock their style cache, and
	// mdpress's heading-ID transformer, math preprocessor and heading
	// collector keep theirs on the context or the stack.
	// TestSharedChapterParserIsConcurrencySafe guards this.
	chapters := newChapterParserWithReaderRanges(p.Config, p.Theme, p.Logger, p.readerEditRanges)
	var wg sync.WaitGroup
	for range min(computeMaxConcurrency(maxConcurrency), len(flatChapters)) {
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("chapter parsing worker panicked", slog.Any("panic", r))
					if err, ok := r.(error); ok {
						fail(fmt.Errorf("worker panic: %w", err))
					} else {
						fail(fmt.Errorf("worker panic: %v", r))
					}
				}
			}()
			for ctx.Err() == nil {
				mu.Lock()
				if firstErr != nil || next == len(flatChapters) {
					mu.Unlock()
					return
				}
				i := next
				next++
				mu.Unlock()

				job := &results[i]
				job.index = i
				job.chDef = flatChapters[i].Def
				p.parseChapterWorker(job, imageOptions, chapters)
				p.renderPlantUML(ctx, job)
				p.renderMermaid(ctx, job)
				p.runAfterParse(ctx, job)
				if job.err != nil {
					fail(job.err)
					return
				}
			}
		})
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if firstErr != nil {
		return nil, firstErr
	}

	return results, nil
}

// runAfterParse invokes the AfterParse hook so plugins can modify this
// chapter's HTML. It runs in a parse worker, before registration, so that a
// figure a plugin injects is numbered like any other. Chapters reach the
// plugins in parallel, though each plugin handles one at a time (see
// plugin.Manager); the result stays in the chapter's own slot.
func (p *chapterPipeline) runAfterParse(ctx context.Context, job *parsedChapterData) {
	if job.err != nil || job.htmlContent == "" || ctx.Err() != nil {
		return
	}
	hookCtx := &plugin.HookContext{
		Context:      ctx,
		Config:       p.Config,
		Phase:        plugin.PhaseAfterParse,
		Content:      job.htmlContent,
		ChapterIndex: job.index,
		ChapterFile:  job.chDef.File,
		Metadata:     make(map[string]any),
	}
	if err := p.PluginManager.RunHook(hookCtx); err != nil {
		p.Logger.Warn("afterParse plugin hook failed", slog.String("file", job.chDef.File), slog.Any("error", err))
	} else if hookCtx.Content != "" {
		job.htmlContent = hookCtx.Content
	}
}

// parseChapterWorker reads, parses and image-processes a single chapter. It
// runs in a worker goroutine and reports failure through job.err.
func (p *chapterPipeline) parseChapterWorker(
	job *parsedChapterData,
	imageOptions utils.ImageProcessingOptions,
	chapters *ChapterParser,
) {
	chDef := job.chDef
	chapterPath := p.Config.ResolvePath(chDef.File)

	p.Logger.Debug("Processing chapter", slog.Int("index", job.index+1), slog.String("file", chDef.File))

	doc, err := chapters.Load(chapterPath, chDef.File)
	if err != nil {
		p.Logger.Warn("failed to load chapter", slog.String("file", chDef.File), slog.Any("error", err))
		job.err = err
		return
	}
	job.expandedContent = string(doc.Markdown)
	job.unknownVars = doc.UnknownVars

	// Process images
	htmlContent := doc.HTML
	chapterDir := filepath.Dir(chapterPath)
	imageOptions.Logger = p.Logger
	// This is the one pass that reports an image it cannot resolve, so the
	// warning names the chapter; the formats resolve the same references
	// again (internal/assets) without repeating it.
	imageOptions.Chapter = chDef.File
	processedHTML, err := utils.ProcessImagesWithOptions(htmlContent, chapterDir, imageOptions)
	if err != nil {
		p.Logger.Warn("failed to process images", slog.String("file", chDef.File), slog.Any("error", err))
		p.Logger.Warn("using original HTML without image processing", slog.String("file", chDef.File))
	} else {
		htmlContent = processedHTML
	}

	job.htmlContent = htmlContent
	job.headings = doc.Headings
	job.diagnostics = doc.Diagnostics
}

// Process executes the complete chapter processing pipeline.
// It returns processed chapters, chapter file paths, validation issues, and any error encountered.
// Always uses ParseWithDiagnostics regardless of caller preference.
func (p *chapterPipeline) Process(ctx context.Context) (*chapterPipelineResult, error) {
	return p.ProcessWithOptions(ctx, chapterPipelineOptions{})
}

// ProcessWithOptions executes the complete chapter processing pipeline with
// caller-controlled image processing behavior.
func (p *chapterPipeline) ProcessWithOptions(ctx context.Context, options chapterPipelineOptions) (*chapterPipelineResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	imageOptions := defaultEmbeddedChapterImageOptions()
	if options.ImageOptions != nil {
		imageOptions = *options.ImageOptions
	}
	// Relative images resolve against each chapter's directory but are bounded
	// by the book root, so a shared ../assets/ works (matching what the ePub
	// generator already did) while traversal outside the project does not.
	if imageOptions.ContainmentRoot == "" {
		imageOptions.ContainmentRoot = imageRoot(p.Config)
	}
	imageOptions.BookDir = p.Config.BaseDir()
	if imageOptions.Logger == nil {
		imageOptions.Logger = p.Logger
	}
	// Remote image downloads (with their retries and backoff) are bounded by
	// the build: an interrupted build stops waiting on the network at once.
	if imageOptions.Context == nil {
		imageOptions.Context = ctx
	}

	// Mermaid diagrams are drawn in Chrome, started on the first diagram
	// that is not cached and stopped when the chapters are done.
	p.mermaidBrowser = options.Browser
	p.mermaid.print = options.PrintDiagrams
	p.draft = options.Draft
	defer p.mermaid.close()

	resolver := crossref.NewResolverForLanguage(p.Config.Book.Language)

	var allHeadings []toc.HeadingInfo
	chaptersHTML := make([]renderer.ChapterHTML, 0, len(p.Config.Chapters))
	chapterFiles := make([]string, 0, len(p.Config.Chapters))
	chapterMarkdown := make([]string, 0, len(p.Config.Chapters))
	issues := make([]projectIssue, 0)
	chapterHeadingRecords := make([]chapterHeadingRecord, 0, len(p.Config.Chapters))
	seenChapterIDs := make(map[string]int, len(p.Config.Chapters))
	// The appendix is added after parsing. Reserve its ID before naming authored chapters.
	if p.Glossary != nil && len(p.Glossary.Terms) > 0 {
		seenChapterIDs[glossaryChapterID] = 1
	}

	flatChapters := FlattenChaptersWithDepth(p.Config.Chapters)
	for i := range flatChapters {
		flatChapters[i].Def.Title = DisplayTitle(flatChapters[i].Def.Title)
	}
	p.readerEditRanges = options.ReaderEditRanges

	// Parse chapters in parallel
	parsedChapters, err := p.parseChaptersParallel(ctx, flatChapters, imageOptions, options.MaxConcurrency)
	// Every diagram has been drawn by now; the render tab is not needed for
	// the rest of the build.
	p.mermaid.close()
	if err != nil {
		return nil, err
	}
	issues = append(issues, p.plantUMLIssues(parsedChapters)...)
	issues = append(issues, p.mermaidIssues(parsedChapters)...)

	numbers := p.numberHeadings(flatChapters, parsedChapters)

	// Registration pass. Every heading, figure and table in the book is
	// registered before any {{ref:...}} placeholder is replaced, so a
	// reference works in both directions. Resolving inside the rendering loop
	// meant a reference to a later chapter found nothing and was printed to
	// the reader as literal "{{ref:sec_x}}" text.
	captioned := make([]crossref.Captioned, len(parsedChapters))
	utils.ForEach(len(parsedChapters), func(i int) {
		captioned[i] = crossref.FindCaptioned(parsedChapters[i].htmlContent)
	})
	for i := range parsedChapters {
		// Without a check here an interrupt was not noticed until every
		// chapter had been processed.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		parsed := &parsedChapters[i]
		if parsed.htmlContent == "" || i >= len(flatChapters) {
			continue
		}

		// The AfterParse hook has already run, in the parse workers.

		// Sections are registered per chapter: heading ids are unique only
		// within one document, so a {{ref:overview}} written in a chapter
		// that has its own "Overview" must resolve to that one, not to the
		// first chapter that happened to use the same title.
		for at, h := range parsed.headings {
			resolver.RegisterNumberedChapterSection(parsed.chDef.File, h.ID, h.Text, h.Level, numbers.ref(i, at, h.ID))
		}
		resolver.Register(captioned[i])
	}

	wiki := WikiLinkResolver{config: p.Config, headings: make(map[string][]markdown.HeadingInfo, len(parsedChapters))}
	for _, parsed := range parsedChapters {
		wiki.headings[filepath.ToSlash(filepath.Clean(parsed.chDef.File))] = parsed.headings
	}

	// The text of the chapters no longer depends on each other: only on what
	// was registered above.
	if !p.Config.IsFilePreview() {
		wiki.indexNotes(nil)
	}
	bodies := make([]chapterBody, len(parsedChapters))
	utils.ForEach(len(parsedChapters), func(i int) {
		if parsedChapters[i].htmlContent != "" && ctx.Err() == nil {
			bodies[i] = p.finishChapterBody(&parsedChapters[i], wiki, resolver, numbers.headings[i])
		}
	})

	// Process results in order
	for i, parsed := range parsedChapters {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Skip chapters with no content (they were skipped during parsing).
		// Say so: an empty file produced no page, no navigation entry and no
		// message, so the chapter simply was not in the book and the author
		// had nothing to go on.
		if parsed.htmlContent == "" && !p.Config.IsFilePreview() {
			issues = append(issues, projectIssue{
				Rule:    "empty-chapter",
				File:    parsed.chDef.File,
				Message: "chapter has no content; it produces no page and no navigation entry",
			})
			continue
		}

		// Bounds check: ensure flatChapters index is valid
		if i >= len(flatChapters) {
			p.Logger.Error("internal error: chapter index out of bounds", slog.Int("index", i), slog.Int("flatChapters_len", len(flatChapters)))
			continue
		}

		chDef := parsed.chDef
		body := bodies[i]
		for _, message := range body.wikiIssues {
			issues = append(issues, projectIssue{Rule: "unresolved-wikilink", File: chDef.File, Message: message})
		}
		headings := parsed.headings
		diagnostics := parsed.diagnostics
		flatChapter := flatChapters[i]

		// Collect diagnostic issues.
		for _, diag := range diagnostics {
			issues = append(issues, projectIssue{
				Rule:    diag.Rule,
				File:    chDef.File,
				Line:    diag.Line,
				Column:  diag.Column,
				Message: diag.Message,
			})
		}

		for _, name := range parsed.unknownVars {
			issues = append(issues, projectIssue{
				Rule:    "unknown-variable",
				File:    chDef.File,
				Message: fmt.Sprintf("unknown template variable {{ %s }} — left as literal text in the output", name),
			})
		}

		// Validate chapter title sequence.
		if headingWarning := ValidateChapterTitleSequence(chDef.Title, headings); headingWarning != nil {
			issues = append(issues, projectIssue{
				Rule:    headingWarning.Rule,
				File:    chDef.File,
				Line:    headingWarning.Line,
				Column:  headingWarning.Column,
				Message: headingWarning.Message,
			})
		}

		// Record chapter headings for later consistency validation.
		if len(headings) > 0 {
			chapterHeadingRecords = append(chapterHeadingRecords, chapterHeadingRecord{
				Depth:        flatChapter.Depth,
				File:         chDef.File,
				SummaryTitle: chDef.Title,
				Heading:      headings[0],
			})
		}

		// Determine chapter ID (prefer first heading ID, fallback to 1-based index).
		chapterID := fmt.Sprintf("chapter-%d", i+1)
		if len(headings) > 0 {
			chapterID = headings[0].ID
		}
		// Heading IDs are only unique within one parsed document, so chapters
		// that share a title ("Overview", "Summary", …) mint the same ID. That
		// ID becomes an ePub filename and a manifest key, where a collision
		// silently drops a whole chapter, so de-duplicate across the book.
		chapterID = uniqueChapterID(chapterID, seenChapterIDs)

		for _, id := range body.unresolvedRefs {
			issues = append(issues, projectIssue{
				Rule:    "unresolved-cross-reference",
				File:    chDef.File,
				Message: fmt.Sprintf("unknown cross-reference {{ref:%s}} — printed as literal text in the output", id),
			})
		}

		// The printed chapter title comes from the chapter definition, even
		// when the Markdown starts with prose or a lower-level heading. Give
		// that title its own entry before adding surviving body headings.
		allHeadings = append(allHeadings, toc.HeadingInfo{
			Level:         flatChapter.Depth + 1,
			Text:          chapterTOCTitle(chDef, headings),
			Label:         numbers.roots[i].Label,
			ID:            chapterID,
			Section:       chDef.Section,
			Chapter:       flatChapter.Depth == 0,
			SourceChapter: chapterID,
			SourceFile:    filepath.ToSlash(chDef.File),
		})
		bodyHeadings := headings
		rootHeadingID := ""
		if len(bodyHeadings) > 0 && (bodyHeadings[0].Level == 1 || body.titleAnchor != "") {
			rootHeadingID = bodyHeadings[0].ID
			bodyHeadings = bodyHeadings[1:]
		}
		for _, h := range bodyHeadings {
			allHeadings = append(allHeadings, toc.HeadingInfo{
				Level:         flatChapter.Depth + max(2, h.Level),
				Text:          h.Text,
				Label:         numbers.headings[i][h.ID].Label,
				ID:            h.ID,
				SourceChapter: chapterID,
				Subheading:    true,
			})
		}

		// Build heading tree for navigation. The chapter root is recognized by
		// its own heading id, not the book-wide chapterID: when two chapters
		// share a title the second one's chapterID is "overview-2" while its
		// heading is still "overview", and comparing the two left a stray
		// "Overview" entry in its sidebar that linked to the first chapter.
		headingTree := BuildHeadingTree(headings, rootHeadingID)
		numberNavHeadings(headingTree, numbers.headings[i])
		chaptersHTML = append(chaptersHTML, renderer.ChapterHTML{
			Title:       chDef.Title,
			Number:      numbers.chapterLabel(i, p.Config.Book.Language),
			ID:          chapterID,
			TitleAnchor: body.titleAnchor,
			Content:     body.html,
			Depth:       flatChapter.Depth,
			Headings:    ToRendererNavHeadings(headingTree),
			Section:     chDef.Section,
		})
		chapterFiles = append(chapterFiles, linkrewrite.NormalizePath(chDef.File))
		chapterMarkdown = append(chapterMarkdown, parsed.expandedContent)
	}

	// Validate that at least some chapters were processed.
	if len(chaptersHTML) == 0 {
		return nil, errors.New("no chapters were processed successfully (check chapter paths in book.yaml and run mdpress validate)")
	}

	// Validate book title consistency across chapters.
	for _, consistencyWarning := range validateBookTitleConsistency(chapterHeadingRecords) {
		issues = append(issues, projectIssue{
			Rule:    consistencyWarning.Diagnostic.Rule,
			File:    consistencyWarning.File,
			Line:    consistencyWarning.Diagnostic.Line,
			Column:  consistencyWarning.Diagnostic.Column,
			Message: consistencyWarning.Diagnostic.Message,
		})
	}

	// Check for unresolved markdown links. A failed check is reported, not
	// swallowed: silently skipping it disabled the warning for the whole book.
	// The chapters were read and expanded moments ago; check their links in
	// that text rather than reading every file from disk again.
	sources := make(map[string][]byte, len(parsedChapters))
	for _, parsed := range parsedChapters {
		if parsed.err == nil {
			sources[linkrewrite.NormalizePath(parsed.chDef.File)] = []byte(parsed.expandedContent)
		}
	}
	unresolvedLinks, unresolvedErr := FindUnresolvedMarkdownLinks(p.Config, sources)
	if unresolvedErr != nil {
		p.Logger.Warn("could not check Markdown links", slog.Any("error", unresolvedErr))
	}
	for _, item := range unresolvedLinks {
		issues = append(issues, projectIssue{
			Rule:    "unresolved-markdown-link",
			File:    item.Source,
			Message: fmt.Sprintf("Markdown link target is outside the build graph: %s", item.Target),
		})
	}

	return &chapterPipelineResult{
		Chapters:        chaptersHTML,
		ChapterFiles:    chapterFiles,
		ChapterMarkdown: chapterMarkdown,
		Issues:          issues,
		AllHeadings:     allHeadings,
		Resolver:        resolver,
		HeadingRecords:  chapterHeadingRecords,
	}, nil
}

// chapterBody is one chapter's text as the book prints it.
type chapterBody struct {
	html string
	// titleAnchor is the ID of a heading that was removed because the page
	// prints the chapter's title itself.
	titleAnchor    string
	wikiIssues     []string
	unresolvedRefs []string
}

// finishChapterBody resolves what the text of a parsed chapter says about the
// rest of the book: links to notes, cross-references, captions, glossary terms
// and heading numbers. It reads shared state only, so chapters are finished at
// the same time.
func (p *chapterPipeline) finishChapterBody(parsed *parsedChapterData, wiki WikiLinkResolver, resolver *crossref.Resolver, numbers map[string]headingNumber) chapterBody {
	var body chapterBody
	content := parsed.htmlContent
	if !p.Config.IsFilePreview() {
		content = wiki.publishedContent(parsed.chDef.File, content, func(message string) {
			body.wikiIssues = append(body.wikiIssues, message)
		})
	}
	content, body.unresolvedRefs = resolver.ProcessChapterHTMLWithUnresolved(parsed.chDef.File, content)
	content = resolver.AddCaptions(content)
	if p.Glossary != nil {
		content = p.Glossary.ProcessHTML(content)
	}

	// Remove duplicate leading h1 if it matches the SUMMARY title.
	// The template already renders chDef.Title as <h1 class="chapter-title">,
	// so having the same h1 in the content creates a duplicate.
	// A folder note also keeps the source heading and its anchor for Wikilinks.
	body.html = content
	if !p.Config.IsFilePreview() {
		body.html = stripDuplicateLeadingH1(content, parsed.chDef.Title)
	}
	body.html = insertHeadingNumbers(body.html, numbers)

	// Links still name the removed source heading even if another chapter
	// already claimed that ID for its title.
	if len(parsed.headings) > 0 {
		if id := parsed.headings[0].ID; id != "" && body.html != content && !linkrewrite.HasAnchor(body.html, id) {
			body.titleAnchor = id
		}
	}
	return body
}

// defaultEmbeddedChapterImageOptions embeds every image as a base64 data URI,
// which is what a single self-contained document needs. The PDF in particular
// cannot use file references: its HTML is served to Chrome over a local HTTP
// server for font loading, and Chrome blocks file:// URLs from HTTP pages.
func defaultEmbeddedChapterImageOptions() utils.ImageProcessingOptions {
	return utils.ImageProcessingOptions{
		EmbedLocalAsBase64:     true,
		EmbedRemoteAsBase64:    true,
		DownloadRemote:         true,
		CacheDir:               filepath.Join(utils.CacheRootDir(), "images"),
		MaxConcurrentDownloads: utils.DefaultMaxConcurrentDownloads,
	}
}

// fileRefChapterImageOptions keeps local images as files instead of inlining
// them.
//
// Formats that publish images as files -- the site and ePub -- used to receive
// every image base64-encoded into the chapter HTML and then immediately decode
// it back out to disk. The round trip's net effect on the output is nil, but
// base64 is 4/3 the size and each reference carries its own copy: a
// 200-chapter book sharing 4.4 MB of images held 1.16 GB of encoded image data
// in memory at once and peaked at 5 GB, against 32 MB for the same book with
// the images removed. Leaving the authored path in place lets each consumer
// read the file once, when it writes it.
//
// Remote images are unchanged: they are still downloaded and inlined, since
// nothing downstream would otherwise fetch them.
func fileRefChapterImageOptions() utils.ImageProcessingOptions {
	return utils.ImageProcessingOptions{
		EmbedLocalAsBase64:     false,
		EmbedRemoteAsBase64:    true,
		DownloadRemote:         true,
		CacheDir:               filepath.Join(utils.CacheRootDir(), "images"),
		MaxConcurrentDownloads: utils.DefaultMaxConcurrentDownloads,
	}
}

// headingOpenTagPattern matches an opening <h1>–<h6> tag, with or without
// attributes.
var headingOpenTagPattern = regexp.MustCompile(`(?i)<h([1-6])(?:\s[^>]*)?>`)

// firstHeadingMatch finds the first complete heading in htmlContent, returning
// the full-match start/end indices, the heading level (1–6), and the inner
// HTML. A heading counts only when it is closed at its own level: Go's RE2 has
// no backreferences, so the closing tag is located separately. Returns
// found=false if there is no heading.
//
// Many README files start with non-heading HTML (e.g. <div align="center">,
// badge images) before the title heading, so the heading need not be at the
// very start; stripDuplicateLeadingH1 decides whether what precedes it matters.
func firstHeadingMatch(htmlContent string) (fullMatch [2]int, level int, innerHTML string, found bool) {
	offset := 0
	for offset < len(htmlContent) {
		loc := headingOpenTagPattern.FindStringSubmatchIndex(htmlContent[offset:])
		if loc == nil {
			return fullMatch, 0, "", false
		}
		start, contentStart := offset+loc[0], offset+loc[1]
		tagLevel := htmlContent[offset+loc[2]]
		closing := "</h" + string(tagLevel) + ">"
		if end := indexASCIIFold(htmlContent[contentStart:], closing); end >= 0 {
			closeStart := contentStart + end
			return [2]int{start, closeStart + len(closing)}, int(tagLevel - '0'),
				htmlContent[contentStart:closeStart], true
		}
		// Unclosed at its own level (e.g. "<h2>…</h3>"): not a heading.
		offset = contentStart
	}
	return fullMatch, 0, "", false
}

// indexASCIIFold is strings.Index for an ASCII needle, ignoring ASCII case. It
// compares in place rather than lowercasing the haystack, whose byte offsets
// would shift for characters whose lower case has a different UTF-8 length.
func indexASCIIFold(s, needle string) int {
	for i := 0; i+len(needle) <= len(s); i++ {
		if strings.EqualFold(s[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

// stripDuplicateLeadingH1 removes the leading h1 from htmlContent to prevent
// duplicate headings in PDF bookmarks. The template already renders the
// SUMMARY.md title as <h1 class="chapter-title">, so any h1 in the content
// itself would produce a second bookmark entry.
//
// Removal rules:
//   - If the first heading is h1 and its text matches summaryTitle → remove
//     (exact duplicate, e.g. SUMMARY "前言" == file H1 "前言")
//   - If the first heading is h1 and its text differs → remove
//     (title mismatch, e.g. SUMMARY "前言" vs file H1 "区块链技术指南";
//     the SUMMARY title takes precedence via the template's chapter-title)
//   - If the first heading is h2–h6, leads the chapter and matches
//     summaryTitle → remove (sub-chapter whose Markdown heading echoes the
//     SUMMARY title)
//   - Otherwise an h2–h6 is kept: a heading that differs from the title, or
//     that follows prose, is part of the chapter content
//
// An h2–h6 "leads" the chapter when nothing but markup without visible text
// precedes it (e.g. <div align="center">, badge images). An h2 deep in the
// body that happened to repeat the chapter title used to be deleted.
func stripDuplicateLeadingH1(htmlContent, summaryTitle string) string {
	if summaryTitle == "" {
		return htmlContent
	}

	fullMatch, headingLevel, inner, found := firstHeadingMatch(htmlContent)
	if !found {
		return htmlContent
	}

	// Always strip the first h1 — the template already renders the chapter
	// title as <h1 class="chapter-title">. A second h1 in the content creates
	// a duplicate (or misleading) PDF bookmark entry regardless of whether the
	// text matches.
	shouldStrip := headingLevel == 1
	if !shouldStrip {
		leading := strings.TrimSpace(utils.StripHTMLTags(htmlContent[:fullMatch[0]])) == ""
		innerText := strings.TrimSpace(utils.StripHTMLTags(inner))
		shouldStrip = leading && innerText == strings.TrimSpace(summaryTitle)
	}

	if shouldStrip {
		return strings.TrimSpace(htmlContent[:fullMatch[0]] + htmlContent[fullMatch[1]:])
	}
	return htmlContent
}

// uniqueChapterID returns id, or id with a numeric suffix when the book
// already used it. seen tracks how many times each base ID has been handed
// out, mirroring how Goldmark disambiguates repeated heading slugs within a
// document — except this runs across the whole book, where chapter IDs become
// ePub filenames and manifest keys.
func uniqueChapterID(id string, seen map[string]int) string {
	count := seen[id]
	seen[id] = count + 1
	if count == 0 {
		return id
	}
	// Keep bumping in case the suffixed form was itself taken by a chapter
	// whose own title already ended in a number.
	for {
		candidate := fmt.Sprintf("%s-%d", id, count+1)
		if _, taken := seen[candidate]; !taken {
			seen[candidate] = 1
			return candidate
		}
		count++
	}
}

// chapterTOCTitle returns the title a chapter is listed under: the one its
// definition gives, else its opening H1, else a name made from its file.
func chapterTOCTitle(chDef config.ChapterDef, headings []markdown.HeadingInfo) string {
	if strings.TrimSpace(chDef.Title) != "" {
		return chDef.Title
	}
	if len(headings) > 0 && headings[0].Level == 1 && strings.TrimSpace(headings[0].Text) != "" {
		return headings[0].Text
	}
	return InferTitleFromPath(chDef.File)
}

// bookNumbers holds the numbers of a book's headings, by chapter position.
type bookNumbers struct {
	roots    []headingNumber            // each chapter's own title
	headings []map[string]headingNumber // the headings inside it, by id
}

// chapterLabel returns what a chapter's title is prefixed with: "Chapter 3"
// for a chapter, "3.2" for one nested under it, or nothing.
func (n bookNumbers) chapterLabel(chapter int, language string) string {
	if root := n.roots[chapter]; root.Chapter > 0 {
		return toc.ChapterLabel(language, root.Chapter)
	} else {
		return root.Label
	}
}

// ref returns the number a cross-reference prints for a chapter's heading.
// The heading that opens a chapter stands for the chapter itself.
func (n bookNumbers) ref(chapter, position int, id string) string {
	if number, ok := n.headings[chapter][id]; ok {
		return number.Ref
	}
	if position == 0 {
		return n.roots[chapter].Ref
	}
	return ""
}

// numberHeadings numbers every heading of the book before any of it is
// rendered, so that titles, contents and cross-references agree.
func (p *chapterPipeline) numberHeadings(flatChapters []FlattenedChapter, parsedChapters []parsedChapterData) bookNumbers {
	result := bookNumbers{
		roots:    make([]headingNumber, len(parsedChapters)),
		headings: make([]map[string]headingNumber, len(parsedChapters)),
	}
	// A single note read on its own is not a book.
	if p.Config.IsFilePreview() {
		return result
	}
	// Whether the first heading repeats the chapter's title, and the headings
	// left out of the numbering.
	repeats, excluded := make([]bool, len(parsedChapters)), make([]map[string]bool, len(parsedChapters))
	utils.ForEach(len(parsedChapters), func(i int) {
		parsed := &parsedChapters[i]
		repeats[i] = len(parsed.headings) > 0 && (parsed.headings[0].Level == 1 ||
			stripDuplicateLeadingH1(parsed.htmlContent, parsed.chDef.Title) != parsed.htmlContent)
		excluded[i] = unnumberedHeadingIDs(parsed.htmlContent)
	})
	type place struct {
		chapter int
		id      string
		root    bool
	}
	var (
		entries    []toc.HeadingInfo
		places     []place
		unnumbered = map[int]bool{}
	)
	for i := range parsedChapters {
		parsed := &parsedChapters[i]
		if parsed.htmlContent == "" || i >= len(flatChapters) {
			continue
		}
		depth := flatChapters[i].Depth
		entries = append(entries, toc.HeadingInfo{
			Level:      depth + 1,
			Text:       chapterTOCTitle(parsed.chDef, parsed.headings),
			Section:    parsed.chDef.Section,
			Chapter:    depth == 0,
			SourceFile: filepath.ToSlash(parsed.chDef.File),
		})
		places = append(places, place{chapter: i, root: true})
		body := parsed.headings
		// The heading that repeats the chapter's title is replaced by it.
		if repeats[i] {
			body = body[1:]
		}
		for _, h := range body {
			if excluded[i][h.ID] {
				unnumbered[len(entries)] = true
			}
			entries = append(entries, toc.HeadingInfo{Level: depth + max(2, h.Level), Text: h.Text, ID: h.ID, Subheading: true})
			places = append(places, place{chapter: i, id: h.ID})
		}
	}
	numbers := numberBookHeadings(entries, numberingOptions{
		Chapters:   p.Config.Output.TOCChapterNumbers && p.Config.OutlineFile != "",
		Sections:   p.Config.Output.SectionNumberMode(),
		Outline:    p.Config.OutlineFile != "",
		Depth:      p.Config.Output.SectionNumberLevels(),
		Unnumbered: unnumbered,
	})
	for at, where := range places {
		if where.root {
			result.roots[where.chapter] = numbers[at]
			continue
		}
		if result.headings[where.chapter] == nil {
			result.headings[where.chapter] = make(map[string]headingNumber)
		}
		// A repeated id belongs to the first heading that took it.
		if _, taken := result.headings[where.chapter][where.id]; !taken {
			result.headings[where.chapter][where.id] = numbers[at]
		}
	}
	return result
}

var (
	headingIDAttr    = regexp.MustCompile(`(?i)\sid="([^"]*)"`)
	headingClassAttr = regexp.MustCompile(`(?i)\sclass="([^"]*)"`)
)

// unnumberedHeadingIDs returns the headings the author took out of the
// numbering with {.unnumbered}, as Pandoc spells it.
func unnumberedHeadingIDs(htmlContent string) map[string]bool {
	var excluded map[string]bool
	for _, tag := range headingOpenTagPattern.FindAllString(htmlContent, -1) {
		class := headingClassAttr.FindStringSubmatch(tag)
		id := headingIDAttr.FindStringSubmatch(tag)
		if class == nil || id == nil || !slices.Contains(strings.Fields(class[1]), "unnumbered") {
			continue
		}
		if excluded == nil {
			excluded = make(map[string]bool)
		}
		excluded[html.UnescapeString(id[1])] = true
	}
	return excluded
}

// headingNumberClass marks the number added before a heading's own text.
// Readers and editors skip it: it is not part of the Markdown.
const headingNumberClass = "heading-number"

// insertHeadingNumbers writes each numbered heading's number as the first
// thing inside it. The Markdown, and so the heading's id, is left as written.
func insertHeadingNumbers(htmlContent string, numbers map[string]headingNumber) string {
	if len(numbers) == 0 {
		return htmlContent
	}
	done := make(map[string]bool, len(numbers))
	return headingOpenTagPattern.ReplaceAllStringFunc(htmlContent, func(tag string) string {
		id := headingIDAttr.FindStringSubmatch(tag)
		if id == nil {
			return tag
		}
		name := html.UnescapeString(id[1])
		label := numbers[name].Label
		if label == "" || done[name] {
			return tag
		}
		done[name] = true
		return tag + `<span class="` + headingNumberClass + `">` + html.EscapeString(label) + ` </span>`
	})
}

// numberNavHeadings gives a chapter's in-page navigation the same numbers.
func numberNavHeadings(items []navHeading, numbers map[string]headingNumber) {
	for i := range items {
		items[i].Number = numbers[items[i].ID].Label
		numberNavHeadings(items[i].Children, numbers)
	}
}

// InferTitleFromPath derives a chapter title from a file path.
func InferTitleFromPath(relPath string) string {
	// "chapter01/README.md" → "chapter01"
	// "preface.md" → "preface"
	// "part1/intro.md" → "part1/intro"
	name := filepath.ToSlash(relPath)

	// Strip the .md suffix.
	name = strings.TrimSuffix(name, ".md")
	name = strings.TrimSuffix(name, ".MD")

	// Use the parent directory when the file is named README.
	if strings.HasSuffix(strings.ToUpper(name), "/README") || strings.EqualFold(name, "README") {
		dir := filepath.ToSlash(filepath.Dir(relPath))
		if dir != "." {
			name = dir
		}
	}

	// Replace path separators with readable delimiters.
	name = strings.ReplaceAll(name, "/", " - ")

	// Uppercase the first rune (safe for multi-byte UTF-8 characters).
	runes := []rune(name)
	if len(runes) > 0 {
		runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
		name = string(runes)
	}

	return name
}
