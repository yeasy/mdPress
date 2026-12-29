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

// GitBookLayout describes the content of one GitBook space.
type GitBookLayout struct {
	Root         string
	readme       string
	Summary      string
	HasRedirects bool
}

// DiscoverGitBookLayout returns the configured space layout, or nil if no manifest exists.
func DiscoverGitBookLayout(dir string) (*GitBookLayout, error) {
	return discoverGitBookLayout(dir, "")
}

func discoverGitBookLayout(dir, summaryOverride string) (*GitBookLayout, error) {
	for _, name := range []string{".gitbook.yaml", ".gitbook.yml"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a readable regular file", name)
		}
		return loadGitBookLayout(dir, name, info.Size(), summaryOverride)
	}
	return nil, nil
}

func loadGitBookLayout(dir, name string, size int64, summaryOverride string) (*GitBookLayout, error) {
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
		Root      string    `yaml:"root"`
		Redirects yaml.Node `yaml:"redirects"`
		Structure struct {
			Readme  string `yaml:"readme"`
			Summary string `yaml:"summary"`
		} `yaml:"structure"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", name, err)
	}
	root, err := localContentPath(dir, raw.Root, ".")
	if err != nil {
		return nil, fmt.Errorf("invalid root in %s: %w", name, err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("root %q in %s is not a directory", raw.Root, name)
	}
	summary := summaryOverride
	if summary == "" {
		summary, err = localContentPath(root, raw.Structure.Summary, "SUMMARY.md")
		if err != nil {
			return nil, fmt.Errorf("invalid structure.summary in %s: %w", name, err)
		}
		if info, err := os.Stat(summary); err != nil || !info.Mode().IsRegular() || (raw.Structure.Summary == "" && !IsAutomaticMarkdown(summary)) {
			return nil, fmt.Errorf("%s navigation file %s is missing or unreadable", name, summary)
		}
	}
	readme, err := localContentPath(root, raw.Structure.Readme, "README.md")
	if err != nil {
		return nil, fmt.Errorf("invalid structure.readme in %s: %w", name, err)
	}
	if info, err := os.Stat(readme); err != nil || !info.Mode().IsRegular() || (raw.Structure.Readme == "" && !IsAutomaticMarkdown(readme)) {
		if raw.Structure.Readme != "" {
			return nil, fmt.Errorf("%s first page %s is missing or unreadable", name, readme)
		}
		readme = ""
	}
	return &GitBookLayout{Root: root, readme: readme, Summary: summary, HasRedirects: len(raw.Redirects.Content) > 0}, nil
}

func localContentPath(root, path, fallback string) (string, error) {
	if path == "" {
		path = fallback
	}
	path = filepath.FromSlash(path)
	if !filepath.IsLocal(path) {
		return "", fmt.Errorf("path %q must stay inside %s", path, root)
	}
	return utils.SafeJoin(root, path)
}

func (layout *GitBookLayout) chapters(chapters []ChapterDef, review bool) ([]ChapterDef, error) {
	readmeListed := false
	// Markdown links in a nested summary are usually relative to that file.
	// Also accept content-root-relative links used by GitBook repositories.
	summaryDir, err := filepath.Rel(layout.Root, filepath.Dir(layout.Summary))
	if err != nil {
		return nil, err
	}
	var resolve func([]ChapterDef) error
	resolve = func(chapters []ChapterDef) error {
		for i := range chapters {
			chapter := &chapters[i]
			file := filepath.FromSlash(chapter.File)
			if filepath.IsAbs(file) || filepath.VolumeName(file) != "" {
				return fmt.Errorf("absolute chapter path %q in %s", chapter.File, layout.Summary)
			}
			var matched bool
			var missing string
			for _, rel := range []string{filepath.Join(summaryDir, file), filepath.Clean(file)} {
				if !filepath.IsLocal(rel) {
					continue
				}
				resolved, err := utils.SafeJoin(layout.Root, rel)
				if err != nil {
					return fmt.Errorf("chapter path %q in %s: %w", chapter.File, layout.Summary, err)
				}
				if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() {
					// Prefer a real match at either location. With neither,
					// show the summary-relative target in the review.
					if review && missing == "" && errors.Is(err, os.ErrNotExist) {
						missing = filepath.ToSlash(rel)
					}
					continue
				}
				chapter.File = filepath.ToSlash(rel)
				readmeListed = readmeListed || resolved == layout.readme
				matched = true
				break
			}
			if !matched {
				if missing == "" {
					return fmt.Errorf("chapter file %q in %s is missing or outside the content root", chapter.File, layout.Summary)
				}
				chapter.File = missing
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
	file, err := filepath.Rel(layout.Root, layout.readme)
	if err != nil {
		return nil, err
	}
	title := utils.ExtractTitleFromFile(layout.readme)
	if title == "" {
		title = fileNameToTitle(file)
	}
	return append([]ChapterDef{{Title: title, File: filepath.ToSlash(file)}}, chapters...), nil
}
