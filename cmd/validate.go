// validate.go implements the validate subcommand.
// It checks the book config, referenced files, and image paths,
// then prints a readable validation report.
package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/plantuml"
	"github.com/yeasy/mdpress/pkg/utils"
)

var (
	validateReportPath string
	// validateStrict makes warning-level findings fail the run, mirroring
	// `mdpress doctor --strict`.
	validateStrict bool
)

// validateCmd validates project configuration and references.
var validateCmd = &cobra.Command{
	Use:   "validate [directory]",
	Short: "Validate project config and file references",
	Long: `Validate the book.yaml configuration, including:
  - Valid config syntax
  - Required fields such as title and chapters
  - Referenced .md files
  - Image paths referenced from Markdown
  - Cover image paths

For a multilingual book, validate checks every edition listed in LANGS.md.
An alternate --config with an explicit chapter list checks just that selection.

Pass --strict to exit with a non-zero status when any warning is reported
(for example a duplicate chapter entry or an unknown config key), which makes
mdpress validate usable as a CI gate. Without --strict only errors fail the run.

Examples:
  mdpress validate
  mdpress validate /path/to/book
  mdpress validate /path/to/book --report validate-report.json
  mdpress validate /path/to/book --strict
  mdpress validate --config path/to/book.yaml`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		targetDir := "."
		if len(args) > 0 {
			targetDir = args[0]
		}
		return executeValidate(cmd.Context(), targetDir)
	},
}

func init() {
	validateCmd.Flags().StringVar(&validateReportPath, "report", "", "Write validation report to .json or .md")
	validateCmd.Flags().BoolVar(&validateStrict, "strict", false, "Exit with a non-zero status when any warning is reported (useful as a CI gate)")
}

// validateResult represents a single validation result.
type validateResult struct {
	OK      bool   `json:"ok"`                // Whether the check passed.
	Warning bool   `json:"warning,omitempty"` // True for non-fatal warnings (OK is also true).
	Message string `json:"message"`           // Human-readable description.

	kind   string
	file   string
	line   int
	target string
	// ref is the reference as the source writes it, and suggestions are the
	// closest valid values, for the preview's one-click fixes.
	ref         string
	suggestions []string
}

// executeValidate runs the full validation flow.
func executeValidate(ctx context.Context, targetDir string) error {
	utils.Header("mdpress Validation")

	run := &validationRun{}
	// Keep all stale outline entries so that one run can identify every
	// missing file, including a translation whose entire outline is stale.
	ctx = config.WithChapterReview(ctx)
	cfg, configPath, err := run.loadConfig(ctx, targetDir)
	if err != nil {
		return err
	}
	if cfg == nil {
		// The config could not be loaded; the reasons are already recorded.
		return finalizeValidate(run.results, true, 0)
	}
	if build.AlternateOutline(cfg, configPath) {
		// As in build, an alternate outline selects exactly these chapters.
		cfg.LangsFile = ""
		cfg.ExcludedChapters = []string{}
	}

	printedSoFar := 0
	check := func(lang i18n.LangDef, child *config.BookConfig) error {
		run.edition = lang.Dir
		if lang.Dir != "" {
			run.pass("Language: %s (%s)", lang.Name, lang.Dir)
		}
		if child != cfg {
			run.checkUnknownConfigKeys(filepath.Join(cfg.BaseDir(), lang.Dir, "book.yaml"))
		}
		chapterCount := run.checkConfiguredFiles(child)
		// Print progress so far before the slow content validation step.
		if !quiet {
			printResults(run.results, printedSoFar)
			printedSoFar = len(run.results)
			fmt.Printf("\n  Validating chapter content (%d files)...\n", chapterCount)
		}
		return run.checkConfiguredContent(ctx, child)
	}

	multi, err := build.VisitLanguages(ctx, cfg, check)
	run.edition = ""
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		run.fail("Cannot validate languages in LANGS.md: %v", err)
	} else if !multi {
		if err := check(i18n.LangDef{}, cfg); err != nil {
			return err
		}
	}
	run.detectSpecialFiles(configPath)

	return finalizeValidate(run.results, run.hasError, printedSoFar)
}

// validationRun accumulates the results of one `mdpress validate` run.
type validationRun struct {
	delivery       *deliveryCollector
	edition        string // CLI only. Preview diagnostics stay relative to their own book.
	results        []validateResult
	hasError       bool
	showAllOrphans bool // Interactive checks offer an action for each file.
}

