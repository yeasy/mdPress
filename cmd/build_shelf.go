package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/library"
	"github.com/yeasy/mdpress/internal/source"
)

// shelfToBuild returns the books to build one by one when opts name a folder
// of books, and nothing when they name a single book.
func shelfToBuild(opts build.Options, as string, logger *slog.Logger) (dir string, books []library.Entry, err error) {
	if err := checkAs(as); err != nil {
		return "", nil, err
	}
	// These choose something in one book, or ask about one.
	d := opts.Run.Delivery
	single := opts.Config.Explicit || opts.File != "" || len(d.Chapters) > 0 || d.Language != "" || d.JSON || d.Digest != "" ||
		opts.Run.ReadingPreview || opts.Run.ReadingFile != "" || opts.Trust.DesktopSafe
	if ext := strings.ToLower(filepath.Ext(opts.Source)); as == asBook || as != asLibrary && (single || ext == ".md" || ext == ".markdown") {
		return "", nil, nil
	}
	if single {
		return "", nil, errors.New("--as library builds whole books with their own settings; leave out the options that choose something in one book")
	}
	// A repository is cloned by its own build, once.
	if opts.Source != "" {
		if src, err := source.Detect(opts.Source, source.Options{Branch: opts.Branch, SubDir: opts.SubDir}); err != nil || src.Type() != "local" {
			if as == asLibrary && err == nil {
				err = errors.New("--as library needs a local folder; clone the repository first")
			}
			if as != asLibrary {
				err = nil // The build reports it.
			}
			return "", nil, err
		}
	}
	req := build.ProjectRequest{Source: opts.Source, Branch: opts.Branch, SubDir: opts.SubDir, Config: opts.Config, Summary: opts.Summary, Trust: opts.Trust}
	proj, err := build.OpenProject(req, logger)
	if err != nil {
		if as != asLibrary {
			err = nil // As above.
		}
		return "", nil, err
	}
	defer proj.Close(logger)
	shelf, err := opensAsLibrary(proj, as, req)
	if err != nil || !shelf {
		return "", nil, err
	}
	if opts.Output != "" {
		return "", nil, fmt.Errorf("%s is a library: each of its books is built in its own folder, so --output cannot be used; name one book, or add --as book to merge them into one", proj.Dir)
	}
	books = library.Detect(proj.Dir).Books
	if as != asLibrary && !quiet {
		fmt.Printf("  %d books found below this folder. Each is built in its own folder; add --as book to merge them into one.\n", len(books))
	}
	return proj.Dir, books, nil
}

// buildShelf builds every book in its own folder, as if each were named alone.
// A book that fails does not keep the others from being built.
func buildShelf(ctx context.Context, dir string, books []library.Entry, opts build.Options, logger *slog.Logger) error {
	var failed []string
	for i, book := range books {
		if !quiet {
			fmt.Printf("\n[%d/%d] %s\n", i+1, len(books), book.ID)
		}
		opts.Source, opts.SubDir = filepath.Join(dir, filepath.FromSlash(book.ID)), ""
		if err := build.Build(ctx, opts, logger); err != nil {
			if ctx.Err() != nil {
				return err
			}
			failed = append(failed, fmt.Sprintf("%s: %v", book.ID, err))
			if !quiet {
				fmt.Printf("  ✗ %v\n", err)
			}
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d of %d books failed:\n  %s", len(failed), len(books), strings.Join(failed, "\n  "))
	}
	if !quiet {
		done := "built"
		if opts.Run.PlanOnly {
			done = "planned"
		}
		fmt.Printf("\n  ✓ %d books %s in %s\n", len(books), done, dir)
	}
	return nil
}
