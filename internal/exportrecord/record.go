// Package exportrecord helps a knowledge base tell a manuscript's own
// downloads from independent documents kept next to it. Records are local,
// disposable and contain neither the path nor any text from the document.
package exportrecord

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
	"golang.org/x/text/unicode/norm"
)

const CacheDir = "knowledge-index"

// Project is the canonical folder used as a scope for output records.
type Project string

func ForProject(folder string) Project {
	if folder == "" || utils.CacheOptedOut() {
		return ""
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return ""
	}
	return Project(real)
}

// Keep this layout in sync with KnowledgeExportRecord on Mac. A receipt
// belongs to a single destination. Indexing a MkDocs project's parent
// folder and indexing docs/ must both recognize the same generated file.
func (p Project) record(rel string) string {
	key := filepath.ToSlash(filepath.Join(string(p), rel))
	if runtime.GOOS == "darwin" {
		key = norm.NFC.String(key)
	}
	return filepath.Join(utils.CacheRootDir(), CacheDir, fmt.Sprintf("export-v1-%x", sha256.Sum256([]byte(key))))
}

// Matches requires the full content digest. A different file subsequently
// placed at the same path must be indexed as usual.
func (p Project) Matches(rel, digest string) bool {
	if p == "" || len(digest) != 64 {
		return false
	}
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".html", ".htm", ".xhtml", ".epub", ".pdf", ".docx", ".rtf", ".txt":
	default:
		return false
	}
	name := p.record(rel)
	if info, err := os.Lstat(name); err != nil || !info.Mode().IsRegular() || info.Size() != 64 {
		return false
	}
	stored, err := os.ReadFile(name)
	return err == nil && string(stored) == digest
}

func (p Project) destination(path string) (real, rel string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", ""
	}
	real, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", ""
	}
	rel, err = filepath.Rel(string(p), real)
	// Hidden staging folders and _book are never scanned.
	name := "/" + filepath.ToSlash(rel) + "/"
	if err != nil || !filepath.IsLocal(rel) || strings.Contains(name, "/.") || strings.Contains(name, "/_book/") {
		return "", ""
	}
	return real, rel
}

// After a desktop move or a multilingual build the renderer is gone. Read
// only the generated page list, never everything in a shared output folder.
func publishedPages(site string) []string {
	name := filepath.Join(site, "site.json")
	if info, err := os.Lstat(name); err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil
	}
	data, err := os.ReadFile(name)
	var list struct {
		Pages []struct {
			Path string `json:"path"`
		} `json:"pages"`
	}
	if err != nil || json.Unmarshal(data, &list) != nil {
		return nil
	}
	pages := make([]string, 0, len(list.Pages))
	for _, item := range list.Pages {
		if fs.ValidPath(item.Path) && !strings.Contains(item.Path, "\\") && strings.HasSuffix(item.Path, ".html") {
			pages = append(pages, item.Path)
		}
	}
	return pages
}

// Remember is best effort. An unavailable cache never turns a successful
// export into a failed one. For sites, only record known generated pages:
// a shared output directory could also contain unrelated documents.
func Remember(folder string, outputs map[string]string, sitePages ...string) {
	project := ForProject(folder)
	if project == "" || utils.CacheDisabled() {
		return
	}
	dir := filepath.Join(utils.CacheRootDir(), CacheDir)
	ready := false
	save := func(path, expectedPrefix string) {
		real, rel := project.destination(path)
		if real == "" {
			return
		}
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			return
		}
		if !ready {
			if os.MkdirAll(dir, 0o700) != nil {
				return
			}
			if info, err := os.Lstat(dir); err != nil || !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
				return
			}
			ready = true
		}
		if digest := contentDigest(real); digest != "" && strings.HasPrefix(digest, expectedPrefix) {
			_ = utils.WriteFileAtomic(project.record(rel), []byte(digest), 0o600)
		}
	}
	for format, path := range outputs {
		if path == "" {
			continue
		}
		switch format {
		case "html", "pdf", "typst", "epub":
			save(path, "")
		case "site":
			site, _ := project.destination(filepath.Dir(path))
			if site == "" {
				continue
			}
			if len(sitePages) == 0 {
				sitePages = publishedPages(site)
			}
			save(path, "")
			save(filepath.Join(site, "404.html"), "")
			save(filepath.Join(site, "robots.txt"), "")
			for _, page := range sitePages {
				if page != "index.html" && filepath.IsLocal(page) {
					save(filepath.Join(site, page), "")
				}
			}
			visitDownloads(site, sitePages, save)
			visitStaticCopies(site, save)
		}
	}
}

func contentDigest(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	// Neither indexer accepts a larger file.
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > 200<<20 {
		return ""
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
