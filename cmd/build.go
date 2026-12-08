// build.go implements the core mdpress build command.
// It loads config, resolves sources, and dispatches document generation.
// Both local directories and GitHub repositories are supported, including zero-config discovery mode.
package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/renderer"
)

var (
	// buildFormat stores the --format override for output formats.
	buildFormat string
	// buildBranch stores the Git branch override for GitHub sources.
	buildBranch string
	// buildSubDir stores the source subdirectory override.
	buildSubDir string
	// buildOutput stores the requested output path, directory, or prefix.
	buildOutput string
	// buildSummary stores the path to a SUMMARY.md file.
	buildSummary string
	// noBuildPlugins lets callers render a book without running its plugins.
	noBuildPlugins bool
	// buildReadingPreview makes local attachment failures nonfatal for the desktop reader.
	buildReadingPreview bool
	// buildReadingFile selects one Markdown file for a desktop folder preview.
	buildReadingFile string
	buildFile        string
	buildPlanOnly    bool
)

// buildCmd is the main build subcommand.
var buildCmd = &cobra.Command{
	Use:   "build [source]",
	Short: "Publish Markdown as a website, PDF, single HTML file, or EPUB",
	Long: `Publish a Markdown file or a book as a website, PDF, single HTML file, or EPUB.

Supported input sources:
  Local directory (current directory by default) or a single Markdown file
  GitHub repository URL

Output formats:
  pdf   - Printable PDF via Chrome or Chromium (default when no formats are configured)
  html  - Self-contained single-page HTML
  site  - Multi-page static site
  epub  - EPUB for e-readers
  typst - PDF via Typst CLI (Chromium-free)

Output paths (--output):
  pdf/html/epub/typst treat --output as a file path or base name; an existing
  directory (or a path ending with a separator) receives "<name>.<ext>" files.
  site writes to "_book/" by default. With --format site alone, --output names
  the site directory. For multiple formats, an output directory receives all
  formats together. An output base name puts the site in "<base>_site/".

Zero-config mode:
  Without book.yaml, mdpress reads GitBook metadata, SUMMARY.md or MkDocs nav
  before falling back to Markdown file discovery.

Examples:
  mdpress build
  mdpress build --format html
  mdpress build notes.md --format html
  mdpress build --format site --output ./dist
  mdpress build --format pdf,html,epub
  mdpress build --format html,epub,site --output release/manual --plan
  mdpress build --format all
  mdpress build --config path/to/book.yaml
  mdpress build https://github.com/yeasy/agentic_ai_guide
  mdpress build github.com/yeasy/agentic_ai_guide --branch main
  mdpress build https://github.com/yeasy/mdPress --subdir docs/manual/en --format html
  mdpress build https://github.com/yeasy/agentic_ai_guide --allow-plugins
  mdpress build --verbose`,
	RunE: func(cmd *cobra.Command, args []string) error {
		var inputSource string
		if len(args) > 0 {
			inputSource = args[0]
		}
		// An empty --format is indistinguishable from an unset one by the time
		// executeBuild runs, so `--format ""` used to quietly build a PDF
		// instead of reporting the typo (usually an unset shell variable).
		if cmd.Flags().Changed("format") && strings.TrimSpace(buildFormat) == "" {
			return errEmptyFormatFlag()
		}
		if cmd.Flags().Changed("reading-file") && buildReadingFile == "" {
			return fmt.Errorf("--reading-file requires a relative Markdown path")
		}
		if cmd.Flags().Changed("file") && buildFile == "" {
			return fmt.Errorf("--file requires a relative Markdown path")
		}
		return executeBuild(cmd.Context(), inputSource)
	},
}

// buildFormatNames lists every value --format accepts, with the descriptions
// shells display next to a candidate. It is the single source of truth for
// what is valid: the validation below and the shell completions both read it,
// so a new format cannot be completable but rejected, or vice versa.
var buildFormatNames = []string{
	"pdf\tPDF document",
	"html\tSelf-contained single-page HTML",
	"site\tMulti-page static site",
	"epub\tePub ebook",
	"typst\tPDF via the Typst CLI (Chromium-free)",
	"all\tpdf, html, site and epub",
}

