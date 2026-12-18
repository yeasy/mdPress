package typst

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/yeasy/mdpress/pkg/utils"
)

// ---- Locating images in Markdown source ----

// imageSpan is one image in Markdown source: src[start:end] is the whole
// image ("![alt](dest)", "![alt][ref]", ...), src[start:labelEnd+1] is its
// "![alt]" part.
type imageSpan struct {
	start, labelEnd, end int
	node                 *ast.Image
}

// findImages returns the images of a Markdown document in source order. It
// uses the same parser as the converter, so an image is found exactly when
// the converter will render one: never inside code, always inside tables,
// quotes and lists.
func findImages(src []byte) ([]imageSpan, ast.Node) {
	doc := parseMarkdown(src)
	var spans []imageSpan
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		img, ok := n.(*ast.Image)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		start := img.Pos()
		if start < 0 || start+1 >= len(src) || src[start] != '!' || src[start+1] != '[' {
			return ast.WalkSkipChildren, nil
		}
		labelEnd := matchingBracket(src, start+1)
		if labelEnd < 0 {
			return ast.WalkSkipChildren, nil
		}
		end := -1
		switch {
		case img.Reference == nil:
			end = inlineDestinationEnd(src, labelEnd+1)
		case img.Reference.Type == ast.ReferenceLinkShortcut:
			end = labelEnd + 1
		default: // full "[ref]" or collapsed "[]"
			if close := matchingBracket(src, labelEnd+1); close >= 0 {
				end = close + 1
			}
		}
		if end > 0 {
			spans = append(spans, imageSpan{start: start, labelEnd: labelEnd, end: end, node: img})
		}
		// An image nested in alt text is part of the alt text.
		return ast.WalkSkipChildren, nil
	})
	return spans, doc
}

// matchingBracket returns the index of the "]" closing the "[" at src[i], or
// -1. Backslash escapes and code spans cannot open or close a bracket.
func matchingBracket(src []byte, i int) int {
	if i >= len(src) || src[i] != '[' {
		return -1
	}
	depth := 0
	for j := i; j < len(src); {
		switch src[j] {
		case '\\':
			j += 2
			continue
		case '`':
			run := 0
			for j+run < len(src) && src[j+run] == '`' {
				run++
			}
			if close := closingBacktickRun(src, j+run, run); close >= 0 {
				j = close + run
			} else {
				j += run
			}
			continue
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return j
			}
		}
		j++
	}
	return -1
}

// closingBacktickRun returns the start of the next run of exactly n backticks
// at or after i, or -1.
func closingBacktickRun(src []byte, i, n int) int {
	for j := i; j < len(src); {
		if src[j] != '`' {
			j++
			continue
		}
		run := 0
		for j+run < len(src) && src[j+run] == '`' {
			run++
		}
		if run == n {
			return j
		}
		j += run
	}
	return -1
}

// inlineDestinationEnd returns the index just past the ")" that ends the
// inline link tail "(dest "title")" starting at src[i], or -1. The parser has
// already accepted the tail, so this only needs to find where it ends.
func inlineDestinationEnd(src []byte, i int) int {
	if i >= len(src) || src[i] != '(' {
		return -1
	}
	j := skipLinkSpace(src, i+1)
	if j < len(src) && src[j] == '<' {
		for j++; j < len(src) && src[j] != '>'; j++ {
			if src[j] == '\\' {
				j++
			}
		}
		j++
	} else {
		depth := 0
	dest:
		for ; j < len(src); j++ {
			switch src[j] {
			case '\\':
				j++
			case ' ', '\t', '\n':
				break dest
			case '(':
				depth++
			case ')':
				if depth == 0 {
					break dest
				}
				depth--
			}
		}
	}
	j = skipLinkSpace(src, j)
	if j < len(src) && (src[j] == '"' || src[j] == '\'' || src[j] == '(') {
		closer := src[j]
		if closer == '(' {
			closer = ')'
		}
		for j++; j < len(src) && src[j] != closer; j++ {
			if src[j] == '\\' {
				j++
			}
		}
		j = skipLinkSpace(src, j+1)
	}
	if j < len(src) && src[j] == ')' {
		return j + 1
	}
	return -1
}

