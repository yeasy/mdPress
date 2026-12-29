// site_assets.go turns embedded images back into files, and copies a
// project's static/ directory into the site output.
//
// The chapter pipeline embeds local images as base64 data URIs, which is right
// for the single-file HTML and for Chrome's PDF rendering but wrong for a
// deployed site: a 1 MB screenshot becomes ~1.4 MB of markup *on every page
// that references it*, nothing is cacheable across pages, and loading="lazy"
// is a no-op on a data: URI so everything blocks first paint. Extracting the
// images here keeps the pipeline single-pass and confines the difference to
// the one format that needs it.
package output

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yeasy/mdpress/internal/assets"
	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/pkg/utils"
)

// siteAssetDir is the subdirectory of the site output that extracted images
// are written to.
const siteAssetDir = "assets"

// staticSourceDir is the project directory whose contents are copied verbatim
// into the site root. It is how a user ships CNAME, .nojekyll, robots.txt, a
// favicon, or anything else the generator does not produce — previously there
// was no supported way, and files placed in _book/ by hand were destroyed by
// the next build's atomic swap.
const staticSourceDir = "static"

// dataURIPrefix opens the only construct findDataURIs matches.
const dataURIPrefix = `src="data:image/`

// dataURISpan locates one base64 image data URI inside a src attribute:
// src="data:<mediaType>;base64,<payload>"
type dataURISpan struct {
	start, end               int // the whole src="..." attribute
	typeStart, typeEnd       int // the media type, including the "image/" prefix
	payloadStart, payloadEnd int // the base64 payload
}

// findDataURIs returns every data-URI span in html, leftmost first and
// non-overlapping.
//
// This replaces the equivalent regexp
//
//	src="data:(image/[a-zA-Z0-9.+-]+);base64,([^"]+)"
//
// which cost 81% of a site build. The payload is the bulk of the input and the
// regexp engine walked it a byte at a time, decoding each one as a rune even
// though base64 is ASCII by definition. Scanning for the fixed opening literal
// lets strings.Index skip whole pages at memory speed, and the payload is then
// bounded by a single quote search rather than a per-byte character-class test.
func findDataURIs(html string) []dataURISpan {
	var spans []dataURISpan
	for pos := 0; pos < len(html); {
		rel := strings.Index(html[pos:], dataURIPrefix)
		if rel < 0 {
			break
		}
		start := pos + rel
		// Media type: "image/" plus at least one [a-zA-Z0-9.+-] character.
		typeStart := start + len(`src="data:`)
		i := typeStart + len("image/")
		for i < len(html) && isMediaTypeByte(html[i]) {
			i++
		}
		// A failed candidate must not consume the text it looked at: the next
		// match may start inside it, exactly as the regexp engine would retry
		// from the following byte.
		if i == typeStart+len("image/") || !strings.HasPrefix(html[i:], ";base64,") {
			pos = start + 1
			continue
		}
		payloadStart := i + len(";base64,")
		q := strings.IndexByte(html[payloadStart:], '"')
		if q <= 0 { // no closing quote, or an empty payload
			pos = start + 1
			continue
		}
		payloadEnd := payloadStart + q
		spans = append(spans, dataURISpan{
			start: start, end: payloadEnd + 1,
			typeStart: typeStart, typeEnd: i,
			payloadStart: payloadStart, payloadEnd: payloadEnd,
		})
		pos = payloadEnd + 1
	}
	return spans
}

// isMediaTypeByte reports whether c may appear in the media subtype.
func isMediaTypeByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '.' || c == '+' || c == '-'
}

// dataURIExtensions maps the media types the pipeline emits to file
// extensions. Anything else keeps its data URI rather than being written out
// under a guessed name.
var dataURIExtensions = map[string]string{
	"image/png":     ".png",
	"image/jpeg":    ".jpg",
	"image/gif":     ".gif",
	"image/webp":    ".webp",
	"image/svg+xml": ".svg",
	"image/avif":    ".avif",
	"image/bmp":     ".bmp",
	"image/x-icon":  ".ico",
}

// onceEach does the work for a key once, however many pages ask for it at the
// same time.
type onceEach struct {
	mu   sync.Mutex
	work map[string]func() (string, error)
}

func (o *onceEach) get(key string, work func() (string, error)) (string, error) {
	o.mu.Lock()
	result, asked := o.work[key]
	if !asked {
		if o.work == nil {
			o.work = map[string]func() (string, error){}
		}
		result = sync.OnceValues(work)
		o.work[key] = result
	}
	o.mu.Unlock()
	return result()
}

