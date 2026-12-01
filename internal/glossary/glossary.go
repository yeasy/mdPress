// Package glossary parses glossary definitions and highlights terms in HTML.
//
// GLOSSARY.md format:
//
//	# Glossary
//
//	## API
//	Application Programming Interface.
//
//	## Markdown
//	A lightweight markup language.
//
// # Matching rules
//
// Every occurrence of a term in a chapter's body text becomes a link to the
// term's entry on the glossary page. A term matches when:
//
//   - its case fits. A term with a capital letter after its first letter, or
//     written entirely in capitals ("API", "IT", "C", "JavaScript", "Cloud
//     Native"), is an acronym or a proper name and matches only exactly as
//     written, so "IT" never links "it". Any other term ("markdown",
//     "Markdown", "container") matches its all-lower-case form and the same
//     form with the first letter capitalized, as at the start of a sentence —
//     not arbitrary casing such as "MARKDOWN".
//   - it is a whole word: the characters on either side of it are not letters,
//     digits or underscores. Boundaries are Unicode-aware, so "Caf" does not
//     match inside "Café", while "C++", "C#" and ".NET" match ("ASP.NET" does
//     not contain the term ".NET"). CJK characters are self-delimiting: CJK
//     text has no spaces, so "API" in "调用API时" and "机器学习" in "机器学习系统"
//     both match.
//   - it is not inside code, a heading, a link, a formula, a script or style
//     sheet, a tag or a comment.
//
// Where terms overlap, the leftmost one wins, and of the terms starting there
// the longest wins, so "REST API" is one link rather than "REST" plus "API".
package glossary

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/yeasy/mdpress/pkg/utils"
)

// maxGlossaryLineSize is the maximum line size (in bytes) for the glossary scanner.
const maxGlossaryLineSize = 1024 * 1024

var slugifyRegexp = regexp.MustCompile(`[^a-z0-9\-\p{L}]`)

// Term represents a single glossary entry.
type Term struct {
	Name       string // Term name.
	Definition string // Term definition.
}

// Glossary stores parsed glossary terms.
type Glossary struct {
	Terms []Term

	prepareOnce sync.Once
	slugs       []string             // slugs[i] is the anchor slug of Terms[i]
	linkOpen    []string             // linkOpen[i] is the opening <a> tag for Terms[i]
	candidates  map[rune][]candidate // match forms by first rune, longest first
}

// candidate is one exact string, as it appears in escaped HTML text, that
// stands for a term.
type candidate struct {
	text string
	term int // index into Glossary.Terms
}

// ParseFile parses a glossary from GLOSSARY.md.
func ParseFile(path string) (*Glossary, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open GLOSSARY.md: %w", err)
	}
	defer f.Close() //nolint:errcheck

	g := &Glossary{}
	var currentTerm string
	var currentDef strings.Builder

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), maxGlossaryLineSize)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		// Skip the top-level heading.
		if strings.HasPrefix(trimmed, "# ") && !strings.HasPrefix(trimmed, "## ") {
			continue
		}

		// A second-level heading starts a new term.
		if term, ok := strings.CutPrefix(trimmed, "## "); ok {
			// Flush the previous term.
			if currentTerm != "" {
				g.Terms = append(g.Terms, Term{
					Name:       currentTerm,
					Definition: strings.TrimSpace(currentDef.String()),
				})
			}
			currentTerm = strings.TrimSpace(term)
			currentDef.Reset()
			continue
		}

		// Accumulate definition text.
		if currentTerm != "" && trimmed != "" {
			if currentDef.Len() > 0 {
				currentDef.WriteString(" ")
			}
			currentDef.WriteString(trimmed)
		}
	}

	// Flush the final term.
	if currentTerm != "" {
		g.Terms = append(g.Terms, Term{
			Name:       currentTerm,
			Definition: strings.TrimSpace(currentDef.String()),
		})
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read GLOSSARY.md: %w", err)
	}

	return g, nil
}

// prepare assigns slugs and builds the matcher once.
func (g *Glossary) prepare() {
	g.prepareOnce.Do(func() {
		g.slugs = uniqueSlugs(g.Terms)
		g.linkOpen = make([]string, len(g.Terms))
		g.candidates = make(map[rune][]candidate)
		seen := make(map[string]bool)
		for i, term := range g.Terms {
			// The occurrence becomes a link to the glossary entry, not just a
			// title tooltip: a tooltip needs a mouse, so on paper, on e-ink
			// readers and on touch screens the definition was unreachable.
			// The tooltip is kept for pointer users.
			g.linkOpen[i] = fmt.Sprintf(`<a href="#glossary-%s" class="glossary-term" title="%s">`,
				g.slugs[i], utils.EscapeAttr(term.Definition))
			for _, form := range matchForms(term.Name) {
				// Match against the text as it appears in the HTML, where
				// "AT&T" reads "AT&amp;T". The first term to claim a form keeps it.
				text := escapeText(form)
				if text == "" || seen[text] {
					continue
				}
				seen[text] = true
				r, _ := utf8.DecodeRuneInString(text)
				g.candidates[r] = append(g.candidates[r], candidate{text: text, term: i})
			}
		}
		for r, list := range g.candidates {
			slices.SortStableFunc(list, func(a, b candidate) int {
				return cmp.Compare(len(b.text), len(a.text))
			})
			g.candidates[r] = list
		}
	})
}

