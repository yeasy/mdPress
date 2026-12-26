package utils

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// FileExists reports whether a file or directory exists.
func FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// WriteFileAtomic writes data to path via a temp file in the same directory
// that is then renamed into place, so a failed or interrupted write can never
// replace an existing good file at path with a truncated or empty one. Unlike
// os.WriteFile, which opens the destination with O_TRUNC before writing, a
// write error here (ENOSPC, a quota, an NFS error on close) leaves the original
// file untouched and removes the temp file. The rename is atomic on a single
// filesystem, which the same-directory temp guarantees.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".mdpress-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file for %q: %w", path, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write temp file for %q: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp file for %q: %w", path, err)
	}
	// os.CreateTemp makes the file 0600; apply the requested mode before it
	// becomes visible under the final name.
	if err := os.Chmod(tmpName, perm); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("chmod temp file for %q: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename temp file into %q: %w", path, err)
	}
	return nil
}

// ReplaceRootFile stages a replacement within dir and rechecks the original
// immediately before renaming. Concurrent local preview writers share the lock.
func ReplaceRootFile(dir *os.Root, name string, mode os.FileMode, updated []byte, check func() error) error {
	temp := ".mdpress-tmp-" + rand.Text()
	f, err := dir.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer dir.Remove(temp) //nolint:errcheck
	_, err = f.Write(updated)
	if err == nil {
		err = f.Chmod(mode.Perm())
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	previewWriteMu.Lock()
	defer previewWriteMu.Unlock()
	if err := check(); err != nil {
		return err
	}
	return dir.Rename(temp, name)
}

var previewWriteMu sync.Mutex

// EnsureDir creates a directory when it does not already exist.
// MkdirAll is idempotent, so we call it directly to avoid a TOCTOU race.
func EnsureDir(path string) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fmt.Errorf("failed to create directory %q: %w", path, err)
	}
	return nil
}

// CacheRootDir returns the root directory used for mdpress runtime caches.
// MDPRESS_CACHE_DIR overrides the default location when set.
//
// The default is the per-user cache directory, not the system temp dir. A
// parsed-chapter cache entry's HTML is emitted into the published book
// verbatim, so a cache at a fixed path under a shared, world-writable /tmp let
// any other local user pre-create the tree and plant entries — arbitrary script
// in someone else's site, from a build that reports success, and it defeated
// markdown.allow_html: false, the setting whose entire purpose is publishing
// content you did not write.
func CacheRootDir() string {
	if override := strings.TrimSpace(os.Getenv("MDPRESS_CACHE_DIR")); override != "" {
		return override
	}
	if userCache, err := os.UserCacheDir(); err == nil && userCache != "" {
		return filepath.Join(userCache, "mdpress")
	}
	// No per-user cache directory (HOME/XDG_CACHE_HOME unset, as in some
	// container images). cacheRootUsable below is what keeps this fallback from
	// reintroducing the shared-temp-dir problem.
	return filepath.Join(os.TempDir(), "mdpress-cache")
}

// CacheDisabled reports whether runtime caches are disabled for this process.
//
// Besides the explicit MDPRESS_DISABLE_CACHE opt-out, caching is refused when
// the cache root is not a private directory belonging to this user: trusting a
// tree someone else can write to is the same as trusting their HTML.
//
// The root is checked once per process: every chapter, image and diagram asks,
// and the check creates and inspects the directory each time.
func CacheDisabled() bool {
	if CacheOptedOut() {
		return true
	}
	root := CacheRootDir()
	if usable, ok := cacheRootChecked.Load(root); ok {
		return !usable.(bool)
	}
	usable := cacheRootUsable(root)
	cacheRootChecked.Store(root, usable)
	return !usable
}

// cacheRootChecked memoizes cacheRootUsable by root for CacheDisabled. It is
// keyed by root so a process (or test) that points MDPRESS_CACHE_DIR
// elsewhere gets that root checked in turn.
var cacheRootChecked sync.Map

