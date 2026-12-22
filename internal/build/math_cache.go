package build

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/pkg/utils"
)

// mathCache keeps typeset formulas between builds, for every output format.
// They share the parsed chapters' private cache, lifetime and eviction budget.
// Each entry contains only KaTeX output, never chapter HTML, so changing prose
// or links leaves the formula sequence reusable.
//
// Unlike parsed chapters, the key leaves out the executable: typesetting is
// most of the time a book of formulas takes, and what KaTeX draws does not
// change when mdPress is updated. katex.OutputVersion covers the times it does.
type mathCache struct{}

// newMathCache returns the cache for a build, or nil when caching is off.
func newMathCache() katex.SpanCache {
	if utils.CacheDisabled() {
		return nil
	}
	return mathCache{}
}

// mathWriters recycles gzip writers, which hold large buffers: formats are
// built at the same time and all store formulas.
var mathWriters = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}

const maxCachedMathBytes = 4 << 20

func mathCachePath(markers []string) (string, string) {
	key := utils.StableHash("math", katex.Version, katex.OutputVersion, utils.StableHash(markers...))
	return filepath.Join(parsedChaptersCacheDir(), key[:2], key+".gz"), key
}

func (mathCache) Load(markers []string) []string {
	path, key := mathCachePath(markers)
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
	n, err := io.Copy(&buf, io.LimitReader(r, maxCachedMathBytes+1))
	if err != nil || n > maxCachedMathBytes {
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

func (mathCache) Store(markers, rendered []string) {
	path, key := mathCachePath(markers)
	size := len(key) + len(rendered) - 1
	for _, span := range rendered {
		size += len(span)
		if size > maxCachedMathBytes || span == "" || strings.ContainsRune(span, 0) {
			return
		}
	}
	var buf bytes.Buffer
	writer := mathWriters.Get().(*gzip.Writer)
	defer mathWriters.Put(writer)
	writer.Reset(&buf)
	if _, err := io.WriteString(writer, key); err != nil {
		return
	}
	if _, err := io.WriteString(writer, strings.Join(rendered, "\x00")); err != nil {
		return
	}
	if writer.Close() == nil {
		_ = storeChapterData(path, buf.Bytes())
	}
}
