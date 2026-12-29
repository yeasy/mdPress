package attachment

import (
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/net/html"
)

const (
	References = "references"
	Include    = "include"
)

// Selection applies the same download choices to a plan and its publication.
// Unless the user makes a choice, ordinary links travel with the book and
// source citations in answer notes retain their label without the document.
type Selection struct {
	Mode          string
	Answer        bool
	SelectedFiles bool
	Visit         func(file string, included bool)
	Navigation    func(file string) // A static page also needed for site navigation.
}

// Apply works on parsed links, leaving examples, images and external URLs
// intact. A citation is rendered as text even when its original has moved.
func (s Selection) Apply(body, root, dir string) string {
	// The tokenizer decodes title entities before checking the source marker.
	// A literal string search would miss e.g. "mdpress&#58;source".
	out, _ := rewrite(body, root, dir, "site", linkAction{selection: &s})
	return out
}

// PDFReferences keeps anchors and public links clickable in a printed book.
// Neither local files nor the temporary preview server travel with the PDF.
func PDFReferences(body string) string {
	out, _ := rewrite(body, "", "", "", linkAction{pdfReferences: true})
	return out
}

// LocalPDFTarget reports whether a parsed URL depends on the local project
// or preview server. Callers preserve in-document fragments separately.
func LocalPDFTarget(u *url.URL) bool {
	if strings.EqualFold(u.Scheme, "file") || (!u.IsAbs() && u.Host == "") {
		return true
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	ip, _ := netip.ParseAddr(host)
	return strings.EqualFold(host, "localhost") || ip.IsLoopback()
}

func (action *linkAction) selectLink(t *html.Token, u *url.URL, parseErr error, root, dir string, download bool) bool {
	s := action.selection
	if parseErr != nil || u.Host != "" || u.Path == "" || u.IsAbs() && !strings.EqualFold(u.Scheme, "file") {
		return false
	}
	marked := s.Answer
	for _, attr := range t.Attr {
		if (attr.Key == "title" || attr.Key == "xlink:title") && attr.Val == "mdpress:source" {
			marked = true
		}
	}
	ext := strings.ToLower(path.Ext(u.Path))
	// A reference to a chapter, local web page or unsupported document
	// is never an instruction to redistribute it via static/ either.
	unsupported := marked && !StaticDownload(u.Path)
	include := !unsupported && (s.Mode == Include || s.Mode == "" && !marked)
	siteRoot := strings.HasPrefix(u.Path, "/")
	if include && s.Visit == nil && (!siteRoot || !s.SelectedFiles) {
		return false
	}
	// Chapter and image navigation are separate from downloads. An explicit
	// download attribute, however, can also name a file with an unusual suffix.
	navigation := !marked && !download && navigationLink(ext)
	if navigation && (s.Navigation == nil || s.Visit == nil || (ext != "" && !webPageLink(ext))) {
		return false
	}
	name, chapterDir := u.Path, dir
	if siteRoot {
		dir, name = "static", strings.TrimPrefix(name, "/")
	}
	known := download || SupportsExtension(ext) || isOtherDownload(ext) || marked
	rel := filepath.Join(dir, filepath.FromSlash(name))
	if !u.IsAbs() && filepath.IsLocal(rel) && (rel == "." || publicPath(rel)) && !strings.Contains(name, "\\") {
		// Resolve the same static/ shadowing as the writers. Format and
		// size limits apply later, only when the original is requested.
		pageOrDir := ext == "" && !download
		file := action.selectionPath(root, dir, name, pageOrDir)
		published, static := strings.CutPrefix(file, "static/")
		if navigation {
			if static && (!pageOrDir || webPageLink(strings.ToLower(path.Ext(file)))) {
				s.Navigation(file)
				return publishHref(t, u, chapterDir, published, siteRoot)
			}
			return false
		}
		if file != "" {
			known, rel = true, file
		} else if pageOrDir && strings.HasSuffix(u.Path, "/") {
			// An unresolved directory is not a file to list in the plan.
			rel = ""
		}
		if known && rel != "" && s.Visit != nil && (!unsupported || strings.HasPrefix(filepath.ToSlash(rel), "static/")) {
			// Preserve an explicit page download for Check to diagnose, but
			// never promise an attachment the writer cannot deliver.
			s.Visit(filepath.ToSlash(rel), include && !pageLink(ext))
		}
		// A whole site's public URL must also work on a case-sensitive host.
		// A partial edition instead packages the download with its chapter.
		if file != "" && include && siteRoot {
			if s.SelectedFiles {
				return publishHref(t, u, chapterDir, file, false)
			}
			if static {
				return publishHref(t, u, chapterDir, published, true)
			}
		}
	}
	if known && !include {
		t.Data = "span"
		return true
	}
	return false
}

func (action *linkAction) selectionPath(root, dir, name string, pageOrDir bool) string {
	if pageOrDir {
		// Only a real static index is a site page. Chapter directories
		// and application routes never acquire an invented index file.
		index, err := action.resolve(root, dir, path.Join(name, "index.html"), "application/octet-stream", "site")
		if err == nil && strings.HasPrefix(index.Path, "static/") {
			return index.Path
		}
		if strings.HasSuffix(name, "/") || name == "" {
			return ""
		}
	}
	file, _ := action.resolve(root, dir, name, "application/octet-stream", "site")
	return file.Path
}

func publishHref(t *html.Token, u *url.URL, chapterDir, published string, siteRoot bool) bool {
	target := "/" + published
	if !siteRoot {
		local, err := filepath.Rel(chapterDir, filepath.FromSlash(published))
		if err != nil {
			return false
		}
		target = filepath.ToSlash(local)
	}
	if target == u.Path {
		return false
	}
	u.Path, u.RawPath = target, ""
	for i := range t.Attr {
		if t.Attr[i].Key == "href" {
			t.Attr[i].Val = u.String()
		}
	}
	return true
}

// StaticDownload identifies originals that a references-only website must
// not accidentally ship via the otherwise recursive static/ copy.
func StaticDownload(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return SupportsExtension(ext) || isOtherDownload(ext) || ext == ".py"
}
