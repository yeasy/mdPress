// Package i18n provides multi-language book support.
// It parses language definitions from LANGS.md, where each language maps to a subdirectory.
//
// LANGS.md format:
//
//	# Languages
//
//	* [English](en/)
//	* [Chinese](zh/)
//
// One language can live beside LANGS.md itself, with the others below it:
//
//   - [Chinese](.)
//   - [English](en/)
//
// An arrow after the link publishes a language somewhere other than its
// source directory, and "(default)" names the language the site root opens
// when no language is published there:
//
//   - [Chinese](.) → zh/ (default)
//   - [English](en/)
package i18n

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// LangDef describes one language variant.
type LangDef struct {
	Name string // Display name, for example "English".
	Dir  string // Source subdirectory, for example "en" or "zh", or RootDir.
	// Path is where the language is published below the project's output,
	// RootDir for the output root. It is Dir unless LANGS.md says otherwise.
	Path string
	// Default marks the language the output root opens when no language is
	// published there.
	Default bool
}

// RootDir is the Dir of a language whose book lives beside LANGS.md, and the
// Path of a language published at the output root.
const RootDir = "."

// HasRoot reports whether one of the languages lives beside LANGS.md.
func HasRoot(langs []LangDef) bool {
	return slices.ContainsFunc(langs, func(l LangDef) bool { return l.Dir == RootDir })
}

// PublishedAt is where the language is published: Path, or Dir when no path
// was given.
func (l LangDef) PublishedAt() string {
	if l.Path == "" {
		return l.Dir
	}
	return l.Path
}

// PublishesRoot reports whether one of the languages is published at the
// output root, where the others would otherwise get a page to pick one.
func PublishesRoot(langs []LangDef) bool {
	return slices.ContainsFunc(langs, func(l LangDef) bool { return l.PublishedAt() == RootDir })
}

// publishPattern matches what may follow a language's link: an arrow to the
// path it is published at, and a default marker, in either order.
var (
	publishPattern = regexp.MustCompile(`^\s*(?:→|->)\s*([^\s()]+)`)
	defaultPattern = regexp.MustCompile(`(?i)\(\s*default\s*\)`)
)

// linkPattern matches Markdown links.
// NOTE: intentionally duplicated in internal/config/summary.go.
// Consolidating would add an unnatural dependency between i18n and config
// (neither package imports the other or pkg/utils for regex patterns).
var linkPattern = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

// maxLangsFileSize is the maximum size for LANGS.md to prevent resource exhaustion.
const maxLangsFileSize = 1 * 1024 * 1024 // 1 MB

// ParseLangsFile parses language definitions from LANGS.md.
// Entries are resolved relative to the directory holding LANGS.md.
func ParseLangsFile(path string) ([]LangDef, error) {
	root := filepath.Dir(path)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open LANGS.md: %w", err)
	}
	if info.Size() > maxLangsFileSize {
		return nil, fmt.Errorf("LANGS.md exceeds maximum size of %d bytes", maxLangsFileSize)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open LANGS.md: %w", err)
	}
	defer f.Close() //nolint:errcheck

	var langs []LangDef
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		loc := linkPattern.FindStringSubmatchIndex(line)
		if loc == nil {
			continue
		}

		name := strings.TrimSpace(line[loc[2]:loc[3]])
		dir := strings.TrimSpace(line[loc[4]:loc[5]])
		rest := line[loc[1]:]
		// Trim any trailing path separator (both forward and back slash for Windows).
		dir = strings.TrimRight(dir, "/\\")

		if name != "" && dir != "" {
			// Reject absolute paths and path traversal attempts.
			if filepath.IsAbs(dir) || strings.Contains(dir, "..") {
				return nil, fmt.Errorf("LANGS.md: directory %q contains path traversal or absolute path", dir)
			}
			resolved, err := languageDir(root, dir)
			if err != nil {
				return nil, err
			}
			lang := LangDef{Name: name, Dir: resolved, Path: resolved, Default: defaultPattern.MatchString(rest)}
			if m := publishPattern.FindStringSubmatch(rest); m != nil {
				if lang.Path, err = publishPath(m[1]); err != nil {
					return nil, err
				}
			}
			langs = append(langs, lang)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read LANGS.md: %w", err)
	}

	if len(langs) == 0 {
		return nil, errors.New("no language definitions found in LANGS.md")
	}

	if err := checkPublishing(langs); err != nil {
		return nil, err
	}
	return langs, nil
}

// publishPath reads the path an arrow publishes a language at.
func publishPath(target string) (string, error) {
	target = strings.TrimRight(target, "/\\")
	if target == "" {
		return RootDir, nil
	}
	if filepath.IsAbs(target) || strings.HasPrefix(target, "/") || strings.Contains(target, "..") || strings.ContainsAny(target, "\\?#") {
		return "", fmt.Errorf("LANGS.md: publish path %q must be a folder below the output, such as zh/", target)
	}
	return path.Clean(target), nil
}

// checkPublishing rejects layouts that would build two languages into one
// place, or point the output root at a language while another is there.
func checkPublishing(langs []LangDef) error {
	paths := map[string]string{}
	defaults := 0
	for _, lang := range langs {
		if other, taken := paths[lang.PublishedAt()]; taken {
			return fmt.Errorf("LANGS.md: %s and %s are both published at %s", other, lang.Name, displayPath(lang.PublishedAt()))
		}
		paths[lang.PublishedAt()] = lang.Name
		if lang.Default {
			defaults++
		}
	}
	if defaults > 1 {
		return errors.New("LANGS.md: mark one language (default), not several")
	}
	if defaults == 1 && PublishesRoot(langs) {
		return fmt.Errorf("LANGS.md: %s is published at the site root, so the root cannot open a (default) language; publish it in a folder, as in [%s](.) → zh/", paths[RootDir], paths[RootDir])
	}
	return nil
}

func displayPath(p string) string {
	if p == RootDir {
		return "the site root"
	}
	return p + "/"
}

// languageDir turns one LANGS.md link target into the language subdirectory
// the rest of the build expects.
//
// The manual has long shown "[English](en/README.md)" as an example, and a
// link to the language's landing page is the natural thing to write anyway.
// Taken literally that made the build try to treat a file as an output
// directory, so point-at-a-file entries are folded up to their directory.
// Only that rewrite is validated against the filesystem: a plain entry naming
// a directory that does not exist yet is left alone, so the caller still
// reports the missing language directory with its own message.
func languageDir(root, dir string) (string, error) {
	pointsAtFile := strings.EqualFold(filepath.Ext(dir), ".md")
	if !pointsAtFile {
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir))); err == nil && !info.IsDir() {
			pointsAtFile = true
		}
	}
	if !pointsAtFile {
		return path.Clean(filepath.ToSlash(dir)), nil
	}

	parent := path.Dir(filepath.ToSlash(dir))
	if parent != "." && parent != "/" {
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(parent))); err == nil && info.IsDir() {
			return parent, nil
		}
	}
	hint := "en"
	if parent != "." && parent != "/" {
		hint = parent
	}
	return "", fmt.Errorf("LANGS.md: entry %q must point at a language directory, e.g. [Name](%s/)", dir, hint)
}

// hasLangsFile reports whether LANGS.md exists in a directory.
func hasLangsFile(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "LANGS.md"))
	return err == nil
}
