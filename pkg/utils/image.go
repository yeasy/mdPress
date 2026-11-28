package utils

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// fnv32a computes a simple FNV-1a hash to generate unique identifiers from strings.
func fnv32a(s string) uint32 {
	const offset32 = uint32(2166136261)
	const prime32 = uint32(16777619)
	h := offset32
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= prime32
	}
	return h
}

// ImgSrcRegex matches HTML <img> tags and captures the src attribute.
// Exported so that other packages (e.g. internal/output/epub) can reuse
// the same compiled pattern instead of declaring a duplicate.
var ImgSrcRegex = regexp.MustCompile(`<img\s+([^>]*\s+)?src=["']([^"']+)["']([^>]*)>`)

// HTMLTagPattern matches any HTML tag. Useful for stripping tags to obtain
// plain text.  Shared across cmd and internal/output packages.
var HTMLTagPattern = regexp.MustCompile(`<(?:[^>"']|"[^"]*"|'[^']*')*>`)

// StripHTMLTags removes all HTML tags from s, returning plain text.
func StripHTMLTags(s string) string {
	return HTMLTagPattern.ReplaceAllString(s, "")
}

const (
	// MaxImageSize is the maximum allowed size for a downloaded image (50 MB).
	MaxImageSize = 50 * 1024 * 1024
	// DefaultMaxConcurrentDownloads is the default number of concurrent image downloads.
	DefaultMaxConcurrentDownloads = 4
	// maxConcurrentDownloadsLimit caps the maximum concurrent downloads to prevent resource exhaustion.
	maxConcurrentDownloadsLimit = 32
	// imageDownloadTimeout is the timeout for downloading a single image.
	imageDownloadTimeout = 30 * time.Second
	// imageDownloadRetryDelay is the delay before retrying a failed image download.
	imageDownloadRetryDelay = 1 * time.Second
	// mimeSniffMaxBytes is the maximum number of bytes used for MIME type detection.
	mimeSniffMaxBytes = 512
	// ssrfDNSTimeout is the timeout for DNS resolution in SSRF-safe operations.
	ssrfDNSTimeout = 5 * time.Second
	// ssrfDialTimeout is the timeout for TCP dialing in SSRF-safe operations.
	ssrfDialTimeout = 10 * time.Second
)

// ErrSSRFBlocked marks a request refused because its target is a private,
// loopback or link-local address. It is never worth retrying.
var ErrSSRFBlocked = errors.New("blocked by SSRF protection")

// ssrfSafeTransport is the shared SSRF-safe transport; see newSSRFSafeTransport.
var ssrfSafeTransport = newSSRFSafeTransport(http.ProxyFromEnvironment)

// newSSRFSafeTransport clones http.DefaultTransport (TLS timeouts, idle
// connection limits, ...) and enforces the SSRF policy on every request:
//
//   - Direct connections are validated at dial time against the resolved IP
//     addresses, which also closes the DNS-rebinding window between a URL
//     pre-check and the connection.
//   - When a request is routed through a proxy (HTTP_PROXY / HTTPS_PROXY), the
//     dial goes to the proxy, which is very often on loopback
//     (HTTPS_PROXY=http://127.0.0.1:7890). The proxy address is the user's own
//     configuration and is allowed; the target, which the proxy resolves, is
//     validated with CheckURLNotPrivate instead. Transport consults Proxy for
//     every request, so redirects are covered too.
//
// proxy may be nil to disable proxying.
func newSSRFSafeTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	dt, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		dt = &http.Transport{}
	}
	t := dt.Clone()
	var proxyAddrs sync.Map // canonical host:port of proxies in use -> struct{}
	t.Proxy = nil
	if proxy != nil {
		t.Proxy = func(req *http.Request) (*url.URL, error) {
			u, err := proxy(req)
			if err != nil {
				return nil, err
			}
			if !ssrfCheckEnabled.Load() {
				return u, nil
			}
			if u == nil {
				// A direct request whose target is literally a proxy address
				// would skip the dial-time check below; check it here instead.
				if _, isProxy := proxyAddrs.Load(canonicalHostPort(req.URL)); isProxy {
					if err := CheckURLNotPrivate(req.URL); err != nil {
						return nil, err
					}
				}
				return nil, nil
			}
			if err := CheckURLNotPrivate(req.URL); err != nil {
				return nil, err
			}
			proxyAddrs.Store(canonicalHostPort(u), struct{}{})
			return u, nil
		}
	}
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if ssrfCheckEnabled.Load() {
			if _, isProxy := proxyAddrs.Load(addr); !isProxy {
				resolved, err := resolveNonPrivateAddr(ctx, addr)
				if err != nil {
					return nil, err
				}
				addr = resolved
			}
		}
		return (&net.Dialer{Timeout: ssrfDialTimeout}).DialContext(ctx, network, addr)
	}
	return t
}

