// discover.go implements zero-config project discovery.
// When no supported configuration or SUMMARY.md exists, mdpress scans .md files,
// sorts them, and derives chapter metadata automatically.
package config

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/pkg/utils"
)

// gitCmdTimeout is the maximum time to wait for git commands.
const gitCmdTimeout = 5 * time.Second

// safeDirArg prefixes a directory path with "./" when it starts with "-"
// to prevent it from being misinterpreted as a flag by external commands.
func safeDirArg(dir string) string {
	if strings.HasPrefix(dir, "-") {
		return "./" + dir
	}
	return dir
}

// Discover auto-discovers project configuration in a directory.
// Priority: book.yaml > book.json > .gitbook.yaml > SUMMARY.md > Markdown file scanning.
// The context is used for potentially long-running operations like git commands.
func Discover(ctx context.Context, dir string) (*BookConfig, error) {
	return DiscoverProject(ctx, dir, "")
}

// DiscoverProject resolves an explicit summary before inspecting the default
// outline. Keep the project's content root and book metadata.
func DiscoverProject(ctx context.Context, dir, summaryOverride string) (*BookConfig, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve absolute path: %w", err)
	}

	ctx = context.WithValue(ctx, gitAnswersKey{}, &gitAnswers{known: map[string]string{}})

	// Priority 1: load book.yaml.
	bookYamlPath := filepath.Join(absDir, "book.yaml")
	if _, err := os.Stat(bookYamlPath); err == nil {
		return LoadProject(ctx, bookYamlPath, summaryOverride)
	}

	// Priority 2: load book.json (GitBook compatibility) for metadata.
	bookJSONPath := filepath.Join(absDir, "book.json")
	hasBookJSON := false
	var cfg *BookConfig
	var bookJSONErr error
	if _, err := os.Stat(bookJSONPath); err == nil {
		hasBookJSON = true
		cfg, bookJSONErr = LoadBookJSON(ctx, bookJSONPath)
		if bookJSONErr != nil {
			return nil, bookJSONErr
		}
	}

	// Priority 3: load SUMMARY.md (can coexist with book.json). book.json may
	// move the book's content into a subdirectory ("root") and rename the
	// summary and README ("structure"); LoadBookJSON resolved both.
	contentDir := absDir
	summaryPath := filepath.Join(absDir, "SUMMARY.md")
	readmePath := filepath.Join(absDir, "README.md")
	var gitBook *GitBookLayout
	if cfg != nil {
		contentDir = cfg.baseDir
		summaryPath = filepath.Join(contentDir, "SUMMARY.md")
		if cfg.SummaryFile != "" {
			summaryPath = cfg.SummaryFile
		}
		readmePath = cfg.ReadmeFile
	} else {
		gitBook, err = discoverGitBookLayout(absDir, summaryOverride)
		if err != nil {
			return nil, err
		}
		if gitBook != nil {
			contentDir, summaryPath, readmePath = gitBook.Root, gitBook.Summary, gitBook.readme
		}
	}
	if summaryOverride != "" {
		if cfg == nil && gitBook == nil && !IsAutomaticMarkdown(summaryPath) {
			if mk, err := discoverMkDocs(ctx, absDir, summaryOverride); err != nil || mk != nil {
				return mk, err
			}
			// A custom order does not turn a plain folder into a GitBook.
			// Keep its README or folder title and do not infer a Git byline.
			folder, err := autoDiscover(ctx, absDir)
			if err != nil {
				return nil, err
			}
			if err := folder.setSummary(summaryOverride); err != nil {
				return nil, err
			}
			if err := folder.validateOutline(ctx); err != nil {
				return nil, err
			}
			return folder, nil
		}
		summaryPath = summaryOverride
	}
	summaryName := filepath.Base(summaryPath)
	_, summaryErr := os.Stat(summaryPath)
	if summaryOverride != "" && summaryErr != nil {
		return nil, fmt.Errorf("failed to open summary %s: %w", summaryName, summaryErr)
	}
	if summaryOverride == "" && summaryErr == nil && gitBook == nil && (cfg == nil || cfg.SummaryFile == "") && !IsAutomaticMarkdown(summaryPath) {
		summaryErr = os.ErrNotExist
	}
	if summaryErr != nil && gitBook != nil {
		return nil, fmt.Errorf("failed to open GitBook navigation %s: %w", summaryName, summaryErr)
	}
	if summaryErr != nil && cfg != nil && cfg.SummaryFile != "" {
		return nil, fmt.Errorf("book.json structure.summary names %s, which does not exist", summaryPath)
	}
	if summaryErr == nil {
		chapters, err := ParseSummary(summaryPath)
		if err != nil {
			return nil, fmt.Errorf("failed to parse %s: %w", summaryName, err)
		}
		// If we have chapters from SUMMARY.md, use them
		if len(chapters) > 0 {
			if gitBook != nil && summaryOverride == "" {
				chapters, err = gitBook.chapters(chapters, chapterPolicyFor(ctx) == reviewMissing)
				if err != nil {
					return nil, err
				}
			}
			if cfg == nil {
				cfg = DefaultConfig()
			}
			cfg.baseDir = contentDir
			cfg.Chapters = chapters
			cfg.SummaryFile = summaryPath
			cfg.OutlineFile = summaryPath
			if gitBook != nil {
				cfg.ReadmeFile = readmePath
			}

			// Extract rich metadata from README.md.
			metadataSummary := filepath.Join(filepath.Dir(readmePath), "SUMMARY.md")
			if gitBook != nil {
				metadataSummary = summaryPath
			}
			meta := extractReadmeMetadata(ctx, readmePath, metadataSummary, cfg.ReadmeFile != "")
			if cfg.Book.Title == "" || cfg.Book.Title == DefaultBookTitle {
				if meta.Title != "" {
					cfg.Book.Title = meta.Title
				} else {
					cfg.Book.Title = filepath.Base(absDir)
				}
			}
			// Guess a version only when the config source declared none:
			// comparing against DefaultConfig's "1.0.0" made an explicitly
			// pinned 1.0.0 look unset, so a git tag overwrote it.
			if !cfg.IsSet("book.version") {
				if meta.Version != "" {
					cfg.Book.Version = meta.Version
				} else if tag := gitLatestTag(ctx, absDir); tag != "" {
					cfg.Book.Version = tag
				}
			}
			// The README language sniff is a last resort, not an override. It
			// never returns "", so it used to discard book.json's declared
			// `language` on every GitBook project (book.json + SUMMARY.md is
			// the standard GitBook layout) — a Japanese book shipped with a
			// Chinese search box.
			if meta.Language != "" && !cfg.IsSet("book.language") {
				cfg.Book.Language = meta.Language
			}
			// The README/git author is inference, not an override. Without
			// this guard a book.json (or book.yaml) that declared an author
			// was clobbered by the git-remote owner or a README `Author:` line
			// on every GitBook-on-GitHub project — the same defaults-as-unset
			// bug already fixed for version and language just above.
			if !cfg.IsSet("book.author") {
				if meta.Author != "" {
					cfg.Book.Author = meta.Author
					cfg.AuthorSource = meta.AuthorSource
				} else if cfg.Book.Author == "" {
					cfg.Book.Author = gitConfigAuthor(ctx, absDir)
					cfg.AuthorSource = "git"
				}
			}

			cfg.detectAuxFiles()
			if err := cfg.validateOutline(ctx); err != nil {
				return nil, fmt.Errorf("%s config validation failed: %w", summaryName, err)
			}
			// Without a README to read, the chapters tell the language.
			// Leaving the default labeled a Chinese book "Chapter 3".
			if meta.Language == "" && !cfg.IsSet("book.language") {
				cfg.Book.Language = DetectContentLanguage(sampleChapterText(contentDir, cfg.Chapters))
			}
			return cfg, nil
		}
		// If book.json doesn't exist and SUMMARY.md has no chapters, return error
		if !hasBookJSON || summaryOverride != "" {
			return nil, fmt.Errorf("%s contains no chapter definitions", summaryName)
		}
	}

	// If book.json was found and we got this far, validate and return the config.
	if hasBookJSON {
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("book.json config validation failed: %w", err)
		}
		return cfg, nil
	}

	if cfg, err := discoverMkDocs(ctx, absDir, ""); err != nil || cfg != nil {
		return cfg, err
	}

	// Priority 4: scan .md files directly.
	return autoDiscover(ctx, absDir)
}

