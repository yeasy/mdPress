// Package crossref provides cross-reference and auto-numbering functionality.
// It supports numbering and referencing figures, tables, and sections, replacing placeholders in HTML with actual numbers.
package crossref

import (
	"fmt"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"

	nethtml "golang.org/x/net/html"

	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/pkg/utils"
)

// Package-level compiled regexps to avoid recompilation per call.
//
// A reference ID may use every character a heading id can hold — generated
// ids keep Unicode letters and digits, '-' and '_', and a custom {#id} may hold
// more — so the placeholder accepts anything up to the closing braces except
// whitespace, braces, quotes and angle brackets. In HTML text the ID is
// entity-escaped ("a&amp;b") and is unescaped before lookup.
var (
	refPlaceholderRegexp = regexp.MustCompile(`\{\{ref:([^\s{}<>"']+)\}\}`)
	figureCaptionRegexp  = regexp.MustCompile(`(?s)<figure\s+id="([^"]+)"([^>]*)>(.*?)</figure>`)
	tableCaptionRegexp   = regexp.MustCompile(`(?s)<table\s+id="([^"]+)"([^>]*)>(.*?)</table>`)
	figcaptionRegexp     = regexp.MustCompile(`(?s)<figcaption[^>]*>(.*?)</figcaption>`)
	captionRegexp        = regexp.MustCompile(`(?s)<caption[^>]*>(.*?)</caption>`)
	imgAltRegexp         = regexp.MustCompile(`(?s)<img[^>]*\salt="([^"]*)"`)
)

// referenceType defines reference type constants.
type referenceType string

const (
	typeFigure  referenceType = "figure"  // Figure
	typeTable   referenceType = "table"   // Table
	typeSection referenceType = "section" // Section
)

// Reference represents a tracked reference object.
type Reference struct {
	Type      referenceType // Reference type (figure, table, or section)
	ID        string        // Unique identifier
	Number    int           // Auto-assigned number
	Title     string        // Title or description
	Level     int           // Heading level for sections; 0 for other types
	NumberStr string        // Hierarchical number string, e.g. "1.2.3" (sections only)
}

// Resolver manages all cross-references and auto-numbering.
type Resolver struct {
	mu       sync.RWMutex          // Mutex for concurrent access
	figures  map[string]*Reference // Figure ID to reference mapping
	tables   map[string]*Reference // Table ID to reference mapping
	sections map[string]*Reference // Section ID to its first registration
	// chapterSections maps a chapter key to its own sections, so a section ID
	// repeated across chapters ("overview") resolves to the heading in the
	// chapter that refers to it.
	chapterSections map[string]map[string]*Reference
	figCount        int                 // Figure counter
	tabCount        int                 // Table counter
	sectionCounts   map[int]int         // Section counters by heading level
	labels          i18n.CrossRefLabels // Localized "Figure"/"Table"/"Section" wording
}

// NewResolver creates a new cross-reference resolver instance labeling
// references in English, the default book language.
func NewResolver() *Resolver {
	return NewResolverForLanguage("")
}

// NewResolverForLanguage creates a resolver whose labels and captions follow
// the book's language code (book.language), e.g. "Figure 1" or "图1".
func NewResolverForLanguage(lang string) *Resolver {
	return &Resolver{
		figures:         make(map[string]*Reference),
		tables:          make(map[string]*Reference),
		sections:        make(map[string]*Reference),
		chapterSections: make(map[string]map[string]*Reference),
		sectionCounts:   make(map[int]int),
		labels:          i18n.CrossRefLabelsFor(lang),
	}
}

// RegisterFigure registers a figure and returns its auto-assigned number.
// The id parameter is the figure's unique identifier (typically used for HTML anchors).
// The title parameter is the figure's caption or description.
func (r *Resolver) RegisterFigure(id, title string) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Check if already registered.
	if ref, exists := r.figures[id]; exists {
		return ref.Number
	}

	r.figCount++
	ref := &Reference{
		Type:   typeFigure,
		ID:     id,
		Number: r.figCount,
		Title:  title,
		Level:  0,
	}

	r.figures[id] = ref
	return r.figCount
}

// RegisterTable registers a table and returns its auto-assigned number.
// The id parameter is the table's unique identifier.
// The title parameter is the table's caption or description.
func (r *Resolver) RegisterTable(id, title string) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Check if already registered.
	if ref, exists := r.tables[id]; exists {
		return ref.Number
	}

	r.tabCount++
	ref := &Reference{
		Type:   typeTable,
		ID:     id,
		Number: r.tabCount,
		Title:  title,
		Level:  0,
	}

	r.tables[id] = ref
	return r.tabCount
}

