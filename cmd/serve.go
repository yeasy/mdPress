// serve.go implements the local live preview server.
// It watches files, rebuilds HTML on change, and pushes reload events over WebSocket.
package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/plugin"
	"github.com/yeasy/mdpress/internal/server"
	"github.com/yeasy/mdpress/internal/source"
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
	// openFolderAs is the --as flag of serve and build.
	openFolderAs string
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
	// As is how a folder is opened: as one book, as a library, or "auto" for
	// what it is found to be. Empty is "auto".
	As string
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

A folder whose subfolders are books opens as a library: its shelf shows all of
them, and each is built when you open it. --as says which it is when mdPress
should not find out by itself.

Examples:
  mdpress serve
  mdpress serve ~/books
  mdpress serve ~/projects --as library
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
			As:           openFolderAs,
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
	registerAsFlag(serveCmd, "Open a folder as one book or as a library of books: auto, book or library")
	serveCmd.Flags().StringVar(&buildSummary, "summary", "", "Path to SUMMARY.md file")
	serveCmd.Flags().StringVar(&buildBranch, "branch", "", "Git branch name (GitHub sources only)")
	serveCmd.Flags().StringVar(&buildSubDir, "subdir", "", "Subdirectory inside the source")
	serveCmd.Flags().BoolVar(&allowPlugins, "allow-plugins", false, "Execute plugins declared by a remote project's book.yaml (local projects run plugins by default)")
	serveCmd.Flags().BoolVar(&noBuildPlugins, "no-plugins", false, "Preview without executing plugins declared by the book")
	serveCmd.MarkFlagsMutuallyExclusive("allow-plugins", "no-plugins")
	serveCmd.Flags().BoolVar(&allowRemoteHTML, "allow-html", false, "Render raw HTML from a remote project's Markdown (local sources always render it unless book.yaml turns it off)")
}

func executeServe(ctx context.Context, inputSource string, opts serveOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}

	if opts.Port < 0 || opts.Port > 65535 {
		return fmt.Errorf("--port must be between 1 and 65535 (or 0 for any free port), not %d", opts.Port)
	}

	logger := initLogger()
	localPreview := len(opts.AllowedHosts) == 0 && loopbackServeHost(opts.Host)
	if opts.Edit && !localPreview {
		return fmt.Errorf("--edit requires a loopback listen address and cannot be combined with --allowed-host")
	}

	// Exactly as `build` does: the preview used to resolve the source on its
	// own, ignored --subdir for a local project (previewing the parent
	// directory instead) and silently accepted --branch without a source.
	req := build.ProjectRequest{Source: inputSource, Branch: buildBranch, SubDir: buildSubDir, Summary: buildSummary, LocalOnly: opts.Edit, Config: commandConfigFile(), Trust: commandTrustFlags()}
	proj, err := build.OpenProject(req, logger)
	if err != nil {
		return err
	}
	defer proj.Close(logger)

	shelf, err := opensAsLibrary(proj, opts.As, req)
	if err != nil {
		return err
	}
	if shelf {
		return serveShelf(ctx, proj.Dir, opts, logger)
	}

	book, err := newBookPreview(ctx, proj, req, opts, logger)
	if err != nil {
		return err
	}
	around := book.shelfAround()
	// A serve process killed mid-rebuild (Ctrl-C at the wrong moment, or
	// SIGKILL) leaves the staging directory behind. Only sweep empty directories.
	cleanupServeLeftovers(book.outputDir, logger)

	warnExposed(opts.Host, logger)
	ln, err := listenForPreview(book.srv, opts)
	if err != nil {
		return err
	}
	listenerOwned := true
	defer func() {
		if listenerOwned {
			ln.Close() //nolint:errcheck
		}
	}()
	defer book.Close()
	if err := book.Build(ctx); err != nil {
		return err
	}
	book.Finish(ctx)
	select {
	case found := <-around:
		if found.dir != "" {
			others := opts
			others.OutputDir = "" // That is this book's own.
			shelf, discard := newShelf(ctx, found.dir, others, logger)
			defer discard()
			book.srv.StandOn(shelf, found.id)
		}
	case <-time.After(shelfPatience):
	}
	listenerOwned = false
	return book.srv.StartWithListener(ctx, ln)
}

// warnExposed warns when binding to a non-loopback address, as this exposes
// the preview server (including WebSocket and all generated content) to other
// machines on the network.
func warnExposed(host string, logger *slog.Logger) {
	if host != "" && host != "127.0.0.1" && host != "::1" && host != "localhost" {
		logger.Warn("Server is exposed to the network; use only on trusted networks", slog.String("host", host))
	}
}

// listenForPreview binds the port asked for, or the first free one.
func listenForPreview(srv *server.Server, opts serveOptions) (net.Listener, error) {
	if opts.PortChanged {
		return srv.Listen()
	}
	ln, err := srv.ListenFrom(defaultServePort)
	if err != nil {
		return nil, fmt.Errorf("failed to listen on default port: %w", err)
	}
	return ln, nil
}