func (v *validationRun) projectPath(file string) string {
	if v.edition == "" || v.edition == i18n.RootDir || file == "" || filepath.IsAbs(file) {
		return file
	}
	return filepath.ToSlash(filepath.Join(v.edition, file))
}

func (v *validationRun) pass(format string, args ...any) {
	v.results = append(v.results, validateResult{OK: true, Message: fmt.Sprintf(format, args...)})
}

func (v *validationRun) warn(format string, args ...any) {
	v.warnAt("", 0, format, args...)
}

func (v *validationRun) warnAt(file string, line int, format string, args ...any) {
	v.results = append(v.results, validateResult{OK: true, Warning: true, Message: fmt.Sprintf(format, args...), file: file, line: line})
}

func (v *validationRun) fail(format string, args ...any) {
	v.failAt("", 0, format, args...)
}

func (v *validationRun) failAt(file string, line int, format string, args ...any) {
	v.results = append(v.results, validateResult{Message: fmt.Sprintf(format, args...), file: file, line: line})
	v.hasError = true
}

// The CLI prints progress between the two phases; the preview runs both
// without printing or writing a report.
func (v *validationRun) checkConfiguredFiles(cfg *config.BookConfig) int {
	flatChapters := config.FlattenChapters(cfg.Chapters)
	v.checkRequiredFields(cfg)
	v.checkChapterFiles(cfg, flatChapters)
	v.checkReferencedAssets(cfg)
	v.checkImageReferences(cfg, flatChapters)
	return len(flatChapters)
}

func (v *validationRun) checkConfiguredContent(ctx context.Context, cfg *config.BookConfig) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	chapterAnchors := v.checkChapterContent(ctx, cfg)
	if err := ctx.Err(); err != nil {
		return err
	}
	v.checkMarkdownLinks(cfg, chapterAnchors)
	if err := ctx.Err(); err != nil {
		return err
	}
	if !cfg.IsSingleFileExport() {
		v.checkOrphanFiles(cfg)
	}
	// A book opened despite stale entries still reports each one.
	for _, missing := range cfg.MissingChapters {
		outline := cfg.OutlineSourceName()
		v.failAt(outline, 0, "%s lists a chapter whose file is missing: %s", v.projectPath(outline), v.projectPath(missing.File))
		result := &v.results[len(v.results)-1]
		result.kind, result.target = "missing-chapter", missing.File
	}
	return ctx.Err()
}

// loadConfig resolves the project the way build does — an explicit --config
// first, then the target directory's book.yaml, then auto-discovery. A nil
// config with a nil error means the project could not be loaded and the
// reasons are already recorded as failures.
func (v *validationRun) loadConfig(ctx context.Context, targetDir string) (*config.BookConfig, string, error) {
	absTargetDir, absErr := filepath.Abs(targetDir)
	if absErr != nil {
		return nil, "", fmt.Errorf("validation failed: cannot resolve target directory: %w", absErr)
	}

	// An explicit --config wins over the target directory's own book.yaml.
	sourceDir := ""
	if targetDir != "." {
		sourceDir = absTargetDir
	}
	configPath, allowDiscovery := resolveConfigPath(sourceDir)
	if !allowDiscovery && !utils.FileExists(configPath) {
		return nil, "", build.MissingConfigError(configPath)
	}

	if !utils.FileExists(configPath) {
		cfg, err := config.Discover(ctx, absTargetDir)
		if err != nil {
			v.fail("No buildable project found: %v", err)
			return nil, "", nil
		}
		v.pass("No book.yaml found, using auto-discovery from: %s", cfg.BaseDir())
		return cfg, filepath.Join(cfg.BaseDir(), "book.yaml"), nil
	}

	v.pass("Config file found: %s", configPath)
	cfg, err := config.Load(configPath)
	// A stale root outline must not prevent checking its translations. Keep
	// the complete validation errors (including missing files) if the YAML
	// has other problems and cannot be loaded even for review.
	if err != nil && config.IsAutomaticMarkdown(filepath.Join(filepath.Dir(configPath), "LANGS.md")) {
		if reviewed, reviewErr := config.LoadProject(ctx, configPath, ""); reviewErr == nil {
			cfg, err = reviewed, nil
		}
	}
	if err != nil {
		// Load reports every problem it found, not just the first, so give
		// each one its own line: a book.yaml with five mistakes should take
		// one run to diagnose, not five.
		for _, problem := range config.ValidationErrors(err) {
			v.fail("Invalid config: %v", problem)
		}
		return nil, "", nil
	}
	v.pass("Config syntax is valid")
	v.checkUnknownConfigKeys(configPath)
	return cfg, configPath, nil
}

