package utils

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// imageDownloadMaxAttempts bounds how often a transiently failing
	// download is tried in total.
	imageDownloadMaxAttempts = 3
	// imageRetryAfterCap is the longest Retry-After a 429/503 response may ask
	// for and still be retried; anything longer fails fast instead of stalling
	// the build.
	imageRetryAfterCap = 10 * time.Second
	// imageErrorBodyDrainLimit is how much of an error response is read so the
	// connection can be reused.
	imageErrorBodyDrainLimit = 64 * 1024
)

// imageRetryBaseDelay is the first retry delay; each further retry doubles it.
// A variable so tests can shorten it.
var imageRetryBaseDelay = 500 * time.Millisecond

// DownloadImage downloads an image from a URL and returns the local path.
// It is DownloadImageContext with context.Background().
func DownloadImage(urlStr string, destDir string) (string, error) {
	return DownloadImageContext(context.Background(), urlStr, destDir)
}

// DownloadImageContext downloads an image from a URL into destDir and returns
// the local path, reusing a previously cached download when there is one.
//
// Canceling ctx (Ctrl+C) aborts the transfer and any pending retry. Only
// transient failures are retried — timeouts, connection resets, HTTP 5xx and
// 429 (honoring a Retry-After of up to 10s) — with exponential backoff, up to
// three attempts. SSRF refusals, 4xx responses and other permanent errors fail
// on the first attempt.
func DownloadImageContext(ctx context.Context, urlStr string, destDir string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	parsedURL, err := parseImageURL(urlStr)
	if err != nil {
		return "", err
	}
	if err := EnsureDir(destDir); err != nil {
		return "", fmt.Errorf("failed to create destination directory: %w", err)
	}

	fileName := imageCacheFileName(parsedURL, urlStr)
	if cached, ok := findCachedImage(destDir, fileName, true); ok {
		return cached, nil
	}

	resp, err := fetchImage(ctx, urlStr)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close() //nolint:errcheck

	if filepath.Ext(fileName) == "" {
		if ext := imageExtensionForContentType(resp.Header.Get("Content-Type")); ext != "" {
			fileName += ext
			if cached, ok := findCachedImage(destDir, fileName, false); ok {
				return cached, nil
			}
		}
	}
	return saveImageBody(resp.Body, filepath.Join(destDir, fileName), urlStr)
}

// parseImageURL validates that urlStr is an http(s) URL the SSRF policy
// allows.
func parseImageURL(urlStr string) (*url.URL, error) {
	if !IsRemoteURL(urlStr) {
		return nil, fmt.Errorf("invalid URL: %q", urlStr)
	}
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("failed to parse URL %q: %w", urlStr, err)
	}
	if ssrfCheckEnabled.Load() {
		if err := CheckURLNotPrivate(parsedURL); err != nil {
			return nil, fmt.Errorf("blocked image download from %q: %w", urlStr, err)
		}
	}
	return parsedURL, nil
}

// imageCacheFileName derives a collision-free cache file name from the URL:
// the path's base name prefixed onto a hash of the full URL.
func imageCacheFileName(parsedURL *url.URL, urlStr string) string {
	// A URL path is slash-separated on every OS: filepath.Base would turn
	// "/" into "\\" on Windows and name the cache file "\\-<hash>".
	fileName := path.Base(parsedURL.Path)
	if fileName == "" || fileName == "/" || fileName == "." {
		return fmt.Sprintf("image-%x.png", fnv32a(urlStr))
	}
	ext := path.Ext(fileName)
	base := strings.TrimSuffix(fileName, ext)
	return fmt.Sprintf("%s-%x%s", base, fnv32a(urlStr), ext)
}

// findCachedImage returns a non-empty cached file for fileName in destDir.
// With anyExt it also accepts the same stem under another extension, which is
// how an extensionless URL is found after its Content-Type named one.
func findCachedImage(destDir, fileName string, anyExt bool) (string, bool) {
	if CacheDisabled() {
		return "", false
	}
	nonEmptyFile := func(p string) bool {
		info, err := os.Stat(p)
		return err == nil && !info.IsDir() && info.Size() > 0
	}
	destPath := filepath.Join(destDir, fileName)
	if nonEmptyFile(destPath) {
		return destPath, true
	}
	if !anyExt {
		return "", false
	}
	pattern := filepath.Join(destDir, strings.TrimSuffix(fileName, filepath.Ext(fileName))+".*")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return "", false
	}
	for _, match := range matches {
		if nonEmptyFile(match) {
			return match, true
		}
	}
	return "", false
}