// matchForms returns the spellings that count as an occurrence of name; see
// the package documentation for the rule.
func matchForms(name string) []string {
	if name == "" || caseSensitive(name) {
		return []string{name}
	}
	lower := strings.ToLower(name)
	return []string{lower, capitalizeFirstLetter(lower)}
}

// caseSensitive reports whether name is an acronym or a proper name: it has
// an upper-case letter after its first letter, or all its letters are upper
// case.
func caseSensitive(name string) bool {
	letters, upper := 0, 0
	for _, r := range name {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		if unicode.IsUpper(r) {
			if letters > 1 {
				return true
			}
			upper++
		}
	}
	return letters > 0 && upper == letters
}

// capitalizeFirstLetter upper-cases the first letter of s.
func capitalizeFirstLetter(s string) string {
	for i, r := range s {
		if unicode.IsLetter(r) {
			return s[:i] + string(unicode.ToUpper(r)) + s[i+utf8.RuneLen(r):]
		}
	}
	return s
}

// escapeText escapes s the way goldmark escapes text content.
func escapeText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// ProcessHTML links glossary terms in HTML body text. It makes one pass over
// the document: the HTML is tokenized once, and each text run outside the
// skipped elements is scanned once for all terms together. Everything other
// than the inserted links is copied byte for byte.
func (g *Glossary) ProcessHTML(htmlStr string) string {
	if len(g.Terms) == 0 {
		return htmlStr
	}
	g.prepare()

	var b strings.Builder
	b.Grow(len(htmlStr) + len(htmlStr)/8)
	z := html.NewTokenizer(strings.NewReader(htmlStr))
	var skipTag string // element whose content is being skipped
	skipDepth := 0     // nesting depth of skipTag
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if z.Err() != io.EOF {
				// The tokenizer never fails on a string reader except at EOF;
				// keep the document intact if it ever does.
				return htmlStr
			}
			return b.String()
		}
		raw := z.Raw()
		switch tt {
		case html.TextToken:
			if skipDepth == 0 {
				g.linkTerms(&b, string(raw))
				continue
			}
		case html.StartTagToken:
			name, hasAttr := z.TagName()
			switch {
			case skipDepth > 0:
				if string(name) == skipTag {
					skipDepth++
				}
			case skipsContent(string(name), hasAttr, z):
				skipTag, skipDepth = string(name), 1
			}
		case html.EndTagToken:
			if skipDepth > 0 {
				if name, _ := z.TagName(); string(name) == skipTag {
					skipDepth--
				}
			}
		}
		b.Write(raw)
	}
}

// skipsContent reports whether the content of the element that has just been
// tokenized as a start tag must never be rewritten:
//
//   - code, block and inline: a sample is meant to be read verbatim;
//   - headings: the heading is already a link target, and an anchor inside it
//     makes the heading disagree with its table of contents entry;
//   - links: nesting <a> inside the author's own link is invalid HTML;
//   - formulas (<span class="math …">): a link inside one breaks the TeX;
//   - script, style, svg and textarea, whose text is not prose.
//
// Tags and comments are separate tokens and never reach the term scanner.
func skipsContent(name string, hasAttr bool, z *html.Tokenizer) bool {
	switch name {
	case "pre", "code", "kbd", "samp", "a", "script", "style", "svg", "math", "textarea",
		"h1", "h2", "h3", "h4", "h5", "h6":
		return true
	case "span":
		for hasAttr {
			var key, val []byte
			key, val, hasAttr = z.TagAttr()
			if string(key) == "class" && slices.Contains(strings.Fields(string(val)), "math") {
				return true
			}
		}
	}
	return false
}

// linkTerms writes text (escaped HTML text content) to b with every term
// occurrence wrapped in a link to its glossary entry.
func (g *Glossary) linkTerms(b *strings.Builder, text string) {
	emitted := 0
	prev := rune(-1) // rune before position i; -1 at the start of the run
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if !isWordRune(prev) {
			if c, ok := g.matchAt(text, i, r); ok {
				b.WriteString(text[emitted:i])
				b.WriteString(g.linkOpen[c.term])
				b.WriteString(c.text)
				b.WriteString("</a>")
				i += len(c.text)
				emitted = i
				prev, _ = utf8.DecodeLastRuneInString(c.text)
				continue
			}
		}
		prev = r
		i += size
	}
	b.WriteString(text[emitted:])
}

