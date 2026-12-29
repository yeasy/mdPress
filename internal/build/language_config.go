package build

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
)

// LanguageInfo describes one source and its default build destinations.
type LanguageInfo struct {
	Name         string            `yaml:"name"`
	Dir          string            `yaml:"dir"`
	ChapterCount int               `yaml:"chapter_count"`
	Artifacts    map[string]string `yaml:"artifacts"`
}

func languageOutputs(cfg *config.BookConfig, lang i18n.LangDef, formats []string, root string) (string, string, map[string]string, error) {
	dir := filepath.Join(root, filepath.FromSlash(lang.PublishedAt()))
	base, err := ResolveBaseOutput(cfg, filepath.Join(dir, DeriveOutputFilename(cfg)))
	if err != nil {
		return "", "", nil, fmt.Errorf("resolve output for language %s: %w", lang.Dir, err)
	}
	return dir, base, PredictedOutputPaths(base, dir, formats), nil
}

func loadLanguage(ctx context.Context, root string, lang i18n.LangDef, author string, overlay *config.Overlay) (*config.BookConfig, error) {
	dir := filepath.Join(root, lang.Dir)
	langCfg, err := config.Discover(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("failed to load language directory %s: %w", dir, err)
	}
	// Only override the language code when none was explicitly set by the
	// user. The previous logic also overwrote an explicit "zh-CN" when
	// the directory name implied a different language, which was wrong.
	// The "explicitly set" test used to be `Book.Language == ""`, which no
	// config can ever satisfy — Discover unmarshals over DefaultConfig's
	// "en-US" — so a zh/ directory with a book.yaml published Chinese
	// pages as <html lang="en-US"> with an English search UI.
	if !langCfg.IsSet("book.language") {
		if guessed := cmp.Or(guessLanguageCode(lang.PublishedAt()), guessLanguageCode(lang.Dir)); guessed != "" {
			langCfg.Book.Language = guessed
		}
	}

	if author != "" && !langCfg.IsSet("book.author") {
		langCfg.Book.Author = author
		langCfg.AuthorSource = "config"
	}

	if err := overlay.ApplyLanguage(langCfg, lang.Dir, lang.PublishedAt()); err != nil {
		return nil, err
	}
	return langCfg, nil
}

// VisitLanguages visits only declared editions. A book without LANGS.md
// returns false so the caller can use the single-book path.
func VisitLanguages(ctx context.Context, cfg *config.BookConfig, visit func(i18n.LangDef, *config.BookConfig) error) (bool, error) {
	if cfg.LangsFile == "" {
		return false, nil
	}
	langs, parseErr, err := projectLanguages(cfg)
	if err != nil {
		return true, err
	}
	if parseErr != nil {
		return true, parseErr
	}
	for _, lang := range langs {
		child := cfg
		if lang.Dir != i18n.RootDir {
			child, err = loadLanguage(ctx, cfg.BaseDir(), lang, projectAuthor(cfg), nil)
			if err != nil {
				return true, err
			}
		}
		if err := visit(lang, child); err != nil {
			return true, err
		}
	}
	return true, nil
}

func projectAuthor(cfg *config.BookConfig) string {
	if cfg.IsSet("book.author") {
		return cfg.Book.Author
	}
	return ""
}

// LanguageInfoFor reads outlines without running a publication review.
func LanguageInfoFor(ctx context.Context, cfg *config.BookConfig, formats []string) ([]LanguageInfo, error) {
	var result []LanguageInfo
	_, err := VisitLanguages(config.WithChapterReview(ctx), cfg, func(lang i18n.LangDef, child *config.BookConfig) error {
		_, _, paths, err := languageOutputs(child, lang, formats, filepath.Join(cfg.BaseDir(), "_book"))
		if err != nil {
			return err
		}
		result = append(result, LanguageInfo{lang.Name, lang.Dir, len(config.FlattenChapters(child.Chapters)), paths})
		return nil
	})
	return result, err
}

func selectLanguage(ctx context.Context, cfg *config.BookConfig, dir string, overlay *config.Overlay) (*config.BookConfig, error) {
	if cfg.LangsFile != "" {
		langs, parseErr, err := projectLanguages(cfg)
		if err != nil {
			return nil, err
		}
		if parseErr != nil {
			return nil, parseErr
		}
		for _, lang := range langs {
			if lang.Dir != dir {
				continue
			}
			if dir == i18n.RootDir {
				return cfg, nil
			}
			return loadLanguage(ctx, cfg.BaseDir(), lang, projectAuthor(cfg), overlay)
		}
	}
	return nil, fmt.Errorf("--language %q must name a source directory listed in LANGS.md", dir)
}
