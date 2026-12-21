// import.go implements `mdpress import`, which turns web pages and local
// HTML, PDF, and EPUB files into a Markdown book.
package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
	"gopkg.in/yaml.v3"

	"github.com/yeasy/mdpress/internal/htmlmd"
	"github.com/yeasy/mdpress/pkg/utils"
)

const (
	maxImportPage        = 16 << 20
	maxImportImage       = 20 << 20
	maxImportImagesTotal = 256 << 20
	maxImportImages      = 400
	maxImportPages       = 200
	maxImportSources     = 2000
	importImageWorkers   = 4
)

var importFlags struct {
	output      string
	title       string
	author      string
	noImages    bool
	desktopSafe bool
	json        bool
}

var importCmd = &cobra.Command{
	Use:   "import <source>...",
	Short: "Convert web pages, HTML files, PDFs, or EPUBs into a Markdown book",
	Long: `Convert web pages and local HTML, PDF, or EPUB files into a Markdown book.

Each web page or HTML file becomes a chapter, in the order given. Only the
main text of a web page is kept: navigation, comments, and sharing links are
left out. Images are saved in the book's images folder.

An EPUB becomes a book with one Markdown file per chapter, following the
EPUB's table of contents.

A local PDF becomes one Markdown file per readable page, keeping the
original page numbers. For scanned pages, install Tesseract for local OCR.
Check the resulting text against the original, especially tables and
formulas. Embedded PDF images are not copied.

When you combine sources, each EPUB or PDF gets its own chapter folder.

The result is a folder with book.yaml, SUMMARY.md, and the chapters. Build
it like any other book, for example as a PDF or EPUB:

  mdpress build <folder> --format pdf,epub

Imported books do not render raw HTML (markdown.allow_html is false), so
markup copied from a page cannot run in the reader's browser.

Examples:
  mdpress import https://example.com/article
  mdpress import https://example.com/part-1 https://example.com/part-2 -o series
  mdpress import saved-page.html -o notes
  mdpress import novel.epub -o novel
  mdpress import report.pdf -o report
  mdpress import guide.epub report.pdf notes.html https://example.com/faq -o reading`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		result, err := runImport(cmd.Context(), args, importOptions{
			output: importFlags.output, title: importFlags.title, author: importFlags.author,
			images: !importFlags.noImages, desktopSafe: importFlags.desktopSafe,
		})
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if importFlags.json {
			return json.NewEncoder(out).Encode(result)
		}
		noun := "chapters"
		if result.Chapters == 1 {
			noun = "chapter"
		}
		fmt.Fprintf(out, "Imported %d %s into %s\n", result.Chapters, noun, result.Output)
		for _, warning := range result.Warnings {
			fmt.Fprintf(out, "  ! %s\n", warning)
		}
		fmt.Fprintf(out, "\nPreview it with `%s`, or export it with `%s`.\n",
			bookCommand("serve", result.Output), bookCommand("build --format pdf,epub", result.Output))
		return nil
	},
}

func init() {
	importCmd.Flags().StringVarP(&importFlags.output, "output", "o", "", "folder to create for the book (default: named after the title)")
	importCmd.Flags().StringVar(&importFlags.title, "title", "", "book title (default for one source: page title, EPUB title, or PDF filename)")
	importCmd.Flags().StringVar(&importFlags.author, "author", "", "book author (default: the page or EPUB author)")
	importCmd.Flags().BoolVar(&importFlags.noImages, "no-images", false, "link to images on the web instead of saving them")
	importCmd.Flags().BoolVar(&importFlags.desktopSafe, "desktop-safe", false, "Restrict desktop HTML images to the selected folder")
	_ = importCmd.Flags().MarkHidden("desktop-safe")
	importCmd.Flags().BoolVar(&importFlags.json, "json", false, "print the result as JSON")
}

type importOptions struct {
	output      string
	title       string
	author      string
	images      bool
	desktopSafe bool
	client      *http.Client
	now         time.Time
}

type importResult struct {
	Output   string   `json:"output"`
	Title    string   `json:"title"`
	Chapters int      `json:"chapters"`
	Images   int      `json:"images"`
	Warnings []string `json:"warnings"`
}

type importedChapter struct {
	title    string
	part     string
	depth    int
	file     string
	markdown string
}

type importedBook struct {
	title, author, language, description string
	cover                                string
	chapters                             []importedChapter
}

