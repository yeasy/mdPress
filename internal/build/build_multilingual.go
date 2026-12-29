// build_multilingual.go builds LANGS.md projects: one book per language under
// a shared output root, and the landing page. language_switch.go links
// the languages to each other.
package build

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/exportrecord"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/pkg/utils"
)

type languageBuildSummary struct {
	Name     string
	Dir      string // Source directory, as LANGS.md names it.
	Path     string // Where it is published below the output root.
	Default  bool   // The language the output root opens.
	Title    string
	Language string // BCP 47 tag, such as "zh-CN".
	SiteURL  string // Public address of this language's site, if configured.
	Outputs  map[string]string
}

// projectLanguages lists the languages of cfg's LANGS.md where cfg's
// output.language_paths publishes them. A LANGS.md that cannot be read leaves
// langErr set, so the caller can build one language instead; one that says
// where a language is published, or paths that do not fit it, is err.
func projectLanguages(cfg *config.BookConfig) (langs []i18n.LangDef, langErr, err error) {
	langs, langErr = i18n.ParseLangsFile(cfg.LangsFile)
	if errors.Is(langErr, i18n.ErrPublishingInLangs) {
		return nil, nil, langErr
	}
	if langErr != nil || len(langs) == 0 {
		return nil, langErr, nil
	}
	langs, err = i18n.Publish(langs, cfg.Output.LanguagePaths)
	return langs, nil, err
}

func executeMultilingualBuild(ctx context.Context, rootDir string, shared Resources, langs []i18n.LangDef, defaultLanguage string, formats []string, outputOverride string, overlay *config.Overlay, logger *slog.Logger) error {
	rootDir, err := normalizeMultilingualRootDir(rootDir)
	if err != nil {
		return fmt.Errorf("normalize multilingual root dir: %w", err)
	}

	logger.Info("detected multi-language project", slog.Int("languages", len(langs)))
	for _, lang := range langs {
		logger.Info("  Language", slog.String("name", lang.Name), slog.String("dir", lang.Dir), slog.String("path", lang.PublishedAt()))
	}

	// One output root for the whole project: --output when given (in any of
	// its spellings), otherwise _book/ beside the sources — the same place a
	// single-language build and `mdpress serve` use.
	outputRoot := filepath.Join(rootDir, "_book")
	if outputOverride != "" {
		outputRoot = multilingualOutputRoot(outputOverride)
	}

	variants, err := planLanguageBuilds(ctx, rootDir, langs, defaultLanguage, formats, outputRoot, overlay)
	if err != nil {
		return err
	}
	var editions []Edition
	for _, variant := range variants {
		shared.Run.Delivery.apply(variant.config, formats)
		if err := shared.Run.checkSharedSite(variant.summary.Outputs, variant.config, logger); err != nil {
			return fmt.Errorf("language %s: %w", variant.summary.Dir, err)
		}
		if shared.Run.Delivery.Prepare != nil {
			dir := filepath.Join(rootDir, variant.summary.Dir)
			editions = append(editions, Edition{Project: dir, ConfigPath: filepath.Join(dir, DefaultConfigName),
				Config: variant.config, Formats: formats, Outputs: variant.summary.Outputs})
		}
	}
	if len(editions) > 0 {
		if err := shared.Run.Delivery.Prepare(editions); err != nil {
			return err
		}
		if shared.Run.Delivery.JSON {
			return nil
		}
	}
	landing := multilingualLandingPath(outputRoot)
	hasLanding := !i18n.PublishesRoot(langs)
	if shared.Run.PlanOnly || !shared.Run.Quiet {
		for _, variant := range variants {
			printOutputPaths("Planned", variant.summary.Outputs)
		}
		if hasLanding {
			printOutputPaths("Planned", map[string]string{"index": landing})
		}
	}
	if shared.Run.PlanOnly {
		return nil
	}
	if err := renderLanguageBuilds(ctx, variants, shared, formats, outputRoot, logger, nil); err != nil {
		return err
	}
	// Switchers and alternate-language links are now part of the final bytes.
	if shared.projectDir != "" && !shared.Run.ReadingPreview {
		for _, variant := range variants {
			exportrecord.Remember(shared.projectDir, variant.summary.Outputs)
		}
		if hasLanding {
			exportrecord.Remember(shared.projectDir, map[string]string{"html": landing})
		}
	}
	if hasLanding {
		fmt.Printf("  ✓ Generated index → %s\n", landing)
	}
	return nil
}