// resolveNonPrivateAddr resolves host:port, rejects it if any address is
// private, and returns the first address so the dial does not repeat the
// lookup (which a rebinding DNS server could answer differently).
func resolveNonPrivateAddr(ctx context.Context, addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("failed to parse address %q: %w", addr, err)
	}
	resolveCtx, cancel := context.WithTimeout(ctx, ssrfDNSTimeout)
	defer cancel()
	ips, err := net.DefaultResolver.LookupHost(resolveCtx, host)
	if err != nil {
		return "", fmt.Errorf("dns resolution failed for %q: %w", host, err)
	}
	for _, ipStr := range ips {
		if err := checkIPNotPrivate(ipStr); err != nil {
			return "", fmt.Errorf("connection to %w", err)
		}
	}
	if len(ips) == 0 {
		return "", fmt.Errorf("dns returned no addresses for %q", host)
	}
	return net.JoinHostPort(ips[0], port), nil
}

// checkIPNotPrivate returns an error wrapping ErrSSRFBlocked when ipStr is a
// loopback, private, link-local, unspecified or "this network" address.
func checkIPNotPrivate(ipStr string) error {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return nil
	}
	// Check IPv4-mapped IPv6 addresses (e.g., ::ffff:10.0.0.1).
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("private/internal address %s is not allowed: %w", ipStr, ErrSSRFBlocked)
	}
	// Block "this network" (0.0.0.0/8) — on Linux, addresses like 0.0.0.1
	// can reach localhost services, bypassing the loopback check above.
	if v4 := ip.To4(); v4 != nil && v4[0] == 0 {
		return fmt.Errorf("'this network' address %s is not allowed: %w", ipStr, ErrSSRFBlocked)
	}
	return nil
}

// canonicalHostPort returns u's host:port with the scheme's default port
// filled in, matching the address http.Transport dials for it.
func canonicalHostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "socks5", "socks5h":
			port = "1080"
		default:
			port = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// imageHTTPClient is a shared HTTP client for image downloads, enabling TCP
// connection reuse across multiple downloads from the same host.
// Uses ssrfSafeTransport to validate resolved IPs at connection time and
// CheckRedirect to validate redirect targets, preventing DNS rebinding attacks.
var imageHTTPClient = &http.Client{
	Timeout:   imageDownloadTimeout,
	Transport: ssrfSafeTransport,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= MaxHTTPRedirects {
			return errors.New("too many redirects")
		}
		if ssrfCheckEnabled.Load() {
			if err := CheckURLNotPrivate(req.URL); err != nil {
				return fmt.Errorf("redirect blocked by SSRF check: %w", err)
			}
		}
		return nil
	},
}

// imageExtensionMap maps MIME types to file extensions.
var imageExtensionMap = map[string]string{
	"image/jpeg":    ".jpg",
	"image/png":     ".png",
	"image/gif":     ".gif",
	"image/webp":    ".webp",
	"image/svg+xml": ".svg",
	"image/bmp":     ".bmp",
	"image/tiff":    ".tiff",
	"image/x-icon":  ".ico",
}

// ImageExtForMIME returns the file extension for a given image MIME type.
// Returns the extension and true if found, or "" and false otherwise.
func ImageExtForMIME(mimeType string) (string, bool) {
	ext, ok := imageExtensionMap[mimeType]
	return ext, ok
}

// IsRemoteURL reports whether a path is an HTTP(S) URL.
func IsRemoteURL(path string) bool {
	return strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://")
}

// ImageProcessingOptions controls how image references are rewritten.
type ImageProcessingOptions struct {
	EmbedLocalAsBase64     bool
	EmbedRemoteAsBase64    bool
	RewriteLocalToFileURL  bool
	RewriteRemoteToFileURL bool
	DownloadRemote         bool
	CacheDir               string
	MaxConcurrentDownloads int
	Logger                 *slog.Logger
	// ContainmentRoot bounds where a relative image may resolve to. Paths are
	// resolved against the chapter's own directory, but validated against this
	// root, so a shared `../assets/logo.png` works while `../../etc/passwd`
	// still does not. Empty falls back to the chapter directory, which silently
	// dropped every parent-relative image.
	ContainmentRoot string
}

