package cmd

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/crossref"
	"github.com/yeasy/mdpress/internal/markdown"
)

// A project-relative destination. Heading IDs are local to a file, whereas
// figures and tables have book-wide IDs resolved by {{ref:id}} at build time.
type desktopReference struct {
	File    string `json:"file"`
	Chapter string `json:"chapter"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Anchor  string `json:"anchor"`
	Label   string `json:"label"`
}

type desktopReferenceList struct {
	Items   []desktopReference `json:"items"`
	Partial bool               `json:"partial"`
}

// Use the editor's current text without saving it, and the book's own outline,
// Markdown parser and caption resolver. No site, network or diagram rendering.
func writeDesktopReferences(ctx context.Context, project string, cfg *config.BookConfig, in io.Reader, out io.Writer) error {
	var draft struct {
		File string `json:"file"`
		Text string `json:"text"`
	}
	// An 8 MiB editor document can expand sixfold when JSON escaped.
	if err := decodeDesktopPublishRequestSize(in, &draft, 49<<20); err != nil {
		return err
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck
	parser := markdown.NewParser(markdown.WithAllowHTML(cfg.AllowRawHTML()), markdown.WithWikiLinks(), markdown.WithLanguage(cfg.Book.Language))
	resolver := crossref.NewResolverForLanguage(cfg.Book.Language)
	counts := make(map[string]int)
	list := desktopReferenceList{Items: []desktopReference{}}
	remaining := 32 << 20
	for _, chapter := range build.FlattenChaptersWithDepth(cfg.Chapters) {
		if err := ctx.Err(); err != nil {
			return err
		}
		file := projectRelativePath(project, cfg.BaseDir(), chapter.Def.File)
		if file == "" {
			continue
		}
		var source []byte
		if file == draft.File {
			source = []byte(draft.Text)
		} else {
			var ok bool
			source, ok = readGraphNote(root, file, min(8<<20, remaining))
			if !ok {
				list.Partial = true
				continue
			}
			remaining -= len(source)
		}
		body, headings, err := parser.Parse(build.NormalizeLineEndings(source))
		if err != nil {
			list.Partial = true
			continue
		}
		title := build.DisplayTitle(chapter.Def.Title)
		if title == "" {
			title = file
		}
		list.Items = append(list.Items, desktopReference{File: file, Chapter: title, Kind: "chapter", Title: title})
		for i, heading := range headings {
			if heading.ID == "" || (i == 0 && heading.Level == 1 && heading.Text == title) {
				continue
			}
			list.Items = append(list.Items, desktopReference{File: file, Chapter: title, Kind: "section", Title: heading.Text, Anchor: heading.ID})
		}
		captions := crossref.FindCaptioned(body)
		resolver.Register(captions)
		for _, id := range captions.IDs() {
			counts[id]++
			marker := "{{ref:" + id + "}}"
			if crossref.PlaceholderPattern.FindString(marker) != marker || strings.ContainsAny(id, "&\\`") {
				continue
			}
			ref, _ := resolver.Resolve(id)
			label, _ := resolver.ReferenceText(file, id)
			list.Items = append(list.Items, desktopReference{File: file, Chapter: title, Kind: string(ref.Type), Title: ref.Title, Anchor: id, Label: label})
		}
	}
	// Missing chapters can change the numbering or hide a second occurrence
	// of the same ID. Still offer unambiguous file and section links.
	valid := list.Items[:0]
	for _, item := range list.Items {
		if item.Label == "" || (!list.Partial && counts[item.Anchor] == 1) {
			valid = append(valid, item)
		}
	}
	list.Items = valid
	return json.NewEncoder(out).Encode(list)
}