// autoDiscover scans Markdown files and generates config automatically.
func autoDiscover(ctx context.Context, dir string) (*BookConfig, error) {
	cfg := DefaultConfig()
	cfg.baseDir = dir

	// Scan all Markdown files.
	mdFiles, err := findMarkdownFiles(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to find markdown files: %w", err)
	}

	if len(mdFiles) == 0 {
		return nil, &DiscoverError{Dir: dir, Msg: "no .md files found in directory"}
	}

	// Split top-level README.md from other files.
	var readmeFile string
	var otherFiles []string
	for _, f := range mdFiles {
		relPath, err := filepath.Rel(dir, f)
		if err != nil {
			slog.Warn("failed to compute relative path", slog.String("dir", dir), slog.String("file", f), slog.Any("error", err))
			relPath = f // fallback to absolute path
		}
		// ChapterDef.File is a slash-separated path everywhere else: that is
		// what a hand-written book.yaml holds and what `init` generates. Leaving
		// the native separator here made zero-config discovery on Windows
		// produce "guide\README.md" where every other producer yields
		// "guide/README.md", so the same directory described the same book two
		// different ways depending on how it was configured.
		relPath = filepath.ToSlash(relPath)
		baseName := strings.ToLower(filepath.Base(f))
		if baseName == "readme.md" && filepath.Dir(relPath) == "." {
			readmeFile = relPath
		} else {
			// Skip special project files and common documentation files
			// that should not appear as book chapters.
			if baseName == "summary.md" || baseName == "glossary.md" || baseName == "langs.md" ||
				baseName == "changelog.md" || baseName == "contributing.md" || baseName == "license.md" {
				continue
			}
			otherFiles = append(otherFiles, relPath)
		}
	}

	// Natural order, so a book numbered past nine reads 2, 3, … 10, 11
	// instead of 10, 11, 2, 3.
	slices.SortFunc(otherFiles, NaturalCompare)

	// Use top-level README.md as the first chapter when present.
	if readmeFile != "" {
		title := utils.ExtractTitleFromFile(filepath.Join(dir, readmeFile))
		if title == "" {
			title = "Preface"
		}
		cfg.Chapters = append(cfg.Chapters, ChapterDef{
			Title: title,
			File:  readmeFile,
		})

		// Reuse the README title as the book title.
		cfg.Book.Title = title
	}

	// Add the remaining chapters.
	for _, f := range otherFiles {
		title := utils.ExtractTitleFromFile(filepath.Join(dir, f))
		if title == "" {
			// Fall back to the file name.
			title = fileNameToTitle(f)
		}
		cfg.Chapters = append(cfg.Chapters, ChapterDef{
			Title: title,
			File:  f,
		})
	}

	// Without a top-level README.md there is no book-level title to read. The
	// first chapter's H1 is not one: it names that chapter ("Installation"),
	// and it silently changes the book title — and therefore the artifact name
	// — as soon as a file sorts ahead of it. The directory name is stable and
	// is what `mdpress init` picks for the same project.
	if cfg.Book.Title == DefaultBookTitle {
		cfg.Book.Title = TitleFromDirName(dir)
	}

	// Zero-config projects have no `language:` to read, so classify the
	// content instead of leaving every book on the built-in default.
	cfg.Book.Language = DetectContentLanguage(sampleChapterText(dir, cfg.Chapters))

	cfg.detectAuxFiles()

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("auto-discovered config validation failed: %w", err)
	}
	return cfg, nil
}

