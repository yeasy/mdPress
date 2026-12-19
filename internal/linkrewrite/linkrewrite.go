// Package linkrewrite handles Markdown link rewriting across different output formats.
// It transforms .md file references in HTML content to appropriate targets
// (anchor links for single-page, page links for multi-page site).
package linkrewrite

import (
	"bytes"
	"html"
	"iter"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
	nethtml "golang.org/x/net/html"
)

// Mode determines how links are rewritten.
type Mode string

const (
	// ModeSingle rewrites .md links to #anchor links within a single page.
	ModeSingle Mode = "single"
	// ModeSite rewrites .md links to separate page filenames.
	ModeSite Mode = "site"
	// ModeEpub rewrites .md links to the flat chapter documents an
	// ePub's OEBPS directory is made of. Without it a cross-chapter link ships
	// as a dead .md href, which epubcheck reports as RSC-007 and readers
	// silently ignore.
	ModeEpub Mode = "epub"
)

// Target describes the rewrite destination for a chapter.
type Target struct {
	ChapterID    string
	PageFilename string
}

// Match complete attributes so quoted text such as title="see href='guide.md'"
// cannot be mistaken for a second attribute. Changed tags keep authored quoting.
var tagAttributePattern = regexp.MustCompile(`\s+([^\s="'<>/]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>]+)))?`)

// titleAttrPattern detects an existing title attribute.
var titleAttrPattern = regexp.MustCompile(`(?i)\stitle\s*=`)

// unresolvedMarker is appended to a link whose .md target is not part of the
// build, so validate and the browser can surface it.
const unresolvedMarker = ` data-mdpress-link="unresolved-markdown"`

// SingleTargetAttr marks a ModeSingle link with the chapter it points into
// ("chapterID") or the fragment inside that chapter ("chapterID#fragment").
// The single-document renderers resolve it against the chapter's namespaced
// ids and remove it; the plain "#fragment" href is the fallback.
const SingleTargetAttr = "data-mdpress-target"

// GlossaryChapterID identifies the generated appendix in single-document output.
const GlossaryChapterID = "glossary"

// unresolvedTitle explains the marker on hover, unless the author already gave
// the link a title of their own.
const unresolvedTitle = ` title="Markdown link target is outside the current build graph"`

// RewriteLinks rewrites Markdown .md links in HTML content to the appropriate targets
// based on the output mode.
//
// Only real tags are examined, and nothing inside <pre> or <code>: a code
// sample that shows `<a href='intro.md'>` is literal text and must reach the
// reader exactly as written.
func RewriteLinks(htmlContent string, currentFile string, targets map[string]Target, mode Mode) string {
	return rewriteLinks(htmlContent, currentFile, targets, mode, "")
}

// SiteDestination resolves an authored Markdown link relative to its source
// file and returns the destination relative to the generated page.
func SiteDestination(href, currentSource, currentPage string, targets map[string]Target) (string, bool) {
	result := rewriteHref(href, currentPage, filepath.Dir(NormalizePath(currentSource)), targets, ModeSite)
	return result.href, result.ok
}

// RewriteProjectFileLinks routes ordinary Markdown links in a folder preview
// to the desktop reader. Other links keep their authored destinations.
func RewriteProjectFileLinks(htmlContent, currentFile, projectRoot string) string {
	return rewriteLinks(htmlContent, currentFile, nil, ModeSite, projectRoot)
}

func rewriteLinks(htmlContent, currentFile string, targets map[string]Target, mode Mode, projectRoot string) string {
	if htmlContent == "" || currentFile == "" || (projectRoot == "" && len(targets) == 0) {
		return htmlContent
	}

	// Resolve the author's link from the source directory, then emit the
	// result relative to the page actually assigned after name collisions.
	currentPage := NormalizePath(currentFile)
	currentDir := filepath.Dir(currentPage)
	if page := targets[currentPage].PageFilename; mode == ModeSite && page != "" {
		currentPage = page
	}
	return rewriteHTMLHrefs(htmlContent, projectRoot != "", func(href string, _ *nethtml.Tokenizer) hrefResult {
		if projectRoot != "" {
			return rewriteProjectFileHref(href, currentFile, projectRoot)
		}
		return rewriteHref(href, currentPage, currentDir, targets, mode)
	})
}

