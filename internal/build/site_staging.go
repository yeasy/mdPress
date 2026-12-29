package build

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"time"

	"github.com/yeasy/mdpress/internal/output"
)

// SiteStaging is the scratch area one site build stages into, created next to
// the target directory. Site holds the freshly generated pages that the swap
// renames into place; Root also ends up holding the previous site while the
// swap runs.
//
// Both live under a single mdpress-owned Root on purpose. The swap used to
// park the previous site at "<outputDir>.old", a sibling name that belongs to
// the user — it is exactly what people call a hand-made backup of the last
// release — and mdpress RemoveAll'd it before every swap, so
// `build --format site -o ~/Sites/book` destroyed ~/Sites/book.old and still
// reported success. Everything the swap deletes it now created itself.
type SiteStaging struct {
	Root     string
	Site     string
	moves    []siteMove
	preserve bool
}

type siteMove struct {
	from, to string
	info     fs.FileInfo
}

// NewSiteStaging creates the staging area for one site build. pattern names
// Root and must stay in sync with the serve file watcher's ignore rules, which
// match on the directory name.
//
// os.MkdirTemp always creates 0700 directories. That is right for Root, which
// is pure scratch, but wrong for Site: after the rename Site *is* the site
// root, and a 0700 site root is unreadable to the web server user
// (nginx/httpd → 403) and is preserved by rsync -a, docker COPY and CI
// artifact upload. Everything generated inside it is already world-readable,
// so make the root match.
func NewSiteStaging(parent, pattern string) (*SiteStaging, error) {
	root, err := os.MkdirTemp(parent, pattern)
	if err != nil {
		return nil, err
	}
	site := filepath.Join(root, "site")
	if err := os.Mkdir(site, 0o755); err != nil { //nolint:gosec // G301: a published site root must be world-readable
		if rmErr := os.RemoveAll(root); rmErr != nil {
			return nil, fmt.Errorf("create staging site dir: %w (cleanup also failed: %v)", err, rmErr)
		}
		return nil, fmt.Errorf("create staging site dir: %w", err)
	}
	// Mkdir applies the process umask, which on many CI images is 0022 but on
	// developer machines can be 0077.
	if err := os.Chmod(site, 0o755); err != nil { //nolint:gosec // G302: a published site root must be world-readable
		if rmErr := os.RemoveAll(root); rmErr != nil {
			return nil, fmt.Errorf("chmod staging site dir: %w (cleanup also failed: %v)", err, rmErr)
		}
		return nil, fmt.Errorf("chmod staging site dir: %w", err)
	}
	return &SiteStaging{Root: root, Site: site}, nil
}

// Discard never deletes a backup the filesystem would not let us restore.
func (s *SiteStaging) Discard(logger *slog.Logger) {
	if s.preserve {
		return
	}
	if err := os.RemoveAll(s.Root); err != nil {
		logger.Debug("failed to remove site staging directory", slog.String("dir", s.Root), slog.Any("error", err))
	}
}

// swapSiteDir replaces outputDir with the freshly staged site: the
// previous output is parked inside the staging area, the fresh build is
// renamed in, and the staging area is removed. On failure the previous output
// is restored and an error is returned.
func swapSiteDir(staging *SiteStaging, outputDir string, keepOthers bool, logger *slog.Logger) error {
	defer staging.Discard(logger)
	if keepOthers {
		return staging.Overlay(outputDir)
	}
	return staging.Install(outputDir)
}

