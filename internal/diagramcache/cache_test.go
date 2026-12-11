package diagramcache

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDisabledCache(t *testing.T) {
	t.Chdir(t.TempDir())
	var c Cache
	c.Store("", "abcdef", "svg")
	if _, ok := c.Load("", "abcdef"); ok {
		t.Fatal("disabled cache returned a hit")
	}
	if _, err := os.Stat("ab"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("disabled cache created a shard: %v", err)
	}
}

func TestSweepAndRefresh(t *testing.T) {
	var c Cache
	dir := t.TempDir()
	now := time.Now()
	age := func(key string, days int) string {
		t.Helper()
		c.Store(dir, key, key)
		path := filepath.Join(dir, key[:2], key+".svg")
		stamp := now.Add(-time.Duration(days) * 24 * time.Hour)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		return path
	}
	old := age("1234", 31)
	recent := age("abcd", 29)
	if data, ok := c.Load(dir, "abcd"); !ok || data != "abcd" {
		t.Fatalf("recent entry: %q, hit=%v", data, ok)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired entry still present: %v", err)
	}
	if info, err := os.Stat(recent); err != nil || info.ModTime().Before(now.Add(-time.Minute)) {
		t.Fatalf("access did not refresh modification time: %v, %v", info, err)
	}
	age("5678", 31)
	if _, ok := c.Load(dir, "5678"); !ok {
		t.Fatal("directory was swept twice")
	}
}
