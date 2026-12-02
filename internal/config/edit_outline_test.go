package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestEditOutlineKeepsYAMLAndSummaryPositions(t *testing.T) {
	const yamlBook = "# metadata\nbook:  {title: 'Book'} # keep spelling\nchapters:\n  - title: 'A' # chapter note\n    file: a.md\n    sections:\n      - {file: sub.md, title: Sub}\n  # B stays with its comment\n  - b.md\n# output comment\noutput: {formats: [site]}\n"
	const summary = "# Summary\n\n## First group\n* [A](a.md)\n  - [Sub](sub.md)\n\n## Second group\n- [B](b.md)\n"
	for _, tc := range []struct{ source, outline string }{
		{"book.yaml", yamlBook}, {"SUMMARY.md", summary},
	} {
		for _, placement := range []struct {
			name          string
			after, before string
			child         bool
			want          []string
			depth         int
		}{
			{"first", "", "", false, []string{"New guide (v2).md", "a.md", "sub.md", "b.md"}, 0},
			{"after subtree", "a.md", "", false, []string{"a.md", "sub.md", "New guide (v2).md", "b.md"}, 0},
			{"before nested", "", "sub.md", false, []string{"a.md", "New guide (v2).md", "sub.md", "b.md"}, 1},
			{"append child", "a.md", "", true, []string{"a.md", "sub.md", "New guide (v2).md", "b.md"}, 1},
			{"promote scalar", "b.md", "", true, []string{"a.md", "sub.md", "b.md", "New guide (v2).md"}, 1},
		} {
			t.Run(tc.source+"/"+placement.name, func(t *testing.T) {
				dir := t.TempDir()
				writeFiles(t, dir, map[string]string{
					tc.source: strings.ReplaceAll(tc.outline, "\n", "\r\n"),
					"a.md":    "# A\n", "b.md": "# B\n", "sub.md": "# Sub\n",
					"New guide (v2).md": "# A [new] guide!\n",
				})
				path := filepath.Join(dir, tc.source)
				if err := os.Chmod(path, 0o640); err != nil {
					t.Fatal(err)
				}
				initial, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				cfg, err := Discover(t.Context(), dir)
				if err != nil {
					t.Fatal(err)
				}
				first, err := ReadEditableOutline(cfg, path)
				if err != nil {
					t.Fatal(err)
				}
				if len(first.Unlisted) != 1 || first.Unlisted[0].Title != "A [new] guide!" {
					t.Fatalf("unlisted = %+v", first.Unlisted)
				}
				add := AddOutlineChapterRequest{File: first.Unlisted[0].File, Revision: first.Revision, Before: placement.before, After: placement.after, AsChild: placement.child}
				if err := AddOutlineChapter(cfg, path, add); err != nil {
					t.Fatal(err)
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(bytes.ReplaceAll(raw, []byte("\r\n"), nil), []byte("\n")) {
					t.Errorf("mixed line endings: %q", raw)
				}
				if tc.source == "book.yaml" {
					for _, kept := range []string{"book:  {title: 'Book'} # keep spelling", "# chapter note", "# B stays with its comment", "# output comment\r\noutput: {formats: [site]}"} {
						if strings.Count(string(raw), kept) != 1 {
							t.Errorf("lost or repeated %q:\n%s", kept, raw)
						}
					}
				} else {
					for _, line := range strings.Split(strings.TrimSpace(summary), "\n") {
						if line != "" && !strings.Contains(string(raw), line+"\r\n") {
							t.Errorf("removed %q", line)
						}
					}
				}
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != initial.Mode().Perm() {
					t.Fatalf("mode changed: %v %v", info, err)
				}
				cfg, err = Discover(t.Context(), dir)
				if err != nil {
					t.Fatal(err)
				}
				actual := outlineChapters(cfg.Chapters)
				var files []string
				for _, ch := range actual {
					files = append(files, ch.File)
					if ch.File == add.File && (ch.Title != "A [new] guide!" || ch.Depth != placement.depth) {
						t.Errorf("added chapter = %+v", ch)
					}
				}
				if !slices.Equal(files, placement.want) {
					t.Fatalf("files=%v want=%v", files, placement.want)
				}
				if err := AddOutlineChapter(cfg, path, add); !errors.Is(err, ErrOutlineConflict) {
					t.Errorf("stale retry = %v", err)
				}
			})
		}
	}
}

func TestEditOutlineUsesActiveSourceAndRejectsUnsafeInput(t *testing.T) {
	dir := t.TempDir()
	const summary = "* [Start](a.md)\n"
	const settings = "book: {title: Demo}\nchapters: []\n"
	writeFiles(t, dir, map[string]string{"book.yaml": settings, "SUMMARY.md": summary, "a.md": "# A\n", "new.md": "# New\n", "assets/private.md": "# Asset notes\n"})
	cfg, err := Discover(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	src := cfg.OutlineFile
	shot, err := ReadEditableOutline(cfg, src)
	if err != nil {
		t.Fatal(err)
	}
	if shot.Source != "SUMMARY.md" {
		t.Fatalf("selected source %q", shot.Source)
	}
	for _, file := range []string{"../x.md", "assets/private.md", "a.md", "/outside.md", "new.txt"} {
		if err := AddOutlineChapter(cfg, src, AddOutlineChapterRequest{Revision: shot.Revision, File: file}); err == nil {
			t.Errorf("accepted %s", file)
		}
	}
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"other.md": "# Private"})
	other := filepath.Join(outside, "other.md")
	if err := os.Symlink(other, filepath.Join(dir, "linked.md")); err == nil {
		if err := AddOutlineChapter(cfg, src, AddOutlineChapterRequest{Revision: shot.Revision, File: "linked.md"}); err == nil {
			t.Error("registered symlink")
		}
	}
	if _, err := ReadEditableOutline(cfg, other); !errors.Is(err, ErrOutlineUnsupported) {
		t.Errorf("outside source accepted: %v", err)
	}
	if err := os.WriteFile(src, []byte(summary+"\n<!-- editor change -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AddOutlineChapter(cfg, src, AddOutlineChapterRequest{Revision: shot.Revision, File: "new.md"}); !errors.Is(err, ErrOutlineConflict) {
		t.Errorf("external edit: %v", err)
	}
	day, err := os.ReadFile(src)
	if err != nil || string(day) != summary+"\n<!-- editor change -->\n" {
		t.Fatalf("external edit changed: %q %v", day, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "book.yaml"))
	if err != nil || string(got) != settings {
		t.Fatalf("edited fallback source book.yaml: %q %v", got, err)
	}
}

func TestConcurrentOutlineEditHasOneWinner(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"book.yaml": "book: {title: T}\nchapters: [a.md]\n", "a.md": "# A\n", "first.md": "# First\n", "second.md": "# Second\n"})
	cfg, err := Discover(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	src := cfg.OutlineFile
	shot, err := ReadEditableOutline(cfg, src)
	if err != nil {
		t.Fatal(err)
	}
	errs := make([]error, 2)
	var workers sync.WaitGroup
	for i, file := range []string{"first.md", "second.md"} {
		workers.Go(func() {
			errs[i] = AddOutlineChapter(cfg, src, AddOutlineChapterRequest{Revision: shot.Revision, File: file, After: "a.md"})
		})
	}
	workers.Wait()
	success, conflict := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrOutlineConflict):
			conflict++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Errorf("save results: %v", errs)
	}
}

