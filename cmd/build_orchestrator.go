package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/glossary"
	"github.com/yeasy/mdpress/internal/plugin"
	"github.com/yeasy/mdpress/internal/theme"
)

// allowPlugins opts in to executing plugins declared in a remote project's
// book.yaml.  It is registered as the --allow-plugins flag on both the build
// and serve commands.  Plugins are executed at load time (probe), so building
// or serving an untrusted remote repository would otherwise run arbitrary code
// from that repository's book.yaml.  For local sources plugins always load.
// Only newTrustPolicy reads it.
var allowPlugins bool

// allowRemoteHTML opts in to rendering raw HTML from a remote project's
// Markdown. It is the --allow-html flag on build and serve. Without it a
// remote source renders with markdown.allow_html forced off, whatever its own
// book.yaml says: the repository is not the user's, and its <script>,
// <iframe> or <object> would otherwise run in the PDF renderer's Chrome and
// in the preview server's pages. Only newTrustPolicy reads it.
var allowRemoteHTML bool

// remoteHTMLWarning keeps the "raw HTML not rendered" notice to one line per
// process, since serve rebuilds the orchestrator on every change.
var remoteHTMLWarning sync.Once

// trustPolicy says what a book may make mdpress run or render on this
// machine. openProject computes it once, from the source and the command's
// flags, and it is passed down from there: plugin loading, PlantUML's jar and
// loopback server, raw HTML and the remote-only checks all read this value
// and nothing else. The zero value trusts nothing.
type trustPolicy struct {
	// Local reports a source on this machine rather than a clone of a
	// remote repository, whose book.yaml may not name files outside it and
	// whose PDF may not reach the network around it.
	Local bool
	// Code lets the book run programs it chose: the plugins in its
	// book.yaml, its plantuml.jar, and a PlantUML server on this machine.
	Code bool
	// RawHTML lets the book's markdown.allow_html take effect.
	RawHTML bool
	// codeOff reports that the user turned the book's code off
	// (--no-plugins, the reading preview), so leaving it out needs no
	// warning.
	codeOff bool
}

// newTrustPolicy computes the policy for a local or remote source from the
// command's flags. It is the only reader of those flags.
func newTrustPolicy(remote bool) trustPolicy {
	off := noBuildPlugins || buildReadingPreview
	return trustPolicy{
		Local:   !remote,
		Code:    !off && (!remote || allowPlugins),
		RawHTML: !remote || allowRemoteHTML,
		codeOff: off,
	}
}

// localTrust is the policy of the user's own project when no build flag
// restricts it: everything book.yaml asks for. validate and doctor, which
// only read local directories, use it.
func localTrust() trustPolicy {
	return trustPolicy{Local: true, Code: true, RawHTML: true}
}

// BuildOrchestrator encapsulates the shared build initialization workflow
// used by both `build` and `serve` commands.
type buildOrchestrator struct {
	Config *config.BookConfig
	Theme  *theme.Theme
	Gloss  *glossary.Glossary
	Logger *slog.Logger
	// PluginManager manages loaded plugins and dispatches hook calls throughout the
	// build pipeline.  It is an empty (no-op) Manager when no plugins are configured.
	PluginManager *plugin.Manager
	// Trust is what the book may run or render; see trustPolicy.
	Trust trustPolicy
}

