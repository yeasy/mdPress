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

// LoadPlugins reads the plugin declarations from cfg.Plugins, creates an
// ExternalPlugin for each entry, registers them with a new Manager, and
// initializes the whole set.  Returns an empty (no-op) Manager when no plugins
// are configured.  Plugins are registered and executed in declaration order.
func LoadPlugins(cfg *config.BookConfig) (*Manager, error) {
	mgr := NewManager()

	if cfg == nil || len(cfg.Plugins) == 0 {
		return mgr, nil
	}

	for _, pc := range cfg.Plugins {
		if pc.Name == "" {
			return nil, errors.New("plugin config is missing the required 'name' field")
		}
		if pc.Path == "" {
			return nil, fmt.Errorf("plugin %q is missing the required 'path' field", pc.Name)
		}

		resolvedPath, err := ResolvePluginPath(cfg.BaseDir(), pc.Path)
		if err != nil {
			return nil, fmt.Errorf("plugin %q: %w", pc.Name, err)
		}

		ep, err := NewExternalPlugin(pc.Name, resolvedPath, pc.Config)
		if err != nil {
			return nil, fmt.Errorf("failed to load plugin %q: %w", pc.Name, err)
		}

		mgr.Register(ep)
	}

	if err := mgr.InitAll(cfg); err != nil {
		return nil, fmt.Errorf("plugin initialisation failed: %w", err)
	}

	return mgr, nil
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

// MustLoadPlugins is like LoadPlugins but never fails the build.  Any loading
// error is passed to warnFn (if non-nil) and an empty Manager is returned.
func MustLoadPlugins(cfg *config.BookConfig, warnFn func(msg string)) *Manager {
	mgr, err := LoadPlugins(cfg)
	if err != nil {
		if warnFn != nil {
			warnFn(fmt.Sprintf("plugin loading failed (continuing without plugins): %v", err))
		}
		return NewManager()
	}
	return mgr
}