// RebaseSitePageLinks keeps links to generated pages working when a chapter's
// content is also rendered as the site home page at a different URL.
func RebaseSitePageLinks(content, fromPage, toPage string) string {
	fromDir := filepath.Dir(filepath.FromSlash(fromPage))
	if fromDir == filepath.Dir(filepath.FromSlash(toPage)) {
		return content
	}
	return rewriteHTMLHrefs(content, true, func(href string, _ *nethtml.Tokenizer) hrefResult {
		ref, err := url.Parse(html.UnescapeString(href))
		if err != nil || ref.IsAbs() || ref.Host != "" || strings.HasPrefix(ref.Path, "/") ||
			!strings.EqualFold(filepath.Ext(ref.Path), ".html") {
			return hrefResult{}
		}
		target := filepath.Join(fromDir, filepath.FromSlash(ref.Path))
		ref.Path = relativeSiteTarget(toPage, target)
		ref.RawPath = ""
		return hrefResult{href: html.EscapeString(ref.String()), ok: true}
	})
}

// HasAnchor reports whether an element still owns id after a chapter's
// leading heading was removed. Most chapters no longer contain it at all.
func HasAnchor(content, id string) bool {
	if id == "" || !strings.Contains(content, "=") || (!strings.Contains(content, id) && !strings.Contains(content, "&")) {
		return false
	}
	for candidate := range anchorIDs(content, id) {
		if candidate == id {
			return true
		}
	}
	return false
}

// Only real ID attributes and legacy <a name> targets count. The tokenizer
// decodes character references, so an escaped spelling may match as well.
func anchorIDs(content, prefix string) iter.Seq[string] {
	return func(yield func(string) bool) {
		marker := []byte(prefix)
		z := nethtml.NewTokenizer(strings.NewReader(content))
		for kind := z.Next(); kind != nethtml.ErrorToken; kind = z.Next() {
			if kind != nethtml.StartTagToken && kind != nethtml.SelfClosingTagToken {
				continue
			}
			if !bytes.Contains(z.Raw(), marker) && bytes.IndexByte(z.Raw(), '&') < 0 {
				continue
			}
			tag, more := z.TagName()
			for more {
				key, value, next := z.TagAttr()
				more = next
				anchor := string(key) == "id" || string(tag) == "a" && string(key) == "name"
				if anchor && bytes.HasPrefix(value, marker) && !yield(string(value)) {
					return
				}
			}
		}
	}
}

// RewriteGlossaryLinks points terms at the generated appendix. An empty page
// marks the destination for the single-document renderer. Ordinary links to
// the chapter's own title or headings keep their local meaning.
func RewriteGlossaryLinks(content, glossaryPage, titleAnchor string) string {
	if !strings.Contains(content, "#glossary-") {
		return content
	}
	var local map[string]bool
	page := html.EscapeString((&url.URL{Path: glossaryPage}).EscapedPath())
	return rewriteHTMLHrefs(content, true, func(href string, tag *nethtml.Tokenizer) hrefResult {
		if !strings.HasPrefix(href, "#glossary-") {
			return hrefResult{}
		}
		generated := false
		for more := true; more; {
			key, value, next := tag.TagAttr()
			switch string(key) {
			case SingleTargetAttr:
				return hrefResult{} // Already points at a specific source file.
			case "class":
				generated = slices.Contains(strings.Fields(string(value)), "glossary-term")
			}
			more = next
		}
		if !generated {
			// Most books have only generated term links. Look for competing
			// local anchors once, only if the author wrote a glossary link.
			if local == nil {
				local = map[string]bool{titleAnchor: true}
				for id := range anchorIDs(content, "glossary-") {
					local[id] = true
				}
			}
			fragment, err := url.PathUnescape(html.UnescapeString(href[1:]))
			if err != nil || local[fragment] {
				return hrefResult{}
			}
		}
		if page == "" {
			return hrefResult{href: href, ok: true, singleTarget: GlossaryChapterID + html.UnescapeString(href)}
		}
		return hrefResult{href: page + href, ok: true}
	})
}

