// build_multilingual.go builds LANGS.md projects: one book per language under
// a shared output root, the landing page, and the per-page language switcher.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/pkg/utils"
)

type languageBuildSummary struct {
	Name    string
	Dir     string
	Title   string
	Outputs map[string]string
}

func executeMultilingualBuild(ctx context.Context, rootDir string, langs []i18n.LangDef, formats []string, outputOverride string, logger *slog.Logger) error {
	rootDir, err := normalizeMultilingualRootDir(rootDir)
	if err != nil {
		return fmt.Errorf("normalize multilingual root dir: %w", err)
	}

	logger.Info("detected multi-language project", slog.Int("languages", len(langs)))
	for _, lang := range langs {
		logger.Info("  Language", slog.String("name", lang.Name), slog.String("dir", lang.Dir))
	}

	// One output root for the whole project: --output when given (in any of
	// its spellings), otherwise _book/ beside the sources — the same place a
	// single-language build and `mdpress serve` use.
	outputRoot := filepath.Join(rootDir, "_book")
	if outputOverride != "" {
		outputRoot = multilingualOutputRoot(outputOverride)
	}

	variants, err := planLanguageBuilds(ctx, rootDir, langs, formats, outputRoot)
	if err != nil {
		return err
	}
	landing := multilingualLandingPath(outputRoot)
	if buildPlanOnly || !quiet {
		for _, variant := range variants {
			printOutputPaths("Planned", variant.summary.Outputs)
		}
		printOutputPaths("Planned", map[string]string{"index": landing})
	}
	if buildPlanOnly {
		return nil
	}
	if err := renderLanguageBuilds(ctx, variants, formats, outputRoot, logger); err != nil {
		return err
	}
	fmt.Printf("  ✓ Generated index → %s\n", landing)
	return nil
}

// buildMultilingualTree runs the same plan and render steps for local
// previews without printing a new list of destinations on every live reload.
func buildMultilingualTree(ctx context.Context, rootDir string, langs []i18n.LangDef, formats []string, outputRoot string, logger *slog.Logger) error {
	variants, err := planLanguageBuilds(ctx, rootDir, langs, formats, outputRoot)
	if err != nil {
		return err
	}
	return renderLanguageBuilds(ctx, variants, formats, outputRoot, logger)
}

type languageBuild struct {
	config     *config.BookConfig
	baseOutput string
	siteDir    string
	summary    languageBuildSummary
}

func planLanguageBuilds(ctx context.Context, rootDir string, langs []i18n.LangDef, formats []string, outputRoot string) ([]languageBuild, error) {
	if err := checkExistingHome(multilingualLandingPath(outputRoot), multilingualLandingIntro); err != nil {
		return nil, err
	}
	variants := make([]languageBuild, 0, len(langs))
	for _, lang := range langs {
		langDir := filepath.Join(rootDir, lang.Dir)
		langCfg, err := config.Discover(ctx, langDir)
		if err != nil {
			return nil, fmt.Errorf("failed to load language directory %s: %w", langDir, err)
		}

		// Only override the language code when none was explicitly set by the
		// user. The previous logic also overwrote an explicit "zh-CN" when
		// the directory name implied a different language, which was wrong.
		// The "explicitly set" test used to be `Book.Language == ""`, which no
		// config can ever satisfy — Discover unmarshals over DefaultConfig's
		// "en-US" — so a zh/ directory with a book.yaml published Chinese
		// pages as <html lang="en-US"> with an English search UI.
		if !langCfg.IsSet("book.language") {
			if guessed := guessLanguageCode(lang.Dir); guessed != "" {
				langCfg.Book.Language = guessed
			}
		}

		// Every language lands in <root>/<langDir>/ under one output root, so
		// the whole build is a single deployable tree whatever form --output
		// took. It used to produce three different shapes — sibling
		// "dist-en_site" directories, or "<lang>/<Book Title>_site/" named
		// after the book (spaces and CJK in a URL path) — none of which
		// matched the documented layout or could be deployed as-is.
		langSiteDir := filepath.Join(outputRoot, lang.Dir)
		langOutputOverride := filepath.Join(langSiteDir, deriveOutputFilename(langCfg))
		baseOutput, err := resolveBuildBaseOutput(langCfg, langOutputOverride)
		if err != nil {
			return nil, fmt.Errorf("resolve output for language %s: %w", lang.Dir, err)
		}
		paths := predictedOutputLinks(baseOutput, langSiteDir, formats)
		if err := checkOutputPaths(paths, langCfg); err != nil {
			return nil, fmt.Errorf("language %s: %w", lang.Dir, err)
		}
		variants = append(variants, languageBuild{
			config: langCfg, baseOutput: baseOutput, siteDir: langSiteDir,
			summary: languageBuildSummary{Name: lang.Name, Dir: lang.Dir, Title: langCfg.Book.Title, Outputs: paths},
		})
	}
	return variants, nil
}

