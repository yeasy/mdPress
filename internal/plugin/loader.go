// Package plugin - loader.go loads plugins declared in book.yaml and returns an
// initialized Manager ready for use throughout the build pipeline.
package plugin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

// LoadError reports one declared plugin that could not be loaded.
type LoadError struct {
	// Name is the plugin's name in book.yaml, or "plugins[i]" when the
	// entry has none.
	Name string
	Err  error
}

// Error implements the error interface.
func (e *LoadError) Error() string {
	return fmt.Sprintf("failed to load plugin %q: %v", e.Name, e.Err)
}

// Unwrap supports errors.Is / errors.As unwrapping.
func (e *LoadError) Unwrap() error {
	return e.Err
}

// LoadErrors returns the per-plugin failures joined in an error returned by
// LoadPlugins, in declaration order.
func LoadErrors(err error) []*LoadError {
	var out []*LoadError
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range joined.Unwrap() {
			out = append(out, LoadErrors(e)...)
		}
		return out
	}
	var loadErr *LoadError
	if errors.As(err, &loadErr) {
		out = append(out, loadErr)
	}
	return out
}

// LoadPlugins reads the plugin declarations from cfg.Plugins, creates an
// ExternalPlugin for each entry, registers them with a new Manager, and
// initializes them.  Returns an empty (no-op) Manager when no plugins are
// configured.  Plugins are registered and executed in declaration order.
//
// Each plugin loads on its own: one that fails does not keep the others out.
// The Manager returned is never nil and holds every plugin that loaded; the
// error, when not nil, joins one *LoadError per plugin that did not (see
// LoadErrors). The caller owns the Manager either way.
func LoadPlugins(cfg *config.BookConfig) (*Manager, error) {
	mgr := NewManager()

	if cfg == nil || len(cfg.Plugins) == 0 {
		return mgr, nil
	}

	var errs []error
	for i, pc := range cfg.Plugins {
		p, err := loadPlugin(cfg, pc)
		if err != nil {
			name := pc.Name
			if name == "" {
				name = fmt.Sprintf("plugins[%d]", i)
			}
			errs = append(errs, &LoadError{Name: name, Err: err})
			continue
		}
		mgr.Register(p)
	}
	return mgr, errors.Join(errs...)
}

// loadPlugin loads and initializes one declared plugin.
func loadPlugin(cfg *config.BookConfig, pc config.PluginConfig) (Plugin, error) {
	if pc.Name == "" {
		return nil, errors.New("plugin config is missing the required 'name' field")
	}
	if pc.Path == "" {
		return nil, errors.New("plugin config is missing the required 'path' field")
	}

	resolvedPath, err := ResolvePluginPath(cfg.BaseDir(), pc.Path)
	if err != nil {
		return nil, err
	}

	ep, err := NewExternalPlugin(pc.Name, resolvedPath, pc.Config)
	if err != nil {
		return nil, err
	}

	if err := ep.Init(cfg); err != nil {
		_ = ep.Cleanup()
		return nil, fmt.Errorf("initialisation failed: %w", err)
	}
	return ep, nil
}

// ResolvePluginPath resolves a plugin path from book.yaml against the project
// directory baseDir. Loading a plugin runs it, so the path must be relative and
// must stay inside the project once symlinks are followed: an untrusted project
// must not point at /bin/sh or ../../tool. It fails closed — a base directory
// that cannot be resolved refuses every plugin. build and doctor share it so
// doctor never probes (runs) a program the build would refuse.
func ResolvePluginPath(baseDir, path string) (string, error) {
	if filepath.IsAbs(path) || filepath.VolumeName(path) != "" || (path != "" && os.IsPathSeparator(path[0])) {
		return "", errors.New("absolute paths are not allowed; use a path relative to the project directory")
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", fmt.Errorf("cannot resolve project directory: %w", err)
	}
	if absBase, err = filepath.EvalSymlinks(absBase); err != nil {
		return "", fmt.Errorf("cannot resolve project directory: %w", err)
	}
	// SafeJoin follows symlinks on the plugin (or its nearest existing
	// ancestor), so a link inside the project that leads to /bin/sh is judged
	// by where it leads.
	if _, err := utils.SafeJoin(absBase, path); err != nil {
		return "", fmt.Errorf("path resolves outside project directory: %s", path)
	}
	return filepath.Join(baseDir, path), nil
}

// MustLoadPlugins is like LoadPlugins but never fails the build.  Each
// plugin that cannot be loaded is reported to warnFn (if non-nil) and left
// out; the others are kept.
func MustLoadPlugins(cfg *config.BookConfig, warnFn func(msg string)) *Manager {
	mgr, err := LoadPlugins(cfg)
	if err != nil && warnFn != nil {
		for _, loadErr := range LoadErrors(err) {
			warnFn(fmt.Sprintf("plugin loading failed (continuing without this plugin): %v", loadErr))
		}
	}
	return mgr
}
