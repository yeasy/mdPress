// validate.go implements the validate subcommand.
// It checks the book config, referenced files, and image paths,
// then prints a readable validation report.
package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/config"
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
	cfg, configPath, err := run.loadConfig(ctx, targetDir)
	if err != nil {
		return err
	}
	if cfg == nil {
		// The config could not be loaded; the reasons are already recorded.
		return finalizeValidate(run.results, true, 0)
	}

	chapterCount := run.checkConfiguredFiles(cfg)

	// Print progress so far before the slow content validation step.
	printedSoFar := 0
	if !quiet {
		printResults(run.results)
		printedSoFar = len(run.results)
		fmt.Printf("\n  Validating chapter content (%d files)...\n", chapterCount)
	}

	if err := run.checkConfiguredContent(ctx, cfg); err != nil {
		return err
	}
	run.detectSpecialFiles(configPath)

	return finalizeValidate(run.results, run.hasError, printedSoFar)
}

// validationRun accumulates the results of one `mdpress validate` run.
type validationRun struct {
	results        []validateResult
	hasError       bool
	showAllOrphans bool // Interactive checks offer an action for each file.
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
		v.results = append(v.results, validateResult{OK: false, kind: "missing-chapter", file: cfg.OutlineSourceName(),
			target: missing.File, Message: fmt.Sprintf("%s lists a chapter whose file is missing: %s", cfg.OutlineSourceName(), missing.File)})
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
		return nil, "", errExplicitConfigMissing(configPath)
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

	if len(cfg.Chapters) == 0 {
		v.fail("No chapters defined (chapters)")
	} else {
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
			v.warnAt(ch.File, 0, "Duplicate chapter entry: %s is listed more than once (as %q and %q) — only one of them will be built", ch.File, previous, ch.Title)
		} else {
			firstListing[key] = ch.Title
		}

		if utils.FileExists(cfg.ResolvePath(ch.File)) {
			v.pass("Chapter file found: %s", ch.File)
		} else {
			v.failAt(ch.File, 0, "Chapter file not found: %s", ch.File)
			v.results[len(v.results)-1].kind = "missing-chapter"
		}
	}
}

// checkReferencedAssets reports the cover image and custom stylesheet.
func (v *validationRun) checkReferencedAssets(cfg *config.BookConfig) {
	if cfg.Book.Cover.Image != "" {
		if utils.FileExists(cfg.ResolvePath(cfg.Book.Cover.Image)) {
			v.pass("Cover image found: %s", cfg.Book.Cover.Image)
		} else {
			v.failAt(cfg.Book.Cover.Image, 0, "Cover image not found: %s", cfg.Book.Cover.Image)
		}
	}

	if cfg.Style.CustomCSS != "" {
		if utils.FileExists(cfg.ResolvePath(cfg.Style.CustomCSS)) {
			v.pass("Custom CSS found: %s", cfg.Style.CustomCSS)
		} else {
			v.failAt(cfg.Style.CustomCSS, 0, "Custom CSS not found: %s", cfg.Style.CustomCSS)
		}
	}
}

