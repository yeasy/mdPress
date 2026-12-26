package build

import (
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/variables"
	"github.com/yeasy/mdpress/pkg/utils"
	"golang.org/x/text/unicode/norm"
)

type WikiLinkResolver struct {
	config       *config.BookConfig
	current      string
	projectGraph bool
	notes        []string
	parser       *markdown.Parser
	headings     map[string][]markdown.HeadingInfo
	paths        map[string][]string
	names        map[string][]string
	partial      bool
}

// NewWikiLinkResolver resolves [[links]] between the chapters of cfg's book
// or, with projectGraph, between every note in its folder.
func NewWikiLinkResolver(cfg *config.BookConfig, projectGraph bool) *WikiLinkResolver {
	r := &WikiLinkResolver{config: cfg, projectGraph: projectGraph}
	if projectGraph {
		r.headings = make(map[string][]markdown.HeadingInfo)
	}
	return r
}

// Notes lists the project's notes, walking its folder. partial reports that
// the walk stopped early. Call it once.
func (r *WikiLinkResolver) Notes() (notes []string, partial bool) {
	r.indexNotes(nil)
	return r.notes, r.partial
}

// SetHeadings records the headings of a note, so links can name them.
func (r *WikiLinkResolver) SetHeadings(file string, headings []markdown.HeadingInfo) {
	r.headings[file] = headings
}

// ResolverFor returns the resolver of links written in the note file.
func (r *WikiLinkResolver) ResolverFor(file string) func(target string) (string, string) {
	r.current = file
	return r.resolve
}

func (r *WikiLinkResolver) resolve(target string) (string, string) {
	file, heading, hasHeading := strings.Cut(target, "#")
	file, heading = strings.TrimSpace(file), strings.TrimSpace(heading)
	path, reason := r.notePath(r.current, file)
	if reason != "" {
		return "", reason
	}

	ref := url.URL{}
	if hasHeading && heading != "" {
		id, reason := r.resolveHeading(path, heading)
		if id == "" {
			return "", reason
		}
		ref.Fragment = id
	}
	if !r.projectGraph && !r.config.IsFilePreview() {
		// Render an ordinary chapter-relative Markdown link. Each exporter can
		// then use its own page filenames, chapter IDs and anchor namespacing.
		relative, err := filepath.Rel(filepath.Dir(r.current), path)
		if err != nil {
			return "", r.message("Cannot resolve chapter path", "无法解析章节路径")
		}
		ref.Path = filepath.ToSlash(relative)
		// Published books replace the first H1 with the rendered chapter title.
		if headings := r.headings[path]; len(headings) > 0 && headings[0].Level == 1 && ref.Fragment == headings[0].ID {
			ref.Fragment = ""
		}
		return ref.String(), ""
	}
	if path != r.current {
		ref.Scheme, ref.Host, ref.Path = "mdpress-project", "file", "/"+path
	} else if ref.Fragment == "" {
		ref.Fragment = "main-content"
	}
	return ref.String(), ""
}

// notePath resolves the file independently from a link's section or label.
func (r *WikiLinkResolver) notePath(current, file string) (string, string) {
	if file == "" {
		return current, ""
	}

	local := filepath.FromSlash(file)
	isRelative := strings.HasPrefix(file, "./") || strings.HasPrefix(file, "../")
	if isRelative {
		local = filepath.Join(filepath.Dir(current), local)
	}
	if !filepath.IsLocal(local) || strings.Contains(file, "\\") {
		return "", r.message("Note is outside this folder", "笔记在当前文件夹之外")
	}
	if r.paths == nil {
		r.indexNotes(nil)
	}
	explicitPath := isRelative || strings.Contains(file, "/")
	matches := r.names[wikiKey(local)]
	if explicitPath {
		matches = r.paths[wikiKey(filepath.ToSlash(filepath.Clean(local)))]
	}
	switch {
	case len(matches) > 1:
		return "", r.message("Multiple notes match. Specify a path or extension.", "有多个同名笔记，请指定路径或扩展名。")
	case r.partial && (!explicitPath || len(matches) == 0):
		return "", r.message("Couldn’t check this link across the entire folder.", "无法在整个文件夹中核对这个链接。")
	case len(matches) == 0:
		return "", r.message("Note not found in this folder", "在当前文件夹中找不到这篇笔记")
	default:
		return matches[0], ""
	}
}