// Bounds for the language sniff: enough text to classify a book, cheap enough
// to run on every zero-config discovery.
const (
	languageSampleChapters = 5
	languageSampleBytes    = 4096
)

// sampleChapterText concatenates a bounded prefix of the first few chapters.
// Truncation may split a UTF-8 sequence; the resulting RuneError is not a
// letter, so it does not affect the CJK ratio DetectContentLanguage computes.
func sampleChapterText(dir string, chapters []ChapterDef) string {
	var b strings.Builder
	for i, ch := range chapters {
		if i >= languageSampleChapters {
			break
		}
		data, err := os.ReadFile(filepath.Join(dir, ch.File))
		if err != nil {
			continue
		}
		if len(data) > languageSampleBytes {
			data = data[:languageSampleBytes]
		}
		b.Write(data)
	}
	return b.String()
}

// findMarkdownFiles recursively finds Markdown files.
// isSideFileName reports whether a Markdown file is kept beside the chapters
// rather than being one: a name starting with "." is hidden (including the
// "._" files macOS leaves on other disks), and one starting with "_" is by
// convention a draft, partial or tool file, such as _book_state.md.
func isSideFileName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

func findMarkdownFiles(dir string) ([]string, error) {
	var files []string
	// With one language beside LANGS.md, the folders of the others are not its
	// chapters.
	others := map[string]bool{}
	// Where the project really is, to tell a link that leads out of it.
	realDir, realDirErr := filepath.EvalSymlinks(dir)
	if list := filepath.Join(dir, "LANGS.md"); IsAutomaticMarkdown(list) {
		if langs, err := i18n.ParseLangsFile(list); err == nil && i18n.HasRoot(langs) {
			for _, lang := range langs {
				if lang.Dir != i18n.RootDir {
					others[filepath.Join(dir, filepath.FromSlash(lang.Dir))] = true
				}
			}
		}
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			slog.Warn("error during directory walk", slog.String("path", path), slog.Any("error", err))
			return nil // Skip inaccessible files.
		}

		// Skip hidden and dependency directories.
		if d.IsDir() {
			base := filepath.Base(path)
			if strings.HasPrefix(base, ".") || base == "node_modules" || base == "_book" || base == "vendor" {
				return filepath.SkipDir
			}
			if others[path] || IsWorkingNotesDirectory(path) {
				return filepath.SkipDir
			}
			return nil
		}

		// Collect only .md files.
		if strings.ToLower(filepath.Ext(path)) == ".md" && !isSideFileName(filepath.Base(path)) {
			// WalkDir does not follow symlinks, so a dangling one still looks
			// like a Markdown file here. Listing it as a chapter would make
			// the build fail on a file that was never readable.
			if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
				slog.Warn("skipping unreadable Markdown file", slog.String("path", path))
				return nil
			}
			// Nor is a link that leads out of the project: validation would
			// refuse it as a chapter and fail the whole book over a file
			// nobody listed. A chapter named in book.yaml or SUMMARY.md is
			// still refused.
			if d.Type()&fs.ModeSymlink != 0 && realDirErr == nil {
				if target, err := filepath.EvalSymlinks(path); err != nil || !isWithinDir(target, realDir) {
					slog.Warn("skipping Markdown link that points outside the project", slog.String("path", path))
					return nil
				}
			}
			if !IsWorkingNote(path) {
				files = append(files, path)
			}
		}
		return nil
	})
	return files, err
}

