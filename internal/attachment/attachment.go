// Package attachment resolves downloadable documents referenced by chapter links.
package attachment

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
	"golang.org/x/net/html"
)

// Only single-file formats hold the entire attachment in memory.
const maxEmbeddedBytes = 50 << 20

// File names one linked document inside the book. Path includes static/ when
// the source uses a public site path, while actual is the checked source.
type File struct {
	Path, Name, MediaType, Suffix string
	root, actual                  string
}

// Open is rooted so even a concurrent symlink replacement cannot redirect the
// read outside the project.
func (f File) Open() (*os.File, error) {
	return os.OpenInRoot(f.root, f.actual)
}

// Bytes reads a bounded document for a single-file publication. Site builds
// stream their copies and do not impose an embedding limit.
func (f File) Bytes() ([]byte, error) {
	src, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close() //nolint:errcheck
	data, err := io.ReadAll(io.LimitReader(src, maxEmbeddedBytes+1))
	if err == nil && len(data) > maxEmbeddedBytes {
		return nil, fmt.Errorf("file exceeds %d MiB; use an HTTPS download URL", maxEmbeddedBytes>>20)
	}
	return data, err
}

// Inline creates a download URL that travels with a standalone HTML file.
func Inline(f File) (string, error) {
	data, err := f.Bytes()
	if err != nil {
		return "", err
	}
	return "data:" + f.MediaType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// Rewrite visits real chapter links. A nil publish callback checks their
// targets without reading their contents. Site URLs can also refer to files
// in static/. Single-file formats embed only the supported document types.
func Rewrite(content, root, sourceDir, format string, publish func(File) (string, error)) (string, error) {
	return rewrite(content, root, sourceDir, format, linkAction{publish: publish})
}

// RewriteForReadingPreview keeps a chapter readable when an attachment
// cannot be published. Failed links retain their contents as plain text.
func RewriteForReadingPreview(content, root, sourceDir string, publish func(File) (string, error)) string {
	body, _ := rewrite(content, root, sourceDir, "site", linkAction{publish: publish, readingPreview: true})
	return body
}

// Check reports every invalid download, including multiple links in one chapter.
func Check(content, root, sourceDir, format string, report func(error)) {
	_, _ = rewrite(content, root, sourceDir, format, linkAction{report: report})
}

// VisitSources visits existing documents even if their format cannot
// be published. A preview can still copy static files over such a document.
func VisitSources(content, root, sourceDir string, visit func(string, os.FileInfo)) {
	_, _ = rewrite(content, root, sourceDir, "site", linkAction{source: visit})
}

// VisitSource checks one parsed link without rendering an unpublished chapter.
func VisitSource(href, root, sourceDir string, visit func(string, os.FileInfo)) {
	link := html.Token{Data: "a", Attr: []html.Attribute{{Key: "href", Val: href}}}
	_, _ = rewriteLink(&link, root, sourceDir, "site", linkAction{source: visit})
}

// RewriteTolerant publishes the downloads it can and reports the rest. A
// link that cannot be published keeps its words as plain text marked with the
// reason, so one bad link never costs the page. The live preview uses this:
// the author sees the book and the problem at once, and a build still fails.
func RewriteTolerant(content, root, sourceDir, format string, publish func(File) (string, error), report func(error)) string {
	body, _ := rewrite(content, root, sourceDir, format, linkAction{publish: publish, report: report, tolerant: true})
	return body
}

type linkAction struct {
	publish        func(File) (string, error)
	report         func(error)
	source         func(string, os.FileInfo)
	readingPreview bool
	tolerant       bool
	selection      *Selection
}

func rewrite(content, root, sourceDir, format string, action linkAction) (string, error) {
	keepText := action.readingPreview || action.tolerant
	if root == "" || !strings.Contains(content, "<") {
		return content, nil
	}
	z := html.NewTokenizer(strings.NewReader(content))
	var out strings.Builder
	offset, last, skip := 0, 0, 0
	closeUnavailable := false
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		start := offset
		offset += len(z.Raw())
		if tt != html.StartTagToken && tt != html.EndTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, more := z.TagName()
		switch string(name) {
		case "code", "pre", "svg":
			if tt == html.StartTagToken {
				skip++
			} else if tt == html.EndTagToken && skip > 0 {
				skip--
			}
		case "a":
			if skip > 0 {
				continue
			}
			if tt == html.EndTagToken {
				if closeUnavailable {
					out.WriteString(content[last:start])
					out.WriteString("</span>")
					last, closeUnavailable = offset, false
				}
				continue
			}
			token := html.Token{Type: tt, Data: "a"}
			for more {
				key, value, rest := z.TagAttr()
				token.Attr = append(token.Attr, html.Attribute{Key: string(key), Val: string(value)})
				more = rest
			}
			changed, err := rewriteLink(&token, root, sourceDir, format, action)
			if err != nil {
				if action.source != nil {
					continue
				}
				if action.report != nil {
					action.report(err)
					if !keepText {
						continue
					}
				}
				if !keepText {
					return "", err
				}
				out.WriteString(content[last:start])
				if action.readingPreview {
					out.WriteString(`<span class="attachment-unavailable">`)
				} else {
					out.WriteString(`<span class="attachment-unavailable" title="` + html.EscapeString(Reason(err)) + `">`)
				}
				if tt == html.SelfClosingTagToken {
					out.WriteString("</span>")
				}
				last, closeUnavailable = offset, tt == html.StartTagToken
				continue
			}
			if changed {
				out.WriteString(content[last:start])
				if token.Data == "span" {
					out.WriteString("<span>")
					closeUnavailable = tt == html.StartTagToken
					if !closeUnavailable {
						out.WriteString("</span>")
					}
				} else {
					out.WriteString(token.String())
				}
				last = offset
			}
		}
	}
	if last == 0 {
		return content, nil
	}
	out.WriteString(content[last:])
	return out.String(), nil
}