// Unknown keys parse fine but are dropped on load.
func (v *validationRun) checkUnknownConfigKeys(configPath string) {
	if configPath == "" {
		return
	}
	if data, err := utils.ReadFile(configPath); err == nil {
		for _, key := range config.FindUnknownKeys(data) {
			v.warnAt(filepath.Base(configPath), key.Line, "Unknown config key %q — ignored (%s)", key.Path, key.Hint())
			result := &v.results[len(v.results)-1]
			result.kind = "unknown-config-key"
			result.ref = key.Path[strings.LastIndex(key.Path, ".")+1:]
			if key.Suggestion != "" && !strings.Contains(key.Suggestion, ".") {
				result.suggestions = []string{key.Suggestion}
			}
		}
	}
}

// checkRequiredFields reports the book title, author and chapter list.
func (v *validationRun) checkRequiredFields(cfg *config.BookConfig) {
	switch cfg.Book.Title {
	case "":
		v.fail("Missing book title (book.title)")
	case config.DefaultBookTitle:
		// The placeholder means book.title never took effect — usually a typo
		// or wrong nesting. Reporting it as a pass hid exactly that.
		v.warn("Title is still the placeholder %q — set book.title", config.DefaultBookTitle)
	default:
		v.pass("Title: %s", cfg.Book.Title)
	}

	if cfg.Book.Author == "" {
		v.warn("Missing author (book.author) (recommended)")
		v.results[len(v.results)-1].kind = "missing-author"
	} else {
		v.pass("Author: %s", cfg.Book.Author)
	}

	// Each missing file gets its own issue in checkConfiguredContent.
	if len(cfg.Chapters) == 0 && len(cfg.MissingChapters) == 0 {
		v.fail("No chapters defined (chapters)")
	} else if len(cfg.Chapters) != 0 {
		v.pass("Chapter count: %d", countChapterDefs(cfg.Chapters))
	}
}

// checkChapterFiles reports missing chapter files and chapters listed twice.
func (v *validationRun) checkChapterFiles(cfg *config.BookConfig, flatChapters []config.ChapterDef) {
	// A file listed twice does not produce two pages: the generators key their
	// output on the source path, so the duplicate silently overwrites the first
	// entry — its title disappears and the page can end up renamed. The list
	// still looks right in book.yaml, which is why this needs saying out loud.
	firstListing := make(map[string]string, len(flatChapters))
	for _, ch := range flatChapters {
		key := linkrewrite.NormalizePath(ch.File)
		if previous, seen := firstListing[key]; seen {
			v.warnAt(ch.File, 0, "Duplicate chapter entry: %s is listed more than once (as %q and %q) — only one of them will be built", v.projectPath(ch.File), previous, ch.Title)
		} else {
			firstListing[key] = ch.Title
		}

		if utils.FileExists(cfg.ResolvePath(ch.File)) {
			v.pass("Chapter file found: %s", v.projectPath(ch.File))
		} else {
			v.failAt(ch.File, 0, "Chapter file not found: %s", v.projectPath(ch.File))
			v.results[len(v.results)-1].kind = "missing-chapter"
		}
	}
}

// checkReferencedAssets reports the cover image and custom stylesheet.
func (v *validationRun) checkReferencedAssets(cfg *config.BookConfig) {
	if cfg.Book.Cover.Image != "" {
		if utils.FileExists(cfg.ResolvePath(cfg.Book.Cover.Image)) {
			v.pass("Cover image found: %s", v.projectPath(cfg.Book.Cover.Image))
		} else {
			v.failAt(cfg.Book.Cover.Image, 0, "Cover image not found: %s", v.projectPath(cfg.Book.Cover.Image))
		}
	}

	if cfg.Style.CustomCSS != "" {
		if utils.FileExists(cfg.ResolvePath(cfg.Style.CustomCSS)) {
			v.pass("Custom CSS found: %s", v.projectPath(cfg.Style.CustomCSS))
		} else {
			v.failAt(cfg.Style.CustomCSS, 0, "Custom CSS not found: %s", v.projectPath(cfg.Style.CustomCSS))
		}
	}
}