// isWithinDir reports whether path is dir or lies below it. Both are clean,
// symlink-free paths.
func isWithinDir(path, dir string) bool {
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return path+string(filepath.Separator) == dir || strings.HasPrefix(path, dir)
}

// IsWorkingNotesDirectory recognizes the folders created by the Mac app.
// Their notes can be selected as chapters explicitly.
func IsWorkingNotesDirectory(path string) bool {
	for _, name := range [...]string{".mdpress-reading-notes", ".mdpress-organized"} {
		marker, err := os.Lstat(filepath.Join(path, name))
		if err == nil && marker.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// fileNameToTitle converts a file path into a readable title.
func fileNameToTitle(path string) string {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))

	// Replace common separators with spaces.
	name = fileNameReplacer.Replace(name)

	// Uppercase the first rune (safe for multi-byte UTF-8).
	runes := []rune(name)
	if len(runes) > 0 {
		runes[0] = unicode.ToUpper(runes[0])
		name = string(runes)
	}

	return name
}

// gitCommand builds a git command scoped to dir, with the repository-selecting
// environment variables cleared so "-C <dir>" is authoritative. A caller such
// as a git pre-commit hook exports GIT_DIR, which silently overrides "-C" and
// would make these helpers report the hook's repository instead of the book's.
func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	// Prefix with "./" to prevent a directory named "-foo" from being
	// interpreted as a git flag.
	full := append([]string{"-C", safeDirArg(dir)}, args...)
	cmd := exec.CommandContext(ctx, "git", full...) //nolint:gosec // args are fixed literals plus a sanitized dir
	cmd.Env = utils.SanitizedGitEnv()
	return cmd
}