func renderLanguageBuilds(ctx context.Context, variants []languageBuild, formats []string, outputRoot string, logger *slog.Logger) error {
	// Every language prints its own PDF; print them all in one Chrome.
	var shared buildResources
	if containsBuildFormat(formats, "pdf") {
		shared.PDFBrowser = startSharedPDFBrowser(ctx, len(variants), logger)
		defer shared.PDFBrowser.Close()
	}
	summaries := make([]languageBuildSummary, 0, len(variants))
	for _, variant := range variants {
		logger.Info("building language variant", slog.String("name", variant.summary.Name), slog.String("dir", variant.config.BaseDir()))
		if err := executeBuildWithResources(ctx, variant.config, formats, variant.baseOutput, variant.siteDir, logger, shared); err != nil {
			return fmt.Errorf("failed to build language %s: %w", variant.summary.Dir, err)
		}
		summaries = append(summaries, variant.summary)
	}
	if err := writeMultilingualLandingPage(outputRoot, summaries); err != nil {
		return fmt.Errorf("failed to write multilingual landing page: %w", err)
	}
	if err := injectMultilingualSwitchers(outputRoot, summaries); err != nil {
		return fmt.Errorf("failed to inject multilingual switchers: %w", err)
	}
	return nil
}

// multilingualOutputRoot normalizes the many ways --output can be written into
// the one directory the whole multi-language tree is built under. A file-ish
// path names the directory it would have lived in, because there is no single
// file to produce: the output is a tree.
func multilingualOutputRoot(outputOverride string) string {
	cleaned := filepath.Clean(outputOverride)
	if hasTrailingPathSeparator(outputOverride) {
		return cleaned
	}
	if info, err := os.Stat(cleaned); err == nil && info.IsDir() {
		return cleaned
	}
	if ext := filepath.Ext(cleaned); ext != "" {
		return strings.TrimSuffix(cleaned, ext)
	}
	return cleaned
}

func normalizeMultilingualRootDir(rootDir string) (string, error) {
	if filepath.IsAbs(rootDir) {
		return rootDir, nil
	}
	return filepath.Abs(rootDir)
}

// multilingualLandingPath is the language switcher, which is the site root.
//
// It used to be named "_mdpress_langs.html" (or "<base>-index.html"), so a web
// root served the directory listing instead of the switcher and the page never
// appeared in the build summary.
func multilingualLandingPath(outputRoot string) string {
	return filepath.Join(outputRoot, "index.html")
}

const multilingualLandingIntro = "Select a language output generated from this multi-language project."

// A multilingual preview has a language picker and one site per language.
// Older pickers also list the downloads in a shared output directory.
func dedicatedMultilingualSite(dir string, cfg *config.BookConfig, home string) bool {
	if !strings.Contains(home, multilingualLandingIntro) || !strings.Contains(home, ">SITE</a>") {
		return false
	}
	for _, format := range []string{"HTML", "PDF", "EPUB"} {
		if strings.Contains(home, ">"+format+"</a>") {
			return false
		}
	}
	// Inspect the published tree, not LANGS.md: languages may have been
	// added or removed since the last preview. Stop at each site's root.
	found := false
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == dir || !entry.IsDir() {
			return err
		}
		index := filepath.Join(path, "index.html")
		if _, err := os.Lstat(index); errors.Is(err, fs.ErrNotExist) {
			return nil // Language paths may be nested.
		}
		lang, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(path)
		if err != nil || !dedicatedSite(path, sitePagePrefix(index, 64<<10)) ||
			hasBookExports(path, filepath.Join(cfg.BaseDir(), lang), entries) {
			return fs.ErrInvalid
		}
		found = true
		return fs.SkipDir
	})
	return err == nil && found
}