// DownloadImage downloads an image from a URL and returns the local path.
func DownloadImage(urlStr string, destDir string) (string, error) {
	// Validate the URL first.
	if !IsRemoteURL(urlStr) {
		return "", fmt.Errorf("invalid URL: %q", urlStr)
	}

	// Parse the URL.
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return "", fmt.Errorf("failed to parse URL %q: %w", urlStr, err)
	}

	// SSRF prevention: block requests to private/internal network addresses.
	if ssrfCheckEnabled.Load() {
		if err := CheckURLNotPrivate(parsedURL); err != nil {
			return "", fmt.Errorf("blocked image download from %q: %w", urlStr, err)
		}
	}

	// Ensure the destination directory exists.
	if err := EnsureDir(destDir); err != nil {
		return "", fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Derive a unique file name from the URL to avoid collisions.
	fileName := filepath.Base(parsedURL.Path)
	if fileName == "" || fileName == "/" || fileName == "." {
		// Use a hash of the full URL to generate a unique filename.
		fileName = fmt.Sprintf("image-%x.png", fnv32a(urlStr))
	} else {
		// Prefix with a URL hash to avoid collisions when multiple URLs share the same basename.
		ext := filepath.Ext(fileName)
		base := strings.TrimSuffix(fileName, ext)
		fileName = fmt.Sprintf("%s-%x%s", base, fnv32a(urlStr), ext)
	}

	// Build the destination path.
	destPath := filepath.Join(destDir, fileName)
	if !CacheDisabled() {
		if info, err := os.Stat(destPath); err == nil && !info.IsDir() && info.Size() > 0 {
			return destPath, nil
		}
		if matches, err := filepath.Glob(filepath.Join(destDir, strings.TrimSuffix(fileName, filepath.Ext(fileName))+".*")); err == nil {
			for _, match := range matches {
				if info, statErr := os.Stat(match); statErr == nil && !info.IsDir() && info.Size() > 0 {
					return match, nil
				}
			}
		}
	}

	// Download with a timeout so unresponsive servers do not hang forever.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, urlStr, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request for image download: %w", err)
	}
	resp, err := imageHTTPClient.Do(req)
	if err != nil {
		// Close response body if there was an error but resp is not nil.
		if resp != nil {
			resp.Body.Close() //nolint:errcheck
		}
		// Retry once for transient network errors.
		time.Sleep(imageDownloadRetryDelay)
		// Create a fresh context for the retry instead of reusing the original one,
		// which may have consumed its timeout or been canceled during the first attempt.
		retryCtx, retryCancel := context.WithTimeout(context.Background(), imageDownloadTimeout)
		defer retryCancel() // cancel runs at function exit, after body is consumed
		req, err := http.NewRequestWithContext(retryCtx, http.MethodGet, urlStr, nil)
		if err != nil {
			return "", fmt.Errorf("failed to create request for image download (retry): %w", err)
		}
		resp, err = imageHTTPClient.Do(req)
		if err != nil {
			// Close response body if there was an error on retry but resp is not nil.
			if resp != nil {
				resp.Body.Close() //nolint:errcheck
			}
			return "", fmt.Errorf("failed to download image %q (after retry): %w", urlStr, err)
		}
	}
	defer resp.Body.Close() //nolint:errcheck

	// Require a successful HTTP status.
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("image download failed with HTTP %d %s for %q", resp.StatusCode, http.StatusText(resp.StatusCode), urlStr)
	}

	if filepath.Ext(fileName) == "" {
		if ext := imageExtensionForContentType(resp.Header.Get("Content-Type")); ext != "" {
			fileName += ext
			destPath = filepath.Join(destDir, fileName)
			if !CacheDisabled() {
				if info, err := os.Stat(destPath); err == nil && !info.IsDir() && info.Size() > 0 {
					return destPath, nil
				}
			}
		}
	}

	// Create the destination file.
	tmpFile, err := os.CreateTemp(destDir, "mdpress-image-*")
	if err != nil {
		return "", fmt.Errorf("failed to create file %q: %w", destPath, err)
	}
	tmpPath := tmpFile.Name()
	renamed := false
	defer func() {
		tmpFile.Close() //nolint:errcheck
		if !renamed {
			_ = os.Remove(tmpPath)
		}
	}()

	// Copy the response body into the file with a size limit to prevent disk exhaustion.
	limitedReader := io.LimitReader(resp.Body, MaxImageSize+1)
	written, err := io.Copy(tmpFile, limitedReader)
	if err != nil {
		return "", fmt.Errorf("failed to save image: %w", err)
	}
	if written > MaxImageSize {
		return "", fmt.Errorf("image exceeds maximum allowed size of %d bytes: %q", MaxImageSize, urlStr)
	}
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("failed to finalize image download: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		// Another process may have won the race and written the same cache file.
		// Let defer clean up tmpPath; the winner's file at destPath is valid.
		if !CacheDisabled() {
			if info, statErr := os.Stat(destPath); statErr == nil && !info.IsDir() && info.Size() > 0 {
				return destPath, nil
			}
		}
		return "", fmt.Errorf("failed to move cached image into place: %w", err)
	}
	renamed = true

	return destPath, nil
}

