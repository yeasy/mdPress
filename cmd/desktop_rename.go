package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
)

type chapterRenameRequest struct {
	// File is the chapter's Markdown source, relative to the project.
	File  string `json:"file"`
	Title string `json:"title"`
}

type chapterRenameResult struct {
	// File is where the chapter's source is after the rename.
	File    string        `json:"file"`
	Title   string        `json:"title"`
	Renamed []renamedPath `json:"renamed"`
}

type renamedPath struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// renameChapter retitles a chapter in SUMMARY.md. A file or folder named
// after the old title — "Title.md", or "07_Title/" holding "Title.md" — is
// renamed to match, and links to it from the project's notes follow it.
func renameChapter(ctx context.Context, project string, cfg *config.BookConfig, outline string, request chapterRenameRequest) (*chapterRenameResult, error) {
	title := strings.TrimSpace(request.Title)
	if title == "" || strings.ContainsFunc(title, unicode.IsControl) {
		return nil, errors.New("enter a title on one line")
	}
	if cfg.SummaryFile == "" || outline == "" || projectRelativePath(project, project, cfg.SummaryFile) != outline {
		return nil, errors.New("only chapters listed in SUMMARY.md can be renamed here")
	}
	file := path.Clean(request.File)
	if !movableMarkdownPath(file) {
		return nil, errors.New("choose a Markdown chapter inside this project")
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close() //nolint:errcheck
	summary, ok := readGraphNote(root, outline, 2<<20)
	if !ok {
		return nil, errors.New("SUMMARY.md must be a readable text file of at most 2 MiB")
	}
	summaryDir := path.Dir(outline)
	entries, err := config.SummaryEntries(summary, filepath.Join(project, filepath.FromSlash(summaryDir)))
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(entries, func(entry config.SummaryEntry) bool {
		return path.Join(summaryDir, entry.Chapter) == file
	})
	if index < 0 {
		return nil, errors.New("this chapter isn’t listed in SUMMARY.md")
	}
	entry := entries[index]
	result := &chapterRenameResult{File: file, Title: title, Renamed: []renamedPath{}}
	if title == entry.Title {
		return result, nil
	}

	// Plan the renames on disk: the linked item when it carries the title,
	// and a post inside a folder named after the folder.
	item := path.Join(summaryDir, strings.TrimSuffix(entry.Destination, "/"))
	var itemTo, postTo string
	if config.IsSummaryFolderLink(entry.Destination) {
		if path.Base(item) == entry.Title {
			itemTo = path.Join(path.Dir(item), title)
			post := path.Base(file)
			stem := strings.TrimSuffix(post, path.Ext(post))
			name := config.TrimChapterNumber(title)
			if path.Dir(file) == item && strings.EqualFold(stem, config.TrimChapterNumber(entry.Title)) && name != "" && name != stem {
				postTo = path.Join(itemTo, name+path.Ext(post))
			}
		}
	} else if strings.TrimSuffix(path.Base(item), path.Ext(item)) == entry.Title {
		itemTo = path.Join(path.Dir(item), title+path.Ext(item))
	}
	if itemTo != "" {
		result.Renamed = append(result.Renamed, renamedPath{From: item, To: itemTo})
	}
	if postTo != "" {
		// The post is renamed inside the folder's new name.
		result.Renamed = append(result.Renamed, renamedPath{From: path.Join(itemTo, path.Base(file)), To: postTo})
	}
	for _, rename := range result.Renamed {
		name := path.Base(rename.To)
		if strings.HasPrefix(name, ".") || strings.ContainsAny(title, "/\\:") || len(name) > 255 {
			return nil, fmt.Errorf("“%s” can’t be used as a file name: it must not start with a dot or contain a slash, backslash or colon", title)
		}
		if !filepath.IsLocal(filepath.FromSlash(rename.To)) {
			return nil, errors.New("keep the chapter inside this project")
		}
	}
	if itemTo != "" {
		source, err := root.Lstat(item)
		if err != nil || !source.Mode().IsRegular() && !source.IsDir() {
			return nil, errors.New("the chapter’s file has moved; refresh the book and try again")
		}
		if existing, err := root.Lstat(itemTo); err == nil {
			if !strings.EqualFold(item, itemTo) || !os.SameFile(source, existing) {
				return nil, fmt.Errorf("“%s” already exists", path.Base(itemTo))
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if postTo != "" {
		if _, err := root.Lstat(path.Join(item, path.Base(postTo))); err == nil && !strings.EqualFold(path.Base(file), path.Base(postTo)) {
			return nil, fmt.Errorf("“%s” already exists", path.Base(postTo))
		}
	}
	relocate := func(name string) string {
		switch {
		case postTo != "" && name == file:
			return postTo
		case itemTo != "" && name == item:
			return itemTo
		case itemTo != "" && strings.HasPrefix(name, item+"/"):
			return itemTo + strings.TrimPrefix(name, item)
		}
		return name
	}
	result.File = relocate(file)

	changes, err := renameReferences(ctx, root, cfg, outline, relocate, len(result.Renamed) > 0)
	if err != nil {
		return nil, err
	}
	// Change the entry's title last; reference edits keep every line in place.
	at := slices.IndexFunc(changes, func(change moveChange) bool { return change.file == outline })
	if at < 0 {
		changes = append(changes, moveChange{file: outline, before: summary, after: summary})
		at = len(changes) - 1
	}
	retitled, err := config.RetitleSummaryEntry(changes[at].after, entry.Line, title)
	if err != nil {
		return nil, fmt.Errorf("update %s directly: %w", outline, err)
	}
	changes[at].after = retitled
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := carryOutRename(root, changes, result.Renamed); err != nil {
		return nil, err
	}
	return result, nil
}

// renameReferences rewrites the relative links of the project's notes and
// outline that point into renamed paths.
func renameReferences(ctx context.Context, root *os.Root, cfg *config.BookConfig, outline string, relocate func(string) string, moves bool) ([]moveChange, error) {
	if !moves {
		return nil, nil
	}
	notes, partial, movedWiki := build.NotesForMove(root.Name(), cfg, relocate)
	if partial {
		return nil, errors.New("the project has too many files to update its links safely")
	}
	files := slices.Clone(notes)
	if !slices.Contains(files, outline) {
		files = append(files, outline)
	}
	parser := markdown.NewParser(markdown.WithAllowHTML(true), markdown.WithWikiLinks())
	const fileLimit, maximumFile = 2_000, 2 << 20
	if len(files) > fileLimit {
		return nil, errors.New("the project has too many files to update its links safely")
	}
	remaining := 32 << 20
	var changes []moveChange
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, ok := readGraphNote(root, file, min(remaining, maximumFile))
		if !ok {
			if info, err := root.Lstat(file); err == nil && info.Mode().IsRegular() {
				return nil, fmt.Errorf("couldn’t check the links in %s", file)
			}
			continue
		}
		remaining -= len(data)
		links := parser.MoveReferences(build.NormalizeLineEndings(data))
		expected := slices.Clone(links)
		var references []moveReference
		for i, link := range links {
			if replacement := renamedLinkDestination(file, link.Destination, relocate); replacement != "" {
				references = append(references, moveReference{File: file, Line: link.Line, Before: link.Destination, After: replacement})
				expected[i].Destination = replacement
			}
		}
		updated, err := rewriteMoveReferences(data, references)
		if err == nil {
			updated, err = parser.RewriteWikiPaths(updated, func(_ int, name string) (string, error) { return movedWiki(file, name) })
		}
		if err == nil && bytes.Equal(data, updated) {
			continue
		}
		if err != nil || !slices.Equal(parser.MoveReferences(build.NormalizeLineEndings(updated)), expected) {
			return nil, fmt.Errorf("some links in %s couldn’t be updated safely; edit them before renaming", file)
		}
		changes = append(changes, moveChange{file: file, before: data, after: updated})
	}
	return changes, nil
}

func renamedLinkDestination(file, original string, relocate func(string) string) string {
	ref, err := url.Parse(original)
	if err != nil || ref.IsAbs() || ref.Host != "" || ref.Path == "" || strings.HasPrefix(ref.Path, "/") {
		return ""
	}
	target := path.Join(path.Dir(file), ref.Path)
	if !filepath.IsLocal(filepath.FromSlash(target)) {
		return ""
	}
	moved, from := relocate(target), relocate(file)
	if path.Join(path.Dir(from), ref.Path) == moved {
		return ""
	}
	relative, err := filepath.Rel(filepath.FromSlash(path.Dir(from)), filepath.FromSlash(moved))
	if err != nil {
		return ""
	}
	folder := strings.HasSuffix(ref.Path, "/")
	ref.Path = filepath.ToSlash(relative)
	if folder {
		ref.Path += "/"
	}
	ref.RawPath = ""
	ref.RawPath = strings.NewReplacer("(", "%28", ")", "%29").Replace(ref.EscapedPath())
	return ref.String()
}

// carryOutRename writes the changed files, then renames the chapter's file
// or folder. It puts everything back if a step fails.
func carryOutRename(root *os.Root, changes []moveChange, renames []renamedPath) (renameErr error) {
	modes := make(map[string]os.FileMode)
	for _, change := range changes {
		info, err := root.Lstat(change.file)
		if err != nil || !info.Mode().IsRegular() || checkMoveBytes(root, change.file, change.before) != nil {
			return errMoveConflict
		}
		modes[change.file] = info.Mode()
	}
	var applied []moveChange
	var done []renamedPath
	defer func() {
		if renameErr == nil {
			return
		}
		for _, rename := range slices.Backward(done) {
			if err := root.Rename(rename.To, rename.From); err != nil {
				renameErr = errors.Join(renameErr, fmt.Errorf("couldn’t restore %s: %w", rename.From, err))
			}
		}
		for _, change := range slices.Backward(applied) {
			change.before, change.after = change.after, change.before
			if err := replaceMoveBytes(root, change, modes[change.file]); err != nil {
				renameErr = errors.Join(renameErr, fmt.Errorf("couldn’t restore %s: %w", change.file, err))
			}
		}
	}()
	for _, change := range changes {
		if bytes.Equal(change.before, change.after) {
			continue
		}
		if err := replaceMoveBytes(root, change, modes[change.file]); err != nil {
			return err
		}
		applied = append(applied, change)
	}
	for _, rename := range renames {
		if !strings.EqualFold(rename.From, rename.To) {
			if _, err := root.Lstat(rename.To); err == nil {
				return fmt.Errorf("“%s” already exists", path.Base(rename.To))
			}
		}
		if err := root.Rename(rename.From, rename.To); err != nil {
			return err
		}
		done = append(done, rename)
	}
	return nil
}
