package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/pkg/utils"
)

// Output preferences for the language switch. It links each other language to
// the same kind of output the reader is in: from a site page to the other
// language's site, from the single-file HTML to the other language's
// single-file HTML, falling back to whichever exists.
var (
	singleFileOutputPreference = []string{"html", "site"}
	siteOutputPreference       = []string{"site", "html"}
)

// The templates leave these slots. Only a multi-language build fills them.
const (
	languageLinkSlot     = `<template id="mdpress-language-link"></template>`
	languageMenuSlot     = `<template id="mdpress-language-menu" hidden></template>`
	languageSwitcherSlot = `<template id="mdpress-language-switcher"></template>`
)

var canonicalLink = regexp.MustCompile(`<link rel="canonical" href="([^"]*)">`)

const generatedPage = `<meta name="generator" content="mdPress">`

// languageSite is one language's generated site: the canonical address each
// page declares ("" without output.site_url), by slash path below the site.
type languageSite struct {
	dir   string
	pages map[string]string
}

// preferredLanguageFile returns the output of summary to link to: the first of
// order that was built.
func preferredLanguageFile(summary languageBuildSummary, order []string) string {
	for _, key := range order {
		if target, ok := summary.Outputs[key]; ok {
			return target
		}
	}
	return ""
}

// errOtherLinks reports a page that was taken over from the preview before
// although its links to the other languages are no longer the same.
var errOtherLinks = errors.New("the links between the languages changed")

func injectMultilingualSwitchers(summaries []languageBuildSummary, memory *PreviewMemory) error {
	if len(summaries) < 2 {
		return nil
	}
	sites := make([]*languageSite, len(summaries))
	for i, summary := range summaries {
		index, ok := summary.Outputs["site"]
		if !ok {
			continue
		}
		site, err := scanLanguageSite(filepath.Dir(index), summaries)
		if err != nil {
			return fmt.Errorf("read the %s site: %w", summary.Dir, err)
		}
		sites[i] = site
	}
	for i, summary := range summaries {
		if htmlPath, ok := summary.Outputs["html"]; ok {
			links, err := languageFileLinks(filepath.Dir(htmlPath), summaries, i, singleFileOutputPreference, "toolbar-btn toolbar-language")
			if err != nil {
				return fmt.Errorf("link %s to the other languages: %w", htmlPath, err)
			}
			if err := rewriteOutput(htmlPath, strings.NewReplacer(languageSwitcherSlot, links)); err != nil {
				return fmt.Errorf("link %s to the other languages: %w", htmlPath, err)
			}
		}
		if sites[i] == nil {
			continue
		}
		if err := linkLanguageSite(summaries, sites, i, memory.pagesOf(summary.Path)); err != nil {
			return fmt.Errorf("link the %s site to the other languages: %w", summary.Dir, err)
		}
	}
	return nil
}

// scanLanguageSite lists the pages of the site in dir, without those of
// languages published below it.
func scanLanguageSite(dir string, summaries []languageBuildSummary) (*languageSite, error) {
	site := &languageSite{dir: dir, pages: map[string]string{}}
	var files []string
	err := filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && file != dir && slices.ContainsFunc(summaries, func(s languageBuildSummary) bool {
			return s.Outputs["site"] != "" && filepath.Dir(s.Outputs["site"]) == file
		}) {
			return fs.SkipDir
		}
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(file), ".html") {
			files = append(files, file)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	heads, errs := make([]string, len(files)), make([]error, len(files))
	utils.ForEach(len(files), func(i int) { heads[i], errs[i] = readHead(files[i]) })
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for i, file := range files {
		// Files copied from static/ are not pages of the book.
		if !strings.Contains(heads[i], generatedPage) {
			continue
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return nil, err
		}
		canonical := ""
		if m := canonicalLink.FindStringSubmatch(heads[i]); m != nil {
			canonical = m[1]
		}
		site.pages[filepath.ToSlash(rel)] = canonical
	}
	return site, nil
}

// readHead returns a page up to </head>.
func readHead(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck
	buf, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return "", err
	}
	head, _, _ := strings.Cut(string(buf), "</head>")
	return head, nil
}

