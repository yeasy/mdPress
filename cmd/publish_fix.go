package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/server"
	"gopkg.in/yaml.v3"
)

// The publish check offers a fix only when the edit is certain: one place in
// the source to change and at most a few plausible targets, each shown to
// the author before it is applied. Anything vaguer stays a plain report.
const (
	publishFixFileLimit = 4 << 20
	publishFixChoices   = 3
	// A project larger than this is not searched for a missing image.
	publishFixWalkLimit = 20000
)

// publishFixer plans fixes against the project's files as they are now.
type publishFixer struct {
	cfg        *config.BookConfig
	root       *os.Root
	configFile string            // book.yaml relative to the project, or ""
	files      map[string][]byte // contents read so far; nil when unreadable
	assets     map[string][]string
	chapters   []string
}

func newPublishFixer(cfg *config.BookConfig, configPath string) (*publishFixer, error) {
	root, err := os.OpenRoot(cfg.BaseDir())
	if err != nil {
		return nil, err
	}
	f := &publishFixer{cfg: cfg, root: root, files: map[string][]byte{}}
	if ext := strings.ToLower(filepath.Ext(configPath)); ext == ".yaml" || ext == ".yml" {
		if rel := projectRelativePath(cfg.BaseDir(), cfg.BaseDir(), configPath); rel != "" {
			f.configFile = filepath.ToSlash(rel)
		}
	}
	for _, ch := range config.FlattenChapters(cfg.Chapters) {
		f.chapters = append(f.chapters, linkrewrite.NormalizePath(ch.File))
	}
	return f, nil
}

func (f *publishFixer) Close() { _ = f.root.Close() }

func (f *publishFixer) read(file string) []byte {
	content, seen := f.files[file]
	if !seen {
		if data, ok := readGraphNote(f.root, file, publishFixFileLimit); ok && utf8.Valid(data) {
			content = data
		}
		f.files[file] = content
	}
	return content
}

// propose returns the fixes for one check result, or nil.
func (f *publishFixer) propose(result validateResult) []server.PublishFix {
	var fixes []server.PublishFix
	replace := func(file string, line int, from string, choices []string) {
		for _, to := range choices {
			if fix, ok := f.replaceFix(file, line, from, to); ok {
				fixes = append(fixes, fix)
			}
		}
	}
	switch result.kind {
	case "missing-image":
		replace(result.file, result.line, result.ref, f.imageChoices(result.file, result.ref))
	case "link-target":
		replace(result.file, result.line, result.ref, f.chapterChoices(result.file, result.ref, result.target))
	case "link-anchor":
		base, _, ok := strings.Cut(result.ref, "#")
		if !ok {
			return nil
		}
		var choices []string
		for _, id := range result.suggestions {
			choices = append(choices, base+"#"+id)
		}
		replace(result.file, result.line, result.ref, choices)
	case "unknown-config-key":
		if f.configFile != "" && len(result.suggestions) == 1 {
			if fix, ok := f.keyFix(result.line, result.ref, result.suggestions[0]); ok {
				fixes = append(fixes, fix)
			}
		}
	case "missing-author":
		if content := f.read(f.configFile); f.configFile != "" && content != nil {
			if _, err := insertBookAuthor(content, "x"); err == nil {
				fixes = append(fixes, f.fix(server.PublishFix{File: f.configFile, Input: "author"}, content))
			}
		}
	}
	return fixes
}

// fix stamps a planned edit with an ID that also covers the file content, so
// an edit planned against older text can never be applied to newer text.
func (f *publishFixer) fix(fix server.PublishFix, content []byte) server.PublishFix {
	revision := sha256.Sum256(content)
	sum := sha256.Sum256([]byte(strings.Join([]string{
		fix.File, strconv.Itoa(fix.Line), fix.From, fix.To, fix.Input, hex.EncodeToString(revision[:]),
	}, "\x00")))
	fix.ID = hex.EncodeToString(sum[:12])
	return fix
}

func (f *publishFixer) replaceFix(file string, line int, from, to string) (server.PublishFix, bool) {
	content := f.read(filepath.ToSlash(file))
	if content == nil || from == "" || to == "" || from == to {
		return server.PublishFix{}, false
	}
	if _, ok := replaceReference(content, line, from, to); !ok {
		return server.PublishFix{}, false
	}
	return f.fix(server.PublishFix{File: filepath.ToSlash(file), Line: line, From: from, To: to}, content), true
}