// Overlay replaces each entry the site writes and leaves the rest alone.
// Each language can have its own downloads beside its pages. Merge down to
// those roots, replacing generated subtrees such as assets/ as a unit.
func (staging *SiteStaging) Overlay(outputDir string) error {
	exports, err := siteExports(outputDir)
	if err != nil {
		return err
	}
	merge := make(map[string]bool)
	for _, name := range exports {
		if _, err := os.Lstat(filepath.Join(staging.Site, name)); err == nil {
			if !output.IsSiteCopy(nil, filepath.Join(outputDir, name), name, staging.Site) {
				return fmt.Errorf("site would overwrite %s; choose a separate --output directory", filepath.Join(outputDir, name))
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
			merge[filepath.Join(staging.Site, dir)] = true
		}
	}
	if err := staging.overlaySite(staging.Site, outputDir, filepath.Join(staging.Root, "prev"), merge); err != nil {
		return staging.rollback(err)
	}
	return nil
}

func (staging *SiteStaging) overlaySite(site, outputDir, prevDir string, merge map[string]bool) error {
	if _, err := os.Lstat(filepath.Join(site, "404.html")); err == nil {
		if err := output.KeepSiteCopies(outputDir, site); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(site)
	if err != nil {
		return fmt.Errorf("read staged site: %w", err)
	}
	if err := os.Mkdir(prevDir, 0o700); err != nil {
		return fmt.Errorf("overlay site directory: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		src, dst, old := filepath.Join(site, name), filepath.Join(outputDir, name), filepath.Join(prevDir, name)
		if merge[src] && entry.IsDir() {
			if info, err := os.Lstat(dst); err == nil && info.IsDir() {
				if err := staging.overlaySite(src, dst, old, merge); err != nil {
					return err
				}
				continue
			}
		}
		if err := staging.replace(src, dst, old); err != nil {
			return fmt.Errorf("overlay site directory: %w", err)
		}
	}
	return nil
}

// Install leaves cleanup to the caller so preview requests only wait for renames.
func (s *SiteStaging) Install(outputDir string) error {
	if err := s.replace(s.Site, outputDir, filepath.Join(s.Root, "prev")); err != nil {
		return s.rollback(fmt.Errorf("swap site directory: %w", err))
	}
	return nil
}

// Record each successful move, including earlier siblings in a shared site.
// A failure half way through an overlay must undo the whole operation.
func (s *SiteStaging) replace(src, dst, backup string) error {
	if err := s.move(dst, backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.move(src, dst)
}

func (s *SiteStaging) move(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	// Windows reads a file's identity from its path when it is first compared,
	// which is too late for undo once the file has moved.
	os.SameFile(info, info)
	if err := rename(from, to); err != nil {
		return err
	}
	s.moves = append(s.moves, siteMove{from, to, info})
	return nil
}

// rename waits up to 2.5 seconds for a busy path on Windows, which refuses to
// move a directory while a file in it is open: a page the preview is still
// sending, or one a virus scanner is reading.
func rename(from, to string) error {
	const sharingViolation = syscall.Errno(32)
	for wait := 10 * time.Millisecond; ; wait *= 2 {
		err := os.Rename(from, to)
		busy := errors.Is(err, fs.ErrPermission) || errors.Is(err, sharingViolation)
		if err == nil || runtime.GOOS != "windows" || !busy || wait > 2*time.Second {
			return err
		}
		time.Sleep(wait)
	}
}

func (m siteMove) undo() error {
	// A concurrent save may occupy the previous path or replace the
	// just-published file. Neither belongs to this rollback.
	if _, err := os.Lstat(m.from); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	current, err := os.Lstat(m.to)
	if err != nil {
		return err
	}
	if !os.SameFile(m.info, current) || m.info.Size() != current.Size() || !m.info.ModTime().Equal(current.ModTime()) {
		return errors.New("file changed after publication")
	}
	return rename(m.to, m.from)
}

func (s *SiteStaging) rollback(cause error) error {
	for _, move := range slices.Backward(s.moves) {
		err := move.undo()
		if err != nil {
			s.preserve = true
			cause = errors.Join(cause, fmt.Errorf("restore %s from %s: %w", move.from, move.to, err))
		}
	}
	if s.preserve {
		return fmt.Errorf("%w; automatic recovery incomplete, retained site files in %s", cause, s.Root)
	}
	return cause
}