func TestEditNestedGitBookNavigation(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".gitbook.yaml":           "root: docs\nstructure: {readme: manual/intro.md, summary: manual/contents.md}\n",
		"docs/manual/contents.md": "# Contents\n\n* [Home](intro.md)\n  * [Guide](../topics/guide.md)\n",
		"docs/manual/intro.md":    "# Intro\n", "docs/topics/guide.md": "# Guide\n", "docs/topics/new.md": "# New guide\n",
	})
	cfg, err := Discover(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	shot, err := ReadEditableOutline(cfg, cfg.OutlineFile)
	if err != nil {
		t.Fatal(err)
	}
	if shot.Source != "manual/contents.md" {
		t.Fatal(shot.Source)
	}
	err = AddOutlineChapter(cfg, cfg.OutlineFile, AddOutlineChapterRequest{File: "topics/new.md", After: "topics/guide.md", Revision: shot.Revision})
	if err != nil {
		t.Fatal(err)
	}
	after, err := Discover(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := outlineChapters(after.Chapters); len(got) != 3 || got[2].File != "topics/new.md" || got[2].Depth != 1 {
		t.Fatalf("incorrect GitBook navigation: %+v", got)
	}
	raw, err := os.ReadFile(cfg.OutlineFile)
	if err != nil || !strings.Contains(string(raw), "  * [New guide](../topics/new.md)") {
		t.Fatalf("unexpected navigation: %s, %v", raw, err)
	}
}

func TestOutlineRefusesUnsupportedYAMLWithoutChangingIt(t *testing.T) {
	for _, source := range []string{
		"book: {title: Book}\nshared: &source [a.md]\nchapters: *source\n",
		"book: {title: Book}\nchapters: [a.md]\n---\nextra-document: keep\n",
	} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"book.yaml": source, "a.md": "# One", "new.md": "# New"})
		cfg, err := Discover(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ReadEditableOutline(cfg, cfg.OutlineFile); !errors.Is(err, ErrOutlineUnsupported) {
			t.Fatalf("unexpected discovery: %v", err)
		}
		if err := AddOutlineChapter(cfg, cfg.OutlineFile, AddOutlineChapterRequest{Revision: "old", File: "new.md"}); err == nil {
			t.Fatal("unsupported source changed")
		}
		raw, err := os.ReadFile(cfg.OutlineFile)
		if err != nil || string(raw) != source {
			t.Fatal("original document changed")
		}
	}
}