// assetExtractor writes embedded images to disk, deduplicating by content so
// an image used on several pages (or repeated on the homepage) is stored once.
// Pages are extracted at the same time.
type assetExtractor struct {
	skipStatic     func(relativePath string) bool
	staticCopies   []string
	downloads      onceEach // resolved source to site path, for this build only
	outputDir      string
	imageRoot      string // Wider than the book root when languages share images.
	previous       *os.Root
	readingPreview bool
	// tolerant hands a download that cannot be published to the caller of
	// pageContent instead of failing the page.
	tolerant bool
	// images maps a name made from the content to the written file's name.
	images onceEach
	// files maps an image file of the project to its name on the site, so a
	// picture on every page is read once.
	files onceEach
	// sizes maps a written image's name to its own imageSize, where known.
	sizes sync.Map
	// imagesStyled leaves image tags as written: the book's CSS has rules for
	// images, which a size on the tag could distort.
	imagesStyled bool
}

func newAssetExtractor(outputDir string) *assetExtractor {
	return &assetExtractor{outputDir: outputDir}
}

// Extract rewrites every base64 image in html to a file reference, relative to
// the page at pageFilename. Images it cannot decode or name are left inline,
// so a page never loses an image to this pass.
func (a *assetExtractor) Extract(html, pageFilename string) (string, error) {
	// One pass with explicit match indices, rather than ReplaceAllStringFunc.
	// The callback form hands back only the matched text, so recovering the
	// media type and payload meant running the same pattern a second time over
	// that match -- and a match here is an entire base64 image, hundreds of
	// kilobytes of it. On a book with one banner repeated across 200 chapters
	// that second scan was the single most expensive thing in a site build.
	spans := findDataURIs(html)
	if len(spans) == 0 {
		return html, nil
	}

	var firstErr error
	var b strings.Builder
	b.Grow(len(html))
	last := 0
	for _, m := range spans {
		b.WriteString(html[last:m.start])
		match := html[m.start:m.end]
		last = m.end

		mediaType, payload := html[m.typeStart:m.typeEnd], html[m.payloadStart:m.payloadEnd]
		ext, known := dataURIExtensions[strings.ToLower(mediaType)]
		if !known {
			b.WriteString(match)
			continue
		}
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			b.WriteString(match) // not something we can write out; keep it inline
			continue
		}

		name, err := a.publishImage(data, ext, "")
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			b.WriteString(match)
			continue
		}
		b.WriteString(`src="`)
		b.WriteString(relativeSiteHref(pageFilename, siteAssetDir+"/"+name))
		b.WriteString(`"`)
	}
	b.WriteString(html[last:])
	return b.String(), firstErr
}

// publishImage writes an image once under a name made from its content and
// returns that name. source is the project file it was read from, if any.
func (a *assetExtractor) publishImage(data []byte, ext, source string) (string, error) {
	_, detected := utils.ImageFormatFromContent(data)
	ext = cmp.Or(detected, ext)
	sum := sha256.Sum256(data)
	name := "img-" + hex.EncodeToString(sum[:])[:16] + ext
	return a.images.get(name, func() (string, error) {
		if size, ok := imageSizeOf(data, ext); ok {
			a.sizes.Store(name, size)
		}
		return name, a.write(name, data, source)
	})
}

// publishImageFile is publishImage for an image file of the project.
func (a *assetExtractor) publishImageFile(source, ext string) (string, error) {
	return a.files.get(source, func() (string, error) {
		data, err := os.ReadFile(source) //nolint:gosec // G304: confined to the project by assets.Resolve
		if err != nil {
			return "", err
		}
		return a.publishImage(data, ext, source)
	})
}

// ExtractLocalFiles rewrites images that are still plain relative paths into
// site assets, resolving them against the chapter's own source directory and
// publishing them under the asset folder exactly as Extract does for inlined
// images. It is the counterpart to that path for builds where the pipeline was
// asked to keep files rather than inline them.
//
// chapterDir is the chapter's directory relative to bookRoot; an image is only
// published when it resolves inside bookRoot (or imageRoot, when set), so a
// chapter cannot pull in a file from elsewhere on the machine. An image that
// does not resolve is left as authored without a warning: the chapter
// pipeline has already reported it, with its chapter.
func (a *assetExtractor) ExtractLocalFiles(html, pageFilename, bookRoot, chapterDir string, report *pageReport) string {
	if bookRoot == "" {
		return html
	}
	return utils.RewriteHTMLImages(html, func(img utils.HTMLImage) string {
		match, src := img.Tag, img.Src
		if src == "" || strings.HasPrefix(src, "data:") || strings.HasPrefix(src, "#") ||
			utils.IsExternalAssetRef(src) {
			return match
		}
		name := a.chapterImage(src, bookRoot, chapterDir)
		report.images = append(report.images, imageUse{src, name})
		if name == "" {
			return match
		}
		return img.WithSource(relativeSiteHref(pageFilename, siteAssetDir+"/"+name))
	})
}

