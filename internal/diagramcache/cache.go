// Package diagramcache stores SVG renderings on disk by stable hash.
package diagramcache

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yeasy/mdpress/pkg/utils"
)

const maxAge = 30 * 24 * time.Hour

// Cache tracks which directories a renderer has swept. Its zero value is ready to use.
type Cache struct {
	sweptDirs sync.Map
}

func cachePath(dir, key string) string {
	return filepath.Join(dir, key[:2], key+".svg")
}

// Load returns untrusted SVG. Renderers must sanitize it before use.
func (c *Cache) Load(dir, key string) (string, bool) {
	if dir == "" {
		return "", false
	}
	c.sweepOnce(dir)
	path := cachePath(dir, key)
	data, err := utils.ReadFile(path)
	if err != nil {
		return "", false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return string(data), true
}

// Store saves a rendering best-effort. An empty directory disables the cache.
func (c *Cache) Store(dir, key, svg string) {
	if dir == "" {
		return
	}
	path := cachePath(dir, key)
	if err := utils.EnsureDir(filepath.Dir(path)); err != nil {
		return
	}
	_ = utils.WriteFileAtomic(path, []byte(svg), 0o644)
}

// sweepOnce deletes disk cache entries unused for maxAge, at most once
// per directory per Cache. Errors are ignored.
func (c *Cache) sweepOnce(dir string) {
	if _, done := c.sweptDirs.LoadOrStore(dir, struct{}{}); done {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	shards, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, shard := range shards {
		if !shard.IsDir() {
			continue
		}
		shardDir := filepath.Join(dir, shard.Name())
		files, err := os.ReadDir(shardDir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if info, err := f.Info(); err == nil && !info.IsDir() && info.ModTime().Before(cutoff) {
				_ = os.Remove(filepath.Join(shardDir, f.Name()))
			}
		}
	}
}
