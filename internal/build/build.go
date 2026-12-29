// build_api.go is the entry point of a build: Options in, outputs written.
package build

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
)

// FormatNames lists every value --format accepts, with the descriptions
// shells display next to a candidate. It is the single source of truth for
// what is valid: the validation below and the shell completions both read it,
// so a new format cannot be completable but rejected, or vice versa.
var FormatNames = []string{
	"pdf\tPDF document",
	"html\tSelf-contained single-page HTML",
	"site\tMulti-page static site",
	"epub\tePub ebook",
	"typst\tPDF via the Typst CLI (Chromium-free)",
	"all\tpdf, html, site and epub",
}

// SupportedFormats returns the accepted --format values without their
// completion descriptions.
func SupportedFormats() []string {
	names := make([]string, 0, len(FormatNames))
	for _, entry := range FormatNames {
		value, _, _ := strings.Cut(entry, "\t")
		names = append(names, value)
	}
	return names
}

// EmptyFormatError is returned when --format is present but names nothing.
func EmptyFormatError() error {
	return fmt.Errorf("--format was given but names no output format (supported: %s)",
		strings.Join(SupportedFormats(), ", "))
}

// ParseFormats splits a --format value into normalized format names.
//
// Values are lower-cased and trimmed because "PDF" and " html " are what
// people type, and empty elements are dropped: a stray comma ("pdf,,html", or
// a trailing one produced by a shell loop) used to abort the build with
// `unsupported format ""`, which named nothing the user had written.
func ParseFormats(raw string) ([]string, error) {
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
		return nil, EmptyFormatError()
	}
	return formats, nil
}

// Options is what one build was asked for: the command line of
// `mdpress build`, without its parsing.
type Options struct {
	// Source is a local directory, a Markdown file or a Git URL; "" is the
	// current directory.
	Source string
	// Branch, SubDir and Summary are --branch, --subdir and --summary.
	Branch, SubDir, Summary string
	// Config is the --config flag.
	Config ConfigFile
	// Trust holds the flags the book's trust policy is computed from.
	Trust TrustFlags
	// Run holds the reporting and preview switches.
	Run RunSettings
	// Formats is --format as typed; "" builds the formats book.yaml names.
	Formats string
	// Output is --output: a file, directory or base name; "" is the default.
	Output string
	// Overlay is a YAML file of settings laid over the book's own.
	Overlay string
	// File publishes only this Markdown file of the source directory.
	File string
}