func skipLinkSpace(src []byte, j int) int {
	for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n') {
		j++
	}
	return j
}

// htmlImageSpan is one <img> in the raw HTML of a Markdown document:
// src[tagStart:tagEnd] is the tag and src[valStart:valEnd] the value of its
// src attribute, quotes included.
type htmlImageSpan struct {
	tagStart, tagEnd int
	valStart, valEnd int
	dest, alt        string
}

// findHTMLImages returns the <img> tags in the raw HTML (inline and block) of
// a parsed Markdown document, in source order.
func findHTMLImages(src []byte, doc ast.Node) []htmlImageSpan {
	var spans []htmlImageSpan
	scan := func(segs *text.Segments) {
		// Consecutive segments are one stretch of source; a tag may span
		// them. Segments separated by a container's markers ("> ") are
		// scanned apart.
		for i := 0; i < segs.Len(); {
			start, stop := segs.At(i).Start, segs.At(i).Stop
			for i++; i < segs.Len() && segs.At(i).Start == stop; i++ {
				stop = segs.At(i).Stop
			}
			spans = append(spans, htmlImagesIn(string(src[start:stop]), start)...)
		}
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.RawHTML:
			scan(n.Segments)
		case *ast.HTMLBlock:
			segs := n.Lines()
			if n.HasClosure() {
				closure := text.NewSegments()
				for i := 0; i < segs.Len(); i++ {
					closure.Append(segs.At(i))
				}
				closure.Append(n.ClosureLine)
				segs = closure
			}
			scan(segs)
		}
		return ast.WalkContinue, nil
	})
	return spans
}

// htmlImagesIn returns the <img> tags of the HTML s, which starts at offset
// in the document.
func htmlImagesIn(s string, offset int) []htmlImageSpan {
	var spans []htmlImageSpan
	for _, tok := range tokenizeHTML(s) {
		t := tok.tag
		if t == nil || t.name != "img" || t.closing {
			continue
		}
		a, ok := t.attrSpan("src")
		if !ok || a.start < 0 {
			continue
		}
		spans = append(spans, htmlImageSpan{
			tagStart: offset + t.start, tagEnd: offset + t.end,
			valStart: offset + a.start, valEnd: offset + a.end,
			dest: strings.TrimSpace(a.value), alt: t.attr("alt"),
		})
	}
	return spans
}

