package output

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
)

// SiteInfoFile describes the site to whatever hosts it: a shelf of books, a
// search across them, a deploy check. Nothing in the site itself reads it.
const SiteInfoFile = "site.json"

// SiteInfo is the content of site.json. Paths are relative to the file.
type SiteInfo struct {
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle,omitempty"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	Language    string `json:"language,omitempty"`
	Version     string `json:"version,omitempty"`
	URL         string `json:"url,omitempty"`
	Cover       string `json:"cover,omitempty"`
	// Languages lists every language of a LANGS.md project, this one
	// included. The page with the same path in another language's site.json
	// is the translation of a page.
	Languages []SiteInfoLanguage `json:"languages,omitempty"`
	Pages     []SiteInfoPage     `json:"pages,omitempty"`
}

// SiteInfoLanguage is one language of a multi-language project.
type SiteInfoLanguage struct {
	Name     string `json:"name"`
	Language string `json:"language"`
	Path     string `json:"path"` // Directory of its site.
	URL      string `json:"url,omitempty"`
}

// SiteInfoPage is one page, in reading order. The first is the home page.
type SiteInfoPage struct {
	Path   string `json:"path"`
	Title  string `json:"title"`
	Number string `json:"number,omitempty"`
	Source string `json:"source,omitempty"` // Markdown file in the book.
	URL    string `json:"url,omitempty"`
}

func (g *SiteGenerator) writeSiteInfo(assets *assetExtractor, pages []SiteChapter, branding siteBranding) error {
	info := SiteInfo{
		Title:       g.Meta.Title,
		Subtitle:    g.Meta.Subtitle,
		Description: g.Meta.Description,
		Author:      g.Meta.Author,
		Language:    g.Meta.Language,
		Version:     g.Meta.Version,
		URL:         g.canonicalURL(""),
		Cover:       branding.cover,
		Pages:       make([]SiteInfoPage, 0, len(pages)),
	}
	for i, page := range pages {
		address := g.canonicalURL(page.Filename)
		if i == 0 {
			address = g.canonicalURL("") // As its canonical link says.
		}
		info.Pages = append(info.Pages, SiteInfoPage{
			Path: page.Filename, Title: page.Title, Number: page.Number,
			Source: readerSourcePath(page.SourcePath), URL: address,
		})
	}
	data, err := info.Encode()
	if err != nil {
		return err
	}
	// A book can ship a site.json of its own in static/.
	return assets.writeSiteFileIfAbsent(filepath.Join(assets.outputDir, SiteInfoFile), data)
}

// Encode returns the bytes of site.json.
func (info SiteInfo) Encode() ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(info); err != nil {
		return nil, fmt.Errorf("failed to marshal %s: %w", SiteInfoFile, err)
	}
	return []byte(b.String()), nil
}

// coverAsset publishes the book's cover picture. The other formats report a
// cover that is missing; here it is only left out.
func (g *SiteGenerator) coverAsset(assets *assetExtractor) string {
	ref := strings.TrimSpace(g.Meta.Cover)
	if ref == "" || g.ReadingPreview || g.readingShare {
		return ""
	}
	if !utils.IsExternalAssetRef(ref) {
		file, err := utils.SafeJoin(g.BookRoot, ref)
		if err != nil {
			return ""
		}
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			return ""
		}
	}
	return assets.BrandingAsset(g.BookRoot, ref, "cover")
}

// structuredData describes a page to search engines as schema.org JSON-LD:
// the book on its home page, a chapter of it elsewhere, and the way to it
// through the contents. It needs the site's public address.
func (g *SiteGenerator) structuredData(page pageData) string {
	if page.CanonicalURL == "" {
		return ""
	}
	type object = map[string]any
	home := g.canonicalURL("")
	book := object{"@type": "Book", "@id": home + "#book", "name": g.Meta.Title, "url": home}
	var data object
	if page.ActiveFile == "index.html" || page.CanonicalURL == home {
		data = book
	} else {
		data = object{
			"@type": "Chapter", "@id": page.CanonicalURL + "#chapter", "name": page.PageTitle,
			"url": page.CanonicalURL, "isPartOf": book,
		}
	}
	data["@context"] = "https://schema.org"
	if page.Description != "" {
		data["description"] = page.Description
	}
	if g.Meta.Language != "" {
		data["inLanguage"] = g.Meta.Language
	}
	if g.Meta.Author != "" {
		data["author"] = object{"@type": "Person", "name": g.Meta.Author}
	}
	if page.OGImageURL != "" {
		data["image"] = page.OGImageURL
	}
	values := []object{data}
	if len(page.Breadcrumbs) > 0 && page.CanonicalURL != home {
		items := []object{{"@type": "ListItem", "position": 1, "name": g.Meta.Title, "item": home}}
		for _, crumb := range page.Breadcrumbs {
			// Breadcrumb links are relative to the page.
			file := path.Join(path.Dir(page.ActiveFile), crumb.Filename)
			items = append(items, object{
				"@type": "ListItem", "position": len(items) + 1, "name": crumb.Title, "item": g.canonicalURL(file),
			})
		}
		values = append(values, object{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": items})
	}
	var b strings.Builder
	for _, value := range values {
		encoded, err := json.Marshal(value) // Escapes <, > and & for the script.
		if err != nil {
			return ""
		}
		fmt.Fprintf(&b, `<script type="application/ld+json">%s</script>`+"\n", encoded)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
