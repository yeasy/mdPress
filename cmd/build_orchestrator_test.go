package cmd

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
)

// TestNewBuildOrchestrator_BasicInitialization tests basic orchestrator creation with valid config
func TestNewBuildOrchestrator_BasicInitialization(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title:  "Test Book",
			Author: "Test Author",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.Config != cfg {
		t.Error("Config should match the provided config")
	}

	if orchestrator.Theme == nil {
		t.Error("Theme should be initialized")
	}

	if orchestrator.Logger != logger {
		t.Error("Logger should match the provided logger")
	}

	if orchestrator.PluginManager == nil {
		t.Error("PluginManager should be initialized")
	}
}

// TestNewBuildOrchestrator_WithCodeThemeFromConfig tests that code theme is taken from config when set.
//
// The override has to land on the theme, not just on the parser: every
// stylesheet emitter (site, standalone HTML, ePub, PDF) reads Theme.CodeTheme,
// so while the merge lived in a local variable `code_theme: monokai` tagged the
// block "chroma dark" and then painted it the theme's light github palette, in
// every format at once.
func TestNewBuildOrchestrator_WithCodeThemeFromConfig(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme:     "technical",
			CodeTheme: "monokai",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.Theme.CodeTheme != "monokai" {
		t.Errorf("style.code_theme should override the theme's own: got %q, want %q",
			orchestrator.Theme.CodeTheme, "monokai")
	}
	// Assert the whole chain, not just the field: the stylesheet the renderers
	// build from the theme must be monokai's, not the built-in's github.
	if got := markdown.HighlightCSSLight(orchestrator.Theme.CodeTheme); got != markdown.HighlightCSSLight("monokai") {
		t.Error("the emitted syntax-highlighting stylesheet should be monokai's")
	}
}

// TestNewBuildOrchestrator_WithoutCodeTheme tests that an unset style.code_theme
// leaves the theme's own palette alone.
func TestNewBuildOrchestrator_WithoutCodeTheme(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book:     config.BookMeta{Title: "Test Book"},
		Style:    config.StyleConfig{Theme: "minimal"},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.Theme.CodeTheme != "bw" {
		t.Errorf("unset style.code_theme should inherit the theme's own: got %q, want %q",
			orchestrator.Theme.CodeTheme, "bw")
	}
}

// TestNewBuildOrchestrator_WithThemeFallback tests fallback to default theme when specified theme doesn't exist
func TestNewBuildOrchestrator_WithThemeFallback(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "nonexistent-theme-xyz",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator should not fail with fallback: %v", err)
	}

	if orchestrator.Theme == nil {
		t.Error("Theme should fall back to default")
	}
	// The theme should be the default "technical" theme
}

