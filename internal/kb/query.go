package kb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// current checks the original file before returning its cached contents. A new
// ignore rule, a symlink, a deletion or an edit takes effect before reindexing.
func current(folder string, allowed func(string) bool, rel string, size, modified int64) bool {
	if !allowed(rel) {
		return false
	}
	name := folder
	for component := range strings.SplitSeq(rel, "/") {
		name = filepath.Join(name, component)
		info, err := os.Lstat(name)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if !info.IsDir() {
			return info.Mode().IsRegular() && info.Size() == size && info.ModTime().UnixNano() == modified && name == filepath.Join(folder, filepath.FromSlash(rel))
		}
	}
	return false
}

// Restoring a file can preserve its size and timestamp. Check its indexed
// bytes before quoting a passage, without loading a whole PDF into memory.
func matchesDigest(root *os.Root, rel string, size int64, digest string) bool {
	file, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	hash := sha256.New()
	if _, err := io.CopyN(hash, file, size); err != nil {
		return false
	}
	// Older indexes stored the raw digest before passage versioning.
	if _, sum, ok := strings.Cut(digest, ":"); ok {
		digest = sum
	}
	return fmt.Sprintf("%x", hash.Sum(nil)) == digest
}

// SearchContext combines the separately ranked full-text index and shared
// artifact results. Their BM25 scores have different corpus statistics.
func SearchContext(ctx context.Context, folder, query string, opts SearchOptions) ([]SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Limit <= 0 {
		opts.Limit = 8
	}
	db, _, err := openIndex(folder, false)
	if err != nil {
		return nil, err
	}
	if db == nil {
		if opts.LocalOnly {
			return nil, fmt.Errorf("%w: run mdpress kb index first", ErrNotFound)
		}
		return searchArtifacts(ctx, folder, query, opts, false)
	}
	defer db.Close()
	hits, err := searchIndex(ctx, db, folder, query, opts.Limit)
	if err != nil {
		return nil, err
	}
	if opts.LocalOnly {
		return hits, nil
	}
	cards, err := searchArtifacts(ctx, folder, query, opts, true)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if len(cards) == 0 {
		return hits, nil
	}
	if len(hits) == 0 {
		return cards, nil
	}
	results := make([]SearchResult, 0, min(opts.Limit, len(hits)+len(cards)))
	for i := 0; i < len(hits) || i < len(cards); i++ {
		if i < len(hits) {
			results = append(results, hits[i])
		}
		if i < len(cards) {
			results = append(results, cards[i])
		}
		if len(results) >= opts.Limit {
			break
		}
	}
	return results[:min(opts.Limit, len(results))], nil
}

func searchIndex(ctx context.Context, db *sql.DB, folder, query string, limit int) ([]SearchResult, error) {
	if len(query) > 8192 {
		return nil, errors.New("query exceeds 8192 bytes")
	}
	terms := uniqueNonStopTerms(Tokenize(query))
	if len(terms) == 0 {
		return []SearchResult{}, nil
	}
	if len(terms) > 128 {
		return nil, errors.New("please use a shorter search phrase (at most 128 terms)")
	}
	allowed, err := SourceFilterFor(folder)
	if err != nil {
		return nil, err
	}
	clauses := make([]string, 0, len(terms))
	for _, term := range terms {
		clauses = append(clauses, `"`+term+`"`)
	}
	rows, err := db.QueryContext(ctx, `SELECT p.path,p.page,p.heading,p.body,p.rank,d.size,d.mtime,p.rowid,d.digest
 FROM passages p JOIN documents d ON d.path=p.path
 WHERE passages MATCH ? ORDER BY p.rank,p.path,p.rowid`, strings.Join(clauses, " OR "))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	// Many passages can match one document. Read each candidate at most once
	// and leave unrelated sources and metadata-only listings untouched.
	verified := make(map[string]bool)
	out := []SearchResult{}
	for rows.Next() {
		var hit SearchResult
		var size, mtime, id int64
		var body, digest string
		if err = rows.Scan(&hit.Artifact, &hit.Page, &hit.Heading, &body, &hit.Score, &size, &mtime, &id, &digest); err != nil {
			return nil, err
		}
		valid, seen := verified[hit.Artifact]
		if !seen {
			valid = current(folder, allowed, hit.Artifact, size, mtime) && matchesDigest(root, hit.Artifact, size, digest)
			verified[hit.Artifact] = valid
		}
		if !valid {
			continue
		}
		hit.Kind = "passage"
		hit.ID = fmt.Sprintf("%s:%d", hit.Artifact, id)
		hit.Score = math.Abs(hit.Score)
		hit.SourcePaths = []string{hit.Artifact}
		hit.Title = path.Base(hit.Artifact)
		hit.Snippet = passageSnippet(body, terms)
		out = append(out, hit)
		if len(out) == limit {
			break
		}
	}
	return out, rows.Err()
}

func passageSnippet(body string, terms []string) string {
	const width = 480
	runes := []rune(body)
	if len(runes) <= width {
		return body
	}
	lower := strings.ToLower(body)
	start := len(runes)
	for _, term := range terms {
		if i := strings.Index(lower, term); i >= 0 {
			start = min(start, len([]rune(lower[:i])))
		}
	}
	if start == len(runes) {
		start = 0
	}
	start = min(max(0, start-100), len(runes)-width)
	return string(runes[start : start+width])
}

func localSources(ctx context.Context, folder string) ([]SourceCard, string, int, error) {
	db, name, err := openIndex(folder, false)
	if err != nil || db == nil {
		return nil, "", 0, err
	}
	defer db.Close()
	allowed, err := SourceFilterFor(folder)
	if err != nil {
		return nil, "", 0, err
	}
	rows, err := db.QueryContext(ctx, "SELECT path,size,mtime,partial,last_id-first_id+1 FROM documents ORDER BY path")
	if err != nil {
		return nil, "", 0, err
	}
	defer rows.Close()
	var sources []SourceCard
	count := 0
	for rows.Next() {
		var rel string
		var size, mtime int64
		var partial bool
		var passages int
		if err = rows.Scan(&rel, &size, &mtime, &partial, &passages); err != nil {
			return nil, "", 0, err
		}
		if !current(folder, allowed, rel, size, mtime) {
			continue
		}
		state := "ok"
		if partial {
			state = "partial"
		}
		kind := strings.ToLower(strings.TrimPrefix(path.Ext(rel), "."))
		sources = append(sources, SourceCard{ID: rel, Artifact: rel, Paths: []string{rel}, Title: path.Base(rel), Type: kind, Kind: kind,
			Date: time.Unix(0, mtime).UTC().Format(time.DateOnly), Extraction: state})
		count += passages
	}
	return sources, name, count, rows.Err()
}

// Location identifies the original page or section for a passage.
func (r SearchResult) Location() string {
	if r.Page > 0 {
		return fmt.Sprintf("%s#page=%d", r.Artifact, r.Page)
	}
	if r.Heading != "" {
		return r.Artifact + " › " + r.Heading
	}
	return r.Artifact
}
