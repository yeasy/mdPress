package output

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/pkg/utils"
)

// The desktop reader and mdpress serve build the whole book after every save,
// though nearly always one chapter changed. A page whose every ingredient is
// the same as in the preview before is therefore taken from there instead of
// being made again. Its ingredients are:
//
//   - what all pages share (siteKey): the engine, the settings, the
//     stylesheet, the contents with every title and heading, and where links
//     lead. When any of it changes, every page is made again;
//   - the chapter's own text (pageKey);
//   - the image files it shows. These are looked up and read again every time,
//     exactly as for a page being made, and must end up under the same name,
//     which is made from their content.
//
// Pages with inline images or downloads are always made again, and so is the
// first page, which the home page repeats.
// TestPreviewAfterEditsMatchesAFreshOne holds this to a build from nothing.
//
// Each desktop preview is a process of its own and leaves its records beside
// the pages. The pages of mdpress serve are an ordinary site, which people
// publish, so its records stay in memory (PageMemory).

// pageRecordFile lists what the pages of a desktop preview were made from.
const pageRecordFile = "reader-pages.json"

// PageMemory is what a running preview knows about the site it built last.
type PageMemory struct {
	// Dir is where that site is now. A build into Dir itself makes every page.
	Dir     string
	records *pageRecords
	byFile  map[string]*pageRecord // Those of records.Pages.
	taken   map[string]bool
}

// TakenOver reports whether the last build took a page over, and with which
// links to the book's other languages; see Linked. Both may be called for
// several pages at the same time.
func (m *PageMemory) TakenOver(page string) (links string, taken bool) {
	if m == nil || !m.taken[page] {
		return "", false
	}
	return m.byFile[page].Links, true
}

// Linked records that a page became html when its links to the book's other
// languages were filled in. links stands for all of them.
func (m *PageMemory) Linked(page, links string, html []byte) {
	if m == nil {
		return
	}
	if record := m.byFile[page]; record != nil {
		record.Links, record.Page = links, contentHash(html)
	}
}

type pageRecords struct {
	Engine string `json:"engine"`
	// Search is the hash of search-index.json.
	Search string       `json:"search"`
	Pages  []pageRecord `json:"pages"`
}

type pageRecord struct {
	File string `json:"file"`
	Key  string `json:"key"`
	// Page is the hash of the page's file.
	Page string `json:"page"`
	// Links stands for the links to other languages that were filled in later.
	Links  string     `json:"links,omitempty"`
	Images []imageUse `json:"images,omitempty"`
	// Math holds the page's katex.FontClasses.
	Math []string `json:"math,omitempty"`
	// From and To enclose the page's entries in search-index.json. The
	// contents in siteKey give their number and place, so they stay valid.
	From int `json:"from"`
	To   int `json:"to"`

	search []byte
}

// recordsPages reports whether the output is a preview the next one can take
// pages from.
func (g *SiteGenerator) recordsPages() bool {
	return g.Memory != nil || g.ReadingPreview && g.NativeSidebar && !g.ReadingFile
}

// previousSite opens the preview this one replaces, nil when there is none.
func (g *SiteGenerator) previousSite(outputDir string) *os.Root {
	dir := ""
	switch {
	case g.Memory != nil:
		if g.Memory.records != nil && filepath.Clean(g.Memory.Dir) != filepath.Clean(outputDir) {
			dir = g.Memory.Dir
		}
	case g.recordsPages():
		dir = g.PreviousPreview
	}
	if dir == "" {
		return nil
	}
	// A canceled or superseded preview may already be gone.
	previous, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	return previous
}

// engine names what made the records. Those in memory are this process's own.
func (g *SiteGenerator) engine() string {
	if g.Memory != nil {
		return "this process"
	}
	return engineIdentity()
}

// previousRecords reads the records of the preview this one replaces.
func (g *SiteGenerator) previousRecords(previous *os.Root) (records pageRecords, err error) {
	if g.Memory != nil {
		records = *g.Memory.records
		records.Pages = slices.Clone(records.Pages)
		return records, nil
	}
	data, err := readPrevious(previous, pageRecordFile)
	if err == nil {
		err = json.Unmarshal(data, &records)
	}
	return records, err
}

// keepRecords leaves the records for the next preview.
func (g *SiteGenerator) keepRecords(assets *assetExtractor, records pageRecords, reused []*pageRecord) error {
	if g.Memory != nil {
		g.Memory.records, g.Memory.byFile, g.Memory.taken = &records, map[string]*pageRecord{}, map[string]bool{}
		for i := range records.Pages {
			g.Memory.byFile[records.Pages[i].File] = &records.Pages[i]
		}
		for _, record := range reused {
			if record != nil {
				g.Memory.taken[record.File] = true
			}
		}
		return nil
	}
	data, err := json.Marshal(records)
	if err != nil {
		return fmt.Errorf("failed to marshal page records: %w", err)
	}
	if err := assets.writeFile(filepath.Join(assets.outputDir, pageRecordFile), data); err != nil {
		return fmt.Errorf("failed to write %s: %w", pageRecordFile, err)
	}
	return nil
}

// engineIdentity tells this mdPress from any other build of it.
func engineIdentity() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return utils.StableHash(path, strconv.FormatInt(info.Size(), 10), strconv.FormatInt(info.ModTime().UnixNano(), 10))
}