func writeMultilingualLandingPage(outputRoot string, summaries []languageBuildSummary) error {
	if len(summaries) == 0 {
		return nil
	}

	landingPath := multilingualLandingPath(outputRoot)
	landingDir := filepath.Dir(landingPath)
	if err := utils.EnsureDir(landingDir); err != nil {
		return fmt.Errorf("create landing directory: %w", err)
	}
	defaultTarget := defaultLanguageTarget(landingDir, summaries)

	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"UTF-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1.0\">\n")
	b.WriteString("<title>Language Variants</title>\n<style>\n")
	b.WriteString("body{font-family:-apple-system,BlinkMacSystemFont,\"Segoe UI\",\"PingFang SC\",\"Hiragino Sans GB\",\"Microsoft YaHei\",\"Noto Sans SC\",sans-serif;background:#f6f7fb;color:#1f2937;margin:0;padding:40px;line-height:1.6;} ")
	b.WriteString(".wrap{max-width:920px;margin:0 auto;} h1{margin:0 0 8px;font-size:2rem;} p{color:#4b5563;} ")
	b.WriteString(".notice{margin-top:8px;padding:10px 14px;background:#eef2ff;border:1px solid #c7d2fe;border-radius:10px;color:#3730a3;} ")
	b.WriteString(".grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:16px;margin-top:24px;} ")
	b.WriteString(".card{background:#fff;border:1px solid #e5e7eb;border-radius:14px;padding:18px 20px;box-shadow:0 6px 24px rgba(15,23,42,.06);} ")
	b.WriteString(".card h2{margin:0 0 4px;font-size:1.1rem;} .meta{color:#6b7280;font-size:.9rem;margin-bottom:12px;} ")
	b.WriteString("ul{list-style:none;padding:0;margin:0;} li+li{margin-top:8px;} a{color:#2563eb;text-decoration:none;} a:hover{text-decoration:underline;}\n")
	b.WriteString("</style>\n</head>\n<body>\n<div class=\"wrap\">\n<h1>Language Variants</h1>\n")
	b.WriteString("<p>" + multilingualLandingIntro + "</p>\n<div class=\"grid\">\n")
	if defaultTarget != "" {
		fmt.Fprintf(&b, "<div class=\"notice\">Redirecting to the default language in a moment. If you prefer, choose a language below. <a href=\"%s\">Open default now</a>.</div>\n", utils.EscapeHTML(defaultTarget))
	}

	for _, summary := range summaries {
		b.WriteString("<section class=\"card\">\n")
		fmt.Fprintf(&b, "<h2>%s</h2>\n", utils.EscapeHTML(summary.Name))
		if summary.Title != "" {
			fmt.Fprintf(&b, "<div class=\"meta\">%s</div>\n", utils.EscapeHTML(summary.Title))
		} else {
			fmt.Fprintf(&b, "<div class=\"meta\">%s</div>\n", utils.EscapeHTML(summary.Dir))
		}
		b.WriteString("<ul>\n")
		for _, key := range []string{"html", "site", "pdf", "epub"} {
			target, ok := summary.Outputs[key]
			if !ok {
				continue
			}
			rel, err := filepath.Rel(landingDir, target)
			if err != nil {
				rel = target
			}
			fmt.Fprintf(&b, "<li><a href=\"%s\">%s</a></li>\n", utils.EscapeHTML(filepath.ToSlash(rel)), strings.ToUpper(key))
		}
		b.WriteString("</ul>\n</section>\n")
	}

	if defaultTarget != "" {
		// Use Go's %q for safe JS string quoting, then prevent </script> tag injection.
		quoted := fmt.Sprintf("%q", defaultTarget)
		quoted = strings.ReplaceAll(quoted, "</", `<\/`)
		const autoRedirectDelayMS = 1200
		fmt.Fprintf(&b, "<script>setTimeout(function(){ window.location.href = %s; }, %d);</script>\n", quoted, autoRedirectDelayMS)
	}
	b.WriteString("</div>\n</div>\n</body>\n</html>\n")
	tmpFile, err := os.CreateTemp(filepath.Dir(landingPath), "landing-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp landing page: %w", err)
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.WriteString(b.String()); err != nil {
		tmpFile.Close()    //nolint:errcheck
		os.Remove(tmpPath) //nolint:errcheck
		return fmt.Errorf("write landing page: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		os.Remove(tmpPath) //nolint:errcheck
		return fmt.Errorf("close temp landing page: %w", err)
	}
	if err := os.Rename(tmpPath, landingPath); err != nil {
		os.Remove(tmpPath) //nolint:errcheck
		return fmt.Errorf("install landing page: %w", err)
	}
	return nil
}

