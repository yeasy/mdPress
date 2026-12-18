// project.go resolves what `build` and `serve` were pointed at — a source
// argument, --subdir, --branch, --config and --summary — into a loaded book
// configuration. Both commands go through it, so a flag cannot mean one thing
// to the build and another to the preview.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/source"
	"github.com/yeasy/mdpress/pkg/utils"
)

// projectRequest is what the user asked for on the command line.
type projectRequest struct {
	// Source is the positional source argument: a local path or a GitHub
	// URL. Empty means the current directory.
	Source string
	// Branch selects a Git branch; it only applies to Git sources.
	Branch string
	// SubDir names the book's directory inside the source.
	SubDir string
	// Summary overrides the chapter list with a SUMMARY.md file.
	Summary string
	// LocalOnly rejects remote sources before preparing a checkout.
	LocalOnly bool
	// Config is the --config flag.
	Config configFile
	// Trust holds the flags the project's trust policy is computed from.
	Trust trustFlags
}

// configFile is the --config flag: the path it names, and whether the user
// gave it at all (its default value is defaultConfigName).
type configFile struct {
	Path     string
	Explicit bool
}

// defaultConfigName is the config file mdpress looks for when --config is not
// given. It is also the flag's default value.
const defaultConfigName = "book.yaml"

// resolve decides which config file a command should load.
//
// An explicit --config always wins, including when a source directory or URL
// was also given: previously the source path silently replaced it with
// <source>/book.yaml, so `mdpress build --config release.yaml ./docs` built
// the wrong book and still exited 0. A relative --config is resolved against
// the current directory first (what the user typed), then against the source
// directory.
//
// Returns the path to load, and whether the caller may fall back to
// zero-config discovery when that path does not exist. Falling back is only
// allowed for the implicit default — an explicit --config that does not
// resolve is an error, not a hint to guess.
func (c configFile) resolve(workDir string) (path string, allowDiscovery bool) {
	if !c.Explicit {
		if workDir == "" {
			return c.Path, true
		}
		return filepath.Join(workDir, defaultConfigName), true
	}

	if filepath.IsAbs(c.Path) || utils.FileExists(c.Path) {
		return c.Path, false
	}
	if workDir != "" {
		if candidate := filepath.Join(workDir, c.Path); utils.FileExists(candidate) {
			return candidate, false
		}
	}
	// Report the path the user typed, so the error names something they recognize.
	return c.Path, false
}

// errExplicitConfigMissing builds the error for an explicit --config that does
// not exist. Silently discovering a different project instead would let a
// mistyped path produce a successful build of the wrong book.
func errExplicitConfigMissing(path string) error {
	return fmt.Errorf("config file not found: %s (--config was given explicitly; "+
		"remove it to auto-discover, or correct the path)", path)
}

// errBranchWithoutSource rejects --branch for a local build: it only means
// something for a cloned source, and accepting it silently made a mistyped
// invocation look like it had built the requested branch.
var errBranchWithoutSource = errors.New("--branch applies to Git sources only; no source URL was given")

// project is a resolved book source.
type project struct {
	// Dir is the absolute directory the book lives in.
	Dir string
	// Remote reports whether Dir is a temporary clone of a remote repository.
	Remote bool
	// Trust is what the book may run or render, computed once from the
	// source and the command's flags.
	Trust trustPolicy
	// named reports whether Dir was named explicitly (a source argument or
	// --subdir) rather than defaulting to the current directory. A relative
	// --config is resolved against a named directory.
	named   bool
	config  configFile
	cleanup func() error
}

// openProject resolves req to a directory on disk, cloning a remote source
// when needed. Callers must Close the project when done with it.
//
// It also computes the project's trust policy, which everything that runs or
// renders the book's own code is given.
func openProject(req projectRequest, logger *slog.Logger) (*project, error) {
	opts := source.Options{Branch: req.Branch, SubDir: req.SubDir}

	var src source.Source
	if req.Source == "" {
		if req.Branch != "" {
			return nil, errBranchWithoutSource
		}
		// The current directory, with --subdir validated exactly as it is
		// for a source argument: it must exist and stay inside the source.
		src = source.NewLocalSource(".", opts)
	} else {
		detected, err := source.Detect(req.Source, opts)
		if err != nil {
			return nil, fmt.Errorf("failed to parse input source: %w", err)
		}
		src = detected
		logger.Info("preparing build source", slog.String("type", src.Type()), slog.String("source", req.Source))
	}

	if req.LocalOnly && src.Type() != "local" {
		return nil, errors.New("this operation requires a local book directory")
	}

	dir, err := src.Prepare()
	if err != nil {
		return nil, fmt.Errorf("failed to prepare source directory: %w", err)
	}
	if req.Source != "" {
		logger.Info("source directory is ready", slog.String("dir", dir))
	}

	p := &project{
		Dir:     dir,
		Remote:  src.Type() != "local",
		named:   req.Source != "" || req.SubDir != "",
		config:  req.Config,
		cleanup: src.Cleanup,
	}
	p.Trust = newTrustPolicy(p.Remote, req.Trust)
	return p, nil
}

// Close releases the project's temporary clone, if any.
func (p *project) Close(logger *slog.Logger) {
	if p == nil || p.cleanup == nil {
		return
	}
	if err := p.cleanup(); err != nil {
		logger.Debug("Failed to clean up source", slog.Any("error", err))
	}
}

// configLocation resolves the same YAML path for loading and validating.
func (p *project) configLocation() (string, bool) {
	if p.named {
		return p.config.resolve(p.Dir)
	}
	return p.config.resolve("")
}

// loadConfig loads the book configuration: an explicit --config first, then
// the project directory's book.yaml, then zero-config discovery of the
// project directory. A --summary file replaces the chapter list.
func (p *project) loadConfig(ctx context.Context, req projectRequest, logger *slog.Logger) (*config.BookConfig, error) {
	configPath, allowDiscovery := p.configLocation()
	if !allowDiscovery && !utils.FileExists(configPath) {
		return nil, errExplicitConfigMissing(configPath)
	}

	var cfg *config.BookConfig
	if utils.FileExists(configPath) {
		loaded, err := config.Load(configPath)
		if err != nil {
			return nil, fmt.Errorf("failed to load config: %w", err)
		}
		logger.Info("loaded configuration from file", slog.String("config", configPath))
		cfg = loaded
	} else {
		// Zero-config mode: discovery starts at the directory the command was
		// pointed at — the current directory by default, the --subdir or the
		// source argument when one was given.
		logger.Info("zero-config mode: auto-discovering Markdown files", slog.String("dir", p.Dir))
		discovered, err := config.Discover(ctx, p.Dir)
		if err != nil {
			return nil, fmt.Errorf("auto-discovery failed: %w (try running 'mdpress init' to create a config)", err)
		}
		cfg = discovered
	}

	if req.Summary != "" {
		summaryPath, err := filepath.Abs(req.Summary)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve summary path: %w", err)
		}
		chapters, err := config.ParseSummary(summaryPath)
		if err != nil {
			return nil, fmt.Errorf("failed to parse SUMMARY.md: %w", err)
		}
		cfg.Chapters = chapters
		cfg.SummaryFile = summaryPath
		cfg.OutlineFile = summaryPath
		logger.Info("loaded chapters from SUMMARY.md", slog.String("path", summaryPath), slog.Int("chapters", len(chapters)))
	}
	return cfg, nil
}