// RegisterSection registers a section that belongs to no particular chapter;
// see RegisterChapterSection.
func (r *Resolver) RegisterSection(id, title string, level int) {
	r.RegisterChapterSection("", id, title, level)
}

// RegisterChapterSection registers a section heading of the given chapter.
// The chapter parameter is any stable key for the chapter (its file path);
// the id parameter is the heading's anchor id; the title parameter is the
// heading text; the level parameter is the heading level (1-6), used for
// hierarchical numbering.
//
// Hierarchical numbering example:
// Level 1: 1. 2. 3. ...
// Level 2: 1.1. 1.2. 2.1. ...
// Level 3: 1.1.1. 1.1.2. ...
//
// Every call is a heading in the book and advances the numbering, even when
// its id was registered before: heading ids are unique only within a chapter,
// so two chapters that both have an "Overview" section register "overview"
// twice, and skipping the second one shifted the number of every later
// section. An id resolves to its own chapter's heading first and otherwise to
// its first registration.
func (r *Resolver) RegisterChapterSection(chapter, id, title string, level int) {
	r.RegisterNumberedChapterSection(chapter, id, title, level, "")
}

// RegisterNumberedChapterSection registers a section heading whose number
// the book already shows, generated or written by the author, so that a
// reference to it prints that same number. An empty number falls back to the
// numbering by heading level described at RegisterChapterSection.
func (r *Resolver) RegisterNumberedChapterSection(chapter, id, title string, level int, number string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Reset counters for deeper levels.
	for lv := level + 1; lv <= 6; lv++ {
		delete(r.sectionCounts, lv)
	}

	// Increment the counter for the current level.
	r.sectionCounts[level]++

	// Build hierarchical number.
	var numbers []string
	for lv := 1; lv <= level; lv++ {
		if count, ok := r.sectionCounts[lv]; ok {
			numbers = append(numbers, strconv.Itoa(count))
		} else {
			numbers = append(numbers, "0")
		}
	}

	ref := &Reference{
		Type:      typeSection,
		ID:        id,
		Number:    r.sectionCounts[level],
		Title:     title,
		Level:     level,
		NumberStr: strings.Join(numbers, "."), // e.g. "1.2.3"
	}
	if number != "" {
		ref.NumberStr = number
	}

	if _, exists := r.sections[id]; !exists {
		r.sections[id] = ref
	}
	if chapter == "" {
		return
	}
	own := r.chapterSections[chapter]
	if own == nil {
		own = make(map[string]*Reference)
		r.chapterSections[chapter] = own
	}
	if _, exists := own[id]; !exists {
		own[id] = ref
	}
}

// RegisterFromHTML registers every identified <figure> and <table> found in
// the given HTML, in document order, so that {{ref:...}} placeholders and
// auto-captions work without the author numbering anything by hand. Callers
// run it over the whole book before resolving any placeholder.
//
// Titles are taken from an existing <figcaption>/<caption>, falling back to
// the image's alt text, so a generated caption repeats what the author wrote
// instead of being blank.
func (r *Resolver) RegisterFromHTML(htmlContent string) {
	r.Register(FindCaptioned(htmlContent))
}

// Captioned lists the identified figures and tables of one chapter.
type Captioned struct{ figures, tables []captioned }

type captioned struct{ id, title string }

// IDs lists a chapter's figure and table anchors in registration order.
// Retain duplicates so the editor can omit ambiguous destinations.
func (c Captioned) IDs() []string {
	ids := make([]string, 0, len(c.figures)+len(c.tables))
	for _, figure := range c.figures {
		ids = append(ids, figure.id)
	}
	for _, table := range c.tables {
		ids = append(ids, table.id)
	}
	return ids
}

// FindCaptioned looks for what RegisterFromHTML registers. It needs no
// Resolver, so chapters can be searched at the same time and registered in
// order afterwards.
func FindCaptioned(htmlContent string) Captioned {
	var found Captioned
	if strings.Contains(htmlContent, "<figure") {
		for _, m := range figureCaptionRegexp.FindAllStringSubmatch(htmlContent, -1) {
			found.figures = append(found.figures, captioned{m[1], figureTitle(m[3])})
		}
	}
	if strings.Contains(htmlContent, "<table") {
		for _, m := range tableCaptionRegexp.FindAllStringSubmatch(htmlContent, -1) {
			found.tables = append(found.tables, captioned{m[1], innerText(captionRegexp, m[3])})
		}
	}
	return found
}

