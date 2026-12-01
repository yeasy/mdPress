package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/config"
)

// panicOnChapterHandler is a slog handler that panics when a worker starts a
// chapter, standing in for any bug that kills the worker goroutines.
type panicOnChapterHandler struct{}

func (panicOnChapterHandler) Enabled(context.Context, slog.Level) bool { return true }
func (panicOnChapterHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "Processing chapter" {
		panic("worker exploded")
	}
	return nil
}
func (h panicOnChapterHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h panicOnChapterHandler) WithGroup(string) slog.Handler      { return h }

// TestParseChaptersParallelDoesNotLeakProducer checks that the job producer
// exits when every worker has died. It used to block forever on the job
// channel, so each failed build leaked a goroutine.
func TestParseChaptersParallelDoesNotLeakProducer(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.BookConfig{}
	cfg.SetBaseDir(dir)
	const chapters = 12
	var flat []flattenedChapter
	for i := range chapters {
		name := fmt.Sprintf("ch%02d.md", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# Chapter\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		flat = append(flat, flattenedChapter{Def: config.ChapterDef{Title: name, File: name}})
	}

	pipeline := newChapterPipeline(cfg, nil, nil, nil, slog.New(panicOnChapterHandler{}), nil)
	_, err := pipeline.parseChaptersParallel(context.Background(), flat, fileRefChapterImageOptions(), 2)
	if err == nil || !strings.Contains(err.Error(), "worker panic") {
		t.Fatalf("parseChaptersParallel() error = %v, want the worker panic", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		buf := make([]byte, 1<<20)
		stacks := string(buf[:runtime.Stack(buf, true)])
		if !strings.Contains(stacks, "parseChaptersParallel.func") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("parseChaptersParallel left goroutines behind:\n%s", stacks)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
