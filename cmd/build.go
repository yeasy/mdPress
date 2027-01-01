// build.go implements the core mdpress build command.
// It loads config, resolves sources, and dispatches document generation.
// Both local directories and GitHub repositories are supported, including zero-config discovery mode.
package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/build"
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
var desktopSafeBuild bool

// commandTrustFlags collects the flags the trust policy is computed from.
func commandTrustFlags() build.TrustFlags {
	return build.TrustFlags{
		AllowPlugins: allowPlugins,
		AllowRawHTML: allowRemoteHTML,
		NoPlugins:    noBuildPlugins,
		DesktopSafe:  desktopSafeBuild,
	}
}

// commandRunSettings collects the flags that change how a build reports and
// what it publishes.
func commandRunSettings() build.RunSettings {
	return build.RunSettings{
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

Folders of books:
  A folder whose subfolders are books is a library. Each book is built in its
  own folder with its own settings. --as book merges them into one instead.

Examples:
  mdpress build
  mdpress build ~/books --format site
  mdpress build --format html
  mdpress build notes.md --format html
  mdpress build --format site --output ./dist
  mdpress build --format pdf,html,epub
  mdpress build --format html,epub,site --output release/manual --plan
  mdpress build --format html,epub --plan --json
  mdpress build --format html --author= --attachments references --strict
  mdpress build notes --chapter intro.md --chapter example.md --format html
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
			return build.EmptyFormatError()
		}
		if cmd.Flags().Changed("reading-file") && buildReadingFile == "" {
			return fmt.Errorf("--reading-file requires a relative Markdown path")
		}
		if cmd.Flags().Changed("file") && buildFile == "" {
			return fmt.Errorf("--file requires a relative Markdown path")
		}
		delivery, err := deliveryFlags(cmd)
		if err != nil {
			return err
		}
		return executeBuildWithDelivery(cmd.Context(), inputSource, delivery)
	},
}

func init() {
	buildCmd.Flags().StringVarP(&buildFormat, "format", "f", "", "Comma-separated formats (pdf,html,site,epub,typst). 'all' builds pdf,html,site,epub. Request typst explicitly for a separate PDF from the Typst CLI")
	buildCmd.Flags().StringVar(&buildBranch, "branch", "", "Git branch name (GitHub sources only)")
	buildCmd.Flags().StringVar(&buildSubDir, "subdir", "", "Subdirectory inside the source")
	buildCmd.Flags().StringVarP(&buildOutput, "output", "o", "", "Output file path, directory, or base name. With --format site alone, names the site directory (default: _book/)")
	buildCmd.Flags().BoolVar(&buildPlanOnly, "plan", false, "List final output paths and stop before rendering or writing artifacts")
	buildCmd.Flags().Bool("json", false, "With --plan, inspect the selected chapters, authorship, attachments and publishing issues as JSON")
	buildCmd.Flags().String("author", "", "Override the author for this build only (use --author= for no byline)")
	buildCmd.Flags().String("language", "", "Build one source directory listed in LANGS.md (use . for the root language)")
	buildCmd.Flags().String("attachments", "", "Local downloads: references keeps labels only, include packages supported files including sources in answer notes")
	buildCmd.Flags().StringArray("chapter", nil, "Choose a chapter from an auto-discovered folder. Repeat in reading order")
	buildCmd.Flags().Bool("strict", false, "Stop before writing on content errors, broken heading links or a nonempty site directory shared with other formats")
	buildCmd.Flags().String("expect-digest", "", "Only build the selection reviewed with --plan --json")
	registerFixedFlagCompletion(buildCmd, "attachments", []string{"references", "include"})
	registerAsFlag(buildCmd, "Build a folder as one book or as a library of books: auto, book or library")
	buildCmd.Flags().StringVar(&buildSummary, "summary", "", "Path to SUMMARY.md file")
	buildCmd.Flags().StringVar(&buildOverlay, "overlay", "", "YAML file of book and output settings that win over the book's own")
	buildCmd.Flags().BoolVar(&allowPlugins, "allow-plugins", false, "Execute plugins declared by a remote project (arbitrary code)")
	buildCmd.Flags().BoolVar(&allowRemoteHTML, "allow-html", false, "Render raw HTML from a remote project's Markdown (it can run scripts in the PDF renderer)")
	buildCmd.Flags().BoolVar(&noBuildPlugins, "no-plugins", false, "Build without executing plugins declared by the book")
	buildCmd.MarkFlagsMutuallyExclusive("allow-plugins", "no-plugins")
	buildCmd.Flags().BoolVar(&desktopSafeBuild, "desktop-safe", false, "Apply untrusted-project restrictions to desktop exports")
	_ = buildCmd.Flags().MarkHidden("desktop-safe")
	buildCmd.Flags().BoolVar(&buildReadingPreview, "reading-preview", false, "Build a local reading preview")
	_ = buildCmd.Flags().MarkHidden("reading-preview")
	buildCmd.MarkFlagsMutuallyExclusive("allow-plugins", "reading-preview")
	buildCmd.Flags().StringVar(&buildReadingFile, "reading-file", "", "Preview one Markdown file in a local folder")
	_ = buildCmd.Flags().MarkHidden("reading-file")
	buildCmd.Flags().StringVar(&buildFile, "file", "", "Publish only this Markdown file and its referenced assets, relative to the source directory")
	buildCmd.MarkFlagsMutuallyExclusive("language", "summary", "file")
	buildCmd.MarkFlagsMutuallyExclusive("language", "chapter")
	buildCmd.MarkFlagsMutuallyExclusive("file", "reading-preview", "chapter")

	// --format takes a comma-separated list, so complete element by element.
	_ = buildCmd.RegisterFlagCompletionFunc("format", func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completeCommaSeparated(build.FormatNames, toComplete), cobra.ShellCompDirectiveNoFileComp
	})
	// --summary names a Markdown file; --output can be either a file or a
	// directory depending on the format, so it keeps plain file completion.
	_ = buildCmd.MarkFlagFilename("summary", "md")
	_ = buildCmd.MarkFlagFilename("overlay", "yaml", "yml")
}

// executeBuild runs `mdpress build` with the command's flags.
func executeBuild(ctx context.Context, inputSource string) error {
	return executeBuildWithDelivery(ctx, inputSource, build.Delivery{})
}

func executeBuildWithDelivery(ctx context.Context, inputSource string, delivery build.Delivery) error {
	run := commandRunSettings()
	run.Delivery = delivery
	opts := build.Options{
		Source:  inputSource,
		Branch:  buildBranch,
		SubDir:  buildSubDir,
		Summary: buildSummary,
		Config:  commandConfigFile(),
		Trust:   commandTrustFlags(),
		Run:     run,
		Formats: buildFormat,
		Output:  buildOutput,
		Overlay: buildOverlay,
		File:    buildFile,
	}
	logger := initLogger()
	dir, books, err := shelfToBuild(opts, openFolderAs, logger)
	if err != nil {
		return err
	}
	if len(books) > 0 {
		if ctx == nil {
			ctx = context.Background()
		}
		return buildShelf(ctx, dir, books, opts, logger)
	}
	return build.Build(ctx, opts, logger)
}