// checkImageReferences reports local images the chapters reference but the
// project does not contain.
func (v *validationRun) checkImageReferences(cfg *config.BookConfig, flatChapters []config.ChapterDef) {
	parser := build.NewChapterParser(cfg, nil, nil)
	imageErrors := 0
	imageChecked := 0
	partialSite := v.delivery != nil && build.ContainsFormat(cfg.Output.Formats, "site") && cfg.IsPartialEdition()
	for _, ch := range flatChapters {
		filePath := cfg.ResolvePath(ch.File)
		if !utils.FileExists(filePath) {
			continue
		}
		var siteRoot func(string, int)
		if partialSite {
			siteRoot = func(src string, line int) {
				v.warnAt(ch.File, line, "Site-root image %s is not copied in a selected export. Supply it at the website root or use a path relative to the chapter.", src)
				result := &v.results[len(v.results)-1]
				result.kind, result.target = "site-root-image", src
			}
		}
		images, err := parser.InspectImages(filePath, siteRoot)
		if err != nil {
			continue
		}
		for _, image := range images {
			imageChecked++
			if image.Found && v.delivery != nil {
				v.delivery.image(cfg.BaseDir(), ch.File, image.Resolved)
			}
			if !image.Found {
				img := image.Path
				v.failAt(ch.File, image.Line, "Image not found: %s (referenced from %s)", img, v.projectPath(ch.File))
				result := &v.results[len(v.results)-1]
				result.kind, result.ref = "missing-image", img
				result.target = filepath.ToSlash(filepath.Join(filepath.Dir(ch.File), img))
				imageErrors++
			}
		}
	}
	if imageChecked > 0 && imageErrors == 0 {
		v.pass("Image reference check passed (%d images)", imageChecked)
	}
}

// checkChapterContent parses every chapter and reports numbering, title and
// Mermaid problems. It returns the heading ids each chapter publishes, for the
// link check.
func (v *validationRun) checkChapterContent(ctx context.Context, cfg *config.BookConfig) map[string]map[string]struct{} {
	contentIssues, contentWarnings, chapterAnchors, contentErr := inspectChapterContentFor(ctx, cfg, v.delivery)
	switch {
	case contentErr != nil:
		v.fail("Content validation failed: %v", contentErr)
	case len(contentIssues) == 0 && len(contentWarnings) == 0:
		v.pass("Chapter numbering, title, and Mermaid checks passed")
	default:
		if len(contentIssues) == 0 {
			v.pass("Chapter numbering and Mermaid checks passed")
		}
		for _, issue := range contentIssues {
			v.failAt(issue.file, issue.line, "%s", v.chapterMessage(issue))
			result := &v.results[len(v.results)-1]
			result.kind, result.target = issue.kind, issue.target
		}
		for _, warning := range contentWarnings {
			v.warnAt(warning.file, warning.line, "%s", v.chapterMessage(warning))
		}
	}
	return chapterAnchors
}

// Chapter diagnostics are already formatted by the shared parser. Qualify
// the source once, leaving code snippets and link destinations as written.
func (v *validationRun) chapterMessage(issue chapterValidationFinding) string {
	if issue.file == "" || v.edition == "" || v.edition == i18n.RootDir {
		return issue.message
	}
	if strings.Contains(issue.message, issue.file) {
		return strings.Replace(issue.message, issue.file, v.projectPath(issue.file), 1)
	}
	return v.projectPath(issue.file) + ": " + issue.message
}

// checkMarkdownLinks reports links that leave the build graph and anchors
// that name no heading on the target page.
func (v *validationRun) checkMarkdownLinks(cfg *config.BookConfig, chapterAnchors map[string]map[string]struct{}) {
	unresolvedLinks, deadAnchors, linkErr := build.FindMarkdownLinkIssues(cfg, chapterAnchors)
	switch {
	case linkErr != nil:
		v.fail("Markdown link check failed: %v", linkErr)
	case len(unresolvedLinks) == 0 && len(deadAnchors) == 0:
		v.pass("Markdown chapter link and anchor check passed")
	default:
		for _, item := range unresolvedLinks {
			v.failAt(item.Source, item.Line, "Markdown link target is outside the build graph: %s (referenced from %s)", item.Target, v.projectPath(item.Source))
			result := &v.results[len(v.results)-1]
			result.kind, result.ref = "link-target", item.Target
			result.target = linkrewrite.NormalizePath(filepath.Join(filepath.Dir(item.Source), item.Target))
		}
		// A dead #fragment still renders as a working-looking link; it just
		// lands the reader at the top of the page. Report it, but as a
		// warning: raw HTML and plugins can inject ids mdpress cannot see.
		for _, item := range deadAnchors {
			v.warnAt(item.Source, item.Line, "Link anchor not found in %s: %s (referenced from %s)", v.projectPath(item.Target), item.Link, v.projectPath(item.Source))
			result := &v.results[len(v.results)-1]
			result.kind, result.ref, result.target = "link-anchor", item.Link, item.Target
			result.suggestions = item.Suggestions
		}
	}
}

