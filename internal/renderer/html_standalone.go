// html_standalone.go renders a self-contained single-page HTML document.
// The output embeds CSS and JavaScript and implements a GitBook-style three-column
// layout: left sidebar (global TOC), center content area, right in-page TOC.
//
// Additional features: dark/light/system theme toggle, code copy button with
// language label, callout boxes, full-text search (⌘K), prev/next navigation,
// image lightbox, Mermaid diagrams, and KaTeX math formulas.
package renderer

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"regexp"
	"strings"

	"github.com/yeasy/mdpress/internal/bookicon"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/theme"
	"github.com/yeasy/mdpress/pkg/utils"
)

// StandaloneHTMLRenderer renders a self-contained single-page HTML document.
type StandaloneHTMLRenderer struct {
	config *config.BookConfig
	theme  *theme.Theme
	tmpl   *template.Template
}

// standaloneData is the template data model.
type standaloneData struct {
	Title       string
	Subtitle    string
	Description string
	Author      string
	Version     string
	Language    string
	HasCover    bool // Render the synthesized cover hero section
	CoverImage  template.URL
	Icon        template.URL
	CSS         template.CSS
	Chapters    []standaloneChapter
	SidebarHTML template.HTML
	UI          i18n.UI
	// NeedsMermaid is set when a diagram was left for the browser to draw.
	NeedsMermaid bool
}

// standaloneChapter stores chapter rendering data (with prev/next navigation).
type standaloneChapter struct {
	Title     string
	Number    string
	ID        string
	Content   template.HTML
	PrevTitle string // Previous chapter title (empty if none)
	PrevID    string // Previous chapter ID
	NextTitle string // Next chapter title (empty if none)
	NextID    string // Next chapter ID
}

// standaloneSidebarChapter is a sidebar tree node.
type standaloneSidebarChapter struct {
	ChapterHTML
	Children []standaloneSidebarChapter
}

// Keep the reader's fixed controls addressable even when a chapter or
// heading has the same slug. Template expressions such as {{.ID}} are dynamic.
var standaloneControlIDs = regexp.MustCompile(`\sid="([a-z0-9_-]+)"`).FindAllStringSubmatch(standaloneDocumentTemplate, -1)

// NewStandaloneHTMLRenderer creates a single-page HTML renderer.
func NewStandaloneHTMLRenderer(cfg *config.BookConfig, thm *theme.Theme) (*StandaloneHTMLRenderer, error) {
	tmpl, err := newStandaloneTemplate(utils.ResolveCDNPlaceholders)
	if err != nil {
		return nil, fmt.Errorf("failed to parse standalone HTML template: %w", err)
	}
	return &StandaloneHTMLRenderer{
		config: cfg,
		theme:  thm,
		tmpl:   tmpl,
	}, nil
}