// ImageToBase64 converts an image file to a base64 data URI.
func ImageToBase64(path string) (string, error) {
	// Check file size before reading to prevent OOM on very large images.
	fi, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("failed to stat image file: %w", err)
	}
	if fi.IsDir() {
		return "", fmt.Errorf("image path %q is a directory", path)
	}
	// A 0-byte file is what an interrupted download or a half-finished
	// `git lfs pull` leaves behind. Encoding it produces "data:image/png;base64,"
	// — a data URI the browser renders as a broken image while the build reports
	// success — so treat it as the failure it is and let the caller warn.
	if fi.Size() == 0 {
		return "", fmt.Errorf("image file %q is empty", path)
	}
	if fi.Size() > MaxImageSize {
		return "", fmt.Errorf("image %q exceeds maximum size (%d bytes)", path, MaxImageSize)
	}

	// Read the image file.
	data, err := ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read image file: %w", err)
	}

	// Detect the MIME type from file content first, then fall back to extension.
	mimeType := DetectImageMIME(path, data)

	// For SVG images containing CJK characters, inject CJK font declarations
	// so the text renders correctly when embedded as a data URI in PDF output
	// (where SVG content is isolated from external CSS).
	if mimeType == "image/svg+xml" {
		data = injectSVGCJKFonts(data)
	}

	// Encode as base64.
	base64Data := base64.StdEncoding.EncodeToString(data)

	// Build the data URI.
	dataURI := fmt.Sprintf("data:%s;base64,%s", mimeType, base64Data)
	return dataURI, nil
}

// svgFontFamilyPattern matches font-family attributes in SVG elements.
var svgFontFamilyPattern = regexp.MustCompile(`(font-family=")([^"]*)(")`)

// cjkFontFallback is the CJK font stack appended to SVG font-family attributes
// when CJK characters are detected.  These are common system CJK fonts that
// cover Chinese, Japanese, and Korean.
const cjkFontFallback = `,'PingFang SC','Hiragino Sans GB','Microsoft YaHei','Noto Sans SC','Noto Sans CJK SC','Source Han Sans SC','WenQuanYi Micro Hei'`

// injectSVGCJKFonts adds CJK font families to font-family attributes in SVG
// content when the SVG contains CJK characters.  This ensures CJK text renders
// correctly when the SVG is embedded as a data URI in PDF output, where the SVG
// is isolated from external CSS.
func injectSVGCJKFonts(data []byte) []byte {
	s := string(data)
	if !ContainsCJK(s) {
		return data
	}
	// Append CJK fonts to every font-family attribute in the SVG.
	result := svgFontFamilyPattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := svgFontFamilyPattern.FindStringSubmatch(match)
		if len(parts) < 4 {
			return match
		}
		existing := parts[2]
		// Avoid duplicate injection.
		if strings.Contains(existing, "PingFang SC") || strings.Contains(existing, "Noto Sans SC") {
			return match
		}
		return parts[1] + existing + cjkFontFallback + parts[3]
	})
	return []byte(result)
}

// injectSVGStyleForCJK inserts a <style> element after the opening <svg> tag
// that overrides font-family on all text/tspan elements to include CJK-Embedded.
func injectSVGStyleForCJK(svg string) string {
	// Find the opening <svg tag (skip any XML declaration or DOCTYPE).
	svgIdx := strings.Index(svg, "<svg")
	if svgIdx < 0 {
		return svg
	}
	idx := strings.Index(svg[svgIdx:], ">")
	if idx < 0 {
		return svg
	}
	insertPos := svgIdx + idx + 1
	style := `<style>text,tspan{font-family:"CJK-Embedded",Verdana,Geneva,"DejaVu Sans",sans-serif !important}</style>`
	return svg[:insertPos] + style + svg[insertPos:]
}

// svgTextLengthPattern matches textLength attributes in SVG text elements.
var svgTextLengthPattern = regexp.MustCompile(` textLength="[^"]*"`)

// imgWidthPattern extracts width from an <img> tag's attributes.
var imgWidthPattern = regexp.MustCompile(`width=["'](\d+)["']`)

