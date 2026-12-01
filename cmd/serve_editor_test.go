package cmd

import (
	"context"
	"strings"
	"testing"
)

func TestServeEditorRequiresLocalPreview(t *testing.T) {
	t.Run("network binding", func(t *testing.T) {
		err := executeServe(context.Background(), t.TempDir(), serveOptions{Host: "0.0.0.0", Edit: true})
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Fatalf("expected local bind error, got %v", err)
		}
	})
	t.Run("remote book", func(t *testing.T) {
		err := executeServe(context.Background(), "https://github.com/yeasy/mdPress", serveOptions{Host: "127.0.0.1", Edit: true})
		if err == nil || !strings.Contains(err.Error(), "local book directory") {
			t.Fatalf("expected local source error, got %v", err)
		}
	})
}