// Render renders the complete single-page HTML document.
func (r *StandaloneHTMLRenderer) Render(parts *RenderParts) (string, error) {
	if parts == nil {
		return "", errors.New("render parts cannot be nil")
	}

	// Every chapter lands in one document here, but heading ids are only
	// unique per chapter. Make them unique document-wide first, and remap the
	// navigation to match, so sidebar and TOC links reach the heading the
	// reader clicked rather than the first chapter that happens to use that
	// name.
	namespacer := newAnchorNamespacer()
	for _, match := range standaloneControlIDs {
		namespacer.Reserve(match[1])
	}
	navChapters := make([]ChapterHTML, len(parts.ChaptersHTML))
	copy(navChapters, parts.ChaptersHTML)
	for i, ch := range parts.ChaptersHTML {
		id := ch.ID
		if id == "" {
			id = fmt.Sprintf("chapter-%d", i+1)
		}
		navChapters[i].ID = namespacer.ReserveChapter(id, ch.TitleAnchor)
	}
	for i, ch := range parts.ChaptersHTML {
		chID := ch.ID
		if chID == "" {
			chID = fmt.Sprintf("chapter-%d", i+1)
		}
		content, mapping := namespacer.Rewrite(chID, ch.Content)
		navChapters[i].Content = content
		navChapters[i].Headings = remapHeadings(navChapters[i].Headings, mapping)
	}
	// Cross-chapter links can only be resolved once every chapter's ids are
	// known: a link may point forward into a chapter not yet namespaced.
	for i := range navChapters {
		navChapters[i].Content = namespacer.ResolveLinks(navChapters[i].Content)
	}

	// Convert chapter data and pre-compute prev/next navigation info.
	chapters := make([]standaloneChapter, 0, len(navChapters))
	var mathMarkup []string
	mathDoc := katex.Document{Cache: parts.MathCache}
	for i, ch := range navChapters {
		chID := ch.ID
		if chID == "" {
			chID = fmt.Sprintf("chapter-%d", i+1)
		}

		// Compute prev/next chapter info.
		var prevTitle, prevID, nextTitle, nextID string
		if i > 0 {
			prev := navChapters[i-1]
			prevTitle = prev.NumberedTitle()
			prevID = prev.ID
			if prevID == "" {
				prevID = fmt.Sprintf("chapter-%d", i)
			}
		}
		if i < len(navChapters)-1 {
			next := navChapters[i+1]
			nextTitle = next.NumberedTitle()
			nextID = next.ID
			if nextID == "" {
				nextID = fmt.Sprintf("chapter-%d", i+2)
			}
		}

		// Render math now, in Go, rather than shipping a CDN <script> that a
		// reader offline cannot load. Only a chapter that actually contains
		// math is touched, and only a book that contains math pays for the
		// stylesheet and its embedded fonts below.
		content := ch.Content
		if strings.Contains(content, `class="math math-`) {
			rendered, mathErrs := mathDoc.RenderMathSpans(content)
			for _, mathErr := range mathErrs {
				slog.Warn("Formula could not be rendered; KaTeX will show it as an error",
					slog.String("chapter", ch.Title), slog.String("error", mathErr.Error()))
			}
			content = rendered
			mathMarkup = append(mathMarkup, content)
		}

		chapters = append(chapters, standaloneChapter{
			Title:     ch.Title,
			Number:    ch.Number,
			ID:        chID,
			Content:   template.HTML(content),
			PrevTitle: prevTitle,
			PrevID:    prevID,
			NextTitle: nextTitle,
			NextID:    nextID,
		})
	}

	// Assemble CSS bundle (theme CSS + syntax highlighting + web layout
	// re-assertions + KaTeX + custom CSS). The web reset comes after the theme
	// CSS so PDF-oriented ToCSS rules (mm page margins, pt font sizing,
	// pre-wrap code, framed tables) cannot leak into the app shell, while
	// custom CSS stays last so users keep the final say.
	var cssBuilder strings.Builder
	if r.theme != nil {
		cssBuilder.WriteString(r.theme.ToCSS())
		cssBuilder.WriteString("\n")
		cssBuilder.WriteString(markdown.HighlightCSSLight(r.theme.CodeTheme))
		cssBuilder.WriteString("\n")
		cssBuilder.WriteString(markdown.HighlightCSSDark(r.theme.CodeTheme))
		cssBuilder.WriteString("\n")
		cssBuilder.WriteString(markdown.HighlightCSSGreen(r.theme.CodeTheme))
		cssBuilder.WriteString("\n")
		cssBuilder.WriteString(markdown.HighlightCSSGround(r.theme.CodeTheme))
		cssBuilder.WriteString("\n")
	}
	cssBuilder.WriteString("\n")
	cssBuilder.WriteString(standaloneWebReset)
	if r.theme != nil {
		// Use the same screen type scale and explicit book sizes as the site.
		cssBuilder.WriteString("\n@media screen {\n")
		cssBuilder.WriteString(r.theme.ScreenTypeCSS())
		cssBuilder.WriteString("\n}")
	}
	cssBuilder.WriteString("\n")
	// book.cover.background applies to every other format; honor it here too.
	// It has to override the dark and warm palettes as well, hence all three selectors.
	if bg := coverBackgroundColor(r.config); bg != "" {
		fmt.Fprintf(&cssBuilder, ":root, html[data-theme=\"dark\"], html[data-theme=\"warm\"] {\n  --color-cover-bg: %s;\n}\n", bg)
	}
	// The KaTeX stylesheet carries ~390 KB of base64 fonts, so it is only
	// worth its weight when the book has a formula to typeset.
	if len(mathMarkup) > 0 {
		mathCSS, err := katexInlineStylesheet(mathMarkup...)
		if err != nil {
			return "", fmt.Errorf("failed to inline KaTeX stylesheet: %w", err)
		}
		cssBuilder.WriteString(mathCSS)
		cssBuilder.WriteString("\n")
	}
	if parts.CustomCSS != "" {
		cssBuilder.WriteString(utils.SanitizeCSS(parts.CustomCSS))
		cssBuilder.WriteString("\n")
	}

	// A non-empty CoverHTML signals that output.cover is enabled; the
	// standalone layout synthesizes its own hero section from the book
	// metadata instead of embedding the cover's full HTML document.
	// TOCHTML is intentionally not rendered: the sidebar already provides
	// the complete book navigation.
	data := standaloneData{
		Title:    r.config.Book.Title,
		Subtitle: r.config.Book.Subtitle,
		// book.description is documented as metadata for "EPUB and HTML", and
		// the single-file HTML is the format meant for emailing or dropping on
		// a static host — it carried no description meta tag at all, so link
		// previews and search engines had nothing but scraped body text.
		Description: r.config.Book.Description,
		Author:      r.config.Book.Author,
		Version:     r.config.Book.Version,
		Language:    r.config.Book.Language,
		HasCover:    parts.CoverHTML != "",
		CoverImage:  r.coverImageDataURI(),
		Icon:        r.iconDataURI(),
		CSS:         template.CSS(cssBuilder.String()),
		Chapters:    chapters,
		SidebarHTML: template.HTML(r.buildSidebar(navChapters)),
		UI:          i18n.UIFor(r.config.Book.Language),

		NeedsMermaid: chaptersNeedMermaid(parts.ChaptersHTML),
	}

	// Avoid copying the entire embedded book as the buffer grows. Leave
	// a little room for the navigation and template around the chapters.
	size := len(data.CSS) + len(data.SidebarHTML) + len(data.CoverImage)
	for _, ch := range chapters {
		size += len(ch.Content)
	}
	var result strings.Builder
	result.Grow(size + size/16)
	if err := r.tmpl.Execute(&result, data); err != nil {
		return "", fmt.Errorf("failed to render standalone HTML: %w", err)
	}
	return result.String(), nil
}