// checkOrphanFiles reports Markdown files no chapter list points at.
func (v *validationRun) checkOrphanFiles(cfg *config.BookConfig) {
	orphans := cfg.ExcludedChapters
	if orphans == nil {
		var err error
		orphans, err = config.UnlistedMarkdownFiles(cfg)
		if err != nil {
			return
		}
	}
	if len(orphans) == 0 {
		return
	}
	// A long list is almost always one mistake (a directory that was never
	// registered), so show enough to recognize it and then summarize.
	const orphanListLimit = 10
	shown := orphans
	if !v.showAllOrphans && len(shown) > orphanListLimit {
		shown = shown[:orphanListLimit]
	}
	for _, orphan := range shown {
		v.results = append(v.results, validateResult{OK: true, Warning: true, kind: "unlisted-chapter", file: orphan,
			Message: "Markdown file is in no chapter list and will not be built: " + v.projectPath(orphan)})
	}
	if len(orphans) > len(shown) {
		v.warn("... and %d more Markdown file(s) in no chapter list", len(orphans)-len(shown))
	}
}

// detectSpecialFiles notes the GitBook special files beside the config.
func (v *validationRun) detectSpecialFiles(configPath string) {
	configDir := filepath.Dir(configPath)
	if absDir, err := filepath.Abs(configDir); err == nil {
		configDir = absDir
	}
	for _, special := range []struct{ file, desc string }{
		{"SUMMARY.md", "table of contents definition"},
		{"GLOSSARY.md", "glossary definition"},
		{"LANGS.md", "multi-language configuration"},
	} {
		if config.IsAutomaticMarkdown(filepath.Join(configDir, special.file)) {
			v.pass("Detected %s (%s)", special.file, special.desc)
		}
	}
}

// printResults prints validation results, optionally skipping already-printed ones.
func printResults(results []validateResult, skipFirst ...int) {
	if quiet {
		// Quiet means "errors only", not "silence". Suppressing the failures
		// too left CI users with a non-zero exit, the line "fix the issues
		// above", and nothing above. Under --strict warnings are failures, so
		// they have to be printed for the same reason.
		for _, r := range results {
			switch {
			case !r.OK:
				utils.Error("%s", r.Message)
			case r.Warning && validateStrict:
				utils.Warning("%s", r.Message)
			}
		}
		return
	}
	skip := 0
	if len(skipFirst) > 0 {
		skip = skipFirst[0]
	}
	fmt.Println()
	for i, r := range results {
		if i < skip {
			continue
		}
		if r.Warning {
			utils.Warning("%s", r.Message)
		} else if r.OK {
			utils.Success("%s", r.Message)
		} else {
			utils.Error("%s", r.Message)
		}
	}
}

// extractImagePaths extracts image references from a Markdown file.
func extractImagePaths(filePath string) ([]string, error) {
	images, err := build.NewChapterParser(nil, nil, nil).LocalImages(filePath)
	var paths []string
	for _, image := range images {
		paths = append(paths, image.Path)
	}
	return paths, err
}

type chapterValidationFinding struct {
	kind, target string
	file         string
	line         int
	message      string
}

func chapterFindingAt(file string, line int, format string, args ...any) chapterValidationFinding {
	return chapterValidationFinding{file: file, line: line, message: fmt.Sprintf(format, args...)}
}

func validationMessages(findings []chapterValidationFinding) []string {
	var messages []string
	for _, item := range findings {
		messages = append(messages, item.message)
	}
	return messages
}

func validateChapterContentAndSequence(cfg *config.BookConfig) ([]string, []string, map[string]map[string]struct{}, error) {
	issues, warnings, headingIDs, err := inspectChapterContent(context.Background(), cfg)
	return validationMessages(issues), validationMessages(warnings), headingIDs, err
}

// inspectChapterContent parses every chapter once and collects its published
// heading IDs, so the link check can verify fragments without parsing it again.
func inspectChapterContent(ctx context.Context, cfg *config.BookConfig) (issues []chapterValidationFinding, warnings []chapterValidationFinding, headingIDs map[string]map[string]struct{}, err error) {
	return inspectChapterContentFor(ctx, cfg, nil)
}

