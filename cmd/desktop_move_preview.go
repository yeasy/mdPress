package cmd

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
)

type manuscriptMoveRequest struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Digest string `json:"digest,omitempty"`
}

type moveReference struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type moveOutline struct {
	File   string `json:"file"`
	Before string `json:"before"`
	After  string `json:"after,omitempty"`
}

type manuscriptMovePreview struct {
	From       string          `json:"from"`
	To         string          `json:"to"`
	References []moveReference `json:"references"`
	Outline    *moveOutline    `json:"outline,omitempty"`
	Partial    bool            `json:"partial,omitempty"`
	Digest     string          `json:"digest,omitempty"`
	ApplyError string          `json:"applyError,omitempty"`
	changes    []moveChange
}

func previewManuscriptMove(ctx context.Context, directory string, cfg *config.BookConfig, outline string, request manuscriptMoveRequest) (*manuscriptMovePreview, error) {
	from, to := path.Clean(request.From), path.Clean(request.To)
	if !movableMarkdownPath(from) || !movableMarkdownPath(to) || from == to {
		return nil, errors.New("choose two different Markdown paths inside this project")
	}
	if from == outline || to == outline {
		return nil, errors.New("the active chapter list cannot be moved or replaced here")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close() //nolint:errcheck
	source, err := root.Lstat(from)
	if err != nil || !source.Mode().IsRegular() {
		return nil, errors.New("choose an existing Markdown file inside this project")
	}
	if destination, err := root.Lstat(to); err == nil {
		if !caseOnlyMove(root, from, to, source, destination) {
			return nil, errors.New("a file already exists at the proposed destination")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	result := &manuscriptMovePreview{From: from, To: to, References: []moveReference{}}
	if outline != "" {
		for _, chapter := range config.FlattenChapters(cfg.Chapters) {
			if projectRelativePath(directory, cfg.BaseDir(), chapter.File) != from {
				continue
			}
			target := filepath.Join(directory, to)
			fromBase := cfg.BaseDir()
			if strings.EqualFold(path.Ext(outline), ".md") {
				fromBase = filepath.Join(directory, path.Dir(outline))
			}
			previous, _ := filepath.Rel(fromBase, filepath.Join(directory, from))
			var replacement string
			if projectRelativePath(cfg.BaseDir(), directory, target) != "" {
				// A nested SUMMARY can legitimately link to another directory
				// inside the book using a relative path with parent segments.
				replacement, _ = filepath.Rel(fromBase, target)
			}
			result.Outline = &moveOutline{File: outline, Before: filepath.ToSlash(previous), After: filepath.ToSlash(replacement)}
			break
		}
	}

	// Reuse the project note enumeration and the publishing AST rather than
	// interpreting example links inside code or guessing raw line syntax.
	notes, partial, movedWiki := build.NotesForMove(directory, cfg, func(file string) string {
		if file == from {
			return to
		}
		return file
	})
	files := make([]string, 1, len(notes)+2)
	files[0] = from
	for _, file := range notes {
		if file != from {
			files = append(files, file)
		}
	}
	if strings.EqualFold(path.Ext(outline), ".md") && !slices.Contains(files, outline) {
		files = append(files, outline)
	}
	parser := markdown.NewParser(markdown.WithAllowHTML(true), markdown.WithWikiLinks())
	const fileLimit, maximumFile, referenceLimit = 2_000, 2 << 20, 2_000
	remaining := 32 << 20
	result.Partial = partial
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if i == fileLimit || remaining == 0 {
			result.Partial = true
			break
		}
		data, ok := readGraphNote(root, file, min(remaining, maximumFile))
		if !ok {
			result.Partial = true
			continue
		}
		remaining -= len(data)
		links := parser.MoveReferences(build.NormalizeLineEndings(data))
		affected := len(result.References)
		expected := slices.Clone(links)
		for i, link := range links {
			if replacement := movedLinkDestination(root, file, from, to, link.Destination); replacement != "" {
				if len(result.References) == referenceLimit {
					result.Partial = true
					return result, nil
				}
				result.References = append(result.References, moveReference{File: file, Line: link.Line, Before: link.Destination, After: replacement})
				expected[i].Destination = replacement
			}
		}
		updated, err := rewriteMoveReferences(data, result.References[affected:])
		if err == nil {
			updated, err = parser.RewriteWikiPaths(updated, func(line int, name string) (string, error) {
				replacement, err := movedWiki(file, name)
				if err == nil && replacement != name {
					if len(result.References) == referenceLimit {
						result.Partial = true
						return name, nil
					}
					result.References = append(result.References, moveReference{File: file, Line: line, Before: name, After: replacement})
				}
				return replacement, err
			})
		}
		if err == nil && file != from && affected == len(result.References) {
			continue
		}
		if err != nil || !slices.Equal(parser.MoveReferences(build.NormalizeLineEndings(updated)), expected) {
			result.ApplyError = "some references could not be rewritten safely; edit them in the source before moving"
			continue
		}
		result.changes = append(result.changes, moveChange{file: file, before: data, after: updated})
	}
	if result.Outline != nil && result.ApplyError == "" {
		if err := result.prepareOutlineChange(root, cfg); err != nil {
			result.ApplyError = err.Error()
		}
	}
	if parent, err := root.Stat(path.Dir(to)); (err != nil || !parent.IsDir()) && result.ApplyError == "" {
		result.ApplyError = "choose or create the destination folder before applying the move"
	}
	if !result.Partial && result.ApplyError == "" {
		result.Digest = result.changeDigest()
	}
	return result, nil
}

func caseOnlyMove(root *os.Root, from, to string, source, destination os.FileInfo) bool {
	if !strings.EqualFold(from, to) || path.Base(from) == path.Base(to) || !os.SameFile(source, destination) {
		return false
	}
	entries, err := fs.ReadDir(root.FS(), path.Dir(to))
	return err == nil && !slices.ContainsFunc(entries, func(entry fs.DirEntry) bool { return entry.Name() == path.Base(to) })
}

func movableMarkdownPath(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return filepath.IsLocal(filepath.FromSlash(name)) && !strings.ContainsAny(name, "\\\x00\r\n") && (ext == ".md" || ext == ".markdown")
}

func movedLinkDestination(root *os.Root, file, from, to, original string) string {
	ref, err := url.Parse(original)
	if err != nil || ref.IsAbs() || ref.Host != "" || ref.Path == "" || strings.HasPrefix(ref.Path, "/") {
		return ""
	}
	destination := path.Join(path.Dir(file), ref.Path)
	if !filepath.IsLocal(filepath.FromSlash(destination)) {
		return ""
	}
	if destination == from {
		destination = to
	} else {
		if file != from {
			return ""
		}
		if info, err := root.Stat(destination); err != nil || !info.Mode().IsRegular() {
			return ""
		}
	}
	if file == from {
		file = to
	}
	if path.Join(path.Dir(file), ref.Path) == destination {
		return ""
	}
	relative, err := filepath.Rel(path.Dir(file), destination)
	if err != nil {
		return ""
	}
	ref.Path = filepath.ToSlash(relative)
	ref.RawPath = ""
	ref.RawPath = strings.NewReplacer("(", "%28", ")", "%29").Replace(ref.EscapedPath())
	return ref.String()
}