func runImport(ctx context.Context, sources []string, options importOptions) (*importResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(sources) > maxImportSources {
		return nil, fmt.Errorf("import at most %d sources at a time", maxImportSources)
	}
	if options.now.IsZero() {
		options.now = time.Now()
	}
	if options.client == nil {
		options.client = &http.Client{Timeout: 45 * time.Second, Transport: newImportTransport(sources)}
	}
	web := 0
	for _, source := range sources {
		switch kind := importSourceKind(source); kind {
		case "web":
			if web++; web > maxImportPages {
				return nil, fmt.Errorf("import at most %d web pages at a time", maxImportPages)
			}
		case "":
			return nil, fmt.Errorf("%s is not a web address, HTML file, PDF, or EPUB", source)
		}
	}

	staging, final, err := prepareImportOutput(options.output)
	if err != nil {
		return nil, err
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_ = os.RemoveAll(staging)
		}
	}()
	assets := newImportAssets(ctx, staging, options)

	book, err := importCollection(ctx, sources, assets, options)
	if err != nil {
		return nil, err
	}
	if options.title != "" {
		book.title = options.title
	}
	if options.author != "" {
		book.author = options.author
	}
	if strings.TrimSpace(book.title) == "" {
		book.title = "Imported Book"
	}
	images, err := assets.finish(book)
	if err != nil {
		return nil, err
	}
	if err := writeImportedBook(staging, book, options.now); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if final == "" {
		final, err = availableImportFolder(filepath.Dir(staging), book.title)
		if err != nil {
			return nil, err
		}
	}
	if err := placeImportedBook(staging, final); err != nil {
		return nil, fmt.Errorf("could not create %s: %w", final, err)
	}
	succeeded = true
	return &importResult{Output: final, Title: book.title, Chapters: len(book.chapters), Images: images,
		Warnings: append([]string{}, assets.warnings...)}, nil
}

// importTransport reaches the hosts the user named on the command line as
// they are, so a page on their own network still imports, and sends every
// other request a page leads to (a redirect, an image) through the
// SSRF-safe transport, so a page cannot steer import into the user's
// network or a cloud metadata service. Each redirect hop is a request of its
// own, so a named page that redirects elsewhere is checked too.
type importTransport struct {
	named  map[string]bool
	direct http.RoundTripper
	safe   http.RoundTripper
}

func newImportTransport(sources []string) importTransport {
	named := map[string]bool{}
	for _, source := range sources {
		if importSourceKind(source) != "web" {
			continue
		}
		if parsed, err := url.Parse(source); err == nil {
			named[strings.ToLower(parsed.Hostname())] = true
		}
	}
	return importTransport{named: named, direct: http.DefaultTransport, safe: utils.SSRFSafeTransport()}
}

func (t importTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if t.named[strings.ToLower(request.URL.Hostname())] {
		return t.direct.RoundTrip(request)
	}
	return t.safe.RoundTrip(request)
}

func importSourceKind(source string) string {
	if parsed, err := url.Parse(source); err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" {
		return "web"
	}
	switch strings.ToLower(filepath.Ext(source)) {
	case ".html", ".htm", ".xhtml":
		return "html"
	case ".epub":
		return "epub"
	case ".pdf":
		return "pdf"
	}
	return ""
}

// placeImportedBook moves the finished book from its staging folder to final.
// An empty folder already there is kept and filled, as it may be the current
// folder, which cannot be replaced on Windows and should not be elsewhere.
func placeImportedBook(staging, final string) error {
	entries, err := os.ReadDir(final)
	if errors.Is(err, fs.ErrNotExist) {
		return os.Rename(staging, final)
	}
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return errors.New("the folder is no longer empty")
	}
	staged, err := os.ReadDir(staging)
	if err != nil {
		return err
	}
	for _, entry := range staged {
		if err := os.Rename(filepath.Join(staging, entry.Name()), filepath.Join(final, entry.Name())); err != nil {
			return err
		}
	}
	return os.Remove(staging)
}

