package build

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/pkg/utils"
)

// Preview formulas share the parsed chapters' private cache, lifetime and
// eviction budget. Each entry contains only KaTeX output, never chapter HTML.
// Changing prose or links leaves the formula sequence reusable.
type previewMathCache struct {
	writer *gzip.Writer
}

const maxPreviewMathBytes = 4 << 20

func previewMathPath(markers []string) (string, string) {
	key := utils.StableHash("preview-math", rendererFingerprint(), katex.Version, utils.StableHash(markers...))
	return filepath.Join(parsedChaptersCacheDir(), key[:2], key+".gz"), key
}

func (*previewMathCache) Load(markers []string) []string {
	path, key := previewMathPath(markers)
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close() //nolint:errcheck
	r, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	defer r.Close() //nolint:errcheck
	// Read through EOF so gzip verifies the checksum. Reject a misplaced,
	// oversized or incomplete entry before passing any markup to the page.
	var buf strings.Builder
	n, err := io.Copy(&buf, io.LimitReader(r, maxPreviewMathBytes+1))
	if err != nil || n > maxPreviewMathBytes {
		return nil
	}
	body, ok := strings.CutPrefix(buf.String(), key)
	if !ok || strings.Count(body, "\x00") != len(markers)-1 {
		return nil
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return strings.Split(body, "\x00")
}

func (c *previewMathCache) Store(markers, rendered []string) {
	path, key := previewMathPath(markers)
	size := len(key) + len(rendered) - 1
	for _, span := range rendered {
		size += len(span)
		if size > maxPreviewMathBytes || span == "" || strings.ContainsRune(span, 0) {
			return
		}
	}
	var buf bytes.Buffer
	if c.writer == nil {
		c.writer = gzip.NewWriter(&buf)
	} else {
		c.writer.Reset(&buf)
	}
	if _, err := io.WriteString(c.writer, key); err != nil {
		return
	}
	if _, err := io.WriteString(c.writer, strings.Join(rendered, "\x00")); err != nil {
		return
	}
	if c.writer.Close() == nil {
		_ = storeChapterData(path, buf.Bytes())
	}
}