// counterpart finds the page of the site that stands for page in another
// language: the same file, the opening page of its chapter, or the home page.
func (site *languageSite) counterpart(page string) (target string, same bool) {
	if _, ok := site.pages[page]; ok {
		return page, true
	}
	for dir := path.Dir(page); dir != "."; dir = path.Dir(dir) {
		opening := path.Join(dir, "index.html")
		if _, ok := site.pages[opening]; ok {
			return opening, false
		}
	}
	return "index.html", false
}

func linkLanguageSite(summaries []languageBuildSummary, sites []*languageSite, current int, pages *output.PageMemory) error {
	site := sites[current]
	names := slices.Sorted(maps.Keys(site.pages))
	link := func(page string) error {
		canonical := site.pages[page]
		pageDir := filepath.Dir(filepath.Join(site.dir, filepath.FromSlash(page)))
		var links []languageLink
		var alternates []languageAlternate
		for i, summary := range summaries {
			link := languageLink{languageBuildSummary: summary, current: i == current}
			target := preferredLanguageFile(summary, siteOutputPreference)
			if sites[i] != nil {
				name, same := sites[i].counterpart(page)
				target = filepath.Join(sites[i].dir, filepath.FromSlash(name))
				if same && sites[i].pages[name] != "" {
					alternates = append(alternates, languageAlternate{summary.Language, sites[i].pages[name]})
				}
			}
			if target == "" {
				continue
			}
			rel, err := filepath.Rel(pageDir, target)
			if err != nil {
				return err
			}
			link.href = filepath.ToSlash(rel)
			links = append(links, link)
		}
		replacements := []string{
			languageLinkSlot, languageHeaderLink(links),
			languageMenuSlot, languageMenu(links, summaries[current].Language),
		}
		// Pages that translate each other say so to search engines, which
		// accept absolute addresses only.
		if canonical != "" && len(alternates) > 1 {
			fallback := ""
			if root := defaultLanguageURL(summaries); root != "" && canonical == siteHomeURL(summaries[current]) {
				fallback = root
			}
			tag := `<link rel="canonical" href="` + canonical + `">`
			replacements = append(replacements, tag, tag+"\n"+strings.TrimSuffix(languageAlternates(alternates, fallback), "\n"))
		}
		key := utils.StableHash(replacements...)
		if links, taken := pages.TakenOver(page); taken {
			if links != key {
				return errOtherLinks
			}
			return nil
		}
		html, err := fillOutput(filepath.Join(site.dir, filepath.FromSlash(page)), strings.NewReplacer(replacements...))
		if err != nil {
			return err
		}
		pages.Linked(page, key, html)
		return nil
	}
	errs := make([]error, len(names))
	utils.ForEach(len(names), func(i int) { errs[i] = link(names[i]) })
	if err := errors.Join(errs...); err != nil {
		return err
	}
	// The page for missing addresses has no toolbar, and no counterpart.
	notFound := filepath.Join(site.dir, "404.html")
	links, err := languageFileLinks(site.dir, summaries, current, siteOutputPreference, "notfound-language")
	if err != nil {
		return err
	}
	return rewriteOutput(notFound, strings.NewReplacer(languageSwitcherSlot, links))
}

type languageLink struct {
	languageBuildSummary
	href    string
	current bool
}

func (l languageLink) attributes() string {
	code := utils.EscapeHTML(l.Language)
	return fmt.Sprintf(`href="%s" lang="%s" hreflang="%s" data-mdpress-language="%s"`, utils.EscapeHTML(l.href), code, code, code)
}

// languageHeaderLink is the toolbar's one-tap switch in a two-language book.
// More languages would crowd the toolbar, so they stay in the menu.
func languageHeaderLink(links []languageLink) string {
	if len(links) != 2 {
		return ""
	}
	for _, link := range links {
		if !link.current {
			name := utils.EscapeHTML(link.Name)
			return fmt.Sprintf(`<a class="header-language" %s title="%s" aria-label="%s">%s</a>`,
				link.attributes(), name, name, utils.EscapeHTML(languageShortName(link, links)))
		}
	}
	return ""
}