// prepareImportOutput creates a hidden staging folder beside the
// destination, so a failed import leaves nothing behind.
func prepareImportOutput(output string) (staging, final string, err error) {
	parent := "."
	if output != "" {
		final, err = filepath.Abs(output)
		if err != nil {
			return "", "", err
		}
		if entries, readErr := os.ReadDir(final); readErr == nil {
			// An empty folder stays as it is until the book moves into it.
			if len(entries) > 0 {
				return "", "", fmt.Errorf("%s already exists and is not empty. Choose a new folder", output)
			}
		} else if _, statErr := os.Lstat(final); statErr == nil {
			return "", "", fmt.Errorf("%s already exists. Choose a new folder", output)
		}
		parent = filepath.Dir(final)
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", "", err
	}
	staging, err = os.MkdirTemp(parent, ".mdpress-import-")
	if err != nil {
		return "", "", err
	}
	if err := os.Chmod(staging, 0o755); err != nil { //nolint:gosec // G302: the book is an ordinary folder, not the private temp folder MkdirTemp makes
		_ = os.RemoveAll(staging)
		return "", "", err
	}
	return staging, final, nil
}

func availableImportFolder(parent, title string) (string, error) {
	name := slugify(title, 60)
	if !filepath.IsLocal(name) {
		name = "imported-book"
	}
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(parent, name)
		if i > 1 {
			candidate = filepath.Join(parent, name+"-"+strconv.Itoa(i))
		}
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		}
	}
	return "", errors.New("could not choose a folder name. Use --output")
}