// bookPreview is the live preview of one book: its server and what builds its
// pages.
type bookPreview struct {
	srv       *server.Server
	proj      *build.Project
	req       build.ProjectRequest
	opts      serveOptions
	logger    *slog.Logger
	cfg       *config.BookConfig
	outputDir string

	// standalone.html is written in the background after each build; see
	// standaloneWriter.
	standalone *standaloneWriter
	// The browser need not wait until the previous site is deleted.
	discarding sync.WaitGroup
	// draft is what was shown first, until a complete build replaces it.
	draft     atomic.Pointer[build.PreviewDraft]
	finishing sync.WaitGroup
	hurry     context.CancelFunc // Ends the work on pages nobody asked for.
	plugins   *plugin.Manager
	hooked    bool
}

// loadConfig reads the book's settings. They are reloaded on every rebuild, so
// edits to book.yaml and SUMMARY.md show up in the preview.
// A post deleted or renamed while its SUMMARY.md entry remains leaves
// that entry out of the preview rather than stopping it.
func (b *bookPreview) loadConfig(ctx context.Context) (*config.BookConfig, error) {
	return b.proj.LoadConfig(config.WithMissingChapters(ctx), b.req, b.logger)
}

// newBookPreview loads the book and checks where its site goes, without
// building or changing anything a refused run must leave alone.
func newBookPreview(ctx context.Context, proj *build.Project, req build.ProjectRequest, opts serveOptions, logger *slog.Logger) (*bookPreview, error) {
	book := &bookPreview{proj: proj, req: req, opts: opts, logger: logger, standalone: &standaloneWriter{logger: logger}}
	cfg, err := book.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	book.cfg = cfg

	// Resolve the output directory.
	outputDir := filepath.Clean(opts.OutputDir)
	if opts.OutputDir == "" {
		outputDir = filepath.Join(cfg.BaseDir(), "_book")
	}
	book.outputDir = outputDir

	// Every rebuild replaces what the site writes in outputDir, so a
	// directory with no trace of an earlier mdPress site is refused up front,
	// exactly like `mdpress build --format site` does.
	//
	// This runs before any cleanup: a refused run must leave the filesystem
	// exactly as it found it. The sweep used to run first, so `serve`
	// deleted scratch next to the output and only then bailed out.
	if _, err := build.PlanSiteOutput(outputDir, cfg); err != nil {
		return nil, err
	}

	srv := server.NewServer(opts.Host, opts.Port, proj.Dir, outputDir, logger)
	srv.AutoOpen = opts.AutoOpen
	srv.AllowedHosts = opts.AllowedHosts
	if !proj.Remote {
		srv.ReaderAI = server.NewReaderAI(proj.Dir)
	} else {
		srv.RemoteProject = source.GitHubProject(req.Source, source.Options{Branch: req.Branch, SubDir: req.SubDir})
	}
	if opts.Edit {
		srv.Editor = &server.SourceEditor{}
	}
	book.srv = srv
	return book, nil
}

