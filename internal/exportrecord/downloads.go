package exportrecord

import (
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/output"
	"golang.org/x/net/html"
)

// static/ downloads keep their public paths. A generated 404 page already
// identifies copies by their site-relative name and bytes. Do not infer a
// copy from a name or from an unrelated file in a shared output directory.
func visitStaticCopies(site string, save func(string, string)) {
	copies := output.SiteCopies(site)
	if len(copies) == 0 {
		return
	}
	_ = filepath.WalkDir(site, func(file string, entry os.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(file)) {
		case ".html", ".htm", ".xhtml", ".pdf", ".epub", ".txt", ".docx", ".rtf":
			info, err := entry.Info()
			if err != nil || info.Size() > 200<<20 {
				return nil
			}
			rel, err := filepath.Rel(site, file)
			if err == nil && output.IsSiteCopy(copies, file, rel, "") {
				save(file, "")
			}
		}
		return nil
	})
}

// A shared site can contain unrelated material, even under assets/. Match
// only links from the pages just built. storeAttachment uses the first eight
// bytes of the file's SHA-256 digest as the download directory.
func visitDownloads(site string, pages []string, save func(string, string)) {
	dir := filepath.Join(site, "assets", "downloads")
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return
	}
	seen := make(map[string]bool)
	for _, page := range append([]string{"index.html"}, pages...) {
		if seen[page] || !filepath.IsLocal(page) {
			continue
		}
		seen[page] = true
		visitPageLinks(site, page, func(ref string) {
			if !strings.Contains(ref, "assets/downloads/") {
				return
			}
			u, err := url.Parse(ref)
			if err != nil || u.IsAbs() || u.Host != "" || strings.HasPrefix(u.Path, "/") {
				return
			}
			local := path.Join(path.Dir(page), u.Path)
			if seen[local] || !strings.HasPrefix(local, "assets/downloads/") {
				return
			}
			prefix, name, found := strings.Cut(strings.TrimPrefix(local, "assets/downloads/"), "/")
			if !found || len(prefix) != 16 || strings.ContainsAny(name, "/\\") {
				return
			}
			switch strings.ToLower(path.Ext(name)) {
			case ".pdf", ".epub", ".txt", ".docx", ".rtf":
				target := filepath.Join(site, filepath.FromSlash(local))
				if real, err := filepath.EvalSymlinks(target); err == nil && real == target {
					seen[local] = true
					save(target, prefix)
				}
			}
		})
	}
}

func visitPageLinks(site, page string, visit func(string)) {
	name := filepath.Join(site, filepath.FromSlash(page))
	if real, err := filepath.EvalSymlinks(name); err != nil || real != name {
		return
	}
	if info, err := os.Lstat(name); err != nil || !info.Mode().IsRegular() {
		return
	}
	file, err := os.Open(name)
	if err != nil {
		return
	}
	defer file.Close() //nolint:errcheck
	z := html.NewTokenizer(io.LimitReader(file, 200<<20))
	svgDepth := 0
	for {
		switch kind := z.Next(); kind {
		case html.ErrorToken:
			return
		case html.EndTagToken:
			if tag, _ := z.TagName(); svgDepth > 0 && string(tag) == "svg" {
				svgDepth--
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, more := z.TagName()
			if kind == html.StartTagToken && string(tag) == "svg" {
				svgDepth++
			}
			if string(tag) != "a" {
				continue
			}
			// Match the attachment writer: SVG 2 href takes precedence over
			// xlink:href, even when the fallback appears first.
			ref := ""
			for more {
				k, v, next := z.TagAttr()
				if string(k) == "href" {
					ref = string(v)
					break
				}
				if svgDepth > 0 && string(k) == "xlink:href" {
					ref = string(v)
				}
				more = next
			}
			if ref != "" {
				visit(ref)
			}
		}
	}
}