func rewriteLink(t *html.Token, root, sourceDir, format string, action linkAction) (bool, error) {
	href, download := -1, -1
	for i, attr := range t.Attr {
		switch attr.Key {
		case "href":
			href = i
		case "download":
			download = i
		}
	}
	if href == -1 {
		return false, nil
	}
	ref := t.Attr[href].Val
	u, err := url.Parse(ref)
	if action.selection != nil {
		return action.selection.selectLink(t, u, err, root, sourceDir, download != -1), nil
	}
	if err == nil && action.readingPreview && strings.EqualFold(u.Scheme, "file") {
		return false, errors.New("file URLs cannot open outside the reading preview")
	}
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" {
		return false, nil
	}
	ext := strings.ToLower(path.Ext(u.Path))
	if ext == ".md" || ext == ".markdown" || (action.source == nil && (ext == "" || ext == ".html" || ext == ".htm" || ext == ".xhtml")) {
		return false, nil // Chapter and page links are handled by their own renderer.
	}
	mediaType := mediaTypes[ext]
	// Do not turn arbitrary repository files into public downloads. Files
	// served via static/ are already public. Recognize common unsupported
	// distribution formats so authors can choose an explicit public URL.
	explicit := mediaType != "" || download != -1 || isOtherDownload(ext)
	if !explicit && action.source == nil {
		switch ext {
		case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".avif", ".css", ".js":
			return false, nil // Links used for image navigation and web assets.
		}
	}
	lookup := u.Path
	if strings.HasPrefix(lookup, "/") {
		if format == "site" && !action.readingPreview && action.source == nil {
			return false, nil // The deployment supplies its root-relative routes.
		}
		lookup = strings.TrimPrefix(lookup, "/")
		if !filepath.IsLocal(filepath.FromSlash(lookup)) {
			if action.readingPreview {
				return false, errors.New("attachment path leaves the reading preview")
			}
			return false, nil
		}
		sourceDir = "static"
	}
	file, err := resolve(root, sourceDir, lookup, mediaType, format, action.source)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !explicit && !action.readingPreview {
			return false, nil // An unknown suffix may belong to an application route.
		}
		return false, fmt.Errorf("local attachment %q: %w", ref, err)
	}
	if action.publish == nil {
		return false, nil
	}
	file.Suffix = (&url.URL{RawQuery: u.RawQuery, ForceQuery: u.ForceQuery, Fragment: u.Fragment, RawFragment: u.RawFragment}).String()
	target, err := action.publish(file)
	if err != nil {
		return false, fmt.Errorf("publish attachment %q: %w", ref, err)
	}
	t.Attr[href].Val = target
	if format == "html" && download == -1 {
		t.Attr = append(t.Attr, html.Attribute{Key: "download", Val: file.Name})
	} else if format == "html" && t.Attr[download].Val == "" {
		t.Attr[download].Val = file.Name
	}
	return true, nil
}