// buildMultilingualTree runs the same plan and render steps for local
// previews without printing a new list of destinations on every live reload.
// renderRoot builds the language beside LANGS.md, if there is one, into the
// site directory it is published at.
func buildMultilingualTree(ctx context.Context, rootDir string, shared Resources, langs []i18n.LangDef, defaultLanguage string, formats []string, outputRoot string, logger *slog.Logger, renderRoot func(cfg *config.BookConfig, siteDir string) error) error {
	variants, err := planLanguageBuilds(ctx, rootDir, langs, defaultLanguage, formats, outputRoot, nil)
	if err != nil {
		return err
	}
	return renderLanguageBuilds(ctx, variants, shared, formats, outputRoot, logger, renderRoot)
}

// NeedsLanguageFolder reports whether cfg belongs to a project whose
// languages all live in folders of their own, so it is not itself a book.
func NeedsLanguageFolder(cfg *config.BookConfig) bool {
	if cfg.LangsFile == "" {
		return false
	}
	langs, _ := i18n.ParseLangsFile(cfg.LangsFile)
	return len(langs) > 0 && !i18n.HasRoot(langs)
}

type languageBuild struct {
	config     *config.BookConfig
	baseOutput string
	siteDir    string
	summary    languageBuildSummary
}

func planLanguageBuilds(ctx context.Context, rootDir string, langs []i18n.LangDef, defaultLanguage string, formats []string, outputRoot string, overlay *config.Overlay) ([]languageBuild, error) {
	if i18n.PublishesRoot(langs) {
		// Its site can replace the whole output directory, so it comes first.
		// The menus list the languages in the same order.
		root := slices.IndexFunc(langs, func(l i18n.LangDef) bool { return l.PublishedAt() == i18n.RootDir })
		langs = slices.Concat(langs[root:root+1], langs[:root], langs[root+1:])
	} else if err := checkExistingHome(multilingualLandingPath(outputRoot), landingGenerator, oldLandingIntro, siteGenerator); err != nil {
		// A site mdPress built there is replaced too: LANGS.md may have
		// moved the language published at the root into a folder.
		return nil, err
	}
	// The project may name the author once, beside LANGS.md. That beats a
	// guess from the repository in a language that names none.
	author := ""
	if project, err := config.Discover(ctx, rootDir); err == nil && project.IsSet("book.author") {
		author = project.Book.Author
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
		// The language picker and a language published at the root can
		// replace files outside the individual language's output folder.
		if ContainsFormat(formats, "site") {
			if err := checkSiteLocation(outputRoot, langCfg); err != nil {
				return nil, err
			}
		}

		// Every language lands in <root>/<path>/ under one output root, so
		// the whole build is a single deployable tree whatever form --output
		// took. It used to produce three different shapes — sibling
		// "dist-en_site" directories, or "<lang>/<Book Title>_site/" named
		// after the book (spaces and CJK in a URL path) — none of which
		// matched the documented layout or could be deployed as-is.
		// The path is the language's directory unless output.language_paths
		// publishes it elsewhere, so a book that grew a translation beside
		// its original can still give every language a folder of its own.
		langSiteDir := filepath.Join(outputRoot, filepath.FromSlash(lang.PublishedAt()))
		langOutputOverride := filepath.Join(langSiteDir, DeriveOutputFilename(langCfg))
		baseOutput, err := ResolveBaseOutput(langCfg, langOutputOverride)
		if err != nil {
			return nil, fmt.Errorf("resolve output for language %s: %w", lang.Dir, err)
		}
		paths := PredictedOutputPaths(baseOutput, langSiteDir, formats)
		if err := checkOutputPaths(paths, langCfg); err != nil {
			return nil, fmt.Errorf("language %s: %w", lang.Dir, err)
		}
		variants = append(variants, languageBuild{
			config: langCfg, baseOutput: baseOutput, siteDir: langSiteDir,
			summary: languageBuildSummary{
				Name: lang.Name, Dir: lang.Dir, Path: lang.PublishedAt(), Title: langCfg.Book.Title,
				Language: langCfg.Book.Language, SiteURL: langCfg.Output.SiteURL, Outputs: paths,
			},
		})
	}
	if defaultLanguage != "" {
		if i18n.PublishesRoot(langs) {
			return nil, fmt.Errorf("output.default_language: a language is already published at the site root, so the root cannot open %s; publish every language in a folder with output.language_paths", defaultLanguage)
		}
		i := defaultLanguageVariant(variants, defaultLanguage)
		if i < 0 {
			return nil, fmt.Errorf("output.default_language: no language in LANGS.md is %s", defaultLanguage)
		}
		variants[i].summary.Default = true
	}
	// An earlier language can write over a later one's downloads and vice
	// versa. Check the complete set before publishing any of them. The first
	// book already checks its own site before writing.
	var siteRoot string
	if ContainsFormat(formats, "site") {
		siteRoot = outputRoot
	}
	editions := make([]map[string]string, len(variants))
	for i, variant := range variants {
		editions[i] = variant.summary.Outputs
	}
	for i, variant := range variants {
		if i == 0 && onlySiteFormat(formats) {
			continue
		}
		if err := checkDownloadSources(variant.config, siteRoot, nil, editions...); err != nil {
			return nil, err
		}
	}
	return variants, nil
}

