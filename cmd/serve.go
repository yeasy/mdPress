// serve.go implements the local live preview server.
// It watches files, rebuilds HTML on change, and pushes reload events over WebSocket.
package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/plugin"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/internal/server"
	"github.com/yeasy/mdpress/pkg/utils"
)

const (
	defaultServePort = 9000
	defaultServeHost = "127.0.0.1"
	// serveStagingDirPattern names the per-rebuild staging directory created
	// next to the output. The file watcher skips directories matching it by
	// name (internal/server.isIgnoredDirName), so changing it here without
	// changing it there makes every rebuild retrigger the watcher.
	serveStagingDirPattern = "mdpress-serve-*.tmp"
)

var (
	servePort int
	serveHost string
	serveDir  string
	serveOpen bool
	serveEdit bool
	// serveAllowedHosts are extra Host header names the preview answers to,
	// for a tunnel or reverse proxy in front of it.
	serveAllowedHosts []string
)

// serveOptions encapsulates configuration for the serve command.
type serveOptions struct {
	Port        int
	Host        string
	OutputDir   string
	AutoOpen    bool
	Edit        bool
	PortChanged bool
	// AllowedHosts are extra Host header names (port optional) the server
	// accepts on top of loopback names and the --host address.
	AllowedHosts []string
}

var serveCmd = &cobra.Command{
	Use:           "serve [source]",
	Short:         "Start the live preview server",
	SilenceUsage:  true,
	SilenceErrors: true,
	Long: `Build an HTML site and start a local HTTP server with live reload.

Supports both local directories and GitHub repository URLs as input.
Also supports zero-config mode by auto-discovering .md files.

Examples:
  mdpress serve
  mdpress serve --port 9000
  mdpress serve --host 0.0.0.0
  mdpress serve --open
  mdpress serve --edit --open
  mdpress serve --allowed-host preview.example.com
  mdpress serve --config path/to/book.yaml
  mdpress serve https://github.com/yeasy/agentic_ai_guide
  mdpress serve https://github.com/yeasy/agentic_ai_guide --branch main`,
	RunE: func(cmd *cobra.Command, args []string) error {
		var inputSource string
		if len(args) > 0 {
			inputSource = args[0]
		}
		opts := serveOptions{
			Port:         servePort,
			Host:         serveHost,
			OutputDir:    serveDir,
			AutoOpen:     serveOpen,
			Edit:         serveEdit,
			PortChanged:  cmd.Flags().Changed("port"),
			AllowedHosts: serveAllowedHosts,
		}
		return executeServe(cmd.Context(), inputSource, opts)
	},
}

func init() {
	serveCmd.Flags().IntVar(&servePort, "port", defaultServePort, "HTTP server port")
	serveCmd.Flags().StringVar(&serveHost, "host", defaultServeHost, "HTTP listen address")
	serveCmd.Flags().StringVarP(&serveDir, "output", "o", "", "Directory to write the generated site (default _book)")
	serveCmd.Flags().BoolVar(&serveEdit, "edit", false, "Click text to edit local Markdown in the preview (loopback only)")
	serveCmd.Flags().BoolVar(&serveOpen, "open", false, "Open the browser automatically (default false)")
	serveCmd.Flags().StringSliceVar(&serveAllowedHosts, "allowed-host", nil, "Extra host name the preview answers to, e.g. a tunnel or reverse proxy (repeatable; localhost and the --host address are always allowed)")
	serveCmd.Flags().StringVar(&buildSummary, "summary", "", "Path to SUMMARY.md file")
	serveCmd.Flags().StringVar(&buildBranch, "branch", "", "Git branch name (GitHub sources only)")
	serveCmd.Flags().StringVar(&buildSubDir, "subdir", "", "Subdirectory inside the source")
	serveCmd.Flags().BoolVar(&allowPlugins, "allow-plugins", false, "Execute plugins declared by a remote project's book.yaml (arbitrary code; local sources always run plugins)")
	serveCmd.Flags().BoolVar(&allowRemoteHTML, "allow-html", false, "Render raw HTML from a remote project's Markdown (local sources always render it unless book.yaml turns it off)")
}