// matchAt returns the longest term form starting at text[i] (whose first rune
// is r) that ends on a word boundary. The left boundary is the caller's.
func (g *Glossary) matchAt(text string, i int, r rune) (candidate, bool) {
	for _, c := range g.candidates[r] {
		if !strings.HasPrefix(text[i:], c.text) {
			continue
		}
		next, _ := utf8.DecodeRuneInString(text[i+len(c.text):])
		if i+len(c.text) == len(text) || !isWordRune(next) {
			return c, true
		}
	}
	return candidate{}, false
}

// isWordRune reports whether r continues a word: a letter, number, combining
// mark or underscore that is not CJK. CJK characters delimit words because CJK text has no
// spaces. -1 (no rune) is not a word rune.
func isWordRune(r rune) bool {
	if r == '_' {
		return true
	}
	if r < 0 || utils.IsCJKRune(r) {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

// RenderHTML renders the glossary as an HTML page.
func (g *Glossary) RenderHTML() string {
	if len(g.Terms) == 0 {
		return ""
	}
	g.prepare()
	order := g.sortedOrder()

	// No <h1> here: every consumer renders the chapter title itself (the
	// PDF/HTML templates from ChapterHTML.Title, ePub and the site by
	// re-adding one when the body has none), so emitting a heading printed
	// "Glossary" twice on the page.
	var b strings.Builder
	b.WriteString("<div class=\"glossary-page\">\n")
	b.WriteString("<dl class=\"glossary-list\">\n")
	for _, i := range order {
		term := g.Terms[i]
		fmt.Fprintf(&b, "  <dt id=\"glossary-%s\"><strong>%s</strong></dt>\n",
			g.slugs[i], utils.EscapeHTML(term.Name))
		fmt.Fprintf(&b, "  <dd>%s</dd>\n", utils.EscapeHTML(term.Definition))
	}
	b.WriteString("</dl>\n")
	b.WriteString("</div>\n")

	return b.String()
}

// RenderMarkdown renders the glossary appendix as Markdown, for backends that
// build from each chapter's Markdown (Typst): a level-1 heading with the
// given title, as authored chapters open with, so an outline places the
// appendix beside the chapters rather than inside the last one; then one
// paragraph per term, "**Name**: definition", in the order RenderHTML uses.
// It returns "" when there are no terms.
func (g *Glossary) RenderMarkdown(title string) string {
	if g == nil || len(g.Terms) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	for _, i := range g.sortedOrder() {
		term := g.Terms[i]
		b.WriteString("**" + strings.TrimSpace(term.Name) + "**")
		if def := strings.TrimSpace(term.Definition); def != "" {
			b.WriteString(": " + def)
		}
		b.WriteString("\n\n")
	}
	return b.String()
}

// sortedOrder returns the indexes of g.Terms in alphabetical order.
func (g *Glossary) sortedOrder() []int {
	order := make([]int, len(g.Terms))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return compareNames(g.Terms[a].Name, g.Terms[b].Name)
	})
	return order
}

// compareNames orders term names case-insensitively, then byte-wise, so the
// order is total and does not depend on the order terms were defined in.
func compareNames(a, b string) int {
	if c := cmp.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return cmp.Compare(a, b)
}

// uniqueSlugs returns an anchor slug for every term. Names that slugify alike
// ("C", "C#" and "C++" all reduce to "c") get "-2", "-3", … suffixes, assigned
// in name order rather than file order so reordering GLOSSARY.md does not
// move anchors.
func uniqueSlugs(terms []Term) []string {
	order := make([]int, len(terms))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return compareNames(terms[a].Name, terms[b].Name)
	})
	bases := make([]string, len(terms))
	isBase := make(map[string]bool, len(terms))
	for i, term := range terms {
		bases[i] = slugify(term.Name)
		if bases[i] == "" {
			bases[i] = "term"
		}
		isBase[bases[i]] = true
	}
	// A suffixed slug never takes another term's plain slug, so a term
	// literally named "c-2" keeps "c-2".
	taken := make(map[string]bool, len(terms))
	slugs := make([]string, len(terms))
	for _, i := range order {
		slug := bases[i]
		for n := 2; taken[slug] || (slug != bases[i] && isBase[slug]); n++ {
			slug = bases[i] + "-" + strconv.Itoa(n)
		}
		taken[slug] = true
		slugs[i] = slug
	}
	return slugs
}

func slugify(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "-")
	return slugifyRegexp.ReplaceAllString(s, "")
}