func rewriteHTMLHrefs(htmlContent string, anchorsOnly bool, rewrite func(string, *nethtml.Tokenizer) hrefResult) string {
	var out strings.Builder
	out.Grow(len(htmlContent))
	last := 0
	codeDepth := 0
	offset := 0
	tokenizer := nethtml.NewTokenizer(strings.NewReader(htmlContent))
	for {
		kind := tokenizer.Next()
		if kind == nethtml.ErrorToken {
			break
		}
		start := offset
		offset += len(tokenizer.Raw())
		if kind != nethtml.StartTagToken && kind != nethtml.EndTagToken && kind != nethtml.SelfClosingTagToken {
			continue
		}
		rawName, _ := tokenizer.TagName()
		name := string(rawName)
		closing := kind == nethtml.EndTagToken
		tag := htmlContent[start:offset]
		if name == "pre" || name == "code" {
			if closing {
				if codeDepth > 0 {
					codeDepth--
				}
			} else {
				codeDepth++
			}
			continue
		}
		if closing || codeDepth > 0 || (anchorsOnly && name != "a") {
			continue
		}
		rewritten := rewriteTag(tag, func(href string) hrefResult { return rewrite(href, tokenizer) })
		if rewritten == tag {
			continue
		}
		out.WriteString(htmlContent[last:start])
		out.WriteString(rewritten)
		last = offset
	}
	if last == 0 {
		return htmlContent
	}
	out.WriteString(htmlContent[last:])
	return out.String()
}

// UnlinkUnresolved turns every link marked as pointing outside the build (see
// unresolvedMarker) into a <span> that keeps the link text. Paged and packaged
// formats have no page to send the reader to: the PDF resolved the .md href
// against its local print server (http://127.0.0.1:<port>/x.md) and the ePub
// shipped a dead reference that epubcheck rejects. The build still warns.
func UnlinkUnresolved(htmlContent string) string {
	if !strings.Contains(htmlContent, unresolvedMarker) {
		return htmlContent
	}
	var out strings.Builder
	out.Grow(len(htmlContent))
	last, offset := 0, 0
	var open []bool // one entry per open <a>: whether it became a <span>
	tokenizer := nethtml.NewTokenizer(strings.NewReader(htmlContent))
	for {
		kind := tokenizer.Next()
		if kind == nethtml.ErrorToken {
			break
		}
		start := offset
		offset += len(tokenizer.Raw())
		if kind != nethtml.StartTagToken && kind != nethtml.EndTagToken {
			continue
		}
		if name, _ := tokenizer.TagName(); string(name) != "a" {
			continue
		}
		replacement := ""
		if kind == nethtml.StartTagToken {
			unlinked := strings.Contains(htmlContent[start:offset], unresolvedMarker)
			open = append(open, unlinked)
			if !unlinked {
				continue
			}
			replacement = "<span>"
		} else {
			n := len(open)
			if n == 0 {
				continue
			}
			unlinked := open[n-1]
			open = open[:n-1]
			if !unlinked {
				continue
			}
			replacement = "</span>"
		}
		out.WriteString(htmlContent[last:start])
		out.WriteString(replacement)
		last = offset
	}
	out.WriteString(htmlContent[last:])
	return out.String()
}