// tryInlineCJKSVG reads a local SVG file and, if it contains CJK characters,
// returns the sanitized SVG content inlined directly into the HTML (replacing the <img>
// tag).  Inlining allows the SVG to inherit the page's CJK @font-face rules
// which are inaccessible when the SVG is isolated inside <img src="data:...">.
// Returns "" if the file is not an SVG or contains no CJK text.
func tryInlineCJKSVG(path string, originalImgTag string) string {
	// Check file size before reading to prevent OOM on large files.
	const maxInlineSVGSize = 2 * 1024 * 1024 // 2 MB
	fi, err := os.Stat(path)
	if err != nil || fi.Size() > maxInlineSVGSize {
		return ""
	}
	data, err := ReadFile(path)
	if err != nil || !looksLikeSVG(data) {
		return ""
	}
	content := string(data)
	if !ContainsCJK(content) {
		return ""
	}
	// Inline markup executes with the page's privileges, unlike an SVG
	// loaded through <img>. Strip script, event handlers and external
	// references with a parser-based allowlist before it reaches the page.
	content, err = SanitizeSVG(content)
	if err != nil {
		return ""
	}
	// Remove textLength constraints that cause CJK text to be compressed
	// (shields.io calculates textLength for Verdana, which is too narrow for CJK).
	// Inject a <style> inside the SVG to override font-family on text elements
	// with "CJK-Embedded" (the @font-face declared by the PDF generator).
	// Using <style> inside the SVG is more reliable than modifying font-family
	// attributes, as Chrome's PDF backend may not resolve @font-face names
	// from SVG element attributes.
	content = svgTextLengthPattern.ReplaceAllString(content, "")
	content = injectSVGStyleForCJK(content)

	// Extract the <svg>...</svg> portion (skip <?xml ...?> declaration).
	svgIdx := strings.Index(content, "<svg")
	if svgIdx < 0 {
		return ""
	}
	svg := content[svgIdx:]

	// Transfer width from <img> to <svg> for consistent sizing, and ensure the
	// SVG renders inline (like the <img> it replaces) rather than as a block
	// element which would break inline layouts such as badge rows.
	// Only modify the outermost <svg> tag (use count=1) to avoid corrupting
	// nested <svg> elements that may appear in complex SVGs.
	// Inject display:inline so the SVG renders like the <img> it replaces.
	// Merge into an existing style attribute to avoid producing invalid HTML
	// with duplicate style attributes (only the first is honored by browsers).
	//
	// Scope attribute checks to the opening <svg ...> tag only (up to the
	// first '>') so that child element attributes are never accidentally
	// modified.
	svgCloseIdx := strings.Index(svg, ">")
	if svgCloseIdx < 0 {
		return ""
	}
	svgOpenTag := svg[:svgCloseIdx+1]
	if strings.Contains(svgOpenTag, "style=\"") {
		newOpen := strings.Replace(svgOpenTag, "style=\"", "style=\"display:inline; ", 1)
		svg = newOpen + svg[svgCloseIdx+1:]
	} else {
		svg = strings.Replace(svg, "<svg", `<svg style="display:inline"`, 1)
	}

	if wm := imgWidthPattern.FindStringSubmatch(originalImgTag); len(wm) >= 2 {
		w := wm[1]
		// Re-check the opening tag after style injection.
		svgCloseIdx = strings.Index(svg, ">")
		if svgCloseIdx >= 0 {
			svgOpenTag = svg[:svgCloseIdx+1]
		}
		// Only add width if the <svg> tag doesn't already have one.
		if !strings.Contains(svgOpenTag, "width=") {
			svg = strings.Replace(svg, "<svg", `<svg width="`+w+`"`, 1)
		}
	}
	return svg
}

// mimeTypesByExt maps image file extensions to their MIME types.
var mimeTypesByExt = map[string]string{
	".jpg":  "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".bmp":  "image/bmp",
	".tiff": "image/tiff",
	".ico":  "image/x-icon",
}

// getImageMIME returns a MIME type from the file extension.
func getImageMIME(path string) string {
	ext := strings.ToLower(filepath.Ext(path))

	// Handle .jpeg as an alias for .jpg
	if ext == ".jpeg" {
		return "image/jpeg"
	}

	if mimeType, ok := mimeTypesByExt[ext]; ok {
		return mimeType
	}

	// Default to PNG when the extension is unknown.
	return "image/png"
}

