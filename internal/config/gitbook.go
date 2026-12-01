package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/yeasy/mdpress/pkg/utils"
	"gopkg.in/yaml.v3"
)

// gitBookLayout describes the content of one GitBook space.
type gitBookLayout struct {
	root    string
	readme  string
	summary string
}

func discoverGitBookLayout(dir string) (*gitBookLayout, error) {
	for _, name := range []string{".gitbook.yaml", ".gitbook.yml"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a readable regular file", name)
		}
		return loadGitBookLayout(dir, name, info.Size())
	}
	return nil, nil
}

func loadGitBookLayout(dir, name string, size int64) (*gitBookLayout, error) {
	const maxSize = 1024 * 1024
	if size > maxSize {
		return nil, fmt.Errorf("%s exceeds the %d byte size limit", name, maxSize)
	}
	f, err := os.OpenInRoot(dir, name)
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", name, err)
	}
	defer f.Close() //nolint:errcheck
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", name, err)
	}
	if len(data) > maxSize {
		return nil, fmt.Errorf("%s exceeds the %d byte size limit", name, maxSize)
	}

	var raw struct {
		Root      string `yaml:"root"`
		Structure struct {
			Readme  string `yaml:"readme"`
			Summary string `yaml:"summary"`
		} `yaml:"structure"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", name, err)
	}
	root, err := gitBookPath(dir, raw.Root, ".")
	if err != nil {
		return nil, fmt.Errorf("invalid root in %s: %w", name, err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("root %q in %s is not a directory", raw.Root, name)
	}
	summary, err := gitBookPath(root, raw.Structure.Summary, "SUMMARY.md")
	if err != nil {
		return nil, fmt.Errorf("invalid structure.summary in %s: %w", name, err)
	}
	if info, err := os.Stat(summary); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s navigation file %s is missing or unreadable", name, summary)
	}
	readme, err := gitBookPath(root, raw.Structure.Readme, "README.md")
	if err != nil {
		return nil, fmt.Errorf("invalid structure.readme in %s: %w", name, err)
	}
	if info, err := os.Stat(readme); err != nil || !info.Mode().IsRegular() {
		if raw.Structure.Readme != "" {
			return nil, fmt.Errorf("%s first page %s is missing or unreadable", name, readme)
		}
		readme = ""
	}
	return &gitBookLayout{root: root, readme: readme, summary: summary}, nil
}

func gitBookPath(root, path, fallback string) (string, error) {
	if path == "" {
		path = fallback
	}
	path = filepath.FromSlash(path)
	if !filepath.IsLocal(path) {
		return "", fmt.Errorf("path %q must stay inside %s", path, root)
	}
	return utils.SafeJoin(root, path)
}

func (layout *gitBookLayout) chapters(chapters []ChapterDef) ([]ChapterDef, error) {
	readmeListed := false
	// Markdown links in a nested summary are usually relative to that file.
	// Also accept content-root-relative links used by GitBook repositories.
	summaryDir, err := filepath.Rel(layout.root, filepath.Dir(layout.summary))
	if err != nil {
		return nil, err
	}
	var resolve func([]ChapterDef) error
	resolve = func(chapters []ChapterDef) error {
		for i := range chapters {
			chapter := &chapters[i]
			file := filepath.FromSlash(chapter.File)
			if filepath.IsAbs(file) || filepath.VolumeName(file) != "" {
				return fmt.Errorf("absolute chapter path %q in %s", chapter.File, layout.summary)
			}
			var matched bool
			for _, rel := range []string{filepath.Join(summaryDir, file), filepath.Clean(file)} {
				if !filepath.IsLocal(rel) {
					continue
				}
				resolved, err := utils.SafeJoin(layout.root, rel)
				if err != nil {
					return fmt.Errorf("chapter path %q in %s: %w", chapter.File, layout.summary, err)
				}
				if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() {
					continue
				}
				chapter.File = filepath.ToSlash(rel)
				readmeListed = readmeListed || resolved == layout.readme
				matched = true
				break
			}
			if !matched {
				return fmt.Errorf("chapter file %q in %s is missing or outside the content root", chapter.File, layout.summary)
			}
			if err := resolve(chapter.Sections); err != nil {
				return err
			}
		}
		return nil
	}
	if err := resolve(chapters); err != nil {
		return nil, err
	}
	if layout.readme == "" || readmeListed {
		return chapters, nil
	}
	file, err := filepath.Rel(layout.root, layout.readme)
	if err != nil {
		return nil, err
	}
	title := utils.ExtractTitleFromFile(layout.readme)
	if title == "" {
		title = fileNameToTitle(file)
	}
	return append([]ChapterDef{{Title: title, File: filepath.ToSlash(file)}}, chapters...), nil
}