func inspectChapterContentFor(ctx context.Context, cfg *config.BookConfig, delivery *deliveryCollector) (issues []chapterValidationFinding, warnings []chapterValidationFinding, headingIDs map[string]map[string]struct{}, err error) {
	issues = inspectChapterSequence(cfg.Chapters)
	// The same reader and parser the build uses: a chapter validate parsed
	// differently (raw CR line endings, unexpanded {{ book.version }}, other
	// parser options) produced heading ids the published page does not have,
	// and the link check then reported live anchors as dead.
	chapters := build.NewChapterParser(cfg, nil, nil)
	wiki := build.NewWikiLinkResolver(cfg, false)
	headingIDs = make(map[string]map[string]struct{})
	attachmentFormat := "site"
	if build.ContainsFormat(cfg.Output.Formats, "epub") {
		attachmentFormat = "epub"
	} else if build.ContainsFormat(cfg.Output.Formats, "html") {
		attachmentFormat = "html"
	}
	plantUMLDiagrams := 0
	diagrams := newMermaidValidator()
	defer diagrams.close()

	for chapterIndex, flat := range build.FlattenChaptersWithDepth(cfg.Chapters) {
		if err := ctx.Err(); err != nil {
			return issues, warnings, headingIDs, err
		}
		file := flat.Def.File
		doc, loadErr := chapters.Load(cfg.ResolvePath(file), file)
		if loadErr != nil {
			return issues, warnings, headingIDs, loadErr
		}
		htmlContent, headings, diagnostics := doc.HTML, doc.Headings, doc.Diagnostics
		htmlContent = wiki.PublishedContent(file, htmlContent, func(message string) {
			warnings = append(warnings, chapterFindingAt(file, 0, "%s: %s", file, message))
		})
		selection := attachment.Selection{Mode: cfg.AttachmentMode, Answer: markdown.IsAssistantNote(doc.Markdown), SelectedFiles: cfg.IsPartialEdition()}
		if delivery != nil {
			flat.Def.Title = flat.PublishedTitle(headings)
			delivery.chapter(flat, doc.Markdown)
			selection.Visit = delivery.downloads.Visit
			if build.ContainsFormat(cfg.Output.Formats, "site") {
				selection.Navigation = delivery.downloads.Navigation
			}
		}
		htmlContent = selection.Apply(htmlContent, cfg.BaseDir(), filepath.Dir(file))
		attachment.Check(htmlContent, cfg.BaseDir(), filepath.Dir(file), attachmentFormat, func(err error) {
			finding := chapterFindingAt(file, 0, "%s: %v", file, err)
			finding.kind = "attachment"
			var script *attachment.UnpackagedScript
			if errors.As(err, &script) {
				finding.kind, finding.target = "unpackaged-site-attachment", script.Path
			}
			issues = append(issues, finding)
		})

		ids := make(map[string]struct{}, len(headings))
		for _, h := range headings {
			if h.ID != "" {
				ids[h.ID] = struct{}{}
			}
		}
		headingIDs[linkrewrite.NormalizePath(file)] = ids

		// The build silently drops a chapter that renders to nothing — no
		// page, no sidebar entry — and the only trace is a WARN in the build
		// log. A chapter truncated to 0 bytes by a bad merge therefore shipped
		// past `validate --strict`, which is the gate that exists so nobody
		// has to read build logs. Test emptiness exactly the way
		// cmd/chapter_pipeline.go does so the two cannot drift apart.
		if htmlContent == "" {
			issues = append(issues, chapterFindingAt(file, 0, "Empty chapter %s: it has no content, so it produces no page and no navigation entry", file))
		}

		if diag := build.ValidateChapterTitleSequence(flat.Def.Title, headings); diag != nil {
			issues = append(issues, chapterFindingAt(file, diag.Line, "Chapter title numbering mismatch: %s (rule=%s)", file, diag.Rule))
		}

		// A SUMMARY title differing from the file's first heading is not
		// flagged: a short sidebar label over a longer page heading ("FAQ"
		// over "Frequently Asked Questions") is the normal shape of a docs
		// site, GitBook defines the link text as independent of the page,
		// and the precedence is well-defined. The old warning fired 29
		// times on this project's own manual without catching anything.

		for _, diag := range diagnostics {
			switch {
			case strings.HasPrefix(diag.Rule, "mermaid-"):
				issues = append(issues, chapterFindingAt(file, diag.Line, "Mermaid issue in %s at %d:%d: %s", file, diag.Line, diag.Column, diag.Message))
			case diag.Rule == "unclosed-code-fence":
				// Silently swallows the rest of the chapter, so it belongs in
				// the report a user runs precisely to catch that.
				issues = append(issues, chapterFindingAt(file, diag.Line, "Unclosed code block in %s at %d:%d: %s", file, diag.Line, diag.Column, diag.Message))
			case diag.Rule == "unsupported-wiki-embed":
				warnings = append(warnings, chapterFindingAt(file, diag.Line, "%s:%d:%d: %s", file, diag.Line, diag.Column, diag.Message))
			case diag.Rule == "gitbook-tag":
				// The tag reaches the reader as literal text. The build warned
				// about it while validate stayed silent, so the CI gate passed
				// a manual whose mis-nested fences had left one exposed.
				warnings = append(warnings, chapterFindingAt(file, diag.Line, "GitBook tag in %s at %d:%d: %s", file, diag.Line, diag.Column, diag.Message))
			}
		}
		if markdown.NeedsMermaid(htmlContent) {
			for _, issue := range diagrams.check(ctx, htmlContent, chapterIndex, file) {
				issues = append(issues, chapterValidationFinding{file: file, message: issue})
			}
		}
		plantUMLDiagrams += plantuml.CountDiagrams(htmlContent)
	}
	if err := ctx.Err(); err != nil {
		return issues, warnings, headingIDs, err
	}
	if msg := build.PlantUMLAvailabilityWarning(cfg, plantUMLDiagrams); msg != "" {
		warnings = append(warnings, chapterValidationFinding{message: msg})
	}
	if msg := diagrams.warning(); msg != "" {
		warnings = append(warnings, chapterValidationFinding{message: msg})
	}

	return issues, warnings, headingIDs, nil
}

