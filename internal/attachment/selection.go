package attachment

import (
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
}

// Apply works on parsed links, leaving examples, images and external URLs
// intact. A citation is rendered as text even when its original has moved.
func (s Selection) Apply(body, root, dir string) string {
	if s.Visit == nil && s.Mode != References && !s.Answer && !s.SelectedFiles && !strings.Contains(body, "mdpress:source") {
		return body
	}
	out, _ := rewrite(body, root, dir, "site", linkAction{selection: &s})
	return out
}

func (s Selection) selectLink(t *html.Token, u *url.URL, parseErr error, root, dir string, download bool) bool {
	if parseErr != nil || u.Host != "" || u.Path == "" || u.IsAbs() && !strings.EqualFold(u.Scheme, "file") {
		return false
	}
	marked := s.Answer
	for _, attr := range t.Attr {
		if attr.Key == "title" && attr.Val == "mdpress:source" {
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
	if !marked && !download {
		switch ext {
		case "", ".md", ".markdown", ".html", ".htm", ".xhtml", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".avif", ".webp", ".css", ".js":
			return false
		}
	}
	name, chapterDir := u.Path, dir
	if siteRoot {
		dir, name = "static", strings.TrimPrefix(name, "/")
	}
	known := download || SupportsExtension(ext) || isOtherDownload(ext) || marked
	rel := filepath.Join(dir, filepath.FromSlash(name))
	if !u.IsAbs() && filepath.IsLocal(rel) && publicPath(rel) && !strings.Contains(name, "\\") {
		// Resolve the same static/ shadowing as the writers. Format and
		// size limits apply later, only when the original is requested.
		file, err := resolve(root, dir, name, "application/octet-stream", "site", nil)
		if err == nil {
			known, rel = true, file.Path
		}
		if known && s.Visit != nil && (!unsupported || strings.HasPrefix(filepath.ToSlash(rel), "static/")) {
			s.Visit(filepath.ToSlash(rel), include)
		}
		// A partial edition does not copy static/ wholesale. Package a
		// resolved download with this chapter, keeping its page fragment.
		if err == nil && include && siteRoot && s.SelectedFiles {
			if local, err := filepath.Rel(chapterDir, filepath.FromSlash(rel)); err == nil {
				u.Path, u.RawPath = filepath.ToSlash(local), ""
				for i := range t.Attr {
					if t.Attr[i].Key == "href" {
						t.Attr[i].Val = u.String()
					}
				}
				return true
			}
		}
	}
	if known && !include {
		t.Data = "span"
		return true
	}
	return false
}

// StaticDownload identifies originals that a references-only website must
// not accidentally ship via the otherwise recursive static/ copy.
func StaticDownload(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return SupportsExtension(ext) || isOtherDownload(ext) || ext == ".py"
}