// replaceReference replaces the one link or image destination from on the
// given 1-based line. A destination sits between delimiters such as "(" and
// ")" or quotes; text that merely contains the same characters is left
// alone, and a line with two such destinations is not touched at all.
func replaceReference(content []byte, line int, from, to string) ([]byte, bool) {
	start, end, ok := lineBounds(content, line)
	if !ok {
		return nil, false
	}
	text := string(content[start:end])
	at := -1
	for i := 0; ; {
		j := strings.Index(text[i:], from)
		if j < 0 {
			break
		}
		j += i
		var before, after byte
		if j > 0 {
			before = text[j-1]
		}
		if k := j + len(from); k < len(text) {
			after = text[k]
		}
		if strings.IndexByte("(<\"'", before) >= 0 && (after == 0 || strings.IndexByte(")>\"' \t#\r", after) >= 0) {
			if at >= 0 {
				return nil, false
			}
			at = j
		}
		i = j + 1
	}
	if at < 0 {
		return nil, false
	}
	var out bytes.Buffer
	out.Write(content[:start+at])
	out.WriteString(to)
	out.Write(content[start+at+len(from):])
	return out.Bytes(), true
}

// lineBounds returns the byte range of a 1-based line, without its ending.
func lineBounds(content []byte, line int) (int, int, bool) {
	if line < 1 {
		return 0, 0, false
	}
	start := 0
	for n := 1; n < line; n++ {
		i := bytes.IndexByte(content[start:], '\n')
		if i < 0 {
			return 0, 0, false
		}
		start += i + 1
	}
	end := len(content)
	if i := bytes.IndexByte(content[start:], '\n'); i >= 0 {
		end = start + i
	}
	return start, end, true
}

// imageChoices finds project files with the missing image's name, nearest
// first, as paths relative to the chapter.
func (f *publishFixer) imageChoices(chapter, ref string) []string {
	if ref == "" || strings.Contains(ref, "://") {
		return nil
	}
	if f.assets == nil {
		f.assets = map[string][]string{}
		seen := 0
		base := f.cfg.BaseDir()
		_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil || seen > publishFixWalkLimit {
				return filepath.SkipDir
			}
			seen++
			name := d.Name()
			if d.IsDir() {
				if p != base && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
					name == "node_modules" || name == "vendor" || name == "dist") {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				if rel, err := filepath.Rel(base, p); err == nil {
					key := strings.ToLower(name)
					f.assets[key] = append(f.assets[key], filepath.ToSlash(rel))
				}
			}
			return nil
		})
	}
	found := f.assets[strings.ToLower(path.Base(filepath.ToSlash(ref)))]
	if len(found) == 0 || len(found) > publishFixChoices {
		return nil
	}
	dir := path.Dir(filepath.ToSlash(chapter))
	var choices []string
	for _, file := range found {
		rel, err := filepath.Rel(filepath.FromSlash(dir), filepath.FromSlash(file))
		if err == nil && filepath.ToSlash(rel) != ref {
			choices = append(choices, filepath.ToSlash(rel))
		}
	}
	return choices
}

// chapterChoices finds chapters a link to a missing file most likely meant:
// one with the same name elsewhere in the book, or a near spelling. A link
// to a file that exists but is not in the book is left to the outline fix.
func (f *publishFixer) chapterChoices(source, ref, target string) []string {
	if ref == "" || target == "" {
		return nil
	}
	if _, err := f.root.Lstat(filepath.FromSlash(target)); err == nil {
		return nil
	}
	name := strings.ToLower(path.Base(target))
	var matches []string
	for _, ch := range f.chapters {
		if strings.ToLower(path.Base(ch)) == name {
			matches = append(matches, ch)
		}
	}
	if len(matches) == 0 {
		names := make([]string, 0, len(f.chapters))
		for _, ch := range f.chapters {
			names = append(names, strings.ToLower(path.Base(ch)))
		}
		near := config.ClosestStrings(name, names, 2, publishFixChoices)
		for _, ch := range f.chapters {
			if slices.Contains(near, strings.ToLower(path.Base(ch))) {
				matches = append(matches, ch)
			}
		}
	}
	if len(matches) > publishFixChoices {
		return nil
	}
	dir := path.Dir(linkrewrite.NormalizePath(source))
	var choices []string
	for _, ch := range matches {
		if rel, err := filepath.Rel(filepath.FromSlash(dir), filepath.FromSlash(ch)); err == nil {
			choices = append(choices, filepath.ToSlash(rel))
		}
	}
	return choices
}

// keyFix renames a misspelled book.yaml key written on its own line.
func (f *publishFixer) keyFix(line int, from, to string) (server.PublishFix, bool) {
	content := f.read(f.configFile)
	if content == nil {
		return server.PublishFix{}, false
	}
	renamed, ok := renameYAMLKey(content, line, from, to)
	// The ignored value takes effect under its new name; offer the rename
	// only if the book still loads with it.
	if !ok || !configLoads(filepath.Join(f.cfg.BaseDir(), filepath.FromSlash(path.Dir(f.configFile))), renamed) {
		return server.PublishFix{}, false
	}
	return f.fix(server.PublishFix{File: f.configFile, Line: line, From: from, To: to}, content), true
}