// TestNewBuildOrchestrator_WithGlossary tests glossary loading when configured
func TestNewBuildOrchestrator_WithGlossary(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	// Create temporary glossary file
	tmpDir := t.TempDir()

	glossaryPath := filepath.Join(tmpDir, "GLOSSARY.md")
	glossaryContent := "# Glossary\n\n## API\nApplication Programming Interface\n"
	if err := os.WriteFile(glossaryPath, []byte(glossaryContent), 0o644); err != nil {
		t.Fatalf("failed to write glossary: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		GlossaryFile: glossaryPath,
		Chapters:     []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.Gloss == nil {
		t.Error("Glossary should be loaded when GlossaryFile is set")
	}
}

// TestNewBuildOrchestrator_WithoutGlossary tests that missing glossary doesn't cause failure
func TestNewBuildOrchestrator_WithoutGlossary(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		GlossaryFile: "", // No glossary
		Chapters:     []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.Gloss != nil {
		t.Error("Glossary should be nil when GlossaryFile is empty")
	}
}

// TestNewBuildOrchestrator_WithInvalidGlossary tests graceful handling of invalid glossary files
func TestNewBuildOrchestrator_WithInvalidGlossary(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		GlossaryFile: "/nonexistent/glossary/path/GLOSSARY.md",
		Chapters:     []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator should not fail with invalid glossary: %v", err)
	}

	// Should continue with nil glossary
	if orchestrator.Gloss != nil {
		t.Error("Glossary should be nil when file cannot be parsed")
	}
}

// TestProcessChapters_EmptyChapters tests ProcessChapters with no chapters configured.
// With an empty chapter list the pipeline returns an error.
func TestProcessChapters_EmptyChapters(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	_, err = orchestrator.ProcessChapters()
	if err == nil {
		t.Error("ProcessChapters with empty chapters should return an error")
	}
}

// TestProcessChapters_WithRealChapter tests ProcessChapters with a real chapter file
func TestProcessChapters_WithRealChapter(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	tmpDir := t.TempDir()

	chapterPath := filepath.Join(tmpDir, "ch1.md")
	if err := os.WriteFile(chapterPath, []byte("# Chapter 1\n\nHello world.\n"), 0o644); err != nil {
		t.Fatalf("failed to write chapter: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{
			{Title: "Chapter 1", File: "ch1.md"},
		},
	}
	cfg.SetBaseDir(tmpDir)

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	result, err := orchestrator.ProcessChapters()
	if err != nil {
		t.Fatalf("ProcessChapters failed: %v", err)
	}

	if result == nil {
		t.Fatal("result should not be nil")
	}
}

// TestProcessChapters_WithCanceledContext tests ProcessChapters with canceled context
func TestProcessChapters_WithCanceledContext(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Immediately cancel

	_, err = orchestrator.ProcessChapters(ctx)
	// Should return an error (either context canceled or no chapters)
	if err == nil {
		t.Error("ProcessChapters with canceled context should return an error")
	}
}

// TestProcessChaptersWithOptions_EmptyChapters tests with empty chapters
func TestProcessChaptersWithOptions_EmptyChapters(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	ctx := context.Background()
	options := chapterPipelineOptions{}

	_, err = orchestrator.ProcessChaptersWithOptions(ctx, options)
	if err == nil {
		t.Error("ProcessChaptersWithOptions with empty chapters should return an error")
	}
}

// TestProcessChaptersWithOptions_WithConcurrencyOption tests with concurrency option
func TestProcessChaptersWithOptions_WithConcurrencyOption(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	tmpDir := t.TempDir()

	chapterPath := filepath.Join(tmpDir, "ch1.md")
	if err := os.WriteFile(chapterPath, []byte("# Hello\n"), 0o644); err != nil {
		t.Fatalf("failed to write chapter: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{
			{Title: "Hello", File: "ch1.md"},
		},
	}
	cfg.SetBaseDir(tmpDir)

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	ctx := context.Background()
	options := chapterPipelineOptions{
		MaxConcurrency: 4,
	}

	result, err := orchestrator.ProcessChaptersWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("ProcessChaptersWithOptions with concurrency failed: %v", err)
	}

	if result == nil {
		t.Fatal("result should not be nil")
	}
}

// TestProcessChaptersWithOptions_WithNilContext tests with nil context
func TestProcessChaptersWithOptions_WithNilContext(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	options := chapterPipelineOptions{}

	// Pass nil context - should be handled (returns error because no chapters)
	//nolint:staticcheck // testing nil context handling
	_, err = orchestrator.ProcessChaptersWithOptions(nil, options)
	// Error expected because no chapters, but should not panic
	if err == nil {
		t.Error("expected error with empty chapters")
	}
}

// TestLoadCustomCSS_NoCustomCSS tests loading when no custom CSS is configured
func TestLoadCustomCSS_NoCustomCSS(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme:     "technical",
			CustomCSS: "",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	css := orchestrator.LoadCustomCSS()
	if css != "" {
		t.Errorf("expected empty CSS when CustomCSS is not configured, got: %q", css)
	}
}