// gitAnswers keeps what Git said while one configuration is loaded: book.json
// and the README both ask for the version and the author.
type gitAnswers struct {
	mu    sync.Mutex
	known map[string]string
}

type gitAnswersKey struct{}

// askGit returns what a Git command prints, or an empty string when it fails.
func askGit(ctx context.Context, dir string, args ...string) string {
	answers, _ := ctx.Value(gitAnswersKey{}).(*gitAnswers)
	question := strings.Join(append([]string{filepath.Clean(dir)}, args...), "\x00")
	if answers != nil {
		answers.mu.Lock()
		defer answers.mu.Unlock()
		if answer, asked := answers.known[question]; asked {
			return answer
		}
	}
	// Enforce a short timeout to prevent blocking on SSH passphrase prompts etc.
	ctx, cancel := context.WithTimeout(ctx, gitCmdTimeout)
	defer cancel()
	out, err := gitCommand(ctx, dir, args...).Output()
	answer := ""
	if err == nil {
		answer = strings.TrimSpace(string(out))
	}
	if answers != nil {
		answers.known[question] = answer
	}
	return answer
}

// gitLatestTag returns the latest semver-like git tag (e.g. "v1.7.0" → "1.7.0"),
// or an empty string when git is unavailable or no tags exist.
func gitLatestTag(ctx context.Context, dir string) string {
	// Use describe to find the most recent tag reachable from HEAD.
	return strings.TrimPrefix(askGit(ctx, dir, "describe", "--tags", "--abbrev=0"), "v")
}

// gitConfigAuthor returns the git user.name configured in the given directory,
// or an empty string when git is unavailable or no name is set.
// The context is used to allow cancellation of the git command.
func gitConfigAuthor(ctx context.Context, dir string) string {
	return askGit(ctx, dir, "config", "user.name")
}

// gitRemoteOwner returns the owner name from the git remote origin URL
// (GitHub HTTPS/SSH, or generic SSH git@host:owner/repo format),
// or an empty string when git is unavailable or the remote is not recognized.
func gitRemoteOwner(ctx context.Context, dir string) string {
	remote := askGit(ctx, dir, "remote", "get-url", "origin")
	// Match the complete remote, not a hostname inside another URL.
	if matches := githubUserPattern.FindStringSubmatch(remote); len(matches) >= 2 {
		return matches[1]
	}
	// SSH format: git@github.com:owner/repo.git
	if idx := strings.Index(remote, ":"); idx > 0 && !strings.Contains(remote[:idx], "/") {
		path := remote[idx+1:]
		path = strings.TrimSuffix(path, ".git")
		if parts := strings.SplitN(path, "/", 2); len(parts) >= 1 && parts[0] != "" {
			return parts[0]
		}
	}
	return ""
}

// DiscoverError describes auto-discovery failures.
type DiscoverError struct {
	Dir string
	Msg string
}

func (e *DiscoverError) Error() string {
	return e.Msg + ": " + e.Dir + " (to start a new book, run 'mdpress quickstart my-book')"
}

// ReadmeMetadata holds metadata extracted from a project README.md.
type ReadmeMetadata struct {
	Title        string // Book title (may differ from H1 heading).
	Version      string // e.g. "1.6.5"
	Author       string // Detected author name or GitHub username.
	AuthorSource string // "readme" or "git" when an author was inferred.
	Language     string // e.g. "zh-CN", "en-US"
}

// Magic number constants for metadata extraction and detection.
const (
	maxReadmeLineCount    = 200 // Maximum lines to scan from README.md
	minCJKTitleLength     = 4   // Minimum character length for CJK titles
	cjkDetectionThreshold = 0.2 // Ratio threshold for CJK language detection

	// kanaDetectionThreshold is the share of kana among CJK characters above
	// which the text is Japanese.
	kanaDetectionThreshold = 0.2
)

