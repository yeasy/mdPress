// A rebuild may replace a directory that contains a previous site. Distinguish
// copies made by the generator from project files in a legacy mixed output.
package output

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

var (
	markdownBackup = regexp.MustCompile(`\.(?:md|markdown)\.bak(?:\.\d+)?$`)
	generatedImage = regexp.MustCompile(`^assets/(?:img|logo|favicon|cover)-([0-9a-f]{16})\.[^/]+$`)
)

// PossibleSiteSource covers unlisted chapters, their backups and raw images.
func PossibleSiteSource(file string) bool {
	name := strings.ToLower(filepath.Base(file))
	return config.IsChapterMarkdown(name) || utils.IsImageFilename(name) ||
		name == "book.yaml" || name == "book.json" || name == "mkdocs.yml" || markdownBackup.MatchString(name)
}

// An existing download is safe to refresh from static/ only if the site
// actually supplied it. A newly added static file can have an export's name.
func trackSiteCopy(file string) bool {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".html", ".htm", ".xhtml", ".pdf", ".epub", ".txt", ".docx", ".rtf":
		return true
	}
	return PossibleSiteSource(file)
}

// A site's 404 page is always regenerated, including for in-place builds.
// Leave only digests here: a book may provide its own site.json and should
// not have to publish an inventory of the files it ships in static/.
// Every missing address is answered with this page, so a digest is as short as
// it can be: 48 bits, which no other file of the book has by chance.
const (
	staticCopiesStart = "<!-- mdpress:copies "
	oldStaticCopies   = "<!-- mdpress:static " // v0.41: whole SHA-256 sums.
	staticKeyBytes    = 6
)

func writeStaticCopies(buf *strings.Builder, keys []string) {
	// Written even when empty: a site without it is from an earlier version.
	slices.Sort(keys)
	buf.WriteString(staticCopiesStart)
	buf.WriteString(strings.Join(slices.Compact(keys), ""))
	buf.WriteString(" -->\n")
}

func staticCopyKey(rel string, digest []byte) string {
	id := sha256.Sum256(append([]byte(filepath.ToSlash(rel)+"\x00"), digest...))
	return shortKey(id[:])
}

func shortKey(sum []byte) string { return base64.StdEncoding.EncodeToString(sum[:staticKeyBytes]) }

// SiteCopies reads the static file fingerprints from a previous build. It is
// nil for a site that has no record of them, as earlier versions wrote it.
func SiteCopies(dir string) map[string]bool {
	var copies map[string]bool
	path := filepath.Join(dir, "404.html")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return copies
	}
	page, err := os.ReadFile(path)
	if err != nil {
		return copies
	}
	if _, list, found := strings.Cut(string(page), staticCopiesStart); found {
		copies = make(map[string]bool)
		list, _, _ = strings.Cut(list, " -->")
		for key := range slices.Chunk([]byte(list), base64.StdEncoding.EncodedLen(staticKeyBytes)) {
			copies[string(key)] = true
		}
	} else if _, list, found := strings.Cut(string(page), oldStaticCopies); found {
		copies = make(map[string]bool)
		list, _, _ = strings.Cut(list, " -->")
		for field := range strings.FieldsSeq(list) {
			if sum, err := hex.DecodeString(field); err == nil && len(sum) == sha256.Size {
				copies[shortKey(sum)] = true
			}
		}
	}
	return copies
}

func fileDigest(file string) []byte {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close() //nolint:errcheck
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return nil
	}
	return sum.Sum(nil)
}

// IsSiteCopy checks the actual bytes, including for images with a
// content-derived name. A user may have replaced one after publication.
func IsSiteCopy(copies map[string]bool, file, rel, static string) bool {
	digest := fileDigest(file)
	if digest == nil {
		return false
	}
	if m := generatedImage.FindStringSubmatch(filepath.ToSlash(rel)); m != nil && utils.IsImageFilename(file) && hex.EncodeToString(digest[:8]) == m[1] {
		return true
	}
	key := staticCopyKey(rel, digest)
	if copies[key] {
		return true
	}
	// Legacy sites did not record static copies. Require the original in
	// static/ to still match, including its exact site-relative path.
	if copies == nil {
		src := filepath.Join(static, rel)
		if info, err := os.Lstat(src); err == nil && info.Mode().IsRegular() {
			return key == staticCopyKey(rel, fileDigest(src))
		}
	}
	return false
}

// KeepSiteCopies carries verified files that a staged overlay leaves in
// place. A full directory replacement does not inherit any previous files.
func KeepSiteCopies(dir, staged string) error {
	var keep []string
	if err := preserveStaticCopies(dir, staged, &keep); err != nil || len(keep) == 0 {
		return err
	}
	page := filepath.Join(staged, "404.html")
	data, err := os.ReadFile(page)
	if err != nil {
		return err
	}
	var buf strings.Builder
	html, _, _ := strings.Cut(string(data), staticCopiesStart)
	buf.WriteString(html)
	for key := range SiteCopies(staged) {
		keep = append(keep, key)
	}
	writeStaticCopies(&buf, keep)
	return os.WriteFile(page, []byte(buf.String()), 0o644)
}

func preserveStaticCopies(dir, staged string, keys *[]string) error {
	old := SiteCopies(dir)
	if len(old) == 0 {
		return nil
	}
	for _, key := range *keys {
		delete(old, key)
	}
	if len(old) == 0 {
		return nil
	}
	return filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || file == dir {
			return err
		}
		if staged != "" && filepath.Dir(file) == dir && utils.FileExists(filepath.Join(staged, d.Name())) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && trackSiteCopy(d.Name()) {
			rel, err := filepath.Rel(dir, file)
			if err != nil {
				return err
			}
			if key := staticCopyKey(rel, fileDigest(file)); old[key] {
				*keys = append(*keys, key)
			}
		}
		return nil
	})
}