func executeServe(ctx context.Context, inputSource string, opts serveOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}

	logger := initLogger()
	localPreview := len(opts.AllowedHosts) == 0 && loopbackServeHost(opts.Host)
	if opts.Edit && !localPreview {
		return fmt.Errorf("--edit requires a loopback listen address and cannot be combined with --allowed-host")
	}

	// ========== 1. Resolve the source and load its config ==========
	// Exactly as `build` does: the preview used to resolve the source on its
	// own, ignored --subdir for a local project (previewing the parent
	// directory instead) and silently accepted --branch without a source.
	req := projectRequest{Source: inputSource, Branch: buildBranch, SubDir: buildSubDir, Summary: buildSummary, LocalOnly: opts.Edit, Config: commandConfigFile(), Trust: commandTrustFlags()}
	proj, err := openProject(req, logger)
	if err != nil {
		return err
	}
	defer proj.Close(logger)
	workDir := proj.Dir

	// The config is reloaded on every rebuild, so edits to book.yaml and
	// SUMMARY.md show up in the preview.
	// A post deleted or renamed while its SUMMARY.md entry remains leaves
	// that entry out of the preview rather than stopping it.
	loadConfig := func(ctx context.Context) (*config.BookConfig, error) {
		return proj.loadConfig(config.WithMissingChapters(ctx), req, logger)
	}

	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}

	// Resolve the output directory.
	outputDir := filepath.Clean(opts.OutputDir)
	if opts.OutputDir == "" {
		outputDir = filepath.Join(cfg.BaseDir(), "_book")
	}

	// Every rebuild replaces what the site writes in outputDir, so a
	// directory with no trace of an earlier mdPress site is refused up front,
	// exactly like `mdpress build --format site` does.
	//
	// This runs before any cleanup: a refused run must leave the filesystem
	// exactly as it found it. The sweep below used to run first, so `serve`
	// deleted scratch next to the output and only then bailed out.
	if _, err := planSiteOutput(outputDir, cfg); err != nil {
		return err
	}

	// A serve process killed mid-rebuild (Ctrl-C at the wrong moment, or
	// SIGKILL) leaves the staging directory behind. Sweep it now so the
	// project does not accumulate mdpress-serve-*.tmp copies.
	cleanupServeLeftovers(outputDir, logger)

	// Warn when binding to a non-loopback address as this exposes the
	// preview server (including WebSocket and all generated content) to
	// other machines on the network.
	if opts.Host != "" && opts.Host != "127.0.0.1" && opts.Host != "::1" && opts.Host != "localhost" {
		logger.Warn("Server is exposed to the network; use only on trusted networks", slog.String("host", opts.Host))
	}

	srv := server.NewServer(opts.Host, opts.Port, workDir, outputDir, logger)
	srv.AutoOpen = opts.AutoOpen
	srv.AllowedHosts = opts.AllowedHosts
	if !proj.Remote {
		srv.ReaderAI = server.NewReaderAI(workDir)
	}
	if opts.Edit {
		srv.Editor = &server.SourceEditor{}
	}

	var ln net.Listener
	if opts.PortChanged {
		ln, err = srv.Listen()
		if err != nil {
			return fmt.Errorf("failed to listen: %w", err)
		}
	} else {
		ln, err = srv.ListenFrom(defaultServePort)
		if err != nil {
			return fmt.Errorf("failed to listen on default port: %w", err)
		}
	}
	listenerOwned := true
	defer func() {
		if listenerOwned {
			ln.Close() //nolint:errcheck
		}
	}()

	// standalone.html is written in the background after each build; see
	// standaloneWriter.
	standalone := &standaloneWriter{logger: logger}
	defer standalone.Cancel()

	var publishedPages atomic.Value // holds the immutable chapter URLs from the last successful build
	var publishedConfig atomic.Pointer[config.BookConfig]
	publish := func(cfg *config.BookConfig, built previewBuild) {
		publishedConfig.Store(cfg)
		// The editor must keep using the visible site's sources if a swap fails.
		if srv.Editor != nil {
			srv.Editor.SetPages(cfg.BaseDir(), built.editablePages)
		}
		publishedPages.Store(built.pages)
		standalone.Start(ctx, built.standalone, filepath.Join(outputDir, built.dir))
	}

	srv.BuildFunc = func() error {
		// Nothing may write into the output directory while it is swapped.
		standalone.Cancel()
		// Reload the config on every rebuild.
		newCfg, err := loadConfig(ctx)
		if err != nil {
			return fmt.Errorf("reload config: %w", err)
		}
		// Build to a temporary directory first, then swap on success.
		staging, err := newSiteStaging(filepath.Dir(outputDir), serveStagingDirPattern)
		if err != nil {
			return fmt.Errorf("create temp output dir: %w", err)
		}
		defer staging.Discard(logger)
		built, buildErr := buildServeOutput(ctx, newCfg, proj.Trust, staging.Site, logger, srv.Editor)
		if buildErr != nil {
			return buildErr
		}
		// Downloads may have been added since the preview started.
		keepOthers, err := planSiteOutput(outputDir, newCfg)
		if err != nil {
			return err
		}
		if err := srv.SwapOutput(func() error {
			if keepOthers {
				return staging.overlay(outputDir)
			}
			return staging.install(outputDir, logger)
		}); err != nil {
			// Rename can fail across devices; fall back to building in place.
			logger.Debug("Site swap failed, rebuilding in place", slog.Any("error", err))
			if built, err = buildServeOutput(ctx, newCfg, proj.Trust, outputDir, logger, srv.Editor); err != nil {
				return err
			}
		}
		publish(newCfg, built)
		return nil
	}

	// Initial build.
	logger.Info("Running initial site build", slog.String("title", cfg.Book.Title))
	built, err := buildServeOutput(ctx, cfg, proj.Trust, outputDir, logger, srv.Editor)
	if err != nil {
		return fmt.Errorf("failed to build site: %w", err)
	}
	publish(cfg, built)
	if localPreview && !proj.Remote && built.pages != nil {
		if opts.Edit {
			srv.ReadOutline = func(ctx context.Context) (*config.EditableOutline, error) {
				current, err := loadConfig(ctx)
				if err != nil {
					return nil, err
				}
				return config.ReadEditableOutline(current, current.OutlineFile)
			}
			srv.AddOutlineChapter = func(ctx context.Context, request config.AddOutlineChapterRequest) error {
				current, err := loadConfig(ctx)
				if err != nil {
					return err
				}
				return config.AddOutlineChapter(current, current.OutlineFile, request)
			}
			srv.Editor.Retitle = func(file, from, title string) error {
				current, err := loadConfig(ctx)
				if err != nil {
					return err
				}
				return retitleChapter(current, file, from, title)
			}
			srv.Editor.TitleEditable = func() bool { return titlesEditable(publishedConfig.Load()) }
		}
		srv.PublishedPage = func(file string) string {
			return publishedPages.Load().(previewPages)[linkrewrite.NormalizePath(file)]
		}
		srv.PublishCheck = func(ctx context.Context) ([]server.PublishIssue, error) {
			current, err := loadConfig(ctx)
			if err != nil {
				return nil, err
			}
			if needsLanguageFolder(current) {
				return nil, fmt.Errorf("select a language directory with --subdir to check a multilingual book")
			}
			configPath, _ := proj.configLocation()
			issues, err := collectPublishIssues(ctx, current, configPath)
			pages := publishedPages.Load().(previewPages)
			for i := range issues {
				issues[i].Page = pages[linkrewrite.NormalizePath(issues[i].File)]
			}
			return issues, err
		}
		if srv.Editor != nil {
			srv.ApplyPublishFix = func(ctx context.Context, id, value string) error {
				current, err := loadConfig(ctx)
				if err != nil {
					return err
				}
				configPath, _ := proj.configLocation()
				return applyPublishFix(ctx, current, configPath, id, value)
			}
		}
	}

	// before_serve and after_serve bracket the server's life. Each rebuild
	// loads and releases plugins of its own, so these two phases use a set
	// loaded once, under the same trust rules as a build.
	servePlugins, err := loadBookPlugins(cfg, proj.Trust, logger)
	if err != nil {
		return err
	}
	defer func() {
		if err := servePlugins.CleanupAll(); err != nil {
			logger.Warn("plugin cleanup failed", slog.Any("error", err))
		}
	}()
	serveHook := func(ctx context.Context, phase plugin.Phase) {
		runPluginHook(servePlugins, &plugin.HookContext{Context: ctx, Config: cfg, Phase: phase, Metadata: map[string]any{}}, logger)
	}
	serveHook(ctx, plugin.PhaseBeforeServe)

	listenerOwned = false
	err = srv.StartWithListener(ctx, ln)
	// The server usually stops because ctx was canceled (Ctrl-C), which
	// would kill an after_serve plugin before it ran.
	afterCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	serveHook(afterCtx, plugin.PhaseAfterServe)
	return err
}