// DetectImageMIME determines the MIME type from content when possible.
// This is more reliable than extension-only detection for remote assets
// whose URLs do not include a file suffix, such as Shields badges.
func DetectImageMIME(path string, data []byte) string {
	if looksLikeSVG(data) {
		return "image/svg+xml"
	}

	if len(data) > 0 {
		sniffLen := len(data)
		if sniffLen > mimeSniffMaxBytes {
			sniffLen = mimeSniffMaxBytes
		}
		mimeType := http.DetectContentType(data[:sniffLen])
		if strings.HasPrefix(mimeType, "image/") {
			return mimeType
		}
	}

	return getImageMIME(path)
}

func looksLikeSVG(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return false
	}
	return bytes.HasPrefix(trimmed, []byte("<svg")) ||
		(bytes.HasPrefix(trimmed, []byte("<?xml")) && bytes.Contains(trimmed, []byte("<svg")))
}

// ProcessImages resolves image paths in HTML and optionally embeds them as base64.
// An optional logger can be provided to record warnings when image processing fails.
// Pass nil to silently skip failures (legacy behavior).
func ProcessImages(htmlContent string, baseDir string, embedAsBase64 bool, logger ...*slog.Logger) (string, error) {
	var log *slog.Logger
	if len(logger) > 0 && logger[0] != nil {
		log = logger[0]
	}
	return ProcessImagesWithOptions(htmlContent, baseDir, ImageProcessingOptions{
		EmbedLocalAsBase64:     embedAsBase64,
		EmbedRemoteAsBase64:    embedAsBase64,
		DownloadRemote:         embedAsBase64,
		CacheDir:               filepath.Join(CacheRootDir(), "images"),
		MaxConcurrentDownloads: DefaultMaxConcurrentDownloads,
		Logger:                 log,
	})
}

// ProcessImagesWithOptions resolves image paths in HTML with explicit control
// over embedding, remote downloads, and file URL rewriting.
func ProcessImagesWithOptions(htmlContent string, baseDir string, options ImageProcessingOptions) (string, error) {
	if options.CacheDir == "" {
		options.CacheDir = filepath.Join(CacheRootDir(), "images")
	}
	if CacheDisabled() {
		options.CacheDir = filepath.Join(os.TempDir(), "mdpress-nocache-images")
	}
	if options.MaxConcurrentDownloads <= 0 {
		options.MaxConcurrentDownloads = DefaultMaxConcurrentDownloads
	} else if options.MaxConcurrentDownloads > maxConcurrentDownloadsLimit {
		options.MaxConcurrentDownloads = maxConcurrentDownloadsLimit
	}
	if options.EmbedRemoteAsBase64 || options.RewriteRemoteToFileURL {
		options.DownloadRemote = true
	}

	matches := ImgSrcRegex.FindAllStringSubmatch(htmlContent, -1)
	remoteImages := prefetchRemoteImages(matches, options)

	result := ImgSrcRegex.ReplaceAllStringFunc(htmlContent, func(match string) string {
		submatches := ImgSrcRegex.FindStringSubmatch(match)
		if len(submatches) < 4 {
			return match
		}

		src := submatches[2]
		prefix := submatches[1]
		suffix := submatches[3]

		if strings.HasPrefix(src, "data:") {
			return match
		}

		if IsRemoteURL(src) {
			localPath, ok := remoteImages[src]
			if !ok || localPath == "" {
				return match
			}
			switch {
			case options.EmbedRemoteAsBase64:
				// Remote SVGs are never inlined: third-party markup inside the
				// page runs with the page's privileges, while the same SVG in an
				// <img src="data:..."> is a static picture.
				dataURI, err := ImageToBase64(localPath)
				if err != nil {
					if options.Logger != nil {
						options.Logger.Warn("Failed to convert remote image to base64", slog.String("src", src), slog.Any("error", err))
					}
					return match
				}
				return fmt.Sprintf(`<img %ssrc="%s"%s>`, prefix, dataURI, suffix)
			case options.RewriteRemoteToFileURL:
				return fmt.Sprintf(`<img %ssrc="%s"%s>`, prefix, filePathToURL(localPath), suffix)
			default:
				return match
			}
		}

		// goldmark percent-encodes image destinations, so a screenshot named
		// "pic two.png" reaches us as "pic%20two.png". Looking that up on disk
		// misses, and the build then warns "file not found" about a file that is
		// sitting right there while shipping a broken <img>. A stray "%" that is
		// not a valid escape leaves the value alone rather than dropping the link.
		decodedSrc := src
		if decoded, decodeErr := url.PathUnescape(src); decodeErr == nil {
			decodedSrc = decoded
		}

		targetPath := resolveLocalImagePath(baseDir, options.ContainmentRoot, decodedSrc)
		if !FileExists(targetPath) {
			// Silence here is how a broken image reaches the reader: the <img>
			// tag looks right in view-source and nothing in the build says
			// otherwise.
			if options.Logger != nil {
				reason := "file not found"
				switch {
				case targetPath == "" && isRootedImagePath(decodedSrc):
					reason = "absolute and site-root paths are not resolved; use a path relative to the chapter"
				case targetPath == "":
					reason = "path resolves outside the book directory"
				}
				options.Logger.Warn("Image reference could not be resolved; it will be broken in the output",
					slog.String("src", src), slog.String("chapter_dir", baseDir), slog.String("reason", reason))
			}
			return match
		}

		switch {
		case options.EmbedLocalAsBase64:
			if inlined := tryInlineCJKSVG(targetPath, match); inlined != "" {
				return inlined
			}
			dataURI, err := ImageToBase64(targetPath)
			if err != nil {
				// The file exists, so the not-found warning above did not fire —
				// but an over-cap, unreadable, empty or directory target still
				// ships as a broken image in a document sold as self-contained.
				// Staying quiet here is how that reaches the reader unnoticed.
				if options.Logger != nil {
					options.Logger.Warn("Image could not be embedded; it will be broken in the output",
						slog.String("src", src), slog.String("path", targetPath), slog.Any("error", err))
				}
				return match
			}
			return fmt.Sprintf(`<img %ssrc="%s"%s>`, prefix, dataURI, suffix)
		case options.RewriteLocalToFileURL:
			return fmt.Sprintf(`<img %ssrc="%s"%s>`, prefix, filePathToURL(targetPath), suffix)
		default:
			newSrc := escapeImageHref(RelPath(baseDir, targetPath))
			return fmt.Sprintf(`<img %ssrc="%s"%s>`, prefix, newSrc, suffix)
		}
	})

	return result, nil
}