// defaultLanguageTarget is where the landing page sends a visitor: the first
// language's site when one was built, otherwise its single-file HTML.
//
// The landing page is the root of the output tree, so it is what a web
// server or `mdpress serve` shows first. The site is the browsable edition —
// per-page navigation, search, the language switcher on every page — while
// the single-file HTML is an offline/download artifact with every image
// inlined. Preferring the single-file HTML whenever it existed sent everyone
// who opened a deployed `--format site,html` build to a multi-megabyte page
// instead of the site.
func defaultLanguageTarget(landingDir string, summaries []languageBuildSummary) string {
	if len(summaries) == 0 {
		return ""
	}
	for _, summary := range summaries {
		for _, key := range siteOutputPreference {
			if target, ok := summary.Outputs[key]; ok {
				rel, err := filepath.Rel(landingDir, target)
				if err == nil {
					return filepath.ToSlash(rel)
				}
			}
		}
	}
	return ""
}

// Output preferences for the language switcher. A switcher links each other
// language to the same kind of output the reader is in: from a site page to
// the other language's site, from the single-file HTML to the other
// language's single-file HTML, falling back to whichever exists.
var (
	singleFileOutputPreference = []string{"html", "site"}
	siteOutputPreference       = []string{"site", "html"}
)

func injectMultilingualSwitchers(outputRoot string, summaries []languageBuildSummary) error {
	if len(summaries) < 2 {
		return nil
	}

	landingPath := multilingualLandingPath(outputRoot)
	for _, summary := range summaries {
		langDir := summary.Dir
		// The single-file HTML first: it can share a directory with the site,
		// and the site walk below leaves an already-injected page alone.
		if htmlPath, ok := summary.Outputs["html"]; ok {
			switcherHTML, err := buildLanguageSwitcherHTML(filepath.Dir(htmlPath), landingPath, summaries, langDir, singleFileOutputPreference...)
			if err != nil {
				return fmt.Errorf("build language switcher for %s: %w", langDir, err)
			}
			if err := injectBannerIntoOutput(htmlPath, switcherHTML); err != nil {
				return fmt.Errorf("inject language banner into %s: %w", htmlPath, err)
			}
		}
		// Every site page links to the other languages' sites. It used to
		// prefer the single-file HTML whenever one was built, so with
		// --format site,html the zh site's switcher sent readers out of the
		// site to ../en/<Book>.html instead of to the English site.
		if siteIndex, ok := summary.Outputs["site"]; ok {
			siteDir := filepath.Dir(siteIndex)
			perPage := func(pageDir string) (string, error) {
				return buildLanguageSwitcherHTML(pageDir, landingPath, summaries, langDir, siteOutputPreference...)
			}
			if err := injectBannerIntoSite(siteDir, perPage); err != nil {
				return fmt.Errorf("inject banner into site %s: %w", siteDir, err)
			}
		}
	}
	return nil
}

// preferredLanguageFile returns the output of summary to link to: the first of
// order that was built (by default the single-file HTML, then the site).
func preferredLanguageFile(summary languageBuildSummary, order ...string) string {
	if len(order) == 0 {
		order = singleFileOutputPreference
	}
	for _, key := range order {
		if target, ok := summary.Outputs[key]; ok {
			return target
		}
	}
	return ""
}

// buildLanguageSwitcherHTML renders the language switcher for a page in
// currentDir. Each language links to its output chosen by order (see
// preferredLanguageFile).
func buildLanguageSwitcherHTML(currentDir, landingPath string, summaries []languageBuildSummary, currentLangDir string, order ...string) (string, error) {
	landingRel, err := filepath.Rel(currentDir, landingPath)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString(`<nav class="mdpress-lang-switcher" aria-label="Language switcher"><span>Languages:</span>`)
	for _, summary := range summaries {
		target := preferredLanguageFile(summary, order...)
		if target == "" {
			continue
		}
		rel, err := filepath.Rel(currentDir, target)
		if err != nil {
			return "", err
		}
		if summary.Dir == currentLangDir {
			fmt.Fprintf(&b, `<span class="current">%s</span>`, utils.EscapeHTML(summary.Name))
		} else {
			fmt.Fprintf(&b, `<a href="%s">%s</a>`, utils.EscapeHTML(filepath.ToSlash(rel)), utils.EscapeHTML(summary.Name))
		}
	}
	fmt.Fprintf(&b, `<a href="%s">All languages</a>`, utils.EscapeHTML(filepath.ToSlash(landingRel)))
	b.WriteString(`</nav>`)
	return b.String(), nil
}