// Patterns for extracting metadata from README.md.
var (
	// versionBoldPattern matches **vX.Y.Z** or **X.Y.Z**.
	versionBoldPattern = regexp.MustCompile(`\*\*v?([\d]+\.[\d]+(?:\.[\d]+)?)\*\*`)
	// Match only the GitHub host at the start of a URL or a bare repository link.
	githubUserPattern = regexp.MustCompile(`(?i)^(?:(?:https?|ssh|git)://(?:git@)?)?github\.com/([a-z0-9_-]+)/`)
	// authorPattern matches explicit author lines.
	authorPattern = regexp.MustCompile(`(?:作者|[Aa]uthor)[：:]\s*(.+)`)
	// badgeTitlePattern extracts titles from badge URLs (e.g. badge/([^-\]]+?)[-\]]).
	badgeTitlePattern = regexp.MustCompile(`badge/([^-\]]+?)[-\]]`)

	// fileNameReplacer converts underscores and hyphens to spaces.
	fileNameReplacer = strings.NewReplacer("_", " ", "-", " ")
)

// ExtractReadmeMetadata reads a README.md and extracts book metadata.
// It tries to find a meaningful title (beyond just the H1), version, language, and author.
// Exported so that cmd/init_cmd.go can also use it.
// The context is used for potentially long-running operations like git commands.
func ExtractReadmeMetadata(ctx context.Context, path string) ReadmeMetadata {
	return extractReadmeMetadata(ctx, path, filepath.Join(filepath.Dir(path), "SUMMARY.md"), false)
}

func extractReadmeMetadata(ctx context.Context, path, summaryPath string, selected bool) ReadmeMetadata {
	if path == "" || (!selected && !IsAutomaticMarkdown(path)) {
		return ReadmeMetadata{}
	}
	f, err := os.Open(path)
	if err != nil {
		return ReadmeMetadata{}
	}
	defer func() {
		if err := f.Close(); err != nil {
			slog.Warn("failed to close README file", slog.String("path", path), slog.Any("error", err))
		}
	}()

	var meta ReadmeMetadata
	var h1Title string
	var allText strings.Builder
	var githubUser string
	lineCount := 0

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		lineCount++
		if lineCount > maxReadmeLineCount {
			break // Only scan the first 200 lines.
		}
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		allText.WriteString(trimmed)
		allText.WriteString("\n")

		// Extract H1 title.
		if h1Title == "" && strings.HasPrefix(trimmed, "# ") {
			h1Title = utils.PlainHeadingText(strings.TrimPrefix(trimmed, "#"))
		}

		// Extract version from **vX.Y.Z** pattern.
		if meta.Version == "" {
			if matches := versionBoldPattern.FindStringSubmatch(trimmed); len(matches) >= 2 {
				meta.Version = matches[1]
			}
		}

		// Extract GitHub username from repo URLs.
		if githubUser == "" {
			// Split Markdown links, autolinks and quoted HTML attributes into URLs.
			for _, token := range strings.FieldsFunc(trimmed, func(r rune) bool {
				return unicode.IsSpace(r) || strings.ContainsRune("([<\"'`", r)
			}) {
				if matches := githubUserPattern.FindStringSubmatch(token); len(matches) >= 2 {
					githubUser = matches[1]
					break
				}
			}
		}

		// Extract explicit author line.
		if meta.Author == "" {
			if matches := authorPattern.FindStringSubmatch(trimmed); len(matches) >= 2 {
				meta.Author = strings.TrimSpace(matches[1])
				meta.AuthorSource = "readme"
			}
		}
	}

	// Check for scanner errors; log them for best-effort metadata extraction.
	if err := scanner.Err(); err != nil {
		// Error occurred during scanning, but we continue with the metadata extracted so far.
		// This is best-effort metadata extraction from README.
		slog.Warn("error reading README file during metadata extraction", slog.String("path", path), slog.Any("error", err))
	}

	content := allText.String()

	// Determine book title: try to find a meaningful title that is NOT just
	// a generic heading like "Preface" or "Introduction".
	meta.Title = inferBookTitle(h1Title, content, filepath.Dir(path), summaryPath)

	// Detect language from content.
	meta.Language = DetectContentLanguage(content)

	// Fallback author: prefer the git remote origin owner (the actual repo
	// owner), then the first GitHub URL found in the README, then git user.name.
	if meta.Author == "" {
		if owner := gitRemoteOwner(ctx, filepath.Dir(path)); owner != "" {
			meta.Author = owner
			meta.AuthorSource = "git"
		} else if githubUser != "" {
			meta.Author = githubUser
			meta.AuthorSource = "readme"
		} else {
			meta.Author = gitConfigAuthor(ctx, filepath.Dir(path))
			if meta.Author != "" {
				meta.AuthorSource = "git"
			}
		}
	}

	return meta
}

