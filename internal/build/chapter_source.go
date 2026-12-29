// chapter_source.go is the one place a chapter file is turned into parsed
// Markdown. build, serve and validate all go through it, so what validate
// checks is exactly what the build publishes: the same line endings, the same
// expanded variables and the same parser settings.
package build

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/assets"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/internal/variables"
	"github.com/yeasy/mdpress/pkg/utils"
)

// chapterDocument is one chapter after reading, preprocessing and parsing.
type chapterDocument struct {
	// Markdown is the preprocessed source: line endings normalized and
	// template variables expanded. It is what the parser saw, and what the
	// search index and the Typst backend consume.
	Markdown []byte
	// UnknownVars lists {{ ... }} variables that were left unexpanded.
	UnknownVars []string
	HTML        string
	Headings    []markdown.HeadingInfo
	Diagnostics []markdown.Diagnostic
}

// ChapterParser reads and parses chapter files with one shared configuration.
// It is safe for concurrent use.
type ChapterParser struct {
	cfg    *config.BookConfig
	parser *markdown.Parser
	// cacheKey identifies the parser configuration in the parsed-chapter
	// cache; see parserVariantKey.
	cacheKey string
	logger   *slog.Logger
}

// NewChapterParser returns the parser the build uses for cfg. thm may be nil
// when the caller has not loaded a theme (validate); the code theme then falls
// back to the configured one, which only affects highlighting colors.
func NewChapterParser(cfg *config.BookConfig, thm *theme.Theme, logger *slog.Logger) *ChapterParser {
	return newChapterParserWithReaderRanges(cfg, thm, logger, false)
}

func newChapterParserWithReaderRanges(cfg *config.BookConfig, thm *theme.Theme, logger *slog.Logger, readerRanges bool) *ChapterParser {
	codeTheme := chapterCodeTheme(cfg, thm)
	if logger == nil {
		logger = slog.Default()
	}
	options := markdownParserOptions(cfg, codeTheme)
	cacheKey := parserVariantKey(cfg, codeTheme)
	if readerRanges {
		options = append(options, markdown.WithReaderEditRanges())
		cacheKey += "|reader-ranges-v4"
	}
	return &ChapterParser{
		cfg:      cfg,
		parser:   markdown.NewParser(options...),
		cacheKey: cacheKey,
		logger:   logger,
	}
}

// chapterCodeTheme returns the syntax highlighting theme chapters are parsed
// with: style.code_theme, else the theme's own, else "github".
func chapterCodeTheme(cfg *config.BookConfig, thm *theme.Theme) string {
	codeTheme := ""
	if cfg != nil {
		codeTheme = cfg.Style.CodeTheme
	}
	if codeTheme == "" && thm != nil {
		codeTheme = thm.CodeTheme
	}
	if codeTheme == "" {
		codeTheme = "github"
	}
	return codeTheme
}

// readChapterSource reads a chapter file and preprocesses it: line endings are
// normalized and template variables expanded.
func readChapterSource(cfg *config.BookConfig, path string) (content []byte, unknownVars []string, err error) {
	raw, err := utils.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	// CommonMark counts a lone CR as a line ending, but goldmark only splits on
	// LF. A chapter saved with classic-Mac CR endings therefore arrives as one
	// giant line: everything after "# Title" is swallowed into the heading and
	// the published page ships blank apart from its title, with no warning and a
	// green build. Normalize once here so the parser, the search index and the
	// Typst source all see the same LF-terminated text.
	content = NormalizeLineEndings(raw)

	// Expand variables. Unrecognized ones are left as-is but reported: a typo
	// that renders as a literal "{{ book.autor }}" reads as a mdpress bug to
	// the reader, and gives the author nothing to search for.
	content, unknownVars = variables.ExpandWithUnknown(content, cfg)
	return content, unknownVars, nil
}

// ChapterImage is a local image named by a chapter, with its line of use.
type ChapterImage struct {
	Path     string
	Line     int
	Found    bool
	Resolved string // Existing source for a reviewed export, never a published URL.
}

// LocalImages applies the same preprocessing, parser options and file lookup
// as publication, without running the renderer or downloading remote assets.
func (p *ChapterParser) LocalImages(path string) ([]ChapterImage, error) {
	return p.InspectImages(path, nil)
}