// cleanupServeLeftovers removes the mdpress-serve-*.tmp staging directories
// the rebuild swap creates next to the output directory. They are only ever
// meaningful inside a single rebuild, so any that survive belong to a previous
// run that did not exit cleanly.
//
// It deliberately never touches "<outputDir>.old". mdpress no longer parks the
// previous site there, and sweeping that name destroyed hand-made backups of
// the last release that happened to sit next to the output directory.
func cleanupServeLeftovers(outputDir string, logger *slog.Logger) {
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(outputDir), serveStagingDirPattern))
	if err != nil {
		logger.Debug("Failed to scan for leftover staging directories", slog.Any("error", err))
		return
	}
	for _, dir := range matches {
		if err := os.RemoveAll(dir); err != nil {
			logger.Debug("Failed to remove leftover staging directory", slog.String("dir", dir), slog.Any("error", err))
		}
	}
}

func loopbackServeHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// buildServeOutput builds what serve should preview into outputDir: the same
// multi-language tree `build` produces when LANGS.md is present, and the
// ordinary single site otherwise. The preview used to ignore LANGS.md
// entirely, auto-discovering the root as one book — 60 mixed-language sidebar
// links, no sections, no switcher — while the identical directory built
// correctly, so what the author previewed was not what they would ship.
func buildServeOutput(ctx context.Context, cfg *config.BookConfig, trust trustPolicy, outputDir string, logger *slog.Logger, editor *server.SourceEditor) (previewBuild, error) {
	if cfg.LangsFile != "" {
		langs, langsErr, err := projectLanguages(cfg)
		if err != nil {
			return previewBuild{}, err
		}
		if langsErr != nil {
			logger.Warn("failed to parse LANGS.md, previewing as a single-language project", slog.Any("error", langsErr))
		} else if len(langs) > 0 {
			if editor != nil && !i18n.HasRoot(langs) {
				return previewBuild{}, fmt.Errorf("--edit supports one volume at a time. Preview a language directory directly or select it with --subdir")
			}
			// The language beside LANGS.md is the book being previewed and
			// edited; the others are there to switch to.
			// output.language_paths may publish it in a folder of its own.
			var root previewBuild
			err := buildMultilingualTree(ctx, cfg.BaseDir(), buildResources{Trust: trust, Run: commandRunSettings()}, langs, cfg.Output.DefaultLanguage, []string{"site"}, outputDir, logger, func(planned *config.BookConfig, siteDir string) error {
				// The folder it is published in may name its language.
				if !cfg.IsSet("book.language") {
					cfg.Book.Language = planned.Book.Language
				}
				var err error
				if root, err = buildSiteForServe(ctx, cfg, trust, siteDir, logger, editor); err != nil {
					return err
				}
				return root.below(outputDir, siteDir)
			})
			return root, err
		}
	}
	return buildSiteForServe(ctx, cfg, trust, outputDir, logger, editor)
}