// TestLoadCustomCSS_WithValidFile tests loading custom CSS from a valid file
func TestLoadCustomCSS_WithValidFile(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	// Create temporary CSS file
	tmpDir := t.TempDir()

	cssPath := filepath.Join(tmpDir, "custom.css")
	cssContent := "body { color: #333; font-family: Arial, sans-serif; }"
	if err := os.WriteFile(cssPath, []byte(cssContent), 0o644); err != nil {
		t.Fatalf("failed to write CSS file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme:     "technical",
			CustomCSS: cssPath,
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	css := orchestrator.LoadCustomCSS()
	if css == "" {
		t.Error("expected non-empty CSS when valid file is provided")
	}

	if css != cssContent {
		t.Errorf("expected CSS content to match, got: %q", css)
	}
}

// TestLoadCustomCSS_WithInvalidPath tests loading custom CSS from invalid path
func TestLoadCustomCSS_WithInvalidPath(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme:     "technical",
			CustomCSS: "/nonexistent/path/to/custom.css",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	css := orchestrator.LoadCustomCSS()
	// Should return empty string on error (graceful fallback)
	if css != "" {
		t.Errorf("expected empty CSS when file cannot be loaded, got: %q", css)
	}
}

// TestLoadCustomCSS_MultipleInvocations tests that LoadCustomCSS is idempotent
func TestLoadCustomCSS_MultipleInvocations(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	// Create temporary CSS file
	tmpDir := t.TempDir()

	cssPath := filepath.Join(tmpDir, "custom.css")
	cssContent := "body { margin: 0; padding: 0; }"
	if err := os.WriteFile(cssPath, []byte(cssContent), 0o644); err != nil {
		t.Fatalf("failed to write CSS file: %v", err)
	}

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme:     "technical",
			CustomCSS: cssPath,
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	css1 := orchestrator.LoadCustomCSS()
	css2 := orchestrator.LoadCustomCSS()

	if css1 != css2 {
		t.Error("LoadCustomCSS should return same content on multiple calls")
	}
}

// TestBuildOrchestrator_ThemeFields tests that theme is properly initialized
func TestBuildOrchestrator_ThemeFields(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.Theme == nil {
		t.Fatal("Theme should not be nil")
	}

	// Verify theme has a name set
	if orchestrator.Theme.Name == "" {
		t.Error("Theme should have Name set")
	}
}

// TestBuildOrchestrator_ParserFields tests that parser is properly initialized
func TestBuildOrchestrator_ParserFields(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	if _, err := newBuildOrchestrator(cfg, localTrust(), logger); err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}
}

// TestBuildOrchestrator_LoggerPreservation tests that logger is preserved
func TestBuildOrchestrator_LoggerPreservation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.Logger != logger {
		t.Error("Logger should be the same instance passed to NewBuildOrchestrator")
	}
}

// TestBuildOrchestrator_ConfigPreservation tests that config is preserved
func TestBuildOrchestrator_ConfigPreservation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title:  "Test Book",
			Author: "Test Author",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.Config != cfg {
		t.Error("Config should be the same instance passed to NewBuildOrchestrator")
	}

	if orchestrator.Config.Book.Title != "Test Book" {
		t.Errorf("Config.Book.Title should be preserved, got: %q", orchestrator.Config.Book.Title)
	}

	if orchestrator.Config.Book.Author != "Test Author" {
		t.Errorf("Config.Book.Author should be preserved, got: %q", orchestrator.Config.Book.Author)
	}
}

