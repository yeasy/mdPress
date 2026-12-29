// The local passage index is separate from shared Mac knowledge artifacts.
// It can be rebuilt from originals without modifying a book or syncing text.
package kb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"

	"github.com/yeasy/mdpress/internal/exportrecord"
	"github.com/yeasy/mdpress/internal/pdfimport"
	"github.com/yeasy/mdpress/pkg/utils"
)

const IndexCacheDir = exportrecord.CacheDir

// MarkupExtractor reuses the book importer's HTML and EPUB readers.
type MarkupExtractor func(context.Context, string, []byte) (string, error)

type IndexReport struct {
	Folder    string   `json:"folder"`
	Index     string   `json:"index"`
	Documents int      `json:"documents"`
	Passages  int      `json:"passages"`
	Updated   int      `json:"updated"`
	Reused    int      `json:"reused"`
	Removed   int      `json:"removed"`
	Skipped   int      `json:"skipped"`
	Warnings  []string `json:"warnings,omitempty"`
}

func indexPath(folder string) (string, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(filepath.Clean(real)))
	return filepath.Abs(filepath.Join(utils.CacheRootDir(), IndexCacheDir, fmt.Sprintf("v1-%x.sqlite", key)))
}

// A read-only query never creates a cache or a missing database.
func openIndex(folder string, create bool) (*sql.DB, string, error) {
	name, err := indexPath(folder)
	if err != nil {
		return nil, "", err
	}
	dir := filepath.Dir(name)
	if create {
		if utils.CacheDisabled() {
			return nil, "", errors.New("indexing requires a private cache directory; check --cache-dir and --no-cache")
		}
		if err = os.MkdirAll(dir, 0700); err != nil {
			return nil, "", err
		}
	} else if utils.CacheOptedOut() {
		return nil, "", nil
	}
	info, err := os.Lstat(dir)
	if !create && errors.Is(err, fs.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) || utils.CacheDisabled() {
		return nil, "", fmt.Errorf("knowledge index directory must be private: %s", dir)
	}
	info, err = os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		if !create {
			return nil, "", nil
		}
	} else if err != nil {
		return nil, "", err
	} else if !info.Mode().IsRegular() {
		return nil, "", fmt.Errorf("not a regular index file: %s", name)
	}
	// The Go VFS accepts file:C:/... on Windows. URL.String would insert
	// an extra slash before the drive letter and change the native path.
	filename := url.URL{Path: filepath.ToSlash(name)}
	params := url.Values{"_pragma": {"busy_timeout(4000)", "trusted_schema(OFF)", "temp_store(MEMORY)"}}
	if create {
		params.Set("_txlock", "immediate")
	} else {
		params.Set("mode", "ro")
	}
	dsn := "file:" + filename.EscapedPath() + "?" + params.Encode()
	db, err := driver.Open(dsn, fts5.Register)
	if err != nil {
		return nil, "", err
	}
	db.SetMaxOpenConns(1)
	return db, name, nil
}

const schema = `
CREATE TABLE IF NOT EXISTS documents (
 path TEXT PRIMARY KEY, digest TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL,
 first_id INTEGER NOT NULL, last_id INTEGER NOT NULL, partial INTEGER NOT NULL
);
CREATE VIRTUAL TABLE IF NOT EXISTS passages USING fts5(
 terms, path UNINDEXED, page UNINDEXED, heading UNINDEXED, body UNINDEXED
);`

// Index updates the folder in a single transaction. Removed, newly excluded
// and unreadable documents lose their old passages on successful refresh.
func Index(ctx context.Context, folder string, markup MarkupExtractor) (*IndexReport, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	db, name, err := openIndex(folder, true)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return nil, err
	}
	previous, err := readEntries(ctx, tx)
	if err != nil {
		return nil, err
	}
	insert, err := tx.PrepareContext(ctx, "INSERT INTO passages(terms,path,page,heading,body) VALUES(?,?,?,?,?)")
	if err != nil {
		return nil, err
	}
	defer insert.Close()
	report := &IndexReport{Folder: folder, Index: name}
	exports := exportrecord.ForProject(folder)
	err = walkSources(ctx, root, func(rel string, info fs.FileInfo) error {
		data, readErr := readDocument(root, rel, info)
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		if readErr == nil && exports.Matches(rel, sum) {
			// Leave an earlier entry in previous to be removed on commit.
			return nil
		}
		old, exists := previous[rel]
		delete(previous, rel)
		// A refresh must resegment unchanged sources indexed before fence
		// tracking and boundary terms were supported.
		digest := "v2:" + sum
		if readErr == nil && exists && old.digest == digest && !old.partial {
			report.Reused++
			_, err := tx.ExecContext(ctx, "UPDATE documents SET size=?,mtime=? WHERE path=? AND (size!=? OR mtime!=?)", info.Size(), info.ModTime().UnixNano(), rel, info.Size(), info.ModTime().UnixNano())
			return err
		}
		if exists {
			if err := dropEntry(ctx, tx, rel, old); err != nil {
				return err
			}
		}
		var pages []pdfimport.Page
		if readErr == nil {
			pages, readErr = extract(ctx, rel, data, markup)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if readErr != nil {
			report.Skipped++
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s: %v", rel, readErr))
			return nil
		}
		var first, last int64
		missing := 0
		for _, page := range pages {
			if strings.TrimSpace(page.Text) == "" {
				missing++
				continue
			}
			err := eachPassage(page.Text, func(heading, body string) error {
				terms := strings.Join(Tokenize(path.Base(rel)+" "+heading+" "+body), " ")
				result, err := insert.ExecContext(ctx, terms, rel, page.Number, heading, body)
				if err != nil {
					return err
				}
				last, err = result.LastInsertId()
				if first == 0 {
					first = last
				}
				return err
			})
			if err != nil {
				return err
			}
		}
		if first == 0 {
			report.Skipped++
			report.Warnings = append(report.Warnings, rel+": no readable text")
			return nil
		}
		if missing != 0 {
			report.Warnings = append(report.Warnings, fmt.Sprintf("%s: %d pages without text; check OCR language data", rel, missing))
		}
		report.Updated++
		_, err := tx.ExecContext(ctx, "INSERT INTO documents(path,digest,size,mtime,first_id,last_id,partial) VALUES(?,?,?,?,?,?,?)", rel, digest, info.Size(), info.ModTime().UnixNano(), first, last, missing != 0)
		return err
	})
	if err != nil {
		return nil, err
	}
	for rel, old := range previous {
		if err = dropEntry(ctx, tx, rel, old); err != nil {
			return nil, err
		}
		report.Removed++
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*),coalesce(sum(last_id-first_id+1),0) FROM documents").Scan(&report.Documents, &report.Passages); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return report, nil
}