// NotesForMove collects notes in the open project and plans wiki references
// against both sets of names. A published chapter resolves its links within
// the book first, even when an unlisted file has the same name.
func NotesForMove(project string, cfg *config.BookConfig, move func(string) string) ([]string, bool, func(string, string) (string, error)) {
	prefix := ""
	if rel, err := filepath.Rel(project, cfg.BaseDir()); err == nil && rel != "." {
		prefix = filepath.ToSlash(rel) + "/"
	}
	chapters := make(map[string]bool)
	dirs := make(map[string]bool)
	published := &WikiLinkResolver{config: cfg, paths: make(map[string][]string), names: make(map[string][]string)}
	for _, chapter := range config.FlattenChapters(cfg.Chapters) {
		file, err := filepath.Rel(project, cfg.ResolvePath(chapter.File))
		if err != nil || !filepath.IsLocal(file) || chapter.File == "" {
			continue
		}
		name := filepath.ToSlash(file)
		published.addNote(name)
		chapters[name] = true
		for dir := filepath.Dir(file); dir != "." && !dirs[dir]; dir = filepath.Dir(dir) {
			dirs[dir] = true
		}
	}
	notes := config.DefaultConfig()
	notes.SetBaseDir(project)
	r := NewWikiLinkResolver(notes, true)
	r.indexNotes(func(dir string) bool {
		rel, err := filepath.Rel(project, dir)
		if err != nil || dirs[rel] {
			return false
		}
		// Never edit an independent book's examples as if they were notes
		// from the surrounding book.
		return utils.FileExists(filepath.Join(dir, "book.yaml")) || utils.FileExists(filepath.Join(dir, "SUMMARY.md"))
	})
	after := &WikiLinkResolver{config: r.config, paths: make(map[string][]string), names: make(map[string][]string)}
	for _, name := range r.notes {
		after.addNote(move(name))
	}
	return r.notes, r.partial, func(source, name string) (string, error) {
		old, reason := r.notePath(source, name)
		rooted := strings.Contains(name, "/") && !strings.HasPrefix(name, "./") && !strings.HasPrefix(name, "../")
		pathName := name
		if chapters[source] {
			// A GitBook or MkDocs content root may be below the project.
			// Explicit, non-relative paths start at that content root.
			if rooted {
				pathName = prefix + name
			}
			if file, why := published.notePath(source, pathName); why == "" {
				old, reason = file, ""
			} else {
				pathName = name
			}
		}
		if reason != "" {
			return name, nil // Don't guess what an unresolved link meant.
		}
		from, to := move(source), move(old)
		if path, _ := after.notePath(from, pathName); path == to {
			return name, nil
		}
		if strings.ContainsAny(to, "[]|#") {
			return "", fmt.Errorf("%q cannot be represented in a wiki link", to)
		}
		// Keep the spelling short when it still identifies one note.
		short := to
		if !config.IsChapterMarkdown(name) {
			short = strings.TrimSuffix(short, filepath.Ext(short))
		}
		if !strings.Contains(name, "/") {
			base := filepath.Base(short)
			if p, _ := after.notePath(from, base); p == to {
				return base, nil
			}
		} else if rooted {
			spelling := short
			if pathName != name {
				spelling = strings.TrimPrefix(short, prefix)
			}
			if p, _ := after.notePath(from, short); p == to && strings.Contains(spelling, "/") {
				return spelling, nil
			}
		}
		// An explicit relative path also disambiguates files with the same basename.
		rel, err := filepath.Rel(filepath.Dir(from), to)
		if err != nil {
			return "", err
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasPrefix(rel, "../") {
			rel = "./" + rel
		}
		if !config.IsChapterMarkdown(name) {
			stem := strings.TrimSuffix(rel, filepath.Ext(rel))
			if p, _ := after.notePath(from, stem); p == to {
				return stem, nil
			}
		}
		if p, _ := after.notePath(from, rel); p != to {
			return "", fmt.Errorf("ambiguous wiki link to %s", to)
		}
		return rel, nil
	}
}

func (r *WikiLinkResolver) message(english, chinese string) string {
	if strings.HasPrefix(strings.ToLower(r.config.Book.Language), "zh") {
		return chinese
	}
	return english
}

func wikiKey(value string) string {
	return strings.ToLower(norm.NFC.String(value))
}

func (r *WikiLinkResolver) indexNotes(skip func(string) bool) {
	r.paths, r.names = make(map[string][]string), make(map[string][]string)
	if !r.projectGraph && !r.config.IsFilePreview() {
		for _, chapter := range config.FlattenChapters(r.config.Chapters) {
			r.addNote(filepath.ToSlash(filepath.Clean(chapter.File)))
		}
		return
	}
	// The desktop sidebar also limits discovery so opening a home directory, for
	// example, cannot require indexing all of its files to follow a short link.
	const itemLimit = 80_000
	count := 0
	root := r.config.BaseDir()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			r.partial = true
			return nil
		}
		if path == root {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			switch name {
			case "_book", "node_modules", "vendor", "__MACOSX":
				return filepath.SkipDir
			}
			if strings.HasPrefix(name, ".") || (skip != nil && skip(path)) {
				return filepath.SkipDir
			}
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		count++
		if count > itemLimit {
			r.partial = true
			return filepath.SkipAll
		}
		ext := filepath.Ext(name)
		if !entry.Type().IsRegular() || (!strings.EqualFold(ext, ".md") && !strings.EqualFold(ext, ".markdown")) {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		r.addNote(relative)
		if r.projectGraph {
			r.notes = append(r.notes, relative)
		}
		return nil
	})
	r.partial = r.partial || err != nil
}