// rewriteTag rewrites the href attribute of a single start tag.
func rewriteTag(tag string, rewrite func(string) hrefResult) string {
	var m []int
	for _, attr := range tagAttributePattern.FindAllStringSubmatchIndex(tag, -1) {
		if strings.EqualFold(tag[attr[2]:attr[3]], "href") {
			m = attr
			break
		}
	}
	if m == nil {
		return tag
	}
	quote := `"`
	href := ""
	switch {
	case m[4] >= 0:
		href = tag[m[4]:m[5]]
	case m[6] >= 0:
		quote = "'"
		href = tag[m[6]:m[7]]
	case m[8] >= 0:
		href = tag[m[8]:m[9]]
	}
	res := rewrite(href)
	if !res.ok {
		if !res.unresolved {
			return tag
		}
		extra := unresolvedMarker
		if !titleAttrPattern.MatchString(tag) {
			extra += unresolvedTitle
		}
		return tag[:m[1]] + extra + tag[m[1]:]
	}
	extra := ""
	if res.singleTarget != "" {
		extra = ` ` + SingleTargetAttr + `="` + html.EscapeString(res.singleTarget) + `"`
	}
	return tag[:m[0]] + ` href=` + quote + res.href + quote + extra + tag[m[1]:]
}

// NormalizePath normalizes a chapter file path for consistent map lookups.
// It cleans the path, converts to forward slashes, and lowercases the file
// extension so that "chapter.MD" and "chapter.md" resolve to the same key.
func NormalizePath(path string) string {
	cleaned := filepath.Clean(path)
	if cleaned == "." {
		return ""
	}
	result := filepath.ToSlash(cleaned)
	if ext := filepath.Ext(result); ext != "" {
		result = strings.TrimSuffix(result, ext) + strings.ToLower(ext)
	}
	return result
}

// rewriteHref processes a single href value.
// ok reports a rewrite; unresolved reports a .md link with no target.
func rewriteHref(href string, currentFile string, currentDir string, targets map[string]Target, mode Mode) hrefResult {
	if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "/") {
		return hrefResult{}
	}

	lowerHref := strings.ToLower(href)
	for _, prefix := range []string{"http://", "https://", "mailto:", "tel:", "javascript:", "data:"} {
		if strings.HasPrefix(lowerHref, prefix) {
			return hrefResult{}
		}
	}
	if strings.HasPrefix(href, "//") {
		return hrefResult{}
	}

	pathPart := href
	fragment := ""
	if idx := strings.Index(pathPart, "#"); idx >= 0 {
		fragment = pathPart[idx+1:]
		pathPart = pathPart[:idx]
	}
	// A query string has to come off before the extension check, otherwise
	// filepath.Ext("install.md?os=linux") is ".md?os=linux", the .md guard below
	// bails out, and the link ships to the site as a dead href to a .md file that
	// was never published.
	query := ""
	if idx := strings.Index(pathPart, "?"); idx >= 0 {
		query = pathPart[idx+1:]
		pathPart = pathPart[:idx]
	}

	// goldmark percent-encodes link destinations, so a chapter under "user guide/"
	// arrives here as "user%20guide/README.md" and misses the target map, which is
	// keyed on raw file paths. Without decoding, every link into a directory or file
	// whose name has a space (or any non-ASCII character) becomes a 404 in the
	// published output.
	if decoded, err := url.PathUnescape(pathPart); err == nil {
		pathPart = decoded
	}

	ext := strings.ToLower(filepath.Ext(pathPart))
	if pathPart == "" || (ext != ".md" && ext != ".markdown") {
		return hrefResult{}
	}

	targetPath := NormalizePath(filepath.Join(currentDir, pathPart))
	target, ok := targets[targetPath]
	if !ok {
		return hrefResult{unresolved: true}
	}

	switch mode {
	case ModeSite:
		if target.PageFilename == "" {
			return hrefResult{unresolved: true}
		}
		// The query is only carried over for the site, where pages are served over
		// HTTP and "install.html?os=linux" still means something. In an ePub or a
		// single HTML file the target is a packaged document or an in-page anchor,
		// so a query would just be noise appended to a local resource name.
		return hrefResult{href: withSuffix(relativeSiteTarget(currentFile, target.PageFilename), query, fragment), ok: true}
	case ModeEpub:
		// The EPUB writer assigns final filenames after reserving the cover,
		// navigation document and attachments. Chapters are flat siblings.
		if target.PageFilename == "" {
			return hrefResult{unresolved: true}
		}
		page := html.EscapeString((&url.URL{Path: target.PageFilename}).EscapedPath())
		return hrefResult{href: withSuffix(page, "", fragment), ok: true}
	case ModeSingle: // also handles unknown modes via default
		fallthrough
	default:
		// Every chapter shares one document, so a fragment alone cannot say
		// which chapter's "#overview" is meant once two chapters have one.
		// The href keeps the bare fragment as a fallback and the marker names
		// the chapter, so the renderer's anchor namespacer can point the link
		// at the id that chapter's heading ends up carrying.
		if target.ChapterID == "" {
			if fragment != "" {
				return hrefResult{href: "#" + fragment, ok: true}
			}
			return hrefResult{unresolved: true}
		}
		if fragment != "" {
			return hrefResult{href: "#" + fragment, ok: true, singleTarget: target.ChapterID + "#" + fragment}
		}
		return hrefResult{href: "#" + target.ChapterID, ok: true, singleTarget: target.ChapterID}
	}
}