func injectBannerIntoOutput(targetPath string, bannerHTML string) error {
	const maxOutputHTMLSize = 256 * 1024 * 1024 // 256 MB

	f, err := os.Open(targetPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // File does not exist yet; skip silently.
		}
		return fmt.Errorf("failed to read %s for language switcher injection: %w", targetPath, err)
	}
	defer f.Close() //nolint:errcheck

	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat %s: %w", targetPath, err)
	}
	if fi.Size() > maxOutputHTMLSize {
		return fmt.Errorf("output file %s too large (%d bytes)", targetPath, fi.Size())
	}

	content, err := io.ReadAll(io.LimitReader(f, maxOutputHTMLSize+1))
	if err != nil {
		return fmt.Errorf("failed to read %s for language switcher injection: %w", targetPath, err)
	}
	f.Close() //nolint:errcheck // close read handle before writing to avoid locking on Windows

	updated := injectBannerIntoHTML(string(content), bannerHTML)
	if updated == string(content) {
		return nil
	}
	return os.WriteFile(targetPath, []byte(updated), 0o644)
}

// injectBannerIntoSite adds the language switcher to generated pages of one
// language's site. The banner is rendered per page directory rather than once
// for the whole site: its links are relative, so a banner built for the site
// root points one level too high from a page in a subdirectory. Injecting a
// single pre-rendered banner everywhere left the switcher dead on every nested
// page -- 28 of the 31 pages of mdpress's own manual, in both languages.
func injectBannerIntoSite(siteDir string, banner func(pageDir string) (string, error)) error {
	return filepath.WalkDir(siteDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("walking site dir %s: %w", path, err)
		}
		if d.IsDir() || strings.ToLower(filepath.Ext(path)) != ".html" {
			return nil
		}
		bannerHTML, buildErr := banner(filepath.Dir(path))
		if buildErr != nil {
			return fmt.Errorf("build language switcher for %s: %w", path, buildErr)
		}
		return injectBannerIntoOutput(path, bannerHTML)
	})
}

const languageSwitcherSlot = `<template id="mdpress-language-switcher"></template>`

const languageSwitcherStyle = `<style>
.mdpress-lang-switcher {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: .25rem .85rem;
  margin: 0 0 1.25rem;
  padding: 0 0 .65rem;
  border-bottom: 1px solid var(--color-border, color-mix(in srgb, currentColor 18%, transparent));
  font-size: .875rem;
  line-height: 1.5;
  overflow-wrap: anywhere;
}
.mdpress-lang-switcher .current { font-weight: 700; }
.mdpress-lang-switcher a { color: var(--color-link, inherit); text-decoration: underline; text-underline-offset: .15em; }
.mdpress-lang-switcher a:focus-visible { outline: 2px solid currentColor; outline-offset: 3px; }
</style>`

func injectBannerIntoHTML(htmlContent string, bannerHTML string) string {
	if !strings.Contains(htmlContent, languageSwitcherSlot) {
		return htmlContent
	}
	// Keep the switcher inside the reading layout. A direct child of body
	// competes with the chapter for a column in both HTML formats.
	htmlContent = strings.Replace(htmlContent, languageSwitcherSlot, bannerHTML, 1)
	return strings.Replace(htmlContent, "</head>", languageSwitcherStyle+"</head>", 1)
}

func guessLanguageCode(langDir string) string {
	switch strings.ToLower(langDir) {
	case "en", "en-us":
		return "en-US"
	case "cn", "zh", "zh-cn":
		return "zh-CN"
	case "zh-tw":
		return "zh-TW"
	case "ja", "ja-jp":
		return "ja-JP"
	case "ko", "ko-kr":
		return "ko-KR"
	default:
		return ""
	}
}
