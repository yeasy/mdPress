// Package library tells a folder of books from a single book, and reads what a
// bookshelf shows of each.
package library

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"golang.org/x/text/language"
)

// Kind is what a folder holds.
type Kind string

const (
	// Book is a folder with navigation or settings of its own.
	Book Kind = "book"
	// Shelf is a folder whose subfolders are books.
	Shelf Kind = "library"
	// Folder is any other folder, including one that is read as a book
	// because it has Markdown files.
	Folder Kind = "folder"
)

// Entry is a book on a shelf.
type Entry struct {
	// ID is the book's folder below the shelf, with forward slashes.
	ID string `json:"id"`
	// Group is the folder that holds the book, or "" for the shelf itself.
	Group string `json:"group,omitempty"`
}

// Folders is what Detect finds in a folder.
type Folders struct {
	Kind Kind `json:"kind"`
	// Books are the books below the folder unless it is one itself. A Folder
	// can have some too: a directory of code projects with two manuals among
	// them may be opened as a shelf, but does not open as one by itself.
	Books []Entry `json:"books"`
}

// Detect tells what a folder holds from the names in it and up to two levels
// below. It reads no chapters, so it takes a few milliseconds.
//
// Folders that are not books never stop a folder from being a shelf: notes,
// pictures and scripts lie beside books. Only repositories of other projects
// do, when there are more of them than books.
func Detect(dir string) Folders {
	if IsBook(dir) {
		return Folders{Kind: Book}
	}
	var direct, grouped []Entry
	groups, projects := 0, 0
	for _, name := range subfolders(dir) {
		child := filepath.Join(dir, name)
		if IsBook(child) {
			direct = append(direct, Entry{ID: name})
			continue
		}
		if isRepository(child) {
			projects++
			continue
		}
		var books []Entry
		for _, below := range subfolders(child) {
			if IsBook(filepath.Join(child, below)) {
				books = append(books, Entry{ID: path.Join(name, below), Group: name})
			}
		}
		if len(books) == 0 {
			continue
		}
		grouped = append(grouped, books...)
		// A project often has one manual in a folder such as docs.
		if len(books) > 1 && !areLanguages(books) {
			groups++
		}
	}
	found := Folders{Kind: Folder, Books: append(direct, grouped...)}
	// Compare folders side by side: one full shelf among twenty projects does
	// not turn the whole directory of code into a shelf.
	if (len(direct) > 1 && !areLanguages(direct) || groups > 0) && len(direct)+groups >= projects {
		found.Kind = Shelf
	}
	return found
}

// bookFiles are the files that make a folder a book.
var bookFiles = []string{"book.yaml", "SUMMARY.md", "book.json", "LANGS.md", "mkdocs.yml", "mkdocs.yaml", ".gitbook.yaml", ".gitbook.yml"}

// IsBook reports whether a folder has navigation or settings of its own.
func IsBook(dir string) bool {
	return slices.ContainsFunc(bookFiles, func(name string) bool {
		file := filepath.Join(dir, name)
		info, err := os.Lstat(file)
		return err == nil && info.Mode().IsRegular() &&
			// An answer kept as a note can have the name of a navigation file.
			(filepath.Ext(name) != ".md" || !config.IsWorkingNote(file))
	})
}

func isRepository(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// skipped are folders of built files and dependencies.
var skipped = map[string]bool{
	"_book": true, "_output": true, "_site": true, "node_modules": true, "vendor": true,
	"__pycache__": true, "__macosx": true, "venv": true, "dist": true, "build": true, "target": true,
}

// subfolders are the names of the folders that can hold books, in the order a
// reader expects: "2-go" comes before "10-rust".
func subfolders(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		// A link is left out, as in the rest of a project.
		if entry.IsDir() && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "__mdpress") && !skipped[strings.ToLower(name)] {
			names = append(names, name)
		}
	}
	slices.SortStableFunc(names, config.NaturalCompare)
	return names
}

// languageNames are common names of folders that are not codes of languages.
var languageNames = map[string]string{
	"english": "en", "chinese": "zh", "cn": "zh", "tw": "zh", "japanese": "ja", "jp": "ja", "korean": "ko", "kr": "ko",
	"french": "fr", "german": "de", "spanish": "es", "russian": "ru", "portuguese": "pt",
}

// areLanguages reports whether the folders are the editions of one book, such
// as en and zh. English or Chinese has to be among them, since a short name
// like "ml" is also the code of a language.
func areLanguages(books []Entry) bool {
	known := false
	for _, book := range books {
		name := strings.ToLower(path.Base(book.ID))
		if code, ok := languageNames[name]; ok {
			name = code
		}
		tag, err := language.Parse(name)
		if err != nil {
			return false
		}
		base, _ := tag.Base()
		known = known || base.String() == "en" || base.String() == "zh"
	}
	return known
}