// checkImageReferences reports local images the chapters reference but the
// project does not contain.
func (v *validationRun) checkImageReferences(cfg *config.BookConfig, flatChapters []config.ChapterDef) {
	imageErrors := 0
	imageChecked := 0
	for _, ch := range flatChapters {
		filePath := cfg.ResolvePath(ch.File)
		if !utils.FileExists(filePath) {
			continue
		}
		images, err := scanImageReferences(filePath)
		if err != nil {
			continue
		}
		chapterDir := filepath.Dir(filePath)
		for _, image := range images {
			img := image.path
			// Skip remote URLs.
			if utils.IsRemoteURL(img) {
				continue
			}
			imageChecked++
			// Resolve image paths relative to the chapter file first, then
			// the project root.
			imgPath := filepath.Join(chapterDir, img)
			if !utils.FileExists(imgPath) {
				imgPath = cfg.ResolvePath(img)
			}
			if !utils.FileExists(imgPath) {
				v.failAt(ch.File, image.line, "Image not found: %s (referenced from %s)", img, ch.File)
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
	contentIssues, contentWarnings, chapterAnchors, contentErr := inspectChapterContent(ctx, cfg)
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
			v.failAt(issue.file, issue.line, "%s", issue.message)
			result := &v.results[len(v.results)-1]
			result.kind, result.target = issue.kind, issue.target
		}
		for _, warning := range contentWarnings {
			v.warnAt(warning.file, warning.line, "%s", warning.message)
		}
	}
	return chapterAnchors
}

// checkMarkdownLinks reports links that leave the build graph and anchors
// that name no heading on the target page.
func (v *validationRun) checkMarkdownLinks(cfg *config.BookConfig, chapterAnchors map[string]map[string]struct{}) {
	unresolvedLinks, deadAnchors, linkErr := findMarkdownLinkIssues(cfg, chapterAnchors)
	switch {
	case linkErr != nil:
		v.fail("Markdown link check failed: %v", linkErr)
	case len(unresolvedLinks) == 0 && len(deadAnchors) == 0:
		v.pass("Markdown chapter link and anchor check passed")
	default:
		for _, item := range unresolvedLinks {
			v.failAt(item.Source, item.Line, "Markdown link target is outside the build graph: %s (referenced from %s)", item.Target, item.Source)
			result := &v.results[len(v.results)-1]
			result.kind, result.ref = "link-target", item.Target
			result.target = linkrewrite.NormalizePath(filepath.Join(filepath.Dir(item.Source), item.Target))
		}
		// A dead #fragment still renders as a working-looking link; it just
		// lands the reader at the top of the page. Report it, but as a
		// warning: raw HTML and plugins can inject ids mdpress cannot see.
		for _, item := range deadAnchors {
			v.warnAt(item.Source, item.Line, "Link anchor not found in %s: %s (referenced from %s)", item.Target, item.Link, item.Source)
			result := &v.results[len(v.results)-1]
			result.kind, result.ref, result.target = "link-anchor", item.Link, item.Target
			result.suggestions = item.Suggestions
		}
	}
}

// checkOrphanFiles reports Markdown files no chapter list points at.
func (v *validationRun) checkOrphanFiles(cfg *config.BookConfig) {
	orphans, orphanErr := config.UnlistedMarkdownFiles(cfg)
	if orphanErr != nil || len(orphans) == 0 {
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
			Message: "Markdown file is in no chapter list and will not be built: " + orphan})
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
		if utils.FileExists(filepath.Join(configDir, special.file)) {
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
	images, err := scanImageReferences(filePath)
	var paths []string
	for _, image := range images {
		paths = append(paths, image.path)
	}
	return paths, err
}

type imageReference struct {
	path string
	line int
}

func scanImageReferences(filePath string) ([]imageReference, error) {
	lines, err := readMarkdownLines(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read image path file: %w", err)
	}

	// Match Markdown image syntax: ![alt](path)
	imgRegex := mdImagePattern
	// Match HTML img tags: <img src="path">
	htmlImgRegex := htmlImgSrcPattern

	var images []imageReference
	var fences fenceTracker
	for i, rawLine := range lines {
		// Examples inside code fences are not real references.
		line := scannableLine(rawLine, &fences)
		if line == "" {
			continue
		}

		// Markdown images
		matches := imgRegex.FindAllStringSubmatch(line, -1)
		for _, m := range matches {
			if len(m) >= 3 {
				imgPath := strings.TrimSpace(m[2])
				// Strip any optional title segment (for example: path/to/image.png "title")
				if idx := strings.Index(imgPath, " "); idx > 0 {
					imgPath = imgPath[:idx]
				}
				// URL-decode percent-encoded paths (e.g., "foo%20bar.png" -> "foo bar.png")
				if decoded, err := url.PathUnescape(imgPath); err == nil {
					imgPath = decoded
				}
				images = append(images, imageReference{path: imgPath, line: i + 1})
			}
		}

		// HTML img tags
		htmlMatches := htmlImgRegex.FindAllStringSubmatch(line, -1)
		for _, m := range htmlMatches {
			if len(m) >= 2 {
				imgPath := strings.TrimSpace(m[1])
				// URL-decode percent-encoded paths
				if decoded, err := url.PathUnescape(imgPath); err == nil {
					imgPath = decoded
				}
				images = append(images, imageReference{path: imgPath, line: i + 1})
			}
		}
	}

	return images, nil
}

// readMarkdownLines returns the lines of a Markdown file, with CRLF and lone-CR
// line endings normalized the way the parser sees them.
//
// It deliberately does not use bufio.Scanner: the scanner's 64 KiB token
// limit made a single long line — a minified HTML block, a data URI, a long
// table row — abort the whole link and image check with "token too long".
// Chapters are already bounded by utils.ReadFile's size cap.
func readMarkdownLines(filePath string) ([]string, error) {
	content, err := utils.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	return strings.Split(string(normalizeLineEndings(content)), "\n"), nil
}

type unresolvedMarkdownLink struct {
	Source string
	Target string
	Line   int `json:"-"` // Used by preview; keep the doctor JSON format stable.
}

// deadAnchorLink is a link whose file resolves but whose #fragment does not
// match any id the target page will actually publish.
type deadAnchorLink struct {
	Source string // chapter the link was written in
	Link   string // the link exactly as written, e.g. "guide.md#setup" or "#setup"
	Target string // chapter the fragment was looked up in
	Line   int
	// Suggestions are the target's closest anchors, for a one-click fix.
	Suggestions []string `json:"-"`
}

// findUnresolvedMarkdownLinks reports only the link-target half of the check.
// Callers that have not parsed the chapters' headings (build, doctor) cannot
// judge anchors, so passing no anchor map suppresses that half entirely.
//
// sources, when given, maps a normalized chapter path to the chapter's text as
// readChapterSource returns it; those chapters are not read again. The build
// pipeline passes what it has just parsed.
func findUnresolvedMarkdownLinks(cfg *config.BookConfig, sources map[string][]byte) ([]unresolvedMarkdownLink, error) {
	unresolved, _, err := findMarkdownLinkIssuesIn(cfg, nil, sources)
	return unresolved, err
}

// findMarkdownLinkIssues checks every intra-book link in the chapter files:
// the path must name a chapter in the build graph, and a #fragment must match
// an id that chapter's page will carry.
//
// anchorsByChapter maps a normalized chapter path to the heading ids the
// renderer generates for it. Chapters missing from the map (because content
// validation could not parse them) are skipped rather than reported, so one
// unreadable file cannot manufacture a wall of dead-anchor warnings.
func findMarkdownLinkIssues(cfg *config.BookConfig, anchorsByChapter map[string]map[string]struct{}) ([]unresolvedMarkdownLink, []deadAnchorLink, error) {
	return findMarkdownLinkIssuesIn(cfg, anchorsByChapter, nil)
}

// findMarkdownLinkIssuesIn is findMarkdownLinkIssues with chapter text that
// has already been read (see findUnresolvedMarkdownLinks).
func findMarkdownLinkIssuesIn(cfg *config.BookConfig, anchorsByChapter map[string]map[string]struct{}, sources map[string][]byte) ([]unresolvedMarkdownLink, []deadAnchorLink, error) {
	flatChapters := config.FlattenChapters(cfg.Chapters)
	if len(flatChapters) == 0 {
		return nil, nil, nil
	}

	// Scan each distinct chapter once: a file listed twice must not be read,
	// or reported on, twice.
	scans := make(map[string]markdownRefs, len(flatChapters))
	var order []config.ChapterDef
	parser := newChapterParser(cfg, nil, nil)
	for _, ch := range flatChapters {
		key := linkrewrite.NormalizePath(ch.File)
		if _, done := scans[key]; done {
			continue
		}
		if source, ok := sources[key]; ok {
			scans[key] = parser.markdownRefsIn(source)
			order = append(order, ch)
			continue
		}
		refs, err := parser.scanMarkdownRefs(cfg.ResolvePath(ch.File))
		if err != nil {
			return nil, nil, fmt.Errorf("failed to extract markdown links from %s: %w", ch.File, err)
		}
		scans[key] = refs
		order = append(order, ch)
	}

	// An anchor can also come from raw HTML the author wrote by hand
	// (<a id="x">, <h2 id="x">), which the heading scan knows nothing about.
	anchors := make(map[string]map[string]struct{}, len(scans))
	for key, refs := range scans {
		set := make(map[string]struct{}, len(anchorsByChapter[key])+len(refs.AnchorIDs))
		for id := range anchorsByChapter[key] {
			set[id] = struct{}{}
		}
		for _, id := range refs.AnchorIDs {
			set[id] = struct{}{}
		}
		anchors[key] = set
	}

	var unresolved []unresolvedMarkdownLink
	var dead []deadAnchorLink
	for _, ch := range order {
		key := linkrewrite.NormalizePath(ch.File)
		currentDir := filepath.Dir(key)
		for _, link := range scans[key].Links {
			targetPath := key
			if link.Target != "" {
				targetPath = linkrewrite.NormalizePath(filepath.Join(currentDir, link.Target))
				if _, ok := scans[targetPath]; !ok {
					unresolved = append(unresolved, unresolvedMarkdownLink{
						Source: ch.File,
						Target: link.Target,
						Line:   link.Line,
					})
					continue
				}
			}
			if link.Fragment == "" {
				continue
			}
			// Only chapters whose headings were collected can be judged.
			if _, known := anchorsByChapter[targetPath]; !known {
				continue
			}
			if _, ok := anchors[targetPath][link.Fragment]; ok {
				continue
			}
			dead = append(dead, deadAnchorLink{
				Source:      ch.File,
				Link:        link.Raw,
				Target:      targetPath,
				Line:        link.Line,
				Suggestions: closestAnchors(link.Fragment, anchors[targetPath]),
			})
		}
	}

	return unresolved, dead, nil
}

// closestAnchors returns the anchors nearest to a fragment that names none,
// such as a heading id with a typo or one renamed by a word. Short ids allow
// fewer edits, so "#a" is never "fixed" into "#b".
func closestAnchors(fragment string, anchors map[string]struct{}) []string {
	ids := make([]string, 0, len(anchors))
	for id := range anchors {
		ids = append(ids, id)
	}
	return config.ClosestStrings(fragment, ids, min(3, max(1, utf8.RuneCountInString(fragment)/3)), 3)
}

// markdownLinkRef is one link that points inside the book.
type markdownLinkRef struct {
	// Target is the chapter path as written, or "" when the link is a
	// same-page anchor such as [see](#setup).
	Target string
	// Fragment is the anchor id without the leading "#", or "" when absent.
	Fragment string
	// Raw is the link as it appears in the source, for diagnostics.
	Raw  string
	Line int
}

// markdownRefs is everything one pass over a chapter file collects: the links
// it makes and the anchors it defines.
type markdownRefs struct {
	Links []markdownLinkRef
	// AnchorIDs are ids declared in raw HTML (id=/name= attributes). Heading
	// ids are generated by the renderer and come from the parser instead.
	AnchorIDs []string
}

// scanMarkdownRefs reads a chapter file once and collects its intra-book links
// and its hand-written HTML anchors, skipping fenced code and inline code so
// examples in a book about Markdown are not mistaken for real references.
func (p *chapterParser) scanMarkdownRefs(filePath string) (markdownRefs, error) {
	source, _, err := readChapterSource(p.cfg, filePath)
	if err != nil {
		return markdownRefs{}, fmt.Errorf("failed to read markdown link file: %w", err)
	}
	return p.markdownRefsIn(source), nil
}

// markdownRefsIn collects the intra-book links and hand-written HTML anchors
// of chapter text as readChapterSource returns it.
func (p *chapterParser) markdownRefsIn(source []byte) markdownRefs {
	links, anchors := p.parser.SourceReferences(source)
	refs := markdownRefs{AnchorIDs: anchors}
	for _, link := range links {
		if ref, ok := parseMarkdownLinkRef(link.Destination); ok {
			ref.Line = link.Line
			refs.Links = append(refs.Links, ref)
		}
	}
	slices.SortStableFunc(refs.Links, func(a, b markdownLinkRef) int { return a.Line - b.Line })
	return refs
}

// parseMarkdownLinkRef splits a link destination into the chapter path and the
// anchor it points at, and reports whether the link is one mdpress can check.
// Links that leave the book — remote URLs, mailto:, absolute paths, non-.md
// files — are not.
func parseMarkdownLinkRef(raw string) (markdownLinkRef, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return markdownLinkRef{}, false
	}

	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"http://", "https://", "mailto:", "tel:", "javascript:", "data:"} {
		if strings.HasPrefix(lower, prefix) {
			return markdownLinkRef{}, false
		}
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "//") {
		return markdownLinkRef{}, false
	}

	target, fragment, _ := strings.Cut(trimmed, "#")
	// A fragment travels through the URL, so "#foo%20bar" and "#foo bar" name
	// the same anchor.
	if decoded, err := url.PathUnescape(fragment); err == nil {
		fragment = decoded
	}

	if target == "" {
		// A bare "#fragment" points at the current page; "#" alone (a
		// placeholder link) points nowhere and is not worth reporting.
		if fragment == "" {
			return markdownLinkRef{}, false
		}
		return markdownLinkRef{Fragment: fragment, Raw: trimmed}, true
	}
	target, _, _ = strings.Cut(target, "?")
	if decoded, err := url.PathUnescape(target); err == nil {
		target = decoded
	}
	ext := strings.ToLower(filepath.Ext(target))
	if ext != ".md" && ext != ".markdown" {
		return markdownLinkRef{}, false
	}
	return markdownLinkRef{Target: target, Fragment: fragment, Raw: trimmed}, true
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
	issues = inspectChapterSequence(cfg.Chapters)
	// The same reader and parser the build uses: a chapter validate parsed
	// differently (raw CR line endings, unexpanded {{ book.version }}, other
	// parser options) produced heading ids the published page does not have,
	// and the link check then reported live anchors as dead.
	chapters := newChapterParser(cfg, nil, nil)
	wiki := wikiLinkResolver{config: cfg}
	headingIDs = make(map[string]map[string]struct{})
	attachmentFormat := "site"
	if containsBuildFormat(cfg.Output.Formats, "epub") {
		attachmentFormat = "epub"
	} else if containsBuildFormat(cfg.Output.Formats, "html") {
		attachmentFormat = "html"
	}
	plantUMLDiagrams := 0
	diagrams := newMermaidValidator()
	defer diagrams.close()

	for chapterIndex, flat := range flattenChaptersWithDepth(cfg.Chapters) {
		if err := ctx.Err(); err != nil {
			return issues, warnings, headingIDs, err
		}
		file := flat.Def.File
		doc, loadErr := chapters.Load(cfg.ResolvePath(file), file)
		if loadErr != nil {
			return issues, warnings, headingIDs, loadErr
		}
		htmlContent, headings, diagnostics := doc.HTML, doc.Headings, doc.Diagnostics
		htmlContent = wiki.publishedContent(file, htmlContent, func(message string) {
			warnings = append(warnings, chapterFindingAt(file, 0, "%s: %s", file, message))
		})
		attachment.Check(htmlContent, cfg.BaseDir(), filepath.Dir(file), attachmentFormat, func(err error) {
			finding := chapterFindingAt(file, 0, "%s: %v", file, err)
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

		if diag := validateChapterTitleSequence(flat.Def.Title, headings); diag != nil {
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
	if msg := plantUMLAvailabilityWarning(cfg, plantUMLDiagrams); msg != "" {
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
			style := titleSequenceStyle(ch.Title)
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

// Pre-compiled regexps for content validation.
var (
	relaxedChineseTitleSequencePattern = regexp.MustCompile(`^\s*第\s*([一二三四五六七八九十百零〇两\d]+)\s*([章节篇部卷])(?:\s+|$)`)
	mdImagePattern                     = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
	htmlImgSrcPattern                  = regexp.MustCompile(`<img[^>]+src=["']([^"']+)["']`)
)

func parseSequenceParts(title string) ([]int, bool) {
	if matches := decimalTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		return splitSequenceParts(matches[1])
	}
	if matches := englishTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		return splitSequenceParts(matches[1])
	}
	if matches := relaxedChineseTitleSequencePattern.FindStringSubmatch(title); len(matches) >= 2 {
		value := parseChineseOrdinal(matches[1])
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
			warnSuffix = fmt.Sprintf(", %s warnings", utils.Yellow(strconv.Itoa(warned)))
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
			fmt.Printf("  %s %d checks passed, %s warnings%s\n",
				label,
				passed,
				utils.Yellow(strconv.Itoa(warned)),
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