// standaloneRender renders the single-file standalone.html the preview offers
// beside the site.
type standaloneRender func(ctx context.Context) ([]byte, error)

// previewBuild records the chapter routes and deferred HTML export produced by
// a successful single-volume build. A multilingual tree has neither here.
type previewBuild struct {
	standalone    standaloneRender
	pages         previewPages
	editablePages map[string]string
	// dir is the book's site below the preview root, "" when it is the root.
	dir string
}

// below records that the book's site was built into siteDir, a folder of
// outputDir, so its pages are addressed from the preview root.
func (b *previewBuild) below(outputDir, siteDir string) error {
	rel, err := filepath.Rel(outputDir, siteDir)
	if err != nil || rel == "." {
		return err
	}
	b.dir = rel
	prefix := (&url.URL{Path: filepath.ToSlash(rel) + "/"}).EscapedPath()
	for file, page := range b.pages {
		b.pages[file] = prefix + page
	}
	return nil
}

// previewPages maps a normalized source path to its escaped preview URL path.
type previewPages map[string]string

// buildSiteForServe builds the single-language preview site. It assembles the
// book with the same assembleBook the build uses — the preview used to run its
// own chapter loop, which had no glossary page, so every glossary link in the
// preview was dead — and writes the site with file-referenced images.
//
// The standalone HTML needs every image embedded, which used to be done for
// the whole book on every save even though the site itself does not need it.
// It is returned as a function instead, so the caller can produce it off the
// save-to-reload path.
func buildSiteForServe(ctx context.Context, cfg *config.BookConfig, trust trustPolicy, outputDir string, logger *slog.Logger, editor *server.SourceEditor) (previewBuild, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	orchestrator, err := newBuildOrchestrator(cfg, trust, logger)
	if err != nil {
		return previewBuild{}, fmt.Errorf("failed to create build orchestrator: %w", err)
	}
	// Ensure plugin cleanup runs when the build finishes, matching the build command.
	defer orchestrator.cleanupPlugins()

	book, err := assembleBookWith(ctx, orchestrator, buildResources{ReaderEditRanges: editor != nil})
	if err != nil {
		return previewBuild{}, fmt.Errorf("failed to process chapters: %w", err)
	}
	thm := orchestrator.Theme
	customCSS := orchestrator.LoadCustomCSS()

	pageFilenames, err := generateBookSite(cfg, thm, customCSS, outputDir, book.Chapters, book.ChapterFiles, book.ChapterMarkdown, siteOutputMode{live: true})
	if err != nil {
		return previewBuild{}, fmt.Errorf("failed to generate site output: %w", err)
	}
	pages := make(previewPages, len(pageFilenames))
	editablePages := make(map[string]string)
	for i, page := range pageFilenames {
		if file := book.ChapterFiles[i]; file != "" {
			pages[linkrewrite.NormalizePath(file)] = (&url.URL{Path: page}).EscapedPath()
			if editor != nil {
				editablePages[page] = filepath.FromSlash(file)
			}
		}
	}
	logger.Info("Site build completed", slog.String("output", outputDir))

	render := func(ctx context.Context) ([]byte, error) {
		parts, _, err := book.documentParts(ctx, cfg, logger, []string{"html"}, renderer.RenderParts{CustomCSS: customCSS})
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// The background download shares the preview's typeset formulas even
		// when the surrounding links and image URLs differ.
		if !utils.CacheDisabled() {
			parts.MathCache = &previewMathCache{}
		}
		html, err := renderStandaloneHTML(cfg, thm, parts, book.ChapterFiles)
		if err != nil {
			return nil, fmt.Errorf("failed to generate standalone HTML: %w", err)
		}
		return []byte(html), nil
	}
	return previewBuild{standalone: render, pages: pages, editablePages: editablePages}, nil
}