// slugify keeps letters and digits of any script, so Chinese or Japanese
// titles keep readable folder and file names.
func slugify(text string, limit int) string {
	var b strings.Builder
	dash := false
	count := 0
	for _, r := range strings.ToLower(text) {
		if count >= limit {
			break
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
				count++
			}
			b.WriteRune(r)
			count++
			dash = false
		} else {
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// importedPage is a parsed web page or HTML file awaiting conversion.
type importedPage struct {
	source string
	// address is where the page came from, and base is what its links are
	// relative to, which a <base href> can change.
	address  *url.URL
	base     *url.URL
	local    string
	meta     htmlmd.Metadata
	content  *html.Node
	chapter  string
	targeted map[string]bool
	headings map[string]bool
}

// resolve is where a link on the page points. A link to "#section" means
// this page, even when a <base href> points elsewhere, as it does on many
// sites built as single-page apps.
func (p *importedPage) resolve(href string) (*url.URL, error) {
	if strings.HasPrefix(href, "#") {
		return p.address.Parse(href)
	}
	return p.base.Parse(href)
}

// importCollection imports several sources into one book, in the order
// given. Web pages become chapters. Each EPUB or PDF has a separate folder,
// so its chapters keep their names and the links between them.
func importCollection(ctx context.Context, sources []string, assets *importAssets, options importOptions) (*importedBook, error) {
	var pageSources []string
	for _, source := range sources {
		if kind := importSourceKind(source); kind == "web" || kind == "html" {
			pageSources = append(pageSources, source)
		}
	}
	pages := &importedBook{}
	if len(pageSources) > 0 {
		var err error
		if pages, err = importPages(ctx, pageSources, assets, options); err != nil {
			return nil, err
		}
		if len(pageSources) == len(sources) {
			return pages, nil
		}
	}
	book := &importedBook{language: pages.language}
	folders := map[string]bool{"images": true}
	next := 0
	for _, source := range sources {
		var document *importedBook
		var err error
		switch importSourceKind(source) {
		case "epub":
			document, err = importEPUB(ctx, source, assets, len(sources) == 1)
		case "pdf":
			document, err = importPDF(ctx, source, assets)
		default:
			book.chapters = append(book.chapters, pages.chapters[next])
			next++
			continue
		}
		if err != nil || len(sources) == 1 {
			return document, err
		}
		title := strings.TrimSpace(document.title)
		if title == "" {
			title = strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
		}
		folder := slugify(title, 48)
		if !filepath.IsLocal(folder) {
			folder = "book"
		}
		for base, n := folder, 2; folders[folder]; n++ {
			folder = base + "-" + strconv.Itoa(n)
		}
		folders[folder] = true
		for _, chapter := range document.chapters {
			chapter.file = folder + "/" + chapter.file
			if chapter.part != "" {
				chapter.part = title + " · " + chapter.part
			} else {
				chapter.part = title
			}
			book.chapters = append(book.chapters, chapter)
		}
		if book.language == "" {
			book.language = document.language
		}
	}
	return book, nil
}

func importPages(ctx context.Context, sources []string, assets *importAssets, options importOptions) (*importedBook, error) {
	pages := make([]*importedPage, 0, len(sources))
	byAddress := map[string]*importedPage{}
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, err := loadImportPage(ctx, source, options.client)
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
		byAddress[pageKey(page.address)] = page
	}
	width := max(2, len(strconv.Itoa(len(pages))))
	for index, page := range pages {
		name := slugify(page.meta.Title, 48)
		if name == "" {
			name = "chapter"
		}
		page.chapter = fmt.Sprintf("%0*d-%s.md", width, index+1, name)
	}
	// Collect the heading IDs that links point to before writing any page.
	for _, page := range pages {
		for _, href := range htmlmdLinks(page.content) {
			target, err := page.resolve(href)
			if err != nil || target.Fragment == "" {
				continue
			}
			if other := byAddress[pageKey(target)]; other != nil && other.headings[target.Fragment] {
				other.targeted[target.Fragment] = true
			}
		}
	}

	book := &importedBook{}
	for _, page := range pages {
		lowest, _ := htmlmd.HeadingRange(page.content)
		shift := 0
		if lowest > 0 {
			shift = 2 - lowest
		}
		markdown := htmlmd.Convert(page.content, htmlmd.Options{
			HeadingIDs:   page.targeted,
			HeadingShift: shift,
			Link: func(href string) string {
				target, err := page.resolve(href)
				if err != nil {
					return ""
				}
				if other := byAddress[pageKey(target)]; other != nil {
					// Only headings keep their IDs in Markdown.
					if !other.headings[target.Fragment] {
						target.Fragment = ""
					}
					if other == page {
						if target.Fragment == "" {
							return ""
						}
						return "#" + target.Fragment
					}
					if target.Fragment != "" {
						return other.chapter + "#" + target.Fragment
					}
					return other.chapter
				}
				switch target.Scheme {
				case "http", "https", "mailto":
					return target.String()
				}
				return ""
			},
			Image: func(src string) string { return assets.pageImage(page, src) },
		})
		title := page.meta.Title
		if title == "" {
			title = strings.TrimSuffix(path.Base(page.address.Path), path.Ext(page.address.Path))
		}
		front := map[string]string{"title": title}
		if page.local == "" {
			front["source"] = page.source
		}
		if page.meta.Description != "" {
			front["description"] = page.meta.Description
		}
		if page.meta.Author != "" {
			front["author"] = page.meta.Author
		}
		body := frontMatter(front) + "# " + escapeHeading(title) + "\n\n" + strings.TrimSpace(markdown) + "\n"
		chapter := importedChapter{title: title, file: page.chapter, markdown: body}
		// Only local files say which document they came from; a web page's tag is ignored.
		if page.local != "" {
			chapter.part = page.meta.Part
		}
		book.chapters = append(book.chapters, chapter)
	}
	first := pages[0].meta
	book.language = first.Language
	if len(pages) == 1 {
		book.title, book.author, book.description = first.Title, first.Author, first.Description
	} else {
		book.title = first.SiteName
		authors := map[string]bool{}
		for _, page := range pages {
			authors[page.meta.Author] = true
		}
		if len(authors) == 1 {
			book.author = first.Author
		}
	}
	return book, nil
}

func pageKey(address *url.URL) string {
	copied := *address
	copied.Fragment = ""
	copied.RawFragment = ""
	return copied.String()
}

func htmlmdLinks(root *html.Node) []string {
	var links []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, a := range n.Attr {
				if a.Key == "href" {
					links = append(links, a.Val)
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return links
}

func loadImportPage(ctx context.Context, source string, client *http.Client) (*importedPage, error) {
	var data []byte
	var contentType string
	var base *url.URL
	var local string
	if importSourceKind(source) == "web" {
		body, kind, final, err := fetchImport(ctx, client, source, maxImportPage)
		if err != nil {
			var dns *net.DNSError
			if errors.As(err, &dns) && dns.IsNotFound {
				return nil, fmt.Errorf("could not find the server %s. Check the address and your network connection", dns.Name)
			}
			// The transport repeats the address it was given.
			var request *url.Error
			if errors.As(err, &request) {
				err = request.Err
			}
			return nil, fmt.Errorf("could not download %s: %w", source, err)
		}
		media, _, _ := mime.ParseMediaType(kind)
		if media != "" && media != "text/html" && media != "application/xhtml+xml" {
			return nil, fmt.Errorf("%s is not a web page (%s)", source, media)
		}
		data, contentType, base = body, kind, final
	} else {
		absolute, err := filepath.Abs(source)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(absolute)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxImportPage {
			return nil, fmt.Errorf("%s is not a regular HTML file under 16 MB", source)
		}
		if data, err = os.ReadFile(absolute); err != nil {
			return nil, err
		}
		local = absolute
		base = &url.URL{Scheme: "file", Path: fileURLPath(absolute)}
	}
	doc, err := html.Parse(htmlText(data, contentType))
	if err != nil {
		return nil, fmt.Errorf("could not read %s: %w", source, err)
	}
	address := base
	// A <base href> changes how the page's own links resolve.
	if href := findBaseHref(doc); href != "" {
		if resolved, err := base.Parse(href); err == nil && (resolved.Scheme == base.Scheme || local == "") {
			base = resolved
		}
	}
	meta := htmlmd.ReadMetadata(doc)
	content := htmlmd.Article(doc)
	htmlmd.RemoveTitleHeading(content, meta.Title)
	if meta.Title == "" {
		meta.Title = htmlmd.FirstHeading(content)
	}
	return &importedPage{source: source, address: address, base: base, local: local, meta: meta, content: content,
		targeted: map[string]bool{}, headings: htmlmd.HeadingIDs(content)}, nil
}

func findBaseHref(doc *html.Node) string {
	var href string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if href != "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "base" {
			for _, a := range n.Attr {
				if a.Key == "href" {
					href = a.Val
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return href
}

func fetchImport(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, string, *url.URL, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", nil, err
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; mdPress/"+Version+"; +https://github.com/yeasy/mdpress)")
	request.Header.Set("Accept", "text/html,application/xhtml+xml,image/avif,image/webp,image/*;q=0.9,*/*;q=0.5")
	response, err := client.Do(request)
	if err != nil {
		return nil, "", nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, "", nil, fmt.Errorf("the server answered %s", response.Status)
	}
	if final := response.Request.URL; final.Scheme != "http" && final.Scheme != "https" {
		return nil, "", nil, errors.New("redirected away from the web")
	}
	if response.ContentLength > limit {
		return nil, "", nil, fmt.Errorf("larger than %d MB", limit>>20)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, "", nil, err
	}
	if int64(len(body)) > limit {
		return nil, "", nil, fmt.Errorf("larger than %d MB", limit>>20)
	}
	return body, response.Header.Get("Content-Type"), response.Request.URL, nil
}

// importAssets saves the images a book uses. Web images download in
// parallel once every page is converted; until then each image is written
// as a placeholder that finish replaces.
type importAssets struct {
	ctx      context.Context
	root     string
	options  importOptions
	pending  []*importImage
	byKey    map[string]*importImage
	names    map[string]bool
	warnings []string
	total    int64
	// atLimit records that the image limit was reached, so it is reported once.
	atLimit bool
	mu      sync.Mutex
}

type importImage struct {
	key         string
	placeholder string
	fallback    string
	load        func() ([]byte, string, error)
	result      string
}

func newImportAssets(ctx context.Context, root string, options importOptions) *importAssets {
	return &importAssets{ctx: ctx, root: root, options: options, byKey: map[string]*importImage{}, names: map[string]bool{}}
}

func (a *importAssets) warn(format string, values ...any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.warnings) < 50 {
		a.warnings = append(a.warnings, fmt.Sprintf(format, values...))
	}
}

// addNow is add for an image that must be read now, such as from an archive
// that closes before images load. It reads the image only when it is new
// and within the limit, so an image used many times is read once.
func (a *importAssets) addNow(key, fallback string, read func() ([]byte, string, error)) string {
	if a.byKey[key] != nil || len(a.pending) >= maxImportImages {
		return a.add(key, fallback, nil)
	}
	data, kind, err := read()
	return a.add(key, fallback, func() ([]byte, string, error) { return data, kind, err })
}

func (a *importAssets) add(key, fallback string, load func() ([]byte, string, error)) string {
	if image := a.byKey[key]; image != nil {
		return image.placeholder
	}
	if len(a.pending) >= maxImportImages {
		if !a.atLimit {
			a.atLimit = true
			a.warn("Only the first %d images were saved; later images link to the original", maxImportImages)
		}
		return fallback
	}
	image := &importImage{key: key, fallback: fallback, load: load,
		placeholder: "mdpress-import-image-" + strconv.Itoa(len(a.pending)) + "-placeholder"}
	a.pending = append(a.pending, image)
	a.byKey[key] = image
	return image.placeholder
}

func (a *importAssets) pageImage(page *importedPage, source string) string {
	if strings.HasPrefix(source, "data:") {
		data, kind, ok := decodeDataImage(source)
		if !ok {
			return ""
		}
		sum := sha256.Sum256(data)
		return a.add("data:"+hex.EncodeToString(sum[:]), "", func() ([]byte, string, error) { return data, kind, nil })
	}
	if strings.HasPrefix(source, "//") && page.base.Scheme == "file" {
		// A saved page keeps protocol-relative image addresses.
		source = "https:" + source
	}
	target, err := page.base.Parse(source)
	if err != nil {
		return ""
	}
	switch target.Scheme {
	case "http", "https":
		address := target.String()
		if !a.options.images || (a.options.desktopSafe && page.local != "") {
			return address
		}
		return a.add(address, address, func() ([]byte, string, error) {
			body, kind, _, err := fetchImport(a.ctx, a.options.client, address, maxImportImage)
			return body, kind, err
		})
	case "file":
		if page.local == "" {
			return ""
		}
		file := pathFromFileURL(target.Path)
		if a.options.desktopSafe {
			root := filepath.Dir(page.local)
			rel, err := filepath.Rel(root, file)
			if err != nil || target.Host != "" || !filepath.IsLocal(rel) || strings.HasPrefix(rel, ".") ||
				strings.Contains(filepath.ToSlash(rel), "/.") {
				a.warn("Skipped an image outside the selected document folder")
				return ""
			}
			return a.add("file:"+file, "", func() ([]byte, string, error) {
				return desktopImportImage(root, rel)
			})
		}
		return a.add("file:"+file, "", func() ([]byte, string, error) {
			info, err := os.Stat(file)
			if err != nil {
				return nil, "", err
			}
			if !info.Mode().IsRegular() || info.Size() > maxImportImage {
				return nil, "", errors.New("not a regular image file under 20 MB")
			}
			data, err := os.ReadFile(file)
			return data, mime.TypeByExtension(filepath.Ext(file)), err
		})
	}
	return ""
}

// htmlText reads a page in its character encoding. Without a byte order mark
// or a charset from the server, the charset package looks only at the first
// kilobyte and otherwise guesses Windows-1252, which garbles a UTF-8 page whose
// first non-ASCII letter comes later, such as an EPUB chapter that declares its
// encoding only in its XML declaration. Text that is valid UTF-8 is read as UTF-8.
func htmlText(data []byte, contentType string) io.Reader {
	if _, _, certain := charset.DetermineEncoding(data, contentType); !certain && utf8.Valid(data) {
		return bytes.NewReader(data)
	}
	reader, err := charset.NewReader(bytes.NewReader(data), contentType)
	if err != nil {
		return bytes.NewReader(data)
	}
	return reader
}

// fileURLPath is the path of a file URL for a local file: "/C:/book/page.html"
// on Windows, so relative addresses resolve against it as they do elsewhere.
func fileURLPath(file string) string {
	path := filepath.ToSlash(file)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}

// pathFromFileURL is the local file a file URL's path names.
func pathFromFileURL(path string) string {
	if strings.HasPrefix(path, "/") && filepath.VolumeName(path[1:]) != "" {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}

func decodeDataImage(source string) ([]byte, string, bool) {
	header, payload, ok := strings.Cut(strings.TrimPrefix(source, "data:"), ",")
	if !ok || len(payload) > maxImportImage*2 {
		return nil, "", false
	}
	kind, _, _ := strings.Cut(header, ";")
	var data []byte
	var err error
	if strings.HasSuffix(header, ";base64") {
		data, err = base64.StdEncoding.DecodeString(payload)
	} else {
		var text string
		text, err = url.PathUnescape(payload)
		data = []byte(text)
	}
	if err != nil || len(data) == 0 || imageExtension(kind, data) == "" {
		return nil, "", false
	}
	return data, kind, true
}

// imageExtension accepts only common image formats, sniffing the data when
// the server's type is missing or generic.
func imageExtension(kind string, data []byte) string {
	media, _, _ := mime.ParseMediaType(kind)
	if media == "" || media == "application/octet-stream" || media == "binary/octet-stream" {
		media = http.DetectContentType(data)
		if bytes.Contains(data[:min(len(data), 512)], []byte("<svg")) {
			media = "image/svg+xml"
		}
	}
	switch media {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg", "image/pjpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/svg+xml":
		return ".svg"
	case "image/avif":
		return ".avif"
	}
	return ""
}

// finish loads the pending images and replaces their placeholders in the
// chapters. It returns the number of images saved.
func (a *importAssets) finish(book *importedBook) (int, error) {
	if len(a.pending) > 0 {
		if err := os.Mkdir(filepath.Join(a.root, "images"), 0o755); err != nil {
			return 0, err
		}
	}
	jobs := make(chan *importImage)
	var wg sync.WaitGroup
	for range importImageWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for image := range jobs {
				a.save(image)
			}
		}()
	}
	for _, image := range a.pending {
		if a.ctx.Err() != nil {
			break
		}
		jobs <- image
	}
	close(jobs)
	wg.Wait()
	if err := a.ctx.Err(); err != nil {
		return 0, err
	}
	saved := 0
	results := make(map[string]string, len(a.pending))
	pairs := make([]string, 0, len(a.pending)*2)
	for _, image := range a.pending {
		if strings.HasPrefix(image.result, "images/") {
			saved++
		}
		results[image.placeholder] = image.result
		pairs = append(pairs, image.placeholder, image.result)
	}
	replacer := strings.NewReplacer(pairs...)
	for i := range book.chapters {
		chapter := &book.chapters[i]
		// Images in nested chapter folders are referenced from their folder.
		prefix := strings.Repeat("../", strings.Count(chapter.file, "/"))
		chapter.markdown = placeImages(chapter.markdown, results, prefix)
	}
	if book.cover != "" {
		book.cover = replacer.Replace(book.cover)
		if !strings.HasPrefix(book.cover, "images/") {
			book.cover = ""
		}
	}
	return saved, nil
}

// An image whose source is a placeholder, and a link that holds only such an image.
const placeholderImagePattern = `!\[(?:[^\]\\\n]|\\.)*\]\((mdpress-import-image-\d+-placeholder)\)`

var (
	placeholderImage       = regexp.MustCompile(placeholderImagePattern)
	placeholderLinkedImage = regexp.MustCompile(`\[` + placeholderImagePattern + `\]\((?:<[^>\n]*>|[^)\s]*)(?: "(?:[^"\\]|\\.)*")?\)`)
)

// placeImages points each image placeholder in a chapter at what its image
// became, relative to the chapter's folder, and drops an image that could not
// be saved or linked, with a link that held only that image. Only the
// placeholders are touched, so code that looks like Markdown stays as written.
func placeImages(markdown string, results map[string]string, prefix string) string {
	if !strings.Contains(markdown, "mdpress-import-image-") {
		return markdown
	}
	markdown = placeholderLinkedImage.ReplaceAllStringFunc(markdown, func(match string) string {
		if results[placeholderLinkedImage.FindStringSubmatch(match)[1]] == "" {
			return ""
		}
		return match
	})
	return placeholderImage.ReplaceAllStringFunc(markdown, func(match string) string {
		placeholder := placeholderImage.FindStringSubmatch(match)[1]
		result := results[placeholder]
		if result == "" {
			return ""
		}
		if strings.HasPrefix(result, "images/") {
			result = prefix + result
		}
		return strings.TrimSuffix(match, "("+placeholder+")") + "(" + htmlmd.LinkDestination(result) + ")"
	})
}

func (a *importAssets) save(image *importImage) {
	image.result = image.fallback
	data, kind, err := image.load()
	if err != nil {
		a.warn("Image %s was not saved: %v", shortSource(image.key), err)
		return
	}
	extension := imageExtension(kind, data)
	if extension == "" {
		a.warn("Image %s was not saved: unsupported image type", shortSource(image.key))
		return
	}
	sum := sha256.Sum256(data)
	name := "images/" + hex.EncodeToString(sum[:])[:16] + extension
	a.mu.Lock()
	if a.names[name] {
		a.mu.Unlock()
		image.result = name
		return
	}
	if a.total+int64(len(data)) > maxImportImagesTotal {
		a.mu.Unlock()
		a.warn("Image %s was not saved: the book's images exceed 256 MB", shortSource(image.key))
		return
	}
	a.total += int64(len(data))
	a.names[name] = true
	a.mu.Unlock()
	if err := os.WriteFile(filepath.Join(a.root, filepath.FromSlash(name)), data, 0o644); err != nil {
		a.warn("Image %s was not saved: %v", shortSource(image.key), err)
		return
	}
	image.result = name
}

func shortSource(key string) string {
	if strings.HasPrefix(key, "data:") {
		return "(embedded)"
	}
	key = strings.TrimPrefix(key, "file:")
	if len(key) > 80 {
		return key[:77] + "..."
	}
	return key
}

func escapeHeading(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", `\<`,
		"$", `\$`, "{{", `\{\{`).Replace(title)
}

func frontMatter(values map[string]string) string {
	var node yaml.Node
	node.Kind = yaml.MappingNode
	for _, key := range []string{"title", "author", "description", "source"} {
		if value := strings.TrimSpace(values[key]); value != "" {
			node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key},
				&yaml.Node{Kind: yaml.ScalarNode, Value: value, Style: yaml.DoubleQuotedStyle})
		}
	}
	data, err := yaml.Marshal(&node)
	if err != nil || len(node.Content) == 0 {
		return ""
	}
	return "---\n" + string(data) + "---\n\n"
}