// InspectImages also reports site-root paths when reviewing an edition
// that won't copy static/. These are deployment URLs, never local paths.
func (p *ChapterParser) InspectImages(path string, siteRoot func(string, int)) ([]ChapterImage, error) {
	source, _, err := readChapterSource(p.cfg, path)
	if err != nil {
		return nil, err
	}
	refs := p.parser.ImageReferences(source)
	if len(refs) == 0 {
		return nil, nil
	}
	dir := filepath.Dir(path)
	root, book := dir, ""
	if p.cfg != nil {
		root, book = imageRoot(p.cfg), p.cfg.BaseDir()
	}
	var images []ChapterImage
	for _, ref := range refs {
		src := strings.TrimSpace(ref.Destination)
		if siteRoot != nil && strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "//") {
			siteRoot(src, ref.Line)
		}
		if src == "" || strings.HasPrefix(src, "#") || utils.IsExternalAssetRef(src) {
			continue
		}
		src = assets.Decode(src)
		image := ChapterImage{Path: src, Line: ref.Line}
		if file, err := assets.Resolve(root, book, dir, src); err == nil {
			info, err := os.Stat(file)
			image.Found = err == nil && info.Mode().IsRegular()
			if image.Found {
				image.Resolved = file
			}
		}
		images = append(images, image)
	}
	return images, nil
}

// Load reads, preprocesses and parses the chapter at path. name is the
// chapter as the author wrote it in the chapter list, for error messages.
// Parsed results are cached by content, so an unchanged chapter is parsed
// once across build, serve and validate runs.
func (p *ChapterParser) Load(path, name string) (*chapterDocument, error) {
	content, unknownVars, err := readChapterSource(p.cfg, path)
	if err != nil {
		return nil, fmt.Errorf("failed to read chapter %q: %w", name, err)
	}
	doc := &chapterDocument{Markdown: content, UnknownVars: unknownVars}

	expanded := string(content)
	cacheName := p.cacheName(path)
	cached, hit, cacheErr := loadParsedChapterCache(cacheName, expanded, p.cacheKey)
	if cacheErr != nil {
		p.logger.Debug("Parsed chapter cache read failed", slog.String("file", name), slog.Any("error", cacheErr))
	}
	if hit && cacheErr == nil {
		doc.HTML, doc.Headings, doc.Diagnostics = cached.HTML, cached.Headings, cached.Diagnostics
	} else {
		doc.HTML, doc.Headings, doc.Diagnostics, err = p.parser.ParseWithDiagnostics(content)
		if err != nil {
			return nil, fmt.Errorf("failed to parse chapter %q: %w", name, err)
		}
		if storeErr := storeParsedChapterCache(cacheName, expanded, p.cacheKey, &cachedParsedChapter{
			HTML:        doc.HTML,
			Headings:    doc.Headings,
			Diagnostics: doc.Diagnostics,
		}); storeErr != nil {
			p.logger.Debug("Parsed chapter cache write failed", slog.String("file", name), slog.Any("error", storeErr))
		}
	}
	doc.HTML, doc.Diagnostics = markdown.ResolveWikiImages(doc.HTML, doc.Diagnostics, func(image string) string {
		return resolveWikiImage(p.cfg.BaseDir(), name, image)
	})
	return doc, nil
}

// cacheName names the chapter at path in the parsed-chapter cache: its path
// relative to the book root. A remote source is cloned into a new temporary
// directory on every run, so an absolute path never hit; the content is in
// the key already.
func (p *ChapterParser) cacheName(path string) string {
	if p.cfg != nil && p.cfg.BaseDir() != "" {
		if rel, err := filepath.Rel(p.cfg.BaseDir(), path); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return path
}

// NormalizeLineEndings converts CRLF and lone CR line endings to LF, as
// CommonMark requires. Returns the input untouched when it has no CR at all,
// which is the common case.
func NormalizeLineEndings(content []byte) []byte {
	if !bytes.ContainsRune(content, '\r') {
		return content
	}
	content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(content, []byte("\r"), []byte("\n"))
}
