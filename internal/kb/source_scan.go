package kb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// WalkSources visits regular source files in folder, using slash-separated,
// relative paths. The caller decides how to handle oversized or unreadable files.
func WalkSources(ctx context.Context, folder string, visit func(rel string, info fs.FileInfo) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer root.Close()
	return walkSources(ctx, root, visit)
}

func walkSources(ctx context.Context, root *os.Root, visit func(string, fs.FileInfo) error) error {
	rules, err := sourceIgnoreRules(root)
	if err != nil {
		return err
	}
	return fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if rel == "." || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if !rules.allowsEntry(rel, d.IsDir()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		return visit(rel, info)
	})
}

// SourceFilterFor loads a snapshot of the source rules for checking stored,
// slash-separated file paths. It does not check existence or follow symlinks.
func SourceFilterFor(folder string) (func(rel string) bool, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	rules, err := sourceIgnoreRules(root)
	if err != nil {
		return nil, err
	}
	return func(rel string) bool {
		if !fs.ValidPath(rel) || strings.Contains(rel, "\\") || !filepath.IsLocal(filepath.FromSlash(rel)) {
			return false
		}
		for i := range rel {
			if rel[i] == '/' && !rules.allowsEntry(rel[:i], true) {
				return false
			}
		}
		return rules.allowsEntry(rel, false)
	}, nil
}

func (rules sourceRules) allowsEntry(rel string, dir bool) bool {
	name := path.Base(rel)
	if strings.HasPrefix(name, ".") || strings.Contains(name, "\\") {
		return false
	}
	if dir {
		// The Mac scanner skips application and document packages. Avoid
		// treating files inside these bundles as independent sources.
		switch strings.ToLower(path.Ext(name)) {
		case ".app", ".bundle", ".framework", ".photoslibrary", ".rtfd", ".pages", ".numbers", ".key", ".xcodeproj", ".xcworkspace":
			return false
		}
		return !defaultExcludedDirs[name] && !rules.ignored(rel, true)
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown", ".txt", ".pdf", ".epub", ".html", ".htm", ".xhtml", ".docx", ".rtf":
		return !isSensitiveFileName(name) && !strings.Contains(strings.ToLower(name), ".keychain") &&
			!rules.ignored(rel, false)
	default:
		return false
	}
}

// Match the Mac app's KnowledgeIgnoreRules. A slash anchors a glob at the
// folder root. Bare names match at any depth. The last matching rule wins.
type sourceRule struct {
	pattern *regexp.Regexp
	dirOnly bool
	negated bool
}

type sourceRules []sourceRule

var globWildcards = strings.NewReplacer(
	"\\*\\*/", "(?:.*/)?", "\\*\\*", ".*", "\\*", "[^/]*", "\\?", "[^/]",
)

func sourceIgnoreRules(root *os.Root) (sourceRules, error) {
	const name = ".mdpressignore"
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes || !utf8.Valid(data) {
		return nil, fmt.Errorf("%s must be UTF-8 and at most 1 MiB", name)
	}

	var rules sourceRules
	for line := range strings.Lines(strings.TrimPrefix(string(data), "\uFEFF")) {
		glob := strings.TrimSpace(line)
		if glob == "" || strings.HasPrefix(glob, "#") {
			continue
		}
		glob, negated := strings.CutPrefix(glob, "!")
		dirOnly := strings.HasSuffix(glob, "/")
		glob = strings.TrimRight(glob, "/")
		if glob == "" {
			continue
		}
		prefix := "^(?:.*/)?"
		if strings.Contains(glob, "/") {
			prefix = "^"
			glob = strings.TrimPrefix(glob, "/")
		}
		if len(rules) >= 4096 {
			return nil, fmt.Errorf("%s exceeds 4096 rules", name)
		}
		pattern, err := regexp.Compile("(?s)" + prefix + globWildcards.Replace(regexp.QuoteMeta(glob)) + "$")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		rules = append(rules, sourceRule{pattern, dirOnly, negated})
	}
	return rules, nil
}

func (rules sourceRules) ignored(rel string, dir bool) bool {
	for i := len(rules) - 1; i >= 0; i-- {
		rule := rules[i]
		if (!rule.dirOnly || dir) && rule.pattern.MatchString(rel) {
			return !rule.negated
		}
	}
	return false
}