// Build runs one build: it resolves the source, loads and checks its
// configuration, and writes every requested format.
func Build(ctx context.Context, opts Options, logger *slog.Logger) error {
	if ctx == nil {
		ctx = context.Background()
	}
	inputSource := opts.Source

	// ========== 1. Resolve the source and load its config ==========
	trust := opts.Trust
	// The reading preview runs none of the book's code either.
	trust.NoPlugins = trust.NoPlugins || opts.Run.ReadingPreview
	req := ProjectRequest{Source: inputSource, Branch: opts.Branch, SubDir: opts.SubDir, Summary: opts.Summary, Config: opts.Config, Trust: trust}
	file := opts.File
	ext := strings.ToLower(filepath.Ext(inputSource))
	if ext == ".md" || ext == ".markdown" {
		if info, err := os.Stat(inputSource); err == nil && !info.IsDir() {
			if file != "" || opts.Run.ReadingPreview || req.SubDir != "" {
				return fmt.Errorf("a Markdown file source cannot be combined with --file, --reading-preview or --subdir")
			}
			req.Source, file = filepath.Dir(inputSource), filepath.Base(inputSource)
		}
	}
	if file != "" {
		if req.Summary != "" || opts.Config.Explicit {
			return fmt.Errorf("single-file builds cannot use --summary or --config")
		}
		req.LocalOnly = true
	}
	if opts.Run.ReadingFile != "" {
		if !opts.Run.ReadingPreview || strings.TrimSpace(opts.Output) == "" {
			return fmt.Errorf("--reading-file requires --reading-preview and --output")
		}
		req.LocalOnly = true
	}
	proj, err := OpenProject(req, logger)
	if err != nil {
		return err
	}
	defer proj.Close(logger)

	if opts.Run.PlanOnly && opts.Run.Delivery.JSON && opts.Run.Delivery.Prepare != nil {
		ctx = config.WithChapterReview(ctx)
	}
	language := opts.Run.Delivery.Language
	var cfg *config.BookConfig
	if opts.Run.ReadingFile != "" {
		cfg, err = config.PreviewFile(proj.Dir, opts.Run.ReadingFile)
	} else if file != "" {
		cfg, err = config.ExportFile(proj.Dir, file)
	} else if opts.Run.ReadingPreview {
		// The desktop reader opens a book even when SUMMARY.md still lists a
		// post that was deleted or renamed, and offers to sync the outline.
		cfg, err = proj.LoadConfig(config.WithMissingChapters(ctx), req, logger)
	} else if language != "" && language != i18n.RootDir {
		// The root supplies language metadata only. selectLanguage loads
		// the chosen translation with the original chapter policy.
		cfg, err = proj.LoadConfig(config.WithChapterReview(ctx), req, logger)
	} else {
		cfg, err = proj.LoadConfig(ctx, req, logger)
	}
	if err != nil {
		return err
	}
	if err := opts.Run.Delivery.chooseChapters(cfg, proj, file != "" || opts.Config.Explicit || req.Summary != ""); err != nil {
		return err
	}
	var overlay *config.Overlay
	if opts.Overlay != "" {
		if overlay, err = config.LoadOverlay(opts.Overlay); err != nil {
			return err
		}
		if err := overlay.Apply(cfg, i18n.RootDir); err != nil {
			return err
		}
	}
	if language != "" {
		if file != "" || opts.Run.ReadingFile != "" || opts.Summary != "" {
			return fmt.Errorf("--language cannot be combined with a single file or --summary")
		}
		cfg, err = selectLanguage(ctx, cfg, language, overlay)
		if err != nil {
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
	if opts.Formats != "" {
		formats, err = ParseFormats(opts.Formats)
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
		if !ContainsFormat(formats, format) {
			formats = append(formats, format)
		}
	}
	if len(formats) == 0 {
		formats = []string{"pdf"}
	}

	// Validate format names when specified via CLI flag.
	if opts.Formats != "" {
		// "all" was expanded above, so it is not a valid element here.
		validFormats := make(map[string]bool, len(FormatNames))
		concrete := make([]string, 0, len(FormatNames))
		for _, name := range SupportedFormats() {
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

	if opts.Run.ReadingPreview && (len(formats) != 1 || formats[0] != "site") {
		return fmt.Errorf("--reading-preview requires --format site")
	}
	logger.Info("starting build", slog.Any("formats", formats))

	outputOverride, err := resolveRequestedBuildOutput(opts.Output)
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

	opts.Run.UnspecifiedOutput = opts.Run.PlanOnly && trust.DesktopSafe && outputOverride == ""
	if cfg.LangsFile != "" && language == "" {
		langs, langsErr, err := projectLanguages(cfg)
		if err != nil {
			return err
		}
		if langsErr != nil {
			if opts.Run.Delivery.Prepare != nil {
				return fmt.Errorf("cannot review LANGS.md: %w", langsErr)
			}
			logger.Warn("failed to parse LANGS.md, continuing as a single-language project", slog.Any("error", langsErr))
		} else if len(langs) > 0 {
			return executeMultilingualBuild(ctx, cfg.BaseDir(), Resources{Trust: proj.Trust, Run: opts.Run, projectDir: proj.Dir}, langs, cfg.Output.DefaultLanguage, formats, outputOverride, overlay, logger)
		}
	}

	// A --summary override or an alternate config can deliberately build
	// just part of a larger book. Check only the project's normal chapter
	// list, once for all formats; directory discovery already walks the tree.
	if !opts.Run.PlanOnly && !opts.Run.Quiet && req.Summary == "" && (!opts.Config.Explicit || filepath.Base(opts.Config.Path) == DefaultConfigName) &&
		(cfg.IsSet("chapters") || cfg.SummaryFile != "") {
		if files, err := config.UnlistedMarkdownFiles(cfg); err == nil && len(files) > 0 {
			logger.Warn("Markdown file outside the chapter list will be skipped",
				slog.String("file", files[0]), slog.Int("unlisted", len(files)),
				slog.String("hint", "add intended chapters to the list and run mdpress validate --strict in the book directory"))
		}
	}

	siteDir := ResolveSiteOutputDir(cfg.BaseDir(), outputOverride, formats, logger)
	if remoteOutputDir != "" {
		// Keep the site in "<cwd>/_book" rather than spilling its pages into
		// the working directory itself.
		siteDir = filepath.Join(remoteOutputDir, "_book")
	}
	opts.Run.Delivery.apply(cfg, formats)
	if opts.Run.Delivery.Prepare != nil {
		base, err := ResolveBaseOutput(cfg, outputOverride)
		if err != nil {
			return err
		}
		configPath, _ := proj.ConfigLocation()
		if language != "" && language != i18n.RootDir {
			configPath = filepath.Join(cfg.BaseDir(), DefaultConfigName)
		}
		if file != "" {
			configPath = ""
		}
		plan := Edition{UnspecifiedOutput: opts.Run.UnspecifiedOutput, Project: proj.Dir, ConfigPath: configPath, Config: cfg, Formats: formats, Outputs: PredictedOutputPaths(base, siteDir, formats)}
		// The desktop can review the selection before it has a destination.
		if opts.Run.Delivery.JSON && !plan.UnspecifiedOutput {
			if err := checkOutputPaths(plan.Outputs, cfg); err != nil {
				return err
			}
			if err := checkPlannedSources(plan.Outputs, cfg); err != nil {
				return err
			}
		}
		if err := opts.Run.Delivery.Prepare([]Edition{plan}); err != nil {
			return err
		}
		if opts.Run.Delivery.JSON {
			return nil
		}
	}
	return executeBuildForConfig(ctx, cfg, Resources{Trust: proj.Trust, Run: opts.Run, projectDir: proj.Dir}, formats, outputOverride, siteDir, logger)
}
