package cmd

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/output"
)

var projectGraphCmd = &cobra.Command{
	Use:    "project-graph <folder>",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeProjectGraph(cmd.Context(), args[0], cmd.OutOrStdout())
	},
}

func writeProjectGraph(ctx context.Context, directory string, destination io.Writer) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck

	cfg := config.DefaultConfig()
	cfg.SetBaseDir(directory)
	wiki := wikiLinkResolver{config: cfg, projectGraph: true,
		headings: make(map[string][]markdown.HeadingInfo)}
	wiki.indexNotes()
	// Start at the root so the project outline and readme stay visible even
	// when an archive tree holds more notes than the graph's source budget.
	slices.SortStableFunc(wiki.notes, func(left, right string) int {
		rank := func(file string) int {
			if strings.EqualFold(file, "SUMMARY.md") {
				return -1
			}
			return strings.Count(file, "/")
		}
		return rank(left) - rank(right)
	})
	parser := markdown.NewParser(markdown.WithWikiLinks(), markdown.WithAllowHTML(false))
	const fileLimit = 320
	const noteByteLimit = 512 * 1024
	remaining := 8 * 1024 * 1024
	partial := wiki.partial || len(wiki.notes) > fileLimit
	pages := make([]output.SiteChapter, 0, min(len(wiki.notes), fileLimit))
	tagsByFile := make(map[string][]string)
	for i, file := range wiki.notes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i == fileLimit || remaining == 0 {
			partial = true
			break
		}
		content, ok := readGraphNote(root, file, min(noteByteLimit, remaining))
		if !ok {
			partial = true
			continue
		}
		remaining -= len(content)
		content = normalizeLineEndings(content)
		body, headings, err := parser.Parse(content)
		if err != nil {
			partial = true
			continue
		}
		wiki.headings[file] = headings
		_, metadata := markdown.StripLeadingMetadata(content)
		tagsByFile[file] = metadata.Tags
		title := metadata.Title
		if title == "" && len(headings) > 0 && headings[0].Level == 1 {
			title = headings[0].Text
		}
		if title == "" {
			title = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		}
		page := output.SiteChapter{Filename: file, Title: title, Content: body}
		isGlossary := strings.EqualFold(filepath.Base(file), "GLOSSARY.md")
		for _, heading := range headings {
			page.Headings = append(page.Headings, output.SiteNavHeading{
				Title: heading.Text, ID: heading.ID, GlossaryTerm: isGlossary && heading.Level == 2,
			})
		}
		pages = append(pages, page)
	}
	for i := range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		wiki.current = pages[i].Filename
		pages[i].Content = markdown.ResolveWikiLinks(pages[i].Content, wiki.resolve)
	}
	return output.WriteProjectKnowledgeIndex(destination, pages, tagsByFile, partial)
}

func readGraphNote(root *os.Root, path string, limit int) ([]byte, bool) {
	local := filepath.FromSlash(path)
	info, err := root.Lstat(local)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, false
	}
	file, err := root.Open(local)
	if err != nil {
		return nil, false
	}
	defer file.Close() //nolint:errcheck
	content, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	return content, err == nil && len(content) <= limit && utf8.Valid(content)
}
