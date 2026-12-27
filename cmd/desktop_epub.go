package cmd

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	maxEPUBArchive   = 256 << 20
	maxEPUBContents  = 512 << 20
	maxEPUBFile      = 32 << 20
	maxEPUBMetadata  = 4 << 20
	maxEPUBDirectory = 16 << 20
	maxEPUBEntries   = 8192
)

var desktopEPUBCmd = &cobra.Command{
	Use:    "desktop-epub <book.epub> <empty-directory>",
	Hidden: true,
	Args:   cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		book, err := openDesktopEPUB(cmd.Context(), args[0], args[1])
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(book)
	},
}

type desktopEPUB struct {
	Identity  string               `json:"identity"`
	Title     string               `json:"title"`
	Author    string               `json:"author"`
	Direction string               `json:"direction"`
	Chapters  []epubReadingChapter `json:"chapters"`
	Contents  []epubTOCEntry       `json:"contents"`
	Resources map[string]string    `json:"resources"`
	// Language and Cover are used by mdpress import.
	Language string `json:"-"`
	Cover    string `json:"-"`
}

type epubReadingChapter struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Linear      bool   `json:"linear"`
	FixedLayout bool   `json:"fixedLayout,omitempty"`
}

type epubTOCEntry struct {
	Title    string `json:"title"`
	Path     string `json:"path,omitempty"`
	Fragment string `json:"fragment,omitempty"`
	Depth    int    `json:"depth"`
}

// ZIP paths are literal names. OPF, NCX and navigation hyperlinks are URLs
// and are resolved separately before looking up any archive members.
func validEPUBPath(name string) bool {
	if len(name) > 512 || !utf8.ValidString(name) || !fs.ValidPath(name) || name == "." ||
		strings.Count(name, "/") > 31 || strings.ContainsAny(name, "\\:") {
		return false
	}
	return strings.IndexFunc(name, unicode.IsControl) < 0
}

func resolveEPUBReference(base string, reference string) (string, string) {
	ref, err := url.Parse(strings.TrimSpace(reference))
	if err != nil || ref.IsAbs() || ref.Host != "" || ref.User != nil || ref.ForceQuery ||
		strings.Contains(strings.ToLower(ref.EscapedPath()), "%2f") || strings.HasPrefix(reference, "//") {
		return "", ""
	}
	name := base
	if strings.HasPrefix(ref.Path, "/") {
		name = path.Clean(strings.TrimPrefix(ref.Path, "/"))
	} else if ref.Path != "" {
		name = path.Join(path.Dir(base), ref.Path)
	}
	if !validEPUBPath(name) || len(ref.Fragment) > 1024 || strings.IndexFunc(ref.Fragment, unicode.IsControl) >= 0 {
		return "", ""
	}
	return name, ref.Fragment
}

// Limit the central directory scan before archive/zip allocates an entry for
// each header. The same ReaderAt is used without this limit for resource data.
type epubZIPReader struct {
	io.ReaderAt
	budget int
}

func (reader *epubZIPReader) ReadAt(buffer []byte, offset int64) (int, error) {
	if reader.budget < 0 {
		return reader.ReaderAt.ReadAt(buffer, offset)
	}
	if len(buffer) > reader.budget {
		return 0, errors.New("EPUB directory exceeds the size limit")
	}
	read, err := reader.ReaderAt.ReadAt(buffer, offset)
	reader.budget -= read
	return read, err
}

func openDesktopEPUB(ctx context.Context, source, destination string) (*desktopEPUB, error) {
	input, info, members, err := openEPUBArchive(source)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	book, err := describeDesktopEPUB(members)
	if err != nil {
		return nil, err
	}

	out, err := os.OpenRoot(destination)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	folder, err := out.Open(".")
	if err != nil {
		return nil, err
	}
	_, readErr := folder.Readdirnames(1)
	_ = folder.Close()
	if readErr != io.EOF {
		return nil, errors.New("EPUB destination must be an empty directory")
	}
	for name := range book.Resources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := extractEPUBMember(out, name, members[name]); err != nil {
			return nil, err
		}
	}

	digest := sha256.New()
	if _, err := io.Copy(digest, io.NewSectionReader(input, 0, info.Size())); err != nil {
		return nil, err
	}
	if after, err := input.Stat(); err != nil || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return nil, errors.New("EPUB changed while opening")
	}
	book.Identity = hex.EncodeToString(digest.Sum(nil))
	return book, nil
}

