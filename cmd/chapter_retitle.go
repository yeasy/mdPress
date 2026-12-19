package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/server"
)

// errRetitleUnsupported marks a title the preview cannot change in place.
var errRetitleUnsupported = server.ErrTitleUnsupported

// retitleChapter changes the title a preview page shows for a chapter: its
// SUMMARY.md entry, and the chapter's leading heading when that heading
// repeats the old title. Without an outline file the heading is the title.
// from is the title the page showed; a different current title is a
// conflict. file is relative to the book folder.
func retitleChapter(cfg *config.BookConfig, file, from, title string) error {
	title = strings.TrimSpace(title)
	if title == "" || strings.ContainsFunc(title, unicode.IsControl) || len(title) > 1000 {
		return fmt.Errorf("%w: enter a title on one line", errRetitleUnsupported)
	}
	from = strings.TrimSpace(from)
	base := cfg.BaseDir()
	file = filepath.ToSlash(filepath.Clean(filepath.FromSlash(file)))
	if !movableMarkdownPath(file) {
		return fmt.Errorf("%w: choose a Markdown chapter in this book", errRetitleUnsupported)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck
	const limit = 4 << 20
	source, ok := readGraphNote(root, file, limit)
	if !ok {
		return fmt.Errorf("%w: the chapter must be a UTF-8 Markdown file under 4 MiB", errRetitleUnsupported)
	}
	var changes []moveChange
	heading, matched := retitleLeadingHeading(source, from, title)
	if matched {
		changes = append(changes, moveChange{file: file, before: source, after: heading})
	}

	switch {
	case !titlesEditable(cfg):
		return fmt.Errorf("%w: change this title in %s", errRetitleUnsupported, filepath.Base(cfg.OutlineFile))
	case cfg.OutlineFile != "":
		outline := projectRelativePath(base, base, cfg.SummaryFile)
		if outline == "" {
			return fmt.Errorf("%w: SUMMARY.md is outside the book folder", errRetitleUnsupported)
		}
		outline = filepath.ToSlash(outline)
		summary, ok := readGraphNote(root, outline, 2<<20)
		if !ok {
			return fmt.Errorf("%w: SUMMARY.md must be a readable text file of at most 2 MiB", errRetitleUnsupported)
		}
		summaryDir := path.Dir(outline)
		entries, err := config.SummaryEntries(summary, filepath.Join(base, filepath.FromSlash(summaryDir)))
		if err != nil {
			return err
		}
		index := slices.IndexFunc(entries, func(entry config.SummaryEntry) bool {
			return path.Join(summaryDir, entry.Chapter) == file
		})
		if index < 0 {
			return fmt.Errorf("%w: this chapter isn’t listed in SUMMARY.md", errRetitleUnsupported)
		}
		entry := entries[index]
		if current := strings.TrimSpace(entry.Title); current != from && build.DisplayTitle(current) != from {
			return server.ErrTitleChanged
		}
		retitled, err := config.RetitleSummaryEntry(summary, entry.Line, title)
		if errors.Is(err, config.ErrOutlineConflict) {
			return fmt.Errorf("%w: update SUMMARY.md directly", errRetitleUnsupported)
		}
		if err != nil {
			return err
		}
		changes = append(changes, moveChange{file: outline, before: summary, after: retitled})
	case cfg.OutlineFile == "":
		// A discovered chapter takes its title from its leading heading.
		if !matched {
			return fmt.Errorf("%w: this title doesn’t come from the chapter’s first heading; edit the chapter source instead", errRetitleUnsupported)
		}
	}
	if title == from {
		return nil
	}
	if err := carryOutRename(root, changes, nil); errors.Is(err, errMoveConflict) {
		return server.ErrTitleChanged
	} else if err != nil {
		return err
	}
	return nil
}

// titlesEditable reports whether retitleChapter can change titles in the
// book's chapter list: SUMMARY.md, or the headings of discovered chapters.
func titlesEditable(cfg *config.BookConfig) bool {
	return cfg != nil && (cfg.OutlineFile == "" || cfg.SummaryFile != "" && cfg.OutlineFile == cfg.SummaryFile)
}

var (
	atxHeadingLine = regexp.MustCompile(`^( {0,3}#{1,6}[ \t]+)(.*?)((?:[ \t]+#+)?(?:[ \t]*\{[^{}]*\})?[ \t]*)$`)
	setextUnder    = regexp.MustCompile(`^ {0,3}(?:=+|-+)[ \t]*$`)
)

// retitleLeadingHeading replaces the text of the chapter's first heading,
// after any front matter and blank lines, when it reads from. The heading's
// level, closing marks, attributes and line ending are kept.
func retitleLeadingHeading(source []byte, from, title string) ([]byte, bool) {
	body, _ := markdown.StripLeadingMetadata(source)
	at := len(source) - len(body)
	for at < len(source) {
		end := bytes.IndexByte(source[at:], '\n')
		if end < 0 {
			end = len(source)
		} else {
			end += at
		}
		line := strings.TrimRight(string(source[at:end]), "\r")
		if strings.TrimSpace(line) != "" {
			var text string
			var start, stop int
			if m := atxHeadingLine.FindStringSubmatchIndex(line); m != nil {
				text, start, stop = line[m[4]:m[5]], m[4], m[5]
			} else {
				next := end + 1
				if next >= len(source) || strings.HasPrefix(strings.TrimLeft(line, " "), "    ") {
					return nil, false
				}
				after, _, _ := bytes.Cut(source[next:], []byte("\n"))
				if !setextUnder.Match(bytes.TrimRight(after, "\r")) {
					return nil, false
				}
				start = len(line) - len(strings.TrimLeft(line, " \t"))
				stop = len(strings.TrimRight(line, " \t"))
				text = line[start:stop]
			}
			if strings.TrimSpace(text) != from || from == "" {
				return nil, false
			}
			var updated bytes.Buffer
			updated.Write(source[:at+start])
			updated.WriteString(title)
			updated.Write(source[at+stop:])
			return updated.Bytes(), true
		}
		at = end + 1
	}
	return nil, false
}