// supportedBuildFormats returns the accepted --format values without their
// completion descriptions.
func supportedBuildFormats() []string {
	names := make([]string, 0, len(buildFormatNames))
	for _, entry := range buildFormatNames {
		names = append(names, completionValue(entry))
	}
	return names
}

// errEmptyFormatFlag is returned when --format is present but names nothing.
func errEmptyFormatFlag() error {
	return fmt.Errorf("--format was given but names no output format (supported: %s)",
		strings.Join(supportedBuildFormats(), ", "))
}

// parseFormatFlag splits a --format value into normalized format names.
//
// Values are lower-cased and trimmed because "PDF" and " html " are what
// people type, and empty elements are dropped: a stray comma ("pdf,,html", or
// a trailing one produced by a shell loop) used to abort the build with
// `unsupported format ""`, which named nothing the user had written.
func parseFormatFlag(raw string) ([]string, error) {
	requested := strings.Split(raw, ",")
	formats := make([]string, 0, len(requested))
	for _, f := range requested {
		f = strings.ToLower(strings.TrimSpace(f))
		if f == "" {
			continue
		}
		formats = append(formats, f)
	}
	if len(formats) == 0 {
		return nil, errEmptyFormatFlag()
	}
	return formats, nil
}

func init() {
	buildCmd.Flags().StringVarP(&buildFormat, "format", "f", "", "Comma-separated formats (pdf,html,site,epub,typst). 'all' builds pdf,html,site,epub. Request typst explicitly for a separate PDF from the Typst CLI")
	buildCmd.Flags().StringVar(&buildBranch, "branch", "", "Git branch name (GitHub sources only)")
	buildCmd.Flags().StringVar(&buildSubDir, "subdir", "", "Subdirectory inside the source")
	buildCmd.Flags().StringVarP(&buildOutput, "output", "o", "", "Output file path, directory, or base name. With --format site alone, names the site directory (default: _book/)")
	buildCmd.Flags().BoolVar(&buildPlanOnly, "plan", false, "List final output paths and stop before rendering or writing artifacts")
	buildCmd.Flags().StringVar(&buildSummary, "summary", "", "Path to SUMMARY.md file")
	buildCmd.Flags().BoolVar(&allowPlugins, "allow-plugins", false, "Execute plugins declared by a remote project (arbitrary code)")
	buildCmd.Flags().BoolVar(&allowRemoteHTML, "allow-html", false, "Render raw HTML from a remote project's Markdown (it can run scripts in the PDF renderer)")
	buildCmd.Flags().BoolVar(&noBuildPlugins, "no-plugins", false, "Build without executing plugins declared by the book")
	buildCmd.MarkFlagsMutuallyExclusive("allow-plugins", "no-plugins")
	buildCmd.Flags().BoolVar(&buildReadingPreview, "reading-preview", false, "Build a local reading preview")
	_ = buildCmd.Flags().MarkHidden("reading-preview")
	buildCmd.MarkFlagsMutuallyExclusive("allow-plugins", "reading-preview")
	buildCmd.Flags().StringVar(&buildReadingFile, "reading-file", "", "Preview one Markdown file in a local folder")
	_ = buildCmd.Flags().MarkHidden("reading-file")
	buildCmd.Flags().StringVar(&buildFile, "file", "", "Publish only this Markdown file and its referenced assets, relative to the source directory")
	buildCmd.MarkFlagsMutuallyExclusive("file", "reading-preview")

	// --format takes a comma-separated list, so complete element by element.
	_ = buildCmd.RegisterFlagCompletionFunc("format", func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeCommaSeparated(buildFormatNames, toComplete), cobra.ShellCompDirectiveNoFileComp
	})
	// --summary names a Markdown file; --output can be either a file or a
	// directory depending on the format, so it keeps plain file completion.
	_ = buildCmd.MarkFlagFilename("summary", "md")
}