func writeImportedBook(root string, book *importedBook, now time.Time) error {
	var summary strings.Builder
	summary.WriteString("# Summary\n\n")
	previous, part := 0, ""
	for index, chapter := range book.chapters {
		if chapter.part != part {
			part = chapter.part
			if part != "" {
				if index > 0 {
					summary.WriteString("\n")
				}
				// SUMMARY.md reads a part's label as plain text, so it is written unescaped.
				fmt.Fprintf(&summary, "## %s\n\n", strings.Join(strings.Fields(part), " "))
			} else if index > 0 {
				summary.WriteString("\n---\n\n")
			}
			previous = 0
		}
		depth := min(chapter.depth, previous+1)
		previous = depth
		fmt.Fprintf(&summary, "%s* [%s](%s)\n", strings.Repeat("  ", depth),
			strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`).Replace(strings.Join(strings.Fields(chapter.title), " ")),
			linkPath(chapter.file))
		file := filepath.Join(root, filepath.FromSlash(chapter.file))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(chapter.markdown), 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(root, "SUMMARY.md"), []byte(summary.String()), 0o644); err != nil {
		return err
	}

	type cover struct {
		Image string `yaml:"image"`
	}
	type meta struct {
		Title       string `yaml:"title"`
		Author      string `yaml:"author,omitempty"`
		Language    string `yaml:"language,omitempty"`
		Description string `yaml:"description,omitempty"`
		Cover       *cover `yaml:"cover,omitempty"`
	}
	type markdownOptions struct {
		AllowHTML bool `yaml:"allow_html"`
	}
	config := struct {
		Book     meta            `yaml:"book"`
		Markdown markdownOptions `yaml:"markdown"`
	}{Book: meta{Title: book.title, Author: book.author, Language: book.language, Description: book.description}}
	if book.cover != "" {
		config.Book.Cover = &cover{Image: book.cover}
	}
	data, err := yaml.Marshal(config)
	if err != nil {
		return err
	}
	header := "# Imported with mdpress import on " + now.Format("2006-01-02") + ".\n" +
		"# Chapters are listed in SUMMARY.md. Raw HTML from the source is not rendered;\n" +
		"# set markdown.allow_html to true only if you trust every imported page.\n"
	return os.WriteFile(filepath.Join(root, "book.yaml"), append([]byte(header), data...), 0o644)
}

func linkPath(file string) string {
	if strings.ContainsAny(file, " ()<>") {
		return "<" + file + ">"
	}
	return file
}

// desktopImportImage keeps local HTML from attaching files outside the
// selected document's folder through symlinks, including directory symlinks.
func desktopImportImage(dir, rel string) ([]byte, string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	parent, err := attachmentDirectory(root, filepath.Dir(rel), false)
	if err != nil {
		return nil, "", err
	}
	defer parent.Close()
	name := filepath.Base(rel)
	info, err := parent.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxImportImage {
		return nil, "", errors.New("not a regular image file under 20 MB")
	}
	file, err := parent.Open(name)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, "", errors.New("image changed during import")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxImportImage+1))
	if err != nil || len(data) > maxImportImage {
		return nil, "", errors.New("could not read image under 20 MB")
	}
	return data, http.DetectContentType(data), nil
}
