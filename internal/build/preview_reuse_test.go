package build

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// previewBook is a book on disk that a test edits at random.
type previewBook struct {
	t        *testing.T
	dir      string
	random   *rand.Rand
	chapters []string // source files in the order of SUMMARY.md
	titles   map[string]string
	bodies   map[string][]string
	terms    []string
	added    int
	live     *PreviewMemory // Set when mdpress serve builds the book.
	english  []string       // Chapters of a second language, under en/.
}

// translate gives the book a second language with some of its chapters.
func (b *previewBook) translate() {
	b.write("LANGS.md", "# Languages\n\n* [Random](.)\n* [English](en)\n")
	b.write("en/README.md", "# English book\n\nThe first page.\n")
	b.english = slices.Clone(b.chapters[:4])
	b.saveEnglish(0)
}

func (b *previewBook) saveEnglish(step int) {
	summary := "# Summary\n\n* [Start](README.md)\n"
	for i, file := range b.english {
		summary += fmt.Sprintf("* [Translated %d](%s)\n", i, file)
		b.write("en/"+file, fmt.Sprintf("# Translated %d\n\nWords of step %d.\n", i, step))
	}
	b.write("en/SUMMARY.md", summary)
}

// editEnglish changes one chapter, or which ones there are.
func (b *previewBook) editEnglish(step int) string {
	switch b.random.IntN(3) {
	case 0:
		file := b.english[b.random.IntN(len(b.english))]
		b.write("en/"+file, fmt.Sprintf("# Translated\n\nOther words of step %d.\n", step))
		return "en/" + file + " changes"
	case 1:
		if len(b.english) > 2 {
			b.english = b.english[1:]
			b.saveEnglish(step)
			return "a translation less"
		}
	}
	for _, file := range b.chapters {
		if !slices.Contains(b.english, file) {
			b.english = append(b.english, file)
			b.saveEnglish(step)
			return file + " is translated"
		}
	}
	return "nothing"
}

func newPreviewBook(t *testing.T, seed uint64) *previewBook {
	b := &previewBook{t: t, dir: t.TempDir(), random: rand.New(rand.NewPCG(seed, 1)), titles: map[string]string{}, bodies: map[string][]string{}} //nolint:gosec // G404: repeatable edits, not secrets
	for i := range 9 {
		b.addChapter(fmt.Sprintf("part%d/c%d.md", i/3, i), i)
	}
	b.write("README.md", "# Random book\n\nThe first page.\n")
	b.write("book.yaml", "book:\n  title: Random book\n  version: 1.0.0\n  author: Someone\n")
	b.terms = []string{"Kernel"}
	b.picture("part0/one.png", 1)
	b.picture("shared/two.png", 2)
	b.write("part1/data.csv", "a,b\n1,2\n")
	b.save()
	return b
}

func (b *previewBook) addChapter(file string, at int) {
	b.added++
	b.titles[file] = fmt.Sprintf("Chapter number %d", b.added)
	b.bodies[file] = []string{"Plain words about the Kernel & its <friends>.", "## Section", "More words."}
	b.chapters = slices.Insert(b.chapters, at, file)
}

func (b *previewBook) write(name, text string) {
	b.t.Helper()
	file := filepath.Join(b.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b *previewBook) picture(name string, shade int) {
	b.t.Helper()
	img := image.NewGray(image.Rect(0, 0, 10+shade%50, 8))
	img.SetGray(1, 1, color.Gray{Y: uint8(shade)}) //nolint:gosec // G115: any shade will do
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		b.t.Fatal(err)
	}
	b.write(name, data.String())
}

func (b *previewBook) save() {
	var summary strings.Builder
	summary.WriteString("# Summary\n\n* [Start](README.md)\n")
	for i, file := range b.chapters {
		indent := ""
		if i%3 != 0 {
			indent = "  "
		}
		fmt.Fprintf(&summary, "%s* [%s](%s)\n", indent, b.titles[file], file)
		b.write(file, "# "+b.titles[file]+"\n\n"+strings.Join(b.bodies[file], "\n\n")+"\n")
	}
	b.write("SUMMARY.md", summary.String())
	var glossary strings.Builder
	glossary.WriteString("# Glossary\n")
	for _, term := range b.terms {
		fmt.Fprintf(&glossary, "\n## %s\n\nWhat %s means.\n", term, term)
	}
	b.write("GLOSSARY.md", glossary.String())
}