// executeBuild runs the full build flow.
func executeBuild(ctx context.Context, inputSource string) error {
	if ctx == nil {
		ctx = context.Background()
	}

	logger := initLogger()

	// ========== 1. Resolve the source and load its config ==========
	req := projectRequest{Source: inputSource, Branch: buildBranch, SubDir: buildSubDir, Summary: buildSummary}
	file := buildFile
	ext := strings.ToLower(filepath.Ext(inputSource))
	if ext == ".md" || ext == ".markdown" {
		if info, err := os.Stat(inputSource); err == nil && !info.IsDir() {
			if file != "" || buildReadingPreview || req.SubDir != "" {
				return fmt.Errorf("a Markdown file source cannot be combined with --file, --reading-preview or --subdir")
			}
			req.Source, file = filepath.Dir(inputSource), filepath.Base(inputSource)
		}
	}
	if file != "" {
		if req.Summary != "" || configExplicitlySet() {
			return fmt.Errorf("single-file builds cannot use --summary or --config")
		}
		req.LocalOnly = true
	}
	if buildReadingFile != "" {
		if !buildReadingPreview || strings.TrimSpace(buildOutput) == "" {
			return fmt.Errorf("--reading-file requires --reading-preview and --output")
		}
		req.LocalOnly = true
	}
	proj, err := openProject(req, logger)
	if err != nil {
		return err
	}
	defer proj.Close(logger)

	var cfg *config.BookConfig
	if buildReadingFile != "" {
		cfg, err = config.PreviewFile(proj.Dir, buildReadingFile)
	} else if file != "" {
		cfg, err = config.ExportFile(proj.Dir, file)
	} else if buildReadingPreview {
		// The desktop reader opens a book even when SUMMARY.md still lists a
		// post that was deleted or renamed, and offers to sync the outline.
		cfg, err = proj.loadConfig(config.WithMissingChapters(ctx), req, logger)
	} else {
		cfg, err = proj.loadConfig(ctx, req, logger)
	}
	if err != nil {
		return err
	}
	for _, missing := range cfg.MissingChapters {
		logger.Warn("chapter file is missing; leaving it out", slog.String("file", missing.File))
	}

	// ========== 3. Resolve output formats ==========
	// CLI --format overrides the config file.
	// Special value "all" expands to all supported formats.
	formats := cfg.Output.Formats
	if buildFormat != "" {
		formats, err = parseFormatFlag(buildFormat)
		if err != nil {
			return err
		}
	}
	// Expand the "all" alias to the full set of supported formats.
	expandedFormats := make([]string, 0, len(formats))
	for _, f := range formats {
		if f == "all" {
			// "typst" is deliberately excluded: it is an opt-in alternative
			// PDF backend that needs the optional Typst CLI and produces the
			// same artifact as "pdf". Including it made `--format all` fail on
			// any machine without Typst, including the project's own CI recipe.
			expandedFormats = append(expandedFormats, "pdf", "html", "site", "epub")
		} else {
			expandedFormats = append(expandedFormats, f)
		}
	}
	formats = make([]string, 0, len(expandedFormats))
	for _, format := range expandedFormats {
		if !containsBuildFormat(formats, format) {
			formats = append(formats, format)
		}
	}
	if len(formats) == 0 {
		formats = []string{"pdf"}
	}

	// Validate format names when specified via CLI flag.
	if buildFormat != "" {
		// "all" was expanded above, so it is not a valid element here.
		validFormats := make(map[string]bool, len(buildFormatNames))
		concrete := make([]string, 0, len(buildFormatNames))
		for _, name := range supportedBuildFormats() {
			if name == "all" {
				continue
			}
			validFormats[name] = true
			concrete = append(concrete, name)
		}
		for _, f := range formats {
			if !validFormats[f] {
				// Misspelled subcommands already get cobra's "Did you mean";
				// a misspelled format value deserves the same courtesy.
				if suggestion := config.ClosestString(f, concrete); suggestion != "" {
					return fmt.Errorf("unsupported format %q — did you mean %q? (supported: %s)", f, suggestion, strings.Join(concrete, ", "))
				}
				return fmt.Errorf("unsupported format %q (supported: %s)", f, strings.Join(concrete, ", "))
			}
		}
	}

	if buildReadingPreview && (len(formats) != 1 || formats[0] != "site") {
		return fmt.Errorf("--reading-preview requires --format site")
	}
	logger.Info("starting build", slog.Any("formats", formats))

	outputOverride, err := resolveRequestedBuildOutput(buildOutput)
	if err != nil {
		return fmt.Errorf("failed to resolve build output: %w", err)
	}

	// Remote sources are cloned into a temporary directory that is deleted
	// when the build finishes, so default outputs must land in the user's
	// working directory to survive cleanup.
	remoteOutputDir := ""
	if proj.Remote && outputOverride == "" {
		cwd, cwdErr := os.Getwd()
		if cwdErr != nil {
			return fmt.Errorf("failed to resolve current directory for remote build output: %w", cwdErr)
		}
		remoteOutputDir = cwd
		// Trailing separator marks explicit directory intent for file formats.
		outputOverride = cwd + string(os.PathSeparator)
		logger.Info("remote source: writing outputs to the current directory", slog.String("dir", cwd))
	}

	if cfg.LangsFile != "" {
		langs, langsErr := i18n.ParseLangsFile(cfg.LangsFile)
		if langsErr != nil {
			logger.Warn("failed to parse LANGS.md, continuing as a single-language project", slog.Any("error", langsErr))
		} else if len(langs) > 0 {
			return executeMultilingualBuild(ctx, cfg.BaseDir(), langs, formats, outputOverride, logger)
		}
	}

	// A --summary override or an alternate config can deliberately build
	// just part of a larger book. Check only the project's normal chapter
	// list, once for all formats; directory discovery already walks the tree.
	if !buildPlanOnly && !quiet && req.Summary == "" && (!configExplicitlySet() || filepath.Base(cfgFile) == defaultConfigName) &&
		(cfg.IsSet("chapters") || cfg.SummaryFile != "") {
		if files, err := config.UnlistedMarkdownFiles(cfg); err == nil && len(files) > 0 {
			logger.Warn("Markdown file outside the chapter list will be skipped",
				slog.String("file", files[0]), slog.Int("unlisted", len(files)),
				slog.String("hint", "add intended chapters to the list and run mdpress validate --strict in the book directory"))
		}
	}

	siteDir := resolveSiteOutputDir(cfg.BaseDir(), outputOverride, formats, logger)
	if remoteOutputDir != "" {
		// Keep the site in "<cwd>/_book" rather than spilling its pages into
		// the working directory itself.
		siteDir = filepath.Join(remoteOutputDir, "_book")
	}
	return executeBuildForConfig(ctx, cfg, formats, outputOverride, siteDir, logger)
}