// TestNewBuildOrchestrator_RemotePluginsGated verifies that plugins declared by
// a remote project are NOT loaded unless --allow-plugins is set, while local
// sources keep loading them.
func TestNewBuildOrchestrator_RemotePluginsGated(t *testing.T) {
	cfgWithPlugin := func() *config.BookConfig {
		return &config.BookConfig{
			Book:  config.BookMeta{Title: "Test Book"},
			Style: config.StyleConfig{Theme: "technical"},
			Plugins: []config.PluginConfig{
				{Name: "sample", Path: "plugins/sample"},
			},
			Chapters: []config.ChapterDef{},
		}
	}

	// Save and restore the flag the policy is computed from.
	prevAllow := allowPlugins
	defer func() { allowPlugins = prevAllow }()

	t.Run("remote without opt-in is gated with warning", func(t *testing.T) {
		allowPlugins = false

		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))

		orch, err := newBuildOrchestrator(cfgWithPlugin(), newTrustPolicy(true), logger)
		if err != nil {
			t.Fatalf("newBuildOrchestrator failed: %v", err)
		}
		if orch.PluginManager == nil {
			t.Fatal("PluginManager should be a no-op manager, not nil")
		}
		if got := len(orch.PluginManager.Plugins()); got != 0 {
			t.Errorf("expected 0 plugins when gated, got %d", got)
		}
		if !strings.Contains(buf.String(), "Refusing to run 1 plugin(s) from a remote project") {
			t.Errorf("expected refusal warning, got logs: %q", buf.String())
		}
	})

	t.Run("remote with --allow-plugins attempts to load", func(t *testing.T) {
		allowPlugins = true

		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))

		// The declared plugin does not exist, so trying to load it fails
		// the build instead of quietly publishing without it.
		_, err := newBuildOrchestrator(cfgWithPlugin(), newTrustPolicy(true), logger)
		if err == nil || !strings.Contains(err.Error(), `plugin "sample" failed to load`) {
			t.Fatalf("newBuildOrchestrator error = %v, want a load failure naming the plugin", err)
		}
		if strings.Contains(err.Error(), "--no-plugins") {
			t.Errorf("error %q names --no-plugins, which serve does not have", err)
		}
		if strings.Contains(buf.String(), "Refusing to run") {
			t.Errorf("did not expect refusal warning when --allow-plugins is set, got: %q", buf.String())
		}
	})

	t.Run("local source is not gated", func(t *testing.T) {
		allowPlugins = false

		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))

		if _, err := newBuildOrchestrator(cfgWithPlugin(), newTrustPolicy(false), logger); err == nil || !strings.Contains(err.Error(), `"sample"`) {
			t.Fatalf("newBuildOrchestrator error = %v, want a load failure naming the plugin", err)
		}
		if strings.Contains(buf.String(), "Refusing to run") {
			t.Errorf("local source should not be gated, got: %q", buf.String())
		}
	})
}

