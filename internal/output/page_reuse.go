package output

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
)

// The desktop reader builds the whole book after every save, though nearly
// always one chapter changed. A page whose every ingredient is the same as in
// the preview before is therefore taken from there instead of being made
// again. Its ingredients are:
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

// pageRecordFile lists what the pages of a desktop preview were made from.
const pageRecordFile = "reader-pages.json"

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
	Page   string     `json:"page"`
	Images []imageUse `json:"images,omitempty"`
	// Math holds the page's katex.FontClasses.
	Math []string `json:"math,omitempty"`
	// From and To enclose the page's entries in search-index.json. The
	// contents in siteKey give their number and place, so they stay valid.
	From int `json:"from"`
	To   int `json:"to"`

	html, search []byte
}

// recordsPages reports whether the output is a preview the next one can take
// pages from.
func (g *SiteGenerator) recordsPages() bool {
	return g.ReadingPreview && g.NativeSidebar && !g.ReadingFile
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
		hasMath = hasMath || strings.Contains(page.Content, mathSpanClass)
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

// reusedPages returns, by page, what the previous preview has of it, or nil
// for a page that has to be made.
func (g *SiteGenerator) reusedPages(assets *assetExtractor, pages []SiteChapter, keys []string, engine string) []*pageRecord {
	reused := make([]*pageRecord, len(pages))
	if assets.previous == nil || engine == "" || !uniquePageFiles(pages) {
		return reused
	}
	var records pageRecords
	data, err := readPrevious(assets.previous, pageRecordFile)
	if err != nil || json.Unmarshal(data, &records) != nil || records.Engine != engine {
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
		html, err := readPrevious(assets.previous, pages[i].Filename)
		if err != nil || contentHash(html) != record.Page {
			return
		}
		record.html, record.search = html, index[record.From:record.To]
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
	return io.ReadAll(f)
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
