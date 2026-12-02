package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

func TestDesktopPublishReviewsAndAppliesExactOutlineChange(t *testing.T) {
	const original = `book:
  title: Test Book
  author: Tester
chapters:
  - title: Intro
    file: collection/intro.md
`
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"book.yaml":           original,
		"collection/intro.md": "# Intro\n\n[Read more](../draft.md)\n",
		"draft.md":            "# Draft notes\n",
	})
	run := func(operation string, request *config.AddOutlineChapterRequest) ([]byte, error) {
		t.Helper()
		var input, output bytes.Buffer
		if request != nil {
			if err := json.NewEncoder(&input).Encode(request); err != nil {
				t.Fatal(err)
			}
		}
		err := runDesktopPublish(context.Background(), dir, operation, &input, &output)
		return output.Bytes(), err
	}
	check := func() desktopPublishReport {
		t.Helper()
		data, err := run("check", nil)
		if err != nil {
			t.Fatal(err)
		}
		var report desktopPublishReport
		if err := json.Unmarshal(data, &report); err != nil {
			t.Fatal(err)
		}
		return report
	}
	report := check()
	if report.Outline == nil || report.Outline.Source != "book.yaml" || len(report.Outline.Unlisted) != 1 ||
		report.Outline.Unlisted[0].File != "draft.md" || len(report.Issues) != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
	for _, issue := range report.Issues {
		if issue.Kind == "link-target" && (issue.File != "collection/intro.md" || issue.Line != 3 || issue.Target != "draft.md") {
			t.Fatalf("unexpected link: %+v", issue)
		}
	}

	request := config.AddOutlineChapterRequest{Revision: report.Outline.Revision, File: "draft.md", Title: "Reviewed notes", AtEnd: true}
	if _, err := run("apply-add", &request); err == nil {
		t.Fatal("applied without a preview digest")
	}
	data, err := run("preview-add", &request)
	if err != nil {
		t.Fatal(err)
	}
	var preview config.OutlineAdditionPreview
	if err := json.Unmarshal(data, &preview); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "book.yaml")
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != original {
		t.Fatalf("preview changed the outline: %q, %v", contents, err)
	}
	if preview.Digest == "" || preview.Before != "" || preview.FirstLine != 7 || !strings.Contains(preview.After, "Reviewed notes") {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	request.PreviewDigest = preview.Digest
	request.Title = "Changed after review"
	if _, err := run("apply-add", &request); !errors.Is(err, config.ErrOutlineConflict) {
		t.Fatalf("accepted a different patch: %v", err)
	}
	request.Title = "Reviewed notes"
	if _, err := run("apply-add", &request); err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(path); err != nil || string(contents) != original+preview.After {
		t.Fatalf("the applied patch differs from its preview: %q, %v", contents, err)
	}
	if report := check(); len(report.Issues) != 0 || len(report.Outline.Unlisted) != 0 {
		t.Fatalf("publishing problems remain after the outline addition: %+v", report)
	}
}

func TestDesktopPublishReportsMkDocsPathsRelativeToSelectedProject(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"mkdocs.yml":       "site_name: Handbook\ndocs_dir: content\nnav:\n  - Home: index.md\n",
		"content/index.md": "# Welcome\n\n[More](notes.md)\n",
		"content/notes.md": "# Notes\n",
	})
	var output bytes.Buffer
	if err := runDesktopPublish(context.Background(), dir, "check", strings.NewReader(""), &output); err != nil {
		t.Fatal(err)
	}
	var report desktopPublishReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.ContentFolder != "content" || report.Outline == nil || report.Outline.Source != "mkdocs.yml" {
		t.Fatalf("unexpected project paths: %+v", report)
	}
	found := false
	for _, issue := range report.Issues {
		if issue.Kind == "link-target" {
			found = true
			if issue.File != "content/index.md" || issue.Target != "content/notes.md" {
				t.Fatalf("unexpected source or target path: %+v", issue)
			}
		}
	}
	if !found {
		t.Fatalf("link issue absent from report: %+v", report.Issues)
	}
}

func TestDesktopExportPreflightUsesSelectedScope(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"book.yaml": "book:\n  title: Guide\n  author: Tester\nchapters:\n  - title: Intro\n    file: intro.md\n  - title: Route\n    file: route.md\n",
		"intro.md":  "# Intro\n\n[Route](route.md)\n",
		"route.md":  "# Route\n\n[Missing](missing.md)\n",
		"draft.md":  "# Draft\n",
	})
	check := func(file string) desktopExportReport {
		t.Helper()
		input, err := json.Marshal(desktopExportRequest{File: file})
		if err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if err := runDesktopPublish(context.Background(), dir, "preflight", bytes.NewReader(input), &output); err != nil {
			t.Fatal(err)
		}
		var report desktopExportReport
		if err := json.Unmarshal(output.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		return report
	}
	book := check("")
	if book.PDFNeedsBrowser || len(book.Issues) != 2 || book.Issues[0].File != "route.md" || book.Issues[1].Kind != "unlisted-chapter" {
		t.Fatalf("unexpected whole-book preflight: %+v", book)
	}
	file := check("intro.md")
	if len(file.Issues) != 1 || file.Issues[0].Kind != "link-target" || file.Issues[0].Target != "route.md" {
		t.Fatalf("unexpected single-file preflight: %+v", file)
	}
}