func TestNewBuildOrchestrator_SkipsLocalPluginsWhenDisabled(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.SetBaseDir(t.TempDir())
	cfg.Plugins = []config.PluginConfig{{Name: "sample", Path: "missing-plugin"}}

	previous := noBuildPlugins
	t.Cleanup(func() { noBuildPlugins = previous })
	noBuildPlugins = true

	var log bytes.Buffer
	orchestrator, err := newBuildOrchestrator(cfg, newTrustPolicy(false), slog.New(slog.NewTextHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if len(orchestrator.PluginManager.Plugins()) != 0 || strings.Contains(log.String(), "missing-plugin") {
		t.Fatalf("disabled plugin still reached the loader: %s", log.String())
	}
}

// validCustomThemeYAML is a minimal theme file accepted by theme.Validate.
const validCustomThemeYAML = `name: mytheme
page_size: A4
font_size: 13
line_height: 1.6
code_theme: monokai
colors:
  text: "#101010"
  background: "#FDFDF5"
  heading: "#204060"
  link: "#3070B0"
`

// TestCustomThemePath tests resolution of the custom-theme sources.
func TestCustomThemePath(t *testing.T) {
	tmpDir := t.TempDir()

	newCfg := func(themeName string) *config.BookConfig {
		cfg := &config.BookConfig{
			Book:     config.BookMeta{Title: "Test Book"},
			Style:    config.StyleConfig{Theme: themeName},
			Chapters: []config.ChapterDef{},
		}
		cfg.SetBaseDir(tmpDir)
		return cfg
	}

	t.Run("explicit .yaml path resolves relative to base dir", func(t *testing.T) {
		got := customThemePath(newCfg("styles/custom.yaml"))
		want := filepath.Join(tmpDir, "styles", "custom.yaml")
		if got != want {
			t.Errorf("customThemePath = %q, want %q", got, want)
		}
	})

	t.Run("explicit .yml path resolves relative to base dir", func(t *testing.T) {
		got := customThemePath(newCfg("custom.yml"))
		want := filepath.Join(tmpDir, "custom.yml")
		if got != want {
			t.Errorf("customThemePath = %q, want %q", got, want)
		}
	})

	t.Run("builtin name without project override yields empty", func(t *testing.T) {
		if got := customThemePath(newCfg("technical")); got != "" {
			t.Errorf("customThemePath = %q, want empty", got)
		}
	})

	t.Run("themes/<name>.yaml override is picked up", func(t *testing.T) {
		themesDir := filepath.Join(tmpDir, "themes")
		if err := os.MkdirAll(themesDir, 0o755); err != nil {
			t.Fatalf("failed to create themes dir: %v", err)
		}
		overridePath := filepath.Join(themesDir, "technical.yaml")
		if err := os.WriteFile(overridePath, []byte(validCustomThemeYAML), 0o644); err != nil {
			t.Fatalf("failed to write theme override: %v", err)
		}
		t.Cleanup(func() { os.RemoveAll(themesDir) })

		if got := customThemePath(newCfg("technical")); got != overridePath {
			t.Errorf("customThemePath = %q, want %q", got, overridePath)
		}

		// The empty (default) theme name resolves to the technical override too.
		if got := customThemePath(newCfg("")); got != overridePath {
			t.Errorf("customThemePath with empty theme = %q, want %q", got, overridePath)
		}
	})
}

// TestNewBuildOrchestrator_CustomThemeExplicitPath tests loading a theme from
// an explicit style.theme YAML file path.
func TestNewBuildOrchestrator_CustomThemeExplicitPath(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "mytheme.yaml"), []byte(validCustomThemeYAML), 0o644); err != nil {
		t.Fatalf("failed to write theme file: %v", err)
	}

	cfg := &config.BookConfig{
		Book:     config.BookMeta{Title: "Test Book"},
		Style:    config.StyleConfig{Theme: "mytheme.yaml"},
		Chapters: []config.ChapterDef{},
	}
	cfg.SetBaseDir(tmpDir)

	orch, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("newBuildOrchestrator failed: %v", err)
	}

	if orch.Theme == nil {
		t.Fatal("Theme should not be nil")
	}
	if orch.Theme.Name != "mytheme" {
		t.Errorf("Theme.Name = %q, want %q", orch.Theme.Name, "mytheme")
	}
	if orch.Theme.Colors.Heading != "#204060" {
		t.Errorf("Theme.Colors.Heading = %q, want %q", orch.Theme.Colors.Heading, "#204060")
	}
	// The custom theme's code theme flows into the parser configuration.
	if orch.Theme.CodeTheme != "monokai" {
		t.Errorf("Theme.CodeTheme = %q, want %q", orch.Theme.CodeTheme, "monokai")
	}
}

