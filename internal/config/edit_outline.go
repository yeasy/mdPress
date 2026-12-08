package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yeasy/mdpress/pkg/utils"
)

var (
	ErrOutlineUnsupported = errors.New("this chapter list cannot be edited in the preview")
	ErrOutlineConflict    = errors.New("the chapter list has changed; refresh it before saving")
)

type OutlineChapter struct {
	File  string `json:"file"`
	Title string `json:"title"`
	Depth int    `json:"depth"`
	Group string `json:"group,omitempty"`
}

type EditableOutline struct {
	Source        string           `json:"source"`
	FlatPagesOnly bool             `json:"flatPagesOnly,omitempty"`
	Revision      string           `json:"revision"`
	Chapters      []OutlineChapter `json:"chapters"`
	Unlisted      []OutlineChapter `json:"unlisted"`
}

type AddOutlineChapterRequest struct {
	Revision string `json:"revision"`
	File     string `json:"file"`
	Title    string `json:"title"`
	After    string `json:"after,omitempty"`
	Before   string `json:"before,omitempty"`
	AsChild  bool   `json:"asChild,omitempty"`
	AtEnd    bool   `json:"atEnd,omitempty"`
	// PreviewDigest binds an approved preview to the exact bytes to be saved.
	PreviewDigest string `json:"previewDigest,omitempty"`
}

type outlineSource struct {
	*EditableOutline
	raw  []byte
	mode os.FileMode
	info os.FileInfo
	// insert returns a new document; it never writes to disk.
	insert func(AddOutlineChapterRequest, int, int) ([]byte, error)
	// summary describes a SUMMARY.md outline line by line, for syncing it.
	summary *summaryLayout
}

func ReadEditableOutline(cfg *BookConfig, outlinePath string) (*EditableOutline, error) {
	doc, err := readOutline(cfg, outlinePath)
	if err != nil {
		return nil, err
	}
	return doc.EditableOutline, nil
}

func readOutline(cfg *BookConfig, outlinePath string) (*outlineSource, error) {
	if cfg == nil || outlinePath == "" {
		return nil, fmt.Errorf("%w: directory discovery has no outline file", ErrOutlineUnsupported)
	}
	if cfg.OutlineFile == "" || filepath.Clean(outlinePath) != filepath.Clean(cfg.OutlineFile) {
		return nil, fmt.Errorf("%w: choose the active chapter list for this project", ErrOutlineUnsupported)
	}
	// MkDocs declares its nav beside docs_dir. Only a discovered manifest can
	// select that project root. Chapter candidates always use the content root.
	root, err := filepath.EvalSymlinks(cfg.outlineRoot(outlinePath))
	if err != nil {
		return nil, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(outlinePath))
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, filepath.Join(parent, filepath.Base(outlinePath)))
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("%w: the outline is outside the project", ErrOutlineUnsupported)
	}
	sourceRoot, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer sourceRoot.Close() //nolint:errcheck
	raw, info, err := readOutlineFile(sourceRoot, rel)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(append([]byte(filepath.Join(root, rel)+"\x00"), raw...))
	doc := &outlineSource{EditableOutline: &EditableOutline{Source: filepath.ToSlash(rel), Revision: hex.EncodeToString(digest[:]), Unlisted: []OutlineChapter{}}, raw: raw, info: info, mode: info.Mode()}
	doc.Chapters = outlineChapters(cfg.Chapters)
	seen := make(map[string]bool)
	for _, ch := range doc.Chapters {
		if seen[ch.File] {
			return nil, fmt.Errorf("%w: %s lists %s more than once", ErrOutlineUnsupported, doc.Source, ch.File)
		}
		seen[ch.File] = true
	}
	if outlinePath == cfg.mkdocsFile {
		err = doc.prepareMkDocs(cfg)
	} else if cfg.SummaryFile != "" && filepath.Clean(outlinePath) == filepath.Clean(cfg.SummaryFile) {
		err = doc.prepareSummary(cfg)
	} else {
		err = doc.prepareYAML()
	}
	if err != nil {
		return nil, err
	}
	files, err := UnlistedMarkdownFiles(cfg)
	if err != nil {
		return nil, err
	}
	book, err := os.OpenRoot(cfg.BaseDir())
	if err != nil {
		return nil, err
	}
	defer book.Close() //nolint:errcheck
	for _, file := range files {
		f, err := openCandidate(book, file)
		if err != nil {
			continue
		}
		title := utils.ExtractTitle(f)
		_ = f.Close()
		if title == "" {
			title = fileNameToTitle(file)
		}
		doc.Unlisted = append(doc.Unlisted, OutlineChapter{File: file, Title: title})
	}
	return doc, nil
}