// siteKey stands for everything pages have in common.
func (g *SiteGenerator) siteKey(engine string, pages []SiteChapter, shared ...any) (string, error) {
	names := make([]string, len(pages))
	hasMath := false
	for i, page := range pages {
		names[i] = page.Filename
		hasMath = hasMath || strings.Contains(page.Content, katex.SpanMarker)
	}
	data, err := json.Marshal([]any{g.Meta, contentsOf(g.Chapters), names, hasMath, g.LinkKey, g.BookRoot, g.ImageRoot,
		g.SharedOutputDir, g.Provisional, g.FullSidebar, g.ReaderUILanguage, shared})
	return utils.StableHash(engine, g.CSS, string(data)), err
}

// contentsOf is the chapters without their text.
func contentsOf(chapters []SiteChapter) []SiteChapter {
	out := slices.Clone(chapters)
	for i := range out {
		out[i].Content, out[i].Markdown = "", ""
		out[i].Children = contentsOf(out[i].Children)
	}
	return out
}

func pageKey(siteKey string, page SiteChapter) string {
	return utils.StableHash(siteKey, page.Filename, page.Content, page.Markdown)
}

// reusedPages takes over the pages that stay the same. It returns, by page,
// what the previous preview has of it, or nil for a page that has to be made.
func (g *SiteGenerator) reusedPages(assets *assetExtractor, pages []SiteChapter, keys []string, engine string) []*pageRecord {
	reused := make([]*pageRecord, len(pages))
	if assets.previous == nil || engine == "" || !uniquePageFiles(pages) {
		return reused
	}
	records, err := g.previousRecords(assets.previous)
	if err != nil || records.Engine != engine {
		return reused
	}
	index, err := readPrevious(assets.previous, "search-index.json")
	if err != nil || contentHash(index) != records.Search {
		return reused
	}
	known := make(map[string]*pageRecord, len(records.Pages))
	for i := range records.Pages {
		known[records.Pages[i].File] = &records.Pages[i]
	}
	utils.ForEach(len(pages), func(i int) {
		record := known[pages[i].Filename]
		if i == 0 || record == nil || record.Key != keys[i] ||
			record.From < 0 || record.To > len(index) || record.From >= record.To {
			return
		}
		dir := chapterSourceDir(pages[i])
		for _, image := range record.Images {
			if assets.chapterImage(image.Source, g.BookRoot, dir) != image.Name {
				return
			}
		}
		if !assets.takeOverPage(pages[i].Filename, record.Page) {
			return
		}
		record.search = index[record.From:record.To]
		reused[i] = record
	})
	return reused
}

func readPrevious(previous *os.Root, name string) ([]byte, error) {
	f, err := previous.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck
	return readWhole(f)
}

func readWhole(f *os.File) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// Read says the file has ended when there is room for more.
	data := bytes.NewBuffer(make([]byte, 0, info.Size()+bytes.MinRead))
	_, err = data.ReadFrom(f)
	return data.Bytes(), err
}

// takeOverPage copies a page from the previous preview if it still has the
// hash it was written with. It writes the page at once, because a long book's
// pages would take a lot of memory together. After a failure the page is made
// again, which meets the same error and reports it.
func (a *assetExtractor) takeOverPage(name, hash string) bool {
	f, err := a.previous.Open(filepath.FromSlash(name))
	if err != nil {
		return false
	}
	defer f.Close() //nolint:errcheck
	html, err := readWhole(f)
	if err != nil || contentHash(html) != hash {
		return false
	}
	dest := filepath.Join(a.outputDir, name)
	if utils.EnsureDir(filepath.Dir(dest)) != nil {
		return false
	}
	return cloneOpened(f, dest) || os.WriteFile(dest, html, 0o644) == nil //nolint:gosec // G306: published pages must be world-readable
}

func contentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// searchPart is one page's share of search-index.json: its entries or, for a
// page of the previous preview, what they were written as.
type searchPart struct {
	entries []searchEntry
	json    []byte
}

// joinSearchParts returns the search index and where each page's part begins.
func joinSearchParts(parts []searchPart, counts []int) (index []byte, from []int, err error) {
	positions, position := make([]int, len(parts)), 0
	for i := range parts {
		positions[i] = position
		position += counts[i]
	}
	errs := make([]error, len(parts))
	utils.ForEach(len(parts), func(i int) {
		if parts[i].json == nil {
			parts[i].json, errs[i] = encodeSearchEntries(parts[i].entries, positions[i])
		}
	})
	if err := errors.Join(errs...); err != nil {
		return nil, nil, err
	}
	index, from = []byte("["), make([]int, len(parts))
	for i := range parts {
		if i > 0 {
			index = append(index, ',')
		}
		from[i] = len(index)
		index = append(index, parts[i].json...)
	}
	return append(index, ']'), from, nil
}

// encodeSearchEntries writes a page's entries, the first being the record at
// position of the index, without the brackets around them.
func encodeSearchEntries(entries []searchEntry, position int) ([]byte, error) {
	for i := range entries[1:] {
		entries[i+1].Page = &position
	}
	// The index lives in shared assets and is never inlined into HTML, so the
	// encoder's default \u003c-style escaping of <, > and & only adds
	// bytes: five per character in an index full of code samples.
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(entries); err != nil {
		return nil, err
	}
	list := bytes.TrimSuffix(out.Bytes(), []byte("\n"))
	return list[1 : len(list)-1], nil
}