// imageUse is what became of one image reference: the name of the published
// file, empty when the reference was left as authored.
type imageUse struct{ Source, Name string }

// chapterImage publishes the project file an image reference names.
func (a *assetExtractor) chapterImage(src, bookRoot, chapterDir string) string {
	// Resolve relative to the chapter, then to the book, but contain within
	// the book root.
	root, dir := bookRoot, filepath.Join(bookRoot, filepath.FromSlash(chapterDir))
	if a.imageRoot != "" {
		if _, err := filepath.Rel(a.imageRoot, bookRoot); err == nil {
			root = a.imageRoot
		}
	}
	source, err := assets.Resolve(root, bookRoot, dir, assets.Decode(src))
	if err != nil {
		slog.Debug("site image not published", slog.String("src", src), slog.Any("error", err))
		return ""
	}
	info, statErr := os.Stat(source)
	if statErr != nil || !info.Mode().IsRegular() {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(source))
	if ext == "" {
		return ""
	}
	name, err := a.publishImageFile(source, ext)
	if err != nil {
		slog.Warn("cannot copy site image; leaving the reference as authored",
			slog.String("src", src), slog.Any("error", err))
		return ""
	}
	return name
}

// pageReport is what making a page's content brought up besides the content.
type pageReport struct {
	// unpublished lists the downloads that were left out.
	unpublished []error
	// images lists the project files the chapter shows.
	images []imageUse
	// ownFiles is set when the page took other files along, inline images or
	// downloads. Nothing short of making it again tells whether they changed.
	ownFiles bool
}

// pageContent publishes a chapter's images and downloads, resolving its source
// paths independently from the page URL (the home page repeats chapter one).
func (a *assetExtractor) pageContent(page SiteChapter, pageName, root string, report *pageReport) (string, error) {
	body, err := a.Extract(page.Content, pageName)
	if err != nil {
		return "", err
	}
	report.ownFiles = body != page.Content
	dir := chapterSourceDir(page)
	body = a.addImageSizes(a.ExtractLocalFiles(body, pageName, root, dir, report))
	publish := func(f attachment.File) (string, error) {
		return a.publishAttachment(f, pageName)
	}
	if a.readingPreview {
		published := attachment.RewriteForReadingPreview(body, root, dir, publish)
		report.ownFiles = report.ownFiles || published != body
		return published, nil
	}
	if a.tolerant {
		published := attachment.RewriteTolerant(body, root, dir, "site", publish, func(err error) {
			report.unpublished = append(report.unpublished, err)
		})
		report.ownFiles = report.ownFiles || published != body || len(report.unpublished) > 0
		return published, nil
	}
	published, err := attachment.Rewrite(body, root, dir, "site", publish)
	if err != nil {
		return "", fmt.Errorf("%s: %w", page.SourcePath, err)
	}
	report.ownFiles = report.ownFiles || published != body
	return published, nil
}

// publishAttachment keeps static/ URLs stable and puts explicitly linked project
// files under a content-addressed directory, separate from authored site files.
func (a *assetExtractor) publishAttachment(f attachment.File, page string) (string, error) {
	target, err := a.downloads.get(f.Path, func() (string, error) { return a.storeAttachment(f) })
	if err != nil {
		return "", err
	}
	href := (&url.URL{Path: relativeSiteHref(page, target)}).EscapedPath()
	return href + f.Suffix, nil
}