func validateChapterSequence(chapters []config.ChapterDef) []string {
	return validationMessages(inspectChapterSequence(chapters))
}

func inspectChapterSequence(chapters []config.ChapterDef) []chapterValidationFinding {
	var issues []chapterValidationFinding
	var walk func([]config.ChapterDef, int)
	walk = func(items []config.ChapterDef, depth int) {
		prevSeq := []int(nil)
		prevStyle := ""
		prevTitle := ""
		for _, ch := range items {
			style := build.TitleSequenceStyle(ch.Title)
			seq, ok := parseSequenceParts(ch.Title)
			if ok {
				if prevStyle == style && len(prevSeq) == len(seq) && len(seq) > 0 {
					expected := append([]int(nil), prevSeq...)
					expected[len(expected)-1]++
					if !slices.Equal(expected, seq) {
						issues = append(issues, chapterFindingAt(ch.File, 0, "Chapter sequence gap or mismatch at depth %d: expected %s after %q, got %q",
							depth, formatSequenceParts(expected), prevTitle, ch.Title))
					}
				}
				prevSeq = seq
				prevStyle = style
				prevTitle = ch.Title
			}
			if len(ch.Sections) > 0 {
				walk(ch.Sections, depth+1)
			}
		}
	}

	walk(chapters, 0)
	return issues
}

var relaxedChineseTitleSequencePattern = regexp.MustCompile(`^\s*第\s*([一二三四五六七八九十百零〇两\d]+)\s*([章节篇部卷])(?:[\s:：、．.—-]|$)`)

func parseSequenceParts(title string) ([]int, bool) {
	if matches := build.DecimalTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		return splitSequenceParts(matches[1])
	}
	if matches := build.EnglishTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		return splitSequenceParts(matches[1])
	}
	if matches := relaxedChineseTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		value := build.ParseChineseOrdinal(matches[1])
		if value <= 0 && !strings.ContainsAny(matches[1], "零〇0") {
			return nil, false
		}
		return []int{value}, true
	}
	return nil, false
}

func splitSequenceParts(raw string) ([]int, bool) {
	parts := strings.Split(raw, ".")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		out = append(out, value)
	}
	return out, true
}

func formatSequenceParts(parts []int) string {
	if len(parts) == 0 {
		return ""
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		out = append(out, strconv.Itoa(part))
	}
	return strings.Join(out, ".")
}