// CacheOptedOut reports the explicit MDPRESS_DISABLE_CACHE opt-out (which
// --no-cache sets). Unlike CacheDisabled it has no side effects: it never
// creates or inspects the cache root, so read-only commands can call it.
func CacheOptedOut() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MDPRESS_DISABLE_CACHE"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// The Cache Directory Tagging Specification (https://bford.info/cachedir/).
// A tagged directory is skipped by backup tools (restic, borg, tar
// --exclude-caches), and a tag that names mdpress is how `mdpress cache clear`
// knows the directory is one mdpress created rather than one a user pointed
// --cache-dir at.
const (
	CacheDirTagName      = "CACHEDIR.TAG"
	CacheDirTagSignature = "Signature: 8a477f597d28d172789f06886806bc55"
	// CacheDirTagContent is what mdpress writes when it creates a cache root.
	CacheDirTagContent = CacheDirTagSignature + "\n" +
		"# This file is a cache directory tag created by mdpress.\n" +
		"# For information about cache directory tags, see https://bford.info/cachedir/\n"
)

// cacheRootWarned records the roots already reported so a rejected cache root
// is explained once per process rather than once per chapter.
var cacheRootWarned sync.Map

// cacheRootUsable reports whether root is a directory this user owns and only
// this user can write to, creating it privately when it does not exist yet.
// Creating it here rather than on first write also closes the window where an
// attacker could win the race to create it.
func cacheRootUsable(root string) bool {
	if root == "" {
		return false
	}
	_, statErr := os.Stat(root)
	created := errors.Is(statErr, fs.ErrNotExist)
	if err := os.MkdirAll(root, 0o700); err != nil {
		warnUnusableCacheRoot(root, "cannot be created: "+err.Error())
		return false
	}
	if created {
		// Tag only a root this call created: tagging a directory the user
		// pointed MDPRESS_CACHE_DIR at would make `cache clear` treat files
		// mdpress does not own as its own.
		if err := os.WriteFile(filepath.Join(root, CacheDirTagName), []byte(CacheDirTagContent), 0o600); err != nil {
			slog.Debug("Failed to write cache directory tag", slog.String("dir", root), slog.Any("error", err))
		}
	}
	info, err := os.Stat(root)
	if err != nil {
		warnUnusableCacheRoot(root, "cannot be inspected: "+err.Error())
		return false
	}
	if !info.IsDir() {
		warnUnusableCacheRoot(root, "is not a directory")
		return false
	}
	if uid, ok := fileOwnerUID(info); ok {
		// os.Getuid reports -1 where there is no uid to compare against.
		if self := os.Getuid(); self >= 0 && uid != uint64(self) {
			warnUnusableCacheRoot(root, "is owned by another user")
			return false
		}
	}
	// Windows reports synthesized permission bits, so the mode says nothing
	// about who may write there; the ownership check above carries that platform.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
		warnUnusableCacheRoot(root, "is writable by other users")
		return false
	}
	return true
}

func warnUnusableCacheRoot(root, reason string) {
	if _, seen := cacheRootWarned.LoadOrStore(root, struct{}{}); seen {
		return
	}
	slog.Warn("Cache disabled: the cache directory is not private to this user",
		slog.String("dir", root), slog.String("reason", reason))
}

// fileOwnerUID returns the uid owning info. Unix carries it in the
// syscall.Stat_t behind FileInfo.Sys(); Windows reports no uid at all, so ok is
// false there. Reading it reflectively keeps this in one file instead of a pair
// of build-tagged ones for a single field.
func fileOwnerUID(info os.FileInfo) (uint64, bool) {
	sys := info.Sys()
	if sys == nil {
		return 0, false
	}
	value := reflect.Indirect(reflect.ValueOf(sys))
	if value.Kind() != reflect.Struct {
		return 0, false
	}
	field := value.FieldByName("Uid")
	if !field.IsValid() || !field.CanUint() {
		return 0, false
	}
	return field.Uint(), true
}

// maxReadFileSize is a general-purpose safety net for ReadFile.
// Individual callers should set tighter limits for their use case.
const maxReadFileSize = 100 * 1024 * 1024 // 100 MB

