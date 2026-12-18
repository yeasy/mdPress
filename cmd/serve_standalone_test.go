package cmd

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestStandaloneWriter checks the background writer: it writes the file once
// the render finishes, and only the latest render ever writes.
func TestStandaloneWriter(t *testing.T) {
	dir := t.TempDir()
	w := &standaloneWriter{logger: slog.New(slog.DiscardHandler)}
	page := filepath.Join(dir, "standalone.html")

	w.Start(context.Background(), func(context.Context) ([]byte, error) { return []byte("<html>ok</html>"), nil }, dir)
	w.Wait()
	got, err := os.ReadFile(page)
	if err != nil || string(got) != "<html>ok</html>" {
		t.Fatalf("standalone.html = %q, %v; want the rendered page", got, err)
	}

	// A render that ignores cancellation and finishes late must not
	// overwrite the page of the render that superseded it, and Cancel must
	// not wait for it: the rebuild that cancels it would otherwise stall
	// behind a render of a book that is already stale.
	release := make(chan struct{})
	w.Start(context.Background(), func(context.Context) ([]byte, error) {
		<-release
		return []byte("stale"), nil
	}, dir)
	canceled := make(chan struct{})
	go func() { w.Cancel(); close(canceled) }()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("Cancel waited for a superseded render to finish")
	}
	w.Start(context.Background(), func(context.Context) ([]byte, error) { return []byte("fresh"), nil }, dir)
	close(release)
	w.Wait()
	if got, _ := os.ReadFile(page); string(got) != "fresh" {
		t.Errorf("standalone.html = %q, want the latest render's page", got)
	}
}