// Register numbers the figures and tables of a chapter, after those of the
// chapters registered before it.
func (r *Resolver) Register(found Captioned) {
	for _, figure := range found.figures {
		r.RegisterFigure(figure.id, figure.title)
	}
	for _, table := range found.tables {
		r.RegisterTable(table.id, table.title)
	}
}

// figureTitle derives a figure's title from its own caption, or from the alt
// text of the image it wraps.
func figureTitle(content string) string {
	if title := innerText(figcaptionRegexp, content); title != "" {
		return title
	}
	if m := imgAltRegexp.FindStringSubmatch(content); m != nil {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

// innerText returns the plain text of the first match of pattern in content.
func innerText(pattern *regexp.Regexp, content string) string {
	m := pattern.FindStringSubmatch(content)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(utils.StripHTMLTags(m[1])))
}

// Resolve looks up reference information by ID.
// Returns the found Reference pointer, or an error if not found.
func (r *Resolver) Resolve(id string) (*Reference, error) {
	return r.ResolveInChapter("", id)
}

// ResolveInChapter looks up a reference made from inside the given chapter:
// figures first, then tables, then the chapter's own section with that id,
// then the first section registered with it.
func (r *Resolver) ResolveInChapter(chapter, id string) (*Reference, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if ref, ok := r.figures[id]; ok {
		return ref, nil
	}
	if ref, ok := r.tables[id]; ok {
		return ref, nil
	}
	if chapter != "" {
		if ref, ok := r.chapterSections[chapter][id]; ok {
			return ref, nil
		}
	}
	if ref, ok := r.sections[id]; ok {
		return ref, nil
	}

	return nil, fmt.Errorf("reference not found: %s", id)
}

// ProcessHTML replaces {{ref:id}} placeholders with links to the referenced
// figure, table or section, labeled in the book's language ("Figure 1",
// "图1", "§1.2.3"). Placeholders whose ID is unknown are left as-is; use
// ProcessHTMLWithUnresolved to learn about them.
//
// Example:
// Input: "As shown in {{ref:fig_demo}}, ..."
// Output: "As shown in <a href=\"#fig_demo\" class=\"ref-figure\">Figure 1</a>, ..."
func (r *Resolver) ProcessHTML(html string) string {
	out, _ := r.ProcessHTMLWithUnresolved(html)
	return out
}

// ProcessHTMLWithUnresolved is ProcessHTML plus the IDs it could not resolve,
// in order of first appearance. A placeholder that stays in the text is
// printed verbatim to the reader, so callers report these rather than
// shipping "{{ref:fig_x}}" in the book.
func (r *Resolver) ProcessHTMLWithUnresolved(html string) (string, []string) {
	return r.ProcessChapterHTMLWithUnresolved("", html)
}

// ProcessChapterHTMLWithUnresolved is ProcessHTMLWithUnresolved for the HTML
// of one chapter: section IDs resolve to that chapter's own headings first
// (see ResolveInChapter).
//
// Placeholders are replaced by context. In text they become links. Inside an
// attribute value (an image's alt text, a title) they become the plain label,
// since a link there would break the tag. Inside code (<pre>, <code>, <kbd>,
// <samp>) and raw-text elements (<script>, <style>, <textarea>) they are a
// sample of the syntax, not a reference, and are neither replaced nor
// reported.
func (r *Resolver) ProcessChapterHTMLWithUnresolved(chapter, htmlStr string) (string, []string) {
	if !strings.Contains(htmlStr, "{{ref:") {
		return htmlStr, nil
	}
	p := placeholderPass{r: r, chapter: chapter, seen: make(map[string]bool)}
	var b strings.Builder
	b.Grow(len(htmlStr) + len(htmlStr)/8)
	z := nethtml.NewTokenizer(strings.NewReader(htmlStr))
	var skipTag string // element whose content is left alone
	skipDepth := 0     // nesting depth of skipTag
	for {
		tt := z.Next()
		if tt == nethtml.ErrorToken {
			if z.Err() != io.EOF {
				return htmlStr, nil
			}
			return b.String(), p.unresolved
		}
		raw := string(z.Raw())
		switch tt {
		case nethtml.TextToken:
			if skipDepth == 0 {
				raw = p.replace(raw, true)
			}
		case nethtml.StartTagToken, nethtml.SelfClosingTagToken:
			name, _ := z.TagName()
			if skipDepth > 0 {
				if tt == nethtml.StartTagToken && string(name) == skipTag {
					skipDepth++
				}
				break
			}
			raw = p.replace(raw, false)
			if tt == nethtml.StartTagToken && isCodeElement(string(name)) {
				skipTag, skipDepth = string(name), 1
			}
		case nethtml.EndTagToken:
			if skipDepth > 0 {
				if name, _ := z.TagName(); string(name) == skipTag {
					skipDepth--
				}
			}
		}
		b.WriteString(raw)
	}
}

// isCodeElement reports whether an element's content is code or raw text, in
// which a placeholder is shown, not resolved.
func isCodeElement(name string) bool {
	switch name {
	case "pre", "code", "kbd", "samp", "script", "style", "textarea":
		return true
	}
	return false
}

// placeholderPass carries the state of one ProcessChapterHTMLWithUnresolved
// call.
type placeholderPass struct {
	r          *Resolver
	chapter    string
	seen       map[string]bool
	unresolved []string
}

// replace substitutes the placeholders in one text run (asLink) or one tag
// (plain labels), recording the IDs it cannot resolve.
func (p *placeholderPass) replace(s string, asLink bool) string {
	matches := refPlaceholderRegexp.FindAllStringSubmatchIndex(s, -1)
	if matches == nil {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 32*len(matches))
	last := 0
	for _, m := range matches {
		b.WriteString(s[last:m[0]])
		last = m[1]
		id := html.UnescapeString(s[m[2]:m[3]])
		ref, err := p.r.ResolveInChapter(p.chapter, id)
		if err != nil {
			if !p.seen[id] {
				p.seen[id] = true
				p.unresolved = append(p.unresolved, id)
			}
			b.WriteString(s[m[0]:m[1]])
			continue
		}
		label, class := p.r.label(ref)
		if asLink {
			fmt.Fprintf(&b, `<a href="#%s" class="%s">%s</a>`, utils.EscapeAttr(ref.ID), class, utils.EscapeHTML(label))
		} else {
			b.WriteString(utils.EscapeAttr(label))
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// PlaceholderPattern matches a {{ref:id}} placeholder; its first group is
// the id, entity-escaped when it was read from HTML text.
var PlaceholderPattern = refPlaceholderRegexp

// ReferenceText returns the text a {{ref:id}} placeholder written in chapter
// resolves to ("Figure 1", "§1.2"), as ProcessChapterHTMLWithUnresolved prints
// it, for outputs that are not made from the HTML (Typst).
func (r *Resolver) ReferenceText(chapter, id string) (string, bool) {
	ref, err := r.ResolveInChapter(chapter, id)
	if err != nil {
		return "", false
	}
	text, _ := r.label(ref)
	return text, true
}

// CaptionText returns the plain-text caption AddCaptions gives the figure or
// table registered as id ("Figure 1: Architecture"), or false when id names
// neither.
func (r *Resolver) CaptionText(id string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if ref, ok := r.figures[id]; ok {
		return r.labels.FigureLabel(ref.Number) + plainCaptionSuffix(ref.Title), true
	}
	if ref, ok := r.tables[id]; ok {
		return r.labels.TableLabel(ref.Number) + plainCaptionSuffix(ref.Title), true
	}
	return "", false
}

func plainCaptionSuffix(title string) string {
	if strings.TrimSpace(title) == "" {
		return ""
	}
	return ": " + title
}

// label returns the reader-facing text of a reference ("Figure 1", "§1.2")
// and the class of the link that carries it.
func (r *Resolver) label(ref *Reference) (text, class string) {
	switch ref.Type {
	case typeFigure:
		return r.labels.FigureLabel(ref.Number), "ref-figure"
	case typeTable:
		return r.labels.TableLabel(ref.Number), "ref-table"
	default:
		if ref.NumberStr != "" {
			return "§" + ref.NumberStr, "ref-section"
		}
		return r.labels.SectionLabel(ref.Number), "ref-section"
	}
}

// AddCaptions adds numbered captions to figures and tables.
// Processes HTML like <figure id="fig_1"><img ...></figure>
// and adds <figcaption>图1: Title</figcaption>.
//
// Example:
// Input: <figure id="fig_demo"><img src="demo.png"></figure>
// Output: <figure id="fig_demo"><img src="demo.png"><figcaption>图1: Demo</figcaption></figure>
func (r *Resolver) AddCaptions(html string) string {
	// Copy both maps in a single atomic snapshot
	r.mu.RLock()
	figuresCopy := make(map[string]*Reference, len(r.figures))
	for id, ref := range r.figures {
		figuresCopy[id] = ref
	}
	tablesCopy := make(map[string]*Reference, len(r.tables))
	for id, ref := range r.tables {
		tablesCopy[id] = ref
	}
	r.mu.RUnlock()

	// Add captions to figures.
	html = r.addFigureCaptions(html, figuresCopy)

	// Add captions to tables.
	html = r.addTableCaptions(html, tablesCopy)

	return html
}

// addFigureCaptions adds captions to figure elements.
func (r *Resolver) addFigureCaptions(html string, figures map[string]*Reference) string {
	return replaceAllSubmatch(figureCaptionRegexp, html, func(m []string) (string, bool) {
		id, attrs, content := m[1], m[2], m[3]

		// Look up the reference for this ID; skip if a figcaption already
		// exists (avoid duplicates).
		ref, ok := figures[id]
		if !ok || strings.Contains(content, "<figcaption") {
			return "", false
		}

		caption := fmt.Sprintf(`<figcaption>%s%s</figcaption>`,
			utils.EscapeHTML(r.labels.FigureLabel(ref.Number)), captionSuffix(ref.Title))
		return fmt.Sprintf(`<figure id="%s"%s>%s%s</figure>`,
			utils.EscapeAttr(id), attrs, content, caption), true
	})
}

// addTableCaptions adds captions to table elements.
func (r *Resolver) addTableCaptions(html string, tables map[string]*Reference) string {
	return replaceAllSubmatch(tableCaptionRegexp, html, func(m []string) (string, bool) {
		id, attrs, content := m[1], m[2], m[3]

		// Look up the reference for this ID; skip if a caption already
		// exists (avoid duplicates).
		ref, ok := tables[id]
		if !ok || strings.Contains(content, "<caption") {
			return "", false
		}

		caption := fmt.Sprintf(`<caption>%s%s</caption>`,
			utils.EscapeHTML(r.labels.TableLabel(ref.Number)), captionSuffix(ref.Title))
		return fmt.Sprintf(`<table id="%s"%s>%s%s</table>`,
			utils.EscapeAttr(id), attrs, caption, content), true
	})
}

// replaceAllSubmatch replaces every match of re in s with what fn returns for
// its submatches, matching once per occurrence. When fn reports false the
// match is kept as is.
func replaceAllSubmatch(re *regexp.Regexp, s string, fn func(m []string) (string, bool)) string {
	locs := re.FindAllStringSubmatchIndex(s, -1)
	if locs == nil {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 64*len(locs))
	last := 0
	sub := make([]string, re.NumSubexp()+1)
	for _, loc := range locs {
		for i := range sub {
			sub[i] = ""
			if loc[2*i] >= 0 {
				sub[i] = s[loc[2*i]:loc[2*i+1]]
			}
		}
		b.WriteString(s[last:loc[0]])
		if out, ok := fn(sub); ok {
			b.WriteString(out)
		} else {
			b.WriteString(sub[0])
		}
		last = loc[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// captionSuffix renders the ": Title" part of a caption, omitting it when the
// element has no title so the caption does not end in a dangling colon.
func captionSuffix(title string) string {
	if strings.TrimSpace(title) == "" {
		return ""
	}
	return ": " + utils.EscapeHTML(title)
}

// GetAllReferences returns all registered references (for debugging or building reference lists).
// Priority matches Resolve: figures > tables > sections. If the same ID exists in
// multiple categories, only the highest-priority entry is returned.
func (r *Resolver) GetAllReferences() map[string]*Reference {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make(map[string]*Reference)

	// Insert in reverse priority order so higher-priority entries overwrite lower ones.
	for id, ref := range r.sections {
		result[id] = ref
	}
	for id, ref := range r.tables {
		result[id] = ref
	}
	for id, ref := range r.figures {
		result[id] = ref
	}

	return result
}

// Reset clears all references and reinitializes the resolver.
// Used when processing multiple independent documents.
func (r *Resolver) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.figures = make(map[string]*Reference)
	r.tables = make(map[string]*Reference)
	r.sections = make(map[string]*Reference)
	r.chapterSections = make(map[string]map[string]*Reference)
	r.figCount = 0
	r.tabCount = 0
	r.sectionCounts = make(map[int]int)
}