func (r *WikiLinkResolver) addNote(relative string) {
	ext := filepath.Ext(relative)
	for _, key := range []string{wikiKey(relative), wikiKey(strings.TrimSuffix(relative, ext))} {
		r.paths[key] = append(r.paths[key], relative)
		base := filepath.Base(key)
		r.names[base] = append(r.names[base], relative)
	}
}

// PublishedContent resolves the [[links]] of a chapter as the build
// publishes them, reporting each one it cannot resolve to warn.
func (r *WikiLinkResolver) PublishedContent(file, content string, warn func(string)) string {
	return r.publishedContent(file, content, warn)
}

// publishedContent leaves r alone, so chapters can be published at the same
// time once r knows the notes and the headings of every chapter.
func (r WikiLinkResolver) publishedContent(file, content string, warn func(string)) string {
	r.current = filepath.ToSlash(filepath.Clean(file))
	return markdown.ResolveWikiLinks(content, func(target string) (string, string) {
		href, reason := r.resolve(target)
		if reason != "" {
			warn(fmt.Sprintf("[[%s]]: %s", target, reason))
		}
		return href, reason
	})
}

func (r *WikiLinkResolver) resolveHeading(path, target string) (string, string) {
	available, found := r.headings[path]
	if !found && !r.projectGraph {
		if r.headings == nil {
			r.headings = make(map[string][]markdown.HeadingInfo)
		}
		if r.parser == nil {
			r.parser = markdown.NewParser(markdownParserOptions(r.config, chapterCodeTheme(r.config, nil))...)
		}
		content, err := readWikiHeadingSource(r.config.BaseDir(), path)
		if err == nil {
			expanded, _ := variables.ExpandWithUnknown(NormalizeLineEndings(content), r.config)
			available = r.parser.Headings(expanded)
		}
		r.headings[path] = available
	}
	parts := strings.Split(target, "#")
	for i := range parts {
		parts[i] = wikiKey(strings.TrimSpace(parts[i]))
	}
	var ancestry []markdown.HeadingInfo
	var match, idMatch string
	for _, h := range available {
		for len(ancestry) > 0 && ancestry[len(ancestry)-1].Level >= h.Level {
			ancestry = ancestry[:len(ancestry)-1]
		}
		ancestry = append(ancestry, h)
		if len(parts) == 1 && h.ID == target {
			idMatch = h.ID
		}
		if h.ID == "" || len(ancestry) < len(parts) {
			continue
		}
		matches := true
		for i, step := range ancestry[len(ancestry)-len(parts):] {
			if wikiKey(step.Text) != parts[i] {
				matches = false
				break
			}
		}
		if matches {
			if match != "" {
				return "", r.message("Multiple headings match. Include a parent heading.", "有多个同名标题，请同时指定上一级标题。")
			}
			match = h.ID
		}
	}
	if match != "" {
		return match, ""
	}
	if idMatch != "" {
		return idMatch, ""
	}
	return "", r.message("Heading not found in the linked note", "在链接的笔记中找不到这个标题")
}

func readWikiHeadingSource(root, path string) ([]byte, error) {
	source, err := os.OpenInRoot(root, filepath.FromSlash(path))
	if err != nil {
		return nil, err
	}
	defer source.Close() //nolint:errcheck
	info, err := source.Stat()
	if err != nil {
		return nil, err
	}
	const maxNoteSize = 100 * 1024 * 1024
	if !info.Mode().IsRegular() || info.Size() > maxNoteSize {
		return nil, fs.ErrInvalid
	}
	content, err := io.ReadAll(io.LimitReader(source, maxNoteSize+1))
	if err == nil && len(content) > maxNoteSize {
		return nil, fs.ErrInvalid
	}
	return content, err
}

// Bare image names resolve next to the note and then at the project root.
// Explicit vault paths are rooted there. No directory outside the project is searched.
func resolveWikiImage(root, note, image string) string {
	local := filepath.FromSlash(image)
	if filepath.IsAbs(local) || filepath.VolumeName(local) != "" {
		return ""
	}
	noteDir := filepath.Dir(filepath.FromSlash(note))
	candidates := []string{local}
	if strings.HasPrefix(image, "./") || strings.HasPrefix(image, "../") {
		candidates = []string{filepath.Join(noteDir, local)}
	} else if !strings.Contains(image, "/") {
		candidates = []string{filepath.Join(noteDir, local), local}
	}
	for _, candidate := range candidates {
		file, err := utils.SafeJoin(root, candidate)
		if err != nil || !filepath.IsLocal(candidate) {
			continue
		}
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			continue
		}
		relative, err := filepath.Rel(noteDir, candidate)
		if err == nil {
			ref := url.URL{Path: filepath.ToSlash(relative)}
			return ref.String()
		}
	}
	return ""
}