// TestNewBuildOrchestrator_ThemesDirOverride tests that themes/<name>.yaml
// next to book.yaml replaces the built-in theme of the same name — the
// customization mechanism advertised by `mdpress themes show`.
func TestNewBuildOrchestrator_ThemesDirOverride(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	tmpDir := t.TempDir()
	themesDir := filepath.Join(tmpDir, "themes")
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		t.Fatalf("failed to create themes dir: %v", err)
	}
	override := strings.Replace(validCustomThemeYAML, "name: mytheme", "name: technical", 1)
	if err := os.WriteFile(filepath.Join(themesDir, "technical.yaml"), []byte(override), 0o644); err != nil {
		t.Fatalf("failed to write theme override: %v", err)
	}

	for _, themeName := range []string{"technical", ""} {
		t.Run("style.theme="+themeName, func(t *testing.T) {
			cfg := &config.BookConfig{
				Book:     config.BookMeta{Title: "Test Book"},
				Style:    config.StyleConfig{Theme: themeName},
				Chapters: []config.ChapterDef{},
			}
			cfg.SetBaseDir(tmpDir)

			orch, err := newBuildOrchestrator(cfg, localTrust(), logger)
			if err != nil {
				t.Fatalf("newBuildOrchestrator failed: %v", err)
			}

			if orch.Theme.Name != "technical" {
				t.Errorf("Theme.Name = %q, want %q", orch.Theme.Name, "technical")
			}
			if orch.Theme.Colors.Heading != "#204060" {
				t.Errorf("Theme.Colors.Heading = %q, want override value %q (built-in was used instead)",
					orch.Theme.Colors.Heading, "#204060")
			}
		})
	}
}

