package library

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/yeasy/mdpress/internal/bookicon"
	"github.com/yeasy/mdpress/internal/config"
)

// Volume is what a shelf shows of a book.
type Volume struct {
	Entry
	Title    string `json:"title"`
	Author   string `json:"author,omitempty"`
	Language string `json:"language,omitempty"`
	Chapters int    `json:"chapters,omitempty"`
	// Cover is the file of the book's own cover, or "".
	Cover string `json:"cover,omitempty"`
	// Cloth colors the cover of a book without one. The same title always has
	// the same cloth.
	Cloth Cloth `json:"cloth"`
	// Problem says why the book cannot be read, if so. It stays on the shelf
	// under the name of its folder.
	Problem string `json:"problem,omitempty"`
}

// Cloth is the binding of a book without a cover of its own.
type Cloth struct {
	Base string `json:"base"` // The board.
	Edge string `json:"edge"` // Its darker spine.
	Ink  string `json:"ink"`  // The title on it.
}

// cloths are calm colors that go together in any order. White-ish ink on each
// has a contrast of at least 7:1.
var cloths = []Cloth{
	{"#27435f", "#1d334a", "#f4efe4"}, // navy
	{"#2f5148", "#233e37", "#f4efe4"}, // pine
	{"#7a3038", "#602329", "#f8ece4"}, // madder
	{"#6f4228", "#57331e", "#f8ede0"}, // russet
	{"#4a4066", "#393150", "#f1ecf6"}, // iris
	{"#3d4654", "#2e3541", "#eff1f4"}, // slate
	{"#1f5361", "#173f4a", "#eaf4f4"}, // teal
	{"#5a4a2c", "#463921", "#f6efdd"}, // umber
}

func clothOf(title string) Cloth {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(title))
	return cloths[hash.Sum32()%uint32(len(cloths))] //nolint:gosec // The list is short.
}

// Read reads what a shelf shows of its books, in their order.
func Read(ctx context.Context, dir string, books []Entry) []Volume {
	volumes := make([]Volume, len(books))
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(2, runtime.GOMAXPROCS(0)))
	for i, book := range books {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			volumes[i] = readVolume(ctx, dir, book)
		})
	}
	wg.Wait()
	return volumes
}

func readVolume(ctx context.Context, shelf string, book Entry) Volume {
	dir := filepath.Join(shelf, filepath.FromSlash(book.ID))
	volume := Volume{Entry: book, Title: filepath.Base(dir)}
	cfg, err := config.Discover(ctx, dir)
	if err != nil {
		volume.Problem = fmt.Sprint(err)
	} else {
		if title := coverTitle(cfg.Book.Title); title != "" {
			volume.Title = title
		}
		volume.Author, volume.Language = cfg.Book.Author, cfg.Book.Language
		volume.Chapters = len(config.FlattenChapters(cfg.Chapters))
		volume.Cover = bookicon.Cover(cfg.BaseDir(), dir, cfg.Book.Cover.Image, cfg.Book.Title)
	}
	volume.Cloth = clothOf(volume.Title)
	return volume
}

// coverTitle drops the marks around a whole Chinese title, which a list of
// books does without.
func coverTitle(title string) string {
	title = strings.TrimSpace(title)
	if inner, ok := strings.CutPrefix(title, "《"); ok {
		if inner, ok = strings.CutSuffix(inner, "》"); ok && !strings.ContainsAny(inner, "《》") {
			return strings.TrimSpace(inner)
		}
	}
	return title
}

// Dir is the folder of a book on the shelf in dir, or an error if the ID is
// not one of its books.
func Dir(dir, id string) (string, error) {
	for _, book := range Detect(dir).Books {
		if book.ID == id {
			return filepath.Join(dir, filepath.FromSlash(id)), nil
		}
	}
	return "", fmt.Errorf("%s: %w", id, os.ErrNotExist)
}

// Named is a book of which only the folder is known so far.
func Named(book Entry) Volume {
	title := path.Base(book.ID)
	return Volume{Entry: book, Title: title, Cloth: clothOf(title)}
}
