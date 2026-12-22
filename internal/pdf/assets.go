package pdf

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// AssetURLPrefix is the URL path under which the PDF generator's local
// server exposes the files of the directory given to WithAssetRoot. A local
// image rewritten to AssetURLPrefix + "<path relative to that directory>" is
// loaded by Chrome straight from disk, instead of being base64-encoded into
// the document (4/3 the size, and once per reference).
const AssetURLPrefix = "/__mdpress_assets/"

// servedAssetTypes is the allowlist of file types the asset handler serves,
// with the Content-Type to send. Everything else under the root (sources,
// configuration, dotfiles) is not served.
var servedAssetTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif",
	".svg": "image/svg+xml", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".tif": "image/tiff", ".tiff": "image/tiff",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".css": "text/css; charset=utf-8",
}

// WithAssetRoot lets the document refer to local files under dir as
// AssetURLPrefix + "<relative path>" (see utils.ImageProcessingOptions.
// LocalURLPrefix). Only images, fonts and stylesheets are served, and never
// from outside dir.
func WithAssetRoot(dir string) GeneratorOption {
	return func(g *Generator) { g.assetRoot = dir }
}

// assetHandler serves allowlisted files under root.
func assetHandler(root string) http.Handler {
	absRoot, err := filepath.Abs(root)
	if err == nil {
		if resolved, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
			absRoot = resolved
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err != nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			http.NotFound(w, r)
			return
		}
		rel, ok := strings.CutPrefix(r.URL.Path, AssetURLPrefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		f, info := openAsset(absRoot, rel)
		if f == nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		contentType, ok := servedAssetTypes[strings.ToLower(filepath.Ext(info.Name()))]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// An SVG opened directly (rather than through <img>) must not run
		// script on the generator's origin.
		w.Header().Set("Content-Security-Policy", "script-src 'none'")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	})
}

// openAsset checks both the requested and resolved names, then opens the
// file under the root so replacing a symlink cannot redirect the final read
// outside the book. The caller serves this handle without reopening a path.
func openAsset(absRoot, rel string) (*os.File, os.FileInfo) {
	local, err := filepath.Localize(rel)
	if err != nil || strings.Contains("/"+rel, "/.") {
		return nil, nil
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(absRoot, local))
	if err != nil {
		return nil, nil
	}
	target, err := filepath.Rel(absRoot, resolved)
	if err != nil || !filepath.IsLocal(target) || strings.Contains("/"+filepath.ToSlash(target), "/.") {
		return nil, nil
	}
	root, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, nil
	}
	defer root.Close()
	// Reject special files before opening, since opening a FIFO can block.
	info, err := root.Lstat(target)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	f, err := root.Open(target)
	if err != nil {
		return nil, nil
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		_ = f.Close()
		return nil, nil
	}
	return f, opened
}

// rewriteAssetURLsToFiles points AssetURLPrefix references at the files
// themselves, for the file:// fallback used when the local server cannot be
// started.
func rewriteAssetURLsToFiles(htmlContent, root string) string {
	if root == "" || !strings.Contains(htmlContent, AssetURLPrefix) {
		return htmlContent
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return htmlContent
	}
	base := (&url.URL{Scheme: "file", Path: filepath.ToSlash(absRoot) + "/"}).String()
	r := strings.NewReplacer(`="`+AssetURLPrefix, `="`+base, `='`+AssetURLPrefix, `='`+base)
	return r.Replace(htmlContent)
}

// hostGuard rejects requests whose Host header is not the server's own
// address, so a page elsewhere cannot use DNS rebinding to read the book
// through the generator's short-lived loopback server.
func hostGuard(addr string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Host, addr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
