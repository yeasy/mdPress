// Package assets resolves the local files a book's chapters reference, such
// as images, under the rule every output format shares: a reference is
// relative to the chapter that wrote it, or else to the book's own directory,
// and may not leave the book's root, not even through a symbolic link.
//
// The chapter pipeline reports each reference it cannot resolve, once, with
// the chapter it is in. The formats resolve the same references again when
// they publish the files, through Resolve, and stay quiet about the failures
// the pipeline has already reported.
package assets

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Reasons Resolve gives for a reference it cannot resolve. Each reads as the
// end of a sentence such as "image reference could not be resolved: ...".
var (
	// ErrRooted is an absolute or site-root path ("/images/x.png",
	// "C:\x.png"): it names no file relative to the chapter.
	ErrRooted = errors.New("absolute and site-root paths are not resolved; use a path relative to the chapter")
	// ErrOutsideRoot is a path that leaves the book's root, as written or
	// through a symbolic link.
	ErrOutsideRoot = errors.New("path resolves outside the book directory")
	// ErrNotFound is a path inside the root where nothing exists.
	ErrNotFound = errors.New("file not found")
)

// Resolve returns the file that src, a reference written in a chapter whose
// directory is chapterDir, names. A relative chapterDir is taken relative to
// root. root bounds what a chapter may read: the file must lie inside it both
// as spelled and with symbolic links followed. An empty root is chapterDir.
//
// bookDir, the directory of the book, is where a reference is looked up when
// nothing exists beside the chapter: Docsify books, among others, write every
// image path from there. Empty means there is no second place to look.
//
// src is a file path, already percent-decoded (see Decode). The result keeps
// the spelling of the directory joined with src, so a caller can derive a
// relative URL from it; it exists, but may be a directory.
func Resolve(root, bookDir, chapterDir, src string) (string, error) {
	path, err := resolveIn(root, chapterDir, src)
	if bookDir == "" || !errors.Is(err, ErrNotFound) {
		return path, err
	}
	if root == "" {
		root = chapterDir
	}
	if path, bookErr := resolveIn(root, bookDir, src); bookErr == nil {
		return path, nil
	}
	return "", err
}

// resolveIn resolves src against one directory; see Resolve.
func resolveIn(root, chapterDir, src string) (string, error) {
	if IsRooted(src) {
		return "", ErrRooted
	}
	if root == "" {
		root = chapterDir
	}
	if !filepath.IsAbs(chapterDir) {
		chapterDir = filepath.Join(root, chapterDir)
	}
	path := filepath.Clean(filepath.Join(chapterDir, filepath.FromSlash(src)))
	if !Within(root, path) {
		return "", ErrOutsideRoot
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return path, nil
}

// Within reports whether path lies inside root, or is root, both as spelled
// and with symbolic links followed. A path that does not exist is judged by
// its nearest existing ancestor, so a missing file below a linked directory
// that leaves the root is outside too.
func Within(root, path string) bool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if !inside(absRoot, absPath) {
		return false
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		// Nothing to follow: the root itself does not exist, and the
		// spelled path was already checked.
		return true
	}
	return inside(realRoot, evalExisting(absPath))
}

// inside reports whether path is root or below it, lexically.
func inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// evalExisting follows the symbolic links of path, or of its nearest
// existing ancestor when path does not exist, keeping the missing tail.
func evalExisting(path string) string {
	var tail []string
	for dir := path; ; {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(append([]string{real}, tail...)...)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return path
		}
		tail = append([]string{filepath.Base(dir)}, tail...)
		dir = parent
	}
}

// IsRooted reports whether src names a location that must not be resolved
// against the chapter directory: a Unix absolute path, a site-root reference
// the deployment supplies itself, or a Windows drive-letter or UNC path.
//
// filepath.IsAbs on its own is not enough because it is platform-dependent:
// on Windows "/assets/logo.png" is not absolute, so the same book emitted
// different HTML depending on who built it.
func IsRooted(src string) bool {
	if src == "" {
		return false
	}
	if filepath.IsAbs(src) || src[0] == '/' || src[0] == '\\' {
		return true
	}
	// Windows drive-relative ("C:logo.png") and drive-absolute ("C:\logo.png").
	return len(src) >= 2 && src[1] == ':' &&
		((src[0] >= 'a' && src[0] <= 'z') || (src[0] >= 'A' && src[0] <= 'Z'))
}

// Decode undoes the percent-encoding Markdown renderers apply to link and
// image destinations, so "pic%20two.png" names the file "pic two.png". A
// stray "%" that is not a valid escape leaves src as written.
func Decode(src string) string {
	if decoded, err := url.PathUnescape(src); err == nil {
		return decoded
	}
	return src
}

// Unresolved reports whether err is one of the reasons Resolve gives for a
// reference it cannot resolve, which the chapter pipeline reports itself.
func Unresolved(err error) bool {
	return errors.Is(err, ErrRooted) || errors.Is(err, ErrOutsideRoot) || errors.Is(err, ErrNotFound)
}