func (a *assetExtractor) storeAttachment(f attachment.File) (string, error) {
	target, isStatic := strings.CutPrefix(f.Path, staticSourceDir+"/")
	if isStatic {
		// copyStaticDir skips symlinks. If this was a permitted source
		// symlink, publish it in the same way as any other explicit link.
		isStatic = utils.FileExists(filepath.Join(a.outputDir, filepath.FromSlash(target)))
	}
	if !isStatic {
		source, err := f.Open()
		if err != nil {
			return "", err
		}
		defer source.Close() //nolint:errcheck
		temp, err := os.CreateTemp(a.outputDir, ".download-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(temp.Name()) //nolint:errcheck
		digest := sha256.New()
		_, copyErr := io.Copy(io.MultiWriter(temp, digest), source)
		closeErr := temp.Close()
		if err := errors.Join(copyErr, closeErr); err != nil {
			return "", err
		}
		target = path.Join(siteAssetDir, "downloads", hex.EncodeToString(digest.Sum(nil)[:8]), f.Name)
		dest, err := utils.SafeJoin(a.outputDir, filepath.FromSlash(target))
		if err != nil {
			return "", err
		}
		if err := utils.EnsureDir(filepath.Dir(dest)); err != nil {
			return "", err
		}
		if err := os.Chmod(temp.Name(), 0o644); err != nil { //nolint:gosec // Generated public download.
			return "", err
		}
		if err := os.Rename(temp.Name(), dest); err != nil {
			return "", err
		}
	}
	return target, nil
}

// write stores one asset under the output directory's asset folder. A desktop
// preview shares the disk space of source, the project file data was read
// from, when there is one.
func (a *assetExtractor) write(name string, data []byte, source string) error {
	dir := filepath.Join(a.outputDir, siteAssetDir)
	if err := utils.EnsureDir(dir); err != nil {
		return fmt.Errorf("create asset directory: %w", err)
	}
	path := filepath.Join(dir, name)
	if a.readingPreview && source != "" && cloneSourceFile(source, path, data) {
		return nil
	}
	if err := a.writeFile(path, data); err != nil { //nolint:gosec // G306: published site assets must be world-readable
		return fmt.Errorf("write asset %s: %w", name, err)
	}
	return nil
}

// maxBrandingAssetBytes caps the size of a favicon or logo copied into the
// site. Anything larger is a mistake (a full-resolution photo, a video) and
// would be downloaded by every reader on every page.
const maxBrandingAssetBytes = 4 << 20 // 4 MiB

// BrandingAsset resolves a configured favicon or logo to a site-root-relative
// href, copying the file into the site's asset directory under a
// content-hashed name so it is cacheable and survives the atomic swap.
//
// External references (https://…, //…, data:…) and site-root-absolute paths
// are returned unchanged: they are the deployment's business, not the build's.
// A project-relative path is looked up under bookRoot first, then in the
// output directory (where a file shipped in static/ has already landed).
//
// A reference that resolves to nothing returns "" with a warning rather than
// an error: a broken logo must not fail an otherwise good build, but it must
// not be silently swallowed either.
func (a *assetExtractor) BrandingAsset(bookRoot, ref, kind string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if utils.IsExternalAssetRef(ref) {
		return ref
	}

	ext := strings.ToLower(filepath.Ext(ref))
	if ext == "" {
		slog.Warn("ignoring branding image with no file extension",
			slog.String("setting", kind), slog.String("value", ref))
		return ""
	}

	source := ""
	if bookRoot != "" {
		if joined, err := utils.SafeJoin(bookRoot, ref); err == nil {
			if info, statErr := os.Stat(joined); statErr == nil && info.Mode().IsRegular() {
				source = joined
			}
		}
	}
	if source == "" {
		// A file shipped in the project's static/ directory is already in the
		// output by the time pages are rendered; referencing it by its
		// published path is the natural thing for a user to write.
		if joined, err := utils.SafeJoin(a.outputDir, ref); err == nil {
			if info, statErr := os.Stat(joined); statErr == nil && info.Mode().IsRegular() {
				return path.Clean(filepath.ToSlash(ref))
			}
		}
		slog.Warn("branding image not found; ignoring it",
			slog.String("setting", kind), slog.String("value", ref))
		return ""
	}

	data, err := os.ReadFile(source) //nolint:gosec // G304: path is confined to the project by SafeJoin
	if err != nil {
		slog.Warn("cannot read branding image; ignoring it",
			slog.String("setting", kind), slog.String("value", ref), slog.Any("error", err))
		return ""
	}
	if len(data) > maxBrandingAssetBytes {
		slog.Warn("branding image is too large; ignoring it",
			slog.String("setting", kind), slog.String("value", ref),
			slog.Int("bytes", len(data)), slog.Int("max_bytes", maxBrandingAssetBytes))
		return ""
	}

	_, detected := utils.ImageFormatFromContent(data)
	sum := sha256.Sum256(data)
	name := kind + "-" + hex.EncodeToString(sum[:])[:16] + cmp.Or(detected, ext)
	if _, err := a.images.get(name, func() (string, error) { return name, a.write(name, data, source) }); err != nil {
		slog.Warn("cannot write branding image; ignoring it",
			slog.String("setting", kind), slog.String("value", ref), slog.Any("error", err))
		return ""
	}
	return siteAssetDir + "/" + name
}

// copyStaticDir copies bookRoot/static into the site output, preserving
// relative layout. A missing directory is not an error. Returns the number of
// files copied.
func (a *assetExtractor) copyStaticDir(bookRoot, outputDir string) (int, error) {
	if bookRoot == "" {
		return 0, nil
	}
	source := filepath.Join(bookRoot, staticSourceDir)
	info, err := os.Stat(source)
	if err != nil || !info.IsDir() {
		return 0, nil //nolint:nilerr // no static/ directory is the normal case
	}

	type file struct{ source, target, rel string }
	var files []file
	err = filepath.WalkDir(source, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(source, path)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(outputDir, rel)
		// Defense in depth: a symlinked entry must not escape the output dir.
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator),
			filepath.Clean(outputDir)+string(os.PathSeparator)) {
			return fmt.Errorf("static file %s escapes the output directory", rel)
		}
		if d.IsDir() {
			return utils.EnsureDir(target)
		}
		if !d.Type().IsRegular() {
			return nil // skip symlinks, sockets, devices
		}
		if a.skipStatic != nil && a.skipStatic(rel) {
			return nil
		}
		files = append(files, file{path, target, rel})
		return nil
	})
	keys, errs := make([]string, len(files)), make([]error, len(files))
	if err == nil {
		utils.ForEach(len(files), func(i int) { keys[i], errs[i] = a.copyStaticFile(files[i].source, files[i].target, files[i].rel) })
		err = errors.Join(errs...)
	}
	if err != nil {
		return 0, fmt.Errorf("copy %s directory: %w", staticSourceDir, err)
	}
	for _, key := range keys {
		if key != "" {
			a.staticCopies = append(a.staticCopies, key)
		}
	}
	return len(files), nil
}

