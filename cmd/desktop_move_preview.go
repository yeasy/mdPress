package cmd

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
)

type manuscriptMoveRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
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
}

func previewManuscriptMove(ctx context.Context, directory string, cfg *config.BookConfig, outline string, request manuscriptMoveRequest) (*manuscriptMovePreview, error) {
	from, to := path.Clean(request.From), path.Clean(request.To)
	if !movableMarkdownPath(from) || !movableMarkdownPath(to) || from == to {
		return nil, errors.New("choose two different Markdown paths inside this project")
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
		if !strings.EqualFold(from, to) || !os.SameFile(source, destination) {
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
	noteConfig := config.DefaultConfig()
	noteConfig.SetBaseDir(directory)
	notes := wikiLinkResolver{config: noteConfig, projectGraph: true}
	notes.indexNotes()
	files := make([]string, 1, len(notes.notes)+1)
	files[0] = from
	for _, file := range notes.notes {
		if file != from {
			files = append(files, file)
		}
	}
	parser := markdown.NewParser(markdown.WithAllowHTML(true))
	const fileLimit, maximumFile, referenceLimit = 2_000, 2 << 20, 2_000
	remaining := 32 << 20
	result.Partial = notes.partial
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
		links, _ := parser.SourceReferences(normalizeLineEndings(data))
		for _, link := range links {
			if replacement := movedLinkDestination(root, file, from, to, link.Destination); replacement != "" {
				if len(result.References) == referenceLimit {
					result.Partial = true
					return result, nil
				}
				result.References = append(result.References, moveReference{File: file, Line: link.Line, Before: link.Destination, After: replacement})
			}
		}
	}
	return result, nil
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