func prefetchRemoteImages(matches [][]string, options ImageProcessingOptions) map[string]string {
	if !options.DownloadRemote {
		return nil
	}
	unique := make(map[string]struct{})
	for _, match := range matches {
		if len(match) >= 3 && IsRemoteURL(match[2]) {
			unique[match[2]] = struct{}{}
		}
	}
	if len(unique) == 0 {
		return nil
	}
	if err := EnsureDir(options.CacheDir); err != nil {
		if options.Logger != nil {
			options.Logger.Debug("Failed to ensure cache directory exists", slog.String("dir", options.CacheDir), slog.Any("error", err))
		}
		return nil
	}

	results := make(map[string]string, len(unique))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, options.MaxConcurrentDownloads)

	// Capture the logger once before spawning goroutines so that all
	// goroutines use a consistent, safely-captured pointer.
	logger := options.Logger

	for src := range unique {
		wg.Add(1)
		go func(src string) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					slog.Error("panic in image prefetch goroutine", slog.String("src", src), slog.Any("panic", r))
				}
			}()
			sem <- struct{}{}
			defer func() { <-sem }()

			localPath, err := DownloadImage(src, options.CacheDir)
			if err != nil {
				if logger != nil {
					logger.Warn("Failed to download remote image, keeping original URL", slog.String("src", src), slog.Any("error", err))
				}
				return
			}
			mu.Lock()
			results[src] = localPath
			mu.Unlock()
		}(src)
	}
	wg.Wait()
	return results
}

// resolveLocalImagePath resolves src against baseDir (the chapter's directory)
// and verifies the result stays inside containmentRoot. Passing a root above
// baseDir is what allows a shared assets directory to be referenced with `../`
// without opening up arbitrary filesystem reads. An empty root means baseDir.
func resolveLocalImagePath(baseDir, containmentRoot, src string) string {
	if isRootedImagePath(src) {
		return "" // reject rooted paths to prevent reading arbitrary files
	}
	if containmentRoot == "" {
		containmentRoot = baseDir
	}
	resolved := filepath.Clean(filepath.Join(baseDir, src))
	// Ensure the resolved path stays within the containment root.
	// Use EvalSymlinks to prevent symlink-based containment bypass.
	absBase, err := filepath.Abs(containmentRoot)
	if err != nil {
		return "" // cannot verify containment; reject
	}
	absResolved, err := filepath.Abs(resolved)
	if err != nil {
		return "" // cannot verify containment; reject
	}
	// Resolve symlinks to prevent containment bypass. Only apply symlink
	// resolution when both paths can be resolved to keep them comparable.
	evaledResolved, errR := filepath.EvalSymlinks(absResolved)
	evaledBase, errB := filepath.EvalSymlinks(absBase)
	if errR == nil && errB == nil {
		absResolved = evaledResolved
		absBase = evaledBase
	}
	if !strings.HasPrefix(absResolved, absBase+string(filepath.Separator)) && absResolved != absBase {
		// Path escapes the containment root, return empty to prevent traversal
		return ""
	}
	return resolved
}

