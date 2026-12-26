package cmd

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/internal/theme"
)

const (
	maxShareChapters      = 512
	maxShareChapterBytes  = 1 << 20
	maxShareManuscript    = 16 << 20
	maxShareSnapshotZIP   = 64 << 20
	maxShareSnapshotOpen  = 128 << 20
	maxShareEntryBytes    = 16 << 20
	maxShareSnapshotFiles = 2048
)

var desktopShareSnapshotCmd = newDesktopShareSnapshotCommand()

func newDesktopShareSnapshotCommand() *cobra.Command {
	command := &cobra.Command{
		Use:    "desktop-share-snapshot",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			source, err := cmd.Flags().GetString("source")
			if err != nil {
				return err
			}
			destination, err := cmd.Flags().GetString("output")
			if err != nil {
				return err
			}
			return buildDesktopShareSnapshot(cmd.Context(), source, destination)
		},
	}
	command.Flags().String("source", "", "Absolute local book directory")
	command.Flags().String("output", "", "Absolute destination for the reader snapshot")
	return command
}

func buildDesktopShareSnapshot(ctx context.Context, source, destination string) error {
	if !filepath.IsAbs(source) || !filepath.IsAbs(destination) {
		return errors.New("share source and destination must use absolute paths")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return fmt.Errorf("open local book: %w", err)
	}
	defer root.Close() //nolint:errcheck

	book, outline, err := config.LoadShareOutline(root)
	if err != nil {
		return fmt.Errorf("read explicit share outline: %w", err)
	}
	chapters, targets, err := shareChapterTargets(outline)
	if err != nil {
		return err
	}
	staging, err := os.MkdirTemp("", "mdpress-reading-share-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging) //nolint:errcheck

	builtin, err := theme.NewThemeManager().Get("technical")
	if err != nil {
		return err
	}
	var parser *markdown.Parser
	catalog := newShareChapterRenderer(root, staging, targets)
	var manuscriptBytes int
	var languageSample strings.Builder
	rendered := make(map[string]output.SiteChapter, len(chapters))
	for _, chapter := range chapters {
		if err := ctx.Err(); err != nil {
			return err
		}
		sourceFile := chapter.File
		raw, err := config.ReadShareFile(root, sourceFile, maxShareChapterBytes)
		if err != nil {
			return fmt.Errorf("read chapter %q for sharing: %w", sourceFile, err)
		}
		if book.Language == "" && languageSample.Len() < 8<<10 {
			sample, _ := markdown.StripLeadingMetadata(raw)
			if left := 8<<10 - languageSample.Len(); len(sample) > left {
				sample = sample[:left]
			}
			languageSample.Write(sample)
		}
		manuscriptBytes += len(raw)
		if manuscriptBytes > maxShareManuscript {
			return errors.New("the book is too large to share")
		}
		if parser == nil {
			language := book.Language
			if language == "" {
				language = config.DetectContentLanguage(languageSample.String())
			}
			parser = markdown.NewParser(markdown.WithAllowHTML(false), markdown.WithDiagramsAsCode(),
				markdown.WithCodeTheme(builtin.CodeTheme), markdown.WithLanguage(language))
		}
		content, headings, err := parser.Parse(raw)
		if err != nil {
			return fmt.Errorf("render chapter %q for sharing: %w", sourceFile, err)
		}
		content, err = catalog.filterContent(content, sourceFile)
		if err != nil {
			return fmt.Errorf("filter chapter %q for sharing: %w", sourceFile, err)
		}
		target := targets[linkrewrite.NormalizePath(sourceFile)]
		title := build.DisplayTitle(strings.TrimSpace(chapter.Title))
		if title == "" {
			title = target.ChapterID
			if len(headings) > 0 && headings[0].Text != "" {
				title = headings[0].Text
			}
		}
		rendered[sourceFile] = output.SiteChapter{
			ID: target.ChapterID, Title: title, Filename: target.PageFilename, Content: content,
			Headings: shareSiteHeadings(headings),
		}
	}
	if book.Title == "" || book.Title == config.DefaultBookTitle {
		book.Title = rendered[chapters[0].File].Title
	}
	if book.Language == "" {
		book.Language = config.DetectContentLanguage(languageSample.String())
	}
	site := output.NewSiteGenerator(output.SiteMeta{
		Title: book.Title, Subtitle: book.Subtitle, Author: book.Author, Description: book.Description,
		Language: book.Language, Copyright: book.Copyright,
	})
	site.SetCSS(builtin.ToCSS() + "\nbody { font-size: " + builtin.ScreenFontSizeCSS() + "; }\n" +
		markdown.HighlightCSSLight(builtin.CodeTheme) + "\n" + markdown.HighlightCSSDark(builtin.CodeTheme))
	site.Chapters = shareSiteTree(outline, rendered, 0)
	if err := site.GenerateReadingShare(staging); err != nil {
		return err
	}
	return zipReadingShare(ctx, staging, destination, targets)
}

func shareChapterTargets(outline []config.ChapterDef) ([]config.ChapterDef, map[string]linkrewrite.Target, error) {
	chapters := make([]config.ChapterDef, 0, len(outline))
	targets := make(map[string]linkrewrite.Target)
	var collect func([]config.ChapterDef, int) error
	collect = func(items []config.ChapterDef, depth int) error {
		if depth > 16 {
			return errors.New("the book outline is too deeply nested to share")
		}
		for _, chapter := range items {
			name := filepath.ToSlash(filepath.Clean(filepath.FromSlash(chapter.File)))
			if !validSharedChapterName(name) {
				return fmt.Errorf("chapter %q must point to a regular Markdown file in the book", chapter.File)
			}
			key := linkrewrite.NormalizePath(name)
			if _, found := targets[key]; found {
				return fmt.Errorf("the book outline lists chapter %q more than once", chapter.File)
			}
			if len(chapters) >= maxShareChapters {
				return errors.New("the book has too many chapters to share")
			}
			number := len(chapters) + 1
			pageName := fmt.Sprintf("chapter-%03d.html", number)
			if number == 1 {
				pageName = "index.html"
			}
			chapter.File = name
			chapters = append(chapters, chapter)
			targets[key] = linkrewrite.Target{
				ChapterID: fmt.Sprintf("Chapter %d", number), PageFilename: pageName,
			}
			if err := collect(chapter.Sections, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := collect(outline, 0); err != nil {
		return nil, nil, err
	}
	if len(chapters) == 0 {
		return nil, nil, errors.New("the book outline has no chapters to share")
	}
	return chapters, targets, nil
}

func validSharedChapterName(name string) bool {
	if !filepath.IsLocal(filepath.FromSlash(name)) || containsShareHiddenPath(name, false) {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return true
	default:
		return false
	}
}

func shareSiteTree(outline []config.ChapterDef, rendered map[string]output.SiteChapter, depth int) []output.SiteChapter {
	chapters := make([]output.SiteChapter, 0, len(outline))
	for _, def := range outline {
		name := filepath.ToSlash(filepath.Clean(filepath.FromSlash(def.File)))
		chapter := rendered[name]
		chapter.Depth = depth
		chapter.Section = def.Section
		chapter.Children = shareSiteTree(def.Sections, rendered, depth+1)
		chapters = append(chapters, chapter)
	}
	return chapters
}

func shareSiteHeadings(headings []markdown.HeadingInfo) []output.SiteNavHeading {
	var rootID string
	if len(headings) > 0 && headings[0].Level == 1 {
		rootID = headings[0].ID
	}
	return build.RendererHeadingsToSiteHeadings(build.ToRendererNavHeadings(build.BuildHeadingTree(headings, rootID)))
}

var generatedShareAsset = regexp.MustCompile(`^assets/(?:mdpress-[a-f0-9]{16}\.(?:css|js)|img-[a-f0-9]{16}\.(?:jpg|png)|katex-[0-9.]+/(?:katex\.min\.css|fonts/KaTeX_[A-Za-z0-9_-]+\.woff2))$`)

func zipReadingShare(ctx context.Context, staging, destination string, targets map[string]linkrewrite.Target) error {
	snapshot, err := os.CreateTemp(filepath.Dir(destination), ".reading-share-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(snapshot.Name()) //nolint:errcheck
	defer snapshot.Close()           //nolint:errcheck

	pages := make(map[string]bool, len(targets)+1)
	pages["search-index.json"] = true
	for _, target := range targets {
		pages[target.PageFilename] = true
	}
	z := zip.NewWriter(&shareZIPLimit{destination: snapshot, remaining: maxShareSnapshotZIP})
	var uncompressed int64
	var count int
	walkErr := filepath.WalkDir(staging, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(staging, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !entry.Type().IsRegular() || (!pages[name] && !generatedShareAsset.MatchString(name)) {
			return fmt.Errorf("unexpected file in reading snapshot: %s", name)
		}
		delete(pages, name)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		uncompressed += info.Size()
		count++
		if info.Size() > maxShareEntryBytes || uncompressed > maxShareSnapshotOpen || count > maxShareSnapshotFiles {
			return errors.New("the reading snapshot is too large to share")
		}
		f, err := os.Open(path) //nolint:gosec // path is in the private staging directory
		if err != nil {
			return err
		}
		defer f.Close() //nolint:errcheck
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o644)
		dest, err := z.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = io.Copy(dest, f)
		return err
	})
	if err := errors.Join(walkErr, z.Close(), snapshot.Close()); err != nil {
		return err
	}
	if len(pages) > 0 {
		return errors.New("the reading snapshot is missing its pages or search index")
	}
	return os.Rename(snapshot.Name(), destination)
}

type shareZIPLimit struct {
	destination io.Writer
	remaining   int64
}

func (w *shareZIPLimit) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		return 0, errors.New("the reading snapshot archive is too large to share")
	}
	n, err := w.destination.Write(p)
	w.remaining -= int64(n)
	return n, err
}