// standaloneWriter produces the preview's standalone.html in the background,
// so a save reloads the browser as soon as the site is ready instead of after
// every image in the book has been base64-encoded.
//
// Only the latest render may write. Cancel supersedes any pending render
// without waiting for it to wind down — the next rebuild must not stall
// behind a render of a book that is already stale — and returns only once no
// superseded render can write any more, so the caller may swap the output
// directory right after.
type standaloneWriter struct {
	logger *slog.Logger

	mu     sync.Mutex // held while writing, and to change generation
	gen    uint64     // identifies the render allowed to write
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Start renders and writes outputDir/standalone.html in the background,
// superseding any render still pending. A nil render does nothing.
func (w *standaloneWriter) Start(parent context.Context, render standaloneRender, outputDir string) {
	w.Cancel()
	if render == nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	w.mu.Lock()
	w.cancel = cancel
	gen := w.gen
	w.mu.Unlock()

	w.wg.Go(func() {
		defer cancel()
		html, err := render(ctx)
		if err != nil {
			if ctx.Err() == nil {
				w.logger.Warn("Failed to generate standalone HTML", slog.Any("error", err))
			}
			return
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.gen != gen || ctx.Err() != nil {
			return // superseded while rendering
		}
		if err := utils.WriteFileAtomic(filepath.Join(outputDir, "standalone.html"), html, 0o644); err != nil {
			w.logger.Warn("Failed to write standalone HTML", slog.Any("error", err))
		}
	})
}

// Cancel supersedes the pending render, if any. When it returns, no render
// started before it can write.
func (w *standaloneWriter) Cancel() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.gen++
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
}

// Wait blocks until every render goroutine has exited.
func (w *standaloneWriter) Wait() {
	w.wg.Wait()
}