// resolveSiteOutputDir picks the directory the "site" format writes into for a
// single-language build:
//   - no --output: the GitBook-style "_book" directory under the project,
//     matching `mdpress serve` and the CI deploy examples;
//   - --output with only "site" requested: used verbatim. The site is the
//     whole output, so the path the user named is the directory they want.
//     This used to depend on whether the path already existed — a clean CI
//     checkout got "dist_site" while the developer's second local run got
//     "dist", which is the worst possible way for a path to be decided;
//   - --output alongside other formats: the site goes to a "<base>_site"
//     sibling so pdf/html/epub can keep using the base path for their files,
//     and a warning names the directory actually used. The warning is only
//     printed when "site" is actually one of the requested formats: a plain
//     `build --format pdf -o book.pdf` used to warn about a "book_site"
//     directory it was never going to create, which sent users looking for
//     output that does not exist and tripped every CI job that greps stderr.
func resolveSiteOutputDir(baseDir, outputOverride string, formats []string, logger *slog.Logger) string {
	if outputOverride == "" {
		return filepath.Join(baseDir, "_book")
	}
	if hasTrailingPathSeparator(outputOverride) {
		return filepath.Clean(outputOverride)
	}
	if onlySiteFormat(formats) {
		return filepath.Clean(outputOverride)
	}
	if info, err := os.Stat(outputOverride); err == nil && info.IsDir() {
		return outputOverride
	}
	siteDir := strings.TrimSuffix(outputOverride, filepath.Ext(outputOverride)) + "_site"
	if logger != nil && containsBuildFormat(formats, "site") {
		logger.Warn("--output is shared with other formats, so the site goes to a sibling directory",
			slog.String("site_dir", siteDir),
			slog.String("hint", "build the site on its own to write straight into --output"))
	}
	return siteDir
}

// onlySiteFormat reports whether "site" is the only requested format.
func onlySiteFormat(formats []string) bool {
	seen := false
	for _, f := range formats {
		if !strings.EqualFold(strings.TrimSpace(f), "site") {
			return false
		}
		seen = true
	}
	return seen
}