// Reason is the part of an attachment error that says what is wrong,
// without the link it was found on.
func Reason(err error) string {
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(inner) {
		err = inner
	}
	return err.Error()
}

// These are common downloadable files that require explicit publication.
// Other links may be relative application routes, not downloadable documents.
func isOtherDownload(ext string) bool {
	switch ext {
	case ".json", ".xml", ".yaml", ".yml", ".gz", ".tar", ".tgz", ".bz2", ".xz", ".7z", ".rar", ".dmg", ".exe", ".msi", ".epub", ".doc", ".xls", ".ppt", ".rtf":
		return true
	}
	return false
}

func publicPath(name string) bool {
	parts := strings.Split(filepath.ToSlash(name), "/")
	for i, part := range parts {
		gitBookAssets := part == ".gitbook" && i+1 < len(parts) && parts[i+1] == "assets"
		if strings.HasPrefix(part, ".") && !gitBookAssets {
			return false
		}
	}
	return true
}

// UnpackagedScript identifies a linked local script eligible for explicit site publication.
type UnpackagedScript struct{ Path string }

func (*UnpackagedScript) Error() string {
	return "site does not package this file type; use an HTTPS download URL or publish it in static/ for a site"
}

func resolve(root, sourceDir, ref, mediaType, format string, visit func(string, os.FileInfo)) (File, error) {
	rel := filepath.Join(sourceDir, filepath.FromSlash(ref))
	if !filepath.IsLocal(rel) || !publicPath(rel) || strings.Contains(ref, "\\") {
		return File{}, errors.New("path must name a public file inside the book; use an HTTPS URL for an external download")
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return File{}, err
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return File{}, err
	}
	candidates := []string{rel}
	if !strings.HasPrefix(filepath.ToSlash(rel), "static/") {
		candidates = []string{filepath.Join("static", rel), rel}
	}
	for _, candidate := range candidates {
		p, err := utils.SafeJoin(base, candidate)
		if err != nil {
			return File{}, err
		}
		actual, err := filepath.Rel(base, p)
		if err != nil {
			return File{}, err
		}
		if !publicPath(actual) || !strings.EqualFold(filepath.Ext(p), filepath.Ext(ref)) {
			return File{}, errors.New("downloads must refer to a public document of the linked type inside the book")
		}
		info, err := os.Stat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return File{}, err
		}
		if !info.Mode().IsRegular() {
			return File{}, errors.New("download target must be a regular file")
		}
		if visit != nil {
			visit(filepath.Join(base, candidate), info)
			if actual != candidate {
				visit(p, info)
			}
			return File{}, nil
		}
		siteStatic := format == "site" && strings.HasPrefix(filepath.ToSlash(candidate), "static/")
		if mediaType == "" && !siteStatic {
			if format == "site" && strings.EqualFold(filepath.Ext(ref), ".py") && candidate == actual {
				return File{}, &UnpackagedScript{Path: filepath.ToSlash(candidate)}
			}
			return File{}, fmt.Errorf("%s does not package this file type; use an HTTPS download URL or publish it in static/ for a site", format)
		}
		if format != "site" && info.Size() > maxEmbeddedBytes {
			return File{}, fmt.Errorf("%s embeds files up to %d MiB; use an HTTPS download URL", format, maxEmbeddedBytes>>20)
		}
		return File{Path: filepath.ToSlash(candidate), Name: path.Base(ref), MediaType: mediaType, root: base, actual: actual}, nil
	}
	return File{}, fmt.Errorf("%w: add %q to the book or static/ directory, or link to its HTTPS URL", os.ErrNotExist, filepath.ToSlash(rel))
}