// edit changes one thing and says what.
func (b *previewBook) edit(step int) string {
	if b.english != nil && b.random.IntN(4) == 0 {
		return b.editEnglish(step)
	}
	file := b.chapters[b.random.IntN(len(b.chapters))]
	other := b.chapters[b.random.IntN(len(b.chapters))]
	toOther, err := filepath.Rel(filepath.Dir(file), other)
	if err != nil {
		b.t.Fatal(err)
	}
	toOther = filepath.ToSlash(toOther)
	figure := fmt.Sprintf("1-%d", 1+b.random.IntN(3))
	add := func(text string) string {
		at := b.random.IntN(len(b.bodies[file]) + 1)
		b.bodies[file] = slices.Insert(b.bodies[file], at, text)
		return fmt.Sprintf("%s: add %q", file, text)
	}
	defer b.save()
	switch b.random.IntN(24) {
	case 0, 1, 2, 3:
		return add(fmt.Sprintf("Words of step %d, <b>bold</b> \u2028 & 中文。", step))
	case 4, 5:
		if n := len(b.bodies[file]); n > 1 {
			at := b.random.IntN(n)
			gone := b.bodies[file][at]
			b.bodies[file] = slices.Delete(b.bodies[file], at, at+1)
			return fmt.Sprintf("%s: remove %q", file, gone)
		}
		return add("Never empty.")
	case 6:
		return add(fmt.Sprintf("## Heading of step %d", step))
	case 7:
		b.titles[file] = fmt.Sprintf("Title of step %d", step)
		return file + ": new title"
	case 8:
		return add("See [the other](" + toOther + "#section) and [a lost one](lost.md).")
	case 9:
		return add(fmt.Sprintf(`<figure id="fig%d"><img src="../shared/two.png" alt="Two"></figure>`, step) + fmt.Sprintf("\n\nAs {{ref:fig%d}} shows.", step))
	case 10:
		return add(fmt.Sprintf("As {{ref:fig%d}} shows, or {{ref:section}}.", b.random.IntN(step+1)))
	case 11:
		return add("![two](../shared/two.png)\n\n<p class=\"caption\">Figure " + figure + " Two</p>")
	case 12:
		return add("What Figure " + figure + " says.")
	case 13:
		return add("Inline $x_" + fmt.Sprint(b.random.IntN(3)) + "$ and\n\n$$\\frac{1}{2}$$")
	case 14:
		return add("Broken $\\undefinedcommand$ formula.")
	case 15:
		b.picture("shared/two.png", step)
		return "another shared picture"
	case 16:
		name := filepath.Join(b.dir, "part0", "one.png")
		if _, err := os.Stat(name); err == nil {
			if err := os.Remove(name); err != nil {
				b.t.Fatal(err)
			}
			return "a picture is gone"
		}
		b.picture("part0/one.png", step)
		return "a picture is back"
	case 17:
		return add("![one](../part0/one.png) ![never](never.png)")
	case 18:
		return add([]string{"[The data](../part1/data.csv).", "[Not there](../part1/lost.csv).",
			"![dot](data:image/gif;base64,R0lGODlhAQABAAAAACw=)"}[b.random.IntN(3)])
	case 19:
		b.write("part1/data.csv", fmt.Sprintf("a,b\n1,%d\n", step))
		return "other data"
	case 20:
		if len(b.terms) > 1 && b.random.IntN(2) == 0 {
			b.terms = b.terms[1:]
			return "a term less"
		}
		b.terms = append(b.terms, []string{"words", "Section", "friends", "bold"}[b.random.IntN(4)]+strings.Repeat("s", len(b.terms)%2))
		return "a term more"
	case 21:
		if len(b.chapters) > 5 && b.random.IntN(2) == 0 {
			at := slices.Index(b.chapters, file)
			b.chapters = slices.Delete(b.chapters, at, at+1)
			return file + " leaves the book"
		}
		b.addChapter(fmt.Sprintf("part%d/new%d.md", b.random.IntN(3), step), b.random.IntN(len(b.chapters)+1))
		return "a new chapter"
	case 22:
		i, j := b.random.IntN(len(b.chapters)), b.random.IntN(len(b.chapters))
		b.chapters[i], b.chapters[j] = b.chapters[j], b.chapters[i]
		return "another order"
	default:
		if b.live != nil {
			b.write("static/data.csv", fmt.Sprintf("static,%d\n", step))
			b.write("part2/setting.svg", fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="9"/>`, 9+step))
			b.write("book.yaml", fmt.Sprintf("book:\n  title: Random book\n  copyright: Someone %d\n  logo: part2/setting.svg\noutput:\n  site_url: https://example.com/%d\n  head_html: <meta name=\"step\" content=\"%d\">\n",
				b.random.IntN(3), b.random.IntN(2), b.random.IntN(2)))
			return "other site settings"
		}
		b.write("book.yaml", fmt.Sprintf("book:\n  title: Random book\n  version: 1.0.%d\n  author: Someone\n  language: %s\n",
			b.random.IntN(3), []string{"en", "zh-CN"}[b.random.IntN(2)]))
		return "other settings"
	}
}

// preview builds the book as the desktop reader does and returns the output
// folder and how many pages it took from the previous one.
func (b *previewBook) preview(previous string) (string, int) {
	b.t.Helper()
	out := filepath.Join(b.t.TempDir(), "site")
	counter := &reuseCounter{Handler: slog.DiscardHandler}
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(counter))
	if b.live != nil {
		memory := NewPreviewMemory(out)
		if previous != "" {
			memory = b.live
			memory.at(previous)
		}
		cfg, err := config.Discover(b.t.Context(), b.dir)
		if err != nil {
			b.t.Fatal(err)
		}
		if _, err := BuildPreview(b.t.Context(), cfg, Resources{Trust: LocalTrust(), Memory: memory}, out, slog.New(slog.DiscardHandler), true); err != nil {
			b.t.Fatal(err)
		}
		if len(b.live.sites) == 0 {
			b.live = memory // The first preview.
		}
		return out, counter.pages
	}
	b.t.Setenv("MDPRESS_PREVIOUS_PREVIEW", previous)
	err := Build(context.Background(), Options{Source: b.dir, Formats: "site", Output: out,
		Run: RunSettings{Quiet: true, ReadingPreview: true}}, slog.New(slog.DiscardHandler))
	if err != nil {
		b.t.Fatal(err)
	}
	return out, counter.pages
}

type reuseCounter struct {
	slog.Handler
	pages int
}

func (c *reuseCounter) Enabled(context.Context, slog.Level) bool { return true }

func (c *reuseCounter) Handle(_ context.Context, record slog.Record) error {
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "reused_pages" {
			c.pages += int(attr.Value.Int64())
		}
		return true
	})
	return nil
}

// firstDifference compares two folders byte by byte.
func firstDifference(t *testing.T, one, two string) string {
	t.Helper()
	read := func(root string) map[string]string {
		files := map[string]string{}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := os.ReadFile(path) //nolint:gosec // G304: a file this test built
			name, _ := filepath.Rel(root, path)
			files[name] = string(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	first, second := read(one), read(two)
	for name, data := range first {
		if other, ok := second[name]; !ok {
			return name + " is left over"
		} else if other != data {
			at := 0
			for at < min(len(data), len(other)) && data[at] == other[at] {
				at++
			}
			return fmt.Sprintf("%s differs at %d: %q instead of %q", name, at, data[at:min(len(data), at+80)], other[at:min(len(other), at+80)])
		}
	}
	for name := range second {
		if _, ok := first[name]; !ok {
			return name + " is missing"
		}
	}
	return ""
}

// at moves the memory to where the test put the site.
func (m *PreviewMemory) at(dir string) {
	m.dir = dir
	for folder, site := range m.sites {
		site.Dir = filepath.Join(dir, folder)
	}
}

func previewEnvironment(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	t.Setenv("MDPRESS_NATIVE_SIDEBAR", "1")
}

// TestPreviewAfterEditsMatchesAFreshOne edits a book at random, and after
// every edit compares the preview made from the one before with one made from
// nothing. A page wrongly taken over shows up as a difference.
func TestPreviewAfterEditsMatchesAFreshOne(t *testing.T) {
	steps := 40
	if testing.Short() {
		steps = 10
	}
	for seed := range uint64(9) {
		live, languages := seed >= 3, seed >= 6
		t.Run(fmt.Sprintf("seed %d, live %t, languages %t", seed, live, languages), func(t *testing.T) {
			previewEnvironment(t)
			book := newPreviewBook(t, seed)
			if live {
				book.live = NewPreviewMemory("")
			}
			if languages {
				book.translate()
			}
			previous, _ := book.preview("")
			var edits []string
			total := 0
			for step := range steps {
				edits = append(edits, book.edit(step))
				after, reused := book.preview(previous)
				fresh, none := book.preview("")
				if none != 0 {
					t.Fatalf("a build from nothing took over %d pages", none)
				}
				if difference := firstDifference(t, after, fresh); difference != "" {
					t.Fatalf("step %d: %s\nafter these edits:\n%s", step, difference, strings.Join(edits, "\n"))
				}
				total += reused
				previous = after
			}
			if total < steps {
				t.Errorf("only %d pages were taken over in %d edits", total, steps)
			}
		})
	}
}

// TestPreviewMakesOnlyTheChangedPage: how much is made again does not depend
// on how long the book is.
func TestPreviewMakesOnlyTheChangedPage(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(fmt.Sprintf("live %t", live), func(t *testing.T) { checkPagesMadeAgain(t, live) })
	}
}

func checkPagesMadeAgain(t *testing.T, live bool) {
	previewEnvironment(t)
	book := newPreviewBook(t, 1)
	if live {
		book.live = NewPreviewMemory("")
	}
	pages := len(book.chapters) + 2 // The first page and the glossary.
	previous, _ := book.preview("")

	expect := func(what string, want int) {
		t.Helper()
		after, reused := book.preview(previous)
		if made := pages - reused; made != want {
			t.Errorf("%s made %d pages, want %d", what, made, want)
		}
		previous = after
	}
	expect("saving without a change", 1) // Always the first page.
	book.bodies["part1/c4.md"][0] = "Other words."
	book.save()
	expect("an edited paragraph", 2)
	book.bodies["part1/c4.md"] = append(book.bodies["part1/c4.md"], "![two](../shared/two.png)")
	book.save()
	expect("an added picture", 2)
	book.picture("shared/two.png", 9)
	expect("a changed picture", 2)
	book.bodies["part1/c4.md"] = append(book.bodies["part1/c4.md"], "[data](data.csv)")
	book.save()
	expect("an added download", 2)
	book.write("part1/data.csv", "a,b\n3,4\n")
	expect("a changed download", 2)
	book.bodies["part1/c4.md"] = book.bodies["part1/c4.md"][:len(book.bodies["part1/c4.md"])-1]
	book.save()
	expect("no download any more", 2)
	book.titles["part1/c4.md"] = "Another title"
	book.save()
	expect("a new title", pages)

	// A preview that was damaged is not taken over.
	if err := os.WriteFile(filepath.Join(previous, "part0", "c1.html"), []byte("<p>broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	expect("a damaged page", 2)
	if err := os.WriteFile(filepath.Join(previous, "search-index.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	expect("a damaged index", pages)

	if live {
		if _, err := os.Stat(filepath.Join(previous, "reader-pages.json")); err == nil {
			t.Error("the site has the preview's records in it")
		}
		// A rebuild in place has nothing to fall back on, so it makes everything.
		cfg, err := config.Discover(t.Context(), book.dir)
		if err != nil {
			t.Fatal(err)
		}
		book.live.at(previous)
		if _, err := BuildPreview(t.Context(), cfg, Resources{Trust: LocalTrust(), Memory: book.live}, previous, slog.New(slog.DiscardHandler), true); err != nil {
			t.Fatal(err)
		}
		expect("a save after a rebuild in place", 1)
	}
}

// A page of a book in several languages is taken over too, unless what it
// links to in another language changed.
func TestPreviewOfLanguagesMakesOnlyTheChangedPage(t *testing.T) {
	previewEnvironment(t)
	book := newPreviewBook(t, 1)
	book.live = NewPreviewMemory("")
	book.translate()
	pages := len(book.chapters) + 2 + len(book.english) + 1
	previous, _ := book.preview("")
	expect := func(what string, want int) {
		t.Helper()
		after, reused := book.preview(previous)
		if made := pages - reused; made != want {
			t.Errorf("%s made %d pages, want %d", what, made, want)
		}
		previous = after
	}
	expect("saving without a change", 2) // The first page of each language.
	book.bodies["part1/c4.md"][0] = "Other words."
	book.save()
	expect("an edited paragraph", 3)
	book.write("en/part0/c1.md", "# Translated 1\n\nOther words.\n")
	expect("an edited translation", 3)
}