// ReadFile reads a file and returns clearer errors.
// It rejects files larger than 100 MB as a safety net against OOM.
//
// The size check uses Fstat on the open file descriptor to avoid a
// TOCTOU race between a separate Stat call and the subsequent read.
func ReadFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("file does not exist %q: %w", path, err)
		}
		return nil, fmt.Errorf("failed to open file %q: %w", path, err)
	}
	defer f.Close() //nolint:errcheck

	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to stat file %q: %w", path, err)
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("path is a directory, not a file: %q", path)
	}
	if fi.Size() > maxReadFileSize {
		return nil, fmt.Errorf("file %q is too large (%d bytes, max %d)", path, fi.Size(), maxReadFileSize)
	}

	data, err := io.ReadAll(io.LimitReader(f, maxReadFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read file %q: %w", path, err)
	}
	if int64(len(data)) > maxReadFileSize {
		return nil, fmt.Errorf("file %q is too large (exceeded %d bytes during read)", path, maxReadFileSize)
	}

	return data, nil
}

// WriteFile writes file content and creates parent directories when needed.
func WriteFile(path string, data []byte) error {
	// Resolve the parent directory.
	dir := filepath.Dir(path)

	// Ensure the parent directory exists.
	if err := EnsureDir(dir); err != nil {
		return fmt.Errorf("failed to create parent directory: %w", err)
	}

	// Write the file content.
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("failed to write file %q: %w", path, err)
	}

	return nil
}

// CopyFile copies a file from src to dst.
func CopyFile(src, dst string) error {
	// Open the source file directly (avoids TOCTOU race from a separate stat check).
	srcFile, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("failed to open source file %q: %w", src, err)
	}
	defer srcFile.Close() //nolint:errcheck

	// Read source metadata.
	srcInfo, err := srcFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat source file: %w", err)
	}

	// Reject directory sources.
	if srcInfo.IsDir() {
		return fmt.Errorf("source path is a directory: %q", src)
	}

	// Reject files that exceed the general-purpose size limit to prevent
	// disk exhaustion from symlinks to special files (e.g. /dev/zero).
	if srcInfo.Size() > maxReadFileSize {
		return fmt.Errorf("source file %q is too large (%d bytes, max %d)", src, srcInfo.Size(), maxReadFileSize)
	}

	// Ensure the destination directory exists.
	dstDir := filepath.Dir(dst)
	if err := EnsureDir(dstDir); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Create the destination file.
	dstFile, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("failed to create destination file %q: %w", dst, err)
	}

	// cleanup removes the partial destination file on any write-path error.
	cleanup := func() {
		dstFile.Close() //nolint:errcheck
		os.Remove(dst)  //nolint:errcheck
	}

	// Copy file content with LimitReader as belt-and-suspenders defense
	// against the file growing between the Stat check and the copy (TOCTOU).
	// Use maxReadFileSize+1 so we can detect if the file grew past the limit.
	n, err := io.Copy(dstFile, io.LimitReader(srcFile, maxReadFileSize+1))
	if err != nil {
		cleanup()
		return fmt.Errorf("failed to copy file content: %w", err)
	}
	if n > maxReadFileSize {
		cleanup()
		return fmt.Errorf("source file %q grew beyond size limit during copy (%d bytes, max %d)", src, n, maxReadFileSize)
	}

	// Close explicitly to catch flush errors (e.g. NFS write-back failures).
	if err := dstFile.Close(); err != nil {
		os.Remove(dst) //nolint:errcheck
		return fmt.Errorf("failed to close destination file %q: %w", dst, err)
	}

	// Preserve file permissions.
	if err := os.Chmod(dst, srcInfo.Mode()); err != nil {
		os.Remove(dst) //nolint:errcheck
		return fmt.Errorf("failed to set destination file mode: %w", err)
	}

	return nil
}

// RelPath computes the target path relative to the base path.
func RelPath(basePath, targetPath string) string {
	// Normalize both paths first.
	basePath = filepath.Clean(basePath)
	targetPath = filepath.Clean(targetPath)

	// Return the current directory when the paths are identical.
	if basePath == targetPath {
		return "."
	}

	// Compute the relative path.
	relPath, err := filepath.Rel(basePath, targetPath)
	if err != nil {
		// Fall back to the normalized target path when Rel fails.
		return targetPath
	}

	// Use forward slashes on Windows as well.
	relPath = strings.ReplaceAll(relPath, "\\", "/")

	return relPath
}

// ExtractTitleFromFile scans a Markdown file and returns the first H1 heading.
// For performance, scanning stops after 50 lines.
func ExtractTitleFromFile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close() //nolint:errcheck

	return ExtractTitle(f)
}

