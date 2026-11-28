package pdf

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func browserPID(t *testing.T, b *Browser) int {
	t.Helper()
	c := chromedp.FromContext(b.ctx)
	if c == nil || c.Browser == nil || c.Browser.Process() == nil {
		t.Fatal("shared browser has no process")
	}
	return c.Browser.Process().Pid
}

// One Chrome serves several Generate calls, concurrently, and a canceled call
// closes only its own tab.
func TestSharedBrowserServesSeveralDocuments(t *testing.T) {
	requireChrome(t)
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	b, err := StartBrowser(context.Background(), 30*time.Second)
	if err != nil {
		t.Fatalf("StartBrowser: %v", err)
	}
	defer b.Close()
	pid := browserPID(t, b)
	dir := t.TempDir()

	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			g := NewGenerator(WithBrowser(b), WithTimeout(60*time.Second))
			errs[i] = g.Generate(context.Background(), "<html><head></head><body>doc</body></html>",
				filepath.Join(dir, string(rune('a'+i))+".pdf"))
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Generate %d: %v", i, err)
		}
		if info, err := os.Stat(filepath.Join(dir, string(rune('a'+i))+".pdf")); err != nil || info.Size() == 0 {
			t.Fatalf("PDF %d missing: %v", i, err)
		}
	}

	// A canceled call reports the cancellation and leaves the browser alive.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g := NewGenerator(WithBrowser(b))
	if err := g.Generate(ctx, "<html><body>x</body></html>", filepath.Join(dir, "canceled.pdf")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Generate: got %v, want context.Canceled", err)
	}
	if err := g.Generate(context.Background(), "<html><body>after</body></html>", filepath.Join(dir, "after.pdf")); err != nil {
		t.Fatalf("Generate after a canceled call: %v", err)
	}
	if got := browserPID(t, b); got != pid {
		t.Errorf("browser process changed from %d to %d; documents should share one Chrome", pid, got)
	}

	b.Close()
	b.Close() // idempotent
	if err := g.Generate(context.Background(), "<html><body>x</body></html>", filepath.Join(dir, "closed.pdf")); err == nil {
		t.Error("Generate with a closed shared browser should fail")
	}
}

func TestStartBrowserHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := StartBrowser(ctx, time.Second); err == nil {
		t.Fatal("StartBrowser with a canceled context should fail")
	}
}

func TestCloseNilBrowser(t *testing.T) {
	var b *Browser
	b.Close()
}