// TestNewBuildOrchestrator_CustomThemeErrors tests that a custom theme which
// is missing or fails validation surfaces a hard error instead of silently
// falling back to a built-in.
func TestNewBuildOrchestrator_CustomThemeErrors(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	newCfg := func(baseDir, themeName string) *config.BookConfig {
		cfg := &config.BookConfig{
			Book:     config.BookMeta{Title: "Test Book"},
			Style:    config.StyleConfig{Theme: themeName},
			Chapters: []config.ChapterDef{},
		}
		cfg.SetBaseDir(baseDir)
		return cfg
	}

	t.Run("explicit path that does not exist", func(t *testing.T) {
		tmpDir := t.TempDir()
		_, err := newBuildOrchestrator(newCfg(tmpDir, "missing.yaml"), localTrust(), logger)
		if err == nil {
			t.Fatal("expected error for missing explicit theme file")
		}
		if !strings.Contains(err.Error(), "custom theme") {
			t.Errorf("error should mention the custom theme, got: %v", err)
		}
	})

	t.Run("explicit path that fails validation", func(t *testing.T) {
		tmpDir := t.TempDir()
		// Omitted fields are inherited from the built-in theme, so the file
		// has to break a rule inheritance cannot repair: a color value that
		// would escape its CSS declaration.
		invalid := "name: broken\npage_size: A4\nfont_size: 11\ncolors:\n  text: \"red; } body {\"\n"
		if err := os.WriteFile(filepath.Join(tmpDir, "broken.yaml"), []byte(invalid), 0o644); err != nil {
			t.Fatalf("failed to write theme file: %v", err)
		}
		_, err := newBuildOrchestrator(newCfg(tmpDir, "broken.yaml"), localTrust(), logger)
		if err == nil {
			t.Fatal("expected validation error for invalid theme file")
		}
		if !strings.Contains(err.Error(), "validation") {
			t.Errorf("error should surface the validation failure, got: %v", err)
		}
	})

	t.Run("themes dir override that fails to parse", func(t *testing.T) {
		tmpDir := t.TempDir()
		themesDir := filepath.Join(tmpDir, "themes")
		if err := os.MkdirAll(themesDir, 0o755); err != nil {
			t.Fatalf("failed to create themes dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(themesDir, "technical.yaml"), []byte("{not: [valid"), 0o644); err != nil {
			t.Fatalf("failed to write theme file: %v", err)
		}
		_, err := newBuildOrchestrator(newCfg(tmpDir, "technical"), localTrust(), logger)
		if err == nil {
			t.Fatal("expected error for unparsable theme override")
		}
		if !strings.Contains(err.Error(), "custom theme") {
			t.Errorf("error should mention the custom theme, got: %v", err)
		}
	})
}

// TestBuildOrchestrator_PluginManagerInitialized tests that plugin manager is initialized
func TestBuildOrchestrator_PluginManagerInitialized(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg := &config.BookConfig{
		Book: config.BookMeta{
			Title: "Test Book",
		},
		Style: config.StyleConfig{
			Theme: "technical",
		},
		Chapters: []config.ChapterDef{},
	}

	orchestrator, err := newBuildOrchestrator(cfg, localTrust(), logger)
	if err != nil {
		t.Fatalf("NewBuildOrchestrator failed: %v", err)
	}

	if orchestrator.PluginManager == nil {
		t.Fatal("PluginManager should not be nil")
	}
}

// TestNewBuildOrchestrator_RemoteRawHTMLGated verifies that a remote source
// renders with raw HTML off — even when its own book.yaml turns it on — unless
// --allow-html is set, while local sources keep their configured behavior.
func TestNewBuildOrchestrator_RemoteRawHTMLGated(t *testing.T) {
	on := true
	newCfg := func() *config.BookConfig {
		return &config.BookConfig{
			Book:     config.BookMeta{Title: "Test Book"},
			Style:    config.StyleConfig{Theme: "technical"},
			Markdown: config.MarkdownConfig{AllowHTML: &on},
		}
	}
	prevAllow := allowRemoteHTML
	defer func() { allowRemoteHTML = prevAllow }()

	render := func(t *testing.T, cfg *config.BookConfig, trust trustPolicy) string {
		t.Helper()
		orch, err := newBuildOrchestrator(cfg, trust, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatalf("newBuildOrchestrator failed: %v", err)
		}
		// Chapters are parsed with the options the orchestrated config implies.
		parser := markdown.NewParser(markdownParserOptions(orch.Config, orch.Theme.CodeTheme)...)
		html, _, err := parser.Parse([]byte("<script>alert(1)</script>\n\ntext\n"))
		if err != nil {
			t.Fatalf("Parse failed: %v", err)
		}
		return html
	}

	cases := []struct {
		name       string
		remote     bool
		allow      bool
		wantScript bool
	}{
		{"remote without opt-in omits raw HTML", true, false, false},
		{"remote with --allow-html renders it", true, true, true},
		{"local source keeps book.yaml setting", false, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			allowRemoteHTML = tc.allow
			cfg := newCfg()
			if got := strings.Contains(render(t, cfg, newTrustPolicy(tc.remote)), "<script>"); got != tc.wantScript {
				t.Errorf("rendered <script> = %v, want %v", got, tc.wantScript)
			}
			if cfg.AllowRawHTML() != tc.wantScript {
				t.Errorf("cfg.AllowRawHTML() = %v, want %v", cfg.AllowRawHTML(), tc.wantScript)
			}
		})
	}
}

// TestNewBuildOrchestratorRefusesRemoteAbsolutePaths pins that a remote
// book.yaml naming a host file (style.custom_css: /etc/passwd) fails the
// build instead of publishing that file, while a local build keeps it.
func TestNewBuildOrchestratorRefusesRemoteAbsolutePaths(t *testing.T) {
	hostFile := filepath.Join(t.TempDir(), "host.css")
	if err := os.WriteFile(hostFile, []byte("body{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.SetBaseDir(t.TempDir())
	cfg.Style.CustomCSS = hostFile
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	if _, err := newBuildOrchestrator(cfg, newTrustPolicy(true), logger); err == nil || !strings.Contains(err.Error(), "style.custom_css") {
		t.Fatalf("remote: newBuildOrchestrator() error = %v, want a custom_css refusal", err)
	}
	if _, err := newBuildOrchestrator(cfg, newTrustPolicy(false), logger); err != nil {
		t.Fatalf("local: newBuildOrchestrator() error = %v", err)
	}
}