// configLoads reports whether content loads as a book.yaml in dir, where its
// relative paths and project themes resolve. The trial copy has a hidden
// name without an extension, so the preview's file watcher ignores it.
func configLoads(dir string, content []byte) bool {
	trial, err := os.CreateTemp(dir, ".mdpress-tmp-config-*")
	if err != nil {
		return false
	}
	defer os.Remove(trial.Name()) //nolint:errcheck
	_, err = trial.Write(content)
	if closeErr := trial.Close(); err != nil || closeErr != nil {
		return false
	}
	_, err = config.Load(trial.Name())
	return err == nil
}

func renameYAMLKey(content []byte, line int, from, to string) ([]byte, bool) {
	start, end, ok := lineBounds(content, line)
	if !ok {
		return nil, false
	}
	text := string(content[start:end])
	indent := len(text) - len(strings.TrimLeft(text, " -"))
	rest := text[indent:]
	for _, quote := range []string{"", `"`, "'"} {
		key := quote + from + quote
		if strings.HasPrefix(rest, key) && strings.HasPrefix(strings.TrimLeft(rest[len(key):], " \t"), ":") {
			var out bytes.Buffer
			out.Write(content[:start+indent])
			out.WriteString(quote + to + quote)
			out.Write(content[start+indent+len(key):])
			return out.Bytes(), true
		}
	}
	return nil, false
}

// insertBookAuthor adds book.author to a book.yaml whose book section is a
// block mapping, as the first entry of that section.
func insertBookAuthor(content []byte, author string) ([]byte, error) {
	author = strings.TrimSpace(author)
	if author == "" || utf8.RuneCountInString(author) > 200 || strings.ContainsFunc(author, unicode.IsControl) {
		return nil, server.ErrPublishFixValue
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("book.yaml has no settings to add to")
	}
	top := doc.Content[0]
	var book *yaml.Node
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value == "book" {
			book = top.Content[i+1]
		}
	}
	if book == nil || book.Kind != yaml.MappingNode || book.Style&yaml.FlowStyle != 0 || len(book.Content) == 0 {
		return nil, errors.New("book.yaml has no book section to add the author to")
	}
	for i := 0; i < len(book.Content); i += 2 {
		if book.Content[i].Value == "author" {
			return nil, errors.New("book.yaml already sets book.author")
		}
	}
	first := book.Content[0]
	start, _, ok := lineBounds(content, first.Line)
	if !ok || first.Column < 1 {
		return nil, errors.New("book.yaml could not be read")
	}
	value, err := yaml.Marshal(author)
	if err != nil {
		return nil, err
	}
	scalar := strings.TrimSuffix(string(value), "\n")
	if strings.Contains(scalar, "\n") {
		return nil, server.ErrPublishFixValue
	}
	eol := "\n"
	if bytes.Contains(content, []byte("\r\n")) {
		eol = "\r\n"
	}
	entry := strings.Repeat(" ", first.Column-1) + "author: " + scalar + eol
	var out bytes.Buffer
	out.Write(content[:start])
	out.WriteString(entry)
	out.Write(content[start:])
	return out.Bytes(), nil
}

// applyPublishFix runs the check again and makes the fix with this ID, if the
// check still proposes it.
func applyPublishFix(ctx context.Context, cfg *config.BookConfig, configPath, id, value string) error {
	issues, err := collectPublishIssues(ctx, cfg, configPath)
	if err != nil {
		return err
	}
	var fix *server.PublishFix
	for _, issue := range issues {
		for i := range issue.Fixes {
			if issue.Fixes[i].ID == id {
				fix = &issue.Fixes[i]
			}
		}
	}
	if fix == nil {
		return server.ErrPublishFixStale
	}
	root, err := os.OpenRoot(cfg.BaseDir())
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck
	before, ok := readGraphNote(root, fix.File, publishFixFileLimit)
	if !ok {
		return server.ErrPublishFixStale
	}
	var after []byte
	switch {
	case fix.Input == "author":
		if after, err = insertBookAuthor(before, value); err != nil {
			return err
		}
	case fix.Input != "":
		return server.ErrPublishFixStale
	case strings.HasSuffix(strings.ToLower(fix.File), ".yaml") || strings.HasSuffix(strings.ToLower(fix.File), ".yml"):
		if after, ok = renameYAMLKey(before, fix.Line, fix.From, fix.To); !ok {
			return server.ErrPublishFixStale
		}
	default:
		if after, ok = replaceReference(before, fix.Line, fix.From, fix.To); !ok {
			return server.ErrPublishFixStale
		}
	}
	if err := carryOutRename(root, []moveChange{{file: fix.File, before: before, after: after}}, nil); errors.Is(err, errMoveConflict) {
		return server.ErrPublishFixStale
	} else if err != nil {
		return err
	}
	return nil
}