// defaultLanguageVariant finds the language tagged tag, or else the only one
// that shares its primary subtag: "zh" finds zh-CN.
func defaultLanguageVariant(variants []languageBuild, tag string) int {
	if i := slices.IndexFunc(variants, func(v languageBuild) bool { return strings.EqualFold(v.summary.Language, tag) }); i >= 0 {
		return i
	}
	primary := func(tag string) string {
		p, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(tag), "_", "-"), "-")
		return p
	}
	found := -1
	for i, v := range variants {
		if primary(tag) != "" && primary(v.summary.Language) == primary(tag) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

func renderLanguageBuilds(ctx context.Context, variants []languageBuild, shared Resources, formats []string, outputRoot string, logger *slog.Logger, renderRoot func(*config.BookConfig, string) error) error {
	shared.siteRoot = outputRoot
	// Every language prints its own PDF; print them all in one Chrome.
	if ContainsFormat(formats, "pdf") {
		shared.PDFBrowser = startSharedPDFBrowser(ctx, len(variants), logger)
		defer shared.PDFBrowser.Close()
	}
	summaries := make([]languageBuildSummary, 0, len(variants))
	for _, variant := range variants {
		logger.Info("building language variant", slog.String("name", variant.summary.Name), slog.String("dir", variant.config.BaseDir()))
		var err error
		shared.pages = shared.Memory.pagesOf(variant.summary.Path)
		if variant.summary.Dir == i18n.RootDir && renderRoot != nil {
			err = renderRoot(variant.config, variant.siteDir)
		} else {
			err = executeBuildWithResources(ctx, variant.config, formats, variant.baseOutput, variant.siteDir, logger, shared)
		}
		if err != nil {
			return fmt.Errorf("failed to build language %s: %w", variant.summary.Dir, err)
		}
		summaries = append(summaries, variant.summary)
	}
	// A language published at the root has its own home page there.
	if summaries[0].Path != i18n.RootDir {
		if err := writeMultilingualLandingPage(outputRoot, summaries); err != nil {
			return fmt.Errorf("failed to write multilingual landing page: %w", err)
		}
	}
	if err := injectMultilingualSwitchers(summaries, shared.Memory); err != nil {
		return fmt.Errorf("failed to inject multilingual switchers: %w", err)
	}
	if err := describeLanguages(outputRoot, summaries, variants); err != nil {
		return fmt.Errorf("failed to describe the languages: %w", err)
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

// landingGenerator marks the page as mdPress's own, to be replaced by the
// next build. Releases before v0.23.0 are known by their description.
const (
	landingGenerator = `<meta name="generator" content="mdPress languages">`
	oldLandingIntro  = "Select a language output generated from this multi-language project."
	landingSiteLink  = `<p><a href="`
)

// A multilingual preview has a language picker and one site per language.
// Older pickers also list the downloads in a shared output directory.
func multilingualLanding(home string) bool {
	return (strings.Contains(home, landingGenerator) && strings.Contains(home, landingSiteLink)) ||
		(strings.Contains(home, oldLandingIntro) && strings.Contains(home, ">SITE</a>"))
}

func dedicatedMultilingualSite(dir, home string) bool {
	if !multilingualLanding(home) {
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
		if !dedicatedSite(path, sitePagePrefix(index, 64<<10)) {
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
	title := landingTitle(summaries)

	var b strings.Builder
	fmt.Fprintf(&b, "<!DOCTYPE html>\n<html lang=\"%s\">\n<head>\n<meta charset=\"UTF-8\">\n", utils.EscapeHTML(summaries[0].Language))
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1.0\">\n<meta name=\"color-scheme\" content=\"light dark\">\n")
	b.WriteString(landingGenerator + "\n")
	fmt.Fprintf(&b, "<title>%s</title>\n", utils.EscapeHTML(title))
	b.WriteString(languageAlternates(homeAlternates(summaries), defaultLanguageURL(summaries)))
	script, err := languageRedirectScript(landingDir, summaries)
	if err != nil {
		return err
	}
	b.WriteString(script)
	refresh, err := defaultLanguageRefresh(landingDir, summaries)
	if err != nil {
		return err
	}
	b.WriteString(refresh)
	b.WriteString(landingStyle + "</head>\n<body>\n<main>\n")
	for _, summary := range summaries {
		fmt.Fprintf(&b, "<section lang=\"%s\">\n<h2>%s</h2>\n", utils.EscapeHTML(summary.Language), utils.EscapeHTML(summary.Name))
		link := func(key string) string {
			rel, err := filepath.Rel(landingDir, summary.Outputs[key])
			if err != nil {
				rel = summary.Outputs[key]
			}
			return utils.EscapeHTML(filepath.ToSlash(rel))
		}
		title := utils.EscapeHTML(cmp.Or(summary.Title, summary.Name))
		if _, ok := summary.Outputs["site"]; ok {
			fmt.Fprintf(&b, "%s%s\">%s</a></p>\n", landingSiteLink, link("site"), title)
		} else {
			fmt.Fprintf(&b, "<p>%s</p>\n", title)
		}
		var downloads strings.Builder
		for _, key := range []string{"html", "pdf", "typst", "epub"} {
			if _, ok := summary.Outputs[key]; ok {
				label := strings.ToUpper(key)
				if key == "typst" {
					label = "PDF (Typst)"
				}
				fmt.Fprintf(&downloads, "<li><a href=\"%s\">%s</a></li>\n", link(key), label)
			}
		}
		if downloads.Len() > 0 {
			fmt.Fprintf(&b, "<ul>\n%s</ul>\n", downloads.String())
		}
		b.WriteString("</section>\n")
	}
	b.WriteString("</main>\n</body>\n</html>\n")
	return utils.WriteFileAtomic(landingPath, []byte(b.String()), 0o644)
}

// landingTitle names the book in each of its languages.
func landingTitle(summaries []languageBuildSummary) string {
	var titles []string
	for _, summary := range summaries {
		if summary.Title != "" && !slices.Contains(titles, summary.Title) {
			titles = append(titles, summary.Title)
		}
	}
	if len(titles) == 0 {
		return summaries[0].Name
	}
	return strings.Join(titles, " · ")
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