// inferBookTitle tries to find the real book title, not just the README H1.
// Strategy: check for a badge with Chinese book title → check SUMMARY.md first line →
// use H1 if it's not a generic heading → fallback to directory name.
func inferBookTitle(h1Title, content, dir, summaryPath string) string {
	// 1. Look for a Chinese book title in badge URLs (e.g. Docker%20%E6%8A%80%E6%9C%AF...).
	// These badges often contain the official book title, URL-encoded.
	for _, match := range badgeTitlePattern.FindAllStringSubmatch(content, -1) {
		if len(match) < 2 {
			continue
		}
		candidate := match[1]
		// URL-decode to handle %E6%8A%80 style encoding.
		if decoded, err := url.PathUnescape(candidate); err == nil {
			candidate = decoded
		}
		candidate = strings.ReplaceAll(candidate, "+", " ")
		candidate = strings.TrimSpace(candidate)
		// Filter: must contain CJK characters (to find actual book titles, not "Stars" etc.)
		if utils.ContainsCJK(candidate) && len([]rune(candidate)) >= minCJKTitleLength {
			return candidate
		}
	}

	// 2. Check if SUMMARY.md has a top-level title.
	genericSummaryTitles := map[string]bool{
		"目录": true, "table of contents": true, "summary": true,
		"在线阅读": true, "read online": true, "contents": true,
	}
	if IsAutomaticMarkdown(summaryPath) {
		if summaryTitle := utils.ExtractTitleFromFile(summaryPath); summaryTitle != "" && !genericSummaryTitles[strings.ToLower(summaryTitle)] {
			return summaryTitle
		}
	}

	// 3. Use H1 if it's not a generic heading.
	genericH1s := map[string]bool{
		"前言": true, "preface": true, "readme": true, "introduction": true,
		"简介": true, "概述": true, "overview": true,
	}
	if h1Title != "" && !genericH1s[strings.ToLower(h1Title)] {
		return h1Title
	}

	// 4. Fallback to project directory name (cleaned up).
	return TitleFromDirName(dir)
}

// TitleFromDirName turns a project directory path into a readable book title,
// e.g. "/src/my-docs" → "My docs". It is exported so that `mdpress init` picks
// the same title as zero-config discovery for the same directory — the two
// used to disagree, and so did the artifact names derived from them.
func TitleFromDirName(dir string) string {
	name := filepath.Base(dir)
	name = strings.ReplaceAll(name, "_", " ")
	name = strings.ReplaceAll(name, "-", " ")
	r := []rune(name)
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
		name = string(r)
	}
	return name
}

// DetectChapterLanguage classifies a book by its first chapters. files are
// slash-separated paths relative to dir.
func DetectChapterLanguage(dir string, files []string) string {
	chapters := make([]ChapterDef, 0, languageSampleChapters)
	for _, file := range files[:min(len(files), languageSampleChapters)] {
		chapters = append(chapters, ChapterDef{File: file})
	}
	return DetectContentLanguage(sampleChapterText(dir, chapters))
}

// DetectContentLanguage detects the primary language of content by CJK
// character ratio, then tells Japanese and Korean from Chinese by script.
func DetectContentLanguage(content string) string {
	if len(content) == 0 {
		return "en-US"
	}
	var cjkCount, kanaCount, hangulCount, totalCount int
	for _, r := range content {
		if unicode.IsLetter(r) {
			totalCount++
			if utils.IsCJKRune(r) {
				cjkCount++
			}
			switch {
			case unicode.In(r, unicode.Hiragana, unicode.Katakana):
				kanaCount++
			case unicode.Is(unicode.Hangul, r):
				hangulCount++
			}
		}
	}
	if totalCount == 0 {
		return "en-US"
	}
	ratio := float64(cjkCount) / float64(totalCount)
	if ratio <= cjkDetectionThreshold {
		return "en-US"
	}
	// Korean is written almost entirely in Hangul, and Japanese grammar needs
	// kana. A Chinese book may still quote a few words of either.
	switch {
	case hangulCount*2 > cjkCount:
		return "ko-KR"
	case float64(kanaCount) > float64(cjkCount)*kanaDetectionThreshold:
		return "ja-JP"
	}
	return "zh-CN"
}
