package cmd

import (
	"testing"

	"github.com/yeasy/mdpress/internal/build"
)

// TestValidateScansChaptersWithLongLines pins the link and image scans to
// chapters with lines past bufio.Scanner's 64 KiB default: both used to fail
// with "token too long", which validate reported as a failed link check.
func TestValidateScansChaptersWithLongLines(t *testing.T) {
	cfg := writeLongLineBook(t)

	images, err := extractImagePaths(cfg.ResolvePath("one.md"))
	if err != nil {
		t.Fatalf("extractImagePaths: %v", err)
	}
	if len(images) != 1 || images[0] != "missing.png" {
		t.Errorf("images = %v, want [missing.png]", images)
	}

	unresolved, _, err := build.FindMarkdownLinkIssues(cfg, nil)
	if err != nil {
		t.Fatalf("findMarkdownLinkIssues: %v", err)
	}
	if len(unresolved) != 1 || unresolved[0].Target != "ghost.md" {
		t.Errorf("unresolved = %+v, want the ghost.md link", unresolved)
	}
}