// RewriteImages rewrites the destination of every image in a Markdown
// document: Markdown images and the src of <img> tags in its raw HTML.
// rewrite receives each destination as the document means it (title, angle
// brackets, backslash escapes and entity references removed) and returns
// the new destination, or ok=false to replace the image with its alt text.
// Images inside code are not images and are left alone, as is every byte of
// the document outside the rewritten images.
func RewriteImages(markdown string, rewrite func(dest string) (newDest string, ok bool)) string {
	src := []byte(markdown)
	spans, doc := findImages(src)
	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	for _, s := range spans {
		dest := linkDestination(s.node.Destination)
		newDest, ok := rewrite(dest)
		switch {
		case ok && newDest == dest:
		case ok:
			edits = append(edits, edit{s.start, s.end, string(src[s.start:s.labelEnd+1]) +
				"(<" + angleDestinationReplacer.Replace(newDest) + ">)"})
		default:
			edits = append(edits, edit{s.start, s.end, escapeMarkdownText(plainText(s.node, src))})
		}
	}
	for _, s := range findHTMLImages(src, doc) {
		newDest, ok := rewrite(s.dest)
		switch {
		case ok && newDest == s.dest:
		case ok:
			edits = append(edits, edit{s.valStart, s.valEnd, `"` + html.EscapeString(newDest) + `"`})
		default:
			edits = append(edits, edit{s.tagStart, s.tagEnd, escapeHTMLText(s.alt)})
		}
	}
	if len(edits) == 0 {
		return markdown
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var b strings.Builder
	b.Grow(len(src))
	last := 0
	for _, e := range edits {
		if e.start < last {
			continue // inside an image already rewritten (HTML in alt text)
		}
		b.Write(src[last:e.start])
		b.WriteString(e.text)
		last = e.end
	}
	b.Write(src[last:])
	return b.String()
}

// escapeHTMLText writes s so that it reads as literal text both in Markdown
// and in HTML: every ASCII punctuation character becomes a numeric
// character reference, which both decode.
func escapeHTMLText(s string) string {
	var b strings.Builder
	s = strings.Join(strings.Fields(s), " ")
	for i := 0; i < len(s); i++ {
		if isASCIIPunct(s[i]) {
			b.WriteString("&#" + strconv.Itoa(int(s[i])) + ";")
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// angleDestinationReplacer escapes a value for a CommonMark "<…>" link
// destination, which may hold spaces but not unescaped angle brackets, and
// in which "\" and "&" would otherwise start an escape or an entity.
var angleDestinationReplacer = strings.NewReplacer(
	`\`, `\\`, `<`, `\<`, `>`, `\>`, `&`, `\&`, "\n", "%0A", "\r", "%0D",
)

// escapeMarkdownText backslash-escapes the ASCII punctuation of s so that
// Markdown reads it as literal text.
func escapeMarkdownText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if isASCIIPunct(s[i]) {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ---- Resolving a chapter's local images against the book root ----

// Errors returned by BookImagePath.
var (
	ErrImageNotFound    = errors.New("image file not found")
	ErrImageOutsideRoot = errors.New("image is outside the book root, which Typst cannot read")
	ErrImageScheme      = errors.New("image URL scheme is not supported")
)

// BookImagePath resolves the destination of an image written in a chapter
// located in chapterDir to the destination the Typst generator needs when it
// compiles with root as the project root: a root-relative, percent-encoded
// path ("/images/my%20chart.png"). Remote and data: URLs are returned
// unchanged; the generator stages those itself.
//
// The destination is read as Markdown means it — a URL — so a query or
// fragment is ignored, percent-escapes are decoded, and '\' is accepted as a
// separator for books written on Windows. A rooted path ("/images/x.png") is
// looked up under the book root first, as Typst and a deployed site both
// resolve it, then as an absolute filesystem path. A file outside root, also
// through a symlink, is rejected: Typst refuses to read it.
func BookImagePath(dest, chapterDir, root string) (string, error) {
	dest = strings.TrimSpace(dest)
	if needsStaging(dest) {
		return dest, nil
	}
	if hasURLScheme(dest) {
		u, err := url.Parse(dest)
		if err != nil || !strings.EqualFold(u.Scheme, "file") {
			return "", fmt.Errorf("%w: %s", ErrImageScheme, dest)
		}
		dest = u.EscapedPath()
		if len(dest) > 2 && dest[0] == '/' && dest[2] == ':' { // file:///C:/x.png
			dest = dest[1:]
		} else if len(u.Host) == 2 && u.Host[1] == ':' { // file://C:/x.png, a common malformed form
			dest = u.Host + dest
		}
	}
	if i := strings.IndexAny(dest, "?#"); i >= 0 {
		// "wide#1.png" may name a file with '#' in its name, which the HTML
		// output finds; only when it does not is the rest a query or
		// fragment.
		if path, err := bookImagePath(dest, chapterDir, root); err == nil {
			return path, nil
		}
		dest = dest[:i]
	}
	return bookImagePath(dest, chapterDir, root)
}

// bookImagePath resolves a local image destination without a query or
// fragment; see BookImagePath.
func bookImagePath(dest, chapterDir, root string) (string, error) {
	p := localImagePath(dest)
	if p == "" {
		return "", ErrImageNotFound
	}

	native := filepath.FromSlash(p)
	var candidates []string
	if strings.HasPrefix(p, "/") {
		candidates = append(candidates, filepath.Join(root, native))
	}
	if filepath.IsAbs(native) {
		candidates = append(candidates, filepath.Clean(native))
	} else if !strings.HasPrefix(p, "/") {
		base := chapterDir
		if base == "" {
			base = root
		}
		candidates = append(candidates, filepath.Join(base, native))
	}

	outside := ""
	for _, c := range candidates {
		info, err := os.Stat(c)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		rel, ok := relativeInside(root, c)
		if !ok {
			outside = c
			continue
		}
		segments := strings.Split(filepath.ToSlash(rel), "/")
		for i, s := range segments {
			segments[i] = url.PathEscape(s)
		}
		return "/" + strings.Join(segments, "/"), nil
	}
	if outside != "" {
		return "", fmt.Errorf("%w: %s", ErrImageOutsideRoot, outside)
	}
	return "", fmt.Errorf("%w: %s", ErrImageNotFound, strings.Join(candidates, " or "))
}

// relativeInside returns path relative to root when path lies inside root,
// both before and after resolving symlinks.
func relativeInside(root, path string) (string, bool) {
	inside := func(root, path string) (string, bool) {
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", false
		}
		return rel, true
	}
	rel, ok := inside(root, path)
	if !ok {
		return "", false
	}
	realRoot, errRoot := filepath.EvalSymlinks(root)
	realPath, errPath := filepath.EvalSymlinks(path)
	if errRoot == nil && errPath == nil {
		if _, ok := inside(realRoot, realPath); !ok {
			return "", false
		}
	}
	return rel, true
}

// ---- Staging images Typst cannot read itself ----

// imageStager makes remote (http/https) and data: images available to Typst,
// which only reads files under its project root. Each image is downloaded —
// through mdpress's shared image downloader, with its SSRF guard, size cap
// and cache — or decoded into a private directory inside the root, and is
// referenced by its root-relative path. An image that cannot be staged falls
// back to its alt text with a warning instead of failing the whole book.
type imageStager struct {
	root string // absolute Typst project root
	dir  string // staging directory inside root; created on first use

	mu     sync.Mutex
	staged map[string]string // destination → root-relative path
}

// typstImageMIMEs maps the image formats Typst can decode to the file
// extension Typst identifies them by.
var typstImageMIMEs = map[string]string{
	"image/png":     ".png",
	"image/jpeg":    ".jpg",
	"image/gif":     ".gif",
	"image/webp":    ".webp",
	"image/svg+xml": ".svg",
}

// stageImages stages every remote and data: image of src. It returns a
// cleanup function that removes the staged files; call it after compiling.
func stageImages(src []byte, root string) (*imageStager, func(), error) {
	return stageBookImages([][]byte{src}, root)
}

// stageBookImages stages every remote and data: image of the documents docs
// (the chapters of a book, each parsed on its own).
func stageBookImages(docs [][]byte, root string) (*imageStager, func(), error) {
	s := &imageStager{root: root, staged: map[string]string{}}
	cleanup := func() {
		if s.dir != "" {
			_ = os.RemoveAll(s.dir)
		}
	}

	seen := map[string]bool{}
	var pending []string
	add := func(dest string) {
		if needsStaging(dest) && !seen[dest] {
			seen[dest] = true
			pending = append(pending, dest)
		}
	}
	for _, src := range docs {
		spans, doc := findImages(src)
		for _, sp := range spans {
			add(linkDestination(sp.node.Destination))
		}
		for _, sp := range findHTMLImages(src, doc) {
			add(sp.dest)
		}
	}
	if len(pending) == 0 {
		return s, cleanup, nil
	}

	dir, err := os.MkdirTemp(root, ".mdpress-typst-images-*")
	if err != nil {
		return nil, cleanup, fmt.Errorf("create image staging directory: %w", err)
	}
	s.dir = dir

	sem := make(chan struct{}, utils.DefaultMaxConcurrentDownloads)
	var wg sync.WaitGroup
	for i, dest := range pending {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, dest string) {
			defer wg.Done()
			defer func() { <-sem }()
			path, err := s.stage(i, dest)
			if err != nil {
				slog.Warn("Typst: image unavailable, using its alt text",
					slog.String("image", redactDataURI(dest)), slog.String("error", err.Error()))
				return
			}
			s.mu.Lock()
			s.staged[dest] = path
			s.mu.Unlock()
		}(i, dest)
	}
	wg.Wait()
	return s, cleanup, nil
}

// needsStaging reports whether Typst cannot read dest itself.
func needsStaging(dest string) bool {
	lower := strings.ToLower(dest)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "data:")
}

// resolve is the converter's image resolver: staged images map to their
// staged copy, other URLs fall back to alt text, local paths are kept.
func (s *imageStager) resolve(dest string) (string, bool) {
	if path, ok := s.staged[dest]; ok {
		return path, true
	}
	return defaultImagePath(dest)
}

// stage stores the image dest as the i-th staged file and returns its
// root-relative path.
func (s *imageStager) stage(i int, dest string) (string, error) {
	var data []byte
	var err error
	if strings.HasPrefix(strings.ToLower(dest), "data:") {
		data, err = decodeDataURI(dest)
	} else {
		data, err = s.download(dest)
	}
	if err != nil {
		return "", err
	}
	ext, err := typstImageExt(data)
	if err != nil {
		return "", err
	}
	file := filepath.Join(s.dir, fmt.Sprintf("img-%d%s", i, ext))
	if err := os.WriteFile(file, data, 0o600); err != nil {
		return "", fmt.Errorf("write staged image: %w", err)
	}
	rel, err := filepath.Rel(s.root, file)
	if err != nil {
		return "", fmt.Errorf("locate staged image: %w", err)
	}
	return "/" + filepath.ToSlash(rel), nil
}

// download fetches a remote image through the shared downloader. When the
// cache is usable the download lands there, so a book built in several
// formats fetches each image once.
func (s *imageStager) download(rawURL string) ([]byte, error) {
	destDir := filepath.Join(s.dir, "download")
	if !utils.CacheDisabled() {
		destDir = filepath.Join(utils.CacheRootDir(), "images")
	}
	path, err := utils.DownloadImage(rawURL, destDir)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck
	data, err := io.ReadAll(io.LimitReader(f, utils.MaxImageSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > utils.MaxImageSize {
		return nil, fmt.Errorf("image exceeds %d bytes", utils.MaxImageSize)
	}
	return data, nil
}

// decodeDataURI decodes a "data:[<mediatype>][;base64],<data>" URI.
func decodeDataURI(uri string) ([]byte, error) {
	meta, payload, ok := strings.Cut(uri[len("data:"):], ",")
	if !ok {
		return nil, errors.New("malformed data: URI")
	}
	// Bound the work before decoding: base64 expands by 4/3.
	if len(payload) > utils.MaxImageSize/3*4+4 {
		return nil, fmt.Errorf("image exceeds %d bytes", utils.MaxImageSize)
	}
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		payload = strings.Join(strings.Fields(payload), "")
		if decoded, err := url.PathUnescape(payload); err == nil {
			payload = decoded
		}
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(payload, "="))
		}
		if err != nil {
			return nil, fmt.Errorf("decode base64 data: URI: %w", err)
		}
		return data, nil
	}
	data, err := url.PathUnescape(payload)
	if err != nil {
		return nil, fmt.Errorf("decode data: URI: %w", err)
	}
	return []byte(data), nil
}

// typstImageExt identifies the image format from its content (a server's
// Content-Type or a URL's extension cannot be trusted, and an HTML error page
// served with status 200 would abort the whole Typst compile) and returns the
// extension Typst recognizes it by.
func typstImageExt(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("image is empty")
	}
	head := data[:min(len(data), 512)]
	mime := http.DetectContentType(head)
	if ext, ok := typstImageMIMEs[mime]; ok {
		return ext, nil
	}
	trimmed := bytes.TrimSpace(data[:min(len(data), 4096)])
	if bytes.HasPrefix(trimmed, []byte("<svg")) ||
		(bytes.HasPrefix(trimmed, []byte("<?xml")) && bytes.Contains(trimmed, []byte("<svg"))) {
		return ".svg", nil
	}
	return "", fmt.Errorf("unsupported image format %s", mime)
}

// redactDataURI shortens a data: URI for logging.
func redactDataURI(dest string) string {
	if strings.HasPrefix(strings.ToLower(dest), "data:") && len(dest) > 48 {
		return dest[:48] + "…"
	}
	return dest
}