func languageMenu(links []languageLink, uiLanguage string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<nav class="header-languages" aria-label="%s">`, utils.EscapeHTML(i18n.UIFor(uiLanguage).Language))
	for _, link := range links {
		if link.current {
			fmt.Fprintf(&b, `<span lang="%s" aria-current="true">%s</span>`, utils.EscapeHTML(link.Language), utils.EscapeHTML(link.Name))
		} else {
			fmt.Fprintf(&b, `<a %s>%s</a>`, link.attributes(), utils.EscapeHTML(link.Name))
		}
	}
	b.WriteString(`</nav>`)
	return b.String()
}

// languageFileLinks links a page that has no counterpart of its own, such as
// the single-file HTML, to the other languages.
func languageFileLinks(dir string, summaries []languageBuildSummary, current int, order []string, class string) (string, error) {
	var links []languageLink
	for i, summary := range summaries {
		target := preferredLanguageFile(summary, order)
		if i == current || target == "" {
			continue
		}
		rel, err := filepath.Rel(dir, target)
		if err != nil {
			return "", err
		}
		links = append(links, languageLink{languageBuildSummary: summary, href: filepath.ToSlash(rel)})
	}
	var b strings.Builder
	for _, link := range links {
		fmt.Fprintf(&b, `<a class="%s" %s>%s</a>`, class, link.attributes(), utils.EscapeHTML(link.Name))
	}
	return b.String(), nil
}

// languageShortName is a language's toolbar label: 中, EN, 日.
func languageShortName(link languageLink, links []languageLink) string {
	tag := strings.ToLower(link.Language)
	primary, _, _ := strings.Cut(tag, "-")
	switch primary {
	case "":
		return link.Name
	case "zh":
		for _, other := range links {
			if other.href != link.href && strings.HasPrefix(strings.ToLower(other.Language), "zh") {
				if strings.Contains(tag, "tw") || strings.Contains(tag, "hk") || strings.Contains(tag, "hant") {
					return "繁"
				}
				return "简"
			}
		}
		return "中"
	case "ja":
		return "日"
	case "ko":
		return "한"
	}
	return strings.ToUpper(primary)
}

type languageAlternate struct{ language, href string }

func languageAlternates(alternates []languageAlternate, fallback string) string {
	var b strings.Builder
	for _, alternate := range alternates {
		// The address comes from a page's canonical link, already escaped.
		fmt.Fprintf(&b, "<link rel=\"alternate\" hreflang=\"%s\" href=\"%s\">\n", utils.EscapeHTML(alternate.language), alternate.href)
	}
	if fallback != "" {
		fmt.Fprintf(&b, "<link rel=\"alternate\" hreflang=\"x-default\" href=\"%s\">\n", fallback)
	}
	return b.String()
}

// siteHomeURL is the public address of a language's site, escaped for HTML.
func siteHomeURL(summary languageBuildSummary) string { return utils.EscapeHTML(siteBaseURL(summary)) }

func siteBaseURL(summary languageBuildSummary) string {
	base := strings.TrimRight(strings.TrimSpace(summary.SiteURL), "/")
	if base == "" {
		return ""
	}
	return base + "/"
}

func homeAlternates(summaries []languageBuildSummary) []languageAlternate {
	var alternates []languageAlternate
	for _, summary := range summaries {
		if home := siteHomeURL(summary); home != "" && summary.Outputs["site"] != "" {
			alternates = append(alternates, languageAlternate{summary.Language, home})
		}
	}
	if len(alternates) < 2 {
		return nil
	}
	return alternates
}

// multilingualRootURL is the public address of the page that picks a
// language, known when every site_url names its language's directory below it.
func multilingualRootURL(summaries []languageBuildSummary) string {
	root := ""
	for i, summary := range summaries {
		below := "/"
		if summary.Path != i18n.RootDir {
			below = "/" + summary.Path + "/"
		}
		base, ok := strings.CutSuffix(siteHomeURL(summary), below)
		if !ok || (i > 0 && base != root) {
			return ""
		}
		root = base
	}
	return root + "/"
}

// defaultLanguageIndex is the language LANGS.md marks (default), or -1.
func defaultLanguageIndex(summaries []languageBuildSummary) int {
	return slices.IndexFunc(summaries, func(s languageBuildSummary) bool { return s.Default })
}

// defaultLanguageURL is the hreflang="x-default" address: the home page of
// the (default) language, which the root only points to, or else the root.
func defaultLanguageURL(summaries []languageBuildSummary) string {
	if i := defaultLanguageIndex(summaries); i >= 0 && summaries[i].Outputs["site"] != "" {
		if home := siteHomeURL(summaries[i]); home != "" {
			return home
		}
	}
	return multilingualRootURL(summaries)
}

// languageRedirectScript opens the book in the language chosen last time, or
// else the (default) language when LANGS.md marks one, or else the first of
// the browser's languages it has, or its first language. The address ending
// in #languages keeps the list of every output in view.
func languageRedirectScript(landingDir string, summaries []languageBuildSummary) (string, error) {
	type edition struct {
		Lang string `json:"lang"`
		Href string `json:"href"`
	}
	var editions []edition
	pinned := false
	for i, summary := range summaries {
		target := preferredLanguageFile(summary, siteOutputPreference)
		if target == "" {
			continue
		}
		rel, err := filepath.Rel(landingDir, target)
		if err != nil {
			return "", err
		}
		e := edition{strings.ToLower(summary.Language), filepath.ToSlash(rel)}
		if i == defaultLanguageIndex(summaries) {
			// The fallback comes first, and the browser's languages are
			// not asked: the root points to this language.
			editions = slices.Insert(editions, 0, e)
			pinned = true
		} else {
			editions = append(editions, e)
		}
	}
	if len(editions) == 0 {
		return "", nil
	}
	data, err := json.Marshal(editions) // Escapes <, > and & for the script.
	if err != nil {
		return "", err
	}
	return `<script>(function () {
  if (location.hash === '#languages') return;
  var editions = ` + string(data) + `;
  var wanted = ` + pinnedJS(pinned) + `;
  try { wanted.unshift(localStorage.getItem('mdpress-language') || ''); } catch (e) {}
  function match(tag) {
    tag = tag.toLowerCase();
    var primary = tag.split('-')[0];
    return tag && (editions.filter(function (e) { return e.lang === tag; })[0] ||
      editions.filter(function (e) { return e.lang.split('-')[0] === primary; })[0]);
  }
  location.replace((wanted.map(match).filter(Boolean)[0] || editions[0]).href);
})();</script>
`, nil
}

func pinnedJS(pinned bool) string {
	if pinned {
		return "[]"
	}
	return "Array.prototype.slice.call(navigator.languages || [navigator.language || ''])"
}

// defaultLanguageRefresh sends readers without scripts, and crawlers that
// run none, to the (default) language.
func defaultLanguageRefresh(landingDir string, summaries []languageBuildSummary) (string, error) {
	i := defaultLanguageIndex(summaries)
	if i < 0 {
		return "", nil
	}
	target := preferredLanguageFile(summaries[i], siteOutputPreference)
	if target == "" {
		return "", nil
	}
	rel, err := filepath.Rel(landingDir, target)
	if err != nil {
		return "", err
	}
	href := utils.EscapeHTML(filepath.ToSlash(rel))
	return `<noscript><meta http-equiv="refresh" content="0; url=` + href + `"></noscript>` + "\n", nil
}

const landingStyle = `<style>
body { margin: 0; font: 1rem/1.6 -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", "Noto Sans SC", sans-serif; }
main { display: grid; gap: 2rem; max-width: 32rem; margin: 0 auto; padding: 18vh 1.5rem 3rem; }
h2 { margin: 0; font-size: 1.15rem; }
p { margin: .15rem 0 .5rem; opacity: .7; }
ul { display: flex; flex-wrap: wrap; gap: .25rem 1.25rem; margin: 0; padding: 0; list-style: none; }
</style>
`

// rewriteOutput fills a generated page's slots. A page that was not built, or
// has none, is left alone.
func rewriteOutput(file string, replacer *strings.Replacer) error {
	_, err := fillOutput(file, replacer)
	return err
}

// fillOutput is rewriteOutput that returns the page.
func fillOutput(file string, replacer *strings.Replacer) ([]byte, error) {
	const maxOutputHTMLSize = 256 * 1024 * 1024
	info, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Size() > maxOutputHTMLSize {
		return nil, fmt.Errorf("output file %s too large (%d bytes)", file, info.Size())
	}
	content, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	updated := replacer.Replace(string(content))
	if updated == string(content) {
		return content, nil
	}
	return []byte(updated), os.WriteFile(file, []byte(updated), 0o644)
}
