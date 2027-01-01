package library

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// tree makes files below a new folder. A name ending in a slash is a folder.
func tree(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(file, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		content := ""
		if strings.HasSuffix(name, ".md") {
			content = "# Contents\n\n* [One](one.md)\n"
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestDetect(t *testing.T) {
	for name, test := range map[string]struct {
		files []string
		kind  Kind
		books string
	}{
		"a book":                            {[]string{"SUMMARY.md", "a/book.yaml", "b/book.yaml"}, Book, ""},
		"a book in several languages":       {[]string{"LANGS.md", "en/SUMMARY.md", "zh/SUMMARY.md"}, Book, ""},
		"books":                             {[]string{"go/book.yaml", "rust/SUMMARY.md"}, Shelf, "go rust"},
		"numbers in order":                  {[]string{"10-b/book.yaml", "2-a/book.yaml"}, Shelf, "2-a 10-b"},
		"loose notes beside books":          {[]string{"todo.md", "AGENTS.md", "a/book.yaml", "b/book.json"}, Shelf, "a b"},
		"other folders beside books":        {[]string{"a/book.yaml", "b/book.yaml", "tests/x.py", "drafts/one.md", "pictures/", "scripts/", "old/", "data/"}, Shelf, "a b"},
		"more projects than books":          {[]string{"a/book.yaml", "b/book.yaml", "p/.git/", "q/.git/", "r/.git/"}, Folder, "a b"},
		"a shelf among projects":            {[]string{"s/a/book.yaml", "s/b/book.yaml", "s/c/book.yaml", "p/.git/", "q/.git/"}, Folder, "s/a s/b s/c"},
		"books that are repositories":       {[]string{"a/book.yaml", "a/.git/", "b/book.yaml", "b/.git/", "site/.git/"}, Shelf, "a b"},
		"books by subject":                  {[]string{"tech/go/book.yaml", "tech/rust/book.yaml", "life/tea/book.yaml", "one/book.yaml"}, Shelf, "one life/tea tech/go tech/rust"},
		"one book":                          {[]string{"a/book.yaml", "b/"}, Folder, "a"},
		"a project with a manual":           {[]string{"docs/manual/book.yaml", "examples/book.yaml", "main.go"}, Folder, "examples docs/manual"},
		"editions without LANGS.md":         {[]string{"en/SUMMARY.md", "zh-Hans/SUMMARY.md"}, Folder, "en zh-Hans"},
		"editions by other names":           {[]string{"english/SUMMARY.md", "cn/SUMMARY.md"}, Folder, "cn english"},
		"short names that are no languages": {[]string{"ml/book.yaml", "go/book.yaml"}, Shelf, "go ml"},
		"built and hidden folders":          {[]string{"a/book.yaml", "_book/book.yaml", "node_modules/book.yaml", ".x/book.yaml", "__mdpress/book.yaml"}, Folder, "a"},
		"bare Markdown":                     {[]string{"a/one.md", "b/two.md"}, Folder, ""},
		"nothing":                           {nil, Folder, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := Detect(tree(t, test.files...))
			var ids []string
			for _, book := range got.Books {
				ids = append(ids, book.ID)
			}
			if books := strings.Join(ids, " "); got.Kind != test.kind || books != test.books {
				t.Errorf("Detect = %s with %q, want %s with %q", got.Kind, books, test.kind, test.books)
			}
		})
	}
}

func TestDetectIgnoresSavedAnswers(t *testing.T) {
	root := tree(t, "a/SUMMARY.md", "b/book.yaml")
	note := "---\nsource: ai-answer\n---\n\n# Summary\n"
	if err := os.WriteFile(filepath.Join(root, "a", "SUMMARY.md"), []byte(note), 0o600); err != nil {
		t.Fatal(err)
	}
	if IsBook(filepath.Join(root, "a")) {
		t.Error("a saved answer called SUMMARY.md made its folder a book")
	}
}

func TestRead(t *testing.T) {
	root := tree(t, "a/SUMMARY.md", "a/one.md", "a/cover.png", "b/book.yaml", "c/SUMMARY.md", "c/one.md")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("b/book.yaml", "book: [broken")
	write("c/book.json", `{"title": "《读书》", "author": "某人", "language": "zh-CN"}`)
	got := Read(context.Background(), root, Detect(root).Books)
	if len(got) != 3 {
		t.Fatalf("got %d books", len(got))
	}
	if !strings.HasSuffix(got[0].Cover, filepath.Join("a", "cover.png")) || got[0].Chapters != 1 || got[0].Problem != "" {
		t.Errorf("a = %+v", got[0])
	}
	if got[1].Title != "b" || got[1].Problem == "" {
		t.Errorf("a broken book left the shelf: %+v", got[1])
	}
	if got[2].Title != "读书" || got[2].Author != "某人" || got[2].Cloth.Base == "" {
		t.Errorf("c = %+v", got[2])
	}
}

func TestDir(t *testing.T) {
	root := tree(t, "a/book.yaml", "b/book.yaml", "notes/one.md")
	if dir, err := Dir(root, "a"); err != nil || dir != filepath.Join(root, "a") {
		t.Errorf("Dir(a) = %q, %v", dir, err)
	}
	for _, id := range []string{"notes", "..", "../" + filepath.Base(root) + "/a", "", "/"} {
		if _, err := Dir(root, id); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Dir(%q) = %v", id, err)
		}
	}
}

func TestClothsAreLegible(t *testing.T) {
	light := func(hex string) float64 {
		value, err := strconv.ParseUint(hex[1:], 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		channel := func(shift uint) float64 {
			c := float64(value>>shift&255) / 255
			if c <= .04045 {
				return c / 12.92
			}
			return math.Pow((c+.055)/1.055, 2.4)
		}
		return .2126*channel(16) + .7152*channel(8) + .0722*channel(0)
	}
	for _, cloth := range cloths {
		if ratio := (light(cloth.Ink) + .05) / (light(cloth.Base) + .05); ratio < 7 {
			t.Errorf("%s on %s has a contrast of %.1f", cloth.Ink, cloth.Base, ratio)
		}
	}
}

func TestThumbnail(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	cover := filepath.Join(t.TempDir(), "cover.png")
	picture := image.NewNRGBA(image.Rect(0, 0, 1200, 1600))
	for y := range 800 { // Red above, clear below.
		for x := range 1200 {
			picture.Set(x, y, color.NRGBA{200, 0, 0, 255})
		}
	}
	file, err := os.Create(cover)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, picture), file.Close()); err != nil {
		t.Fatal(err)
	}
	small, err := Thumbnail(cover)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Thumbnail(cover)
	if err != nil || again != small {
		t.Errorf("made the copy twice: %q, %v", again, err)
	}
	opened, err := os.Open(small)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	got, _, err := image.Decode(opened)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds().Dx() != 480 || got.Bounds().Dy() != 640 {
		t.Errorf("size = %v", got.Bounds())
	}
	if r, g, _, _ := got.At(240, 100).RGBA(); r>>8 < 190 || g>>8 > 20 {
		t.Errorf("above = %v", got.At(240, 100))
	}
	if r, _, _, _ := got.At(240, 600).RGBA(); r>>8 < 245 {
		t.Errorf("a clear part is not white: %v", got.At(240, 600))
	}
	if err := os.WriteFile(cover, []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Thumbnail(cover); !errors.Is(err, ErrNoThumbnail) {
		t.Errorf("SVG = %v", err)
	}
}