// cssColorPattern matches the color notations a cover background may use.
// The standalone document embeds the value into a stylesheet, so anything
// that could terminate the declaration and inject new rules is rejected.
var cssColorPattern = regexp.MustCompile(`^(#[0-9A-Fa-f]{3,8}|[A-Za-z]+|(rgb|rgba|hsl|hsla)\([0-9A-Za-z.,%\s/+-]*\))$`)

// coverBackgroundColor returns the configured cover background color, or ""
// when it is unset or not a color literal we are willing to inline.
func coverBackgroundColor(cfg *config.BookConfig) string {
	if cfg == nil {
		return ""
	}
	bg := strings.TrimSpace(cfg.Book.Cover.Background)
	if bg == "" || !cssColorPattern.MatchString(bg) {
		return ""
	}
	return bg
}

// coverImageDataURI embeds book.cover.image into the cover hero. The document
// has to stay self-contained, so an unreadable image is dropped with a warning
// rather than left as a dangling reference.
func (r *StandaloneHTMLRenderer) coverImageDataURI() template.URL {
	if r.config == nil {
		return ""
	}
	img := strings.TrimSpace(r.config.Book.Cover.Image)
	if img == "" {
		return ""
	}
	if _, err := utils.SafeJoin(r.config.BaseDir(), img); err != nil {
		slog.Warn("Cover image is outside the project directory; skipping",
			slog.String("image", img), slog.String("error", err.Error()))
		return ""
	}
	dataURI, err := utils.ImageToBase64(r.config.ResolvePath(img))
	if err != nil {
		slog.Warn("Cover image could not be embedded; skipping",
			slog.String("image", img), slog.String("error", err.Error()))
		return ""
	}
	return template.URL(dataURI)
}

// iconDataURI is the icon of the document's browser tab: a piece of the book's
// cover or, without one, the emoji of its title, as on the site.
func (r *StandaloneHTMLRenderer) iconDataURI() template.URL {
	icon := bookicon.FromEmoji(bookicon.Emoji(r.config.Book.Title))
	dir := r.config.BaseDir()
	if cover := bookicon.Cover(dir, dir, r.config.Book.Cover.Image, r.config.Book.Title); cover != "" {
		if cut, err := bookicon.FromFile(cover); err == nil {
			icon = cut
		}
	}
	return template.URL("data:" + icon.Type + ";base64," + base64.StdEncoding.EncodeToString(icon.Data))
}

