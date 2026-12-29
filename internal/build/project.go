// project.go resolves what `build` and `serve` were pointed at — a source
// argument, --subdir, --branch, --config and --summary — into a loaded book
// configuration. Both commands go through it, so a flag cannot mean one thing
// to the build and another to the preview.
package build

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

// ProjectRequest is what the user asked for on the command line.
type ProjectRequest struct {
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
	Config ConfigFile
	// Trust holds the flags the project's trust policy is computed from.
	Trust TrustFlags
}

// ConfigFile is the --config flag: the path it names, and whether the user
// gave it at all (its default value is DefaultConfigName).
type ConfigFile struct {
	Path     string
	Explicit bool
}

// DefaultConfigName is the config file mdpress looks for when --config is not
// given. It is also the flag's default value.
const DefaultConfigName = "book.yaml"

// Resolve decides which config file a command should load.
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
// Resolve is an error, not a hint to guess.
func (c ConfigFile) Resolve(workDir string) (path string, allowDiscovery bool) {
	if !c.Explicit {
		if workDir == "" {
			if c.Path == "" {
				return DefaultConfigName, true
			}
			return c.Path, true
		}
		return filepath.Join(workDir, DefaultConfigName), true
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

// MissingConfigError builds the error for an explicit --config that does
// not exist. Silently discovering a different project instead would let a
// mistyped path produce a successful build of the wrong book.
func MissingConfigError(path string) error {
	return fmt.Errorf("config file not found: %s (--config was given explicitly; "+
		"remove it to auto-discover, or correct the path)", path)
}

// errBranchWithoutSource rejects --branch for a local build: it only means
// something for a cloned source, and accepting it silently made a mistyped
// invocation look like it had built the requested branch.
var errBranchWithoutSource = errors.New("--branch applies to Git sources only; no source URL was given")

// Project is a resolved book source.
type Project struct {
	// Dir is the absolute directory the book lives in.
	Dir string
	// Remote reports whether Dir is a temporary clone of a remote repository.
	Remote bool
	// Trust is what the book may run or render, computed once from the
	// source and the command's flags.
	Trust TrustPolicy
	// named reports whether Dir was named explicitly (a source argument or
	// --subdir) rather than defaulting to the current directory. A relative
	// --config is resolved against a named directory.
	named   bool
	config  ConfigFile
	cleanup func() error
}

// OpenProject resolves req to a directory on disk, cloning a remote source
// when needed. Callers must Close the project when done with it.
//
// It also computes the project's trust policy, which everything that runs or
// renders the book's own code is given.
func OpenProject(req ProjectRequest, logger *slog.Logger) (*Project, error) {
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

	p := &Project{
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
func (p *Project) Close(logger *slog.Logger) {
	if p == nil || p.cleanup == nil {
		return
	}
	if err := p.cleanup(); err != nil {
		logger.Debug("Failed to clean up source", slog.Any("error", err))
	}
}

// ConfigLocation resolves the same YAML path for loading and validating.
func (p *Project) ConfigLocation() (string, bool) {
	if p.named {
		return p.config.Resolve(p.Dir)
	}
	return p.config.Resolve("")
}

// LoadConfig loads the book configuration: an explicit --config first, then
// the project directory's book.yaml, then zero-config discovery of the
// project directory. A --summary file replaces the chapter list.
func (p *Project) LoadConfig(ctx context.Context, req ProjectRequest, logger *slog.Logger) (*config.BookConfig, error) {
	configPath, allowDiscovery := p.ConfigLocation()
	if !allowDiscovery && !utils.FileExists(configPath) {
		return nil, MissingConfigError(configPath)
	}

	var summaryPath string
	if req.Summary != "" {
		absolute, err := filepath.Abs(req.Summary)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve summary path: %w", err)
		}
		summaryPath = absolute
	}
	var cfg *config.BookConfig
	if utils.FileExists(configPath) {
		loaded, err := config.LoadProject(ctx, configPath, summaryPath)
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
		discovered, err := config.DiscoverProject(ctx, p.Dir, summaryPath)
		if err != nil {
			return nil, err
		}
		cfg = discovered
	}
	if summaryPath != "" || AlternateOutline(cfg, configPath) {
		// An explicit outline is the entire selection, including in serve.
		// Expanding LANGS.md would re-discover every edition and lose it.
		cfg.LangsFile = ""
		cfg.ExcludedChapters = []string{}
	}
	if summaryPath != "" {
		logger.Info("loaded chapters from summary", slog.String("path", summaryPath), slog.Int("chapters", len(cfg.Chapters)))
	}
	return cfg, nil
}

// AlternateOutline reports a separate configuration which explicitly
// selects chapters. The standard book.yaml still describes the project.
func AlternateOutline(cfg *config.BookConfig, path string) bool {
	return path != "" && filepath.Base(path) != DefaultConfigName && cfg.IsSet("chapters") && cfg.SummaryFile == "" && (len(cfg.Chapters) > 0 || len(cfg.MissingChapters) > 0)
}