// Build builds the site and sets up its rebuilds and its author's tools.
func (b *bookPreview) Build(ctx context.Context) error {
	srv, proj, logger, outputDir, loadConfig := b.srv, b.proj, b.logger, b.outputDir, b.loadConfig
	previewResources := build.Resources{Trust: proj.Trust, Run: commandRunSettings(), Memory: build.NewPreviewMemory(outputDir)}
	var publishedPages atomic.Value // holds the immutable chapter URLs from the last successful build
	var publishedConfig atomic.Pointer[config.BookConfig]
	publish := func(cfg *config.BookConfig, built build.PreviewBuild) {
		publishedConfig.Store(cfg)
		// The editor must keep using the visible site's sources if a swap fails.
		if srv.Editor != nil {
			srv.Editor.SetPages(cfg.BaseDir(), built.EditablePages)
		}
		publishedPages.Store(built.Pages)
		b.standalone.Start(ctx, built.Standalone, filepath.Join(outputDir, built.Dir))
	}

	srv.BuildFunc = func() error {
		if b.hurry != nil {
			b.hurry()
		}
		// Nothing may write into the output directory while it is swapped.
		b.standalone.Cancel()
		// Reload the config on every rebuild.
		newCfg, err := loadConfig(ctx)
		if err != nil {
			return fmt.Errorf("reload config: %w", err)
		}
		// Build to a temporary directory first, then swap on success.
		staging, err := build.NewSiteStaging(filepath.Dir(outputDir), serveStagingDirPattern)
		if err != nil {
			return fmt.Errorf("create temp output dir: %w", err)
		}
		defer b.discarding.Go(func() { staging.Discard(logger) })
		built, buildErr := build.BuildPreview(ctx, newCfg, previewResources, staging.Site, logger, srv.Editor != nil)
		if buildErr != nil {
			return buildErr
		}
		// Downloads may have been added since the preview started.
		keepOthers, err := build.PlanSiteOutput(outputDir, newCfg)
		if err != nil {
			return err
		}
		if err := srv.SwapOutput(func() error {
			if keepOthers {
				return staging.Overlay(outputDir)
			}
			return staging.Install(outputDir)
		}); err != nil {
			return err
		}
		// Every page is complete now.
		srv.SetFinisher(nil)
		if draft := b.draft.Swap(nil); draft != nil {
			draft.Close()
		}
		publish(newCfg, built)
		return nil
	}

	// Initial build.
	logger.Info("Running initial site build", slog.String("title", b.cfg.Book.Title))
	first := previewResources
	first.Draft = true
	built, err := build.BuildPreview(ctx, b.cfg, first, outputDir, logger, srv.Editor != nil)
	if err != nil {
		return fmt.Errorf("failed to build site: %w", err)
	}
	publish(b.cfg, built)
	if built.Draft != nil {
		b.draft.Store(built.Draft)
		srv.SetFinisher(built.Draft.Finish)
	}
	localPreview := len(b.opts.AllowedHosts) == 0 && loopbackServeHost(b.opts.Host)
	if localPreview && !proj.Remote && built.Pages != nil {
		if b.opts.Edit {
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
			return publishedPages.Load().(build.PreviewPages)[linkrewrite.NormalizePath(file)]
		}
		srv.PublishCheck = func(ctx context.Context) (server.PublishReview, error) {
			current, err := loadConfig(ctx)
			if err != nil {
				return server.PublishReview{}, err
			}
			if build.NeedsLanguageFolder(current) {
				return server.PublishReview{}, fmt.Errorf("select a language directory with --subdir to check a multilingual book")
			}
			configPath, _ := proj.ConfigLocation()
			var review server.PublishReview
			if b.opts.Edit {
				review, err = reviewHTMLDownload(ctx, current, configPath, b.req, logger)
			} else {
				review.Issues, err = collectPublishIssues(ctx, current, configPath)
			}
			pages := publishedPages.Load().(build.PreviewPages)
			for i := range review.Issues {
				issue := &review.Issues[i]
				issue.Page = pages[linkrewrite.NormalizePath(issue.File)]
			}
			return review, err
		}
		if srv.Editor != nil {
			srv.ApplyPublishFix = func(ctx context.Context, id, value string) error {
				current, err := loadConfig(ctx)
				if err != nil {
					return err
				}
				configPath, _ := proj.ConfigLocation()
				return applyPublishFix(ctx, current, configPath, id, value)
			}
		}
	}

	// before_serve and after_serve bracket the server's life. Each rebuild
	// loads and releases plugins of its own, so these two phases use a set
	// loaded once, under the same trust rules as a build.
	b.plugins, err = build.LoadBookPlugins(b.cfg, proj.Trust, logger)
	if err != nil {
		return err
	}
	b.hooked = true
	b.hook(ctx, plugin.PhaseBeforeServe)
	return nil
}

// Finish completes a preview that was shown early, in the background.
func (b *bookPreview) Finish(ctx context.Context) {
	draft := b.draft.Load()
	if draft == nil {
		return
	}
	hurried, hurry := context.WithCancel(ctx)
	b.hurry = hurry
	b.finishing.Add(1)
	go func() {
		draft.FinishAll(hurried)
		b.finishing.Done() // Close may keep the build below from starting.
		if hurried.Err() != nil {
			return // A change in the book has it built anyway.
		}
		if err := b.srv.Rebuild(hurried); err != nil && ctx.Err() == nil {
			// The pages go on being finished when they are asked for.
			b.logger.Warn("The preview could not be completed", slog.Any("error", err))
		}
	}()
}

func (b *bookPreview) hook(ctx context.Context, phase plugin.Phase) {
	build.RunPluginHook(b.plugins, &plugin.HookContext{Context: ctx, Config: b.cfg, Phase: phase, Metadata: map[string]any{}}, b.logger)
}

// Close ends the preview after its server has stopped.
func (b *bookPreview) Close() {
	if b.hurry != nil {
		b.hurry()
	}
	if draft := b.draft.Load(); draft != nil {
		draft.Close()
	}
	b.finishing.Wait()
	if b.hooked {
		// The server usually stops because its context was canceled (Ctrl-C),
		// which would kill an after_serve plugin before it ran.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		b.hook(ctx, plugin.PhaseAfterServe)
		if err := b.plugins.CleanupAll(); err != nil {
			b.logger.Warn("plugin cleanup failed", slog.Any("error", err))
		}
	}
	b.discarding.Wait()
	b.standalone.Cancel()
}

// Only remove empty staging directories. A non-empty one may belong to
// another preview or hold the last recoverable copy of a site.
func cleanupServeLeftovers(outputDir string, logger *slog.Logger) {
	parent := filepath.Dir(outputDir)
	entries, err := os.ReadDir(parent)
	if err != nil {
		logger.Debug("Failed to scan for leftover staging directories", slog.Any("error", err))
		return
	}
	for _, entry := range entries {
		if match, _ := filepath.Match(serveStagingDirPattern, entry.Name()); !match || !entry.IsDir() {
			continue
		}
		dir := filepath.Join(parent, entry.Name())
		if err := os.Remove(dir); err != nil {
			logger.Debug("Keeping occupied staging directory", slog.String("dir", dir), slog.Any("error", err))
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
func (w *standaloneWriter) Start(parent context.Context, render build.StandaloneRender, outputDir string) {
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