// customThemePath returns the on-disk YAML file the configured theme should
// be loaded from, or "" when the theme should resolve to a built-in.
//
// Two custom-theme sources are supported (this is the mechanism advertised by
// `mdpress themes show`):
//  1. style.theme set to a YAML file path (ending in .yaml or .yml),
//     resolved relative to the directory containing book.yaml.
//  2. A project-local override at <project>/themes/<name>.yaml, where <name>
//     is the configured theme name (the default "technical" when unset).
//     When the file exists it replaces the built-in theme of the same name.
func customThemePath(cfg *config.BookConfig) string {
	if cfg.IsSingleFileExport() {
		return ""
	}
	name := cfg.Style.Theme
	if strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml") {
		return cfg.ResolvePath(name)
	}
	if name == "" {
		name = defaultThemeName
	}
	// A theme name is a single file name under themes/; "../x" must not walk
	// out of it (Validate rejects such names, this keeps the lookup honest).
	if strings.ContainsAny(name, `/\`) {
		return ""
	}
	for _, ext := range []string{".yaml", ".yml"} {
		override := cfg.ResolvePath(filepath.Join("themes", name+ext))
		if info, err := os.Stat(override); err == nil && info.Mode().IsRegular() {
			return override
		}
	}
	return ""
}

// NewBuildOrchestrator creates a fully initialized orchestrator from config.
// It loads the theme (custom theme file, or built-in with fallback), creates
// the parser, and loads the glossary and, as trust allows, the plugins.
func newBuildOrchestrator(cfg *config.BookConfig, trust trustPolicy, logger *slog.Logger) (*buildOrchestrator, error) {
	// A remote project's book.yaml must not name files outside the clone:
	// the custom CSS, cover image and theme file below are read from disk
	// and published.
	if !trust.Local && cfg != nil {
		if err := cfg.ValidateRemoteSource(); err != nil {
			return nil, fmt.Errorf("remote project configuration: %w", err)
		}
	}
	// Initialize the theme. A project-local custom theme (explicit
	// style.theme YAML path or themes/<name>.yaml override) takes
	// precedence over the built-ins; a custom theme that fails to load or
	// validate is a hard error rather than a silent fallback.
	tm := theme.NewThemeManager()
	var thm *theme.Theme
	var err error
	if path := customThemePath(cfg); path != "" {
		thm, err = tm.LoadFromFile(path)
		if err != nil {
			return nil, fmt.Errorf("custom theme %s: %w", path, err)
		}
		logger.Debug("loaded custom theme", slog.String("path", path), slog.String("theme", thm.Name))
	} else {
		thm, err = tm.Get(cfg.Style.Theme)
		if err != nil {
			logger.Warn("theme lookup failed, falling back to default", slog.String("theme", cfg.Style.Theme), slog.Any("error", err))
			thm, err = tm.Get(defaultThemeName)
			if err != nil {
				return nil, fmt.Errorf("failed to load default theme: %w", err)
			}
		}
	}

	// book.yaml's `style` typography wins over the theme's own values, so a
	// user can retune a built-in theme without forking it. Applied here, once,
	// so every renderer that reads the theme picks it up.
	thm.ApplyTypography(theme.TypographyOverride{
		FontFamily: cfg.Style.FontFamily,
		FontSize:   cfg.Style.FontSize,
		LineHeight: cfg.Style.LineHeight,
	})

	// Page geometry travels the other way: every renderer reads it off the
	// config, so the theme's page_size/margins have to be merged in here or
	// they reach nothing. Before this, a themes/<name>.yaml saying
	// `page_size: A5` still produced an A4 PDF, and `themes show technical`
	// advertised 20 mm margins that no build ever used.
	cfg.ApplyThemeLayout(thm.PageSize, config.MarginConfig{
		Top:    thm.Margins.Top,
		Bottom: thm.Margins.Bottom,
		Left:   thm.Margins.Left,
		Right:  thm.Margins.Right,
	})

	// style.code_theme has to land on the theme for the same reason. Every
	// stylesheet emitter — site, standalone HTML, ePub and PDF — reads
	// thm.CodeTheme, so an override kept in a local variable reached only the
	// parser: `code_theme: monokai` tagged the block "chroma dark" while still
	// painting it the theme's light github palette, in every format.
	if cfg.Style.CodeTheme != "" {
		thm.CodeTheme = cfg.Style.CodeTheme
	}

	restrictRemoteRawHTML(cfg, trust, logger)

	// Load the glossary when configured.
	var gloss *glossary.Glossary
	if cfg.GlossaryFile != "" {
		gloss, err = glossary.ParseFile(cfg.GlossaryFile)
		if err != nil {
			logger.Warn("failed to parse GLOSSARY.md", slog.Any("error", err))
		}
	}

	pluginMgr, err := loadBookPlugins(cfg, trust, logger)
	if err != nil {
		return nil, err
	}

	return &buildOrchestrator{
		Config:        cfg,
		Theme:         thm,
		Gloss:         gloss,
		Logger:        logger,
		PluginManager: pluginMgr,
		Trust:         trust,
	}, nil
}

// restrictRemoteRawHTML turns raw HTML off unless trust allows it: for a
// remote source, unless the user passed --allow-html. It overrides the
// project's own book.yaml, which is as untrusted as its Markdown.
func restrictRemoteRawHTML(cfg *config.BookConfig, trust trustPolicy, logger *slog.Logger) {
	if trust.RawHTML || cfg == nil || !cfg.AllowRawHTML() {
		return
	}
	off := false
	cfg.Markdown.AllowHTML = &off
	remoteHTMLWarning.Do(func() {
		logger.Warn("Raw HTML in a remote project's Markdown is not rendered; pass --allow-html to trust it.")
	})
}

// loadBookPlugins loads the plugins declared in book.yaml, as trust allows.
//
// Plugins execute at load time (probe), so refuse to run plugins declared
// by a remote project unless the user explicitly opts in with
// --allow-plugins. Desktop exports opt out for local books too.
//
// Each plugin loads on its own and each failure is reported, but a declared
// plugin that cannot load fails the build: publishing without it would
// silently leave out whatever it adds.
func loadBookPlugins(cfg *config.BookConfig, trust trustPolicy, logger *slog.Logger) (*plugin.Manager, error) {
	if cfg == nil || len(cfg.Plugins) == 0 {
		return plugin.NewManager(), nil
	}
	if !trust.Code {
		if !trust.Local && !trust.codeOff {
			logger.Warn(fmt.Sprintf("Refusing to run %d plugin(s) from a remote project; pass --allow-plugins to trust and execute them.", len(cfg.Plugins)))
		}
		return plugin.NewManager(), nil
	}
	mgr, err := plugin.LoadPlugins(cfg)
	if err == nil {
		return mgr, nil
	}
	var names []string
	for _, loadErr := range plugin.LoadErrors(err) {
		logger.Warn("plugin failed to load", slog.String("plugin", loadErr.Name), slog.Any("error", loadErr.Err))
		names = append(names, strconv.Quote(loadErr.Name))
	}
	if cleanupErr := mgr.CleanupAll(); cleanupErr != nil {
		logger.Warn("plugin cleanup failed", slog.Any("error", cleanupErr))
	}
	subject := "plugin " + names[0]
	if len(names) > 1 {
		subject = "plugins " + strings.Join(names, ", ")
	}
	return nil, fmt.Errorf("%s %w (see the warnings above): fix the path or program under plugins: in book.yaml, or remove the entry",
		subject, errPluginLoad)
}

// errPluginLoad marks a declared plugin that did not load, so a command with
// a switch to skip plugins can name it in the error.
var errPluginLoad = errors.New("failed to load")

// ProcessChapters runs the ChapterPipeline and returns results.
func (o *buildOrchestrator) ProcessChapters(ctxOpts ...context.Context) (*chapterPipelineResult, error) {
	ctx := context.Background()
	if len(ctxOpts) > 0 && ctxOpts[0] != nil {
		ctx = ctxOpts[0]
	}
	return o.ProcessChaptersWithOptions(ctx, chapterPipelineOptions{})
}

// ProcessChaptersWithOptions runs the ChapterPipeline with caller-provided options.
func (o *buildOrchestrator) ProcessChaptersWithOptions(ctx context.Context, options chapterPipelineOptions) (*chapterPipelineResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	pipeline := newChapterPipeline(o.Config, o.Theme, o.Gloss, o.Logger, o.PluginManager)
	pipeline.trust = o.Trust
	return pipeline.ProcessWithOptions(ctx, options)
}

// cleanupPlugins releases the resources of every loaded plugin. It is safe to
// defer right after the orchestrator is created, on success and failure alike.
func (o *buildOrchestrator) cleanupPlugins() {
	if o.PluginManager == nil {
		return
	}
	if err := o.PluginManager.CleanupAll(); err != nil {
		o.Logger.Warn("plugin cleanup failed", slog.Any("error", err))
	}
}

// LoadCustomCSS loads user-provided CSS.
func (o *buildOrchestrator) LoadCustomCSS() string {
	return loadCustomCSS(o.Config, o.Logger)
}