// Any static file can be a source omitted from the next edition, even a
// filename without an extension. Fingerprint it during the existing copy.
func (a *assetExtractor) copyStaticFile(source, target, rel string) (key string, err error) {
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close() //nolint:errcheck
	err = writeSiteFile(target, func(out *os.File) error {
		digest := sha256.New()
		_, err := io.Copy(io.MultiWriter(out, digest), in)
		key = staticCopyKey(rel, digest.Sum(nil))
		return err
	})
	return key, err
}

// Write a fresh site directly. In a shared directory an existing file could
// be a hard link to a book source. Replace the name without truncating it.
func writeSiteFile(target string, write func(*os.File) error) error {
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // Published site file.
	replace := errors.Is(err, os.ErrExist)
	if replace {
		out, err = os.CreateTemp(filepath.Dir(target), ".mdpress-site-*")
	}
	if err != nil {
		return err
	}
	if replace {
		defer os.Remove(out.Name())              //nolint:errcheck
		if err := out.Chmod(0o644); err != nil { //nolint:gosec // Published site file.
			_ = out.Close()
			return err
		}
	}
	if err := errors.Join(write(out), out.Close()); err != nil || !replace {
		return err
	}
	return os.Rename(out.Name(), target)
}

// writeFile reuses identical data only in fresh preview directories.
// Never hard-link: a later overwrite must leave the visible book unchanged.
func (a *assetExtractor) writeFile(dest string, data []byte) error {
	if a.previous != nil {
		if name, err := filepath.Rel(a.outputDir, dest); err == nil && clonePreviewFile(a.previous, name, dest, data) {
			return nil
		}
	}
	return writeSiteFile(dest, func(out *os.File) error {
		_, err := out.Write(data)
		return err
	})
}

// writePage writes one page of the site.
func (a *assetExtractor) writePage(name string, html []byte) error {
	dest := filepath.Join(a.outputDir, name)
	if err := utils.EnsureDir(filepath.Dir(dest)); err != nil {
		return fmt.Errorf("failed to create page directory for %s: %w", name, err)
	}
	if err := a.writeFile(dest, html); err != nil {
		return fmt.Errorf("failed to write %s: %w", name, err)
	}
	return nil
}