// headingTagPattern matches an inline HTML tag, opening or closing, that
// names an element. A bare "<" or "a < b > c" is prose and is kept.
var headingTagPattern = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9-]*(?:\s(?:[^>"']|"[^"]*"|'[^']*')*)?/?>`)

// PlainHeadingText returns the text of a Markdown heading with its inline
// HTML removed, so a README heading such as
// `mdPress <img src="logo.png" width="40" />` names the book "mdPress"
// rather than carrying the logo markup into titles and covers. Code spans
// are kept as written, since `<div>` there is text the author typed.
func PlainHeadingText(heading string) string {
	if !strings.Contains(heading, "<") {
		return strings.TrimSpace(heading)
	}
	parts := strings.Split(heading, "`")
	if len(parts)%2 == 0 {
		// An unclosed backtick opens no code span.
		parts = []string{heading}
	}
	var b strings.Builder
	for i, part := range parts {
		if i%2 == 1 {
			b.WriteString("`" + part + "`")
			continue
		}
		b.WriteString(headingTagPattern.ReplaceAllString(part, " "))
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// ExtractTitle returns the first H1 in a bounded prefix of Markdown source.
func ExtractTitle(r io.Reader) string {
	scanner := bufio.NewScanner(r)
	lineCount := 0
	const maxLines = 50
	var fences FenceTracker

	for scanner.Scan() {
		lineCount++
		if lineCount > maxLines {
			break // Stop scanning after 50 lines for performance.
		}

		if level, title := fences.Heading(scanner.Text()); level == 1 && title != "" {
			return PlainHeadingText(title)
		}
	}

	// Best-effort title extraction — log scan errors for debugging.
	if err := scanner.Err(); err != nil {
		slog.Debug("scanner error during title extraction", slog.Any("error", err))
	}
	return ""
}

// SafeJoin joins a base directory with an untrusted relative path and verifies
// the result stays within the base directory. It returns an error if the
// resolved path escapes the base via ".." or absolute-path tricks.
//
// An absolute untrusted path is anchored at baseDir, the way a site-root link
// works: "/img/a.png" becomes baseDir/img/a.png. A caller that goes on to open
// the original absolute path instead must refuse it itself.
func SafeJoin(baseDir, untrusted string) (string, error) {
	// Clean and resolve the base directory (including symlinks).
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", fmt.Errorf("failed to resolve base directory: %w", err)
	}
	if evaled, evalErr := filepath.EvalSymlinks(absBase); evalErr == nil {
		absBase = evaled
	}
	// Join with the resolved base and clean.
	joined := filepath.Join(absBase, untrusted)
	absJoined, err := filepath.Abs(joined)
	if err != nil {
		return "", fmt.Errorf("failed to resolve joined path: %w", err)
	}
	// Resolve symlinks to prevent containment bypass. When the full path
	// does not exist, walk up to the nearest existing ancestor, resolve
	// its symlinks, then re-append the remaining tail.
	if evaled, evalErr := filepath.EvalSymlinks(absJoined); evalErr == nil {
		absJoined = evaled
	} else {
		absJoined = EvalSymlinksAncestor(absJoined)
	}
	// Ensure the result is inside baseDir.
	if !strings.HasPrefix(absJoined, absBase+string(filepath.Separator)) && absJoined != absBase {
		return "", fmt.Errorf("path %q escapes base directory %q", untrusted, absBase)
	}
	return absJoined, nil
}

// EvalSymlinksAncestor resolves symlinks on the nearest existing ancestor of
// path and re-appends the non-existent tail. This handles the case where
// filepath.EvalSymlinks fails because the leaf file does not exist yet, but
// an intermediate directory is a symlink pointing outside the base.
func EvalSymlinksAncestor(path string) string {
	dir := path
	var tail []string
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		tail = append(tail, filepath.Base(dir))
		dir = parent
		if evaled, err := filepath.EvalSymlinks(dir); err == nil {
			// Rebuild the path with the resolved ancestor.
			for i := len(tail) - 1; i >= 0; i-- {
				evaled = filepath.Join(evaled, tail[i])
			}
			return evaled
		}
	}
	return path
}

// ParseVersionPart parses a version number component (e.g., "25" from "1.25.0").
func ParseVersionPart(s string) (int, error) {
	// Strip any non-numeric suffix (e.g., "25rc1" -> parse as "25")
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("no numeric part found in %q", s)
	}
	return strconv.Atoi(s[:i])
}