// openEPUBArchive opens an EPUB and validates its container. The caller
// closes the returned file.
func openEPUBArchive(source string) (*os.File, os.FileInfo, map[string]*zip.File, error) {
	input, err := os.Open(source)
	if err != nil {
		return nil, nil, nil, err
	}
	fail := func(err error) (*os.File, os.FileInfo, map[string]*zip.File, error) {
		_ = input.Close()
		return nil, nil, nil, err
	}
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fail(errors.New("EPUB is not a regular file"))
	}
	members, err := readEPUBArchive(input, info.Size())
	if err != nil {
		return fail(err)
	}
	return input, info, members, nil
}

// readEPUBArchive applies the same container and resource checks to a file
// on disk and to an in-memory snapshot being indexed.
func readEPUBArchive(input io.ReaderAt, size int64) (map[string]*zip.File, error) {
	if size > maxEPUBArchive {
		return nil, errors.New("EPUB exceeds the archive size limit")
	}
	reader := &epubZIPReader{ReaderAt: input, budget: maxEPUBDirectory}
	zipped, err := zip.NewReader(reader, size)
	reader.budget = -1
	if errors.Is(err, zip.ErrInsecurePath) {
		return nil, errors.New("unsafe EPUB archive entry")
	}
	if err != nil {
		return nil, fmt.Errorf("invalid EPUB ZIP container: %w", err)
	}
	members, err := epubMembers(zipped.File)
	if err != nil {
		return nil, err
	}
	if members["META-INF/encryption.xml"] != nil {
		return nil, errors.New("EPUB encryption is not supported")
	}
	mimetype, err := readEPUBMember(members["mimetype"], 100)
	if err != nil || string(bytes.TrimSpace(mimetype)) != "application/epub+zip" {
		return nil, errors.New("invalid EPUB container media type")
	}
	return members, nil
}

func epubMembers(files []*zip.File) (map[string]*zip.File, error) {
	if len(files) > maxEPUBEntries {
		return nil, errors.New("EPUB contains too many files")
	}
	members := make(map[string]*zip.File, len(files))
	directories := make(map[string]bool)
	names := make(map[string]string)
	fold := cases.Fold()
	var total uint64
	for _, file := range files {
		name := file.Name
		directory := strings.HasSuffix(name, "/")
		if directory {
			name = strings.TrimSuffix(name, "/")
		}
		if !validEPUBPath(name) || (directory && !file.Mode().IsDir()) || (!directory && !file.Mode().IsRegular()) {
			return nil, errors.New("unsafe EPUB archive entry")
		}
		if file.Flags&1 != 0 {
			return nil, errors.New("EPUB encryption is not supported")
		}
		if file.Method != zip.Store && file.Method != zip.Deflate {
			return nil, errors.New("unsupported EPUB archive compression")
		}
		if file.UncompressedSize64 > maxEPUBFile || (directory && file.UncompressedSize64 != 0) {
			return nil, errors.New("EPUB entry exceeds the size limit")
		}
		total += file.UncompressedSize64
		if total > maxEPUBContents {
			return nil, errors.New("EPUB exceeds the expanded size limit")
		}

		for part := name; part != "."; part = path.Dir(part) {
			key := norm.NFD.String(fold.String(part))
			if previous, exists := names[key]; exists && previous != part {
				return nil, errors.New("EPUB has conflicting archive paths")
			}
			names[key] = part
			if part != name || directory {
				if members[part] != nil {
					return nil, errors.New("EPUB archive path is both a file and directory")
				}
				directories[part] = true
			}
		}
		if directory {
			continue
		}
		if members[name] != nil || directories[name] {
			return nil, errors.New("EPUB has duplicate archive paths")
		}
		members[name] = file
	}
	return members, nil
}