// buildSidebar generates the left-side global TOC sidebar HTML.
func (r *StandaloneHTMLRenderer) buildSidebar(chapters []ChapterHTML) string {
	var b strings.Builder
	for _, ch := range buildStandaloneSidebarTree(chapters) {
		r.renderSidebarChapter(&b, ch)
	}
	return b.String()
}

// renderSidebarChapter recursively renders a sidebar chapter entry.
// Note: toc-group, data-group-id, data-group-link attributes are preserved for test compatibility.
func (r *StandaloneHTMLRenderer) renderSidebarChapter(b *strings.Builder, ch standaloneSidebarChapter) {
	hasChildren := len(ch.Headings) > 0 || len(ch.Children) > 0

	// Keep toc-group class (test compat) and add new toc-item class.
	groupClass := "toc-group toc-item"
	if hasChildren {
		groupClass += " has-children"
	}

	fmt.Fprintf(b, `<div class="%s" data-group-id="%s">`,
		groupClass, template.HTMLEscapeString(ch.ID))
	b.WriteString(`<div class="toc-row">`)

	if hasChildren {
		label := i18n.UIFor(r.config.Book.Language).ToggleSection + " · " + ch.NumberedTitle()
		fmt.Fprintf(b, `<button class="toc-toggle" type="button" aria-label="%s" aria-expanded="false"></button>`, template.HTMLEscapeString(label))
	} else {
		b.WriteString(`<span class="toc-spacer"></span>`)
	}

	// Preserve data-group-link="true" (test compat).
	fmt.Fprintf(b,
		`<a href="#%s" class="toc-link toc-link-chapter toc-depth-%d" data-target="%s" data-group-link="true">%s</a>`,
		template.HTMLEscapeString(ch.ID),
		ch.Depth+1,
		template.HTMLEscapeString(ch.ID),
		template.HTMLEscapeString(ch.NumberedTitle()))
	b.WriteString(`</div>`)

	if hasChildren {
		// Collapsed by default (hidden attribute).
		b.WriteString(`<div class="toc-children" hidden>`)
		if len(ch.Headings) > 0 {
			r.renderSidebarHeadings(b, ch.Headings, 0)
		}
		for _, child := range ch.Children {
			r.renderSidebarChapter(b, child)
		}
		b.WriteString(`</div>`)
	}

	b.WriteString(`</div>`)
}

// renderSidebarHeadings recursively renders heading entries in the sidebar.
func (r *StandaloneHTMLRenderer) renderSidebarHeadings(b *strings.Builder, headings []NavHeading, depth int) {
	for _, h := range headings {
		fmt.Fprintf(b,
			`<a href="#%s" class="toc-link toc-link-heading toc-heading-depth-%d" data-target="%s">%s</a>`,
			template.HTMLEscapeString(h.ID),
			depth+1,
			template.HTMLEscapeString(h.ID),
			template.HTMLEscapeString(NumberedTitle(h.Number, h.Title)))
		if len(h.Children) > 0 {
			r.renderSidebarHeadings(b, h.Children, depth+1)
		}
	}
}

// buildStandaloneSidebarTree converts a flat chapter list into a tree structure.
func buildStandaloneSidebarTree(chapters []ChapterHTML) []standaloneSidebarChapter {
	var build func(start, depth int) ([]standaloneSidebarChapter, int)
	build = func(start, depth int) ([]standaloneSidebarChapter, int) {
		var result []standaloneSidebarChapter
		i := start
		for i < len(chapters) {
			ch := chapters[i]
			if ch.Depth < depth {
				break
			}
			if ch.Depth > depth {
				i++
				continue
			}
			node := standaloneSidebarChapter{ChapterHTML: ch}
			i++
			if i < len(chapters) && chapters[i].Depth > depth {
				node.Children, i = build(i, depth+1)
			}
			result = append(result, node)
		}
		return result, i
	}
	tree, _ := build(0, 0)
	return tree
}
