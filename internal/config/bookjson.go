// bookjson.go provides GitBook book.json compatibility for mdPress.
// It parses a GitBook-style book.json file and converts it to a BookConfig.
package config

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
)

// bookJSON is the raw structure of a GitBook book.json file.
// Only fields relevant to mdPress are decoded; unknown fields are silently ignored.
type bookJSON struct {
	Title       string                    `json:"title"`
	Author      jsonStringOrSlice         `json:"author"`
	Description string                    `json:"description"`
	Language    string                    `json:"language"`
	Version     string                    `json:"version"`
	GitBook     string                    `json:"gitbook"`
	Root        string                    `json:"root"`
	Plugins     []string                  `json:"plugins"`
	PluginsCfg  map[string]map[string]any `json:"pluginsConfig"`
	Structure   bookJSONStructure         `json:"structure"`
}

// bookJSONStructure holds optional overrides for well-known GitBook file paths.
type bookJSONStructure struct {
	Readme   string `json:"readme"`
	Summary  string `json:"summary"`
	Glossary string `json:"glossary"`
	Langs    string `json:"languages"`
}

// jsonStringOrSlice decodes a JSON field that may be either a single string
// or an array of strings (GitBook allows both for the "author" field).
type jsonStringOrSlice []string

func (v *jsonStringOrSlice) UnmarshalJSON(data []byte) error {
	// Try a plain string first.
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*v = []string{s}
		return nil
	}
	// Fall back to a string array.
	var ss []string
	if err := json.Unmarshal(data, &ss); err != nil {
		return fmt.Errorf("failed to unmarshal string array: %w", err)
	}
	*v = ss
	return nil
}