// rewriteProjectFileHref accepts links to existing Markdown files inside the
// project. A relative target keeps its source spelling for the native list.
func rewriteProjectFileHref(href, currentFile, projectRoot string) hrefResult {
	ref, err := url.Parse(html.UnescapeString(href))
	if err != nil || ref.Scheme != "" || ref.Host != "" || ref.Path == "" || strings.HasPrefix(ref.Path, "/") {
		return hrefResult{}
	}
	switch strings.ToLower(filepath.Ext(ref.Path)) {
	case ".md", ".markdown":
	default:
		return hrefResult{}
	}
	local := filepath.Join(filepath.Dir(currentFile), filepath.FromSlash(ref.Path))
	if !filepath.IsLocal(local) {
		return hrefResult{unresolved: true}
	}
	resolved, err := utils.SafeJoin(projectRoot, local)
	if err != nil {
		return hrefResult{unresolved: true}
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return hrefResult{unresolved: true}
	}
	if local == filepath.Clean(currentFile) {
		if ref.Fragment == "" {
			ref.Fragment = "main-content"
		}
		ref.Path, ref.RawPath, ref.RawQuery, ref.ForceQuery = "", "", "", false
	} else {
		ref.Scheme, ref.Host = "mdpress-project", "file"
		ref.Path, ref.RawPath = "/"+filepath.ToSlash(local), ""
	}
	return hrefResult{href: html.EscapeString(ref.String()), ok: true}
}

// hrefResult is the outcome of rewriting one href.
type hrefResult struct {
	href string
	// ok reports that href replaces the original value.
	ok bool
	// unresolved reports a .md link whose target is not part of the build.
	unresolved bool
	// singleTarget is the "chapterID" or "chapterID#fragment" the link points
	// into, emitted as SingleTargetAttr in ModeSingle.
	singleTarget string
}

// withSuffix reattaches the query and fragment that were split off the href
// before the chapter lookup, in URL order (?query then #fragment).
func withSuffix(base, query, fragment string) string {
	if query != "" {
		base += "?" + query
	}
	if fragment != "" {
		base += "#" + fragment
	}
	return base
}

func relativeSiteTarget(currentFile, targetFile string) string {
	currentDir := filepath.Dir(filepath.Clean(currentFile))
	targetPath := filepath.Clean(targetFile)
	rel, err := filepath.Rel(currentDir, targetPath)
	if err != nil {
		return filepath.ToSlash(targetPath)
	}
	return filepath.ToSlash(rel)
}
