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
	// noBuildPlugins lets callers render a book without running its plugins
	// or its plantuml.jar. Only commandTrustFlags reads it.
	noBuildPlugins bool
	// buildReadingPreview makes local attachment failures nonfatal for the desktop reader.
	buildReadingPreview bool
	// buildReadingFile selects one Markdown file for a desktop folder preview.
	buildReadingFile string
	buildFile        string
	buildPlanOnly    bool
	// buildOverlay is the file of settings laid over the book's own.
	buildOverlay string
)

// allowPlugins opts in to executing plugins declared in a remote project's
// book.yaml.  It is registered as the --allow-plugins flag on both the build
// and serve commands.  Plugins are executed at load time (probe), so building
// or serving an untrusted remote repository would otherwise run arbitrary code
// from that repository's book.yaml.  For local sources plugins always load.
// Only commandTrustFlags reads it.
var allowPlugins bool

// allowRemoteHTML opts in to rendering raw HTML from a remote project's
// Markdown. It is the --allow-html flag on build and serve. Without it a
// remote source renders with markdown.allow_html forced off, whatever its own
// book.yaml says: the repository is not the user's, and its <script>,
// <iframe> or <object> would otherwise run in the PDF renderer's Chrome and
// in the preview server's pages. Only commandTrustFlags reads it.
var allowRemoteHTML bool

// commandTrustFlags collects the flags the trust policy is computed from.
func commandTrustFlags() trustFlags {
	return trustFlags{
		AllowPlugins:   allowPlugins,
		AllowRawHTML:   allowRemoteHTML,
		NoPlugins:      noBuildPlugins,
		ReadingPreview: buildReadingPreview,
	}
}

// commandRunSettings collects the flags that change how a build reports and
// what it publishes.
func commandRunSettings() runSettings {
	return runSettings{
		Quiet:          quiet,
		Verbose:        verbose,
		PlanOnly:       buildPlanOnly,
		ReadingPreview: buildReadingPreview,
		ReadingFile:    buildReadingFile,
	}
}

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
  mdpress build --format site --overlay hosting.yaml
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
	buildCmd.Flags().StringVar(&buildOverlay, "overlay", "", "YAML file of book and output settings that win over the book's own")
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
	_ = buildCmd.MarkFlagFilename("overlay", "yaml", "yml")
}

// executeBuild runs the full build flow.
func executeBuild(ctx context.Context, inputSource string) error {
	if ctx == nil {
		ctx = context.Background()
	}

	logger := initLogger()

	// ========== 1. Resolve the source and load its config ==========
	req := projectRequest{Source: inputSource, Branch: buildBranch, SubDir: buildSubDir, Summary: buildSummary, Config: commandConfigFile(), Trust: commandTrustFlags()}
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
	var overlay *config.Overlay
	if buildOverlay != "" {
		if overlay, err = config.LoadOverlay(buildOverlay); err != nil {
			return err
		}
		if err := overlay.Apply(cfg, i18n.RootDir); err != nil {
			return err
		}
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
		langs, langsErr, err := projectLanguages(cfg)
		if err != nil {
			return err
		}
		if langsErr != nil {
			logger.Warn("failed to parse LANGS.md, continuing as a single-language project", slog.Any("error", langsErr))
		} else if len(langs) > 0 {
			return executeMultilingualBuild(ctx, cfg.BaseDir(), buildResources{Trust: proj.Trust, Run: commandRunSettings()}, langs, cfg.Output.DefaultLanguage, formats, outputOverride, overlay, logger)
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
	return executeBuildForConfig(ctx, cfg, buildResources{Trust: proj.Trust, Run: commandRunSettings()}, formats, outputOverride, siteDir, logger)
}