type validationReport struct {
	Status      string           `json:"status"`
	TotalChecks int              `json:"total_checks"`
	Passed      int              `json:"passed"`
	Failed      int              `json:"failed"`
	Warnings    int              `json:"warnings"`
	Strict      bool             `json:"strict"`
	Results     []validateResult `json:"results"`
}

func finalizeValidate(results []validateResult, hasError bool, alreadyPrinted ...int) error {
	passed, failed := summarizeValidationResults(results)
	warned := 0
	for _, r := range results {
		if r.Warning {
			warned++
		}
	}

	// In strict mode warnings are failures, so the report has to say "failed"
	// too — a report that reads "passed" next to a non-zero exit code is worse
	// than no report at all.
	strictFailure := validateStrict && warned > 0

	if validateReportPath != "" {
		if err := writeValidationReport(validateReportPath, validationReport{
			Status:      validationStatus(hasError || strictFailure),
			TotalChecks: len(results),
			Passed:      passed,
			Failed:      failed,
			Warnings:    warned,
			Strict:      validateStrict,
			Results:     results,
		}); err != nil {
			return fmt.Errorf("validation failed to write report: %w", err)
		}
	}

	skip := 0
	if len(alreadyPrinted) > 0 {
		skip = alreadyPrinted[0]
	}
	printResults(results, skip)

	if !quiet {
		fmt.Println()
		warnSuffix := ""
		if warned > 0 {
			warnSuffix = fmt.Sprintf(", %s %s", utils.Yellow(strconv.Itoa(warned)), warningNoun(warned))
		}
		if hasError {
			fmt.Printf("  %s %d checks total, %s passed, %s failed%s\n",
				utils.Red("Result:"),
				len(results),
				utils.Green(strconv.Itoa(passed)),
				utils.Red(strconv.Itoa(failed)),
				warnSuffix,
			)
			fmt.Println()
		} else if warned > 0 {
			label := utils.Green("Result:")
			mark := " ✓"
			if strictFailure {
				label = utils.Red("Result:")
				mark = " (failed: --strict)"
			}
			fmt.Printf("  %s %d checks passed, %s %s%s\n",
				label,
				passed,
				utils.Yellow(strconv.Itoa(warned)), warningNoun(warned),
				mark,
			)
			fmt.Println()
		} else {
			fmt.Printf("  %s all %d checks passed ✓\n",
				utils.Green("Result:"),
				len(results),
			)
			fmt.Println()
		}
	}

	if hasError {
		return errors.New("validation failed; fix the issues above and try again")
	}
	if strictFailure {
		return fmt.Errorf("validation found %d warning(s) (run without --strict to ignore)", warned)
	}
	return nil
}

func summarizeValidationResults(results []validateResult) (passed int, failed int) {
	for _, r := range results {
		if r.OK && !r.Warning {
			passed++
		} else if !r.OK {
			failed++
		}
		// Warnings are counted separately (not in passed or failed).
	}
	return passed, failed
}

func validationStatus(hasError bool) string {
	if hasError {
		return "failed"
	}
	return "passed"
}

func writeValidationReport(path string, report validationReport) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve report path: %w", err)
	}
	if err := utils.EnsureDir(filepath.Dir(absPath)); err != nil {
		return fmt.Errorf("create report directory: %w", err)
	}

	switch strings.ToLower(filepath.Ext(absPath)) {
	case ".json":
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal report: %w", err)
		}
		return os.WriteFile(absPath, data, 0o644)
	case ".md":
		return os.WriteFile(absPath, []byte(renderValidationMarkdown(report)), 0o644)
	default:
		return fmt.Errorf("unsupported report extension: %s (use .json or .md)", filepath.Ext(absPath))
	}
}

func renderValidationMarkdown(report validationReport) string {
	var b strings.Builder
	b.WriteString("# mdpress Validation Report\n\n")
	fmt.Fprintf(&b, "- Status: %s\n", report.Status)
	fmt.Fprintf(&b, "- Total checks: %d\n", report.TotalChecks)
	fmt.Fprintf(&b, "- Passed: %d\n", report.Passed)
	fmt.Fprintf(&b, "- Failed: %d\n\n", report.Failed)
	b.WriteString("## Results\n\n")
	for _, result := range report.Results {
		status := "PASS"
		if !result.OK {
			status = "FAIL"
		}
		fmt.Fprintf(&b, "- [%s] %s\n", status, result.Message)
	}
	return b.String()
}

func warningNoun(count int) string {
	if count == 1 {
		return "warning"
	}
	return "warnings"
}