// LoadBookJSON reads a GitBook book.json file and returns an equivalent BookConfig.
//
// Metadata fields (title, author, description, language, plugins) are loaded from book.json.
// GitBook's "root" moves the book's content — README.md, SUMMARY.md,
// GLOSSARY.md, LANGS.md and the chapters — into a subdirectory, and
// "structure" renames those files; both are honored, and the returned
// config's BaseDir is the content root.
// Chapter definitions are NOT loaded here; instead, Discover() handles chapters via SUMMARY.md
// or auto-discovery, which allows proper priority orchestration of configuration sources.
// The context is used for potentially long-running operations like git commands.
func LoadBookJSON(ctx context.Context, path string) (*BookConfig, error) {
	const maxSize = 10 * 1024 * 1024 // 10 MB
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open book.json: %w", err)
	}
	defer f.Close() //nolint:errcheck
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to stat book.json: %w", err)
	}
	if info.Size() > maxSize {
		return nil, fmt.Errorf("book.json is too large (%d bytes; max %d bytes)", info.Size(), maxSize)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(maxSize)+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read book.json: %w", err)
	}
	if int64(len(data)) > maxSize {
		return nil, fmt.Errorf("book.json exceeds size limit during read (%d bytes; max %d)", len(data), maxSize)
	}

	var raw bookJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse book.json: %w (check JSON syntax in %s)", err, path)
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve book.json path: %w", err)
	}
	dir := filepath.Dir(absPath)
	if raw.Root != "" {
		root, err := utils.SafeJoin(dir, raw.Root)
		if err != nil {
			return nil, fmt.Errorf("invalid root in book.json: %w", err)
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("book.json root %q is not a directory", raw.Root)
		}
		dir = root
	}

	cfg := DefaultConfig()
	cfg.baseDir = dir

	// Map basic metadata fields.
	if raw.Title != "" {
		cfg.Book.Title = raw.Title
	}
	if len(raw.Author) > 0 {
		cfg.Book.Author = strings.Join(raw.Author, ", ")
		cfg.markSet("book.author")
	}
	if raw.Description != "" {
		cfg.Book.Description = raw.Description
	}
	if raw.Language != "" {
		cfg.Book.Language = normalizeLanguage(raw.Language)
		cfg.markSet("book.language")
	}
	if raw.Version != "" {
		cfg.Book.Version = strings.TrimPrefix(raw.Version, "v")
		cfg.markSet("book.version")
	}

	// Convert plugins: skip entries prefixed with "-" (GitBook disables them).
	cfg.Plugins = convertBookJSONPlugins(raw.Plugins, raw.PluginsCfg)

	// Note: Chapter definitions are NOT loaded here. The Discover() function handles
	// loading chapters from SUMMARY.md (or other sources), which allows proper
	// orchestration of configuration sources and avoids redundant parsing.

	// Enrich metadata from README.md for fields not present in book.json.
	readmeName := "README.md"
	if raw.Structure.Readme != "" {
		readmeName = raw.Structure.Readme
	}
	readmePath, err := utils.SafeJoin(dir, readmeName)
	if err != nil {
		return nil, fmt.Errorf("invalid structure.readme: %w", err)
	}
	if raw.Structure.Readme != "" || IsAutomaticMarkdown(readmePath) {
		cfg.ReadmeFile = readmePath
	}

	// The table of contents is read by Discover, which orchestrates chapter
	// sources; record where it lives. A name the author chose explicitly
	// must exist, so Discover can say so instead of reporting "no chapters".
	if raw.Structure.Summary != "" {
		summaryPath, err := utils.SafeJoin(dir, raw.Structure.Summary)
		if err != nil {
			return nil, fmt.Errorf("invalid structure.summary: %w", err)
		}
		cfg.SummaryFile = summaryPath
	}
	meta := extractReadmeMetadata(ctx, cfg.ReadmeFile, filepath.Join(dir, "SUMMARY.md"), raw.Structure.Readme != "")
	// Only guess a version when book.json declared none. Testing the value
	// against DefaultConfig's "1.0.0" treated the single most common version
	// string — the one `mdpress init` scaffolds — as "unset", so a book pinned
	// at 1.0.0 had the enclosing repository's newest git tag printed on its
	// cover and no way to see why.
	if !cfg.IsSet("book.version") {
		if meta.Version != "" {
			cfg.Book.Version = meta.Version
		} else if tag := gitLatestTag(ctx, dir); tag != "" {
			cfg.Book.Version = tag
		}
	}
	if cfg.Book.Author == "" && meta.Author != "" {
		cfg.Book.Author = meta.Author
		cfg.AuthorSource = meta.AuthorSource
	}

	// Auto-detect GLOSSARY.md (honor structure.glossary override).
	glossaryName := "GLOSSARY.md"
	if raw.Structure.Glossary != "" {
		glossaryName = raw.Structure.Glossary
	}
	glossaryPath, err := utils.SafeJoin(dir, glossaryName)
	if err != nil {
		return nil, fmt.Errorf("invalid structure.glossary: %w", err)
	}
	if _, err := os.Stat(glossaryPath); err == nil && (raw.Structure.Glossary != "" || IsAutomaticMarkdown(glossaryPath)) {
		cfg.GlossaryFile = glossaryPath
	}

	// Auto-detect LANGS.md (honor structure.languages override).
	langsName := "LANGS.md"
	if raw.Structure.Langs != "" {
		langsName = raw.Structure.Langs
	}
	langsPath, err := utils.SafeJoin(dir, langsName)
	if err != nil {
		return nil, fmt.Errorf("invalid structure.languages: %w", err)
	}
	if _, err := os.Stat(langsPath); err == nil && (raw.Structure.Langs != "" || IsAutomaticMarkdown(langsPath)) {
		cfg.LangsFile = langsPath
	}

	return cfg, nil
}

// normalizeLanguage converts a GitBook short language code to a BCP 47 tag
// understood by mdPress (e.g. "en" → "en-US", "zh-hans" → "zh-CN").
func normalizeLanguage(lang string) string {
	switch strings.ToLower(lang) {
	case "en", "en-us":
		return "en-US"
	case "en-gb":
		return "en-GB"
	case "zh", "zh-cn", "zh-hans", "zh-hans-cn":
		return "zh-CN"
	case "zh-tw", "zh-hant", "zh-hant-tw":
		return "zh-TW"
	case "ja":
		return "ja-JP"
	case "ko":
		return "ko-KR"
	case "fr":
		return "fr-FR"
	case "de":
		return "de-DE"
	case "es":
		return "es-ES"
	case "pt", "pt-br":
		return "pt-BR"
	case "ru":
		return "ru-RU"
	default:
		// Return as-is for unknown codes so users aren't silently misled.
		return lang
	}
}

// convertBookJSONPlugins is a no-op: GitBook plugins are npm packages with no
// mdpress equivalent. Returning them as PluginConfig (which requires an executable
// path) would produce confusing "missing path" errors during migration.
func convertBookJSONPlugins(_ []string, _ map[string]map[string]any) []PluginConfig {
	return nil
}