type entry struct {
	digest      string
	first, last int64
	partial     bool
}

func readEntries(ctx context.Context, tx *sql.Tx) (map[string]entry, error) {
	rows, err := tx.QueryContext(ctx, "SELECT path,digest,first_id,last_id,partial FROM documents")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prev := make(map[string]entry)
	for rows.Next() {
		var rel string
		var e entry
		if err = rows.Scan(&rel, &e.digest, &e.first, &e.last, &e.partial); err != nil {
			return nil, err
		}
		prev[rel] = e
	}
	return prev, rows.Err()
}

func dropEntry(ctx context.Context, tx *sql.Tx, rel string, old entry) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM passages WHERE rowid BETWEEN ? AND ?", old.first, old.last); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM documents WHERE path=?", rel)
	return err
}

func readDocument(root *os.Root, rel string, info fs.FileInfo) ([]byte, error) {
	limit := int64(32 << 20)
	switch strings.ToLower(path.Ext(rel)) {
	case ".pdf":
		limit = pdfimport.MaxBytes
	case ".epub", ".docx":
		limit = 100 << 20
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("document exceeds %d MiB", limit>>20)
	}
	file, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if got, e := file.Stat(); e != nil || !got.Mode().IsRegular() || !os.SameFile(info, got) {
		return nil, errors.New("file changed while indexing")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() {
		return nil, errors.New("file changed while indexing")
	}
	return data, nil
}

func extract(ctx context.Context, rel string, data []byte, markup MarkupExtractor) ([]pdfimport.Page, error) {
	ext := strings.ToLower(path.Ext(rel))
	var text string
	var err error
	switch ext {
	case ".pdf":
		return pdfimport.Extract(ctx, data)
	case ".docx", ".rtf":
		text, err = OfficeText(ctx, ext, data)
	case ".html", ".htm", ".xhtml", ".epub":
		if markup == nil {
			return nil, errors.New("markup extractor unavailable")
		}
		text, err = markup(ctx, ext, data)
	default:
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, errors.New("expected UTF-8 text")
		}
		text = strings.TrimPrefix(string(data), "\ufeff")
	}
	if err != nil {
		return nil, err
	}
	if len(text) > 32<<20 {
		return nil, errors.New("extracted text exceeds 32 MiB")
	}
	return []pdfimport.Page{{Text: text}}, nil
}

// Prefer a line or word boundary as we approach the passage size limit.
// Split long unbroken lines only between complete Unicode characters.
func eachPassage(text string, visit func(heading, body string) error) error {
	var heading string
	var fences utils.FenceTracker
	var b strings.Builder
	flush := func() error {
		if b.Len() == 0 {
			return nil
		}
		err := visit(heading, b.String())
		b.Reset()
		return err
	}
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		// Preserve code as searchable text without letting comments become headings.
		if level, title := fences.Heading(raw); level != 0 {
			if err := flush(); err != nil {
				return err
			}
			heading = title
			for i, n := 0, 0; i < len(heading); n++ {
				if n == 160 {
					heading = heading[:i]
					break
				}
				_, size := utf8.DecodeRuneInString(heading[i:])
				i += size
			}
		}
		if b.Len() >= 2000 {
			if err := flush(); err != nil {
				return err
			}
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		for _, r := range line {
			if b.Len() >= 2400 || (b.Len() >= 2200 && (r == ' ' || r == '。' || r == '，')) {
				body, carry := splitPassage(b.String(), r)
				if err := visit(heading, body); err != nil {
					return err
				}
				b.Reset()
				b.WriteString(carry)
			}
			b.WriteRune(r)
		}
	}
	return flush()
}

// splitPassage follows Tokenize at the size limit. Ideographs form
// overlapping pairs. Other letters and digits form complete words, so
// defer the last word unless the entire passage is a single long token.
func splitPassage(body string, next rune) (string, string) {
	last, size := utf8.DecodeLastRuneInString(body)
	if isIdeographic(last) && isIdeographic(next) {
		return body, body[len(body)-size:]
	}
	inWord := func(r rune) bool { return !isIdeographic(r) && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	if inWord(next) {
		i := len(body)
		for i > 0 {
			r, width := utf8.DecodeLastRuneInString(body[:i])
			if !inWord(r) {
				return body[:i], body[i:]
			}
			i -= width
		}
	}
	return body, ""
}