// isRootedImagePath reports whether src names a location that must not be
// resolved against the chapter directory: a Unix absolute path, a site-root
// reference the deployment supplies itself (the rule IsExternalAssetRef already
// applies to branding assets), or a Windows drive-letter or UNC path.
//
// filepath.IsAbs on its own is not enough because it is platform-dependent:
// on Windows "/assets/logo.png" is not absolute, so the same book emitted
// different HTML depending on who built it — a contributor's Windows build
// inlined the image and rewrote the src, while the Linux CI build that actually
// publishes the site left src="/assets/logo.png" and copied nothing.
func isRootedImagePath(src string) bool {
	if src == "" {
		return false
	}
	if filepath.IsAbs(src) || src[0] == '/' || src[0] == '\\' {
		return true
	}
	// Windows drive-relative ("C:logo.png") and drive-absolute ("C:\logo.png").
	if len(src) >= 2 && src[1] == ':' &&
		((src[0] >= 'a' && src[0] <= 'z') || (src[0] >= 'A' && src[0] <= 'Z')) {
		return true
	}
	return false
}

// escapeImageHref percent-encodes a filesystem-derived relative path so it is a
// valid URL reference. Path separators are preserved; a screenshot named
// "pic two.png" becomes "pic%20two.png".
func escapeImageHref(relPath string) string {
	if !strings.ContainsAny(relPath, " %?#") {
		return relPath
	}
	segments := strings.Split(relPath, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}

func filePathToURL(path string) string {
	absPath, err := filepath.Abs(path)
	if err != nil {
		absPath = path
	}
	u := url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(absPath),
	}
	return u.String()
}

func imageExtensionForContentType(contentType string) string {
	contentType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	// Handle alternate MIME type for ico
	if contentType == "image/vnd.microsoft.icon" {
		return ".ico"
	}
	// Look up extension from the shared map
	if ext, ok := ImageExtForMIME(contentType); ok {
		return ext
	}
	return ""
}

// StableHash returns a stable SHA-256 hex digest for the given strings.
func StableHash(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		// Errors from io.WriteString on hash.Hash are always nil;
		// hash writes never fail.
		_, _ = io.WriteString(h, part)
		_, _ = io.WriteString(h, "\x00")
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// ssrfCheckEnabled controls whether DownloadImage blocks private/internal IPs.
// Tests that use local HTTP servers should set this to false via DisableSSRFCheck.
// Uses atomic operations for thread-safety during parallel tests.
var ssrfCheckEnabled atomic.Bool

func init() { ssrfCheckEnabled.Store(true) }

// DisableSSRFCheck disables the SSRF prevention check. Intended for testing only.
func DisableSSRFCheck() { ssrfCheckEnabled.Store(false) }

// EnableSSRFCheck re-enables the SSRF prevention check.
func EnableSSRFCheck() { ssrfCheckEnabled.Store(true) }

// SSRFSafeTransport returns a clone of the SSRF-safe HTTP transport that
// validates resolved IP addresses at dial time to prevent DNS rebinding attacks.
// Callers should use this when building HTTP clients for user-controlled URLs.
func SSRFSafeTransport() *http.Transport {
	return ssrfSafeTransport.Clone()
}

// CheckURLNotPrivate checks that a URL's hostname does not resolve to a
// private, loopback, or link-local IP address (SSRF prevention).
// Exported so that other packages (e.g. internal/plantuml) can reuse
// the same validation instead of duplicating the logic.
func CheckURLNotPrivate(u *url.URL) error {
	host := u.Hostname()
	if host == "" {
		return errors.New("empty hostname")
	}

	// Block known internal hostnames.
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".local") {
		return fmt.Errorf("requests to %q are not allowed: %w", host, ErrSSRFBlocked)
	}

	// Resolve and check IP addresses (with timeout to prevent DNS hang).
	dnsCtx, dnsCancel := context.WithTimeout(context.Background(), ssrfDNSTimeout)
	defer dnsCancel()
	ips, err := net.DefaultResolver.LookupHost(dnsCtx, host)
	if err != nil {
		// DNS resolution failure — block the request to prevent DNS rebinding attacks.
		return fmt.Errorf("dns resolution failed for %q: %w", host, err)
	}
	for _, ipStr := range ips {
		if err := checkIPNotPrivate(ipStr); err != nil {
			return fmt.Errorf("requests to %w", err)
		}
	}
	return nil
}