func rewriteChapterLinks(chapters []renderer.ChapterHTML, chapterFiles []string) []renderer.ChapterHTML {
	if len(chapters) == 0 || len(chapters) != len(chapterFiles) {
		return chapters
	}

	targets := make(map[string]linkrewrite.Target, len(chapters))
	for i, ch := range chapters {
		if chapterFiles[i] == "" || ch.ID == "" {
			continue
		}
		targets[linkrewrite.NormalizePath(chapterFiles[i])] = linkrewrite.Target{ChapterID: ch.ID}
	}

	rewritten := make([]renderer.ChapterHTML, len(chapters))
	for i, ch := range chapters {
		rewritten[i] = ch
		rewritten[i].Content = linkrewrite.RewriteLinks(ch.Content, chapterFiles[i], targets, linkrewrite.ModeSingle)
	}

	return rewritten
}

// rewriteChapterLinksForEpub points cross-chapter Markdown links at the flat
// <chapterID>.xhtml documents that make up an ePub, mirroring what the single
// page and site paths already do for their own layouts.
func rewriteChapterLinksForEpub(chapters []renderer.ChapterHTML, chapterFiles []string) []renderer.ChapterHTML {
	if len(chapters) == 0 || len(chapters) != len(chapterFiles) {
		return chapters
	}

	targets := make(map[string]linkrewrite.Target, len(chapters))
	for i, ch := range chapters {
		if chapterFiles[i] == "" || ch.ID == "" {
			continue
		}
		targets[linkrewrite.NormalizePath(chapterFiles[i])] = linkrewrite.Target{ChapterID: ch.ID}
	}

	rewritten := make([]renderer.ChapterHTML, len(chapters))
	for i, ch := range chapters {
		rewritten[i] = ch
		rewritten[i].Content = linkrewrite.RewriteLinks(ch.Content, chapterFiles[i], targets, linkrewrite.ModeEpub)
	}

	return rewritten
}

// rewriteEpubGlossaryLinks re-points the glossary term links Glossary.ProcessHTML
// injects into every chapter at the glossary's own packaged document. Those links
// are same-document "#glossary-<term>" anchors — correct for the single-file HTML
// and PDF where the glossary shares one document — but in an ePub each chapter is
// its own flat OEBPS/<id>.xhtml file and the "glossary-<term>" anchors live only
// in glossary.xhtml, so left alone every highlighted term jumped nowhere. This
// mirrors resolveSiteGlossaryPage, which does the same for the site layout.
func rewriteEpubGlossaryLinks(chapters []renderer.ChapterHTML, chapterFiles []string) []renderer.ChapterHTML {
	glossaryIdx := -1
	for i, ch := range chapters {
		// The synthesized glossary appendix is the one chapter with no source
		// file and the reserved glossary ID.
		if i < len(chapterFiles) && chapterFiles[i] == "" && ch.ID == glossaryChapterID {
			glossaryIdx = i
			break
		}
	}
	if glossaryIdx < 0 {
		return chapters
	}

	// ePub documents are flat under OEBPS and the glossary is packaged as
	// <id>.xhtml (see epubBuilder.Build), so a bare filename reaches it from any
	// chapter.
	href := `href="` + chapters[glossaryIdx].ID + `.xhtml#glossary-`
	rewritten := make([]renderer.ChapterHTML, len(chapters))
	for i, ch := range chapters {
		rewritten[i] = ch
		// Leave the glossary chapter's own cross-term links alone: their
		// same-document anchors already resolve within glossary.xhtml.
		if i != glossaryIdx {
			rewritten[i].Content = glossarySelfLinkPattern.ReplaceAllLiteralString(ch.Content, href)
		}
	}
	return rewritten
}

// rewriteMarkdownLinksInHTML is a backward-compatible wrapper around linkrewrite.RewriteLinks
// that accepts the legacy map[string]string target format. Used by build_links_test.go.
func rewriteMarkdownLinksInHTML(htmlContent string, currentFile string, targets map[string]string) string {
	typedTargets := make(map[string]linkrewrite.Target, len(targets))
	for path, targetID := range targets {
		typedTargets[path] = linkrewrite.Target{ChapterID: targetID}
	}
	return linkrewrite.RewriteLinks(htmlContent, currentFile, typedTargets, linkrewrite.ModeSingle)
}
