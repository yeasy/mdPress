package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func (d *outlineSource) prepareSummary(cfg *BookConfig) error {
	var rows []int
	chapters, err := parseSummaryReader(bytes.NewReader(d.raw), func(line, _ int) { rows = append(rows, line-1) })
	if err != nil {
		return err
	}
	// Entries may link to a post's folder, as the build reads them; compare
	// and verify them as the chapter inside, keeping the links themselves.
	links := outlineChapters(chapters)
	summaryDir := filepath.Dir(cfg.SummaryFile)
	resolveFolderChapters(summaryDir, chapters)
	lines := strings.SplitAfter(string(d.raw), "\n")
	nestedGitBook := filepath.Dir(d.Source) != "." && cfg.ReadmeFile != ""
	entries := outlineChapters(chapters)
	// An entry whose post was deleted or renamed is not in the loaded
	// chapters; line the others up, then keep every entry so positions
	// still follow the document.
	missing := make([]bool, len(entries))
	anyMissing := false
	for i, ch := range entries {
		if _, err := os.Stat(filepath.Join(summaryDir, filepath.FromSlash(ch.File))); errors.Is(err, fs.ErrNotExist) {
			missing[i], anyMissing = true, true
		}
	}
	present := len(entries)
	for _, m := range missing {
		if m {
			present--
		}
	}
	if present != len(d.Chapters) {
		return fmt.Errorf("%w: %s contains navigation generated from another source; edit its chapter list directly", ErrOutlineUnsupported, d.Source)
	}
	all := make([]OutlineChapter, 0, len(entries))
	j := 0
	for i, ch := range entries {
		if missing[i] {
			file := ch.File
			if nestedGitBook {
				file = filepath.ToSlash(filepath.Join(filepath.Dir(d.Source), ch.File))
			}
			all = append(all, OutlineChapter{File: file, Title: ch.Title, Depth: ch.Depth})
			continue
		}
		target := d.Chapters[j]
		j++
		// A missing parent's sections move up a level in the loaded book.
		if ch.Title != target.Title || ch.Depth != target.Depth && !anyMissing {
			return ErrOutlineConflict
		}
		if ch.File != target.File {
			if filepath.ToSlash(filepath.Join(filepath.Dir(d.Source), ch.File)) != target.File {
				return ErrOutlineConflict
			}
			nestedGitBook = true
		}
		target.Depth = ch.Depth
		all = append(all, target)
	}
	d.Chapters = all
	if len(rows) == 0 {
		return fmt.Errorf("%w: %s contains no chapter entries", ErrOutlineUnsupported, d.Source)
	}
	d.summary = &summaryLayout{lines: lines, rows: rows, links: links, entries: entries, missing: missing,
		dir: summaryDir, nested: nestedGitBook}
	d.insert = func(req AddOutlineChapterRequest, anchor, insertion int) ([]byte, error) {
		offset := rows[0]
		indent := ""
		if anchor >= 0 {
			entry := rows[anchor]
			original := lines[entry]
			indent = original[:len(original)-len(strings.TrimLeft(original, " \t"))]
			if req.Before != "" {
				offset = entry
			} else {
				// Insert immediately after the last descendant and before any
				// section heading or comment belonging to the following group.
				offset = rows[insertion-1] + 1
				if req.AsChild {
					if anchor+1 < insertion {
						original = lines[rows[anchor+1]]
						indent = original[:len(original)-len(strings.TrimLeft(original, " \t"))]
					} else if strings.Contains(indent, "\t") {
						indent += "\t"
					} else {
						indent += "  "
					}
				}
			}
		} else {
			// Match the first root entry's indentation, even in an indented list.
			s := lines[rows[0]]
			indent = s[:len(s)-len(strings.TrimLeft(s, " \t"))]
		}
		file := req.File
		if nestedGitBook {
			file, err = filepath.Rel(filepath.Dir(d.Source), filepath.FromSlash(req.File))
			if err != nil {
				return nil, err
			}
			file = filepath.ToSlash(file)
		}
		ref := url.URL{Path: file}
		link := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(req.Title)
		ending := "\n"
		if bytes.Contains(d.raw, []byte("\r\n")) {
			ending = "\r\n"
		}
		prefix := strings.Join(lines[:offset], "")
		if prefix != "" && !strings.HasSuffix(prefix, "\n") {
			prefix += ending
		}
		encoded := strings.NewReplacer("(", "%28", ")", "%29", ":", "%3A").Replace(ref.EscapedPath())
		updated := prefix + indent + "* [" + link + "](" + encoded + ")" + ending + strings.Join(lines[offset:], "")
		result, err := parseSummaryReader(strings.NewReader(updated), nil)
		if err != nil {
			return nil, err
		}
		resolveFolderChapters(summaryDir, result)
		expected := OutlineChapter{Title: req.Title, File: filepath.ToSlash(filepath.Clean(file))}
		if anchor >= 0 {
			expected.Depth = entries[anchor].Depth
		}
		if req.AsChild {
			expected.Depth++
		}
		if !matchesOutlineInsert(outlineChapters(result), entries, expected, insertion) {
			return nil, fmt.Errorf("%w: the selected position changes the existing nesting in %s", ErrOutlineUnsupported, d.Source)
		}
		return []byte(updated), nil
	}
	return nil
}

func outlineChapters(defs []ChapterDef) []OutlineChapter {
	var flat []OutlineChapter
	var walk func([]ChapterDef, int)
	walk = func(chapters []ChapterDef, depth int) {
		for _, ch := range chapters {
			flat = append(flat, OutlineChapter{File: filepath.ToSlash(filepath.Clean(ch.File)), Title: ch.Title, Depth: depth})
			walk(ch.Sections, depth+1)
		}
	}
	walk(defs, 0)
	return flat
}

func matchesOutlineInsert(got, before []OutlineChapter, added OutlineChapter, at int) bool {
	if len(got) != len(before)+1 || got[at] != added {
		return false
	}
	for i, ch := range before {
		j := i
		if i >= at {
			j++
		}
		if ch != got[j] {
			return false
		}
	}
	return true
}