// fetchImage performs the GET with retries for transient failures and returns
// a 200 response whose body the caller must close.
func fetchImage(ctx context.Context, urlStr string) (*http.Response, error) {
	for attempt := 1; ; attempt++ {
		resp, err := doImageRequest(ctx, urlStr)
		if err == nil && resp.StatusCode == http.StatusOK {
			return resp, nil
		}

		var failure error
		var retry bool
		var delay time.Duration
		if err != nil {
			failure = fmt.Errorf("failed to download image %q: %w", urlStr, err)
			retry = isTransientDownloadError(err)
		} else {
			failure = fmt.Errorf("image download failed with HTTP %d %s for %q",
				resp.StatusCode, http.StatusText(resp.StatusCode), urlStr)
			retry, delay = retryableStatus(resp, time.Now())
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, imageErrorBodyDrainLimit))
			resp.Body.Close() //nolint:errcheck
		}

		if !retry || attempt >= imageDownloadMaxAttempts || ctx.Err() != nil {
			if attempt > 1 {
				failure = fmt.Errorf("%w (after %d attempts)", failure, attempt)
			}
			return nil, failure
		}
		if delay == 0 {
			delay = imageRetryBaseDelay << (attempt - 1)
		}
		if err := sleepContext(ctx, delay); err != nil {
			return nil, fmt.Errorf("image download of %q canceled: %w", urlStr, err)
		}
	}
}

func doImageRequest(ctx context.Context, urlStr string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request for image download: %w", err)
	}
	resp, err := imageHTTPClient.Do(req)
	if err != nil {
		if resp != nil {
			resp.Body.Close() //nolint:errcheck
		}
		return nil, err
	}
	return resp, nil
}

// isTransientDownloadError reports whether a transport error is worth
// retrying: timeouts, connection resets and truncated responses. Policy
// refusals, cancellation, refused connections, TLS and DNS "no such host"
// errors are permanent.
func isTransientDownloadError(err error) bool {
	if errors.Is(err, ErrSSRFBlocked) || errors.Is(err, context.Canceled) {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return dnsErr.IsTimeout || dnsErr.IsTemporary
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, io.EOF)
}

// retryableStatus reports whether an HTTP status is transient and, for 429
// and 503, the delay the server asked for. A Retry-After beyond
// imageRetryAfterCap is not honored by waiting: the download fails instead.
func retryableStatus(resp *http.Response, now time.Time) (bool, time.Duration) {
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		delay, ok := parseRetryAfter(resp.Header.Get("Retry-After"), now)
		if !ok {
			return true, 0
		}
		if delay > imageRetryAfterCap {
			return false, 0
		}
		return true, delay
	case http.StatusRequestTimeout, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusGatewayTimeout:
		return true, 0
	default:
		return false, 0
	}
}

// parseRetryAfter parses a Retry-After header in either delta-seconds or
// HTTP-date form. ok is false when the header is absent or malformed.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		d := t.Sub(now)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// saveImageBody streams body into destPath via a temp file in the same
// directory, enforcing MaxImageSize, and renames it into place atomically.
func saveImageBody(body io.Reader, destPath, urlStr string) (string, error) {
	tmpFile, err := os.CreateTemp(filepath.Dir(destPath), "mdpress-image-*")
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

	written, err := io.Copy(tmpFile, io.LimitReader(body, MaxImageSize+1))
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
		// Another process may have won the race and written the same cache
		// file; the winner's file at destPath is valid.
		if cached, ok := findCachedImage(filepath.Dir(destPath), filepath.Base(destPath), false); ok {
			return cached, nil
		}
		return "", fmt.Errorf("failed to move cached image into place: %w", err)
	}
	renamed = true
	return destPath, nil
}
