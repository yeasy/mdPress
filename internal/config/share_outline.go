package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/markdown"
	"gopkg.in/yaml.v3"
)

const maxShareOutlineBytes = 1 << 20

// ReadShareFile opens a bounded, regular file under root. Share input files
// must not traverse symlinks, including to another location inside the book.
func ReadShareFile(root *os.Root, name string, limit int64) ([]byte, error) {
	name = filepath.FromSlash(name)
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." {
		return nil, errors.New("share input must be a relative book file")
	}
	for current := name; current != "."; current = filepath.Dir(current) {
		info, err := root.Lstat(current)
		if err != nil {
			return nil, err
		}
		if (current == name && !info.Mode().IsRegular()) || (current != name && !info.IsDir()) {
			return nil, errors.New("share input must use regular book files and directories")
		}
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("share input is too large or is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, errors.New("share input exceeds its size limit")
	}
	return data, err
}

// LoadShareOutline reads explicit publication navigation without discovery,
// plugin loading, README metadata inference, or consulting the environment.
func LoadShareOutline(root *os.Root) (BookMeta, []ChapterDef, error) {
	data, err := ReadShareFile(root, "book.yaml", maxShareOutlineBytes)
	if err == nil {
		cfg, _, err := decodeConfig(data)
		if err != nil {
			return BookMeta{}, nil, err
		}
		book := cfg.Book
		if !cfg.IsSet("book.language") {
			book.Language = ""
		}
		if len(cfg.Chapters) > 0 {
			return book, cfg.Chapters, nil
		}
		return readShareSummary(root, book, ".", "", false)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return BookMeta{}, nil, err
	}
	data, err = ReadShareFile(root, "book.json", maxShareOutlineBytes)
	if err == nil {
		var spec bookJSON
		if err := json.Unmarshal(data, &spec); err != nil {
			return BookMeta{}, nil, err
		}
		book := BookMeta{Title: spec.Title, Author: strings.Join(spec.Author, ", "), Description: spec.Description,
			Language: normalizeLanguage(spec.Language), Version: strings.TrimPrefix(spec.Version, "v")}
		return readShareSummary(root, book, shareOutlinePath(spec.Root, "."), spec.Structure.Summary, false)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return BookMeta{}, nil, err
	}
	for _, name := range []string{".gitbook.yaml", ".gitbook.yml"} {
		data, err = ReadShareFile(root, name, maxShareOutlineBytes)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return BookMeta{}, nil, err
		}
		var spec struct {
			Root      string `yaml:"root"`
			Structure struct {
				Summary string `yaml:"summary"`
			} `yaml:"structure"`
		}
		if err := yaml.Unmarshal(data, &spec); err != nil {
			return BookMeta{}, nil, err
		}
		return readShareSummary(root, BookMeta{}, shareOutlinePath(spec.Root, "."), spec.Structure.Summary, true)
	}
	book, chapters, err := readShareSummary(root, BookMeta{}, ".", "", false)
	if !errors.Is(err, os.ErrNotExist) {
		return book, chapters, err
	}
	for _, name := range []string{"mkdocs.yml", "mkdocs.yaml"} {
		data, err = ReadShareFile(root, name, maxShareOutlineBytes)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return BookMeta{}, nil, err
		}
		return readShareMkDocs(data)
	}
	return BookMeta{}, nil, errors.New("add explicit chapters in book.yaml, SUMMARY.md, or MkDocs navigation before sharing")
}

func shareOutlinePath(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return filepath.FromSlash(value)
}

func readShareSummary(root *os.Root, book BookMeta, content, summary string, relativeToSummary bool) (BookMeta, []ChapterDef, error) {
	explicit := summary != ""
	summary = shareOutlinePath(summary, "SUMMARY.md")
	if !filepath.IsLocal(content) || !filepath.IsLocal(summary) {
		return BookMeta{}, nil, errors.New("share navigation must stay inside the project")
	}
	data, err := ReadShareFile(root, filepath.Join(content, summary), maxShareOutlineBytes)
	if err != nil {
		return BookMeta{}, nil, err
	}
	if !explicit && markdown.IsAssistantNote(data) {
		return BookMeta{}, nil, os.ErrNotExist
	}
	chapters, err := parseSummaryReader(bytes.NewReader(data), nil)
	if err != nil {
		return BookMeta{}, nil, err
	}
	if len(chapters) == 0 {
		return BookMeta{}, nil, errors.New("the book outline has no chapters to share")
	}
	var resolve func([]ChapterDef) error
	resolve = func(items []ChapterDef) error {
		for i := range items {
			src := filepath.FromSlash(items[i].File)
			if filepath.IsAbs(src) || filepath.VolumeName(src) != "" {
				return fmt.Errorf("chapter %q must stay inside the project", items[i].File)
			}
			if relativeToSummary {
				relative := filepath.Join(filepath.Dir(summary), src)
				if filepath.IsLocal(relative) {
					candidate := filepath.Join(content, relative)
					if info, err := root.Lstat(candidate); err == nil && info.Mode().IsRegular() {
						src = relative
					}
				}
			}
			if !filepath.IsLocal(src) {
				return fmt.Errorf("chapter %q must stay inside the book", items[i].File)
			}
			items[i].File = filepath.ToSlash(filepath.Join(content, src))
			if err := resolve(items[i].Sections); err != nil {
				return err
			}
		}
		return nil
	}
	return book, chapters, resolve(chapters)
}

func readShareMkDocs(data []byte) (BookMeta, []ChapterDef, error) {
	var spec mkDocsSpec
	if err := yaml.Unmarshal(data, &spec); err != nil {
		return BookMeta{}, nil, err
	}
	if err := spec.validateNavigation(); err != nil {
		return BookMeta{}, nil, err
	}
	if spec.Nav.Kind == 0 {
		return BookMeta{}, nil, errors.New("add explicit MkDocs navigation before sharing")
	}
	content := shareOutlinePath(spec.DocsDir, "docs")
	if !filepath.IsLocal(content) {
		return BookMeta{}, nil, errors.New("MkDocs navigation must stay inside the project")
	}
	var cfg BookConfig
	var previousGroup string
	if err := readMkDocsNav(&cfg, &spec.Nav, "", &previousGroup, nil, mkDocsOutlineOnly); err != nil {
		return BookMeta{}, nil, err
	}
	for i := range cfg.Chapters {
		cfg.Chapters[i].File = filepath.ToSlash(filepath.Join(content, cfg.Chapters[i].File))
	}
	return BookMeta{Title: spec.Title, Author: spec.Author, Description: spec.Description, Copyright: spec.Copyright}, cfg.Chapters, nil
}