func openCandidate(root *os.Root, file string) (*os.File, error) {
	if !filepath.IsLocal(file) || !isChapterMarkdown(file) {
		return nil, errors.New("choose an unlisted Markdown file inside the project")
	}
	info, err := root.Lstat(filepath.FromSlash(file))
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("chapter file is no longer available")
	}
	f, err := root.Open(filepath.FromSlash(file))
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		_ = f.Close()
		return nil, ErrOutlineConflict
	}
	return f, nil
}

const maxOutlineSize = 10 << 20

func readOutlineFile(root *os.Root, name string) ([]byte, os.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxOutlineSize {
		return nil, nil, fmt.Errorf("%w: %s must be a regular local text file of at most 10 MiB", ErrOutlineUnsupported, name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close() //nolint:errcheck
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, nil, ErrOutlineConflict
	}
	data, err := io.ReadAll(io.LimitReader(f, maxOutlineSize+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxOutlineSize || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, nil, fmt.Errorf("%w: invalid outline text", ErrOutlineUnsupported)
	}
	return data, info, nil
}

func AddOutlineChapter(cfg *BookConfig, outlinePath string, req AddOutlineChapterRequest) error {
	doc, updated, err := prepareOutlineAddition(cfg, outlinePath, req)
	if err != nil {
		return err
	}
	if req.PreviewDigest != "" && req.PreviewDigest != outlineDigest(updated) {
		return ErrOutlineConflict
	}
	return writeOutline(cfg, outlinePath, doc, updated, []string{req.File})
}

// replaceOutlineFile swaps in the new outline only while the file on disk
// is still the one read and every added chapter file is still in place.
func replaceOutlineFile(dir *os.Root, name string, doc *outlineSource, updated []byte, book *os.Root, files []string) error {
	return utils.ReplaceRootFile(dir, name, doc.mode, updated, func() error {
		current, info, err := readOutlineFile(dir, name)
		if err != nil || !os.SameFile(info, doc.info) || !bytes.Equal(current, doc.raw) {
			return ErrOutlineConflict
		}
		for _, file := range files {
			f, err := openCandidate(book, file)
			if err != nil {
				return ErrOutlineConflict
			}
			_ = f.Close()
		}
		return nil
	})
}

type OutlineAdditionPreview struct {
	FirstLine int    `json:"firstLine"`
	Before    string `json:"before"`
	After     string `json:"after"`
	Digest    string `json:"digest"`
}

// PreviewOutlineAddition uses the same validated edit as AddOutlineChapter.
// A caller can return the digest when applying the proposed bytes.
func PreviewOutlineAddition(cfg *BookConfig, outlinePath string, req AddOutlineChapterRequest) (*OutlineAdditionPreview, error) {
	doc, updated, err := prepareOutlineAddition(cfg, outlinePath, req)
	if err != nil {
		return nil, err
	}
	oldLines := bytes.SplitAfter(doc.raw, []byte{'\n'})
	newLines := bytes.SplitAfter(updated, []byte{'\n'})
	first := 0
	for first < len(oldLines) && first < len(newLines) && bytes.Equal(oldLines[first], newLines[first]) {
		first++
	}
	oldEnd, newEnd := len(oldLines), len(newLines)
	for oldEnd > first && newEnd > first && bytes.Equal(oldLines[oldEnd-1], newLines[newEnd-1]) {
		oldEnd--
		newEnd--
	}
	before := bytes.Join(oldLines[first:oldEnd], nil)
	after := bytes.Join(newLines[first:newEnd], nil)
	if len(before)+len(after) > 64<<10 {
		return nil, errors.New("the proposed edit is too large to review here; edit the chapter list directly")
	}
	return &OutlineAdditionPreview{FirstLine: first + 1, Before: string(before), After: string(after), Digest: outlineDigest(updated)}, nil
}

func outlineDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func prepareOutlineAddition(cfg *BookConfig, outlinePath string, req AddOutlineChapterRequest) (*outlineSource, []byte, error) {
	if req.AtEnd && (req.Before != "" || req.AsChild) || req.Revision == "" || req.File == "" || req.Before != "" && (req.After != "" || req.AsChild) || req.AsChild && req.After == "" {
		return nil, nil, errors.New("select a file, a revision and one insertion position")
	}
	doc, err := readOutline(cfg, outlinePath)
	if err != nil {
		return nil, nil, err
	}
	if req.Revision != doc.Revision {
		return nil, nil, ErrOutlineConflict
	}
	var found bool
	for _, ch := range doc.Unlisted {
		if ch.File == req.File {
			found = true
			if req.Title == "" {
				req.Title = ch.Title
			}
			break
		}
	}
	if !found {
		return nil, nil, errors.New("the selected file is not an unlisted chapter")
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || strings.IndexFunc(req.Title, unicode.IsControl) >= 0 || len(req.Title) > 4096 || strings.IndexFunc(req.File, unicode.IsControl) >= 0 {
		return nil, nil, errors.New("enter a single-line chapter title of up to 4096 bytes and a valid filename")
	}

	// The insertion offset and depth are also used to verify the actual
	// document produced by each syntax before an existing file is touched.
	anchor, insertion, depth := -1, 0, 0
	if req.AtEnd {
		req.After = ""
		for i := len(doc.Chapters) - 1; i >= 0; i-- {
			if doc.Chapters[i].Depth == 0 {
				req.After = doc.Chapters[i].File
				break
			}
		}
	}
	if target := req.After + req.Before; target != "" {
		for i, ch := range doc.Chapters {
			if ch.File == target {
				anchor, insertion, depth = i, i, ch.Depth
				break
			}
		}
		if anchor < 0 {
			return nil, nil, ErrOutlineConflict
		}
		if req.Before == "" {
			insertion++
			for insertion < len(doc.Chapters) && doc.Chapters[insertion].Depth > depth {
				insertion++
			}
		}
		if req.AsChild {
			depth++
		}
	}
	if depth > maxChapterNestingDepth {
		return nil, nil, fmt.Errorf("chapter nesting exceeds %d", maxChapterNestingDepth)
	}
	updated, err := doc.insert(req, anchor, insertion)
	if err != nil {
		return nil, nil, err
	}
	if len(updated) > maxOutlineSize {
		return nil, nil, errors.New("the resulting chapter list exceeds 10 MiB")
	}
	return doc, updated, nil
}

func (cfg *BookConfig) outlineRoot(path string) string {
	if path != "" && path == cfg.mkdocsFile {
		return filepath.Dir(path)
	}
	return cfg.BaseDir()
}

// OutlineSourceName identifies the active outline relative to its project.
func (cfg *BookConfig) OutlineSourceName() string {
	if cfg.OutlineFile == "" {
		return ""
	}
	rel, err := filepath.Rel(cfg.outlineRoot(cfg.OutlineFile), cfg.OutlineFile)
	if err != nil {
		return cfg.OutlineFile
	}
	return filepath.ToSlash(rel)
}
