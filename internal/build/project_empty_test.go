package build

import (
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestLoadConfigEmptyFolderSuggestsQuickstart(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	req := ProjectRequest{Source: t.TempDir()}
	project, err := OpenProject(req, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { project.Close(logger) })
	_, err = project.LoadConfig(context.Background(), req, logger)
	if err == nil || !strings.Contains(err.Error(), "mdpress quickstart my-book") {
		t.Errorf("an empty folder should point to quickstart, got %v", err)
	}
}