func boundedEPUBSize(file *zip.File, limit int64) (int64, error) {
	if file == nil {
		return 0, errors.New("missing EPUB resource")
	}
	size := file.UncompressedSize64
	if size > maxEPUBFile || int64(size) > limit {
		return 0, errors.New("oversized EPUB resource")
	}
	return int64(size), nil
}

func readEPUBMember(file *zip.File, limit int64) ([]byte, error) {
	size, err := boundedEPUBSize(file, limit)
	if err != nil {
		return nil, err
	}
	input, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer input.Close()
	result, err := io.ReadAll(io.LimitReader(input, size+1))
	if err == nil && int64(len(result)) != size {
		err = zip.ErrFormat
	}
	return result, err
}

func extractEPUBMember(root *os.Root, name string, file *zip.File) error {
	size, err := boundedEPUBSize(file, maxEPUBFile)
	if err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
		return err
	}
	input, err := file.Open()
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	written, readErr := io.Copy(output, io.LimitReader(input, size+1))
	closeErr := output.Close()
	if readErr != nil {
		return readErr
	}
	if written != size {
		return zip.ErrFormat
	}
	return closeErr
}

type epubManifestItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MIME       string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
	Fallback   string `xml:"fallback,attr"`
}

type epubPackage struct {
	XMLName  xml.Name `xml:"package"`
	Metadata struct {
		Titles    []string `xml:"title"`
		Creators  []string `xml:"creator"`
		Languages []string `xml:"language"`
		Meta      []struct {
			Property string `xml:"property,attr"`
			Value    string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Items []epubManifestItem `xml:"manifest>item"`
	Spine struct {
		Direction string `xml:"page-progression-direction,attr"`
		TOC       string `xml:"toc,attr"`
		Refs      []struct {
			ID         string `xml:"idref,attr"`
			Linear     string `xml:"linear,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func decodeEPUBXML(file *zip.File, value any) error {
	data, err := readEPUBMember(file, maxEPUBMetadata)
	if err != nil {
		return err
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.CharsetReader = charset.NewReaderLabel
	return decoder.Decode(value)
}

func describeDesktopEPUB(members map[string]*zip.File) (*desktopEPUB, error) {
	var container struct {
		XMLName xml.Name `xml:"container"`
		Roots   []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := decodeEPUBXML(members["META-INF/container.xml"], &container); err != nil || len(container.Roots) == 0 {
		return nil, errors.New("EPUB container has no readable package")
	}
	packagePath, _ := resolveEPUBReference("", container.Roots[0].Path)
	var opf epubPackage
	if err := decodeEPUBXML(members[packagePath], &opf); err != nil {
		return nil, errors.New("EPUB package metadata could not be read")
	}
	if len(opf.Items) > maxEPUBEntries || len(opf.Spine.Refs) > maxEPUBEntries {
		return nil, errors.New("EPUB package contains too many resources")
	}
	book := &desktopEPUB{
		Title:     metadataText(firstEPUBTitle(opf.Metadata.Titles)),
		Author:    metadataText(strings.Join(opf.Metadata.Creators, ", ")),
		Direction: opf.Spine.Direction, Contents: []epubTOCEntry{}, Resources: map[string]string{},
	}
	if len(opf.Metadata.Languages) > 0 {
		book.Language = metadataText(opf.Metadata.Languages[0])
	}
	items := make(map[string]epubManifestItem)
	var nav, ncx string
	for _, item := range opf.Items {
		if strings.TrimSpace(item.Href) == "" {
			continue
		}
		ref, _ := resolveEPUBReference(packagePath, item.Href)
		item.Href = ref
		if ref == "" || members[ref] == nil {
			continue
		}
		if item.ID != "" {
			if _, exists := items[item.ID]; exists {
				return nil, errors.New("EPUB package contains a duplicate resource ID")
			}
			items[item.ID] = item
		}
		if nav == "" && containsEPUBToken(item.Properties, "nav") {
			nav = ref
		}
		if item.MIME == "application/x-dtbncx+xml" && (ncx == "" || item.ID == opf.Spine.TOC) {
			ncx = ref
		}
		if book.Cover == "" && containsEPUBToken(item.Properties, "cover-image") && strings.HasPrefix(item.MIME, "image/") {
			book.Cover = ref
		}
		if allowedEPUBResource(item.MIME) {
			if mime, exists := book.Resources[ref]; exists && mime != item.MIME {
				return nil, errors.New("EPUB package assigns conflicting media types to a resource")
			}
			book.Resources[ref] = item.MIME
		}
	}

	// EPUB 3 can mix fixed pages and reflowable chapters in one spine.
	fixed := false
	for _, meta := range opf.Metadata.Meta {
		if meta.Property == "rendition:layout" {
			fixed = strings.TrimSpace(meta.Value) == "pre-paginated"
		}
	}
	chapterPaths := make(map[string]bool)
	for _, ref := range opf.Spine.Refs {
		item := items[ref.ID]
		visited := map[string]bool{}
		for item.Fallback != "" && !isEPUBChapter(item.MIME) && !visited[item.Fallback] {
			visited[item.Fallback] = true
			item = items[item.Fallback]
		}
		if isEPUBChapter(item.MIME) && !chapterPaths[item.Href] {
			chapterPaths[item.Href] = true
			book.Chapters = append(book.Chapters, epubReadingChapter{
				Path: item.Href, Linear: ref.Linear != "no",
				FixedLayout: containsEPUBToken(ref.Properties, "rendition:layout-pre-paginated") ||
					(fixed && !containsEPUBToken(ref.Properties, "rendition:layout-reflowable")),
			})
		}
	}
	if len(book.Chapters) == 0 {
		return nil, errors.New("EPUB has no readable chapters")
	}
	if nav != "" {
		book.Contents = readEPUBNav(members[nav], nav, chapterPaths)
	}
	if !hasLinkedEPUBContents(book.Contents) && ncx != "" {
		book.Contents = readEPUBNCX(members[ncx], ncx, chapterPaths)
	}
	titles := make(map[string]string)
	fullTitles := make(map[string]bool)
	for _, row := range book.Contents {
		if row.Path != "" && (titles[row.Path] == "" || (row.Fragment == "" && !fullTitles[row.Path])) {
			titles[row.Path] = row.Title
			fullTitles[row.Path] = row.Fragment == ""
		}
	}
	for index := range book.Chapters {
		chapter := &book.Chapters[index]
		chapter.Title = titles[chapter.Path]
		if chapter.Title == "" {
			chapter.Title = epubChapterTitle(members[chapter.Path])
		}
	}
	if !hasLinkedEPUBContents(book.Contents) {
		book.Contents = []epubTOCEntry{}
		hasLinearChapter := false
		for _, chapter := range book.Chapters {
			hasLinearChapter = hasLinearChapter || chapter.Linear
		}
		for _, chapter := range book.Chapters {
			if chapter.Linear || !hasLinearChapter {
				book.Contents = append(book.Contents, epubTOCEntry{Title: chapter.Title, Path: chapter.Path})
			}
		}
	}
	return book, nil
}

func hasLinkedEPUBContents(rows []epubTOCEntry) bool {
	for _, row := range rows {
		if row.Path != "" {
			return true
		}
	}
	return false
}

func firstEPUBTitle(titles []string) string {
	for _, title := range titles {
		if strings.TrimSpace(title) != "" {
			return title
		}
	}
	return ""
}

func metadataText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > 300 {
		return string(runes[:300]) + "…"
	}
	return text
}

func containsEPUBToken(tokens, token string) bool {
	for _, value := range strings.Fields(tokens) {
		if value == token {
			return true
		}
	}
	return false
}

func isEPUBChapter(mime string) bool {
	return mime == "application/xhtml+xml" || mime == "text/html" || mime == "image/svg+xml"
}

func allowedEPUBResource(mime string) bool {
	if isEPUBChapter(mime) {
		return true
	}
	switch mime {
	case "text/css", "image/jpeg", "image/png", "image/gif", "image/webp", "image/avif",
		"font/otf", "font/ttf", "font/woff", "font/woff2", "application/font-woff",
		"application/font-sfnt", "application/vnd.ms-opentype", "application/x-font-ttf",
		"audio/mpeg", "audio/mp4", "audio/ogg", "video/mp4", "video/webm":
		return true
	default:
		return false
	}
}

func epubChapterTitle(file *zip.File) string {
	source, err := readEPUBMember(file, maxEPUBMetadata)
	if err != nil {
		return ""
	}
	tokenizer := html.NewTokenizer(bytes.NewReader(source))
	for {
		switch tokenizer.Next() {
		case html.ErrorToken:
			return ""
		case html.StartTagToken:
			name, _ := tokenizer.TagName()
			if string(name) == "title" && tokenizer.Next() == html.TextToken {
				return metadataText(string(tokenizer.Text()))
			}
		}
	}
}

func readEPUBNav(file *zip.File, base string, chapters map[string]bool) []epubTOCEntry {
	source, err := readEPUBMember(file, maxEPUBMetadata)
	if err != nil {
		return nil
	}
	doc, err := html.Parse(bytes.NewReader(source))
	if err != nil {
		return nil
	}
	var nav *html.Node
	var nodes []*html.Node
	nodes = append(nodes, doc)
	for len(nodes) > 0 && nav == nil {
		node := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		if node.Data == "nav" && (containsEPUBToken(epubAttribute(node, "epub:type"), "toc") ||
			epubAttribute(node, "role") == "doc-toc") {
			nav = node
		}
		for child := node.LastChild; child != nil; child = child.PrevSibling {
			nodes = append(nodes, child)
		}
	}
	if nav == nil {
		return nil
	}

	var rows []epubTOCEntry
	var visit func(*html.Node, int)
	visit = func(node *html.Node, depth int) {
		if depth > 32 || len(rows) >= maxEPUBEntries {
			return
		}
		for child := node.FirstChild; child != nil && len(rows) < maxEPUBEntries; child = child.NextSibling {
			switch child.Data {
			case "ol", "ul":
				visit(child, depth)
			case "li":
				for label := child.FirstChild; label != nil; label = label.NextSibling {
					if label.Data != "a" && label.Data != "span" {
						continue
					}
					title := epubNodeText(label)
					var name, fragment string
					if label.Data == "a" {
						name, fragment = resolveEPUBReference(base, epubAttribute(label, "href"))
					}
					if title != "" && (chapters[name] || label.Data == "span") {
						rows = append(rows, epubTOCEntry{Title: title, Path: name, Fragment: fragment, Depth: depth})
					}
					break
				}
				visit(child, depth+1)
			}
		}
	}
	visit(nav, 0)
	return rows
}

func epubAttribute(node *html.Node, key string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == key {
			return attribute.Val
		}
	}
	return ""
}

func epubNodeText(node *html.Node) string {
	var text strings.Builder
	var nodes = []*html.Node{node}
	for len(nodes) > 0 && text.Len() < 2048 {
		child := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
		}
		for grandchild := child.LastChild; grandchild != nil; grandchild = grandchild.PrevSibling {
			nodes = append(nodes, grandchild)
		}
	}
	return metadataText(text.String())
}

type epubNCXPoint struct {
	Title   string `xml:"navLabel>text"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []epubNCXPoint `xml:"navPoint"`
}

func readEPUBNCX(file *zip.File, base string, chapters map[string]bool) []epubTOCEntry {
	var ncx struct {
		Points []epubNCXPoint `xml:"navMap>navPoint"`
	}
	if err := decodeEPUBXML(file, &ncx); err != nil {
		return nil
	}
	var rows []epubTOCEntry
	var flatten func([]epubNCXPoint, int)
	flatten = func(points []epubNCXPoint, depth int) {
		if depth > 32 {
			return
		}
		for _, point := range points {
			if len(rows) >= maxEPUBEntries {
				return
			}
			name, fragment := resolveEPUBReference(base, point.Content.Src)
			if chapters[name] {
				rows = append(rows, epubTOCEntry{Title: metadataText(point.Title), Path: name, Fragment: fragment, Depth: depth})
			}
			flatten(point.Children, depth+1)
		}
	}
	flatten(ncx.Points, 0)
	return rows
}
