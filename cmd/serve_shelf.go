package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/library"
	"github.com/yeasy/mdpress/internal/server"
	"github.com/yeasy/mdpress/pkg/utils"
)

// What --as accepts. An empty value is asAuto.
const (
	asAuto    = "auto"
	asBook    = "book"
	asLibrary = "library"
)

func registerAsFlag(cmd *cobra.Command, usage string) {
	cmd.Flags().StringVar(&openFolderAs, "as", asAuto, usage)
	registerFixedFlagCompletion(cmd, "as", []string{asAuto, asBook, asLibrary})
}

func checkAs(as string) error {
	switch as {
	case "", asAuto, asBook, asLibrary:
		return nil
	}
	return fmt.Errorf("--as must be auto, book or library, not %q", as)
}

// opensAsLibrary decides whether the folder of a project is a shelf. A book
// named by its settings or its outline is one book, whatever lies below it.
func opensAsLibrary(proj *build.Project, as string, req build.ProjectRequest) (bool, error) {
	if err := checkAs(as); err != nil {
		return false, err
	}
	named := req.Config.Explicit || req.Summary != ""
	if as != asLibrary {
		if as == asBook || named || proj.Remote {
			return false, nil
		}
		found := library.Detect(proj.Dir)
		if found.Kind == library.Folder && len(found.Books) > 1 {
			fmt.Printf("  %d books found below this folder. Add --as library to open them side by side.\n", len(found.Books))
		}
		return found.Kind == library.Shelf, nil
	}
	switch {
	case named:
		return false, errors.New("--as library takes each book's own settings; leave out --config and --summary")
	case proj.Remote:
		return false, errors.New("--as library needs a local folder; clone the repository first")
	case library.IsBook(proj.Dir):
		return false, fmt.Errorf("%s is a book itself; name the folder that holds it", proj.Dir)
	case len(library.Detect(proj.Dir).Books) == 0:
		return false, fmt.Errorf("no books found in %s: a book is a folder with book.yaml, SUMMARY.md or the like", proj.Dir)
	}
	return true, nil
}

// serveShelf serves the books below dir on one port. Each is built when it is
// first opened. Its site goes to a folder of the cache, not into the book, so
// that looking through a library changes nothing in it.
func serveShelf(ctx context.Context, dir string, opts serveOptions, logger *slog.Logger) error {
	sites := opts.OutputDir
	if sites == "" {
		made, err := newShelfSites(ctx, logger)
		if err != nil {
			return err
		}
		defer os.RemoveAll(made) //nolint:errcheck // Swept by a later run.
		sites = made
	}

	shelf := server.NewShelf(opts.Host, opts.Port, dir, logger)
	front := shelf.Front()
	front.AutoOpen, front.AllowedHosts = opts.AutoOpen, opts.AllowedHosts
	shelf.Open = func(ctx context.Context, id, dir string) (*server.OpenedBook, error) {
		return openShelfBook(ctx, dir, filepath.Join(sites, filepath.FromSlash(id)), opts, logger)
	}
	warnExposed(opts.Host, logger)
	ln, err := listenForPreview(front, opts)
	if err != nil {
		return err
	}
	return shelf.StartWithListener(ctx, ln)
}

func openShelfBook(ctx context.Context, dir, outputDir string, opts serveOptions, logger *slog.Logger) (opened *server.OpenedBook, err error) {
	req := build.ProjectRequest{Source: dir, LocalOnly: true, Trust: commandTrustFlags(), Config: commandConfigFile()}
	proj, err := build.OpenProject(req, logger)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(outputDir), 0o755); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}
	// Part of a site would be in the way of the next attempt.
	if _, err := os.Lstat(outputDir); errors.Is(err, os.ErrNotExist) {
		defer func() {
			if opened == nil {
				_ = os.RemoveAll(outputDir)
			}
		}()
	}
	opts.OutputDir = outputDir
	book, err := newBookPreview(ctx, proj, req, opts, logger)
	if err != nil {
		return nil, err
	}
	// The pages of some multilingual books can only be edited one language at
	// a time. On a shelf they are there to read.
	if book.srv.Editor != nil && build.NeedsLanguageFolder(book.cfg) {
		book.srv.Editor, book.opts.Edit = nil, false
	}
	if err := book.Build(ctx); err != nil {
		book.Close()
		return nil, err
	}
	book.Finish(ctx)
	return &server.OpenedBook{Server: book.srv, Close: func() {
		book.Close()
		proj.Close(logger)
	}}, nil
}

const (
	shelfSitesPattern = "open-*"
	// A running shelf marks its folder once an hour, so one left alone for a
	// day belongs to a process that was killed.
	shelfSitesMark = time.Hour
	shelfSitesLeft = 24 * time.Hour
)

// newShelfSites makes the folder for the sites of this run, and removes those
// of runs that could not.
func newShelfSites(ctx context.Context, logger *slog.Logger) (string, error) {
	parent := os.TempDir()
	if !utils.CacheDisabled() {
		parent = filepath.Join(utils.CacheRootDir(), "shelf-sites")
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return "", fmt.Errorf("create a folder for the sites: %w", err)
		}
		left, _ := filepath.Glob(filepath.Join(parent, shelfSitesPattern))
		for _, dir := range left {
			if info, err := os.Lstat(dir); err == nil && info.IsDir() && time.Since(info.ModTime()) > shelfSitesLeft {
				if err := os.RemoveAll(dir); err != nil {
					logger.Debug("Failed to remove the sites of an earlier run", slog.Any("error", err))
				}
			}
		}
	}
	dir, err := os.MkdirTemp(parent, shelfSitesPattern)
	if err != nil {
		return "", fmt.Errorf("create a folder for the sites: %w", err)
	}
	go func() {
		tick := time.NewTicker(shelfSitesMark)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				now := time.Now()
				_ = os.Chtimes(dir, now, now)
			case <-ctx.Done():
				return
			}
		}
	}()
	return dir, nil
}
